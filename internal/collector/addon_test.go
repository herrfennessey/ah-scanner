package collector

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/config"
	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

// A day of hourly scans with steady partial buys: the addon file is stored and names the item.
func TestRefreshAddonStoresLua(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	st.UpsertHouse(ctx, 116, "Blackwater Auction House", "blackwater")
	st.SetItem(ctx, store.Item{ID: 8170, Name: "Rugged Leather", SellPrice: 500})
	// Rugged Armor Kit (15564) is crafted, Black Lotus isn't: both listed on both houses.
	for i, h := range []int64{113, 116} {
		sn := store.Snapshot{HouseID: h, Kind: listing.Gear, FetchedAt: time.Now().Add(-time.Hour).Unix(), SHA256: fmt.Sprint("g", i)}
		if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{{AuctionID: 50, ItemID: 15564, Quantity: 1, UnitPrice: 700, TimeLeft: listing.VeryLong},
			{AuctionID: 51, ItemID: 13468, Quantity: 1, UnitPrice: 900, TimeLeft: listing.VeryLong}}); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Now().Add(-24 * time.Hour).Unix()
	for i := 0; i < 24; i++ {
		l := []listing.Listing{{AuctionID: 1, ItemID: 8170, Quantity: int64(200 - 3*i), UnitPrice: 1800, TimeLeft: listing.VeryLong}}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: t0 + int64(i)*3600, SHA256: fmt.Sprint(i)}
		if _, err := st.ApplySnapshot(ctx, sn, l); err != nil {
			t.Fatal(err)
		}
	}
	c := &Collector{Cfg: config.Default(), Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Houses: []House{{ID: 113, Faction: "horde", Cut: 0.05}, {ID: 116, Faction: "blackwater", Cut: 0.15}}}
	if err := c.RefreshAddon(ctx, nil); err != nil {
		t.Fatal(err)
	}
	_, b, err := st.LoadAddonCache(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("AHC_DATA = {")) || !bytes.Contains(b, []byte("[8170]={best=113")) {
		t.Fatalf("addon cache = %q", b)
	}
	// Crafted products are only ever sold on Horde.
	for _, want := range []string{"\n[15564]={[113]={p=700,c=700}},\n", "\n[13468]={[113]={p=900,c=900},[116]={p=900,c=900}},\n"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("addon file lacks %q:\n%s", want, b)
		}
	}
}

// A broken addon build must not stop the Supply page from refreshing.
func TestRefreshAfterPublishSurvivesAddonFailure(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: time.Now().Add(-time.Hour).Unix(), SHA256: "a"}
	if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: 5, UnitPrice: 100, TimeLeft: listing.Long}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `DROP TABLE addon_cache`); err != nil {
		t.Fatal(err)
	}
	c := &Collector{Cfg: config.Default(), Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Houses: []House{{ID: 113, Faction: "horde", Cut: 0.05}}}
	if err := c.RefreshAfterPublish(ctx); err != nil {
		t.Fatalf("RefreshAfterPublish = %v, want the addon failure logged and the rest done", err)
	}
	if at, b, err := st.LoadSupplyCache(ctx); err != nil || b == nil {
		t.Fatalf("supply cache at %d = %v (%v), want it refreshed", at, b, err)
	}
}
