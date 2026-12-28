package profession

import (
	"testing"

	"github.com/herrfennessey/ah-scanner/internal/orderbook"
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
		Mats:     map[int64][]orderbook.Level{1: {{P: 100, Q: 10}, {P: 120, Q: 10}}, 2: {{P: 50, Q: 5}}},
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

func opts() Opts { return Opts{Houses: []HouseInfo{horde}, DepositRate: 0.2, MinProfit: 300} }

func TestRowPriced(t *testing.T) {
	ph := &ProductHouse{Seen: true, Closures: 4, BlankLo: 4, SoldLo: 4, SoldEst: 6, SoldHi: 9,
		Sales:  []Sale{{Price: 2000, Units: 1, N: 1, Days: 1}, {Price: 2100, Units: 1, N: 1, Days: 1}, {Price: 2200, Units: 1, N: 1, Days: 1}, {Price: 9000, Units: 1, N: 1, Days: 1}},
		Listed: []orderbook.Level{{P: 1900, Q: 2}, {P: 2500, Q: 3}, {P: 7000, Q: 1}}}
	r, h := row(t, oneRecipe(1), market(ph), opts())
	// 10×100 + 4×120 for the first reagent, walked through the book, plus 50.
	if !r.CostOK || r.Cost != 1530 {
		t.Fatalf("cost %d ok %v", r.Cost, r.CostOK)
	}
	if h.State != "priced" || h.Usual != 2200 || h.Samples != 4 || h.Window != "24h" {
		t.Fatalf("list %+v", h)
	}
	// Listed from 1900, so that's the price: 1900 × 0.95 − 1530.
	if !h.HasProfit || h.Ask != 1900 || h.Profit != 275 || h.Deposit != 100 || h.ProfitFailed != 175 { // 20c deposit, raised to the 1s minimum
		t.Errorf("profit %+v", h)
	}
	if h.BreakEven != 1611 {
		t.Errorf("break-even %+v", h)
	}
	if h.Floor != 1900 || h.UnitsAtOrBelow != 2 {
		t.Errorf("competition %+v", h)
	}
	if h.ROI < 0.179 || h.ROI > 0.180 {
		t.Errorf("roi %v", h.ROI)
	}
}

func TestRowWindowFallback(t *testing.T) {
	ph := &ProductHouse{Seen: true, Closures: 5, BlankLo: 1, SoldLo: 1,
		Sales: []Sale{{Price: 2000, Units: 1, N: 1, Days: 1}, {Price: 2000, Units: 1, N: 1, Days: 1}, {Price: 3000, Units: 1, N: 1, Days: 7}, {Price: 3000, Units: 1, N: 1, Days: 7}, {Price: 3000, Units: 1, N: 1, Days: 7}}}
	_, h := row(t, oneRecipe(1), market(ph), opts())
	if h.Window != "7d" || h.Samples != 5 || h.Usual != 3000 {
		t.Errorf("%+v", h)
	}
	ph.Sales = ph.Sales[:2]
	_, h = row(t, oneRecipe(1), market(ph), opts())
	if h.State != "priced" || h.Usual != 2000 || h.Window != "14d" || !h.Few || !h.HasProfit {
		t.Errorf("two sales: %+v", h)
	}
}

func TestRowMaterialShort(t *testing.T) {
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 2000, Units: 1, N: 1, Days: 1}, {Price: 2000, Units: 1, N: 1, Days: 1}, {Price: 2000, Units: 1, N: 1, Days: 1}}}
	m := market(ph)
	m.Mats[1] = []orderbook.Level{{P: 100, Q: 5}}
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
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 1000, Units: 1, N: 1, Days: 1}, {Price: 1000, Units: 1, N: 1, Days: 1}, {Price: 1000, Units: 1, N: 1, Days: 1}}}
	m := market(ph)
	m.Mats = map[int64][]orderbook.Level{1: {{P: 50, Q: 100}}, 2: {{P: 300, Q: 1}}} // 14×50 + 300 = 1000
	_, h := row(t, oneRecipe(2), m, opts())
	if h.Profit != 900 || h.Deposit != 100 || // 2×20c, raised to the 1s minimum
		h.BreakEven != 527 {
		t.Errorf("%+v", h)
	}
}

func TestRowVariable(t *testing.T) {
	ph := &ProductHouse{Seen: true, SoldLo: 5, Variants: map[string]float64{"x": 5},
		Sales: []Sale{{Price: 1000, Units: 1, N: 1, Days: 1}, {Price: 1000, Units: 1, N: 1, Days: 1}, {Price: 1000, Units: 1, N: 1, Days: 1}}}
	_, h := row(t, oneRecipe(1), market(ph), opts())
	if h.State != "variable" || h.HasProfit || h.SoldLo != 5 || h.Variants["x"] != 5 {
		t.Errorf("%+v", h)
	}
}

// A suffixed item stays variable with only plain sales this week, and a catalogue BoP product is
// BoP with no market at all.
func TestRowCatalogueFacts(t *testing.T) {
	ph := &ProductHouse{Seen: true, BlankLo: 3,
		Sales: []Sale{{Price: 1000, Units: 1, N: 1, Days: 1}, {Price: 1000, Units: 1, N: 1, Days: 1}, {Price: 1000, Units: 1, N: 1, Days: 1}}}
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
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 3000, Units: 1, N: 1, Days: 1}, {Price: 3000, Units: 1, N: 1, Days: 1}, {Price: 3000, Units: 1, N: 1, Days: 1}}}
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
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 2000, Units: 50, N: 1, Days: 1}, {Price: 3000, Units: 3, N: 3, Days: 1}}}
	_, h := row(t, oneRecipe(1), market(ph), opts())
	if h.Usual != 3000 || h.Samples != 4 || h.Window != "24h" {
		t.Errorf("%+v", h)
	}
}

