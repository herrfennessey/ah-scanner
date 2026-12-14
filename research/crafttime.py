"""When to craft: is buying a recipe's whole batch cheap right now, against its own last 7 days?

    research/.venv/bin/python research/crafttime.py

Every cost here is a whole batch bought at one scan: no reagent is ever timed alone (partial
materials are dead weight). See docs/superpowers/specs/2026-12-14-craft-timing-design.md.
"""
import math
import numpy as np, pandas as pd

H, D = 3600, 86400
WINDOW = 7 * D


class _Book:
    """One scan's listings that can really be bought (still up at the next scan), cheapest first,
    consumed as a batch takes them."""

    def __init__(self, book_t):
        b = book_t[book_t.next_up.astype(bool)] if len(book_t) else book_t
        self.lv = {}
        for item, g in b.groupby('item', sort=False):
            g = g.sort_values('price', kind='stable')
            self.lv[int(item)] = [[float(p), float(q)] for p, q in zip(g.price, g.qty)]

    def copy(self):
        """Shallow: take() replaces an item's levels rather than changing them, so copies share
        the untouched ones."""
        c = _Book.__new__(_Book)
        c.lv = dict(self.lv)
        return c

    def take(self, item, units):
        """Cost of `units` of item, or None when the listings run out (nothing taken then)."""
        lv, cost, left, used = self.lv.get(item, []), 0.0, units, 0
        for p, q in lv:
            k = min(q, left)
            cost += k * p; left -= k; used += 1
            if left <= 0:
                break
        if left > 0:
            return None
        new = [l[:] for l in lv[used - 1:]]
        new[0][1] -= units - sum(q for _, q in lv[:used - 1])
        self.lv[item] = [l for l in new if l[1] > 0]
        return cost


def _need(bk, item, units, by_item, vendor_only, path):
    """Cost of `units` of item from bk: bought, or (for a catalogued product) crafted from its own
    reagents at this same scan, whichever is cheaper. Returns (cost, bk after) or (None, bk)."""
    # vendor_only (never listed on the house) gets no free pass: nothing on record says a vendor
    # sells it, so unless it can be crafted the batch is not buyable (spec anti-goal).
    best = None
    b1 = bk.copy()
    c = b1.take(item, units)
    if c is not None:
        best = (c, b1)
    r = by_item.get(item)
    if r is not None and item not in path:
        b2 = bk.copy()
        c2 = _craft(b2, r, math.ceil(units / max(r.get('per', 1), 1)), by_item, vendor_only, path | {item})
        if c2 is not None and (best is None or c2 < best[0]):
            best = (c2, b2)
    return best if best is not None else (None, bk)


def _craft(bk, recipe, crafts, by_item, vendor_only, path):
    """Cost of `crafts` crafts of recipe, taking from bk in place; None when not buyable."""
    total = 0.0
    for g in recipe['reagents'] or []:
        c, nb = _need(bk, int(g['item']), g['qty'] * crafts, by_item, vendor_only, path)
        if c is None:
            return None
        bk.lv = nb.lv
        total += c
    return total


def batch_cost(book_t, recipe, n, by_item, vendor_only=frozenset()):
    """Copper to buy every reagent for n crafts at one scan, and whether the listings cover it.
    Catalogued intermediates cost min(buy, craft) at the same scan; a reagent that can be neither
    bought nor crafted makes the batch unbuyable. book_t may be a scan's rows or an already built _Book (left unchanged)."""
    bk = book_t.copy() if isinstance(book_t, _Book) else _Book(book_t)
    c = _craft(bk, recipe, n, by_item, set(vendor_only), {int(recipe['item'])})
    return (0.0, False) if c is None else (c, True)


def cut(costs, t, q, min_days=3):
    """q-th percentile of the buyable batch costs in [t - 7 d, t); None with under min_days of them."""
    w = costs[(costs.index >= t - WINDOW) & (costs.index < t)].dropna()
    if len(w) == 0 or w.index.max() - w.index.min() < min_days * D:
        return None
    return float(np.percentile(w.values, q))


def decide(costs, t, q, horizon_h=24):
    """When the rule buys a batch wanted at t, and at what cost: at the first scan in
    [t, t + horizon) whose cost is at or under its own cut (or at once without enough history),
    else at the horizon's last scan if buyable then; (None, None) when it never is."""
    w = costs[(costs.index >= t) & (costs.index < t + horizon_h * H)]
    for s, c in w.items():
        if np.isnan(c):
            continue
        k = cut(costs, s, q)
        if k is None or c <= k:
            return int(s), float(c)
    if len(w) and not np.isnan(w.iloc[-1]):
        return int(w.index[-1]), float(w.iloc[-1])
    return None, None


