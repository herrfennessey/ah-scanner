package report

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/rollup"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

// pristineScale is the Dec 15 20:04 scan: Horde's price jumped, so the day's median paid (1g19s)
// lags what buyers paid in the last 3 hours (1g35s); Blackwater lists 56 at 1g and 73 at 1g9s.
func pristineScale() FlipItem {
	paid := sold([3]int64{13500, 1200, 150}, [3]int64{11900, 2000, 250})
	return FlipItem{Item: 249429, Name: "Pristine Scale", Class: "Trade Goods", Deposit: 75, Houses: map[string]*FlipStat{
		"blackwater": {Fair: 7150, Min: 10000, Book: []FlipLevel{{10000, 56}, {10900, 73}, {12500, 40}}},
		"horde": {Fair: 7898, Min: 13300, Clearing: 11900, Recent: 13500, Sales24: 400, Trend: 0.2, Sales: 2900, SalesPerDay: 420,
			RobustPerDay: 2900, Evidence: true, Sold12: paid, Sold48: paid, Book: []FlipLevel{{13300, 200}}},
	}}
}

func busyPlan(it FlipItem, s Style) *Flip {
	f, _, _ := PlanFlips(&FlipInputs{Houses: []FlipHouse{horde, bw}, Items: []FlipItem{it}}, FlipOptions{Style: s, Gold: g(800)})
	return crossFlip(f)
}

func TestBusyGoodsSellAtTheLastHoursPrice(t *testing.T) {
	x := busyPlan(pristineScale(), StyleCasual)
	if x == nil || x.SellAt != 13299 || x.BuyUnits != 56 || x.BuyUpTo != 10000 {
		t.Fatalf("want the 56 at 1g to resell just under Horde's floor, got %+v", x)
	}
	// Away keeps its 25%: 1g is just too dear, 99s isn't.
	it := pristineScale()
	if x := busyPlan(it, StyleAway); x != nil {
		t.Fatalf("away at 1g: %+v", x)
	}
	it.Houses["blackwater"].Book[0].P = 9900
	if x := busyPlan(it, StyleAway); x == nil || x.SellAt != 13299 || x.BuyUnits != 56 {
		t.Fatalf("away at 99s: %+v", x)
	}
}

// Active keeps the usual 20% too: 1g9s would return 15%.
func TestBusyGoodsKeepTheUsualReturn(t *testing.T) {
	x := busyPlan(pristineScale(), StyleActive)
	if x == nil || x.BuyUnits != 56 || x.BuyUpTo != 10000 {
		t.Fatalf("want only the 56 at 1g, got %+v", x)
	}
}

// A burst of buying doesn't cancel a sliding asking price: it is marked down for the hours the
// listing is up, and a market falling over 10% a day keeps the old, lower ceiling.
func TestBusyGoodsKeepTheTrendDiscount(t *testing.T) {
	it := pristineScale()
	s := it.Houses["horde"]
	terms := func(trend float64, pl Play) int64 {
		s.Trend = trend
		po := FlipOptions{Style: StyleActive, Gold: g(800)}.withDefaults().forPlay(pl)
		po.fresh = true
		r, reason := resaleTerms(it, s, bw, horde, "cross", nil, po)
		if reason != "" {
			t.Fatalf("trend %v %s: %s", trend, pl, reason)
		}
		return r.ceiling
	}
	if c := terms(0, PlayHold); c != 13500 {
		t.Errorf("steady: want the last hours' 1g35s, got %d", c)
	}
	if c := terms(-0.08, PlayHold); c != 12960 { // 13500 less half of 8% over a 24 h window
		t.Errorf("slipping 8%% a day: want 1g29s60c, got %d", c)
	}
	if c := terms(-0.2, PlayCamp); c != 7503 { // Fair 7898 less 5%
		t.Errorf("sliding 20%% a day: want the discounted market value, got %d", c)
	}
}

func TestOnlyBusyTradeGoodsUseTheLastHours(t *testing.T) {
	for name, change := range map[string]func(*FlipItem){
		"not a trade good":      func(it *FlipItem) { it.Class = "Consumable" },
		"too few purchases":     func(it *FlipItem) { it.Houses["horde"].Sales24 = 49 },
		"nobody bought lately":  func(it *FlipItem) { it.Houses["horde"].Recent = 0 },
		"older inputs, no data": func(it *FlipItem) { it.Class, it.Houses["horde"].Recent, it.Houses["horde"].Sales24 = "", 0, 0 },
	} {
		it := pristineScale()
		change(&it)
		if x := busyPlan(it, StyleCasual); x != nil {
			t.Errorf("%s: want the 24 h price and no gap, got %+v", name, x)
		}
	}
	// The last hours paid less than the day: the price follows them down.
	it := pristineScale()
	it.Houses["horde"].Recent = 10500
	it.Houses["blackwater"].Book = []FlipLevel{{6000, 20}}
	if x := busyPlan(it, StyleCasual); x == nil || x.SellAt != 10500 {
		t.Errorf("falling back: want to list at 1g5s, got %+v", x)
	}
}

// The addon's limits are used for hours after the scan: they keep the 24 h price and 20%.
func TestDealLimitsIgnoreTheLastHoursPrice(t *testing.T) {
	d := findDeal(dealsFor([]FlipItem{pristineScale()}, horde, bw), bw.ID)
	if d == nil || d.SellAt != 11900 {
		t.Fatalf("want a limit from the 24 h median, got %+v", d)
	}
}

func TestRecentPriceWeighsUnitsAndNeedsProof(t *testing.T) {
	few := []paidUnits{{100, 1}, {100, 1}, {100, 1}, {100, 1}}
	if p := recentPrice(few); p != 0 {
		t.Errorf("4 purchases prove nothing, got %d", p)
	}
	if p := recentPrice(append(few, paidUnits{90, 50})); p != 90 {
		t.Errorf("most units went at 90, got %d", p)
	}
}

// Two walls at 10s each sell a unit an hour: 6 purchases in the last 3 hours.
func TestInputsCarryTheLastHoursPrice(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	if _, err := st.DB.Exec(`INSERT INTO item (id, name, class) VALUES (7, 'Widget', 'Trade Goods')`); err != nil {
		t.Fatal(err)
	}
	const scans = 10
	t0 := time.Now().Add(-scans * time.Hour).Unix()
	for i := 0; i < scans; i++ {
		var cur []listing.Listing
		for id := int64(1); id <= 2; id++ {
			cur = append(cur, listing.Listing{AuctionID: id, ItemID: 7, Quantity: int64(60 - i), UnitPrice: 1000, TimeLeft: listing.VeryLong})
		}
		if i == scans-1 { // a cheap listing makes it a flip candidate
			cur = append(cur, listing.Listing{AuctionID: 3, ItemID: 7, Quantity: 3, UnitPrice: 500, TimeLeft: listing.Long})
		}
		if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: t0 + int64(i)*3600, SHA256: fmt.Sprint(i)}, cur); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(t0+(scans-1)*3600, 0)
	if _, err := rollup.Range(ctx, st.DB, now.AddDate(0, 0, -2), now, rollup.Options{}); err != nil {
		t.Fatal(err)
	}
	in, err := BuildFlipInputs(ctx, st, []FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}}, 0.2, now)
	if err != nil || len(in.Items) != 1 {
		t.Fatalf("%v %+v", err, in)
	}
	if s := in.Items[0].Houses["horde"]; in.Items[0].Class != "Trade Goods" || s.Recent != 1000 || s.Sales24 != 18 {
		t.Fatalf("class %q, stat %+v", in.Items[0].Class, s)
	}
}
