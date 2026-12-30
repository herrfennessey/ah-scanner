"""build.py for a long database: the last -days only, one day per worker process.

    research/.venv/bin/python research/build_recent.py -db data/ahc.db -out research/cache_recent -house 113 -days 24

Same output format as build.py (see there), so harness.Market(cache, houses=(113, 116)) reads it.
"""
import argparse, os, pickle, sqlite3, time
from concurrent.futures import ProcessPoolExecutor
import numpy as np, pandas as pd
from build import wmedian_by_item, H, BOOK_MULT

RANK = 25
COUNTS = ['depth105', 'depth110', 'depth125', 'paid24_units', 'paid24_n', 'paid24_hours', 'paid6_units', 'above_floor24', 'new24', 'listed', 'n_list']


def chunk(arg):
    T, a, se, fills = arg
    book, rows = {}, []
    for t in T:
        op = a[(a.first_seen <= t) & (a.last_seen >= t)]
        gone = se[(se.ts <= t)].groupby('aid').units.sum()
        op = op.assign(qty=op.qty_first.values - op.aid.map(gone).fillna(0).values)
        op = op[op.qty > 0].sort_values(['item', 'price'], kind='stable')
        g = op.groupby('item')
        floor = g.price.min()
        f = pd.DataFrame({'floor': floor, 'listed': g.qty.sum(), 'n_list': g.size()})
        fl = op.item.map(floor).values
        for m, name in ((1.05, 'depth105'), (1.10, 'depth110'), (1.25, 'depth125')):
            f[name] = op[op.price.values <= fl * m].groupby('item').qty.sum()
        rank = g.cumcount().values
        f['floor2'] = op[rank == 1].set_index('item').price
        keep = (rank < RANK) & (op.price.values <= fl * BOOK_MULT)
        book[t] = op.loc[keep, ['item', 'price', 'qty', 'aid', 'last_seen']].astype({'price': 'float32', 'qty': 'int32', 'item': 'int32'}).reset_index(drop=True)
        w = fills[(fills.ts >= t - 24 * H) & (fills.ts < t)]
        ws = w.sort_values(['item', 'price'], kind='stable').reset_index(drop=True)
        gw = ws.groupby('item')
        f['paid24_units'] = gw.units.sum(); f['paid24_n'] = gw.size(); f['paid24_hours'] = gw.ts.nunique()
        f['vwap24'] = (ws.price * ws.units).groupby(ws.item).sum() / f['paid24_units']
        f['min24'] = gw.price.min(); f['max24'] = gw.price.max(); f['med24'] = wmedian_by_item(ws)
        f['paid6_units'] = w[w.ts >= t - 6 * H].groupby('item').units.sum()
        f['above_floor24'] = ws[ws.price.values >= ws.item.map(floor).fillna(np.inf).values].groupby('item').units.sum()
        f['new24'] = a[(a.first_seen > t - 24 * H) & (a.first_seen <= t)].groupby('item').qty_first.sum()
        f['t'] = t
        rows.append(f.reset_index())
    return book, pd.concat(rows, ignore_index=True)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('-db', default='data/ahc.db'); ap.add_argument('-out', default='research/cache_recent')
    ap.add_argument('-house', type=int, required=True); ap.add_argument('-days', type=int, default=24)
    ap.add_argument('-workers', type=int, default=4)
    o = ap.parse_args(); h = o.house; t0 = time.time()
    # immutable=1 reads a copy that has no -shm, but ignores the -wal file: its writes would be lost.
    if os.path.exists(o.db + '-wal') and os.path.getsize(o.db + '-wal') > 0:
        raise SystemExit(f'{o.db}-wal is not empty: run sqlite3 {o.db} "PRAGMA wal_checkpoint(TRUNCATE)" first')
    os.makedirs(o.out, exist_ok=True)
    db = sqlite3.connect(f'file:{o.db}?immutable=1', uri=True)
    T = np.array(sorted(r[0] for r in db.execute("select distinct coalesce(nullif(last_modified,0), fetched_at) from snapshot where house_id=? and kind='commodity'", (h,))))
    T = T[T >= T[-1] - o.days * 86400]
    lo = int(T[0]) - 25 * H
    pd.read_sql('select id, name, quality, class, subclass, stackable, sell_price, item_level, required_level from item', db).set_index('id').to_pickle(f'{o.out}/items.pkl')
    q = """select auction_id aid, item_id item, unit_price price, qty_first, qty_last, first_seen, last_seen,
           closed_at, outcome='sold' sold from auction where house_id=? and kind='commodity' and unit_price>0 and """
    a = pd.concat([pd.read_sql(q + 'closed_at >= ?', db, params=(h, lo)), pd.read_sql(q + 'closed_at is null', db, params=(h,))], ignore_index=True)
    a.loc[a.closed_at.isna(), 'last_seen'] = T[-1]
    se = pd.read_sql("select auction_id aid, item_id item, ts, units, unit_price price from sale_event where house_id=? and ts>=? and kind='commodity'", db, params=(h, lo - 48 * H))
    print(f'{h}: {len(T)} scans, {len(a)} auctions, {len(se)} partial buys, loaded {time.time()-t0:.0f}s', flush=True)
    full = a.loc[a.sold == 1, ['item', 'closed_at', 'price', 'qty_last', 'aid']].rename(columns={'closed_at': 'ts', 'qty_last': 'units'}).assign(certain=False)
    fills = pd.concat([full, se[['item', 'ts', 'price', 'units', 'aid']].assign(certain=True)], ignore_index=True)
    fills = fills[fills.units > 0].astype({'ts': 'int64'}).sort_values(['item', 'ts', 'price'], kind='stable').reset_index(drop=True)
    a = a[['item', 'price', 'qty_first', 'aid', 'first_seen', 'last_seen']]

    def jobs():
        for i in range(0, len(T), 24):
            c = T[i:i + 24]
            ac = a[(a.first_seen <= c[-1]) & (a.last_seen >= c[0] - 24 * H)]
            yield c, ac, se.loc[(se.ts <= c[-1]) & se.aid.isin(ac.aid), ['aid', 'ts', 'units']], fills[(fills.ts >= c[0] - 24 * H) & (fills.ts < c[-1])]
    book, rows = {}, []
    with ProcessPoolExecutor(o.workers) as ex:
        for b, f in ex.map(chunk, jobs()):
            book.update(b); rows.append(f)
    feat = pd.concat(rows, ignore_index=True)
    feat[COUNTS] = feat[COUNTS].fillna(0)
    feat = feat.sort_values(['item', 't']).reset_index(drop=True)
    x = (feat.t - T[0]) / 86400.0
    for col, name in (('floor', 'trend_floor'), ('med24', 'trend_med')):
        y = np.log(feat[col].astype(float)); xm = x.where(y.notna())
        d = pd.DataFrame({'item': feat.item, 'x': xm, 'y': y, 'xy': xm * y, 'xx': xm * xm})
        r = d.groupby('item')[['x', 'y', 'xy', 'xx']].rolling(48, min_periods=12).mean().reset_index(level=0, drop=True)
        feat[name] = ((r.xy - r.x * r.y) / (r.xx - r.x * r.x)).reindex(feat.index)
    feat = feat.set_index(['t', 'item']).sort_index()
    with open(f'{o.out}/{h}.pkl', 'wb') as fh:
        pickle.dump(dict(T=T, book=book, feat=feat, fills=fills), fh, protocol=pickle.HIGHEST_PROTOCOL)
    print(f'{h}: {len(fills)} purchases, {len(feat)} feature rows, {time.time()-t0:.0f}s', flush=True)


if __name__ == '__main__':
    main()
