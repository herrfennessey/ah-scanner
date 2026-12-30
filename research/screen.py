"""Fast screen of trading ideas on the recent cache (build_recent.py): kill the bad ones cheaply.

    research/.venv/bin/python research/screen.py screen      # Dec 8-20, each idea alone, unlimited gold
    research/.venv/bin/python research/screen.py holdout a b # Dec 21-26, survivors only, shared gold

Fixed before running. An idea is dropped when, on the screen, it makes under 5 g/day, returns under
5% of the gold spent, or loses money with half the demand. At most 100 g goes into one item.
"""
import multiprocessing as mp, os, sys
from dataclasses import replace
import numpy as np, pandas as pd
from harness import H, Market, Order, Rules, run, summary
from quickflip import make as bw_to_h

HD, BW = 113, 116
CACHE = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'cache_recent')
G = 1e4
CAP = 100 * G
ts = lambda s: int(pd.Timestamp(s, tz='UTC').timestamp())
SCREEN = dict(t_from=ts('2026-12-08'), t_to=ts('2026-12-20'))
HOLD = dict(t_from=ts('2026-12-21'), t_to=ts('2026-12-27'))


class Past:
    """Per scan and item, from past scans only: usual floor (3 and 7 days), floor a day ago."""
    def __init__(self, m):
        self.u3, self.u7, self.d1, self.floor = {}, {}, {}, {}
        for h in (HD, BW):
            F = m.h[h]['feat'].floor.unstack()
            self.floor[h] = F
            self.u3[h] = F.rolling(72, min_periods=36).median()
            self.u7[h] = F.rolling(168, min_periods=72).median()
            self.d1[h] = F.shift(24)

    def at(self, tab, m, h, t):
        return getattr(self, tab)[h].loc[m.asof(h, t)]


def paid(m, h, item, t, hours):
    fb = m.h[h]['fills_by'].get(item)
    if fb is None: return np.zeros(0), np.zeros(0)
    i, j = np.searchsorted(fb[0], [t - hours * H, t])
    return fb[1][i:j], fb[2][i:j]


def order(ctx, item, buy, sell, P, roi, tag, lots, size_h=48, size_frac=0.5, recent_n=2, min_profit=1.0):
    """One sized order, or None: half the units bought at >= P over size_h, recent buyers as proof."""
    net = P * (1 - ctx.cut(sell)) - ctx.deposit_unit(item, sell)
    maxp = net / (1 + roi)
    lots = lots[lots.price <= maxp]
    if not len(lots): return None
    p, u = paid(ctx.m, sell, item, ctx.t, size_h)
    cap = int(u[p >= P].sum() * size_frac)
    p12, _ = paid(ctx.m, sell, item, ctx.t, 12)
    if cap < 1 or (p12 >= P).sum() < recent_n: return None
    q = lots.qty.values
    take = np.minimum(q, np.maximum(0, cap - np.r_[0, np.cumsum(q)[:-1]]))
    exp = (take * (net - lots.price.values)).sum()
    if exp < min_profit * G: return None
    return exp, Order(item, buy, sell, P, maxp, cap, CAP, tag=tag)


def ranked(xs):
    xs = sorted([x for x in xs if x], key=lambda x: -x[0])
    for e, o in xs: o.exp = e
    return [o for _, o in xs]


def top(k, *ss):
    """The k most profitable trades per visit over all the strategies, one per item and route."""
    def f(ctx):
        out = [o for s in ss for o in s(ctx) if ctx.holding(o.sell, o.item) == 0]
        return sorted(out, key=lambda o: -o.exp)[:k]
    return f


def books(ctx, h, items):
    b = ctx.book(h); b = b[b.item.isin(items)]
    return dict(tuple(b.groupby('item')))


def capped(s):
    def f(ctx):
        out = s(ctx)
        for o in out: o.max_gold = min(o.max_gold, CAP)
        return out
    return f


