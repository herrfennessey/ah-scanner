package collector

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/config"
	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/profession"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

func TestCraftBatchFor(t *testing.T) {
	c := config.Craft{Batch: 12, BatchByProfession: map[string]int64{"cooking": 20}}
	if c.BatchFor("cooking") != 20 || c.BatchFor("leatherworking") != 12 {
		t.Errorf("got %d %d", c.BatchFor("cooking"), c.BatchFor("leatherworking"))
	}
	if (config.Craft{}).BatchFor("leatherworking") != 10 {
		t.Error("unset batch should be 10")
	}
	if config.Default().Craft.BatchFor("leatherworking") != 10 {
		t.Error("default batch should be 10")
	}
}

// Six days of hourly Horde scans with Rugged Leather listed (sold out at the last one). The first
// refresh stores only the last 4 days; the next scan adds itself and drops the oldest point.
func TestRefreshCraftBackfillsAndAppends(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	now := time.Now().Truncate(time.Hour)
	t0 := now.Add(-6 * 24 * time.Hour).Unix()
	leather := listing.Listing{AuctionID: 1, ItemID: 8170, Quantity: 200, UnitPrice: 50, TimeLeft: listing.VeryLong}
	n := 6*24 + 1
	for i := 0; i < n; i++ {
		var ls []listing.Listing
		if i < n-1 {
			l := leather
			l.AuctionID = int64(1 + i/40) // relisted every 40 h, so none outlives its time
			ls = append(ls, l)
		}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: t0 + int64(i)*3600, SHA256: string(rune('A' + i))}
		if _, err := st.ApplySnapshot(ctx, sn, ls); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Craft{Batch: 10}
	tm, err := RefreshCraft(ctx, st, cfg, 113, now, 30)
	if err != nil {
		t.Fatal(err)
	}
	ps, _ := st.CraftPoints(ctx, 113, 0)
	if len(ps) < 95 || len(ps) > 97 || ps[0].TS < now.Unix()-4*86400 {
		t.Fatalf("%d points from %d: want the last 4 days (~96)", len(ps), ps[0].TS)
	}
	var last map[string]int64
	json.Unmarshal(ps[len(ps)-1].Data, &last)
	var mid map[string]int64
	json.Unmarshal(ps[len(ps)/2].Data, &mid)
	if last["15564"] != -1 || mid["15564"] != 10*5*50 {
		t.Fatalf("Rugged Armor Kit: last %d (want -1), mid %d (want 2500)", last["15564"], mid["15564"])
	}
	if g := tm[15564]; g.State != "short" || g.Crafts != 10 {
		t.Fatalf("timing %+v, want short with 10 crafts", g)
	}

	// The next scan has leather again.
	l := leather
	l.AuctionID = 99
	sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now.Unix() + 3600, SHA256: "next"}
	if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{l}); err != nil {
		t.Fatal(err)
	}
	tm, err = RefreshCraft(ctx, st, cfg, 113, now.Add(time.Hour), 30)
	if err != nil {
		t.Fatal(err)
	}
	ps2, _ := st.CraftPoints(ctx, 113, 0)
	if ps2[len(ps2)-1].TS != now.Unix()+3600 || len(ps2) != len(ps) {
		t.Fatalf("after one scan: %d points ending %d, want %d ending %d", len(ps2), ps2[len(ps2)-1].TS, len(ps), now.Unix()+3600)
	}
	if g := tm[15564]; g.State != "craft" || g.Cost != 2500 || g.Median != 2500 {
		t.Fatalf("timing %+v, want craft at 2500", g)
	}
}

func TestAddonCrafts(t *testing.T) {
	got := AddonCrafts(map[int64]profession.Timing{252487: {State: "craft", Pct: -0.12, Crafts: 10}})
	if c := got[252487]; c.State != "craft" || c.Pct != -0.12 || c.Crafts != 10 || len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if AddonCrafts(nil) == nil {
		t.Fatal("nil map: want empty")
	}
}
