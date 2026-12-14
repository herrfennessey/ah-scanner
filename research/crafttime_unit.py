"""Unit checks for crafttime. Run: research/.venv/bin/python research/crafttime_unit.py"""
import math, os, sys
import numpy as np, pandas as pd
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from crafttime import batch_cost, cut, decide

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


def test_vendor_only_skipped():
    r = rec(1, (8170, 5), (2321, 1))
    assert batch_cost(book((8170, 5, 10)), r, 1, {}, vendor_only={2321}) == (25, True)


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


for name, f in list(globals().items()):
    if name.startswith('test_'):
        f()
print('ok')