def spread(buy, sell, roi=0.2, price='current', size_frac=0.5, min_profit=1.0, recent_n=2, trend=-9, tag=''):
    """Cross-house. price: current = min(floor, 24 h median paid); p75 = 75th percentile paid over
    24 h, posted over the floor; usual = the 7-day usual floor when the floor is dumped under it."""
    def s(ctx):
        sf, bf = ctx.feat(sell), ctx.feat(buy)
        j = sf[['floor', 'med24', 'paid24_n']].join(bf.floor.rename('bf'), how='inner')
        j = j[(j.paid24_n >= 5) & (j.bf < j.floor * 1.6) & (sf.trend_med.reindex(j.index).fillna(0) > trend)]
        u7 = PAST.at('u7', ctx.m, sell, ctx.t)
        B = books(ctx, buy, j.index); out = []
        for i, r in j.iterrows():
            if i not in B: continue
            P = min(r.floor, r.med24)
            if price == 'p75':
                p, u = paid(ctx.m, sell, i, ctx.t, 24)
                if not len(p): continue
                o = np.argsort(p); c = np.cumsum(u[o])
                P = p[o][np.searchsorted(c, .75 * c[-1])]
            elif price == 'usual':
                x = u7.get(i, np.nan)
                if not (r.floor < .85 * x): continue
                P = .97 * x
            out.append(order(ctx, i, buy, sell, P, roi, tag, B[i], size_frac=size_frac, recent_n=recent_n, min_profit=min_profit))
        return ranked(out)
    return s


def dip(h, below, roi=0.15, cap_usual=True, min_profit=1.0, tag=''):
    """Same house: lots under `below` x the median paid, relisted at min(median paid, usual floor)."""
    def s(ctx):
        f = ctx.feat(h); f = f[(f.paid24_n >= 10) & (f.floor < below * f.med24)]
        u = PAST.at('u3', ctx.m, h, ctx.t); B = books(ctx, h, f.index); out = []
        for i, r in f.iterrows():
            P = min(r.med24, u.get(i, np.nan)) if cap_usual else r.med24
            if P > 0 and i in B: out.append(order(ctx, i, h, h, P, roi, tag, B[i], min_profit=min_profit))
        return ranked(out)
    return s


def ledge(h, min_profit=3.0, max_g=100, usual=1.02, sales24=50, bought12=10, gap=1.10, tag=''):
    """The shipped price reset (report.PlanResets) on the recorded book."""
    def s(ctx):
        f = ctx.feat(h); f = f[f.paid24_n >= sales24]
        u = PAST.at('u3', ctx.m, h, ctx.t); B = books(ctx, h, f.index); out = []
        for i in f.index:
            b = B.get(i)
            if b is None or len(b) < 2: continue
            lv = b.groupby('price').qty.sum(); p, q = lv.index.values.astype(float), lv.values
            dep = ctx.deposit_unit(i, h); cu, cc = np.cumsum(q), np.cumsum(p * q); pp, pu = paid(ctx.m, h, i, ctx.t, 12)
            best = None
            for k in range(len(p) - 1):
                if cc[k] > max_g * G: break
                at = p[k + 1]; prof = cu[k] * (at * (1 - ctx.cut(h)) - dep) - cc[k]
                if prof < min_profit * G or prof < .2 * cc[k] or at < gap * p[k] or at > usual * u.get(i, 0): continue
                ok = pp >= at
                if ok.sum() < bought12 or cu[k] > pu[ok].sum() or q[k + 1:][p[k + 1:] <= 1.05 * at].sum() < cu[k]: continue
                if best is None or prof > best[0]: best = (prof, Order(i, h, h, at, p[k], int(cu[k]), max_g * G, tag=tag))
            out.append(best)
        return ranked(out)
    return s


