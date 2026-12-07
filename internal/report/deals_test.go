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

// dealTestStore: item 7 always listed at 10s on Horde, selling 2 an hour for 30 hours. Never 15%
// under its value, so the flip inputs skip it; the deal inputs must not.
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
		cur := []listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: int64(100 - 2*i), UnitPrice: 1000, TimeLeft: listing.VeryLong}}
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
