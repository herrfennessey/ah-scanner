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

// 48 hourly scans: item 7 is listed at 1000 in the Berlin 09–12 block and at 800 otherwise, each
// regime its own auction whose quantity drops 2 an hour (partial buys).
func TestAddonStatsBucketsByBerlinBlock(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	st.SetItem(ctx, store.Item{ID: 7, Name: "Widget", SellPrice: 500})
	now := time.Now().Truncate(time.Hour)
	t0 := now.Add(-48 * time.Hour)
	var lastPrice int64
	for i := 0; i < 48; i++ {
		ts := t0.Add(time.Duration(i) * time.Hour)
		lt := ts.In(rollup.Berlin)
		price, regime := int64(800), int64(2)
		if lt.Hour()/3 == 3 {
			price, regime = 1000, 1
		}
		id := int64(lt.YearDay())*10 + regime
		l := []listing.Listing{{AuctionID: id, ItemID: 7, Quantity: int64(500 - 2*i), UnitPrice: price, TimeLeft: listing.VeryLong}}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: ts.Unix(), SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, l); err != nil {
			t.Fatal(err)
		}
		lastPrice = price
	}
	stats, err := LoadAddonStats(ctx, st, []FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}}, 14, 0.25, now)
	if err != nil {
		t.Fatal(err)
	}
	var s *AddonStats
	for i := range stats {
		if stats[i].Item == 7 && stats[i].House == 113 {
			s = &stats[i]
		}
	}
	if s == nil {
		t.Fatalf("item 7 missing from %+v", stats)
	}
	if s.TypFloor[3] != 1000 || s.TypFloor[0] != 800 {
		t.Errorf("TypFloor = %v, want 1000 in block 3 and 800 in block 0", s.TypFloor)
	}
	if s.SoldPerDay[3] <= 0 {
		t.Errorf("SoldPerDay[3] = %v, want > 0", s.SoldPerDay[3])
	}
	if s.Floor != lastPrice {
		t.Errorf("Floor = %d, want the last scan's %d", s.Floor, lastPrice)
	}
	if s.SellPrice != 500 {
		t.Errorf("SellPrice = %d, want 500", s.SellPrice)
	}
	if s.SaleEvents < 10 {
		t.Errorf("SaleEvents = %d, want >= 10", s.SaleEvents)
	}
}
