package report

import "testing"

// Pristine Scale when the player sold it: the cheapest on Horde at 1g51s, buyers paying 1g39s40c.
func lagging() FlipItem {
	paid := sold([3]int64{13940, 3000, 300})
	return FlipItem{Item: 249429, Name: "Pristine Scale", Class: "Trade Goods", Deposit: 75, Houses: map[string]*FlipStat{
		"blackwater": {Fair: 7150, Min: 10000, Book: []FlipLevel{{10000, 50}}},
		"horde": {Fair: 13940, Min: 15100, Clearing: 13940, Sales: 2900, SalesPerDay: 420,
			RobustPerDay: 2900, Evidence: true, Sold12: paid, Sold48: paid, Book: []FlipLevel{{15100, 200}}},
	}}
}

func TestActiveListsAboveTheMedianPaid(t *testing.T) {
	casual, active := busyPlan(lagging(), StyleCasual), busyPlan(lagging(), StyleActive)
	if casual == nil || casual.SellAt != 13940 {
		t.Fatalf("casual lists at what buyers paid: %+v", casual)
	}
	if active == nil || active.SellAt != 15099 {
		t.Fatalf("active lists just under the cheapest, within 10%%: %+v", active)
	}
	// Only the asking price moves: what to buy and what to expect rest on what buyers paid.
	if active.BuyUnits != casual.BuyUnits || active.BuyUpTo != casual.BuyUpTo || active.Expected != casual.Expected {
		t.Fatalf("active %+v\ncasual %+v", active, casual)
	}
	// Profit and recent sales are quoted at sell_at.
	if want := int64(717202) - 500000 - active.DepositAtRisk; active.Profit < want-1 || active.Profit > want+1 || active.RecentAbove != 0 {
		t.Fatalf("profit %d want %d, recent sales %d", active.Profit, want, active.RecentAbove)
	}
}

func TestListPriceIsCapped(t *testing.T) {
	it := lagging()
	it.Houses["horde"].Min = 30000 // a lone listing far above what anyone pays
	if x := busyPlan(it, StyleActive); x == nil || x.SellAt != 15334 {
		t.Fatalf("want 10%% over the median paid, got %+v", x)
	}
	it.Houses["horde"].Min = 0 // nothing listed
	if x := busyPlan(it, StyleActive); x == nil || x.SellAt != 15334 {
		t.Fatalf("nothing listed: %+v", x)
	}
	it.Houses["horde"].Min = 13000 // cheaper than the median paid: undercut it as before
	if x := busyPlan(it, StyleActive); x == nil || x.SellAt != 12999 {
		t.Fatalf("under the cheapest: %+v", x)
	}
}

func TestListPriceStaysPutInASlideAndForOtherGoods(t *testing.T) {
	it := lagging()
	it.Houses["horde"].Trend = -0.2
	if x := busyPlan(it, StyleActive); x != nil && x.SellAt > 13940 {
		t.Fatalf("a sliding price: %+v", x)
	}
	for _, class := range []string{"Weapon", "Consumable", ""} {
		it := lagging()
		it.Class = class
		if x := busyPlan(it, StyleActive); x == nil || x.SellAt != 13940 {
			t.Fatalf("%q: want the median paid, got %+v", class, x)
		}
	}
}
