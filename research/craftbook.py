"""The full Horde book of every recipe reagent at every commodity scan, for crafttime.py.

    python research/craftbook.py -db "file:$PWD/data/ahc.db?immutable=1" \
        [-recipes research/cache_craft/recipes.json] [-out research/cache_craft/book113.pkl]

Writes a pickle holding:
  T            scan times (last_modified, else fetched_at), sorted
  book         DataFrame[t, item, price, qty, aid, next_up]: every open listing of a reagent at
               scan t, qty = units left then, next_up = still open at the next scan (False at the
               last scan: its future is unknown, so it can't be counted as bought)
  vendor_only  reagents never listed on the house in the window (bought from a vendor, or unknown)

Unlike build.py's book (cheapest 40 listings, up to 3x the floor), nothing is cut off: a batch of
ten Ironfeather Shoulders needs 800 Ironfeathers.
"""
import argparse, json, os, pickle, sqlite3, time
import numpy as np, pandas as pd


def connect(db):
    """A path, or a ready URI such as file:x.db?immutable=1. immutable=1 ignores the -wal file, so a
    copy with unwritten WAL pages is refused rather than read short."""
    uri = db if db.startswith('file:') else f'file:{db}?mode=ro'
    if 'mode=' not in uri and 'immutable=' not in uri:
        uri += ('&' if '?' in uri else '?') + 'mode=ro'
    path = uri[len('file:'):].split('?')[0]
    if 'immutable=1' in uri and os.path.exists(path + '-wal') and os.path.getsize(path + '-wal') > 0:
        raise SystemExit(f'{path}-wal is not empty and immutable=1 would ignore it: '
                         f'run sqlite3 {path} "PRAGMA wal_checkpoint(TRUNCATE)" first')
    return sqlite3.connect(uri, uri=True)


def build(db_uri, items, house):
    db = connect(db_uri)
    ids = ','.join(str(int(i)) for i in sorted(items)) or '0'
    T = np.array(sorted(pd.read_sql(f"""select distinct coalesce(nullif(last_modified,0), fetched_at) t
        from snapshot where house_id={house} and kind='commodity'""", db).t))
    a = pd.read_sql(f"""select auction_id aid, item_id item, unit_price price, qty_first, first_seen, last_seen,
        closed_at from auction where house_id={house} and kind='commodity' and unit_price>0
        and item_id in ({ids})""", db)
    se = pd.read_sql(f"""select auction_id aid, ts, units from sale_event
        where house_id={house} and kind='commodity' and item_id in ({ids})""", db).sort_values('ts')
    db.close()
    # last_seen is written only when an auction changes or closes: one still open was seen in
    # every scan since, up to the latest.
    if len(T):
        a.loc[a.closed_at.isna(), 'last_seen'] = T[-1]
    parts = []
    for i, t in enumerate(T):
        op = a[(a.first_seen <= t) & (a.last_seen >= t)]
        sold = se[se.ts <= t].groupby('aid').units.sum()
        qty = op.qty_first.values - sold.reindex(op.aid.values).fillna(0).values
        nxt = T[i + 1] if i + 1 < len(T) else None
        nu = (op.last_seen.values >= nxt) if nxt is not None else np.zeros(len(op), bool)
        df = pd.DataFrame({'t': t, 'item': op.item.values, 'price': op.price.values, 'qty': qty,
                           'aid': op.aid.values, 'next_up': nu})
        parts.append(df[df.qty > 0])
    cols = ['t', 'item', 'price', 'qty', 'aid', 'next_up']
    book = pd.concat(parts, ignore_index=True) if parts else pd.DataFrame(columns=cols)
    book = book.sort_values(['t', 'item', 'price'], kind='stable').reset_index(drop=True)
    return dict(T=T, book=book, vendor_only=set(items) - set(a.item.unique()))


def reagents(recipes):
    return {g['item'] for r in recipes for g in (r['reagents'] or [])}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('-db', default='data/ahc.db')
    ap.add_argument('-recipes', default='research/cache_craft/recipes.json')
    ap.add_argument('-out', default='research/cache_craft/book113.pkl')
    ap.add_argument('-house', type=int, default=113)
    o = ap.parse_args()
    t0 = time.time()
    items = reagents(json.load(open(o.recipes)))
    r = build(o.db, items, o.house)
    os.makedirs(os.path.dirname(o.out), exist_ok=True)
    with open(o.out, 'wb') as fh:
        pickle.dump(r, fh, protocol=pickle.HIGHEST_PROTOCOL)
    print(f"{len(r['T'])} scans, {len(items)} reagents ({len(r['vendor_only'])} never listed), "
          f"{len(r['book'])} listing rows, {time.time() - t0:.0f}s -> {o.out}")


if __name__ == '__main__':
    main()
