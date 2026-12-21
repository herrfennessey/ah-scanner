package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/herrfennessey/ah-scanner/internal/config"
	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/report"
	"github.com/herrfennessey/ah-scanner/internal/rollup"
	"github.com/herrfennessey/ah-scanner/internal/store"
	"github.com/herrfennessey/ah-scanner/internal/upgrade"
)

// fixture builds a small database: Elemental Air on Horde with one partial sale.
func fixture(t *testing.T, token string) (*httptest.Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	st.UpsertHouse(ctx, 116, "Blackwater Auction House", "blackwater")
	st.SetItem(ctx, store.Item{ID: 7069, Name: "Elemental Air", Quality: 1, Class: "Trade Goods", ItemLevel: 25})
	now := time.Now().Add(-time.Hour).Unix()
	l := []listing.Listing{{AuctionID: 1, ItemID: 7069, Quantity: 10, UnitPrice: 2289, TimeLeft: listing.Long}}
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now, SHA256: "a"}, l)
	l[0].Quantity = 4
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now + 1800, SHA256: "b"}, l)
	rollup.Range(ctx, st.DB, time.Now(), time.Now(), rollup.Options{AmbiguousWeight: 0.25})
	// As the collector does after each publish: precompute the flip inputs.
	in, err := report.BuildFlipInputs(ctx, st, []report.FlipHouse{
		{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}, {ID: 116, Faction: "blackwater", Cut: 0.15, Tracked: true},
	}, 0.2, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(in)
	st.SaveFlipCache(ctx, in.ComputedAt, b)

	cfg := config.Default()
	cfg.DataDir = dir
	cfg.MCPToken = token
	srv := httptest.NewServer((&Server{Cfg: cfg, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Handler())
	t.Cleanup(srv.Close)
	return srv, st
}

func TestItemsAPI(t *testing.T) {
	srv, _ := fixture(t, "")
	resp, err := http.Get(srv.URL + "/api/items?house=horde&q=air")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Total int       `json:"total"`
		Rows  []ItemRow `json:"rows"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Total != 1 || out.Rows[0].Name != "Elemental Air" || out.Rows[0].Min != 2289 || out.Rows[0].Available != 4 {
		t.Fatalf("%+v", out)
	}
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPTools(t *testing.T) {
	srv, _ := fixture(t, "s3cret")
	ctx := context.Background()

	// Without the token the endpoint refuses.
	resp, err := http.Post(srv.URL+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: HTTP %d", resp.StatusCode)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer{"s3cret"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	if got := strings.Join(names, ","); !strings.Contains(got, "flips") || len(names) != 6 {
		t.Fatalf("tools: %s", got)
	}

	call := func(name string, args any) map[string]any {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s: %v", name, res.Content)
		}
		b, _ := json.Marshal(res.StructuredContent)
		var m map[string]any
		json.Unmarshal(b, &m)
		return m
	}
	s := call("search_items", map[string]any{"query": "elemental air"})
	items := s["items"].([]any)
	first := items[0].(map[string]any)
	if first["name"] != "Elemental Air" || first["min_buyout_text"] != "22s89c" {
		t.Fatalf("search: %v", first)
	}
	if sold := first["sold_per_day"].(map[string]any); sold["lo"].(float64) != 6 {
		t.Fatalf("partial sale not counted: %v", sold)
	}
	sell := call("sell_advice", map[string]any{"item": "7069"})
	if a := sell["analysis"].(map[string]any); a["name"] != "Elemental Air" || len(a["verdict"].([]any)) == 0 {
		t.Fatalf("sell: %v", a)
	}
	item := call("item_summary", map[string]any{"item": "Elemental Air"})
	if len(item["houses"].([]any)) != 2 {
		t.Fatalf("item: %v", item)
	}
	call("movers", map[string]any{"min_sold_lo": 1})
	if fl := call("flips", map[string]any{"gold": 40}); fl["gold"].(float64) != 400000 || fl["funnel"] == nil {
		t.Fatalf("flips: %v", fl)
	}
	if st := call("collector_status", map[string]any{}); st["houses"] == nil {
		t.Fatalf("status: %v", st)
	}
}

func TestTooltipEndpoint(t *testing.T) {
	srv, st := fixture(t, "")
	st.SetItem(context.Background(), store.Item{ID: 7069, Name: "Elemental Air", Tooltip: json.RawMessage(`{"name":"Elemental Air"}`)})
	resp, err := http.Get(srv.URL + "/api/item/7069/tooltip")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Name      string          `json:"name"`
		Preview   json.RawMessage `json:"preview"`
		House     string          `json:"house"`
		Min       int64           `json:"min"`
		Available int64           `json:"available"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out.Name != "Elemental Air" || string(out.Preview) != `{"name":"Elemental Air"}` || out.Min != 2289 || out.Available != 4 || out.House != "horde" {
		t.Fatalf("%d %+v", resp.StatusCode, out)
	}
	resp2, _ := http.Get(srv.URL + "/api/item/999/tooltip")
	resp2.Body.Close()
	if resp2.StatusCode != 404 {
		t.Fatalf("unknown item: %d", resp2.StatusCode)
	}
}

func TestSupplyEndpoint(t *testing.T) {
	srv, st := fixture(t, "")
	ctx := context.Background()
	fill := `{"spells":[{"description":"Use: Fill the crate with any bundle from the following list:\n- 20 Peacebloom\n- 10 Earthroot"}]}`
	for _, it := range []store.Item{
		{ID: 248682, Name: "Waylaid Crate: Apprentice Herbs", Tooltip: json.RawMessage(fill)},
		{ID: 2449, Name: "Earthroot"},
		{ID: 264021, Name: "Craftsman's Writ: Golden Rod"},
		{ID: 11128, Name: "Golden Rod"},
	} {
		st.SetItem(ctx, it)
	}
	st.SetWritRep(ctx, 264021, 94221, 75)
	now := time.Now().Unix()
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now, SHA256: "s"}, []listing.Listing{
		{AuctionID: 1, ItemID: 7069, Quantity: 4, UnitPrice: 2289, TimeLeft: listing.Long},
		{AuctionID: 11, ItemID: 248682, Quantity: 3, UnitPrice: 10, TimeLeft: listing.Long},
		{AuctionID: 12, ItemID: 2449, Quantity: 100, UnitPrice: 60, TimeLeft: listing.Long},
		{AuctionID: 13, ItemID: 264021, Quantity: 1, UnitPrice: 500, TimeLeft: listing.Long},
		{AuctionID: 14, ItemID: 11128, Quantity: 4, UnitPrice: 2000, TimeLeft: listing.Long},
	})
	resp, err := http.Get(srv.URL + "/api/supply")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Crates []struct {
			ID       int64   `json:"id"`
			PerFavor float64 `json:"per_favor"`
			Icon     string  `json:"icon"`
		} `json:"crates"`
		Writs []struct {
			ID       int64 `json:"id"`
			Net      int64 `json:"net"`
			Customer struct {
				Zone string `json:"zone"`
			} `json:"customer"`
		} `json:"writs"`
		ComputedAt int64             `json:"computed_at"`
		History    []json.RawMessage `json:"history"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
		t.Fatalf("%d %v", resp.StatusCode, err)
	}
	// (10 crate + 10×60 Earthroot) / 5 Favor; 3300 pouch − 500 writ − 2000 Golden Rod.
	if len(out.Crates) != 1 || out.Crates[0].PerFavor != 122 || len(out.Writs) != 1 || out.Writs[0].Net != 800 ||
		out.Writs[0].Customer.Zone != "Arathi Highlands" || out.ComputedAt == 0 || out.History == nil {
		t.Fatalf("%+v", out)
	}
}

func TestItemHintWhenPriceStretched(t *testing.T) {
	srv, st := fixture(t, "")
	ctx := context.Background()
	st.SetItem(ctx, store.Item{ID: 13068, Name: "Obsidian Greaves", Quality: 2})
	// Usual: ~5g with 6 listed and 4 sales a day (yesterday's rollup).
	day := time.Now().AddDate(0, 0, -1).In(rollup.Berlin).Format("2006-01-02")
	if _, err := st.DB.Exec(`INSERT INTO item_daily (house_id,item_id,variant,day,fair_unit,min_unit,avg_listed,sold_est,sold_lo,sold_hi,ended,sales,largest_sale)
		VALUES (113,13068,'',?,50000,48000,6,4,4,5,5,4,1)`, day); err != nil {
		t.Fatal(err)
	}
	var l []listing.Listing
	for i := int64(0); i < 22; i++ {
		l = append(l, listing.Listing{AuctionID: 500 + i, ItemID: 13068, Quantity: 1, UnitPrice: 100000, TimeLeft: listing.VeryLong})
	}
	l = append(l, listing.Listing{AuctionID: 1, ItemID: 7069, Quantity: 4, UnitPrice: 2289, TimeLeft: listing.Long})
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: time.Now().Unix(), SHA256: "g"}, l)
	resp, err := http.Get(srv.URL + "/api/item/13068?house=horde")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Item ItemRow `json:"item"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if h := out.Item.Hint; h == nil || h.Kind != "sell" || h.Ratio != 2 || !h.Piling {
		t.Fatalf("%+v", out.Item)
	}
}

