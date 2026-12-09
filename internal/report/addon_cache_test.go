package report

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

// The addon's scans and closed-auction counts kept between refreshes give the same stats as
// reading the whole window again: after new scans, a scan applied out of order (gear after a later commodity
// scan), and closures falling out of the window.
func TestStatsCacheMatchesFullRead(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	houses := []FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}}
	t0 := time.Now().Add(-60 * time.Hour).Truncate(time.Hour).Unix()
	scan := func(i int, kind listing.Kind) {
		var ls []listing.Listing
		if kind == listing.Commodity {
			// A fresh lot each scan; last scan's goes (bought or expired), and a stack shrinks.
			ls = []listing.Listing{
				{AuctionID: int64(1000 + i), ItemID: 7, Quantity: int64(5 + i%3), UnitPrice: int64(900 + 10*(i%5)), TimeLeft: listing.VeryLong},
				{AuctionID: 1, ItemID: 8, Quantity: int64(200 - 2*i), UnitPrice: 500, TimeLeft: listing.VeryLong},
			}
		} else {
			ls = []listing.Listing{{AuctionID: int64(5000 + i), ItemID: 9, Quantity: 1, Buyout: int64(40000 + 100*i), TimeLeft: listing.Long}}
		}
		off := int64(30) // gear publishes a little before commodities
		if kind == listing.Gear {
			off = 0
		}
		sn := store.Snapshot{HouseID: 113, Kind: kind, FetchedAt: t0 + int64(i)*3600 + off, SHA256: fmt.Sprint(kind, i)}
		if _, err := st.ApplySnapshot(ctx, sn, ls); err != nil {
			t.Fatal(err)
		}
	}
	stats := func(now int64, c *StatsCache) []AddonStats {
		s, err := LoadAddonStats(ctx, st, houses, 1, 0.25, time.Unix(now, 0), c)
		if err != nil {
			t.Fatal(err)
		}
		sort.Slice(s, func(i, j int) bool { return s[i].Item < s[j].Item })
		return s
	}
	c := NewStatsCache()
	for i := 0; i < 30; i++ {
		scan(i, listing.Commodity)
		scan(i, listing.Gear)
	}
	now := t0 + 29*3600 + 60
	if got, want := stats(now, c), stats(now, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("first refresh:\n got %+v\nwant %+v", got, want)
	}
	// The next hour's commodity scan is applied and read before its gear scan, which closed earlier.
	scan(30, listing.Commodity)
	now = t0 + 30*3600 + 10
	stats(now, c)
	scan(30, listing.Gear)
	for i := 31; i < 50; i++ {
		scan(i, listing.Commodity)
		scan(i, listing.Gear)
	}
	now = t0 + 49*3600 + 60
	got, want := stats(now, c), stats(now, nil)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after more scans:\n got %+v\nwant %+v", got, want)
	}
	// Only the window is kept: a day of scans, 24 of each kind, and closures from it.
	h := c.houses[113]
	if len(h.scans) != 48 {
		t.Errorf("cached scans = %d, want 48", len(h.scans))
	}
	for at := range h.buckets {
		if at < now-86400 {
			t.Errorf("closures at %d kept, before the window", at)
		}
	}
	sold := 0.0
	for _, s := range want {
		for _, v := range s.SoldPerDay {
			sold += v
		}
	}
	if len(want) != 3 || sold == 0 {
		t.Fatalf("fixture: %d items, %.1f sold a day", len(want), sold)
	}
}
