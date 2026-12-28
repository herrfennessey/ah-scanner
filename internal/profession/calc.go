package profession

import (
	"math"

	"github.com/herrfennessey/ah-scanner/internal/orderbook"
	"github.com/herrfennessey/ah-scanner/internal/report"
)

// Sale is N tracker-classified purchases of a product at one unit price.
type Sale struct {
	Price int64 // per unit
	Units int64 // units bought across the N purchases
	N     int64
	Days  int // the smallest window they fall in: 1, 7 or 14 days
}

// ProductHouse is what one house shows about a product: purchases and open listings of the plain
// item (no random suffix), and volume per day over the window across every variant.
type ProductHouse struct {
	Sales                   []Sale             // last 14 days, plain variant
	Listed                  []orderbook.Level  // open listings, plain variant, cheapest first
	BlankLo                 float64            // sold per day (tracker's lower bound), plain variant
	SoldLo, SoldEst, SoldHi float64            // sold per day, all variants
	Variants                map[string]float64 // suffixed variant → sold per day (lower bound)
	Closures                int64              // units that ended in the window, plain variant (sold or not)
	Seen                    bool               // ever traded on this house (all-time rollups or open listings)
}

// HouseInfo is a house the products sell on.
type HouseInfo struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Faction     string  `json:"faction"`
	Cut         float64 `json:"cut"`
	DepositMult float64 `json:"deposit_mult"`
	AsOf        int64   `json:"as_of"`       // newest scan
	StaleAsOf   int64   `json:"stale_as_of"` // newest scan of whichever feed (gear, commodities) is further behind
	Days        int     `json:"days"`        // days the volume averages over
	Partial     bool    `json:"partial"`     // only today's partial day was available
}

// Market is everything Rows needs, loaded by Load.
type Market struct {
	Now      int64
	Mats     map[int64][]orderbook.Level       // Horde order book per reagent, cheapest first
	Products map[int64]map[int64]*ProductHouse // product item → house id → market
	Vendor   map[int64]int64                   // vendor sell price per unit
	BoP      map[int64]bool                    // binds on pickup, from the item's API tooltip
	Variable map[int64]bool                    // ever seen under more than one variant, or only a suffixed one
	Names    map[int64]string
	Info     map[int64]orderbook.ItemInfo // name, icon and quality for the page
}

// Opts sets the houses and the money rules.
type Opts struct {
	Houses      []HouseInfo
	DepositRate float64 // faction-house deposit for an 8-hour post, share of vendor price
	MinProfit   int64   // profit a craft must make to be worth it, copper
}

// MatLine is one reagent of a craft, bought through the Horde book.
type MatLine struct {
	Item int64  `json:"item"`
	Name string `json:"name"`
	Qty  int64  `json:"qty"`
	Cost int64  `json:"cost"`
	OK   bool   `json:"ok"` // enough listed
}

// HouseRow is a recipe's numbers on one house. Money is copper; profit fields are set only when
// HasProfit, and break-even only when the materials can be bought.
type HouseRow struct {
	House   int64  `json:"house"`
	State   string `json:"state"` // priced, variable, bop, ambiguous, no_purchases, no_data
	Ask     int64  `json:"ask"`   // what to list a unit at (report.AskPrice)
	Usual   int64  `json:"usual"` // what buyers usually pay per unit (report.UsualPrice)
	Samples int    `json:"samples"`
	Window  string `json:"window"` // 24h, 7d or 14d
	Few     bool   `json:"few"`    // under 3 purchases to go by

	Floor          int64 `json:"floor"`             // cheapest open listing
	UnitsAtOrBelow int64 `json:"units_at_or_below"` // units listed at or below Usual

	HasProfit    bool    `json:"has_profit"`
	Profit       int64   `json:"profit"`        // per craft, sold at Ask on the first post
	ProfitFailed int64   `json:"profit_failed"` // after one post that doesn't sell
	ROI          float64 `json:"roi"`           // Profit / material cost
	Deposit      int64   `json:"deposit"`       // one 8-hour post of a craft's output

	Dipped        bool  `json:"dipped"`         // listed at over 10% under Usual
	RecoverProfit int64 `json:"recover_profit"` // per craft at Usual, when Dipped

	BreakEven int64 `json:"break_even"` // list price per unit for no profit

	SoldLo   float64            `json:"sold_lo"`
	SoldEst  float64            `json:"sold_est"`
	SoldHi   float64            `json:"sold_hi"`
	Variants map[string]float64 `json:"variants,omitempty"`
}

// Row is one recipe, priced.
type Row struct {
	Recipe
	Green      int        `json:"green"`
	Cost       int64      `json:"cost"`
	CostOK     bool       `json:"cost_ok"`
	CostCrafts bool       `json:"cost_crafts"` // a material isn't listed, so Cost crafts it
	Mats       []MatLine  `json:"mats"`
	Vendor     int64      `json:"vendor"` // product vendor sell price per unit
	Houses     []HouseRow `json:"houses"`
	Verdict    string     `json:"verdict"`          // VerdictCraft, VerdictHold, VerdictNo or "" (no price or cost)
	Timing     *Timing    `json:"timing,omitempty"` // is now a cheap moment to buy a batch's materials
}

// Verdicts on crafting now, buying every material at today's prices and selling on the materials
// house: it makes the minimum at today's price; only if the price recovers; neither.
const (
	VerdictCraft = "craft"
	VerdictHold  = "hold"
	VerdictNo    = "no"
)

// DefaultMinProfit is the profit per craft worth the trouble, unless asked otherwise: 1g, and 5s
// for cooking (1g a batch of 20), where no recipe makes 1g on its own.
func DefaultMinProfit(prof string) int64 {
	if prof == "cooking" {
		return 500
	}
	return 10000
}