func TestItemBookListsAndPurchases(t *testing.T) {
	srv, st := fixture(t, "")
	ctx := context.Background()
	now := time.Now().Unix()
	// Two scans: the 10s stack loses 3 units (a purchase), the 5s dump arrives.
	// After the fixture's scans, with snapshot bodies of their own.
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now - 600, SHA256: "book-a"},
		[]listing.Listing{{AuctionID: 901, ItemID: 2449, Quantity: 10, UnitPrice: 1000, TimeLeft: listing.VeryLong}})
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: now, SHA256: "book-b"},
		[]listing.Listing{{AuctionID: 901, ItemID: 2449, Quantity: 7, UnitPrice: 1000, TimeLeft: listing.VeryLong},
			{AuctionID: 902, ItemID: 2449, Quantity: 4, UnitPrice: 500, TimeLeft: listing.Long}})
	resp, err := http.Get(srv.URL + "/api/item/2449/book?house=horde")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out report.ItemBook
	json.NewDecoder(resp.Body).Decode(&out)
	want := []report.BookLevel{{P: 500, Q: 4, N: 1}, {P: 1000, Q: 7, N: 1}}
	if !reflect.DeepEqual(out.Listed, want) || len(out.Sold) != 1 || out.Sold[0] != (report.BookLevel{P: 1000, Q: 3, N: 1}) || !out.Tracked {
		t.Fatalf("%+v", out)
	}
}

