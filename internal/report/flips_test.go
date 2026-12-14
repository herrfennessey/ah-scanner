package report

import (
	"math"
	"testing"
)

var (
	horde = FlipHouse{ID: 113, Faction: "horde", Cut: 0.05, Tracked: true}
	bw    = FlipHouse{ID: 116, Faction: "blackwater", Cut: 0.15, Tracked: true}
	ally  = FlipHouse{ID: 110, Faction: "alliance", Cut: 0.05, Tracked: true, ViewOnly: true}
)

func g(gold float64) int64 { return int64(gold * 10000) }

func plan(items []FlipItem, gold float64) []Flip { return planRisk(items, gold, StyleCasual) }

func planRisk(items []FlipItem, gold float64, style Style) []Flip {
	f, _, _ := PlanFlips(&FlipInputs{Houses: []FlipHouse{horde, bw, ally}, Items: items}, FlipOptions{Gold: g(gold), Style: style})
	return f
}

func TestRelistGimmeOnly(t *testing.T) {
	// Two dumped at 2g; the rest of the market sits at 9g; market value 9g; sells 300/day,
	// so the 52 units near 9g clear in about four hours.
	it := FlipItem{Item: 1, Name: "Mageweave Cloth", Houses: map[string]*FlipStat{
		"horde": {Fair: g(9), Min: g(2), Sales: 400, SalesPerDay: 60, RobustPerDay: 300,
			Book: []FlipLevel{{g(2), 2}, {g(9), 30}, {g(9.5), 20}}},
	}}
	f := plan([]FlipItem{it}, 40)
	if len(f) != 1 || f[0].Kind != "relist" || f[0].BuyUnits != 2 || f[0].SellAt != g(9)-1 {
		t.Fatalf("want: buy the 2 cheap ones, relist under 9g; got %+v", f)
	}
}

func TestRelistNeverBuysOutTheMarket(t *testing.T) {
	// 30 bracers at 6g, market value 9g: buying them all costs 180g. Even at high risk one
	// flip may use 24g of 40g, and only ~1.5 days of sales (9) may be bought.
	it := FlipItem{Item: 1, Name: "Magister's Bracers", Houses: map[string]*FlipStat{
		"horde": {Fair: g(9), Min: g(6), Sales: 40, SalesPerDay: 6, RobustPerDay: 6,
			Book: []FlipLevel{{g(6), 30}, {g(9), 30}}},
	}}
	f := planRisk([]FlipItem{it}, 40, StyleActive)
	for _, x := range f {
		if x.BuyCost > g(24) || x.BuyUnits > 9 {
			t.Fatalf("over budget or over a day of sales: %+v", x)
		}
	}
	// Buying part of a level leaves the rest at 6g as competition: resale would be under 6g,
	// so it's no flip at all.
	if len(f) != 0 {
		t.Fatalf("partly buying a level isn't a gimme: %+v", f)
	}
	// With gold to buy all 30, the 60 units then near 9g are ~10 days of sales: still no flip.
	if f := planRisk([]FlipItem{it}, 1000, StyleActive); len(f) != 0 {
		t.Fatalf("bought out the market: %+v", f)
	}
}

func TestRelistBandJudgedAtTheResalePrice(t *testing.T) {
	// Dumped at 2g, next at 5g (about market value), a wall at 9g. Resale is just under 5g, where
	// only 12 units compete; the 500 at 9g are beyond the band and must not block the flip.
	it := FlipItem{Item: 10, Name: "Wall", Houses: map[string]*FlipStat{
		"horde": {Fair: g(5.5), Min: g(2), Sales: 400, SalesPerDay: 60, RobustPerDay: 60,
			Book: []FlipLevel{{g(2), 2}, {g(5), 10}, {g(9), 500}}},
	}}
	if f := plan([]FlipItem{it}, 40); len(f) != 1 || f[0].SellAt != g(5)-1 || f[0].Competing != 10 {
		t.Fatalf("%+v", f)
	}
}

func TestCompetitionOnPriceOnlyHouse(t *testing.T) {
	// No book on a price_only sell house: the listed count near the price is the competition.
	s := &FlipStat{Min: 1000, Listed: 40}
	if n := nearSupply(s, 999, 0); n != 40 {
		t.Fatalf("got %d", n)
	}
	if n := nearSupply(s, 500, 0); n != 0 {
		t.Fatalf("got %d", n)
	}
}

