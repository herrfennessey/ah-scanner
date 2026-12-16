"""Blackwater -> Horde quick flips: do busy trade goods deserve a lower minimum return and a
fresher resale price than the planner's flat 20% over the 24 h median paid?

    research/.venv/bin/python research/quickflip.py -cache research/cache_dec

Rule fixed before running: choose the quick variant with the most gold per day on the train half;
it passes only if on the test half it beats the current rule in the base case, with half the
demand, and with certain fills only.
"""
import argparse
import itertools
from dataclasses import replace

import numpy as np
import pandas as pd

from harness import H, Market, Order, Rules, run, split_ts, summary

BW, HORDE = 116, 113


def paid(m, item, t, hours):
    """Prices and units bought on Horde in the hours before t (nothing at or after t)."""
    fb = m.h[HORDE]['fills_by'].get(item)
    if fb is None:
        return np.array([]), np.array([])
    i, j = np.searchsorted(fb[0], [t - hours * H, t], side='left')
    return fb[1][i:j], fb[2][i:j]


def wmedian(p, u):
    o = np.argsort(p, kind='stable')
    c = np.cumsum(u[o])
    return p[o][np.searchsorted(c, c[-1] / 2)]


def resale(m, item, t, floor, med24, fresh):
    """List price: under the Horde floor, at most what buyers paid (24 h median, or the last 3 h
    when at least 5 purchases show it)."""
    ref = med24
    if fresh:
        p, u = paid(m, item, t, 3)
        if len(p) >= 5:
            ref = wmedian(p, u)
    return min(floor - 1, ref)


def make(quick=None, fresh=False, busy_only=True, busy_n=50, min_profit_g=1.0, load_h=None):
    """quick=None: the current rule for everything (20% over the 24 h median). Otherwise items in
    scope use `quick` as the minimum return, and `fresh` pricing; the rest keep the current rule.
    load_h: carry at most what Horde bought at the resale price in that many hours (exploratory,
    added after the registered run)."""
    def strat(ctx):
        hf, bf = ctx.feat(HORDE), ctx.feat(BW)
        if hf is None or bf is None:
            return []
        j = hf[['floor', 'med24', 'paid24_n']].join(bf[['floor']].rename(columns={'floor': 'bfloor'}), how='inner')
        j = j[(j.paid24_n >= 5) & j.med24.notna()]
        j = j[j.bfloor < j.floor]
        bk = ctx.book(BW)
        books = dict(tuple(bk[bk.item.isin(j.index)].groupby('item')))
        cls = ctx.items['class']
        out = []
        for item, r in j.iterrows():
            q = quick is not None and (not busy_only or (cls.get(item) == 'Trade Goods' and r.paid24_n >= busy_n))
            roi = quick if q else 0.20
            P = resale(ctx.m, item, ctx.t, r.floor, r.med24, q and fresh)
            net = P * 0.95 - ctx.deposit_unit(item, HORDE)
            maxp = net / (1 + roi)
            if r.bfloor > maxp or item not in books:
                continue
            # Size: half the units bought at this price or more over 48 h, one day's worth.
            p, u = paid(ctx.m, item, ctx.t, 48)
            cap = int(u[p >= P].sum() / 2)
            if q and load_h:
                p, u = paid(ctx.m, item, ctx.t, load_h)
                cap = min(cap, int(u[p >= P].sum()))
            p12, _ = paid(ctx.m, item, ctx.t, 12)
            if cap < 1 or (p12 >= P).sum() < 2:
                continue
            lots = books[item]
            lots = lots[lots.price <= maxp]
            take = np.minimum(lots.qty.values, np.maximum(0, cap - np.r_[0, np.cumsum(lots.qty.values)[:-1]]))
            exp = (take * (net - lots.price.values)).sum()
            if exp < min_profit_g * 1e4:
                continue
            out.append((exp, Order(item, BW, HORDE, P, maxp, cap, tag='quick' if q else 'current')))
        return [o for _, o in sorted(out, key=lambda x: -x[0])]
    return strat


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('-cache', default='research/cache')
    a = ap.parse_args()
    m = Market(a.cache, houses=(HORDE, BW))
    rules = Rules(budget=800, every_h=3, window_h=24, relist_h=8, max_item_frac=0.4)
    split = split_ts(m, rules)
    print('data', *pd.to_datetime([m.start, split, m.end], unit='s'))
    variants = {'current': {}}
    for q, f, b in itertools.product((0.20, 0.10, 0.05), (False, True), (True, False)):
        if q == 0.20 and not f:
            continue
        variants[f"{q:.0%} {'3h' if f else '24h'} {'busy goods' if b else 'all'}"] = dict(quick=q, fresh=f, busy_only=b)
    halves = {'train': dict(t_to=split - rules.window_h * H), 'test': dict(t_from=split)}

    def table(names, part, **ov):
        rows = []
        for n in names:
            led = run(m, make(**variants[n]), replace(rules, **halves[part], **ov), n)
            s = summary(led, n)
            if len(led):
                s['roi'] = led.pnl_half.sum() / led.cost.sum()
            rows.append(s)
        c = ['positions', 'turnover_g', 'g_day_zero', 'g_day_half', 'roi', 'unit_sell', 'losing', 'worst_g', 'med_hours']
        return pd.DataFrame(rows).set_index('label')[c].round(3)

    tr = table(variants, 'train')
    print('\ntrain\n' + tr.to_string())
    best = tr.drop('current').g_day_half.idxmax()
    print('\nchosen on train:', best)
    print('\ntest (all, for reference)\n' + table(variants, 'test').to_string())
    ok = True
    for label, ov in {'base': {}, 'half demand': dict(share=0.5), 'certain fills only': dict(certain_only=True),
                      '3 h to post': dict(post_delay_h=3)}.items():
        t = table(['current', best], 'test', **ov)
        print(f'\ntest, {label}\n' + t.to_string())
        if label != '3 h to post':
            ok &= t.g_day_half[best] > t.g_day_half['current']
    print('\nverdict:', 'PASS' if ok else 'FAIL')


if __name__ == '__main__':
    main()