def _cuts(v, T, qs, min_days=3, window=WINDOW):
    """For each scan i, the q-th percentiles of the buyable costs in [T[i] - 7 d, T[i]) (rows i,
    columns qs); NaN where they span under min_days (no signal: buy when buyable)."""
    out = np.full((len(T), len(qs)), np.nan)
    lo = np.searchsorted(T, T - window, side='left')
    for i in range(len(T)):
        w = v[lo[i]:i]; tw = T[lo[i]:i]
        ok = ~np.isnan(w)
        if ok.sum() == 0 or tw[ok].max() - tw[ok].min() < min_days * D:
            continue
        out[i] = np.percentile(w[ok], qs)
    return out


def replay(costs, T, q_grid, split_ts, horizon_h=24, mult=1.0, window_d=7, min_days=3):
    """Rule vs buying at once, per recipe x q x half. Decision times run from 7 days after the
    first scan to 24 h before the last; a time whose batch isn't buyable then is skipped (the
    baseline can't craft either). Same rule as decide(), vectorised over the scans. mult > 1 turns
    it into a spike guard: buy unless the cost is over mult x the q-th percentile. window_d is the
    look-back the percentile is taken over (decision times still start 7 days in, so windows compare
    on the same decisions); min_days the history it needs before it says anything.
    Savings: mean_saving_pct (the pre-registered per-decision mean), gold_saving_pct (gold saved /
    gold the baseline spent) and log_saving_pct (mean of log(base / paid), symmetric in gains and
    losses)."""
    T = np.asarray(T)
    dec = np.where((T >= T[0] + WINDOW) & (T <= T[-1] - horizon_h * H))[0]
    hend = np.searchsorted(T, T + horizon_h * H, side='left') - 1  # last scan inside [t, t + h)
    rows = []
    for rid, s in costs.items():
        v = s.reindex(T).to_numpy(float)
        cuts = _cuts(v, T, q_grid, min_days, window_d * D)
        buy = ~np.isnan(v)
        for qi, q in enumerate(q_grid):
            k = cuts[:, qi]
            ok = buy & (np.isnan(k) | (v <= np.where(np.isnan(k), np.inf, k * mult)))
            nxt = np.full(len(T) + 1, len(T)); 
            for i in range(len(T) - 1, -1, -1):
                nxt[i] = i if ok[i] else nxt[i + 1]
            for half in ('train', 'test'):
                d = dec[(T[dec] < split_ts) if half == 'train' else (T[dec] >= split_ts)]
                sav, base, paid, n, miss, skip = [], [], [], 0, 0, 0
                for i in d:
                    if not buy[i]:
                        skip += 1; continue
                    n += 1
                    j = nxt[i]
                    if j > hend[i]:
                        j = hend[i] if buy[hend[i]] else -1
                    if j < 0:
                        miss += 1
                    else:
                        sav.append((v[i] - v[j]) / v[i] * 100 if v[i] > 0 else 0.0)
                        base.append(v[i]); paid.append(v[j])
                rows.append(dict(recipe=rid, q=q, half=half, decisions=n, skipped=skip, missed=miss,
                                 mean_saving_pct=float(np.mean(sav)) if sav else np.nan,
                                 gold_saving_pct=float((sum(base) - sum(paid)) / sum(base) * 100) if base else np.nan,
                                 log_saving_pct=float(np.mean(np.log(np.array(base) / np.array(paid))) * 100) if base else np.nan))
    return pd.DataFrame(rows)


# ---- the replay run (pre-registered in the plan: q grid, split, gate) ----

Q_GRID = [10, 20, 30, 50]
SPLIT = int(pd.Timestamp('2026-11-28', tz='Europe/Berlin').timestamp())
GATE_MEDIAN, GATE_SHARE = 3.0, 2 / 3
NAMED = {252487: 'Mystic Rugged Armor Kit', 15067: 'Ironfeather Shoulders'}


