package report

import (
	"math"
	"sort"
)

// DealLimit is what the in-game addon judges a live listing against: buy up to MaxBuy per unit,
// at most Cap units, and resell on SellHouse at about SellAt, netting Net per unit after the cut
// and the deposit. The limits come from the flip planner's own resale gates (resaleTerms), so a
// listing under MaxBuy is one PlanFlips would flip.
type DealLimit struct {
	Item                int64
	Name                string
	BuyHouse, SellHouse int64 // house IDs
	MaxBuy, Cap         int64 // copper per unit; units
	SellAt, Net         int64 // resale per unit; per unit after the cut and the deposit
	Near                int64 // units listed near SellAt an hour ago, already taken off Cap
	Play                Play
	Kind                string // relist, cross or alliance
}

// PlanDeals plans the deal limits for every item, one per item and house it can be bought on: the
// route netting the most per unit, with the play allowing the highest buy price. Commodities only
// (variant ""). Pure, like PlanFlips; the budget plays no part.
func PlanDeals(in *FlipInputs, o FlipOptions) []DealLimit {
	o = o.withDefaults()
	var ally *FlipHouse
	for i := range in.Houses {
		if in.Houses[i].Faction == "alliance" {
			ally = &in.Houses[i]
		}
	}
	type key struct{ item, buy int64 }
	best := map[key]DealLimit{}
	for _, it := range in.Items {
		if it.Variant != "" {
			continue
		}
		for _, buy := range in.Houses {
			if buy.ViewOnly {
				continue
			}
			for _, sell := range in.Houses {
				if sell.ViewOnly || (sell.Faction == "blackwater" && !o.SellBlackwater) {
					continue
				}
				s := it.Houses[sell.Faction]
				if s == nil {
					continue
				}
				kind := "cross"
				switch {
				case buy.ID == sell.ID:
					kind = "relist"
				case sell.Faction == "blackwater":
					kind = "alliance"
				}
				var route *DealLimit
				for _, pl := range o.plays {
					d, ok := dealOne(it, s, buy, sell, kind, ally, in.Front[sell.Faction], o.forPlay(pl))
					if ok && (route == nil || d.MaxBuy > route.MaxBuy) {
						route = &d
					}
				}
				k := key{it.Item, buy.ID}
				if cur, seen := best[k]; route != nil && (!seen || route.Net > cur.Net) {
					best[k] = *route
				}
			}
		}
	}
	out := make([]DealLimit, 0, len(best))
	for _, d := range best {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Item < out[j].Item || (out[i].Item == out[j].Item && out[i].BuyHouse < out[j].BuyHouse)
	})
	return out
}

// dealOne is planOne without a book to buy from: the resale price, the units the market clears
// at it within the play's window (less the competition listed near it an hour ago) and the most a
// unit may cost. The live deal wasn't in the hourly book, so even a relist resells just under the
// hourly floor.
func dealOne(it FlipItem, s *FlipStat, buy, sell FlipHouse, kind string, ally *FlipHouse, houseFront *FrontStat, o playOptions) (DealLimit, bool) {
	r, why := resaleTerms(it, s, buy, sell, kind, ally, o)
	if why != "" {
		return DealLimit{}, false
	}
	sellAt := r.ceiling
	if s.Min > 0 && s.Min-1 < sellAt {
		sellAt = s.Min - 1
	}
	window := o.p.WindowHours / 24
	limit := int64(r.rate * window)
	if s.Evidence {
		limit = min(limit, int64(demandAt(s, r.rate, sellAt)*window))
	}
	near := nearSupply(s, sellAt, 0)
	limit -= near
	if limit < 1 {
		return DealLimit{}, false
	}
	if !o.volatile && r.refFair > 0 && float64(sellAt) < fallingFloor*float64(r.refFair) {
		return DealLimit{}, false
	}
	if s.Evidence {
		if _, n := atOrAbove(s.Sold12, sellAt); n < minProof {
			return DealLimit{}, false
		}
	}
	net := float64(sellAt)*(1-sell.Cut) - r.dep
	maxBuy := int64(min(net/(1+r.minROI), net-r.dep))
	if maxBuy < 1 {
		return DealLimit{}, false
	}
	// The planner's last gate: a full lot at the limit must still be expected to make the minimum
	// profit, after the play's sell odds, relists and stock left at the end of the window.
	cost := maxBuy * limit
	depositAtRisk := max(minDeposit, int64(math.Round(r.dep*float64(limit))))
	gross := int64(math.Round(float64(sellAt) * (1 - sell.Cut) * float64(limit)))
	ol := playOutlook(s, houseFront, sell, o, sellAt, maxBuy, limit, near, demandAt(s, r.rate, sellAt),
		gross, cost, depositAtRisk, gross-cost-depositAtRisk)
	if ol.expected < o.MinProfit {
		return DealLimit{}, false
	}
	return DealLimit{Item: it.Item, Name: it.Name, BuyHouse: buy.ID, SellHouse: sell.ID, MaxBuy: maxBuy, Cap: limit,
		SellAt: sellAt, Net: int64(net), Near: near, Play: o.play, Kind: kind}, true
}
