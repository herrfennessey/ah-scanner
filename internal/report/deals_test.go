package report

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/rollup"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

// dealTestStore: item 7 always listed at 1g on Horde (70 units, 12 left), selling 2 an hour for
// 30 hours. Never 15% under its value, so the flip inputs skip it; the deal inputs must not.
func dealTestStore(t *testing.T) (*store.Store, time.Time) { return dealTestStoreWall(t, 0) }

// dealTestStoreWall adds wall units listed at 1g15s, 15% over the price: outside the band that
// competes with a resale just under 1g.
func dealTestStoreWall(t *testing.T, wall int64) (*store.Store, time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	st.SetItem(ctx, store.Item{ID: 7, Name: "Widget", SellPrice: 100})
	const scans = 30
	t0 := time.Now().Add(-scans * time.Hour).Unix()
	for i := 0; i < scans; i++ {
		cur := []listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: int64(70 - 2*i), UnitPrice: 10000, TimeLeft: listing.VeryLong}}
		if wall > 0 {
			cur = append(cur, listing.Listing{AuctionID: 2, ItemID: 7, Quantity: wall, UnitPrice: 11500, TimeLeft: listing.VeryLong})
		}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: t0 + int64(i)*3600, SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, cur); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(t0+(scans-1)*3600, 0)
	if _, err := rollup.Range(ctx, st.DB, now.AddDate(0, 0, -2), now, rollup.Options{}); err != nil {
		t.Fatal(err)
	}
	return st, now
}

var dealTestHouses = []FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}}