func TestBudgetScalesTheFlip(t *testing.T) {
	it := FlipItem{Item: 2, Name: "Heavy Hide", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 1300, Min: 900, Book: []FlipLevel{{900, 500}}},
		"horde":      {Fair: 1300, Min: 1250, Sales: 200, SalesPerDay: 60, RobustPerDay: 400},
	}}
	small, big := plan([]FlipItem{it}, 5), plan([]FlipItem{it}, 200)
	if len(small) != 1 || len(big) != 1 || small[0].BuyUnits >= big[0].BuyUnits || small[0].BuyCost > g(2.5) {
		t.Fatalf("small %+v\nbig %+v", small, big)
	}
}

func TestAllianceRouteNeedsFastAllianceSales(t *testing.T) {
	mk := func(allySalesPerDay float64, allyPrice int64) FlipItem {
		return FlipItem{Item: 3, Name: "Elemental Air", Houses: map[string]*FlipStat{
			"horde":      {Fair: 2200, Min: 1500, Book: []FlipLevel{{1500, 20}}},
			"blackwater": {Fair: 1500, Min: 0, Sales: 1, SalesPerDay: 0.5, RobustPerDay: 2},
			"alliance":   {Fair: allyPrice, Min: allyPrice, Sales: 60, SalesPerDay: allySalesPerDay, RobustPerDay: 80},
		}}
	}
	// Alliance pays 31s and buys 20 times a day: sell on Blackwater just under 29.45s. Selling on
	// Blackwater needs a player who comes back (not away).
	if f := planRisk([]FlipItem{mk(20, 3100)}, 40, StyleAway); len(f) != 0 {
		t.Fatalf("away sells on Horde only: %+v", f)
	}
	f := planRisk([]FlipItem{mk(20, 3100)}, 40, StyleCasual)
	if len(f) != 1 || f[0].Kind != "alliance" || f[0].SellAt != 2945 {
		t.Fatalf("fast Alliance demand should pass: %+v", f)
	}
	// Same prices, but Alliance barely buys it: no flip, whatever Blackwater's price.
	if f := planRisk([]FlipItem{mk(1, 3100)}, 40, StyleCasual); len(f) != 0 {
		t.Fatalf("slow Alliance demand should block: %+v", f)
	}
	// Alliance cheaper at home than our buy price allows: no flip.
	if f := planRisk([]FlipItem{mk(20, 1600)}, 40, StyleCasual); len(f) != 0 {
		t.Fatalf("cheap Alliance should block: %+v", f)
	}
}

func TestBlackwaterPremiumJudgedOnBlackwater(t *testing.T) {
	// The Coarse Thread case: 12c at both homes, but Blackwater buyers pay 89c, 20 times a day.
	// With Blackwater's own purchases on record, neither home price caps the resale.
	mk := func(horde int64, sold12 []SaleLevel, trend float64) FlipItem {
		at := []SaleLevel{{P: priceStep(89), Q: 600, N: 40}}
		return FlipItem{Item: 8, Name: "Coarse Thread", Houses: map[string]*FlipStat{
			"horde": {Fair: horde, Min: horde, Book: []FlipLevel{{horde, 2000}}},
			"blackwater": {Fair: 85, Min: 90, Clearing: 89, Trend: trend, Sales: 140, SalesPerDay: 20, RobustPerDay: 300,
				Evidence: true, Sold12: sold12, Sold48: at},
			"alliance": {Fair: 12, Min: 12, Sales: 60, SalesPerDay: 20, RobustPerDay: 800},
		}}
	}
	recent := []SaleLevel{{P: priceStep(89), Q: 100, N: 10}}
	premium := func(f []Flip) *Flip {
		for i := range f {
			if f[i].Kind == "alliance" {
				return &f[i]
			}
		}
		return nil
	}
	x := premium(plan([]FlipItem{mk(12, recent, 0)}, 40))
	if x == nil || x.SellAt != 85 || x.BuyUnits == 0 || x.BuyUnits > 300 {
		t.Fatalf("want the Blackwater premium flip at its market value (85c), sized to its buyers: %+v", x)
	}
	if x.Demand != 300 {
		t.Fatalf("demand should be Blackwater's own: %+v", x)
	}
	// A thin premium (bought at 50c to sell at 85c, 1.7x) doesn't clear doubling the money.
	if x := premium(plan([]FlipItem{mk(50, recent, 0)}, 40)); x != nil {
		t.Fatalf("a thin premium should be left alone: %+v", x)
	}
	// Nobody on Blackwater paid that much in the last 12 hours: unproven.
	if x := premium(plan([]FlipItem{mk(12, nil, 0)}, 40)); x != nil {
		t.Fatalf("no recent Blackwater buyers at the price should block: %+v", x)
	}
	// Blackwater's price sliding 15% a day: falling.
	if x := premium(plan([]FlipItem{mk(12, recent, -0.15)}, 40)); x != nil {
		t.Fatalf("a sliding Blackwater price should block: %+v", x)
	}
}

