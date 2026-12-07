"""Scores the in-game addon's sell/hold schedule (report.PlanAddon) against posting at once.

    research/.venv/bin/python research/sellhold.py [-cache research/cache] [-lookback 14]

At every scan, for the most-bought commodities on Horde and Blackwater, the schedule is rebuilt
from the past only (median floor per Berlin 3 h block, units bought per block, the supply-surge
hold on the current hour), as PlanAddon does. Two ways to sell one lot (5% of a day's buying) are
then scored on what buyers really paid afterwards:

  now   post at once at the floor - 1c
  wait  post at the schedule's next 'S' hour at that hour's floor - 1c

A lot fills only from later purchases at >= its price within 24 h of posting. The deposit (24 h) is
lost on unsold units, which are then valued at half the floor after the cut (the harness's "half").
Results are per unit, split into the first and second half of the check times: choose a tolerance
on the first half, read it on the second.
"""
import argparse, os, pickle
import numpy as np, pandas as pd

H = 3600
CUT = {113: 0.05, 116: 0.15}
DEP_MULT = {113: 1.0, 116: 5.0}
DEPOSIT_RATE, AMBIG = 0.20, 0.25
BLOCK_H, NB, HOURS = 3, 8, 48
TOP, LOT_FRAC, RECOMPUTE_H = 200, 0.05, 6


