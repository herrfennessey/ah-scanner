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

// dealTestStore: item 7 always listed at 10s on Horde (70 units, 12 left), selling 2 an hour for
// 30 hours. Never 15% under its value, so the flip inputs skip it; the deal inputs must not.
func dealTestStore(t *testing.T) (*store.Store, time.Time) {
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
		cur := []listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: int64(70 - 2*i), UnitPrice: 1000, TimeLeft: listing.VeryLong}}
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
	if !s.Evidence || s.Sales < 5 || len(s.Book) != 0 || s.Beyond != 0 {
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
	if d == nil || d.Kind != "relist" || d.SellAt != 999 {
		t.Fatalf("%+v", d)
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