func TestCrossIntoRisingMarketAsksWhatBuyersPay(t *testing.T) {
	// The Savory Whimsyfin Delight case: Horde's 7-day value (8.3s) lags a market that moved
	// up; Horde buyers paid 14.9s over the last day and 2+ in the last 12 hours. Blackwater sells
	// it at 9.96s. Capped at the stale value there's no gap; at what buyers pay there is.
	mk := func(trend float64) FlipItem {
		paid := []SaleLevel{{P: priceStep(1490), Q: 2000, N: 30}}
		return FlipItem{Item: 7, Name: "Savory Whimsyfin Delight", Houses: map[string]*FlipStat{
			"blackwater": {Fair: 790, Min: 996, Book: []FlipLevel{{996, 300}}},
			"horde": {Fair: 830, Min: 1491, Clearing: 1493, Trend: trend, Sales: 220, SalesPerDay: 38, RobustPerDay: 2300,
				Evidence: true, Sold12: paid, Sold48: paid, Book: []FlipLevel{{1491, 360}}},
		}}
	}
	cross := func(f []Flip) *Flip {
		for i := range f {
			if f[i].Kind == "cross" {
				return &f[i]
			}
		}
		return nil
	}
	if x := cross(plan([]FlipItem{mk(0.5)}, 40)); x == nil || x.SellAt != 1490 {
		t.Fatalf("rising: want a cross flip listed at 14.90s, got %+v", x)
	}
	// The same market turning down: the stale value caps it again, so no gap.
	if x := cross(plan([]FlipItem{mk(-0.05)}, 40)); x != nil {
		t.Fatalf("falling: want no cross flip, got %+v", x)
	}
}

func TestOneSaleIsNotEvidence(t *testing.T) {
	// The Jagged Arrow case: one 6,600-arrow sale on Blackwater.
	it := FlipItem{Item: 4, Name: "Jagged Arrow", Houses: map[string]*FlipStat{
		"horde":      {Fair: 6, Min: 6, Book: []FlipLevel{{6, 20000}}},
		"blackwater": {Fair: 60, Min: 60, Sales: 1, SalesPerDay: 1, SoldPerDay: 6600, RobustPerDay: 0},
	}}
	if f := plan([]FlipItem{it}, 40); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestSmallSureFlipSurvivesBiggerBudget(t *testing.T) {
	it := FlipItem{Item: 5, Name: "Firefin Snapper", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 40, Min: 16, Book: []FlipLevel{{16, 471}}},
		"horde":      {Fair: 60, Min: 60, Sales: 200, SalesPerDay: 31, RobustPerDay: 600},
	}}
	for _, gold := range []float64{40, 200, 1000} {
		if f := plan([]FlipItem{it}, gold); len(f) != 1 {
			t.Fatalf("%.0fg: a sure, quick ~60s flip should still show: %+v", gold, f)
		}
	}
}

func TestRelistRespectsListingsBeyondCachedBook(t *testing.T) {
	// Codex's case: 40 one-unit levels at 1,000–1,039c are cached, a 41st sits at 1,040c,
	// market value 10,000c. Buying all 40 must not price the relist at market value.
	var book []FlipLevel
	for p := int64(1000); p < 1040; p++ {
		book = append(book, FlipLevel{P: p, Q: 1})
	}
	it := FlipItem{Item: 6, Name: "Cached Book", Houses: map[string]*FlipStat{
		"horde": {Fair: 10000, Min: 1000, Sales: 100, SalesPerDay: 40, RobustPerDay: 400, Book: book, Beyond: 1040},
	}}
	if f := plan([]FlipItem{it}, 40); len(f) != 0 {
		t.Fatalf("the 1,040c listing beyond the cache is the real competition: %+v", f)
	}
	// Without a level beyond the cache (the book really ends), the market-value ceiling applies.
	it.Houses["horde"].Beyond = 0
	if f := plan([]FlipItem{it}, 40); len(f) != 1 || f[0].SellAt != 10000 {
		t.Fatalf("complete book: %+v", f)
	}
}