def berlin_block(ts):
    return (pd.to_datetime(np.asarray(ts), unit='s', utc=True).tz_convert('Europe/Berlin').hour // BLOCK_H).to_numpy()


def stats_at(F, fills, items, r, lookback):
    """Per item: usual floor, usual listed and units bought a day per block, from [r-lookback, r)."""
    w = F[(F.t >= r - lookback * 86400) & (F.t < r)]
    typ = w[w.floor > 0].groupby(['item', 'blk']).floor.median().unstack().reindex(index=items, columns=range(NB))
    lst = w.groupby(['item', 'blk']).listed.median().unstack().reindex(index=items, columns=range(NB))
    days = w.groupby('blk').t.apply(lambda s: pd.to_datetime(s, unit='s', utc=True).dt.tz_convert('Europe/Berlin').dt.date.nunique())
    fw = fills[(fills.ts >= r - lookback * 86400) & (fills.ts < r)]
    sold = fw.assign(u=np.where(fw.certain, fw.units, AMBIG * fw.units)).groupby(['item', 'blk']).u.sum().unstack()
    sold = sold.reindex(index=items, columns=range(NB)).fillna(0).div(days.reindex(range(NB)).replace(0, np.nan), axis=1).fillna(0)
    return typ.fillna(0), lst.fillna(0), sold


def schedule(typ, lst, sold, floor, listed, t, tol):
    """The PlanAddon rule for one item: 'S'/'H' for the 48 hours from t's hour."""
    start = t - t % H
    blks = berlin_block(start + np.arange(HOURS) * H)
    mx = typ.max()
    if mx <= 0:
        return None
    ok = (typ > 0) & (sold > 0) & (typ >= (1 - tol) * mx)
    s = ok[blks].to_numpy().copy()
    b0 = blks[0]
    if floor > 0 and typ[b0] > 0 and lst[b0] > 0 and floor < 0.8 * typ[b0] and listed > 1.5 * lst[b0]:
        s[0] = False
    return start, s


def sell(fb, post, price, lot, floor_end, cut, dep):
    """Net per unit of a lot posted at `post` for `price`, filled by later real purchases."""
    ts, pr, un = fb
    i0, i1 = np.searchsorted(ts, post, side='right'), np.searchsorted(ts, post + 24 * H, side='right')
    m = pr[i0:i1] >= price
    sold = min(lot, un[i0:i1][m].sum())
    rest = lot - sold
    return (sold * price * (1 - cut) - rest * dep + rest * 0.5 * floor_end * (1 - cut)) / lot, sold / lot


def run(cache, lookback, tols):
    items_meta = pd.read_pickle(f'{cache}/items.pkl')
    rows = []
    for h in (113, 116):
        d = pickle.load(open(f'{cache}/{h}.pkl', 'rb'))
        T = np.array(sorted(d['T']))
        F = d['feat'][['floor', 'listed']].reset_index()
        F.columns = ['t', 'item', 'floor', 'listed']
        fills = d['fills'].copy()
        top = fills.groupby('item').units.sum().nlargest(TOP).index
        F = F[F.item.isin(top)].copy()
        F['blk'] = berlin_block(F.t)
        fills = fills[fills.item.isin(top)].copy()
        fills['blk'] = berlin_block(fills.ts)
        fb = {i: (g.ts.to_numpy(), g.price.to_numpy(float), g.units.to_numpy(float)) for i, g in fills.sort_values('ts').groupby('item')}
        Fi = F.set_index(['t', 'item'])
        floor_at = Fi.floor.to_dict()
        listed_at = Fi.listed.to_dict()
        checks = T[(T >= T[0] + lookback * 86400) & (T <= T[-1] - 48 * H)]
        cut, mult = CUT[h], DEP_MULT[h]
        st, last_r = None, None
        for t in checks:
            if last_r is None or t - last_r >= RECOMPUTE_H * H - 300:
                st, last_r = stats_at(F, fills, top, t, lookback), t
            typ, lst, sold_d = st
            for item in top:
                fl = floor_at.get((t, item), 0)
                if not fl or item not in fb:
                    continue
                lot = max(1, round(LOT_FRAC * sold_d.loc[item].sum()))
                dep = 3 * DEPOSIT_RATE * (items_meta.sell_price.get(item, 0) or 0) * mult
                for tol in tols:
                    sc = schedule(typ.loc[item], lst.loc[item], sold_d.loc[item], fl, listed_at.get((t, item), 0), t, tol)
                    if sc is None:
                        continue
                    start, s = sc
                    j = int(np.argmax(s)) if s.any() else HOURS
                    end_now = T[min(np.searchsorted(T, t + 24 * H), len(T) - 1)]
                    a, a_st = sell(fb[item], t, fl - 1, lot, floor_at.get((end_now, item), fl), cut, dep)
                    if j == 0:
                        b, b_st, waited = a, a_st, 0
                    else:
                        k = np.searchsorted(T, start + j * H)
                        if k >= len(T):
                            continue
                        tp = T[k]
                        fp = floor_at.get((tp, item), 0) or fl
                        end_w = T[min(np.searchsorted(T, tp + 24 * H), len(T) - 1)]
                        b, b_st = sell(fb[item], tp, fp - 1, lot, floor_at.get((end_w, item), fp), cut, dep)
                        waited = (tp - t) / H
                    rows.append((h, t, item, tol, fl, a, b, a_st, b_st, waited))
    return pd.DataFrame(rows, columns=['house', 't', 'item', 'tol', 'floor', 'now', 'wait', 'now_st', 'wait_st', 'waited_h'])


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('-cache', default=os.path.join(os.path.dirname(os.path.abspath(__file__)), 'cache'))
    ap.add_argument('-lookback', type=float, default=14)
    o = ap.parse_args()
    tols = [0.0, 0.03, 0.05, 0.10, 1.0]
    df = run(o.cache, o.lookback, tols)
    mid = df.t.min() + (df.t.max() - df.t.min()) / 2
    df['half'] = np.where(df.t < mid, 'first', 'second')
    # Gain relative to the price, so cheap and dear items weigh the same.
    df['gain_pct'] = (df.wait - df.now) / df.floor * 100
    g = df.groupby(['house', 'tol', 'half']).agg(n=('now', 'size'), now_c=('now', 'mean'), wait_c=('wait', 'mean'),
                                                 gain_pct=('gain_pct', 'mean'), now_sold=('now_st', 'mean'),
                                                 wait_sold=('wait_st', 'mean'), waited_h=('waited_h', 'mean'))
    pd.set_option('display.width', 200)
    print(f'lookback {o.lookback:g} d, checks {pd.to_datetime(df.t.min(), unit="s")} .. {pd.to_datetime(df.t.max(), unit="s")}')
    print('copper per unit (now_c, wait_c), mean gain of waiting in % of the floor, share of the lot sold in 24 h')
    print(g.round(2).to_string())


if __name__ == '__main__':
    main()