func TestDealInputsKeepItemsAtNormalPrice(t *testing.T) {
	st, now := dealTestStore(t)
	ctx := context.Background()
	flips, err := BuildFlipInputs(ctx, st, dealTestHouses, 0.2, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range flips.Items {
		if it.Item == 7 {
			t.Fatalf("flip inputs keep an item at its usual price: %+v", it)
		}
	}
	in, err := BuildDealInputs(ctx, st, dealTestHouses, 0.2, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Items) != 1 || in.Items[0].Item != 7 {
		t.Fatalf("deal inputs: %+v", in.Items)
	}
	s := in.Items[0].Houses["horde"]
	if !s.Evidence || s.Sales < 5 {
		t.Fatalf("horde: %+v", s)
	}
}

func dealsFor(items []FlipItem, houses ...FlipHouse) []DealLimit {
	return PlanDeals(&FlipInputs{Houses: houses, Items: items}, FlipOptions{Style: StyleCasual})
}

func findDeal(ds []DealLimit, buy int64) *DealLimit {
	for i := range ds {
		if ds[i].BuyHouse == buy {
			return &ds[i]
		}
	}
	return nil
}

// crossItem sells steadily on Horde at 10s (bought there lately) and is listed at 10s on
// Blackwater too: a Blackwater listing far enough under that is a cross flip.
func crossItem(bwBook []FlipLevel) FlipItem {
	paid := sold([3]int64{1000, 2000, 30})
	return FlipItem{Item: 7, Name: "Widget", Deposit: 10, Houses: map[string]*FlipStat{
		"horde": {Fair: 1000, Min: 1000, Clearing: 1000, Sales: 200, SalesPerDay: 40, RobustPerDay: 500,
			Evidence: true, Sold12: paid, Sold48: paid, Book: []FlipLevel{{1000, 50}}},
		"blackwater": {Fair: 1000, Min: 1000, Book: bwBook},
	}}
}

func crossFlip(f []Flip) *Flip {
	for i := range f {
		if f[i].Kind == "cross" && f[i].BuyHouse == "blackwater" {
			return &f[i]
		}
	}
	return nil
}

func TestDealLimitAgreesWithPlanFlips(t *testing.T) {
	d := findDeal(dealsFor([]FlipItem{crossItem(nil)}, horde, bw), bw.ID)
	if d == nil || d.SellHouse != horde.ID || d.Kind != "cross" || d.SellAt != 999 || d.MaxBuy <= 0 || d.Cap <= 0 || d.Net <= d.MaxBuy {
		t.Fatalf("deal %+v", d)
	}
	o := FlipOptions{Style: StyleCasual, Gold: g(100000), MinProfit: 1}
	f, _, _ := PlanFlips(&FlipInputs{Houses: []FlipHouse{horde, bw}, Items: []FlipItem{crossItem([]FlipLevel{{d.MaxBuy, d.Cap + 50}})}}, o)
	x := crossFlip(f)
	if x == nil || x.BuyUpTo > d.MaxBuy || x.BuyUnits > d.Cap {
		t.Fatalf("at the limit the planner should flip at most the cap: deal %+v, flip %+v", d, x)
	}
	f, _, _ = PlanFlips(&FlipInputs{Houses: []FlipHouse{horde, bw}, Items: []FlipItem{crossItem([]FlipLevel{{d.Net, 10}})}}, o)
	if x := crossFlip(f); x != nil {
		t.Fatalf("no margin at the net price: %+v", x)
	}
}

func TestDealNoLimitWhenFalling(t *testing.T) {
	// The Giant Egg (TestFallingMarketOnlyAtHighRisk): bought on Horde it is a slide, casual says no.
	it := FlipItem{Item: 12207, Name: "Giant Egg", Houses: map[string]*FlipStat{
		"horde":      {Fair: 1398, Min: 795, Sales: 145, SalesPerDay: 60, RobustPerDay: 1000},
		"blackwater": {Fair: 2499, Min: 2395, Sales: 88, SalesPerDay: 60, RobustPerDay: 190, Book: []FlipLevel{{2395, 82}}},
		"alliance":   {Fair: 2411, Min: 2000, Sales: 21, SalesPerDay: 20, RobustPerDay: 100},
	}}
	if d := findDeal(dealsFor([]FlipItem{it}, horde, bw, ally), horde.ID); d != nil {
		t.Fatalf("%+v", d)
	}
}

func TestDealNoLimitWithoutRecentBuyers(t *testing.T) {
	it := crossItem(nil)
	it.Houses["horde"].Sold12 = nil
	if ds := dealsFor([]FlipItem{it}, horde, bw); len(ds) != 0 {
		t.Fatalf("%+v", ds)
	}
}

func TestDealRelistPricedUnderHourlyFloor(t *testing.T) {
	it := FlipItem{Item: 3, Name: "Thing", Houses: map[string]*FlipStat{
		"horde": {Fair: 1200, Min: 1000, Sales: 200, SalesPerDay: 40, RobustPerDay: 500, Book: []FlipLevel{{1000, 30}}},
	}}
	d := findDeal(dealsFor([]FlipItem{it}, horde), horde.ID)
	if d == nil || d.Kind != "relist" || d.SellAt != 999 || d.Near != 30 {
		t.Fatalf("%+v (Near: the 30 listed at 10s compete with a resale at 9.99s)", d)
	}
}

func TestDealKeepsHighestNetPerBuyHouse(t *testing.T) {
	it := crossItem(nil)
	it.Houses["horde"].Fair, it.Houses["horde"].Min, it.Houses["horde"].Clearing = 2000, 2000, 2000
	paid := sold([3]int64{2000, 2000, 30})
	it.Houses["horde"].Sold12, it.Houses["horde"].Sold48 = paid, paid
	it.Houses["horde"].Book = []FlipLevel{{2000, 50}}
	it.Houses["blackwater"].Sales, it.Houses["blackwater"].SalesPerDay, it.Houses["blackwater"].RobustPerDay = 200, 40, 500
	var n int
	var d DealLimit
	for _, x := range dealsFor([]FlipItem{it}, horde, bw) {
		if x.BuyHouse == bw.ID {
			n++
			d = x
		}
	}
	if n != 1 || d.SellHouse != horde.ID {
		t.Fatalf("%d deals from Blackwater, want 1 reselling on Horde: %+v", n, d)
	}
}

// Final review: without order books the cap subtracted every listed unit, so a deep wall 15% over the
// price wiped out the limit of a liquid item. Only supply near the resale competes.
func TestDealCapCountsOnlySupplyNearThePrice(t *testing.T) {
	st, now := dealTestStoreWall(t, 2000)
	d, err := BuildAddonData(context.Background(), st, dealTestHouses, 0.2, 0.25, now, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dl, ok := d.Deals[7]; !ok || dl.Buy[113].Cap < 1 {
		t.Fatalf("a wall 15%% over the price must not cancel the limit: %+v", d.Deals)
	}
}

// Final review: a limit must also pass the planner's expected-profit gate. Listings of this item
// that were cheapest when posted never sold, so the lot ends as leftover stock worth less than it
// cost: PlanFlips rejects it ("deposit"), and so must PlanDeals.
func TestDealNeedsExpectedProfit(t *testing.T) {
	it := FlipItem{Item: 3, Name: "Thing", Houses: map[string]*FlipStat{
		"horde": {Fair: 1200, Min: 1000, Sales: 200, SalesPerDay: 40, RobustPerDay: 500, Book: []FlipLevel{{1000, 30}},
			Front: &FrontStat{N: 1000}},
	}}
	_, funnel, _ := PlanFlips(&FlipInputs{Houses: []FlipHouse{horde}, Items: []FlipItem{{Item: 3, Name: "Thing",
		Houses: map[string]*FlipStat{"horde": {Fair: 1200, Min: 1000, Sales: 200, SalesPerDay: 40, RobustPerDay: 500,
			Book: []FlipLevel{{500, 100}, {1000, 30}}, Front: &FrontStat{N: 1000}}}}}}, FlipOptions{Style: StyleCasual, Gold: g(1000)})
	if fn := funnel["horde → horde"]; fn == nil || fn.Deposit != 1 {
		t.Fatalf("the planner should reject it on expected profit: %+v", fn)
	}
	if d := findDeal(dealsFor([]FlipItem{it}, horde), horde.ID); d != nil {
		t.Fatalf("no limit when the lot is expected to lose: %+v", d)
	}
}

// The collector builds the deal inputs once and takes the flip inputs from them: the same items,
// books, evidence and house sell rates as BuildFlipInputs. Item 7 sells at its usual 1g (not a
// flip); item 8 sells at 10s for a day, then 3 are dumped at 5s (a flip candidate).
func TestFlipSubsetMatchesFlipInputs(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	st.SetItem(ctx, store.Item{ID: 7, Name: "Widget", SellPrice: 100})
	st.SetItem(ctx, store.Item{ID: 8, Name: "Gadget", SellPrice: 100})
	const scans = 30
	t0 := time.Now().Add(-scans * time.Hour).Unix()
	for i := 0; i < scans; i++ {
		cur := []listing.Listing{
			{AuctionID: 1, ItemID: 7, Quantity: int64(70 - 2*i), UnitPrice: 10000, TimeLeft: listing.VeryLong},
			{AuctionID: 2, ItemID: 8, Quantity: int64(80 - 2*i), UnitPrice: 1000, TimeLeft: listing.VeryLong},
		}
		if i == scans-1 {
			cur = append(cur, listing.Listing{AuctionID: 3, ItemID: 8, Quantity: 3, UnitPrice: 500, TimeLeft: listing.Long})
		}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: t0 + int64(i)*3600, SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, cur); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(t0+(scans-1)*3600, 0)
	if _, err := rollup.Range(ctx, st.DB, now.AddDate(0, 0, -2), now, rollup.Options{}); err != nil {
		t.Fatal(err)
	}
	want, err := BuildFlipInputs(ctx, st, dealTestHouses, 0.2, now)
	if err != nil {
		t.Fatal(err)
	}
	all, err := BuildDealInputs(ctx, st, dealTestHouses, 0.2, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != 2 || len(want.Items) != 1 {
		t.Fatalf("fixture: %d deal items, %d flip items", len(all.Items), len(want.Items))
	}
	wb, _ := json.Marshal(want)
	gb, _ := json.Marshal(all.FlipSubset())
	if string(wb) != string(gb) {
		t.Fatalf("flip subset differs:\n got %s\nwant %s", gb, wb)
	}
}
