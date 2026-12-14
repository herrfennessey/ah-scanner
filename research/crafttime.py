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
        c = _Book.__new__(_Book)
        c.lv = {k: [l[:] for l in v] for k, v in self.lv.items()}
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
        for i in range(used):
            k = min(lv[i][1], units)
            lv[i][1] -= k; units -= k
        self.lv[item] = [l for l in lv if l[1] > 0]
        return cost


def _need(bk, item, units, by_item, vendor_only, path):
    """Cost of `units` of item from bk: bought, or (for a catalogued product) crafted from its own
    reagents at this same scan, whichever is cheaper. Returns (cost, bk after) or (None, bk)."""
    if item in vendor_only:
        return 0.0, bk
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
    Catalogued intermediates cost min(buy, craft) at the same scan; vendor-only reagents are left out."""
    c = _craft(_Book(book_t), recipe, n, by_item, set(vendor_only), {int(recipe['item'])})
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
