package profession

import (
	"math"
	"reflect"
	"testing"

	"github.com/herrfennessey/ah-scanner/internal/supply"
)

func rc(item int64, regs ...Reagent) Recipe {
	return Recipe{Name: "r", Item: item, Per: 1, Reagents: regs}
}

func TestBatchCostWalksDepth(t *testing.T) {
	books := map[int64][]supply.Level{8170: {{P: 5, Q: 10}, {P: 7, Q: 10}}}
	if c, ok := BatchCost(books, rc(1, Reagent{8170, 5}), 3, nil); c != 85 || !ok {
		t.Errorf("got %d %v, want 85 true", c, ok)
	}
}

func TestBatchCostMissingReagent(t *testing.T) {
	books := map[int64][]supply.Level{8170: {{P: 5, Q: 10}}}
	if _, ok := BatchCost(books, rc(1, Reagent{8170, 5}, Reagent{4304, 1}), 1, nil); ok {
		t.Error("buyable without the second reagent")
	}
}

func TestBatchCostUnlistedNotCraftable(t *testing.T) {
	if _, ok := BatchCost(map[int64][]supply.Level{}, rc(1, Reagent{274030, 1}), 1, nil); ok {
		t.Error("a reagent never listed and not craftable was priced")
	}
}

func TestBatchCostIntermediateMin(t *testing.T) {
	rugged, mystic := rc(15564, Reagent{8170, 5}), rc(252487, Reagent{15564, 1})
	by := map[int64]Recipe{15564: rugged, 252487: mystic}
	books := map[int64][]supply.Level{15564: {{P: 100, Q: 5}}, 8170: {{P: 5, Q: 10}}}
	if c, ok := BatchCost(books, mystic, 1, by); c != 25 || !ok {
		t.Errorf("crafting is cheaper: got %d %v, want 25", c, ok)
	}
	books[15564] = []supply.Level{{P: 20, Q: 5}}
	if c, ok := BatchCost(books, mystic, 1, by); c != 20 || !ok {
		t.Errorf("buying is cheaper: got %d %v, want 20", c, ok)
	}
	delete(books, 15564)
	if c, ok := BatchCost(books, mystic, 1, by); c != 25 || !ok {
		t.Errorf("never listed but craftable: got %d %v, want 25", c, ok)
	}
}

func TestBatchCostSharedBook(t *testing.T) {
	rugged, outer := rc(15564, Reagent{8170, 5}), rc(252487, Reagent{8170, 5}, Reagent{15564, 1})
	by := map[int64]Recipe{15564: rugged, 252487: outer}
	books := map[int64][]supply.Level{8170: {{P: 5, Q: 6}, {P: 9, Q: 10}}}
	if c, ok := BatchCost(books, outer, 1, by); c != 5*5+(1*5+4*9) || !ok {
		t.Errorf("got %d %v, want 66: the craft takes what the outer reagent left", c, ok)
	}
}

func TestBatchCostLeavesBooks(t *testing.T) {
	books := map[int64][]supply.Level{8170: {{P: 5, Q: 10}, {P: 7, Q: 10}}}
	want := map[int64][]supply.Level{8170: {{P: 5, Q: 10}, {P: 7, Q: 10}}}
	BatchCost(books, rc(1, Reagent{8170, 5}), 3, nil)
	if !reflect.DeepEqual(books, want) {
		t.Errorf("books changed: %v", books)
	}
}

const hr = 3600

// hourly builds points an hour apart ending at the last value (now).
func hourly(vals ...int64) []Point {
	out := make([]Point, len(vals))
	for i, v := range vals {
		out[i] = Point{TS: int64(i) * hr, Cost: v}
	}
	return out
}

func cycle(hours int) []int64 {
	var v []int64
	for i := 0; i < hours; i++ {
		v = append(v, []int64{100, 110, 120, 130, 140}[i%5])
	}
	return v
}

func TestTimingCraftAtMedian(t *testing.T) {
	g := TimeCraft(hourly(append(cycle(50), 120)...), 10)
	if g.State != "craft" || g.Median != 120 || g.Cost != 120 || g.Crafts != 10 {
		t.Errorf("got %+v", g)
	}
}

func TestTimingWait(t *testing.T) {
	g := TimeCraft(hourly(append(cycle(50), 130)...), 10)
	if g.State != "wait" || math.Abs(g.Pct-10.0/120) > 1e-9 {
		t.Errorf("got %+v", g)
	}
}

func TestTimingMedianExcludesNow(t *testing.T) {
	v := make([]int64, 30)
	for i := range v {
		v[i] = 200
	}
	g := TimeCraft(hourly(append(v, 100)...), 10)
	if g.State != "craft" || g.Median != 200 {
		t.Errorf("got %+v", g)
	}
}

func TestTimingShortNow(t *testing.T) {
	if g := TimeCraft(hourly(append(cycle(50), -1)...), 10); g.State != "short" {
		t.Errorf("got %+v", g)
	}
}

