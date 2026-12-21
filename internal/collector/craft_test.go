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
	"github.com/herrfennessey/ah-scanner/internal/report"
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
	st, now := craftFixture(t)
	ctx := context.Background()
	leather := listing.Listing{AuctionID: 1, ItemID: 8170, Quantity: 200, UnitPrice: 50, TimeLeft: listing.VeryLong}
	testRefreshCraft(t, ctx, st, now, leather)
}

func craftFixture(t *testing.T) (*store.Store, time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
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
	return st, now
}

func testRefreshCraft(t *testing.T, ctx context.Context, st *store.Store, now time.Time, leather listing.Listing) {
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
	at := time.Unix(1_800_000_000, 0)
	got := AddonCrafts(map[int64]profession.Signal{
		1: {Verdict: profession.VerdictCraft, Profit: 36700, At: at.Unix()},
		2: {Verdict: profession.VerdictHold, Profit: 700, Recover: 10421, At: at.Unix()},
		3: {Verdict: profession.VerdictNo, Profit: 5, At: at.Unix()},
	}, at)
	if len(got) != 2 || got[1] != (report.AddonCraft{State: "now", Profit: 36700}) || got[2] != (report.AddonCraft{State: "hold", Profit: 700, Recover: 10421}) {
		t.Fatalf("got %+v", got)
	}
	if AddonCrafts(nil, at) == nil {
		t.Fatal("nil map: want empty")
	}
}

// A new batch size must not be judged against history priced for the old one: the history is
// rebuilt, so every point is priced at the new size.
func TestRefreshCraftRebuildsOnBatchChange(t *testing.T) {
	st, now := craftFixture(t)
	ctx := context.Background()
	if _, err := RefreshCraft(ctx, st, config.Craft{Batch: 10}, 113, now, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := RefreshCraft(ctx, st, config.Craft{Batch: 20}, 113, now, 30); err != nil {
		t.Fatal(err)
	}
	ps, _ := st.CraftPoints(ctx, 113, 0)
	for _, p := range ps[:len(ps)-1] {
		var m map[string]int64
		json.Unmarshal(p.Data, &m)
		if m["15564"] != 20*5*50 {
			t.Fatalf("point %d priced %d, want %d (20 crafts)", p.TS, m["15564"], 20*5*50)
		}
	}
	if len(ps) < 95 {
		t.Fatalf("%d points after the rebuild, want ~96", len(ps))
	}
}

func TestRefreshCraftTimingsCarryTheirTime(t *testing.T) {
	st, now := craftFixture(t)
	tm, err := RefreshCraft(context.Background(), st, config.Craft{Batch: 10}, 113, now, 30)
	if err != nil {
		t.Fatal(err)
	}
	if g := tm[15564]; g.At != now.Unix() {
		t.Fatalf("At %d, want the newest scan %d", g.At, now.Unix())
	}
}

func TestAddonCraftsDropsStale(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	got := AddonCrafts(map[int64]profession.Signal{
		1: {Verdict: "craft", At: now.Unix() - 3600},
		2: {Verdict: "craft", At: now.Unix() - 7*3600},
	}, now)
	if _, ok := got[1]; !ok || len(got) != 1 {
		t.Fatalf("got %+v, want only the fresh one", got)
	}
}

var craftTestHouses = []report.FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}}

// leatherScan adds a scan an hour after craftFixture's last, with leather to craft from.
func leatherScan(t *testing.T, st *store.Store, now time.Time) time.Time {
	t.Helper()
	at := now.Add(time.Hour)
	l := listing.Listing{AuctionID: 99, ItemID: 8170, Quantity: 200, UnitPrice: 50, TimeLeft: listing.VeryLong}
	sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: at.Unix(), SHA256: "next"}
	if _, err := st.ApplySnapshot(context.Background(), sn, []listing.Listing{l}); err != nil {
		t.Fatal(err)
	}
	return at
}

