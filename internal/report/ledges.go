package report

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/store"
)

// AddonLedge is what the in-game addon needs to judge a live order book the way PlanResets judges the
// hourly one: units dumped under a thick shelf, bought out and relisted at the shelf's price.
type AddonLedge struct {
	Name     string
	MaxShelf int64   // dearest shelf to relist at: the usual price, and one buyers paid lately
	MaxUnits int64   // units bought in the last 12 hours at any price: more can't sell out in resetClearH
	Deposit  float64 // per unit for 24 hours
	// Paid is the units bought in the last 12 hours at a shelf price or more, as atOrAbove counts
	// them: for a shelf up to Paid[k].Upto, Paid[k].Units, dearest first. A shelf over the first
	// Upto has none; one under the last counts as the last (fewer than it has: the cheap end is cut).
	Paid []PaidTo
}

// PaidTo: see AddonLedge.Paid.
type PaidTo struct{ Upto, Units int64 }

// paidLadder is AddonLedge.Paid for the shelves from top down to half of it, at most 30 steps.
func paidLadder(l []SaleLevel, top int64) []PaidTo {
	l = slices.Clone(l)
	sort.Slice(l, func(i, j int) bool { return l[i].P > l[j].P })
	var out []PaidTo
	var units int64
	for _, x := range l {
		units += x.Q
		upto := stepTop(x.P)
		if upto < top/2 || len(out) == 30 {
			break
		}
		if upto > top { // a shelf no dearer than top: only the sum matters up there
			upto = top
		}
		if n := len(out); n > 0 && out[n-1].Upto == upto {
			out[n-1].Units = units
			continue
		}
		out = append(out, PaidTo{upto, units})
	}
	return out
}

// stepTop is the dearest price whose 3% step is no dearer than b, itself a step (as SaleLevel.P is:
// priceStep of a step can land one lower, so it isn't taken again).
func stepTop(b int64) int64 {
	return b + int64(sort.Search(int(b/10)+2, func(i int) bool { return priceStep(b+int64(i)+1) > b }))
}

// LedgeLimits finds the busy items whose ledges the addon may suggest on one house, by item.
// Commodities only. The live book decides the rest.
func LedgeLimits(ctx context.Context, st *store.Store, in *FlipInputs, h FlipHouse, now time.Time) (map[int64]AddonLedge, error) {
	type cand struct {
		it   FlipItem
		paid int64
		l    AddonLedge
	}
	var cands []cand
	var ids []int64
	for _, it := range in.Items {
		s := it.Houses[h.Faction]
		if it.Variant != "" || s == nil || !s.Evidence || s.Sales24 < resetSales24 {
			continue
		}
		var all int64
		for _, l := range s.Sold12 {
			all += l.Q
		}
		paid := provenPrice(s.Sold12, resetBought12)
		if paid == 0 {
			continue
		}
		cands = append(cands, cand{it, paid, AddonLedge{Name: it.Name, MaxUnits: all, Deposit: resetDeposit(it, h)}})
		ids = append(ids, it.Item)
	}
	out := map[int64]AddonLedge{}
	if len(ids) == 0 {
		return out, nil
	}
	usual, err := usualLows(ctx, st, h.ID, ids, now)
	if err != nil {
		return nil, err
	}
	for _, c := range cands {
		c.l.MaxShelf = min(c.paid, int64(resetUsual*float64(usual[Key{c.it.Item, ""}])))
		if c.l.MaxShelf > 0 {
			c.l.Paid = paidLadder(c.it.Houses[h.Faction].Sold12, c.l.MaxShelf)
			out[c.it.Item] = c.l
		}
	}
	return out, nil
}

// provenPrice is the highest price that n separate purchases paid or beat, counted as atOrAbove
// counts them, or 0.
func provenPrice(l []SaleLevel, n int64) int64 {
	var top int64
	for _, x := range l {
		var sales int64
		for _, y := range l {
			if y.P >= x.P { // steps against steps: priceStep of a step can land one lower
				sales += y.N
			}
		}
		if sales >= n {
			top = max(top, x.P)
		}
	}
	if top == 0 {
		return 0
	}
	return stepTop(top) // every price in the step counts the same: the dearest of them

}
