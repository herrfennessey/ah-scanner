"""Unit checks for crafttime. Run: research/.venv/bin/python research/crafttime_unit.py"""
import math, os, sys
import numpy as np, pandas as pd
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from crafttime import batch_cost, cut, decide, replay, _Book, vendor_price, fixed_wait_saving

H, D = 3600, 86400


def book(*rows):
    """rows: (item, price, qty[, next_up])"""
    return pd.DataFrame([dict(item=r[0], price=r[1], qty=r[2], next_up=r[3] if len(r) > 3 else True) for r in rows])


def rec(item, *reagents, per=1):
    return dict(name=str(item), item=item, per=per, reagents=[dict(item=i, qty=q) for i, q in reagents])


def test_walks_depth():
    r = rec(1, (8170, 5))
    assert batch_cost(book((8170, 5, 10), (8170, 7, 10)), r, 3, {}) == (85, True)


def test_missing_reagent_unbuyable():
    r = rec(1, (8170, 5), (4304, 1))
    assert batch_cost(book((8170, 5, 10)), r, 1, {})[1] is False


def test_next_up_only():
    r = rec(1, (8170, 5))
    assert batch_cost(book((8170, 5, 10, False), (8170, 7, 10)), r, 1, {}) == (35, True)


def test_never_listed_reagent_unbuyable():
    # an item never listed on the house is not free: nothing says a vendor sells it
    r = rec(1, (8170, 5), (274030, 1))
    assert batch_cost(book((8170, 5, 10)), r, 1, {}, vendor_only={274030}) == (0.0, False)


def test_unlisted_intermediate_crafted():
    # a catalogued intermediate never listed on the house is crafted, not priced at 0
    rugged = rec(15564, (8170, 5))
    mystic = rec(252487, (15564, 1))
    by = {15564: rugged, 252487: mystic}
    assert batch_cost(book((8170, 5, 10)), mystic, 1, by, vendor_only={15564}) == (25, True)


def test_replay_gold_and_log_savings():
    hist = [100.0, 110, 120, 130, 140] * 34  # 170 h
    T = np.arange(len(hist) + 30) * H
    s = pd.Series(hist + [140.0, 100.0] + [120.0] * 28, index=T)
    row = replay({1: s}, T, [20], split_ts=0).query("half == 'test'").iloc[0]
    # decisions 168..175 h; their buys and baselines give a gold-weighted saving = sum(base - paid) / sum(base)
    assert 'gold_saving_pct' in row and 'log_saving_pct' in row
    assert row.gold_saving_pct > 0 and row.log_saving_pct > 0, row


def test_spike_guard_rule():
    hist = [100.0, 110, 120, 130, 140] * 34
    T = np.arange(len(hist) + 30) * H
    # 130 is no spike (<= 1.5 x the 120 median): the guard buys at once, where q=20 would wait
    s = pd.Series(hist + [130.0, 100.0] + [math.nan] * 28, index=T)
    g = replay({1: s}, T, [50], split_ts=0, mult=1.5).query("half == 'test'").iloc[0]
    assert g.mean_saving_pct == 0 and g.missed == 0, g
    # 250 is a spike: the guard waits and buys the 100 an hour later
    s2 = pd.Series(hist[:-2] + [250.0, 100.0] + [120.0] * 30, index=T)
    g2 = replay({1: s2}, T, [50], split_ts=0, mult=1.5).query("half == 'test'")
    assert g2.iloc[0].mean_saving_pct > 0, g2


def test_intermediate_min():
    rugged = rec(15564, (8170, 5))
    mystic = rec(252487, (15564, 1))
    by = {15564: rugged, 252487: mystic}
    assert batch_cost(book((15564, 100, 5), (8170, 5, 10)), mystic, 1, by) == (25, True)
    assert batch_cost(book((15564, 20, 5), (8170, 5, 10)), mystic, 1, by) == (20, True)


def test_shared_item_book_consumed_once():
    rugged = rec(15564, (8170, 5))
    outer = rec(252487, (8170, 5), (15564, 1))
    by = {15564: rugged, 252487: outer}
    assert batch_cost(book((8170, 5, 6), (8170, 9, 10)), outer, 1, by) == (5 * 5 + (1 * 5 + 4 * 9), True)


def test_prebuilt_book_reused_unchanged():
    bk = _Book(book((8170, 5, 10), (8170, 7, 10)))
    r = rec(1, (8170, 5))
    assert batch_cost(bk, r, 3, {}) == (85, True)
    assert batch_cost(bk, r, 3, {}) == (85, True)


def test_vendor_price_unknown_is_none():
    meta = pd.DataFrame({'sell_price': [math.nan, 0, 250]}, index=[252487, 1, 2])
    assert vendor_price(meta, 252487) is None and vendor_price(meta, 99) is None
    assert vendor_price(meta, 1) == 0 and vendor_price(meta, 2) == 250


