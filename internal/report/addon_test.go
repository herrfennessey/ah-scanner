package report

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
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
	stats, err := LoadAddonStats(ctx, st, []FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}}, 14, 0.25, now, nil)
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

func addonTestStats(item, house int64) AddonStats {
	s := AddonStats{Item: item, House: house, Commodity: true, SaleEvents: 50, SellPrice: 500, Floor: 1000, Listed: 100}
	for b := 0; b < addonBlocks; b++ {
		s.TypFloor[b], s.TypListed[b], s.SoldPerDay[b] = 900, 100, 50
	}
	s.TypFloor[3] = 1000
	return s
}

var addonTestHouses = []FlipHouse{{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true},
	{ID: 116, Faction: "blackwater", Cut: 0.15, DepositMult: 5, Tracked: true}}

func berlinAt(hour int) time.Time {
	return time.Date(2026, 12, 7, hour, 20, 0, 0, rollup.Berlin)
}

func TestAddonScheduleFollowsBestBlocks(t *testing.T) {
	now := berlinAt(1)
	d := PlanAddon([]AddonStats{addonTestStats(1, 113)}, addonTestHouses, 0.2, DefaultAddonParams(), now)
	if d.Start != now.Truncate(time.Hour).Unix() {
		t.Fatalf("Start = %d, want the hour of now", d.Start)
	}
	s := d.Items[1].Houses[113].Sched
	if len(s) != 48 {
		t.Fatalf("len(Sched) = %d, want 48", len(s))
	}
	for i := 0; i < 48; i++ {
		want := byte('H')
		if addonBlock(d.Start+int64(i)*3600) == 3 {
			want = 'S'
		}
		if s[i] != want {
			t.Errorf("hour %d (Berlin block %d) = %c, want %c", i, addonBlock(d.Start+int64(i)*3600), s[i], want)
		}
	}
	for i := 0; i+24 <= 48; i++ {
		if !strings.Contains(s[i:i+24], "S") {
			t.Errorf("no S in hours %d..%d", i, i+23)
		}
	}
}

func TestAddonCurrentHourHoldsOnSupplySurge(t *testing.T) {
	st := addonTestStats(1, 113)
	st.Floor, st.Listed = 700, 200 // 30% under the block's usual price, 2× the usual supply
	d := PlanAddon([]AddonStats{st}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(10))
	s := d.Items[1].Houses[113].Sched
	if s[0] != 'H' {
		t.Errorf("Sched[0] = %c, want H during a supply surge", s[0])
	}
	if s[1] != 'S' {
		t.Errorf("Sched[1] = %c, want S (the surge only overrides the current hour)", s[1])
	}
}