func TestItemListsSuffixVariants(t *testing.T) {
	srv, st := fixture(t, "")
	ctx := context.Background()
	st.SetItem(ctx, store.Item{ID: 6595, Name: "Battleforge Gauntlets", Quality: 2})
	l := []listing.Listing{
		{AuctionID: 600, ItemID: 6595, Variant: "b12718", Quantity: 1, UnitPrice: 1300, TimeLeft: listing.Long},
		{AuctionID: 601, ItemID: 6595, Variant: "b12725", Quantity: 1, UnitPrice: 900, TimeLeft: listing.Long},
		{AuctionID: 602, ItemID: 6595, Variant: "b12725", Quantity: 1, UnitPrice: 1100, TimeLeft: listing.Long},
		{AuctionID: 1, ItemID: 7069, Quantity: 4, UnitPrice: 2289, TimeLeft: listing.Long},
	}
	st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: time.Now().Unix(), SHA256: "g"}, l)

	get := func(q string) (out struct {
		Item     ItemRow      `json:"item"`
		Variants []variantOut `json:"variants"`
	}) {
		resp, err := http.Get(srv.URL + "/api/item/6595?house=horde" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	// The plain item is never listed: the page needs the suffixes to link to, most listed first.
	out := get("")
	if len(out.Variants) != 2 || out.Variants[0].Suffix != "of the Boar" || out.Variants[0].Available != 2 || out.Variants[0].Min != 900 ||
		out.Variants[1].Name != "Battleforge Gauntlets of the Eagle" {
		t.Fatalf("variants %+v", out.Variants)
	}
	if out := get("&variant=b12718"); out.Item.Name != "Battleforge Gauntlets of the Eagle" || out.Item.Available != 1 {
		t.Fatalf("item %+v", out.Item)
	}
}

func TestUpgradeSpecsListsPresetsWithIcons(t *testing.T) {
	srv, _ := fixture(t, "")
	resp, err := http.Get(srv.URL + "/api/upgrades/specs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var specs []struct{ Key, Name, Icon string }
	json.NewDecoder(resp.Body).Decode(&specs)
	keys := map[string]bool{}
	for _, s := range specs {
		if s.Name == "" || s.Icon == "" {
			t.Errorf("%+v lacks a name or icon", s)
		}
		keys[s.Key] = true
	}
	if !keys["feral"] || !keys["resto"] {
		t.Fatalf("%+v", specs)
	}
}

func TestSpecGroupsMergeTreesPerGroup(t *testing.T) {
	var r specsResponse
	// A 7/34/10-style Feral group (Heart of the Wild sits in the Restoration tree) and a Resto group.
	if err := json.Unmarshal([]byte(`{"specialization_groups":[
		{"is_active":true,"specializations":[
			{"specialization":{"name":"Feral Combat"},"talents":[{"talent":{"name":"Sharpened Claws"},"talent_rank":2},{"talent":{"name":"Rend and Tear"},"talent_rank":5}]},
			{"specialization":{"name":"Restoration"},"talents":[{"talent":{"name":"Heart of the Wild"},"talent_rank":4}]}]},
		{"is_active":false,"specializations":[
			{"specialization":{"name":"Restoration"},"talents":[{"talent":{"name":"Heart of the Wild"},"talent_rank":5},{"talent":{"name":"Reflection"},"talent_rank":3},{"talent":{"name":"Gift of Nature"},"talent_rank":5}]}]}]}`), &r); err != nil {
		t.Fatal(err)
	}
	g := specGroups(r)
	feral, resto := g["Feral Combat"], g["Restoration"]
	if !feral.Active || feral.Talents[upgrade.HotW] != 4 || feral.Talents[upgrade.RendAndTear] != 5 {
		t.Fatalf("feral group should carry its Resto-tree points: %+v", feral)
	}
	if resto.Active || resto.Talents[upgrade.Reflection] != 3 || resto.Talents[upgrade.HotW] != 5 {
		t.Fatalf("resto group: %+v", resto)
	}
}

func TestProfessionsAPI(t *testing.T) {
	srv, st := fixture(t, "")
	get := func(path string, v any) int {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if v != nil {
			json.NewDecoder(resp.Body).Decode(v)
		}
		return resp.StatusCode
	}
	for kind, ago := range map[string]time.Duration{"commodity": time.Second, "gear": 5 * time.Hour} {
		if _, err := st.DB.Exec(`DELETE FROM snapshot WHERE house_id=113 AND kind=?`, kind); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB.Exec(`INSERT INTO snapshot (house_id, kind, fetched_at, body_sha256) VALUES (113,?,?,?)`, kind, time.Now().Add(-ago).Unix(), "stale-"+kind); err != nil {
			t.Fatal(err)
		}
	}
	// 30 hours of Rugged Armor Kit batch costs at 2500, then 2000 now: cheap materials.
	pts := map[int64][]byte{}
	base := time.Now().Add(-31 * time.Hour).Unix()
	for i := 0; i < 30; i++ {
		pts[base+int64(i)*3600] = []byte(`{"15564":2500}`)
	}
	pts[base+30*3600] = []byte(`{"15564":2000}`)
	if err := st.ReplaceCraftPoints(context.Background(), 113, 0, pts); err != nil {
		t.Fatal(err)
	}
	var list []professionInfo
	// Leatherworking first: the page picks it by default.
	if c := get("/api/professions", &list); c != 200 || len(list) != 2 || list[0].Key != "leatherworking" || list[0].Recipes < 500 || list[0].MinProfit != 10000 ||
		list[1].Key != "cooking" || list[1].Recipes < 50 || list[1].MinProfit != 500 {
		t.Fatalf("%d %+v", c, list)
	}
	var v struct {
		Houses []struct {
			ID        int64 `json:"id"`
			AsOf      int64 `json:"as_of"`
			StaleAsOf int64 `json:"stale_as_of"`
		} `json:"houses"`
		Rows []struct {
			Item   int64 `json:"item"`
			Houses []struct {
				State string `json:"state"`
			} `json:"houses"`
			Timing *struct {
				State  string `json:"state"`
				Crafts int64  `json:"crafts"`
				Cost   int64  `json:"cost"`
				Median int64  `json:"median"`
			} `json:"timing"`
		} `json:"rows"`
		Min      int64 `json:"min"`
		Recovery struct {
			Text string `json:"text"`
		} `json:"recovery"`
	}
	if c := get("/api/professions?prof=leatherworking&min=100", &v); c != 200 {
		t.Fatalf("status %d", c)
	}
	if len(v.Rows) != list[0].Recipes || len(v.Houses) != 2 || v.Houses[0].ID != 113 || v.Houses[1].ID != 116 || v.Min != 100 || v.Recovery.Text != "about 1 in 3" {
		t.Fatalf("houses %+v min %d rows %d", v.Houses, v.Min, len(v.Rows))
	}
	// The page warns when either feed is hours old.
	if h := v.Houses[0]; h.StaleAsOf == 0 || h.StaleAsOf >= h.AsOf {
		t.Errorf("gear scan 5 h behind: %+v", h)
	}
	if s := v.Rows[0].Houses[0].State; s != "no_data" {
		t.Errorf("empty fixture should price nothing, got %s", s)
	}
	var cook struct {
		Min  int64 `json:"min"`
		Rows []struct {
			Item int64 `json:"item"`
		} `json:"rows"`
	}
	if c := get("/api/professions?prof=cooking", &cook); c != 200 || len(cook.Rows) != list[1].Recipes || cook.Min != 500 {
		t.Fatalf("cooking: status %d, %d rows, want %d", c, len(cook.Rows), list[1].Recipes)
	}
	timed := 0
	for _, r := range v.Rows {
		if r.Timing == nil {
			continue
		}
		timed++
		if r.Item != 15564 || r.Timing.State != "craft" || r.Timing.Crafts != 10 || r.Timing.Cost != 2000 || r.Timing.Median != 2500 {
			t.Errorf("timing for %d: %+v", r.Item, *r.Timing)
		}
	}
	if timed != 1 {
		t.Errorf("%d rows timed, want 1 (Rugged Armor Kit)", timed)
	}
	if c := get("/api/professions?prof=nope", nil); c != 404 {
		t.Errorf("unknown profession: %d", c)
	}
	if c := get("/api/professions?prof=leatherworking&min=9223372036854775807", nil); c != 400 {
		t.Errorf("huge minimum: %d", c)
	}
	if c := get("/api/professions?prof=leatherworking&min=x", nil); c != 400 {
		t.Errorf("bad minimum: %d", c)
	}
}

func TestAddonEndpoint(t *testing.T) {
	srv, st := fixture(t, "")
	res, err := http.Get(srv.URL + "/api/addon/data.lua")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("before any cache: status %d, want 503", res.StatusCode)
	}
	if err := st.SaveAddonCache(context.Background(), 1, []byte("AHC_DATA = {}")); err != nil {
		t.Fatal(err)
	}
	res, err = http.Get(srv.URL + "/api/addon/data.lua")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || string(body) != "AHC_DATA = {}" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("status %d, type %q, body %q", res.StatusCode, res.Header.Get("Content-Type"), body)
	}
}

