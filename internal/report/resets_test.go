package report

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

// plateau: 100 dumped at 25s under a shelf of 600 at 35s, where 40 buyers paid in the last 12 hours.
func plateau() FlipItem {
	paid := sold([3]int64{3500, 900, 40})
	return FlipItem{Item: 7, Name: "Widget", Deposit: 10, Houses: map[string]*FlipStat{
		"horde": {Min: 2500, Sales24: 80, Evidence: true, Sold12: paid, Sold48: sold([3]int64{3500, 3000, 150}),
			Book: []FlipLevel{{2500, 100}, {3500, 600}, {9000, 5000}}},
	}}
}

func at35(Key) int64 { return 3500 }

func TestResetBuysTheDumpAndMatchesTheShelf(t *testing.T) {
	r := PlanResets([]FlipItem{plateau()}, horde, at35, ResetOptions{})
	if len(r) != 1 {
		t.Fatalf("%+v", r)
	}
	// 100 x 35s less 5%, the 25g they cost and a 24-hour deposit (3x the 8-hour one).
	if x := r[0]; x.Units != 100 || x.BuyUpTo != 2500 || x.Cost != 250000 || x.SellAt != 3500 || x.Profit != 332500-250000-3000 || x.Bought12 != 40 ||
		x.Paid12 != 900 || x.Hours != 2 {
		t.Fatalf("%+v", x)
	}
}

func TestResetOnlyToThePriceItUsuallyIs(t *testing.T) {
	// At 25s for days: a shelf at 35s is only what sellers ask.
	if r := PlanResets([]FlipItem{plateau()}, horde, func(Key) int64 { return 2500 }, ResetOptions{}); len(r) != 0 {
		t.Fatalf("%+v", r)
	}
	// Usually 90s: the higher shelf pays more, but nobody bought there lately.
	if r := PlanResets([]FlipItem{plateau()}, horde, func(Key) int64 { return 9000 }, ResetOptions{}); len(r) != 1 || r[0].SellAt != 3500 {
		t.Fatalf("%+v", r)
	}
}

func TestResetGates(t *testing.T) {
	for name, change := range map[string]func(*FlipStat){
		"under 10 bought at the shelf in 12 h": func(s *FlipStat) { s.Sold12 = sold([3]int64{3500, 900, 9}) },
		"a quiet market":                       func(s *FlipStat) { s.Sales24 = 49 },
		"a shelf thinner than the dump":        func(s *FlipStat) { s.Book[1].Q = 99 },
		"won't sell out in 12 h":               func(s *FlipStat) { s.Sold12 = sold([3]int64{3500, 99, 40}) },
		"buyers took it cheaper":               func(s *FlipStat) { s.Sold12 = sold([3]int64{3500, 50, 20}, [3]int64{2500, 5000, 100}) },
		"under 20% return":                     func(s *FlipStat) { s.Book[0].P = 2800 },
		"under 3g":                             func(s *FlipStat) { s.Book[0].Q = 30 },
	} {
		it := plateau()
		change(it.Houses["horde"])
		if r := PlanResets([]FlipItem{it}, horde, at35, ResetOptions{}); len(r) != 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if r := PlanResets([]FlipItem{plateau()}, horde, at35, ResetOptions{MaxCost: 249999}); len(r) != 0 {
		t.Errorf("over the most to spend: %+v", r)
	}
}

// 30 hourly scans at 35s, then a dump: the usual price is read from the scans, commodities only.
func TestFindResetsReadsTheUsualPrice(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	now := time.Now()
	for i := 0; i <= 30; i++ {
		cur := []listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: 600, UnitPrice: 3500, TimeLeft: listing.VeryLong}}
		if i == 30 {
			cur = append(cur, listing.Listing{AuctionID: 2, ItemID: 7, Quantity: 100, UnitPrice: 2500, TimeLeft: listing.Long})
		}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now.Add(time.Duration(i-30) * time.Hour).Unix(), SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, cur); err != nil {
			t.Fatal(err)
		}
	}
	in := &FlipInputs{Houses: []FlipHouse{horde}, Items: []FlipItem{plateau()}}
	r, err := FindResets(ctx, st, in, horde, now, ResetOptions{})
	if err != nil || len(r) != 1 || r[0].SellAt != 3500 {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := st.DB.Exec(`UPDATE snapshot SET kind='gear'`); err != nil {
		t.Fatal(err)
	}
	if r, err := FindResets(ctx, st, in, horde, now, ResetOptions{}); err != nil || len(r) != 0 {
		t.Fatalf("gear: %v %+v", err, r)
	}
}

// Gold alone doesn't decide: what matters is whether it sells out in 12 hours, up to 100g.
func TestResetSellsOutInHalfADay(t *testing.T) {
	it := plateau() // 900 bought at 35s or more in 12 hours
	it.Houses["horde"].Sold12 = sold([3]int64{3500, 100, 40})
	if r := PlanResets([]FlipItem{it}, horde, at35, ResetOptions{}); len(r) != 1 || r[0].Hours != 12 {
		t.Fatalf("100 units, 100 bought in 12 hours: %+v", r)
	}
	it = plateau()
	it.Houses["horde"].Book = []FlipLevel{{2500, 300}, {3500, 600}, {9000, 5000}} // 75g
	if r := PlanResets([]FlipItem{it}, horde, at35, ResetOptions{}); len(r) != 1 || r[0].Hours != 4 {
		t.Fatalf("75g selling out in 4 hours: %+v", r)
	}
	it.Houses["horde"].Book = []FlipLevel{{2500, 480}, {3500, 600}, {9000, 5000}} // 120g
	if r := PlanResets([]FlipItem{it}, horde, at35, ResetOptions{}); len(r) != 0 {
		t.Fatalf("over 100g: %+v", r)
	}
}