func TestTimingSkipsUnbuyableHistory(t *testing.T) {
	v := append([]int64{}, cycle(50)...)
	for i := 0; i < len(v); i += 2 {
		v[i] = -1 // unbuyable points must not count as cheap ones
	}
	g := TimeCraft(hourly(append(v, 115)...), 10)
	// the odd hours of the cycle are 110, 130, 100, 120, 140: median 120 > 115 → craft
	if g.Median != 120 || g.State != "craft" {
		t.Errorf("got %+v, want median 120, craft", g)
	}
}

func TestTimingNew(t *testing.T) {
	if g := TimeCraft(hourly(append(cycle(20), 100)...), 10); g.State != "new" {
		t.Errorf("20 h of history: got %+v", g)
	}
}

func TestTimingNoHistory(t *testing.T) {
	if g := TimeCraft(nil, 10); g.State != "new" {
		t.Errorf("got %+v", g)
	}
}

func TestTimingWindowForgetsOld(t *testing.T) {
	var v []int64
	for i := 0; i < 48; i++ {
		v = append(v, 1000) // days 0-1: an old, high market, outside the 3 days
	}
	v = append(v, cycle(72)...)
	g := TimeCraft(hourly(append(v, 125)...), 10)
	if g.Median != 120 || g.State != "wait" {
		t.Errorf("got %+v, want the old prices forgotten (median 120, wait)", g)
	}
}

func TestBatchCostZeroQuantity(t *testing.T) {
	if c, ok := BatchCost(map[int64][]supply.Level{}, rc(1, Reagent{8170, 0}), 1, nil); c != 0 || !ok {
		t.Errorf("got %d %v, want 0 true", c, ok)
	}
}

func timedRow(list int64) []Row {
	return []Row{{Recipe: Recipe{Item: 900, Per: 1}, Houses: []HouseRow{{House: 113, State: "priced", HasProfit: true, Usual: list, Profit: 1}}}}
}

func TestApplyTimingNoProfit(t *testing.T) {
	// cheap now, but 100 × 0.95 − 990/10 = −4 per craft, under a 50 target
	rows := timedRow(100)
	ApplyTiming(rows, map[int64]Timing{900: {State: "craft", Crafts: 10, Cost: 990, Median: 1000}}, Opts{Houses: []HouseInfo{horde}, MinProfit: 50})
	if g := rows[0].Timing; g == nil || g.State != "noprofit" {
		t.Fatalf("got %+v", g)
	}
	// 1000 × 0.95 − 99 = 851 ≥ 50
	rows = timedRow(1000)
	ApplyTiming(rows, map[int64]Timing{900: {State: "craft", Crafts: 10, Cost: 990, Median: 1000}}, Opts{Houses: []HouseInfo{horde}, MinProfit: 50})
	if g := rows[0].Timing; g == nil || g.State != "craft" {
		t.Fatalf("got %+v", g)
	}
}

func TestApplyTimingNoPriceIsNoProfit(t *testing.T) {
	rows := []Row{{Recipe: Recipe{Item: 900, Per: 1}, Houses: []HouseRow{{House: 113, State: "no_purchases"}}}}
	ApplyTiming(rows, map[int64]Timing{900: {State: "craft", Crafts: 10, Cost: 990, Median: 1000}}, Opts{Houses: []HouseInfo{horde}, MinProfit: 50})
	if g := rows[0].Timing; g == nil || g.State != "noprofit" {
		t.Fatalf("no buyers' price to judge profit by: got %+v", g)
	}
}

func TestApplyTimingKeepsWait(t *testing.T) {
	rows := timedRow(100)
	ApplyTiming(rows, map[int64]Timing{900: {State: "wait", Crafts: 10, Cost: 1200, Median: 1000}}, Opts{Houses: []HouseInfo{horde}, MinProfit: 50})
	if g := rows[0].Timing; g == nil || g.State != "wait" {
		t.Fatalf("got %+v", g)
	}
	other := []Row{{Recipe: Recipe{Item: 901, Per: 1}}}
	ApplyTiming(other, map[int64]Timing{900: {State: "wait"}}, Opts{})
	if other[0].Timing != nil {
		t.Fatal("a recipe without timing got one")
	}
}

// A direct material that isn't listed (the Rugged Armor Kit inside a Mystic one) makes the row's
// own cost unknown, but the batch cost crafted it: profit is judged on the buyers' price.
func TestApplyTimingIgnoresUnlistedDirectMaterial(t *testing.T) {
	rows := []Row{{Recipe: Recipe{Item: 900, Per: 1}, CostOK: false,
		Houses: []HouseRow{{House: 113, State: "priced", Usual: 1000}}}}
	ApplyTiming(rows, map[int64]Timing{900: {State: "craft", Crafts: 10, Cost: 990, Median: 1000}}, Opts{Houses: []HouseInfo{horde}, MinProfit: 50})
	if g := rows[0].Timing; g == nil || g.State != "craft" {
		t.Fatalf("got %+v", g)
	}
}

