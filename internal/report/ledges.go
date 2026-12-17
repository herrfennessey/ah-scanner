package report

import (
	"context"
	"sort"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/store"
)

// AddonLedge is what the in-game addon needs to judge a live order book the way PlanResets judges the
// hourly one: units dumped under a thick shelf, bought out and relisted at the shelf's price.
type AddonLedge struct {
	Name     string
	MaxShelf int64   // dearest shelf to relist at: the usual price, and one buyers paid lately
	MaxUnits int64   // a day's sales
	Deposit  float64 // per unit for 24 hours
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
		for _, l := range s.Sold48 {
			all += l.Q
		}
		paid := provenPrice(s.Sold12, resetBought12)
		if paid == 0 || all < 2 {
			continue
		}
		cands = append(cands, cand{it, paid, AddonLedge{Name: it.Name, MaxUnits: all / 2, Deposit: resetDeposit(it, h)}})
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
	// Every price in the step counts the same: the dearest of them.
	return top + int64(sort.Search(int(top/10)+2, func(i int) bool { return priceStep(top+int64(i)+1) > top }))
}