def berlin_block(ts):
    return (pd.to_datetime(np.asarray(ts), unit='s', utc=True).tz_convert('Europe/Berlin').hour // 3).to_numpy()


def candidates(recipes, vendor_only):
    """Recipes worth timing: a product that can be sold (not BoP), at least one reagent on the AH."""
    out = {}
    for r in recipes:
        regs = [g['item'] for g in r['reagents'] or []]
        if r.get('bop') or not regs or all(i in vendor_only for i in regs) or r['item'] in out:
            continue
        out[r['item']] = r
    return out


def costs_by_recipe(cache, recipes, n, by_item):
    """Batch cost for n crafts per recipe (keyed by product item) at every scan; NaN = not buyable."""
    T, vend = cache['T'], cache['vendor_only']
    by_t = dict(tuple(cache['book'].groupby('t', sort=False)))
    out = {k: np.full(len(T), np.nan) for k in recipes}
    for i, t in enumerate(T):
        bk = _Book(by_t.get(t, cache['book'].iloc[:0]))
        for k, r in recipes.items():
            c, ok = batch_cost(bk, r, n, by_item, vend)
            if ok and c > 0:
                out[k][i] = c
    return {k: pd.Series(v, index=T) for k, v in out.items()}


def fixed_wait_saving(costs, T, split_ts, wait_h=12, horizon_h=24):
    """Median across recipes of the mean log saving from simply buying wait_h later (test half): how
    much of the rule's saving a drifting market would give anyway."""
    T = np.asarray(T)
    dec = np.where((T >= T[0] + WINDOW) & (T <= T[-1] - horizon_h * H) & (T >= split_ts))[0]
    j = np.searchsorted(T, T[dec] + wait_h * H, side='left').clip(max=len(T) - 1)
    meds = []
    for s in costs.values():
        v = s.reindex(T).to_numpy(float)
        a, b = v[dec], v[j]
        ok = ~np.isnan(a) & ~np.isnan(b) & (a > 0) & (b > 0)
        if ok.any():
            meds.append(np.mean(np.log(a[ok] / b[ok])) * 100)  # log: no skew from capped gains
    return float(np.median(meds)) if meds else np.nan


def gate(res, q):
    t = res[(res.q == q) & (res.half == 'test') & (res.decisions > 0)].dropna(subset=['mean_saving_pct'])
    med = float(t.mean_saving_pct.median()) if len(t) else np.nan
    share = float((t.mean_saving_pct >= 0).mean()) if len(t) else np.nan
    miss = t.missed.sum() / max(t.decisions.sum(), 1)
    return med, share, miss, len(t)


def extra(res, q):
    """Report-only medians across recipes: gold-weighted and log savings."""
    t = res[(res.q == q) & (res.half == 'test') & (res.decisions > 0)].dropna(subset=['mean_saving_pct'])
    return float(t.gold_saving_pct.median()), float(t.log_saving_pct.median())


def cheapest_blocks(s, split):
    """Berlin 3 h block with the lowest median buyable cost, in train and in test."""
    b = s.dropna()
    if b.empty:
        return None, None
    blk = pd.Series(berlin_block(b.index), index=b.index)
    tr, te = b[b.index < split], b[b.index >= split]
    f = lambda x: int(x.groupby(blk[x.index]).median().idxmin()) if len(x) else None
    return f(tr), f(te)


def vendor_price(meta, item):
    """The item's vendor sell price, or None when the item table doesn't know it (never guessed:
    the deposit depends on it)."""
    v = meta.sell_price.get(item)
    return None if v is None or (isinstance(v, float) and math.isnan(v)) else int(v)


def sell_side(cache_dir, buys, lookback=7):
    """Commodity products crafted at the rule's buy time: post at once vs the sellhold schedule.
    buys: [(item, t, lot)]. Returns per-unit nets (now, wait) averaged, and how many were scored."""
    import pickle, sellhold as sh
    items_meta = pd.read_pickle(f'{cache_dir}/items.pkl')
    d = pickle.load(open(f'{cache_dir}/113.pkl', 'rb'))
    T = np.array(sorted(d['T']))
    prods = sorted({b[0] for b in buys})
    F = d['feat'][['floor', 'listed']].reset_index(); F.columns = ['t', 'item', 'floor', 'listed']
    F = F[F.item.isin(prods)].copy(); F['blk'] = sh.berlin_block(F.t)
    fills = d['fills'][d['fills'].item.isin(prods)].copy(); fills['blk'] = sh.berlin_block(fills.ts)
    fb = {i: (g.ts.to_numpy(), g.price.to_numpy(float), g.units.to_numpy(float)) for i, g in fills.sort_values('ts').groupby('item')}
    Fi = F.set_index(['t', 'item']); floor_at, listed_at = Fi.floor.to_dict(), Fi.listed.to_dict()
    rows, unknown = [], set()
    for item, t, lot in buys:
        k0 = np.searchsorted(T, t, side='left')
        if item not in fb or k0 >= len(T):
            continue
        t = T[k0]
        fl = floor_at.get((t, item), 0)
        if not fl:
            continue
        vp = vendor_price(items_meta, item)
        if vp is None:
            unknown.add(item); continue
        typ, lst, sold = sh.stats_at(F, fills, [item], t, lookback)
        dep = 3 * sh.DEPOSIT_RATE * vp
        end = lambda x: T[min(np.searchsorted(T, x + 24 * H), len(T) - 1)]
        a, _ = sh.sell(fb[item], t, fl - 1, lot, floor_at.get((end(t), item), fl), sh.CUT[113], dep)
        sc = sh.schedule(typ.loc[item], lst.loc[item], sold.loc[item], fl, listed_at.get((t, item), 0), t, 0.03)
        if sc is None:
            continue
        start, s = sc
        j = int(np.argmax(s)) if s.any() else sh.HOURS
        b = a
        if j > 0:
            k = np.searchsorted(T, start + j * H)
            if k >= len(T):
                continue
            tp = T[k]; fp = floor_at.get((tp, item), 0) or fl
            b, _ = sh.sell(fb[item], tp, fp - 1, lot, floor_at.get((end(tp), item), fp), sh.CUT[113], dep)
        rows.append((item, a, b))
    r = pd.DataFrame(rows, columns=['item', 'now', 'wait'])
    r.attrs['unknown_vendor'] = sorted(unknown)
    return r


def main():
    import argparse, json, os, pickle
    ap = argparse.ArgumentParser()
    ap.add_argument('-craft', default='research/cache_craft')
    ap.add_argument('-cache', default='research/cache_fresh')
    o = ap.parse_args()
    recipes = json.load(open(f'{o.craft}/recipes.json'))
    cache = pickle.load(open(f'{o.craft}/book113.pkl', 'rb'))
    by_item = {}
    for r in recipes:
        by_item.setdefault(r['item'], r)
    cand = candidates(recipes, cache['vendor_only'])
    T = np.asarray(cache['T'])
    print(f'{len(cand)} recipes timed; scans {len(T)}; split {pd.Timestamp(SPLIT, unit="s", tz="Europe/Berlin")}')
    allres, q_star, costs10 = [], None, None
    for n in (10, 20):
        costs = costs_by_recipe(cache, cand, n, by_item)
        never = [k for k, v in costs.items() if v.isna().all()]
        costs = {k: v for k, v in costs.items() if k not in never}
        print(f'\nn={n}: {len(never)} recipes never buyable (a reagent never listed and not craftable), '
              f'{len(costs)} timed')
        res = replay(costs, T, Q_GRID, SPLIT)
        res['n'] = n
        allres.append(res)
        if n == 10:
            costs10 = costs
            tr = res[(res.half == 'train') & (res.decisions > 0)].dropna(subset=['mean_saving_pct'])
            by_q = tr.groupby('q').mean_saving_pct.median()
            print('\ntrain median saving % by q (n=10):', by_q.round(2).to_dict())
            q_star = int(by_q.idxmax())
            print(f'chosen q = {q_star}')
        med, share, miss, k = gate(res, q_star)
        verdict = 'SHIP' if med >= GATE_MEDIAN and share >= GATE_SHARE else 'NO SHIP'
        print(f'\nn={n} test half, q={q_star}: {k} recipes, median saving {med:.2f}%, '
              f'no worse than buying at once for {share:.0%}, missed {miss:.1%} of decisions -> {verdict}'
              + ('' if n == 10 else ' (sensitivity, not the gate)'))
        for q in Q_GRID:
            m2, s2, mi2, _ = gate(res, q)
            g2, l2 = extra(res, q)
            print(f'   q={q}: median {m2:.2f}%, share {s2:.0%}, missed {mi2:.1%}; '
                  f'report only: gold-weighted {g2:.2f}%, log {l2:.2f}%')
        if n == 10:
            for wd, md in ((3, 1), (3, 2), (5, 2)):
                r3 = replay(costs, T, [q_star], SPLIT, window_d=wd, min_days=md)
                m4, s4, mi4, _ = gate(r3, q_star)
                g4, l4 = extra(r3, q_star)
                print(f'   window {wd} d (needs {md} d), q={q_star}: median {m4:.2f}%, share {s4:.0%}, '
                      f'missed {mi4:.1%}; gold-weighted {g4:.2f}%, log {l4:.2f}%')
                if wd == 3 and md == 1:
                    for k, name in NAMED.items():
                        if k in costs:
                            rr = r3[(r3.recipe == k) & (r3.half == 'test')].iloc[0]
                            print(f'      {name}: {rr.mean_saving_pct:.2f}% (gold {rr.gold_saving_pct:.2f}%)')
            sg = replay(costs, T, [50], SPLIT, mult=1.5)
            m3, s3, mi3, _ = gate(sg, 50)
            g3, l3 = extra(sg, 50)
            print(f'   spike guard (buy unless over 1.5x the weekly median): median {m3:.2f}%, share {s3:.0%}, '
                  f'missed {mi3:.1%}; gold-weighted {g3:.2f}%, log {l3:.2f}%')
    res = pd.concat(allres, ignore_index=True)
    os.makedirs(o.craft, exist_ok=True)
    res.to_csv(f'{o.craft}/results.csv', index=False)

    print(f'\ndrift check (test half, n=10): buying 12 h later regardless saves a median '
          f'{fixed_wait_saving(costs10, T, SPLIT):.2f}% (log; near 0 = no trend for waiting to ride)')

    stable = []
    for k, s in costs10.items():
        a, b = cheapest_blocks(s, SPLIT)
        if a is not None and b is not None:
            stable.append(a == b)
    print(f'\ncheapest Berlin 3 h block the same in train and test: {np.mean(stable):.0%} of {len(stable)} recipes')

    print('\nnamed recipes (n=10, test half):')
    for k, name in NAMED.items():
        if k not in costs10:
            print(f'  {name}: not timed'); continue
        r = res[(res.recipe == k) & (res.n == 10) & (res.q == q_star) & (res.half == 'test')].iloc[0]
        s = costs10[k]
        a, b = cheapest_blocks(s, SPLIT)
        bl = lambda x: 'n/a' if x is None else f'{x * 3:02d}-{x * 3 + 3:02d}'
        print(f'  {name}: saving {r.mean_saving_pct:.2f}% over {r.decisions} decisions, missed {r.missed}, '
              f'skipped {r.skipped}; batch median {s.median() / 1e4:.1f}g (min {s.min() / 1e4:.1f}g, '
              f'max {s.max() / 1e4:.1f}g); cheapest block train {bl(a)} test {bl(b)}; '
              f'buyable {s.notna().mean():.0%} of scans')

    if os.path.exists(f'{o.cache}/113.pkl'):
        buys = []
        dec = T[(T >= max(SPLIT, T[0] + WINDOW)) & (T <= T[-1] - 24 * H)]
        prods = set(pd.read_pickle(f'{o.cache}/113.pkl')['fills'].item.unique())
        for k, s in costs10.items():
            if k not in prods:
                continue
            per = cand[k].get('per', 1) or 1
            for t in dec[::6]:  # every 6th decision time keeps it quick
                if np.isnan(s.get(t, np.nan)):
                    continue
                bt, _ = decide(s, t, q_star)
                if bt is not None:
                    buys.append((k, bt, 10 * per))
        r = sell_side(o.cache, buys)
        if len(r):
            g = r.groupby('item')[['now', 'wait']].mean()
            print(f'\nsell side (commodity products, {len(g)} items, {len(r)} crafted lots; lookback 7 d, not a gate):'
                  f' per unit net post-at-once {r.now.mean() / 1e4:.4f}g vs on schedule {r.wait.mean() / 1e4:.4f}g;'
                  f' schedule better for {(g.wait > g.now).mean():.0%} of items')
            if r.attrs['unknown_vendor']:
                print(f"  skipped (no vendor price, so no deposit): {r.attrs['unknown_vendor']}")
            for k, name in NAMED.items():
                if k in g.index:
                    print(f'  {name}: now {g.at[k, "now"] / 1e4:.2f}g, schedule {g.at[k, "wait"] / 1e4:.2f}g per unit')
    else:
        print(f'\n(no {o.cache}/113.pkl: sell side skipped)')


if __name__ == '__main__':
    main()
