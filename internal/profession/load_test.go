package profession

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/rollup"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

func loadFixture(t *testing.T) (*store.Store, time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	st.UpsertHouse(ctx, 113, "Horde Auction House", "horde")
	st.UpsertHouse(ctx, 116, "Blackwater Auction House", "blackwater")
	st.SetItem(ctx, store.Item{ID: 4304, Name: "Thick Leather", Quality: 1})
	st.SetItem(ctx, store.Item{ID: 8191, Name: "Turtle Scale Helm", Quality: 2, SellPrice: 7780,
		Tooltip: []byte(`{"binding":{"type":"ON_EQUIP"}}`)})
	st.SetItem(ctx, store.Item{ID: 900, Name: "Bound Thing", Quality: 2, Tooltip: []byte(`{"binding":{"type":"ON_ACQUIRE"}}`)})

	at := time.Now().Truncate(time.Hour)
	today := rollup.DayString(at, rollup.Berlin)
	exec := func(q string, args ...any) {
		if _, err := st.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO snapshot (house_id, kind, fetched_at, body_sha256) VALUES (113,'commodity',?,'a'), (116,'gear',?,'b')`, at.Unix(), at.Unix()-3600)
	// Thick Leather on Horde: two price levels open.
	exec(`INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_last, first_seen, last_seen)
		VALUES (113,'commodity',1,4304,'',600,20,0,0), (113,'commodity',2,4304,'',650,30,0,0)`)
	// The helm on Horde: one sold, one maybe sold, one open, and a suffixed sale that only counts as volume.
	exec(`INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_last, first_seen, last_seen, closed_at, outcome) VALUES
		(113,'gear',10,8191,'',24000,1,0,0,?,'sold'),
		(113,'gear',11,8191,'',26000,1,0,0,?,'expired_or_sold'),
		(113,'gear',12,8191,'',25000,1,0,0,NULL,NULL),
		(113,'gear',13,8191,'x',30000,1,0,0,?,'sold')`, at.Unix()-3600, at.Unix()-7200, at.Unix()-3600)
	// Hide Armor also sold 10 days ago: that prices it, but is no part of the week's volume.
	exec(`INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_last, first_seen, last_seen, closed_at, outcome) VALUES
		(113,'gear',14,901,'',7000,1,0,0,?,'sold')`, at.Unix()-10*86400)
	exec(`INSERT INTO item_daily (house_id, item_id, variant, day, sold_est, sold_lo, sold_hi, ended, avg_listed) VALUES
		(113,8191,'',?,3,1,5,5,1), (113,8191,'x',?,1,1,1,1,0)`, today, today)
	// Hide Armor: traded on Horde a month ago, nothing since. Ranger Cloak: only a suffixed listing.
	exec(`INSERT INTO item_daily (house_id, item_id, variant, day, sold_est, sold_lo, sold_hi, ended, avg_listed) VALUES
		(113,901,'',?,1,1,1,1,1)`, rollup.DayString(at.AddDate(0, -1, 0), rollup.Berlin))
	exec(`INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_last, first_seen, last_seen)
		VALUES (113,'gear',20,902,'of the Owl',5000,1,0,0)`)
	return st, at
}

func TestLoad(t *testing.T) {
	st, at := loadFixture(t)
	p := Profession{Key: "t", Recipes: []Recipe{
		{Name: "Turtle Scale Helm", Item: 8191, Per: 1, Reagents: []Reagent{{4304, 14}}},
		{Name: "Bound Thing", Item: 900, Per: 1, Reagents: []Reagent{{4304, 1}}},
		{Name: "Hide Armor", Item: 901, Per: 1, Reagents: []Reagent{{4304, 1}}},
		{Name: "Ranger Cloak", Item: 902, Per: 1, Reagents: []Reagent{{4304, 1}}},
	}}
	houses := []HouseInfo{{ID: 113, Cut: 0.05, DepositMult: 1}, {ID: 116, Cut: 0.15, DepositMult: 5}}
	m, hs, err := Load(context.Background(), st.DB, p, 113, houses, at)
	if err != nil {
		t.Fatal(err)
	}
	if b := m.Mats[4304]; len(b) != 2 || b[0].P != 600 || b[0].Q != 20 {
		t.Errorf("book %+v", b)
	}
	if m.Vendor[8191] != 7780 || m.BoP[8191] || !m.BoP[900] || m.Names[4304] != "Thick Leather" {
		t.Errorf("items %+v %+v %+v", m.Vendor, m.BoP, m.Names)
	}
	h := m.Products[8191][113]
	if h == nil || !h.Seen || len(h.Sales) != 1 || h.Sales[0].Price != 24000 || h.Sales[0].Days != 1 || h.Closures != 5 {
		t.Fatalf("helm %+v", h)
	}
	if len(h.Listed) != 1 || h.Listed[0].P != 25000 || h.BlankLo != 1 || h.SoldLo != 2 || h.Variants["x"] != 1 {
		t.Errorf("helm market %+v", h)
	}
	// Suffixes make an item variable whatever this week's volume; old trades still count as seen.
	if !m.Variable[8191] || m.Variable[901] || !m.Variable[902] {
		t.Errorf("variable %+v", m.Variable)
	}
	if a := m.Products[901][113]; a == nil || !a.Seen || len(a.Sales) != 1 || a.Sales[0].Days != 14 || a.SoldLo != 0 {
		t.Errorf("older trades: %+v", a)
	}
	if c := m.Products[902][113]; c == nil || !c.Seen {
		t.Errorf("suffixed-only listing not seen: %+v", c)
	}
	if m.Products[8191][116] != nil {
		t.Errorf("no Blackwater data, got %+v", m.Products[8191][116])
	}
	if hs[0].AsOf != at.Unix() || hs[1].AsOf != at.Unix()-3600 {
		t.Errorf("as of %+v", hs)
	}
}

func TestLoadAsOfAndPartial(t *testing.T) {
	st, at := loadFixture(t)
	_, hs, err := Load(context.Background(), st.DB, Profession{}, 113, []HouseInfo{{ID: 113}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if !hs[0].Partial || hs[0].Days != 1 || hs[0].AsOf != at.Unix() {
		t.Errorf("%+v", hs[0])
	}
}