func TestSlowRecipeNeedsADay(t *testing.T) {
	// The cooking recipe case: 22 listed at 1.77g, ~6 sell a day (8 separate sales). A cheap
	// one on Blackwater looks like a 1g+ profit, but ours would wait behind ~3.5 days of supply.
	var book []FlipLevel
	book = append(book, FlipLevel{P: 17700, Q: 22})
	it := FlipItem{Item: 5482, Name: "Recipe: Kaldorei Spider Kabob", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 9000, Min: 3500, Book: []FlipLevel{{3500, 3}}},
		"horde":      {Fair: 17700, Min: 17700, Listed: 22, Sales: 60, SalesPerDay: 8, RobustPerDay: 6, Book: book},
	}}
	for _, r := range Styles {
		if f := planRisk([]FlipItem{it}, 40, r); len(f) != 0 {
			t.Fatalf("%s: a recipe with days of supply ahead of it is no flip: %+v", r, f)
		}
	}
	// With only 4 competing at the price, a day of buyers takes ours too: every style posts a
	// 24h listing that can wait for them.
	it.Houses["horde"].Book = []FlipLevel{{17700, 4}}
	for _, r := range Styles {
		if f := planRisk([]FlipItem{it}, 40, r); len(f) != 1 || f[0].Competing != 4 {
			t.Fatalf("%s: %+v", r, f)
		}
	}
}

func TestCompetitionShrinksTheBuy(t *testing.T) {
	// Horde sells 400 a day; 70 are already listed just above our price, so a flip that should
	// be gone within the day may only add 330.
	it := FlipItem{Item: 7, Name: "Heavy Leather", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 300, Min: 100, Book: []FlipLevel{{100, 500}}},
		"horde":      {Fair: 260, Min: 250, Sales: 500, SalesPerDay: 80, RobustPerDay: 400, Book: []FlipLevel{{250, 70}, {400, 900}}},
	}}
	f := planRisk([]FlipItem{it}, 40, StyleActive)
	if len(f) != 1 || f[0].BuyUnits != 330 || f[0].Competing != 70 || f[0].DaysToSell != 1 {
		t.Fatalf("%+v", f)
	}
}

func TestRankedByExpectedProfit(t *testing.T) {
	fast := FlipItem{Item: 8, Name: "Fast", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 300, Min: 100, Book: []FlipLevel{{100, 50}}},
		"horde": {Fair: 300, Min: 300, Sales: 500, SalesPerDay: 80, RobustPerDay: 2000,
			Front: &FrontStat{N: 50, Sold: [4]float64{45, 49, 50, 50}}},
	}}
	slow := FlipItem{Item: 9, Name: "Slow", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 30000, Min: 10000, Book: []FlipLevel{{10000, 1}}},
		"horde": {Fair: 30000, Min: 30000, Sales: 50, SalesPerDay: 6, RobustPerDay: 5,
			Front: &FrontStat{N: 50, Sold: [4]float64{2, 10, 20, 30}}},
	}}
	// Fast sells within the hour for a little; Slow takes most of a day for more. Gold sitting
	// idle isn't the limit, so the bigger expected profit comes first.
	f := planRisk([]FlipItem{fast, slow}, 40, StyleActive)
	if len(f) != 2 || f[0].Name != "Slow" || f[0].Expected <= f[1].Expected || f[0].ProfitPerDay >= f[1].ProfitPerDay {
		t.Fatalf("the bigger expected profit should rank first: %+v", f)
	}
}

func TestRelistPriceFoundBeforeSupplyCheck(t *testing.T) {
	// Codex's case: 8g, low risk, 40 sales a day; one unit at 2g, one at 4g and 100 at 9g (market
	// value 4.2g, so 4g isn't a slide). Buy the 2g unit and relist just under 4g: only the 4g
	// unit competes.
	it := FlipItem{Item: 10, Name: "Codex Case", Houses: map[string]*FlipStat{
		"horde": {Fair: g(4.2), Min: g(2), Sales: 100, SalesPerDay: 40, RobustPerDay: 40,
			Book: []FlipLevel{{g(2), 1}, {g(4), 1}, {g(9), 100}}},
	}}
	f := plan([]FlipItem{it}, 8)
	if len(f) != 1 || f[0].BuyUnits != 1 || f[0].SellAt != g(4)-1 || f[0].Competing != 1 {
		t.Fatalf("%+v", f)
	}
}

