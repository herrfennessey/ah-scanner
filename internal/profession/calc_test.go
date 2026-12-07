package profession

import (
	"testing"

	"github.com/herrfennessey/ah-scanner/internal/supply"
)

const now = 1_800_000_000

var horde = HouseInfo{ID: 113, Name: "Horde", Cut: 0.05, DepositMult: 1}

func oneRecipe(per int64) Profession {
	return Profession{Key: "t", Recipes: []Recipe{{Spell: 1, Name: "Thing", Item: 900, Per: per,
		Reagents: []Reagent{{Item: 1, Qty: 14}, {Item: 2, Qty: 1}}, Yellow: 200, Grey: 220}}}
}

func market(ph *ProductHouse) *Market {
	return &Market{
		Now:      now,
		Mats:     map[int64][]supply.Level{1: {{P: 100, Q: 10}, {P: 120, Q: 10}}, 2: {{P: 50, Q: 5}}},
		Products: map[int64]map[int64]*ProductHouse{900: {113: ph}},
		Vendor:   map[int64]int64{900: 100},
		BoP:      map[int64]bool{},
		Names:    map[int64]string{},
	}
}

func row(t *testing.T, p Profession, m *Market, o Opts) (Row, HouseRow) {
	t.Helper()
	rs := Rows(p, m, o)
	if len(rs) != 1 || len(rs[0].Houses) != 1 {
		t.Fatalf("rows %+v", rs)
	}
	return rs[0], rs[0].Houses[0]
}

func opts() Opts { return Opts{Houses: []HouseInfo{horde}, DepositRate: 0.2, Target: 5000} }

func TestRowPriced(t *testing.T) {
	ph := &ProductHouse{Seen: true, Closures: 4, BlankLo: 4, SoldLo: 4, SoldEst: 6, SoldHi: 9,
		Sales:  []Sale{{Price: 2000, Units: 1, N: 1, Recent: true}, {Price: 2100, Units: 1, N: 1, Recent: true}, {Price: 2200, Units: 1, N: 1, Recent: true}, {Price: 9000, Units: 1, N: 1, Recent: true}},
		Listed: []supply.Level{{P: 1900, Q: 2}, {P: 2500, Q: 3}, {P: 7000, Q: 1}}}
	r, h := row(t, oneRecipe(1), market(ph), opts())
	// 10×100 + 4×120 for the first reagent, walked through the book, plus 50.
	if !r.CostOK || r.Cost != 1530 {
		t.Fatalf("cost %d ok %v", r.Cost, r.CostOK)
	}
	if h.State != "priced" || h.List != 2200 || h.Samples != 4 || h.Window != "24h" {
		t.Fatalf("list %+v", h)
	}
	if !h.HasProfit || h.Profit != 560 || h.Deposit != 100 || h.ProfitFailed != 460 { // 20c deposit, raised to the 1s minimum
		t.Errorf("profit %+v", h)
	}
	if h.BreakEven != 1611 || h.TargetPrice != 6874 || h.SoldAtTarget24h != 1 || h.SoldAtTarget7d != 1 || h.ListedAtTarget != 5 {
		t.Errorf("target %+v", h)
	}
	if h.Floor != 1900 || h.UnitsAtOrBelow != 2 {
		t.Errorf("competition %+v", h)
	}
	if h.ROI < 0.366 || h.ROI > 0.367 {
		t.Errorf("roi %v", h.ROI)
	}
}

func TestRowWindowFallback(t *testing.T) {
	ph := &ProductHouse{Seen: true, Closures: 5, BlankLo: 1, SoldLo: 1,
		Sales: []Sale{{Price: 2000, Units: 1, N: 1, Recent: true}, {Price: 2000, Units: 1, N: 1, Recent: true}, {Price: 3000, Units: 1, N: 1, Recent: false}, {Price: 3000, Units: 1, N: 1, Recent: false}, {Price: 3000, Units: 1, N: 1, Recent: false}}}
	_, h := row(t, oneRecipe(1), market(ph), opts())
	if h.Window != "7d" || h.Samples != 5 || h.List != 3000 {
		t.Errorf("%+v", h)
	}
	ph.Sales = ph.Sales[:2]
	_, h = row(t, oneRecipe(1), market(ph), opts())
	if h.State != "thin" || h.List != 0 || h.HasProfit {
		t.Errorf("two sales: %+v", h)
	}
}