// Crafting an intermediate must not starve a later material when buying it would cover the batch
// (Codex's Hillman's Leather Vest case, with made-up items): the tunics are cheaper to craft, but
// that uses every hide, so they are bought instead.
func TestBatchCostKeepsAFeasiblePath(t *testing.T) {
	tunic := Recipe{Item: 2, Per: 1, Reagents: []Reagent{{Item: 10, Qty: 1}, {Item: 11, Qty: 6}, {Item: 12, Qty: 6}}}
	vest := Recipe{Item: 1, Per: 1, Reagents: []Reagent{{Item: 2, Qty: 1}, {Item: 10, Qty: 2}, {Item: 12, Qty: 2}}}
	by := map[int64]Recipe{1: vest, 2: tunic}
	books := map[int64][]supply.Level{
		2:  {{P: 100, Q: 10}},
		10: {{P: 1, Q: 30}},
		11: {{P: 1, Q: 60}},
		12: {{P: 1, Q: 60}},
	}
	c, ok := BatchCost(books, vest, 10, by)
	if !ok || c != 1040 {
		t.Fatalf("got %d %v, want 1040 (buy the tunics)", c, ok)
	}
	// With hides and thread to spare, crafting the tunics is cheaper: 10×13 + 20 + 20.
	books[10] = []supply.Level{{P: 1, Q: 40}}
	books[12] = []supply.Level{{P: 1, Q: 80}}
	if c, ok := BatchCost(books, vest, 10, by); !ok || c != 170 {
		t.Fatalf("got %d %v, want 170 (craft the tunics)", c, ok)
	}
}

// An intermediate can be partly bought and partly crafted (Codex's Fine Leather Tunic case, with
// made-up items): neither 15 listed cured hides nor 15 crafted ones cover 30, both together do.
func TestBatchCostBuysSomeAndCraftsTheRest(t *testing.T) {
	hide := Recipe{Item: 20, Per: 1, Reagents: []Reagent{{Item: 21, Qty: 1}, {Item: 22, Qty: 1}}}
	tunic := Recipe{Item: 2, Per: 1, Reagents: []Reagent{{Item: 20, Qty: 3}, {Item: 11, Qty: 6}, {Item: 12, Qty: 4}}}
	by := map[int64]Recipe{2: tunic, 20: hide}
	books := map[int64][]supply.Level{
		20: {{P: 1, Q: 15}},
		21: {{P: 1, Q: 15}},
		22: {{P: 1, Q: 15}},
		11: {{P: 1, Q: 60}},
		12: {{P: 1, Q: 40}},
	}
	if c, ok := BatchCost(books, tunic, 10, by); !ok || c != 15+30+60+40 {
		t.Fatalf("got %d %v, want 145", c, ok)
	}
}

// A few cheap intermediates listed are bought and the rest crafted, when that beats either alone:
// 4 kits at 10, then 50 each; crafting one costs 30.
func TestBatchCostMixesWhenCheaper(t *testing.T) {
	kit := Recipe{Item: 20, Per: 1, Reagents: []Reagent{{Item: 21, Qty: 3}}}
	mystic := Recipe{Item: 1, Per: 1, Reagents: []Reagent{{Item: 20, Qty: 1}}}
	by := map[int64]Recipe{1: mystic, 20: kit}
	books := map[int64][]supply.Level{
		20: {{P: 10, Q: 4}, {P: 50, Q: 100}},
		21: {{P: 10, Q: 1000}},
	}
	if c, ok := BatchCost(books, mystic, 10, by); !ok || c != 4*10+6*30 {
		t.Fatalf("got %d %v, want 220 (buy 4, craft 6)", c, ok)
	}
}

// Buying listed units of a two-per-craft intermediate pays only when it saves a whole craft
// (Codex's Blue Suede Pants case, with made-up items): one hide at 99 saves nothing for an even
// need of 10, so five crafts at 200; for 9 it saves the fifth craft.
func TestBatchCostBuysOnlyWhatSavesACraft(t *testing.T) {
	hide := Recipe{Item: 20, Per: 2, Reagents: []Reagent{{Item: 21, Qty: 1}}}
	pants := Recipe{Item: 1, Per: 1, Reagents: []Reagent{{Item: 20, Qty: 1}}}
	by := map[int64]Recipe{1: pants, 20: hide}
	books := map[int64][]supply.Level{
		20: {{P: 99, Q: 1}},
		21: {{P: 200, Q: 100}},
	}
	if c, ok := BatchCost(books, pants, 10, by); !ok || c != 1000 {
		t.Fatalf("10: got %d %v, want 1000 (five crafts)", c, ok)
	}
	if c, ok := BatchCost(books, pants, 9, by); !ok || c != 99+800 {
		t.Fatalf("9: got %d %v, want 899 (buy one, four crafts)", c, ok)
	}
}