func TestBlackwaterCappedByHomePrices(t *testing.T) {
	// The Dreamfoil case: Blackwater's market value (37s) is left over from yesterday; 21 sit at
	// 20.95s, but Horde has 2,600 at 15.80s and Alliance 485 at 16.65s. Nobody pays 37s.
	it := FlipItem{Item: 13463, Name: "Dreamfoil", Houses: map[string]*FlipStat{
		"blackwater": {Fair: 3719, Min: 2095, Listed: 38, Sales: 30, SalesPerDay: 35, RobustPerDay: 190,
			Book: []FlipLevel{{2095, 21}, {5619, 17}}},
		"horde":    {Fair: 1910, Min: 1580, Listed: 2592, Sales: 255, SalesPerDay: 295, RobustPerDay: 3780, Book: []FlipLevel{{1580, 24}, {1600, 583}}},
		"alliance": {Fair: 1697, Min: 1665, Listed: 485, Sales: 18, SalesPerDay: 52, RobustPerDay: 545},
	}}
	for _, r := range []Style{StyleAway, StyleCasual, StyleActive} {
		for _, f := range planRisk([]FlipItem{it}, 40, r) {
			if f.SellHouse == "blackwater" && f.SellAt >= 1665 {
				t.Fatalf("%s: sells on Blackwater above both home prices: %+v", r, f)
			}
		}
	}
	// With none listed on the Alliance side, Alliance buyers have no cheaper option: no cap.
	it.Houses["alliance"].Min = 0
	if c := blackwaterHomeCap(it, true); c != 0 {
		t.Fatalf("cap %d", c)
	}
}

func TestFallingMarketOnlyAtHighRisk(t *testing.T) {
	// The Giant Egg case: Horde slid from 17s to 8s and Alliance from 25s to 20s (market value
	// 24.11s). Reselling on Blackwater at 19s, just under a falling Alliance price, is riding a
	// slide: not a low or medium risk flip.
	it := FlipItem{Item: 12207, Name: "Giant Egg", Houses: map[string]*FlipStat{
		"horde":      {Fair: 1398, Min: 795, Sales: 145, SalesPerDay: 60, RobustPerDay: 1000, Book: []FlipLevel{{795, 56}, {895, 149}}},
		"blackwater": {Fair: 2499, Min: 2395, Sales: 88, SalesPerDay: 60, RobustPerDay: 190, Book: []FlipLevel{{2395, 82}}},
		"alliance":   {Fair: 2411, Min: 2000, Sales: 21, SalesPerDay: 20, RobustPerDay: 100},
	}}
	for _, r := range []Style{StyleAway, StyleCasual} {
		if f := planRisk([]FlipItem{it}, 40, r); len(f) != 0 {
			t.Fatalf("%s: %+v", r, f)
		}
	}
	hasAlliance := func(f []Flip) bool {
		for _, x := range f {
			if x.Kind == "alliance" {
				return true
			}
		}
		return false
	}
	if f := planRisk([]FlipItem{it}, 40, StyleActive); !hasAlliance(f) {
		t.Fatalf("high risk accepts the slide: %+v", f)
	}
	// Steady Alliance price (market value 21s): the same flip is fine at medium risk.
	it.Houses["alliance"].Fair = 2100
	if f := planRisk([]FlipItem{it}, 40, StyleCasual); !hasAlliance(f) {
		t.Fatalf("steady: %+v", f)
	}
}