func TestAddonWindowFromSellTime(t *testing.T) {
	for _, c := range []struct{ secs, want int64 }{{3600, 50400}, {0, 259200}, {10 * 86400, 604800}, {60, 43320}} {
		st := addonTestStats(1, 113)
		st.MedianSellSecs = c.secs
		d := PlanAddon([]AddonStats{st}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
		if got := d.Items[1].Houses[113].Window; got != c.want {
			t.Errorf("MedianSellSecs %d: Window = %d, want %d", c.secs, got, c.want)
		}
	}
}

func TestAddonDeposit24h(t *testing.T) {
	d := PlanAddon([]AddonStats{addonTestStats(1, 113), addonTestStats(1, 116)}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	if got := d.Items[1].Houses[116].Deposit; got != 1500 {
		t.Errorf("Blackwater deposit = %d, want 1500 (3 × 500 × 0.2 × 5)", got)
	}
	if got := d.Items[1].Houses[113].Deposit; got != 300 {
		t.Errorf("Horde deposit = %d, want 300", got)
	}
}

func TestAddonBestHouse(t *testing.T) {
	p := DefaultAddonParams()
	// Same prices: Horde nets more (lower cut and deposit).
	d := PlanAddon([]AddonStats{addonTestStats(1, 113), addonTestStats(1, 116)}, addonTestHouses, 0.2, p, berlinAt(1))
	if d.Items[1].Best != 113 {
		t.Errorf("Best = %d, want 113", d.Items[1].Best)
	}
	// Blackwater pays 4×: it wins despite its 15% cut and 5× deposit.
	bw := addonTestStats(2, 116)
	for b := range bw.TypFloor {
		bw.TypFloor[b] *= 4
	}
	d = PlanAddon([]AddonStats{addonTestStats(2, 113), bw}, addonTestHouses, 0.2, p, berlinAt(1))
	if d.Items[2].Best != 116 {
		t.Errorf("Best = %d, want 116", d.Items[2].Best)
	}
	// An exact tie goes to Horde.
	tie := addonTestStats(3, 116)
	horde := addonTestStats(3, 113)
	hs := []FlipHouse{{ID: 113, Cut: 0.05, Tracked: true}, {ID: 116, Cut: 0.05, Tracked: true}}
	d = PlanAddon([]AddonStats{tie, horde}, hs, 0.2, p, berlinAt(1))
	if d.Items[3].Best != 113 {
		t.Errorf("tie: Best = %d, want 113", d.Items[3].Best)
	}
	// Too few sales on a house drops that house; none left drops the item.
	thin := addonTestStats(4, 116)
	thin.SaleEvents = p.MinEvents - 1
	d = PlanAddon([]AddonStats{addonTestStats(4, 113), thin}, addonTestHouses, 0.2, p, berlinAt(1))
	if _, ok := d.Items[4].Houses[116]; ok {
		t.Errorf("thin Blackwater kept: %+v", d.Items[4])
	}
	d = PlanAddon([]AddonStats{thin}, addonTestHouses, 0.2, p, berlinAt(1))
	if _, ok := d.Items[4]; ok {
		t.Errorf("item with no house left kept: %+v", d.Items[4])
	}
}

func TestAddonLuaShape(t *testing.T) {
	d := PlanAddon([]AddonStats{addonTestStats(8170, 113)}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	lua := string(d.Lua())
	for _, want := range []string{"AHC_DATA = {", "v=2,", fmt.Sprintf("generated=%d,", d.Generated), fmt.Sprintf("start=%d,", d.Start),
		"cut={[113]=0.05,[116]=0.15},", "[8170]={best=113,h={[113]={f=1000,d=300,w=259200,s=\""} {
		if !strings.Contains(lua, want) {
			t.Errorf("Lua lacks %q:\n%s", want, lua)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(lua), "}") {
		t.Errorf("Lua doesn't end with }: %q", lua[len(lua)-20:])
	}
}

// Replay (research/sellhold.py): waiting for the best blocks pays on Horde and not on Blackwater,
// so Blackwater sells at any hour unless a supply surge holds the current one.
func TestAddonBlackwaterSellsAnyHour(t *testing.T) {
	d := PlanAddon([]AddonStats{addonTestStats(1, 116)}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	if s := d.Items[1].Houses[116].Sched; s != strings.Repeat("S", 48) {
		t.Errorf("Blackwater Sched = %s, want all S", s)
	}
	st := addonTestStats(1, 116)
	st.Floor, st.Listed = 700, 200
	d = PlanAddon([]AddonStats{st}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	if s := d.Items[1].Houses[116].Sched; s[0] != 'H' {
		t.Errorf("Blackwater surge: Sched[0] = %c, want H", s[0])
	}
}

// Cancelled and expired-or-sold closures aren't sales: an item with only those isn't advised on.
func TestAddonStatsCountsOnlySales(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	now := time.Now().Truncate(time.Hour)
	sn := store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now.Add(-time.Hour).Unix(), SHA256: "a"}
	if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{{AuctionID: 1, ItemID: 9, Quantity: 5, UnitPrice: 100, TimeLeft: listing.Long}}); err != nil {
		t.Fatal(err)
	}
	for i, outcome := range []string{"cancelled", "expired_or_sold", "cancelled", "expired_or_sold", "cancelled",
		"cancelled", "expired_or_sold", "cancelled", "expired_or_sold", "cancelled", "sold"} {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_first, qty_last,
			first_seen, last_seen, closed_at, outcome) VALUES (113, 'commodity', ?, 9, '', 100, 1, 1, ?, ?, ?, ?)`,
			100+i, now.Add(-5*time.Hour).Unix(), now.Add(-2*time.Hour).Unix(), now.Add(-2*time.Hour).Unix(), outcome); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := LoadAddonStats(ctx, st, []FlipHouse{{ID: 113, Cut: 0.05, Tracked: true}}, 14, 0.25, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].SaleEvents != 1 || !stats[0].Commodity {
		t.Fatalf("stats = %+v, want one commodity with 1 sale event (the sold closure)", stats)
	}
}

// The scored tolerance only covers busy commodities (the replay's top 200 a house): gear and thin
// commodities sell at any hour with buyers.
func TestAddonToleranceOnlyForBusyCommodities(t *testing.T) {
	gear := addonTestStats(1, 113)
	gear.Commodity = false
	thin := addonTestStats(2, 113)
	for b := range thin.SoldPerDay {
		thin.SoldPerDay[b] = 10 // 80 a day
	}
	d := PlanAddon([]AddonStats{gear, thin, addonTestStats(3, 113)}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	for _, id := range []int64{1, 2} {
		if s := d.Items[id].Houses[113].Sched; s != strings.Repeat("S", 48) {
			t.Errorf("item %d Sched = %s, want all S", id, s)
		}
	}
	if s := d.Items[3].Houses[113].Sched; s == strings.Repeat("S", 48) {
		t.Errorf("busy commodity Sched = %s, want the tolerance to hold some hours", s)
	}
}

func TestAddonLuaDeals(t *testing.T) {
	d := PlanAddon([]AddonStats{addonTestStats(8170, 113)}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	d.MinProfit = 10000
	d.Deals = map[int64]AddonDeal{8170: {Name: "Rugged Leather", Buy: map[int64]AddonDealHouse{
		113: {MaxBuy: 900, Cap: 40, SellAt: 1200, Net: 1100, SellHouse: 113, Near: 25, Play: "hold"}}}}
	want := "},\nminprofit=10000,\ndeals={\n[8170]={nm=\"Rugged Leather\",b={[113]={u=900,n=40,s=1200,h=113,e=1100,c=25,p=\"hold\"}}},\n},\n}\n"
	if lua := string(d.Lua()); !strings.HasSuffix(lua, want) {
		t.Errorf("Lua ends\n%s\nwant suffix\n%s", lua[max(0, len(lua)-200):], want)
	}
}

func TestBuildAddonDataIncludesDeals(t *testing.T) {
	st, now := dealTestStore(t)
	d, err := BuildAddonData(context.Background(), st, dealTestHouses, 0.2, 0.25, now, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.MinProfit != 10000 {
		t.Errorf("MinProfit = %d", d.MinProfit)
	}
	dl, ok := d.Deals[7]
	if !ok || dl.Name != "Widget" || dl.Buy[113].MaxBuy <= 0 || dl.Buy[113].SellHouse != 113 {
		t.Fatalf("deals %+v", d.Deals)
	}
}

// Names reach the addon as Lua 5.1 literals: quotes, backslashes and control bytes escaped the way
// Lua 5.1 reads them, UTF-8 left as it is.
func TestLuaQuote(t *testing.T) {
	for in, want := range map[string]string{
		`Thorium Widget`: `"Thorium Widget"`,
		`a "b" \c`:       `"a \"b\" \\c"`,
		"tab\there\n":    `"tab\009here\010"`,
		"Crème Brûlée":   `"Crème Brûlée"`,
		"soft­hyphen":    "\"soft­hyphen\"",
	} {
		if got := luaQuote(in); got != want {
			t.Errorf("luaQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestAddonLuaCrafts(t *testing.T) {
	d := PlanAddon([]AddonStats{addonTestStats(8170, 113)}, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	d.Crafts = map[int64]AddonCraft{252487: {State: "craft", Pct: -0.1234, Crafts: 10}, 15067: {State: "wait", Pct: 0.08, Crafts: 10}}
	want := "crafts={\n[15067]={st=\"wait\",p=0.08,n=10},\n[252487]={st=\"craft\",p=-0.12,n=10},\n},\nprices={\n"
	if lua := string(d.Lua()); !strings.Contains(lua, want) {
		t.Errorf("Lua\n%s\nlacks\n%s", lua, want)
	}
}

func addonPriceStats(item, house int64, now time.Time) AddonStats {
	s := addonTestStats(item, house)
	s.Plain, s.ScanAt, s.Floor, s.Usual = true, now.Unix()-600, 2000, Usual{Price: 2390, N: 4, Window: "24h"}
	return s
}

func TestAddonPrices(t *testing.T) {
	now := berlinAt(1)
	s := addonPriceStats(1, 113, now)
	none := addonPriceStats(2, 113, now)
	none.Floor = 0
	d := PlanAddon([]AddonStats{s, none}, addonTestHouses, 0.2, DefaultAddonParams(), now)
	if got, want := d.Prices[1][113], (AddonPrice{Ask: 2000, Cheapest: 2000, Usual: 2390}); got != want {
		t.Errorf("listed: %+v, want %+v", got, want)
	}
	if got, want := d.Prices[2][113], (AddonPrice{Ask: 2390, Usual: 2390}); got != want {
		t.Errorf("none listed: %+v, want %+v", got, want)
	}
}

// A price that nets less than a vendor pays is no reason to list it.
func TestAddonPricesUnderVendor(t *testing.T) {
	now := berlinAt(1)
	s := addonPriceStats(1, 113, now) // 2000 nets 1900 after the 5% cut
	s.SellPrice = 1901
	even := addonPriceStats(2, 113, now)
	even.SellPrice = 1900
	d := PlanAddon([]AddonStats{s, even}, addonTestHouses, 0.2, DefaultAddonParams(), now)
	if d.Prices[1][113].Vendor != 1901 || d.Prices[2][113].Vendor != 0 {
		t.Errorf("%+v", d.Prices)
	}
	if lua := string(d.Lua()); !strings.Contains(lua, "[1]={[113]={p=2000,c=2000,u=2390,v=1901}},\n") {
		t.Errorf("no vendor price in\n%s", lua)
	}
}

// Too few sales for sell/hold advice is still enough for a price.
func TestAddonPricesThinItem(t *testing.T) {
	now := berlinAt(1)
	s := addonPriceStats(1, 113, now)
	s.SaleEvents, s.Usual.Few = 1, true
	d := PlanAddon([]AddonStats{s}, addonTestHouses, 0.2, DefaultAddonParams(), now)
	if _, ok := d.Items[1]; ok || !d.Prices[1][113].Few || d.Prices[1][113].Ask != 2000 {
		t.Errorf("items %+v prices %+v", d.Items, d.Prices)
	}
}

// One id covers every random suffix, so a price would be some other item's.
func TestAddonPricesSkipsSuffixed(t *testing.T) {
	now := berlinAt(1)
	s := addonPriceStats(1, 113, now)
	s.Plain = false
	d := PlanAddon([]AddonStats{s}, addonTestHouses, 0.2, DefaultAddonParams(), now)
	if _, ok := d.Items[1]; !ok || len(d.Prices) != 0 {
		t.Errorf("items %+v prices %+v", d.Items, d.Prices)
	}
}

// A house whose feed stalled must not pass old prices off as current in a fresh file.
func TestAddonPricesSkipsStalledHouse(t *testing.T) {
	now := berlinAt(1)
	s := addonPriceStats(1, 113, now)
	s.ScanAt = now.Unix() - 6*3600 - 1
	if d := PlanAddon([]AddonStats{s}, addonTestHouses, 0.2, DefaultAddonParams(), now); len(d.Prices) != 0 {
		t.Errorf("prices %+v", d.Prices)
	}
}

func TestAddonLuaPrices(t *testing.T) {
	d := PlanAddon(nil, addonTestHouses, 0.2, DefaultAddonParams(), berlinAt(1))
	d.Prices = map[int64]map[int64]AddonPrice{7: {116: {Ask: 500, Usual: 500, Few: true}, 113: {Ask: 2000, Cheapest: 2000, Usual: 2390}}}
	want := "},\nprices={\n[7]={[113]={p=2000,c=2000,u=2390},[116]={p=500,u=500,f=1}},\n},\nminprofit="
	if lua := string(d.Lua()); !strings.Contains(lua, want) {
		t.Errorf("Lua\n%s\nlacks\n%s", lua, want)
	}
}

func TestAddonSellOn(t *testing.T) {
	d := &AddonData{Items: map[int64]AddonItem{1: {Best: 116}, 2: {Best: 116}},
		Prices: map[int64]map[int64]AddonPrice{1: {113: {Ask: 5}, 116: {Ask: 9}}, 2: {116: {Ask: 9}}, 3: {116: {Ask: 9}}}}
	d.SellOn(113, map[int64]bool{1: true, 3: true})
	if d.Items[1].Best != 113 || len(d.Prices[1]) != 1 || d.Prices[1][113].Ask != 5 {
		t.Errorf("crafted: %+v %+v", d.Items[1], d.Prices[1])
	}
	if _, ok := d.Prices[3]; ok {
		t.Errorf("crafted, priced only on Blackwater: %+v", d.Prices[3])
	}
	if d.Items[2].Best != 116 || d.Prices[2][116].Ask != 9 {
		t.Errorf("not crafted, must not change: %+v %+v", d.Items[2], d.Prices[2])
	}
}

func TestAddonStatsUsual(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().Truncate(time.Hour)
	at := func(h int) int64 { return now.Add(-time.Duration(h) * time.Hour).Unix() }
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range []int64{113, 116} {
		st.UpsertHouse(ctx, h, "House", "x")
		exec(`INSERT INTO snapshot (id, house_id, kind, fetched_at, body_sha256) VALUES (?,?,'gear',?,?)`, h, h, at(1), fmt.Sprint(h))
	}
	// Item 9 sold plain; 10 through partial buys; 11 is plain on Horde but suffixed on Blackwater.
	exec(`INSERT INTO item_snapshot (snapshot_id, item_id, variant, listed_qty, n_auctions, min_unit) VALUES
		(113,9,'',1,1,400), (113,10,'',1,1,400), (113,11,'',1,1,400), (116,11,'owl',1,1,400)`)
	for i, a := range []struct {
		h       int
		price   int64
		outcome string
	}{{2, 100, "sold"}, {72, 300, "sold"}, {72, 300, "sold"}, {2, 900, "expired_or_sold"}, {15 * 24, 5000, "sold"}} {
		exec(`INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_first, qty_last, first_seen, last_seen, closed_at, outcome)
			VALUES (113,'gear',?,9,'',?,1,1,?,?,?,?)`, 100+i, a.price, at(a.h+1), at(a.h), at(a.h), a.outcome)
	}
	for _, p := range []int64{50, 60, 70} {
		exec(`INSERT INTO sale_event (house_id, kind, auction_id, item_id, variant, ts, outcome, units, unit_price) VALUES (113,'commodity',1,10,'',?,'partial',5,?)`, at(3), p)
	}
	stats, err := LoadAddonStats(ctx, st, addonTestHouses, 14, 0.25, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[[2]int64]AddonStats{}
	for _, s := range stats {
		got[[2]int64{s.Item, s.House}] = s
	}
	if s := got[[2]int64{9, 113}]; s.Usual != (Usual{300, 3, "7d", false}) || !s.Plain || s.ScanAt != at(1) {
		t.Errorf("item 9: %+v", s)
	}
	if s := got[[2]int64{10, 113}]; s.Usual != (Usual{60, 3, "24h", false}) {
		t.Errorf("partial buys: %+v", s.Usual)
	}
	if got[[2]int64{11, 113}].Plain || got[[2]int64{11, 116}].Plain {
		t.Error("item 11 comes in suffixes: not plain on either house")
	}
}
