package report

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

func TestProvenPriceAgreesWithAtOrAbove(t *testing.T) {
	l := sold([3]int64{2500, 100, 50}, [3]int64{3500, 900, 8}, [3]int64{3700, 10, 2}, [3]int64{9000, 1, 1})
	p := provenPrice(l, 10)
	if _, n := atOrAbove(l, p); n < 10 {
		t.Errorf("%d has only %d purchases", p, n)
	}
	if _, n := atOrAbove(l, p+1); n >= 10 {
		t.Errorf("%d still has %d purchases: not the highest", p+1, n)
	}
	if p < 3500 || p >= 3700 {
		t.Errorf("proven at %d", p)
	}
	if p := provenPrice(l, 100); p != 0 {
		t.Errorf("too few purchases: %d", p)
	}
}

// 30 hourly scans with the widget's lowest price at 35s.
func ledgeStore(t *testing.T) (*store.Store, time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	now := time.Now()
	for i := 0; i < 30; i++ {
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now.Add(time.Duration(i-30) * time.Hour).Unix(), SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: 600, UnitPrice: 3500, TimeLeft: listing.VeryLong}}); err != nil {
			t.Fatal(err)
		}
	}
	return st, now
}

func TestLedgeLimits(t *testing.T) {
	st, now := ledgeStore(t)
	limits := func(change func(*FlipItem)) map[int64]AddonLedge {
		it := plateau()
		it.Houses["horde"].Book = nil // no dump in the hourly book: the addon looks for one live
		change(&it)
		l, err := LedgeLimits(context.Background(), st, &FlipInputs{Items: []FlipItem{it}}, horde, now)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	l := limits(func(*FlipItem) {})[7]
	if l.Name != "Widget" || l.MaxUnits != 900 || l.Deposit != 30 || l.MaxShelf < 3500 || l.MaxShelf > 3570 ||
		len(l.Paid) != 1 || l.Paid[0] != (PaidTo{l.MaxShelf, 900}) {
		t.Errorf("%+v", l)
	}
	// Buyers paying more than usual doesn't raise the shelf past 2% over the usual price.
	if l := limits(func(it *FlipItem) { it.Houses["horde"].Sold12 = sold([3]int64{9000, 900, 40}) })[7]; l.MaxShelf != 3570 {
		t.Errorf("shelf over the usual price: %+v", l)
	}
	// Buyers paying less than usual lower it.
	if l := limits(func(it *FlipItem) { it.Houses["horde"].Sold12 = sold([3]int64{3000, 900, 40}) })[7]; l.MaxShelf < 3000 || l.MaxShelf > 3100 {
		t.Errorf("shelf over what buyers paid: %+v", l)
	}
	for name, change := range map[string]func(*FlipItem){
		"a quiet market":        func(it *FlipItem) { it.Houses["horde"].Sales24 = 49 },
		"too few purchases":     func(it *FlipItem) { it.Houses["horde"].Sold12 = sold([3]int64{3500, 900, 9}) },
		"no price history":      func(it *FlipItem) { it.Item = 8 },
		"a random-suffix item":  func(it *FlipItem) { it.Variant = "x" },
		"not sold on the house": func(it *FlipItem) { it.Houses = map[string]*FlipStat{} },
	} {
		if l := limits(change); len(l) != 0 {
			t.Errorf("%s: %+v", name, l)
		}
	}
}

func TestAddonLuaLedges(t *testing.T) {
	d := &AddonData{LedgeHouse: 113, Ledges: map[int64]AddonLedge{7: {Name: "Widget", MaxShelf: 3570, MaxUnits: 1500, Deposit: 30.5,
		Paid: []PaidTo{{3570, 900}, {3200, 1000}}}}}
	want := "ledgerule={house=113,profit=30000,cost=1000000,roi=0.2,gap=1.1,band=1.05,clear=12},\nledges={\n[7]={nm=\"Widget\",t=3570,n=1500,d=30.5,v={3570,900,3200,1000}},\n},\n}\n"
	if lua := string(d.Lua()); !strings.HasSuffix(lua, want) {
		t.Errorf("Lua\n%s\nwant suffix\n%s", lua, want)
	}
}

// The addon reads the units bought at a shelf price or more off the ladder: the same as atOrAbove from
// the top down to half of it, and never more below.
func TestPaidLadderAgreesWithAtOrAbove(t *testing.T) {
	l := sold([3]int64{1200, 5, 1}, [3]int64{3500, 900, 8}, [3]int64{3600, 30, 3}, [3]int64{2000, 70, 9},
		[3]int64{2600, 11, 4}, [3]int64{9000, 1, 1}, [3]int64{3400, 40, 2})
	top := int64(3570)
	v := paidLadder(l, top)
	paid := func(s int64) int64 { // as Ledges.lua reads it
		var u int64
		for _, p := range v {
			if s > p.Upto {
				break
			}
			u = p.Units
		}
		return u
	}
	for s := int64(1); s <= top; s++ {
		want, _ := atOrAbove(l, s)
		if got := paid(s); s >= top/2 && got != want || got > want {
			t.Fatalf("shelf %d: %d, want %d (%+v)", s, got, want, v)
		}
	}
	if paid(top+1) != 0 {
		t.Errorf("over the top: %d", paid(top+1))
	}
}