func TestHighDepositBlackwaterSkipped(t *testing.T) {
	// The Vibrant Plume case: 8s on Horde, ~17s on Blackwater and ~18.7s Alliance, but it vendors
	// for 8s25c, so a 24-hour Blackwater listing costs ~24s75c of deposit per unit (5× the
	// faction house's 1s65c 8-hour rate, times 3). Undercut once and the deposit wipes out the margin.
	bwDep := FlipHouse{ID: 116, Faction: "blackwater", Cut: 0.15, Tracked: true, DepositMult: 5}
	it := FlipItem{Item: 5117, Name: "Vibrant Plume", Deposit: 165, Houses: map[string]*FlipStat{
		"horde":      {Fair: 877, Min: 804, Sales: 400, SalesPerDay: 180, RobustPerDay: 1500, Book: []FlipLevel{{804, 200}}},
		"blackwater": {Fair: 1700, Min: 1700, Sales: 100, SalesPerDay: 60, RobustPerDay: 400},
		"alliance":   {Fair: 1874, Min: 1874, Sales: 59, SalesPerDay: 60, RobustPerDay: 400},
	}}
	in := &FlipInputs{Houses: []FlipHouse{horde, bwDep, ally}, Items: []FlipItem{it}}
	for _, r := range []Style{StyleAway, StyleCasual, StyleActive} {
		f, _, _ := PlanFlips(in, FlipOptions{Gold: g(40), Style: r})
		for _, x := range f {
			if x.SellHouse == "blackwater" {
				t.Fatalf("%s: %+v", r, x)
			}
		}
	}
	// The same flip with a light deposit would pass: the deposit is what stops it. (At real
	// 24-hour rates even Horde's 1x, 4s95c a unit, would sink it.)
	bwDep.DepositMult = 1
	in.Houses[1] = bwDep
	in.Items[0].Deposit = 30
	if f, _, _ := PlanFlips(in, FlipOptions{Gold: g(40), Style: StyleActive}); len(f) == 0 {
		t.Fatal("with a light deposit the flip should exist; the test isn't testing the deposit")
	}
}

func TestDepositsWeighOnExpectedProfit(t *testing.T) {
	// 4 units bought at 1g, sold at ~2g with a 42s deposit each for a 24h listing: 2g profit if
	// it all sells, less once missed rounds lose 1.68g of deposit each. A 90s deposit eats the
	// margin. FlipItem.Deposit is the 8-hour rate, a third of the 24-hour one.
	mk := func(dep24 int64) FlipItem {
		return FlipItem{Item: 11, Name: "Deposit Heavy", Deposit: dep24 * depositHours / 24, Houses: map[string]*FlipStat{
			"blackwater": {Fair: g(2), Min: g(1), Book: []FlipLevel{{g(1), 4}}},
			"horde":      {Fair: g(2), Min: g(2), Sales: 200, SalesPerDay: 40, RobustPerDay: 400},
		}}
	}
	for _, r := range Styles {
		f := planRisk([]FlipItem{mk(4200)}, 40, r)
		light := planRisk([]FlipItem{mk(300)}, 40, r)
		if len(f) != 1 || len(light) != 1 || f[0].DepositAtRisk != 4*1400*int64(f[0].ListHours)/depositHours || f[0].Expected > f[0].Profit || f[0].Expected >= light[0].Expected {
			t.Fatalf("%s: %+v (light deposit %+v)", r, f, light)
		}
		if f := planRisk([]FlipItem{mk(9000)}, 40, r); len(f) != 0 {
			t.Fatalf("%s: deposit eats it: %+v", r, f)
		}
	}
}

func TestBufferPicksTheUnitsThatSurviveIt(t *testing.T) {
	// Codex's case: one unit at 10s and seven at 1.3g on Blackwater, resale ~2g on Horde, 40s
	// deposit per unit. Low risk must buy just the 10s unit (~60s after three lost deposits),
	// not reject the item because the 1.3g units can't carry the buffer.
	it := FlipItem{Item: 12, Name: "Codex Buffer", Deposit: 4000 * depositHours / 24, Houses: map[string]*FlipStat{
		"blackwater": {Fair: g(2), Min: 1000, Book: []FlipLevel{{1000, 1}, {g(1.3), 7}}},
		"horde":      {Fair: g(2), Min: g(2), Sales: 200, SalesPerDay: 40, RobustPerDay: 400},
	}}
	f := plan([]FlipItem{it}, 40)
	if len(f) != 1 || f[0].BuyUnits != 1 || f[0].Profit-2*f[0].DepositAtRisk < 1000 {
		t.Fatalf("%+v", f)
	}
}

