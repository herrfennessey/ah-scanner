package report

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/store"
)

// Reset is a price reset: buy every unit dumped under a thick shelf of listings and relist them at
// the shelf's price. Sales data can't price these (while the dump is up, that's what buyers pay),
// so it's judged on the price the item usually has.
type Reset struct {
	Item     int64
	Name     string
	Units    int64 // all of them: one left over undercuts the relist
	BuyUpTo  int64
	Cost     int64
	SellAt   int64 // the shelf: the newest listing at a price sells first
	Profit   int64 // if all sell, after the cut and a lost 24-hour deposit
	Bought12 int64 // separate purchases at the shelf price or more in the last 12 hours
	Paid12   int64 // units in them
	Hours    int64 // to sell them all at the pace buyers paid the shelf price or more in the last 12 hours
}

// ResetOptions: zero fields take the defaults below.
type ResetOptions struct {
	MinProfit int64
	MaxCost   int64
}

// From replays on Horde commodities, Nov 22 - Dec 14. Back to the usual price after a dump, 16 of 20
// made gold; up to any higher shelf, a third did, at 13g lost each. The 10 purchases were picked
// after seeing the results (14 of 16 made gold). Selling out in 12 hours at the pace of the shelf's
// buyers, not a day's sales at any price, dropped one of those 16, a loser, and kept the rest (Dec 18;
// none of them cost over 50g, so the 100g limit is untested).
const (
	resetMinProfit = 30000   // 3g: rarer and bigger, not many small ones
	resetMaxCost   = 1000000 // 100g: no big bet on one commodity, however fast it sells
	resetClearH    = 12      // most hours to sell them all, at the pace of the last 12 hours' buyers at the shelf price or more
	resetMinROI    = 0.20
	resetMinGap    = 1.10 // the shelf over the dearest unit bought
	resetSales24   = 50
	resetBought12  = 10
	resetShelfBand = 1.05 // listings this close above the shelf's price are part of it
	resetUsual     = 1.02 // most the shelf may be over the usual price
	resetUsualDays = 3
	resetMinScans  = 12
)

// PlanResets finds the resets worth making on one house, most profit first. usual is the item's
// usual lowest price (0: unknown).
func PlanResets(items []FlipItem, h FlipHouse, usual func(Key) int64, o ResetOptions) []Reset {
	if o.MinProfit <= 0 {
		o.MinProfit = resetMinProfit
	}
	if o.MaxCost <= 0 {
		o.MaxCost = resetMaxCost
	}
	var out []Reset
	for _, it := range items {
		s := it.Houses[h.Faction]
		if s == nil || !s.Evidence || s.Sales24 < resetSales24 || len(s.Book) < 2 {
			continue
		}
		dep := resetDeposit(it, h)
		price := int64(-1) // looked up once, and only for items with a layer worth it
		var best Reset
		var units, cost int64
		for k := 0; k+1 < len(s.Book); k++ {
			units += s.Book[k].Q
			cost += s.Book[k].P * s.Book[k].Q
			if cost > o.MaxCost {
				break
			}
			at := s.Book[k+1].P
			profit := int64(math.Round(float64(units)*(float64(at)*(1-h.Cut)-dep))) - cost
			if profit <= best.Profit || profit < o.MinProfit || float64(profit) < resetMinROI*float64(cost) ||
				float64(at) < resetMinGap*float64(s.Book[k].P) {
				continue
			}
			var shelf int64
			for _, l := range s.Book[k+1:] {
				if float64(l.P) <= resetShelfBand*float64(at) {
					shelf += l.Q
				}
			}
			paid, bought := atOrAbove(s.Sold12, at)
			if shelf < units || bought < resetBought12 || units*12 > paid*resetClearH {
				continue
			}
			if price < 0 {
				price = usual(Key{it.Item, it.Variant})
			}
			if float64(at) > resetUsual*float64(price) {
				continue
			}
			best = Reset{Item: it.Item, Name: it.Name, Units: units, BuyUpTo: s.Book[k].P, Cost: cost, SellAt: at, Profit: profit, Bought12: bought,
				Paid12: paid, Hours: (units*12 + paid - 1) / paid}
		}
		if best.Units > 0 {
			out = append(out, best)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Profit > out[j].Profit })
	return out
}

// resetDeposit is the 24-hour deposit per unit.
func resetDeposit(it FlipItem, h FlipHouse) float64 {
	dep := float64(it.Deposit) * 24 / depositHours
	if h.DepositMult > 0 {
		dep *= h.DepositMult
	}
	return dep
}

// FindResets is PlanResets with each item's usual price: the median of its lowest price in the
// commodity scans of the last 3 days.
func FindResets(ctx context.Context, st *store.Store, in *FlipInputs, h FlipHouse, now time.Time, o ResetOptions) ([]Reset, error) {
	// A first pass at any price, so only a handful of items need their history read.
	var ids []int64
	for _, r := range PlanResets(in.Items, h, func(Key) int64 { return math.MaxInt64 }, o) {
		ids = append(ids, r.Item)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	lows, err := usualLows(ctx, st, h.ID, ids, now)
	if err != nil {
		return nil, err
	}
	return PlanResets(in.Items, h, func(k Key) int64 { return lows[k] }, o), nil
}

// usualLows is each item's usual lowest price on a house: the median over the commodity scans of the
// last 3 days. Items seen in too few scans are left out.
func usualLows(ctx context.Context, st *store.Store, house int64, ids []int64, now time.Time) (map[Key]int64, error) {
	b, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := st.DB.QueryContext(ctx, `SELECT i.item_id, i.variant, i.min_unit FROM snapshot s
		CROSS JOIN json_each(?) j
		JOIN item_snapshot i ON i.snapshot_id=s.id AND i.item_id=j.value
		WHERE s.house_id=? AND s.kind='commodity' AND s.fetched_at>? AND s.fetched_at<=? AND i.min_unit>0`,
		string(b), house, now.AddDate(0, 0, -resetUsualDays).Unix(), now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lows := map[Key][]int64{}
	for rows.Next() {
		var k Key
		var p int64
		if err := rows.Scan(&k.Item, &k.Variant, &p); err != nil {
			return nil, err
		}
		lows[k] = append(lows[k], p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[Key]int64{}
	for k, l := range lows {
		if len(l) < resetMinScans {
			continue
		}
		sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
		out[k] = l[len(l)/2]
	}
	return out, nil
}