// Cheap materials for something nobody buys are no reason to craft it.
func TestCraftSignalsNeedBuyers(t *testing.T) {
	st, now := craftFixture(t)
	at := leatherScan(t, st, now)
	sig, err := CraftSignals(context.Background(), st, craftTestHouses, 0.15, 113, at)
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := sig[15564]; ok {
		t.Fatalf("Rugged Armor Kit with no buyers: %+v", g)
	}
}

// Gear and commodities are separate feeds: with one stalled, a verdict rests on old listings
// however fresh the other is, so none may reach the tooltip.
func TestCraftSignalsDropWhenOneFeedStalls(t *testing.T) {
	st, now := craftFixture(t)
	ctx := context.Background()
	kit := listing.Listing{AuctionID: 500, ItemID: 15564, Quantity: 1, UnitPrice: 20000, TimeLeft: listing.VeryLong}
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: now.Unix() - 9*3600, SHA256: "kit"}, []listing.Listing{kit}); err != nil {
		t.Fatal(err)
	}
	at := leatherScan(t, st, now)
	for i := 0; i < 3; i++ {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_first, qty_last, first_seen, last_seen, closed_at, outcome)
			VALUES (113,'gear',?,15564,'',20000,1,1,?,?,?,'sold')`, 600+i, now.Unix()-12*3600, now.Unix()-10*3600, now.Unix()-10*3600); err != nil {
			t.Fatal(err)
		}
	}
	sig, err := CraftSignals(ctx, st, craftTestHouses, 0.15, 113, at)
	if err != nil {
		t.Fatal(err)
	}
	if sig[15564].Verdict != "craft" {
		t.Fatalf("fixture: want a craft verdict, got %+v", sig[15564])
	}
	if got := AddonCrafts(sig, at); len(got) != 0 {
		t.Errorf("gear 10 h old: %+v", got)
	}
}

// The page and the tooltip must show the same price, verdict and profit for the same scan.
func TestPageAndAddonAgree(t *testing.T) {
	st, now := craftFixture(t)
	at := leatherScan(t, st, now)
	ctx := context.Background()
	// Rugged Armor Kits usually sell at 2g and are listed from 1g50s now.
	kit := listing.Listing{AuctionID: 500, ItemID: 15564, Quantity: 1, UnitPrice: 15000, TimeLeft: listing.VeryLong}
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: at.Unix(), SHA256: "kit"}, []listing.Listing{kit}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_first, qty_last, first_seen, last_seen, closed_at, outcome)
			VALUES (113,'gear',?,15564,'',20000,1,1,?,?,?,'sold')`, 600+i, at.Unix()-9000, at.Unix()-7200, at.Unix()-7200); err != nil {
			t.Fatal(err)
		}
	}
	houses := CraftHouses(craftTestHouses, 113)
	p, _ := profession.Find("leatherworking")
	m, hs, err := profession.Load(ctx, st.DB, p, 113, houses, at)
	if err != nil {
		t.Fatal(err)
	}
	var page *profession.Row
	for _, r := range profession.Rows(p, m, profession.Opts{Houses: hs, DepositRate: 0.15, MinProfit: profession.DefaultMinProfit(p.Key)}) {
		if r.Item == 15564 {
			page = &r
		}
	}
	if page == nil || page.Verdict != "craft" || page.Houses[0].Ask != 15000 || page.Houses[0].Usual != 20000 {
		t.Fatalf("page: %+v", page)
	}
	ad, err := report.BuildAddonData(ctx, st, craftTestHouses, 0.15, 0.25, at, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pr := ad.Prices[15564][113]; pr.Ask != page.Houses[0].Ask || pr.Usual != page.Houses[0].Usual {
		t.Errorf("tooltip price %+v, page %+v", pr, page.Houses[0])
	}
	sig, err := CraftSignals(ctx, st, craftTestHouses, 0.15, 113, at)
	if err != nil {
		t.Fatal(err)
	}
	if g := sig[15564]; g.Verdict != page.Verdict || g.Profit != page.Houses[0].Profit || g.At != at.Unix() {
		t.Errorf("tooltip signal %+v, page %+v", g, page)
	}
}