func TestExpectedProfitWeighsRelists(t *testing.T) {
	// Sure to sell: expected equals gross - cost, in one round.
	if ev, r, all := expectedProfit(10000, 6000, 500, 1, 1, 0, 5, 0); ev != 4000 || r != 1 || all != 1 {
		t.Fatalf("sure: %d %v %v", ev, r, all)
	}
	// Half the time a round fails: some deposits and undercuts are expected, more rounds too.
	ev, r, _ := expectedProfit(10000, 6000, 500, 0.5, 1, 0, 5, 6000)
	if ev >= 4000 || ev < 3000 || r <= 1.5 {
		t.Fatalf("coin flip: %d %v", ev, r)
	}
	// A slow seller with a big deposit is worth less than the same flip that sells fast.
	slow, _, _ := expectedProfit(10000, 6000, 2000, 0.1, 1, 0, 5, 6000)
	fast, _, _ := expectedProfit(10000, 6000, 2000, 0.5, 1, 0, 5, 6000)
	if slow >= fast {
		t.Fatalf("slow %d fast %d", slow, fast)
	}
}

func TestExpectedProfitChargesOnlyRealRelists(t *testing.T) {
	// Visiting is free: a listing that's never undercut and doesn't run out keeps its price and
	// deposit, however often you look. One that's always undercut pays for every round.
	calm, _, _ := expectedProfit(10000, 6000, 500, 0.2, 0, 0, 12, 3000)
	chased, _, _ := expectedProfit(10000, 6000, 500, 0.2, 1, 0, 12, 3000)
	if calm <= chased {
		t.Fatalf("calm %d chased %d", calm, chased)
	}
	// More visits at the same per-round chance never hurt a listing nobody undercuts.
	few, _, _ := expectedProfit(10000, 6000, 500, 0.2, 0, 0, 5, 3000)
	if calm < few {
		t.Fatalf("12 rounds %d < 5 rounds %d", calm, few)
	}
	// A listing that runs out every round loses its deposit each time, at the same price.
	lapsing, _, _ := expectedProfit(10000, 6000, 500, 0.2, 0, 1, 12, 3000)
	if lapsing >= calm || lapsing <= chased {
		t.Fatalf("lapsing %d (calm %d, chased %d)", lapsing, calm, chased)
	}
}

func TestExpectedProfitValuesLeftoverStock(t *testing.T) {
	// One round (away), 20% chance: 80% of the time the stock is left at the going price. If
	// that's under cost, the flip loses money on average; the old model assumed a last sale.
	ev, _, all := expectedProfit(10000, 6000, 100, 0.2, 1, 0, 1, 3000)
	if ev >= 0 || math.Abs(all-0.2) > 1e-9 {
		t.Fatalf("leftover under cost: %d (sold out %.2f)", ev, all)
	}
	// More visits at the same per-visit chance sell more of it and earn more.
	more, _, all5 := expectedProfit(10000, 6000, 100, 0.2, 1, 0, 12, 3000)
	if more <= ev || all5 <= 0.9 {
		t.Fatalf("12 visits: %d (sold out %.2f)", more, all5)
	}
}

func TestOddsLookups(t *testing.T) {
	if sellChance("horde", 0.1) != 0.51 || sellChance("horde", 2) != 0.16 || sellChance("blackwater", 10) != 0.09 {
		t.Fatal("sell chance table")
	}
	one := &FlipStat{Fair: 1000, Book: []FlipLevel{{400, 1}}}
	if goneSoon("horde", one) != 0.51 {
		t.Fatal("single unit at 40% of market on Horde")
	}
	if goneSoon("horde", &FlipStat{Fair: 1000, Book: []FlipLevel{{950, 1}}}) != 0 {
		t.Fatal("near market isn't in the measurements")
	}
}

func TestMinimumDepositPerAuction(t *testing.T) {
	// A tiny deposit (0.2c a unit) still costs 1s per auction.
	it := FlipItem{Item: 13, Name: "Cheap Fish", Deposit: 0, Houses: map[string]*FlipStat{
		"blackwater": {Fair: 100, Min: 20, Book: []FlipLevel{{20, 100}}},
		"horde":      {Fair: 100, Min: 100, Sales: 900, SalesPerDay: 300, RobustPerDay: 2000},
	}}
	f := plan([]FlipItem{it}, 40)
	if len(f) != 1 || f[0].DepositAtRisk != 100 {
		t.Fatalf("%+v", f)
	}
}