func TestTalentNamesIncludeNewResto(t *testing.T) {
	for name, want := range map[string]upgrade.Talent{"Genesis": upgrade.Genesis, "Nature's Splendor": upgrade.Splendor,
		"Nature's Majesty": upgrade.Majesty, "Moonglow": upgrade.Moonglow, "Nature's Focus": upgrade.NaturesFocus} {
		if talentByName[name] != want {
			t.Errorf("%q maps to %q, want %q", name, talentByName[name], want)
		}
	}
}

// The Restoration profile follows the character's level, whatever the Content selector says.
func TestRestoProfileFollowsLevel(t *testing.T) {
	char := func(level int) *character {
		return &character{Level: level, Stats: map[string]float64{"intellect": 260, "spirit": 280, "spell_crit": 15, "power": 4800},
			Equipped: map[string][]upgrade.Item{"SHOULDER": {{Stats: map[string]float64{"SPELL_HEALING_DONE": 37}}}}}
	}
	for level, want := range map[int]string{60: "dungeon60", 45: "leveling"} {
		m, err := restoModel(char(level))
		if err != nil {
			t.Fatalf("L%d: %v", level, err)
		}
		if m.Profile.Key != want {
			t.Errorf("L%d: profile %q, want %q", level, m.Profile.Key, want)
		}
	}
}

func TestReaderFlipDefaults(t *testing.T) {
	o := readerOptions(400000, "casual", 30, 0, -1)
	if o.MaxUnits != 500 || o.MinProfit != 10000 {
		t.Errorf("defaults: max units %d, min profit %d; want 500 and 1g", o.MaxUnits, o.MinProfit)
	}
	o = readerOptions(400000, "casual", 30, 40, 2500)
	if o.MaxUnits != 40 || o.MinProfit != 2500 {
		t.Errorf("asked for 40 units and 25s, got %d and %d", o.MaxUnits, o.MinProfit)
	}
	for _, mp := range []int64{0, 100} { // 0 and 1s: both the planner's 10s floor
		if o = readerOptions(400000, "casual", 30, 0, mp); o.MinProfit != 1000 {
			t.Errorf("min profit %d: got %d, want the 10s floor", mp, o.MinProfit)
		}
	}
	if o = readerOptions(400000, "casual", 30, 5000, -1); o.MaxUnits != 500 {
		t.Errorf("max units 5000: got %d, want the 500 ceiling", o.MaxUnits)
	}
}