// Odds is how often a price over 10% under its usual one was paid again within a day.
type Odds struct {
	Text string `json:"text"`
	From string `json:"from"` // the days replayed
}

// RecoveryOdds are fixed numbers from a replay of 281 products on Horde: someone paid 95%+ of the
// usual price within 24 h in 36% of leatherworking's dips and 46% of cooking's. Within 5 h the
// cheapest listing was back there in only 19% and 16%.
func RecoveryOdds(prof string) Odds {
	o := Odds{Text: "about 1 in 3", From: "Nov 25 – Dec 16"}
	if prof == "cooking" {
		o.Text = "a bit under half"
	}
	return o
}

// minDeposit is the smallest deposit an auction costs (1s), as report.minDeposit.
const minDeposit = 100

// Rows prices every recipe of p on each house in o.
func Rows(p Profession, m *Market, o Opts) []Row {
	out := make([]Row, 0, len(p.Recipes))
	byItem := make(map[int64]Recipe, len(p.Recipes))
	for _, rc := range p.Recipes {
		if _, ok := byItem[rc.Item]; !ok {
			byItem[rc.Item] = rc
		}
	}
	for _, rc := range p.Recipes {
		r := Row{Recipe: rc, Green: rc.Green(), CostOK: true, Vendor: m.Vendor[rc.Item]}
		for _, x := range rc.Reagents {
			c, ok := orderbook.BuyCost(m.Mats[x.Item], x.Qty)
			r.Mats = append(r.Mats, MatLine{Item: x.Item, Name: m.Names[x.Item], Qty: x.Qty, Cost: c, OK: ok})
			r.Cost += c
			r.CostOK = r.CostOK && ok
		}
		if !r.CostOK {
			if c, ok := BatchCost(m.Mats, rc, 1, byItem); ok {
				r.Cost, r.CostOK, r.CostCrafts = c, true, true
			}
		}
		for _, h := range o.Houses {
			r.Houses = append(r.Houses, houseRow(rc, r, m, h, o))
		}
		if len(r.Houses) > 0 {
			r.Verdict = verdict(r.Houses[0], o.MinProfit)
		}
		out = append(out, r)
	}
	return out
}

// verdict judges a craft on the house its materials come from (Horde, the first one): crafts
// hardly ever sell on Blackwater. One or two sales give a price but no reason to buy materials.
func verdict(h HouseRow, least int64) string {
	switch {
	case !h.HasProfit:
		return ""
	case h.Few:
		return VerdictNo
	case h.Profit >= least:
		return VerdictCraft
	case h.Dipped && h.RecoverProfit >= least:
		return VerdictHold
	}
	return VerdictNo
}

func houseRow(rc Recipe, r Row, m *Market, h HouseInfo, o Opts) HouseRow {
	hr := HouseRow{House: h.ID}
	ph := m.Products[rc.Item][h.ID]
	net := (1 - h.Cut) * float64(rc.Per)
	mult := h.DepositMult
	if mult <= 0 {
		mult = 1
	}
	// One post of a craft's output; the deposit has a 1s minimum per auction.
	hr.Deposit = max(minDeposit, int64(math.Round(math.Round(float64(m.Vendor[rc.Item])*o.DepositRate)*mult))*rc.Per)
	if r.CostOK {
		hr.BreakEven = ceil(float64(r.Cost) / net)
	}
	bop := rc.BoP || m.BoP[rc.Item]
	if ph == nil {
		hr.State = "no_data"
		if bop {
			hr.State = "bop"
		}
		return hr
	}
	hr.SoldLo, hr.SoldEst, hr.SoldHi, hr.Variants = ph.SoldLo, ph.SoldEst, ph.SoldHi, ph.Variants
	if len(ph.Listed) > 0 {
		hr.Floor = ph.Listed[0].P
	}

	buys := make([]report.Buy, len(ph.Sales))
	for i, s := range ph.Sales {
		buys[i] = report.Buy{Price: s.Price, N: s.N, Days: s.Days}
	}
	u := report.UsualPrice(buys)
	hr.Usual, hr.Samples, hr.Window, hr.Few = u.Price, int(u.N), u.Window, u.Few
	hr.Ask, hr.Dipped = report.AskPrice(hr.Floor, hr.Usual), report.Dipped(hr.Floor, hr.Usual)
	for _, l := range ph.Listed {
		if l.P <= hr.Usual {
			hr.UnitsAtOrBelow += l.Q
		}
	}

	var variants float64
	for _, v := range ph.Variants {
		variants += v
	}
	switch {
	case bop:
		hr.State = "bop"
	case m.Variable[rc.Item] || variants > ph.BlankLo:
		hr.State = "variable"
	case hr.Usual > 0:
		hr.State = "priced"
	case ph.Closures > 0:
		hr.State = "ambiguous"
	case ph.Seen:
		hr.State = "no_purchases"
	default:
		hr.State = "no_data"
	}
	if hr.State == "variable" || hr.State == "bop" { // no one price, or none at all
		hr.Ask, hr.Dipped = 0, false
	}
	if hr.State == "priced" && r.CostOK {
		hr.HasProfit = true
		hr.Profit = int64(math.Round(float64(hr.Ask)*net)) - r.Cost
		if hr.Dipped {
			hr.RecoverProfit = int64(math.Round(float64(hr.Usual)*net)) - r.Cost
		}
		hr.ProfitFailed = hr.Profit - hr.Deposit
		if r.Cost > 0 {
			hr.ROI = float64(hr.Profit) / float64(r.Cost)
		}
	}
	return hr
}

func ceil(x float64) int64 { return int64(math.Ceil(x - 1e-9)) }