func TestCapUnitsKeepsWholeLotsWithMostGoldPerUnit(t *testing.T) {
	// Most gold first, as PlanFlips sorts: the big lot earns the most but 600 units won't fit.
	flips := []Flip{
		{Name: "Blue Dye", BuyUnits: 600, Expected: g(3.4)},
		{Name: "Dark Iron Bomb", BuyUnits: 11, Expected: g(3.0)},
		{Name: "Linen Bandage", BuyUnits: 150, Expected: g(1.2)},
		{Name: "Fishing Pole", BuyUnits: 4, Expected: g(1.5)},
	}
	got := capUnits(flips, 200)
	var names []string
	var units int64
	for _, f := range got {
		names = append(names, f.Name)
		units += f.BuyUnits
	}
	// Bomb (0.27g/unit), Pole (0.375g/unit) and Bandage (0.008g/unit) fit in 165 units; Dye doesn't.
	if units > 200 || len(got) != 3 || got[0].Name != "Dark Iron Bomb" || got[1].Name != "Linen Bandage" || got[2].Name != "Fishing Pole" {
		t.Fatalf("want Bomb, Bandage, Pole in input order within 200 units; got %v (%d units)", names, units)
	}
	// A lot that doesn't fit is skipped, not trimmed, and smaller ones are still tried.
	if got := capUnits(flips, 10); len(got) != 1 || got[0].Name != "Fishing Pole" {
		t.Fatalf("10 units fits only the pole; got %+v", got)
	}
	if got := capUnits(flips, 3); len(got) != 0 {
		t.Fatalf("nothing fits in 3 units; got %+v", got)
	}
}

func TestMaxUnitsLimitsAPlan(t *testing.T) {
	it := FlipItem{Item: 1, Name: "Mageweave Cloth", Houses: map[string]*FlipStat{
		"horde": {Fair: g(9), Min: g(2), Sales: 400, SalesPerDay: 60, RobustPerDay: 300,
			Book: []FlipLevel{{g(2), 2}, {g(9), 30}, {g(9.5), 20}}},
	}}
	in := &FlipInputs{Houses: []FlipHouse{horde, bw, ally}, Items: []FlipItem{it}}
	if f, _, _ := PlanFlips(in, FlipOptions{Gold: g(40), MaxUnits: 5}); len(f) != 1 {
		t.Fatalf("the 2-unit lot fits a 5-unit cap: %+v", f)
	}
	if f, _, _ := PlanFlips(in, FlipOptions{Gold: g(40), MaxUnits: 1}); len(f) != 0 {
		t.Fatalf("the 2-unit lot is over a 1-unit cap: %+v", f)
	}
}

func TestMoreGoldNeverHidesAFlip(t *testing.T) {
	// A small, sure relist: two dumped at 10s under a 35s market that sells 300 a day, about 40s
	// to make. More gold can only add flips: you can still do this one with 500g.
	it := FlipItem{Item: 11, Name: "Small Gimme", Houses: map[string]*FlipStat{
		"horde": {Fair: g(0.35), Min: g(0.1), Sales: 400, SalesPerDay: 60, RobustPerDay: 300,
			Book: []FlipLevel{{g(0.1), 2}, {g(0.35), 30}, {g(0.4), 20}}},
	}}
	poor := plan([]FlipItem{it}, 40)
	if len(poor) != 1 || poor[0].Expected >= 5000 {
		t.Fatalf("want one flip under 50s at 40g: %+v", poor)
	}
	for _, gold := range []float64{80, 160, 500, 5000} {
		if rich := plan([]FlipItem{it}, gold); len(rich) != 1 {
			t.Errorf("at %vg the %s flip (%s expected) is gone", gold, it.Name, Gold(poor[0].Expected))
		}
	}
}

func TestTooSmallIsNotNeedsMoreGold(t *testing.T) {
	// The same gimme at a tenth of the price makes about 3s: under the floor, with gold to spare.
	it := FlipItem{Item: 12, Name: "Tiny Gimme", Houses: map[string]*FlipStat{
		"horde": {Fair: g(0.035), Min: g(0.01), Sales: 400, SalesPerDay: 60, RobustPerDay: 300,
			Book: []FlipLevel{{g(0.01), 2}, {g(0.035), 30}, {g(0.04), 20}}},
	}}
	f, fn, _ := PlanFlips(&FlipInputs{Houses: []FlipHouse{horde, bw, ally}, Items: []FlipItem{it}}, FlipOptions{Gold: g(500)})
	r := fn["horde → horde"]
	if len(f) != 0 || r == nil || r.TooSmall != 1 || r.OverBudget != 0 {
		t.Fatalf("want it counted as too small, not as needing gold: %+v %+v", f, r)
	}
}