def swing(h, below, target=.95, roi=.25, trend=-.10, min_profit=2.0, tag=''):
    """Several-day hold: floor well under the 7-day usual, bought and listed near the usual."""
    def s(ctx):
        f = ctx.feat(h); u = PAST.at('u7', ctx.m, h, ctx.t).reindex(f.index)
        f = f.assign(u=u); f = f[(f.paid24_n >= 20) & (f.floor < below * f.u) & (f.trend_med > trend)]
        B = books(ctx, h, f.index)
        return ranked([order(ctx, i, h, h, target * r.u, roi, tag, B[i], size_h=96, size_frac=.25, recent_n=0, min_profit=min_profit) for i, r in f.iterrows() if i in B])
    return s


def momentum(h, up=1.15, ask=1.15, tag=''):
    """Buy what rose `up` in a day on real buying, list `ask` over the floor."""
    def s(ctx):
        f = ctx.feat(h); f = f.assign(d=PAST.at('d1', ctx.m, h, ctx.t).reindex(f.index))
        f = f[(f.paid24_n >= 30) & (f.floor > up * f.d) & (f.med24 > f.d)]
        B = books(ctx, h, f.index); out = []
        for i, r in f.iterrows():
            P = ask * r.floor; c = ctx.cut(h); maxp = 1.02 * r.floor
            if P * (1 - c) - ctx.deposit_unit(i, h) > maxp:
                out.append((r.paid24_n, Order(i, h, h, P, maxp, int(.1 * r.paid24_units), CAP, tag=tag)))
        return ranked(out)
    return s