func TestRowMaterialShort(t *testing.T) {
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 2000, Units: 1, N: 1, Recent: true}, {Price: 2000, Units: 1, N: 1, Recent: true}, {Price: 2000, Units: 1, N: 1, Recent: true}}}
	m := market(ph)
	m.Mats[1] = []supply.Level{{P: 100, Q: 5}}
	r, h := row(t, oneRecipe(1), m, opts())
	if r.CostOK || r.Mats[0].OK || !r.Mats[1].OK {
		t.Errorf("mats %+v", r)
	}
	if h.State != "priced" || h.HasProfit || h.BreakEven != 0 {
		t.Errorf("%+v", h)
	}
	delete(m.Mats, 1)
	if r, _ := row(t, oneRecipe(1), m, opts()); r.CostOK {
		t.Error("reagent with no listing counted as bought")
	}
}

func TestRowMultiOutput(t *testing.T) {
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 1000, Units: 1, N: 1, Recent: true}, {Price: 1000, Units: 1, N: 1, Recent: true}, {Price: 1000, Units: 1, N: 1, Recent: true}}}
	m := market(ph)
	m.Mats = map[int64][]supply.Level{1: {{P: 50, Q: 100}}, 2: {{P: 300, Q: 1}}} // 14×50 + 300 = 1000
	_, h := row(t, oneRecipe(2), m, opts())
	if h.Profit != 900 || h.Deposit != 100 || // 2×20c, raised to the 1s minimum
		h.BreakEven != 527 {
		t.Errorf("%+v", h)
	}
}

func TestRowVariable(t *testing.T) {
	ph := &ProductHouse{Seen: true, SoldLo: 5, Variants: map[string]float64{"x": 5},
		Sales: []Sale{{Price: 1000, Units: 1, N: 1, Recent: true}, {Price: 1000, Units: 1, N: 1, Recent: true}, {Price: 1000, Units: 1, N: 1, Recent: true}}}
	_, h := row(t, oneRecipe(1), market(ph), opts())
	if h.State != "variable" || h.HasProfit || h.SoldLo != 5 || h.Variants["x"] != 5 {
		t.Errorf("%+v", h)
	}
}

// A suffixed item stays variable with only plain sales this week, and a catalogue BoP product is
// BoP with no market at all.
func TestRowCatalogueFacts(t *testing.T) {
	ph := &ProductHouse{Seen: true, BlankLo: 3,
		Sales: []Sale{{Price: 1000, Units: 1, N: 1, Recent: true}, {Price: 1000, Units: 1, N: 1, Recent: true}, {Price: 1000, Units: 1, N: 1, Recent: true}}}
	m := market(ph)
	m.Variable = map[int64]bool{900: true}
	if _, h := row(t, oneRecipe(1), m, opts()); h.State != "variable" || h.HasProfit {
		t.Errorf("variable: %+v", h)
	}
	m = market(nil)
	m.Products = map[int64]map[int64]*ProductHouse{}
	p := oneRecipe(1)
	p.Recipes[0].BoP = true
	if _, h := row(t, p, m, opts()); h.State != "bop" {
		t.Errorf("bop: %+v", h)
	}
}

func TestRowStates(t *testing.T) {
	for _, c := range []struct {
		ph   *ProductHouse
		bop  bool
		want string
	}{
		{&ProductHouse{Seen: true}, true, "bop"},
		{&ProductHouse{Seen: true, Closures: 3}, false, "ambiguous"},
		{&ProductHouse{Seen: true}, false, "no_purchases"},
		{nil, false, "no_data"},
	} {
		m := market(c.ph)
		if c.ph == nil {
			m.Products = map[int64]map[int64]*ProductHouse{}
		}
		m.BoP[900] = c.bop
		if _, h := row(t, oneRecipe(1), m, opts()); h.State != c.want {
			t.Errorf("want %s, got %+v", c.want, h)
		}
	}
}

func TestBlackwaterDeposit(t *testing.T) {
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 3000, Units: 1, N: 1, Recent: true}, {Price: 3000, Units: 1, N: 1, Recent: true}, {Price: 3000, Units: 1, N: 1, Recent: true}}}
	m := market(ph)
	m.Products[900] = map[int64]*ProductHouse{116: ph}
	o := opts()
	o.Houses = []HouseInfo{{ID: 116, Name: "Blackwater", Cut: 0.15, DepositMult: 5}}
	_, h := row(t, oneRecipe(1), m, o)
	if h.Deposit != 100 || h.Profit != 2550-1530 || h.ProfitFailed != h.Profit-100 {
		t.Errorf("%+v", h)
	}
}

func TestMedianCountsPurchases(t *testing.T) {
	// One purchase at 2000 and three at 3000: the middle purchase paid 3000, whatever the units.
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 2000, Units: 50, N: 1, Recent: true}, {Price: 3000, Units: 3, N: 3, Recent: true}}}
	_, h := row(t, oneRecipe(1), market(ph), opts())
	if h.List != 3000 || h.Samples != 4 || h.Window != "24h" {
		t.Errorf("%+v", h)
	}
}