// paidAt is a house where three buyers paid price in the last day (0 = none), with one listing at
// listed (0 = none).
func paidAt(price, listed int64) *ProductHouse {
	ph := &ProductHouse{Seen: true}
	if price > 0 {
		ph.Sales = []Sale{{Price: price, Units: 3, N: 3, Days: 1}}
	}
	if listed > 0 {
		ph.Listed = []orderbook.Level{{P: listed, Q: 1}}
	}
	return ph
}

// Materials cost 1530, the cut is 5% and a craft must make 300.
func TestVerdict(t *testing.T) {
	for name, c := range map[string]struct {
		usual, listed int64
		ask, profit   int64
		recover       int64 // 0 = not dipped
		want          string
	}{
		"profit now":                 {2200, 2000, 2000, 370, 0, "craft"},
		"only after a recovery":      {2200, 1700, 1700, 85, 560, "hold"},
		"under the minimum, no dip":  {2000, 1900, 1900, 275, 0, "no"},
		"dipped, still not enough":   {1900, 1600, 1600, -10, 275, "no"},
		"dipped, but profitable now": {3000, 2000, 2000, 370, 1320, "craft"},
		"nobody pays the listing":    {2000, 5000, 2200, 560, 0, "craft"},
		"none listed":                {2000, 0, 2000, 370, 0, "craft"},
	} {
		r, h := row(t, oneRecipe(1), market(paidAt(c.usual, c.listed)), opts())
		if h.Ask != c.ask || h.Profit != c.profit || h.RecoverProfit != c.recover || h.Dipped != (c.recover != 0) || r.Verdict != c.want {
			t.Errorf("%s: verdict %q, %+v", name, r.Verdict, h)
		}
	}
}

// A listing nobody has bought at is no reason to craft.
func TestVerdictNoSales(t *testing.T) {
	r, h := row(t, oneRecipe(1), market(paidAt(0, 9000)), opts())
	if h.HasProfit || r.Verdict != "" {
		t.Errorf("verdict %q, %+v", r.Verdict, h)
	}
}

func TestVerdictIgnoresBlackwater(t *testing.T) {
	m := market(paidAt(1700, 1700))
	m.Products[900][116] = paidAt(9000, 9000)
	o := opts()
	o.Houses = append(o.Houses, HouseInfo{ID: 116, Cut: 0.15, DepositMult: 5})
	if r := Rows(oneRecipe(1), m, o)[0]; r.Verdict != "no" || r.Houses[1].Profit != 9000*85/100-1530 {
		t.Errorf("verdict %q, %+v", r.Verdict, r.Houses)
	}
}

// A direct material nobody lists (the Rugged Armor Kit inside a Mystic one) is crafted instead.
func TestCostCraftsUnlistedMaterial(t *testing.T) {
	p := oneRecipe(1)
	p.Recipes = append(p.Recipes, Recipe{Item: 1, Per: 1, Reagents: []Reagent{{Item: 3, Qty: 2}}})
	m := market(paidAt(3000, 0))
	delete(m.Mats, 1)
	m.Mats[3] = []orderbook.Level{{P: 40, Q: 100}}
	r := Rows(p, m, opts())[0]
	if !r.CostOK || !r.CostCrafts || r.Cost != 14*2*40+50 || r.Verdict != "craft" || r.Mats[0].OK {
		t.Errorf("%+v", r)
	}
	if bought := Rows(p, market(paidAt(3000, 0)), opts())[0]; bought.CostCrafts || bought.Cost != 1530 {
		t.Errorf("all listed: %+v", bought)
	}
}

func TestDefaultMinProfit(t *testing.T) {
	if DefaultMinProfit("leatherworking") != 10000 || DefaultMinProfit("cooking") != 500 {
		t.Error("1g a craft; 5s for cooking")
	}
}

// One or two sales are enough for a price, not for spending gold on materials.
func TestVerdictNeedsThreeSales(t *testing.T) {
	ph := &ProductHouse{Seen: true, Sales: []Sale{{Price: 990000, Units: 1, N: 1, Days: 14}}}
	r, h := row(t, oneRecipe(1), market(ph), opts())
	if r.Verdict != "no" || !h.Few || h.Ask != 990000 || !h.HasProfit {
		t.Errorf("verdict %q, %+v", r.Verdict, h)
	}
}

// Random suffixes and bound items have no one price, as in the tooltip.
func TestNoAskWithoutOnePrice(t *testing.T) {
	m := market(paidAt(2000, 1500))
	m.Variable = map[int64]bool{900: true}
	if _, h := row(t, oneRecipe(1), m, opts()); h.State != "variable" || h.Ask != 0 || h.Dipped {
		t.Errorf("variable: %+v", h)
	}
	m = market(paidAt(2000, 1500))
	m.BoP[900] = true
	if _, h := row(t, oneRecipe(1), m, opts()); h.State != "bop" || h.Ask != 0 || h.Dipped {
		t.Errorf("bop: %+v", h)
	}
}
