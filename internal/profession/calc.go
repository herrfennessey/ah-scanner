package profession

import (
	"math"
	"sort"

	"github.com/herrfennessey/ah-scanner/internal/supply"
)

// Sale is N tracker-classified purchases of a product at one unit price, in the last 24 hours
// (Recent) or earlier in the window.
type Sale struct {
	Price  int64 // per unit
	Units  int64 // units bought across the N purchases
	N      int64
	Recent bool
}

// ProductHouse is what one house shows about a product: purchases and open listings of the plain
// item (no random suffix), and volume per day over the window across every variant.
type ProductHouse struct {
	Sales                   []Sale             // last 7 days, plain variant
	Listed                  []supply.Level     // open listings, plain variant, cheapest first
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
	AsOf        int64   `json:"as_of"`   // newest scan
	Days        int     `json:"days"`    // days the volume averages over
	Partial     bool    `json:"partial"` // only today's partial day was available
}

// Market is everything Rows needs, loaded by Load.
type Market struct {
	Now      int64
	Mats     map[int64][]supply.Level          // Horde order book per reagent, cheapest first
	Products map[int64]map[int64]*ProductHouse // product item → house id → market
	Vendor   map[int64]int64                   // vendor sell price per unit
	BoP      map[int64]bool                    // binds on pickup, from the item's API tooltip
	Variable map[int64]bool                    // ever seen under more than one variant, or only a suffixed one
	Names    map[int64]string
	Info     map[int64]supply.ItemInfo // name, icon and quality for the page
}

// Opts sets the houses and the money rules.
type Opts struct {
	Houses      []HouseInfo
	DepositRate float64 // faction-house deposit for an 8-hour post, share of vendor price
	Target      int64   // profit per craft to price a listing for, copper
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
// HasProfit, and break-even and target prices only when the materials can be bought.
type HouseRow struct {
	House   int64  `json:"house"`
	State   string `json:"state"` // priced, thin, variable, bop, ambiguous, no_purchases, no_data
	List    int64  `json:"list"`  // median purchase price per unit
	Samples int    `json:"samples"`
	Window  string `json:"window"` // 24h or 7d

	Floor          int64 `json:"floor"`             // cheapest open listing
	UnitsAtOrBelow int64 `json:"units_at_or_below"` // units listed at or below List

	HasProfit    bool    `json:"has_profit"`
	Profit       int64   `json:"profit"`        // per craft if it sells on the first post
	ProfitFailed int64   `json:"profit_failed"` // after one post that doesn't sell
	ROI          float64 `json:"roi"`           // Profit / material cost
	Deposit      int64   `json:"deposit"`       // one 8-hour post of a craft's output

	BreakEven       int64 `json:"break_even"`   // list price per unit for no profit
	TargetPrice     int64 `json:"target_price"` // list price per unit for Opts.Target profit
	SoldAtTarget7d  int64 `json:"sold_at_target_7d"`
	SoldAtTarget24h int64 `json:"sold_at_target_24h"`
	ListedAtTarget  int64 `json:"listed_at_target"` // units listed at or below TargetPrice

	SoldLo   float64            `json:"sold_lo"`
	SoldEst  float64            `json:"sold_est"`
	SoldHi   float64            `json:"sold_hi"`
	Variants map[string]float64 `json:"variants,omitempty"`
}

// Row is one recipe, priced.
type Row struct {
	Recipe
	Green  int        `json:"green"`
	Cost   int64      `json:"cost"`
	CostOK bool       `json:"cost_ok"`
	Mats   []MatLine  `json:"mats"`
	Vendor int64      `json:"vendor"` // product vendor sell price per unit
	Houses []HouseRow `json:"houses"`
	Timing *Timing    `json:"timing,omitempty"` // is now a cheap moment to buy a batch's materials
}

const minSales = 3

// minDeposit is the smallest deposit an auction costs (1s), as report.minDeposit.
const minDeposit = 100

// Rows prices every recipe of p on each house in o.
func Rows(p Profession, m *Market, o Opts) []Row {
	out := make([]Row, 0, len(p.Recipes))
	for _, rc := range p.Recipes {
		r := Row{Recipe: rc, Green: rc.Green(), CostOK: true, Vendor: m.Vendor[rc.Item]}
		for _, x := range rc.Reagents {
			c, ok := supply.BuyCost(m.Mats[x.Item], x.Qty)
			r.Mats = append(r.Mats, MatLine{Item: x.Item, Name: m.Names[x.Item], Qty: x.Qty, Cost: c, OK: ok})
			r.Cost += c
			r.CostOK = r.CostOK && ok
		}
		for _, h := range o.Houses {
			r.Houses = append(r.Houses, houseRow(rc, r, m, h, o))
		}
		out = append(out, r)
	}
	return out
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
		hr.TargetPrice = ceil((float64(r.Cost) + float64(o.Target)) / net) // in float: no int64 overflow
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

	var day, week []Sale
	var nDay, nWeek int64
	for _, s := range ph.Sales {
		week, nWeek = append(week, s), nWeek+s.N
		if s.Recent {
			day, nDay = append(day, s), nDay+s.N
		}
		if hr.TargetPrice > 0 && s.Price >= hr.TargetPrice {
			hr.SoldAtTarget7d += s.Units
			if s.Recent {
				hr.SoldAtTarget24h += s.Units
			}
		}
	}
	switch {
	case nDay >= minSales:
		hr.List, hr.Samples, hr.Window = median(day, nDay), int(nDay), "24h"
	case nWeek >= minSales:
		hr.List, hr.Samples, hr.Window = median(week, nWeek), int(nWeek), "7d"
	}
	for _, l := range ph.Listed {
		if hr.List > 0 && l.P <= hr.List {
			hr.UnitsAtOrBelow += l.Q
		}
		if hr.TargetPrice > 0 && l.P <= hr.TargetPrice {
			hr.ListedAtTarget += l.Q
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
	case hr.List > 0:
		hr.State = "priced"
	case len(ph.Sales) > 0:
		hr.State = "thin"
	case ph.Closures > 0:
		hr.State = "ambiguous"
	case ph.Seen:
		hr.State = "no_purchases"
	default:
		hr.State = "no_data"
	}
	if hr.State == "priced" && r.CostOK {
		hr.HasProfit = true
		hr.Profit = int64(math.Round(float64(hr.List)*net)) - r.Cost
		hr.ProfitFailed = hr.Profit - hr.Deposit
		if r.Cost > 0 {
			hr.ROI = float64(hr.Profit) / float64(r.Cost)
		}
	}
	return hr
}

// median is the middle price of n purchases, the upper one of an even count, as the item book's
// recent price: each purchase counts once, whatever its size.
func median(sales []Sale, n int64) int64 {
	s := append([]Sale(nil), sales...)
	sort.Slice(s, func(i, j int) bool { return s[i].Price < s[j].Price })
	var c int64
	for _, x := range s {
		if c += x.N; c > n/2 {
			return x.Price
		}
	}
	return 0
}

func ceil(x float64) int64 { return int64(math.Ceil(x - 1e-9)) }
