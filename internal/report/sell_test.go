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

// Each new listing is placed against the cheapest one in the snapshot it first appeared in, not
// the cheapest now: a 10.40g listing beside a 10g one is "≤5% above min" even after both go.
func TestSellPositionsAgainstTheSnapshotThatFirstListedThem(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	l := func(id, price int64) listing.Listing {
		return listing.Listing{AuctionID: id, ItemID: 7, Quantity: 5, UnitPrice: price, TimeLeft: listing.VeryLong}
	}
	t0 := time.Now().Add(-5 * time.Hour).Unix()
	scans := [][]listing.Listing{
		{l(1, 900)},                         // listed before tracking began: post time unknown, skipped
		{l(1, 900), l(2, 900), l(3, 940)},   // cheapest, ≤5% above
		{l(3, 940), l(4, 1000), l(5, 2000)}, // min now 940: 5–15% above, >15% above
		{l(5, 2000)},                        // min 2000: the old listings keep their positions
	}
	for i, cur := range scans {
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: t0 + int64(i)*3600, SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, cur); err != nil {
			t.Fatal(err)
		}
	}
	a, err := AnalyzeSell(ctx, st, SellOptions{Options: Options{HouseID: 113, Cut: 0.05, Now: time.Unix(t0+4*3600, 0)}, Item: "7"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, p := range a.Positions {
		got[p.Label] = p.Posted
	}
	want := map[string]int64{"cheapest": 1, "≤5% above min": 1, "5–15% above": 1, ">15% above": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) || a.Auctions != 4 || a.Snapshots != 4 {
		t.Fatalf("positions %v (want %v), %d auctions, %d snapshots", got, want, a.Auctions, a.Snapshots)
	}
}