def test_fixed_wait_saving_sees_drift():
    T = np.arange(10 * 24) * H
    s = pd.Series(np.linspace(200, 100, len(T)), index=T)  # a falling market
    m = fixed_wait_saving({1: s}, T, split_ts=0, wait_h=12)
    assert m > 0, m


def test_replay_window_3d_forgets_older_prices():
    old = [1000.0] * (4 * 24)                       # days 0-3: an old, much higher market
    recent = [100.0, 110, 120, 130, 140] * 15       # 75 h of the current market
    T = np.arange(len(old) + len(recent) + 30) * H  # decisions from 168 h
    s = pd.Series(old + recent[:72] + [125.0, 100.0] + [120.0] * 30 + recent[:1], index=T)
    s = s.iloc[:len(T)]
    w7 = replay({1: s}, T, [50], split_ts=0).query("half == 'test'").iloc[0]
    w3 = replay({1: s}, T, [50], split_ts=0, window_d=3, min_days=1).query("half == 'test'").iloc[0]
    # 7 d: the old 1000s lift the median, 125 looks cheap, it buys at once; 3 d: 125 is over the
    # 120 median, it waits an hour for the 100
    assert w7.mean_saving_pct < w3.mean_saving_pct, (w7, w3)


def series(vals, start=0, step=H):
    return pd.Series(vals, index=start + step * np.arange(len(vals)), dtype=float)


def test_cut_no_lookahead():
    s = series([100] * 9 + [1], step=D)
    assert cut(s, 9 * D, 10) == 100


def test_cut_thin_history_none():
    s = series([100] * 48)  # two days hourly
    assert cut(s, 48 * H, 20) is None


def test_thin_history_buys_now():
    s = series([100] * 48 + [130])
    assert decide(s, 48 * H, 20) == (48 * H, 130)


def test_waits_for_dip():
    hist = [100, 110, 120, 130, 140] * 34  # 170 h > 7 days
    t = len(hist) * H
    s = series(hist + [120, 120, 120, 80, 120])
    assert decide(s, t, 20) == (t + 3 * H, 80)


def test_horizon_end_buys_anyway():
    hist = [100, 110, 120, 130, 140] * 34
    t = len(hist) * H
    s = series(hist + [125] * 24)
    assert decide(s, t, 20) == (t + 23 * H, 125)


def test_never_buyable_in_horizon_missed():
    hist = [100, 110, 120, 130, 140] * 34
    t = len(hist) * H
    s = series(hist + [math.nan] * 24)
    assert decide(s, t, 20) == (None, None)


def test_never_buyable_is_missed():
    T = np.arange(10 * 24) * H
    base = series([100.0] * (7 * 24 + 2) + [math.nan] * (3 * 24 - 2))
    costs = {1: base}
    # decision times 7 d .. 9 d: the first two are buyable (and bought at once at the cut); from
    # then on the baseline itself is unbuyable, so those times are skipped, not missed
    r = replay(costs, T, [20], split_ts=0).query("half == 'test'")
    row = r.iloc[0]
    assert row.decisions == 2 and row.skipped == len(T[(T >= 7 * D) & (T <= T[-1] - D)]) - 2, row
    costs = {1: series([math.nan] * (10 * 24))}
    row = replay(costs, T, [20], split_ts=0).query("half == 'test'").iloc[0]
    assert row.decisions == 0 and math.isnan(row.mean_saving_pct), row


def test_never_buyable_after_decision_is_missed():
    hist = [100.0, 110, 120, 130, 140] * 34  # 170 h
    T = np.arange(len(hist) + 30) * H
    s = pd.Series(hist + [135.0] + [math.nan] * 29, index=T)
    # decision times 168..175 h; 168-170 h are buyable (130, 140, 135), all over the cut, and nothing
    # is buyable after them: three missed, the rest skipped
    row = replay({1: s}, T, [20], split_ts=0).query("half == 'test'").iloc[0]
    assert row.decisions == 3 and row.missed == 3 and row.skipped == 5 and math.isnan(row.mean_saving_pct), row


def test_replay_matches_decide():
    rng = np.random.default_rng(1)
    T = np.arange(10 * 24) * H
    v = 100 + 40 * rng.random(len(T)); v[rng.random(len(T)) < 0.1] = math.nan
    s = pd.Series(v, index=T)
    r = replay({1: s}, T, [20], split_ts=0).query("half == 'test'").iloc[0]
    ts = T[(T >= T[0] + 7 * D) & (T <= T[-1] - D)]
    sav, n, miss = [], 0, 0
    for t in ts:
        if np.isnan(s[t]):
            continue
        n += 1
        bt, c = decide(s, t, 20)
        if bt is None:
            miss += 1
        else:
            sav.append((s[t] - c) / s[t] * 100)
    assert r.decisions == n and r.missed == miss and abs(r.mean_saving_pct - np.mean(sav)) < 1e-9, (r, n, miss, np.mean(sav))


for name, f in list(globals().items()):
    if name.startswith('test_'):
        f()
print('ok')