def clock(h, buy_hours, delay, ratio=1.2, days=5, weekly=False, min_profit=1.0, tag=''):
    """Buy at the item's cheap time, post `delay` h later at that hour's usual price (last `days` days)."""
    def s(ctx):
        t0 = ctx.m.asof(h, ctx.t); hr = pd.Timestamp(ctx.t, unit='s', tz='UTC').tz_convert('Europe/Berlin').hour
        if hr not in buy_hours: return []
        F = PAST.floor[h]; idx = F.index.values
        rows = [np.searchsorted(idx, ctx.t + delay * H - d * 86400) for d in range(1 + delay // 24, days + 1 + delay // 24)]
        if weekly: rows = [np.searchsorted(idx, ctx.t + delay * H - d * 86400) for d in (7, 14)]
        rows = [k for k in rows if 0 < k and k < len(idx) and idx[k] <= t0]
        now = [np.searchsorted(idx, ctx.t - d * 86400) for d in range(1, days + 1)]
        if weekly: now = [k for k in (np.searchsorted(idx, ctx.t - d * 86400) for d in (7, 14)) if k > 0]
        if not rows or not now: return []
        late, early = F.iloc[rows].median(), F.iloc[now].median()
        f = ctx.feat(h); f = f.assign(l=late.reindex(f.index), e=early.reindex(f.index))
        f = f[(f.paid24_n >= 20) & (f.l > 1.05 * f.e) & (f.l > ratio * f.floor)]
        B = books(ctx, h, f.index)
        return ranked([order(ctx, i, h, h, .98 * r.l, .1, tag, B[i], recent_n=0, min_profit=min_profit) for i, r in f.iterrows() if i in B])
    return s


# A 5-day hold posts a 24 h listing four times before the relist: four deposits.
BASE = Rules(budget=500, every_h=4, warm_h=80, window_h=48, relist_h=24, max_item_frac=.2, relist_floor_frac=1.0,
             dep_rate=.6, refund=True, require_next=False)   # 24 h listings; bought right after the scan
D5 = dict(window_h=120, relist_h=96, dep_rate=2.4)
IDEAS = {   # name: (strategy, rule changes)
    'cur BW>H 20%':        (capped(bw_to_h()), {}),
    'cur ledge H':         (ledge(HD), {}),
    'BW>H roi 10%':        (spread(BW, HD, .10), {}),
    'BW>H roi 35%':        (spread(BW, HD, .35), {}),
    'BW>H roi 20% big':    (spread(BW, HD, .20, min_profit=3), {}),
    'BW>H double size':    (spread(BW, HD, .20, size_frac=1.0), {}),
    'BW>H ask p75':        (spread(BW, HD, .20, 'p75'), {}),
    'BW>H to usual 5d':    (spread(BW, HD, .30, 'usual', min_profit=2), D5),
    'H>BW 20%':            (spread(HD, BW, .20), {}),
    'H>BW 40%':            (spread(HD, BW, .40), {}),
    'H>BW ask p75':        (spread(HD, BW, .30, 'p75'), {}),
    'dip H <80%':          (dip(HD, .8), {}),
    'dip H <65%':          (dip(HD, .65, .3), {}),
    'dip BW <70%':         (dip(BW, .7, .2), {}),
    'ledge H loose':       (ledge(HD, 2, 100, 1.15, 25, 5), {}),
    'ledge BW':            (ledge(BW, 2, 100, 1.02, 25, 5), {}),
    'swing H <75% 5d':     (swing(HD, .75), D5),
    'swing H <60% 5d':     (swing(HD, .60, .85), D5),
    'swing BW <65% 5d':    (swing(BW, .65, .9, .3), D5),
    'swing H->85% 5d':     (swing(HD, .70, .85), D5),
    'momentum H':          (momentum(HD), {}),
    'momentum BW':         (momentum(BW, 1.2, 1.3), {}),
    'night>evening H':     (clock(HD, range(1, 9), 12), dict(post_delay_h=12)),
    'midweek>weekend H':   (clock(HD, range(0, 24), 72, weekly=True), dict(post_delay_h=72, window_h=120, relist_h=96, dep_rate=2.4)),
}


def both(*ss):
    """Several strategies sharing the gold, most expected profit per gold first within each."""
    return lambda ctx: [o for s in ss for o in s(ctx)]


_h = lambda roi, frac, mp, n=5, **k: spread(HD, BW, roi, size_frac=frac, min_profit=mp, recent_n=n, **k)
_b = lambda roi=.2, frac=.5, mp=1.0, **k: spread(BW, HD, roi, size_frac=frac, min_profit=mp, **k)
ROUND2 = {   # shared 500 g
    'cur BW>H':                 (_b(), {}),
    'BW>H 3g min':              (_b(mp=3), {}),
    'BW>H quarter size':        (_b(frac=.25), {}),
    'BW>H not falling':         (_b(trend=-.05), {}),
    'BW>H hourly visits':       (_b(), dict(every_h=1)),
    'BW>H 8 h visits':          (_b(), dict(every_h=8)),
    'H>BW 30% half n5 1g':      (_h(.3, .5, 1), {}),
    'H>BW 40% qtr n5 1g':       (_h(.4, .25, 1), {}),
    'H>BW 40% qtr n5 3g':       (_h(.4, .25, 3), {}),
    'H>BW 40% tenth n5 1g':     (_h(.4, .1, 1), {}),
    'H>BW 40% qtr n10 3g':      (_h(.4, .25, 3, 10), {}),
    'H>BW 60% qtr n5 1g':       (_h(.6, .25, 1), {}),
    'H>BW 40% qtr n5 2g flat':  (_h(.4, .25, 2, trend=-.05), {}),
    'both: BW>H + H>BW qtr 1g': (both(_b(), _h(.4, .25, 1)), {}),
    'both: BW>H + H>BW qtr 3g': (both(_b(), _h(.4, .25, 3)), {}),
    'both 3g min':              (both(_b(mp=3), _h(.4, .25, 3)), {}),
}
ROUND3 = {   # shared 500 g, at most k trades a visit
    f'{n} top{k}': (top(k, *ss), {}) for k in (3, 6) for n, ss in {
        'BW>H': [_b()], 'BW>H qtr': [_b(frac=.25)], 'H>BW tenth': [_h(.4, .1, 1)], 'H>BW qtr n10': [_h(.4, .25, 1, 10)],
        'both tenth': [_b(), _h(.4, .1, 1)], 'both qtr n10': [_b(), _h(.4, .25, 1, 10)]}.items()}
IDEAS.update(ROUND2); IDEAS.update(ROUND3)


def planner(style, k=None):
    """The Go planner's own proposals (ahc backtest -csv, path in $PLANNER_CSV), k best a visit."""
    def f(ctx):
        if not PLAN:
            d = pd.read_csv(os.environ['PLANNER_CSV'])
            d['scan'] = ctx.m.T[np.searchsorted(ctx.m.T, plan_ts(d), side='right') - 1]
            ids = {n: i for i, n in ctx.items.name.dropna().items()}
            d['iid'] = d['item'].map(ids)
            PLAN['d'] = d.dropna(subset='iid')
        d = PLAN['d']; d = d[(d['style'] == style) & (d.scan == ctx.t)].sort_values('expected', ascending=False)
        hs = dict(horde=HD, blackwater=BW); out = []
        for r in d.itertuples():
            o = Order(int(r.iid), hs[r.buy_house], hs[r.sell_house], r.sell_at, np.inf, r.units, min(r.cost * 1.02, CAP), tag=r.kind)
            if ctx.holding(o.sell, o.item) == 0: out.append(o)
        return out[:k]
    return f


PLAN = {}
plan_ts = lambda d: pd.to_datetime(d['at']).map(lambda x: int(x.timestamp())).values
for _s in ('casual', 'active'):
    for _k in (3, 6, None): IDEAS[f'planner {_s} ' + (f'top{_k}' if _k else 'all')] = (planner(_s, _k), {})


def one(a):
    name, period, label, ov = a
    s, r = IDEAS[name]
    led = run(M, s, replace(BASE, **{**r, **period, **ov}), name)
    x = summary(led, name); x['scenario'] = label
    if len(led):
        x['roi'] = led.pnl_half.sum() / led.cost.sum(); x['g_trade'] = led.pnl_half.mean() / G; x['trades_day'] = len(led) / x['days']
        d = led.groupby((led.t - period['t_from']) // 86400).pnl_half.sum() / G
        x['days_up'] = (d > 0).mean(); x['top_item'] = (led.groupby('item').pnl_half.sum() / G).max() / x['days']
    return x


COLS = ['g_day_half', 'g_day_floor', 'half_dem', 'late', 'roi', 'g_trade', 'trades_day', 'cost_trade', 'unit_sell', 'losing', 'days_up', 'top_item']


def main():
    global M, PAST
    M = Market(CACHE, houses=(HD, BW)); PAST = Past(M)
    mode = sys.argv[1]
    names = {'screen': [n for n in IDEAS if n not in ROUND2 and n not in ROUND3], 'round2': list(ROUND2), 'round3': list(ROUND3)}.get(mode, sys.argv[2:])
    inf = dict(budget=1e6, max_item_frac=1) if mode == 'screen' else {}
    period = HOLD if mode == 'holdout' else SCREEN
    if mode == 'holdout':   # everyone checks at the scans the planner's backtest planned on
        q = pd.read_csv(os.environ['PLANNER_CSV'])
        period = dict(period, at=tuple(np.unique(M.T[np.searchsorted(M.T, plan_ts(q), side='right') - 1])))
    jobs = [(n, period, l, {**inf, **o}) for n in names for l, o in (('base', {}), ('half', dict(share=.5)), ('late', dict(require_next=True)))]
    with mp.get_context('fork').Pool(7) as p: R = pd.DataFrame(p.map(one, jobs, chunksize=1))
    b = R[R.scenario == 'base'].set_index('label')
    for c, k in (('half_dem', 'half'), ('late', 'late')): b[c] = R[R.scenario == k].set_index('label').get('g_day_half')
    b['cost_trade'] = b.turnover_g / b.positions
    b['keep'] = (b.g_day_half >= 5) & (b.roi >= .05) & (b.half_dem > 0)
    pd.set_option('display.width', 250)
    b.to_csv(os.path.join(CACHE, f'{mode}.csv'))
    print(b.sort_values('g_day_half', ascending=False)[COLS + ['keep']].round(2).to_string())


if __name__ == '__main__': main()
