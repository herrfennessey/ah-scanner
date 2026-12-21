package report

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/rollup"
	"github.com/herrfennessey/ah-scanner/internal/store"
	"github.com/herrfennessey/ah-scanner/internal/tracker"
)

// Addon blocks are Berlin time-of-day blocks of addonBlockHours, as on the sell page.
const (
	addonBlockHours = 3
	addonBlocks     = 24 / addonBlockHours
)

// AddonStats is one item on one house over the last days, for the in-game addon. Blocks are
// Berlin 3 h blocks 0..7.
type AddonStats struct {
	Item, House    int64
	Variant        string               // the item's most-snapshotted variant on that house
	TypFloor       [addonBlocks]int64   // median lowest unit price per block (0 = no data)
	TypListed      [addonBlocks]int64   // median units listed per block
	SoldPerDay     [addonBlocks]float64 // certain + w·ambiguous units a day, per block
	SaleEvents     int                  // certain sales (partial buys and sold closures) in the window
	Commodity      bool                 // the item trades as a commodity on this house
	MedianSellSecs int64                // median time to sell of certain-sold auctions (0 = none)
	Floor, Listed  int64                // latest scan; 0 when none is listed now
	SellPrice      int64                // vendor price
	Plain          bool                 // never seen with a random suffix, on any house in the window
	Usual          Usual                // what buyers usually pay here (only for plain items)
	ScanAt         int64                // newest scan of its kind (gear or commodity) on this house
}

func addonBlock(t int64) int { return time.Unix(t, 0).In(rollup.Berlin).Hour() / addonBlockHours }

func addonDay(t int64) string { return time.Unix(t, 0).In(rollup.Berlin).Format("2006-01-02") }

// addonAcc collects one (item, variant) on one house before medians are taken.
type addonAcc struct {
	rows        int
	mins        [addonBlocks][]int64
	listed      [addonBlocks][]int64
	soldLo, amb [addonBlocks]int64
	events      int
	sellSecs    []int64
	buys        map[buyAt]int64 // purchases of the plain variant
	lastT       int64
	lastKind    string
	lastMin     int64
	lastListed  int64
}

// buyAt is a purchase's unit price and the window it falls in, as in Buy.
type buyAt struct {
	price int64
	days  int
}

// buy counts one purchase at t; those over 14 days old or after now don't count.
func (a *addonAcc) buy(now, t, price int64) {
	age := now - t
	if age < 0 || age >= 14*86400 || price <= 0 {
		return
	}
	days := 14
	switch {
	case age < 86400:
		days = 1
	case age < 7*86400:
		days = 7
	}
	if a.buys == nil {
		a.buys = map[buyAt]int64{}
	}
	a.buys[buyAt{price, days}]++
}

func (a *addonAcc) usual() Usual {
	buys := make([]Buy, 0, len(a.buys))
	for b, n := range a.buys {
		buys = append(buys, Buy{Price: b.price, N: n, Days: b.days})
	}
	return UsualPrice(buys)
}

// LoadAddonStats computes AddonStats for every item on the tradable, tracked houses in a few
// batched scans (no per-item queries: the per-item sell analysis is far too slow for thousands).
// closures keeps the closed auctions between calls (nil reads them all each time).
func LoadAddonStats(ctx context.Context, st *store.Store, houses []FlipHouse, days int, ambiguousWeight float64, now time.Time, closures *StatsCache) ([]AddonStats, error) {
	since := now.AddDate(0, 0, -days).Unix()
	sellPrice := map[int64]int64{}
	rows, err := st.DB.QueryContext(ctx, `SELECT id, COALESCE(sell_price,0) FROM item`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, sp int64
		if err := rows.Scan(&id, &sp); err != nil {
			rows.Close()
			return nil, err
		}
		sellPrice[id] = sp
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var out []AddonStats
	suffixed := map[int64]bool{}
	for _, h := range houses {
		if h.ViewOnly || !h.Tracked {
			continue
		}
		acc := map[Key]*addonAcc{}
		get := func(k Key) *addonAcc {
			a := acc[k]
			if a == nil {
				a = &addonAcc{}
				acc[k] = a
			}
			return a
		}
		latest := map[string]int64{}                // kind -> newest data time
		blockDays := [addonBlocks]map[string]bool{} // days each block was scanned
		for i := range blockDays {
			blockDays[i] = map[string]bool{}
		}
		srows, err := st.DB.QueryContext(ctx, `SELECT s.kind, COALESCE(NULLIF(s.last_modified,0), s.fetched_at)
			FROM snapshot s WHERE s.house_id=? AND s.fetched_at>=?`, h.ID, since)
		if err != nil {
			return nil, err
		}
		for srows.Next() {
			var kind string
			var t int64
			if err := srows.Scan(&kind, &t); err != nil {
				srows.Close()
				return nil, err
			}
			latest[kind] = max(latest[kind], t)
			blockDays[addonBlock(t)][addonDay(t)] = true
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return nil, err
		}

		cache := closures
		if cache == nil {
			cache = NewStatsCache()
		}
		err = cache.eachScan(ctx, st.DB, h.ID, since, func(kind string, t int64, k Key, min, listed int64) {
			a := get(k)
			a.rows++
			b := addonBlock(t)
			if min > 0 {
				a.mins[b] = append(a.mins[b], min)
			}
			a.listed[b] = append(a.listed[b], listed)
			if t >= a.lastT {
				a.lastT, a.lastKind, a.lastMin, a.lastListed = t, kind, min, listed
			}
		})
		if err != nil {
			return nil, err
		}

		// Partial buys (few) are read each time; closed auctions (many) through the cache.
		erows, err := st.DB.QueryContext(ctx, `SELECT item_id, variant, ts, outcome, units, COALESCE(unit_price,0) FROM sale_event WHERE house_id=? AND ts>=?`, h.ID, since)
		if err != nil {
			return nil, err
		}
		for erows.Next() {
			var k Key
			var t, units, price int64
			var outcome string
			if err := erows.Scan(&k.Item, &k.Variant, &t, &outcome, &units, &price); err != nil {
				erows.Close()
				return nil, err
			}
			if a := acc[k]; a != nil { // never snapshotted in the window: nothing to price it by
				b := addonBlock(t)
				switch {
				case tracker.Certain(outcome):
					a.soldLo[b] += units
					a.events++
					if outcome == tracker.Partial && k.Variant == "" && units > 0 {
						a.buy(now.Unix(), t, price)
					}
				case tracker.Ambiguous(outcome):
					a.amb[b] += units
				}
			}
		}
		erows.Close()
		if err := erows.Err(); err != nil {
			return nil, err
		}
		err = cache.each(ctx, st.DB, h.ID, since, func(k Key, t int64, r closureRec) {
			if a := acc[k]; a != nil {
				b := addonBlock(t)
				a.soldLo[b] += int64(r.soldLo)
				a.amb[b] += int64(r.amb)
				a.events += int(r.events)
			}
		}, func(k Key, s int64) {
			if a := acc[k]; a != nil {
				a.sellSecs = append(a.sellSecs, s)
			}
		}, func(k Key, t, price int64) {
			if a := acc[k]; a != nil {
				a.buy(now.Unix(), t, price)
			}
		})
		if err != nil {
			return nil, err
		}

		// One variant per item: the most-snapshotted.
		pick := map[int64]Key{}
		for k, a := range acc {
			if k.Variant != "" {
				suffixed[k.Item] = true
			}
			if p, ok := pick[k.Item]; !ok || a.rows > acc[p].rows || (a.rows == acc[p].rows && k.Variant < p.Variant) {
				pick[k.Item] = k
			}
		}
		for item, k := range pick {
			a := acc[k]
			s := AddonStats{Item: item, House: h.ID, Variant: k.Variant, SaleEvents: a.events, Commodity: a.lastKind == "commodity",
				Usual: a.usual(), ScanAt: latest[a.lastKind],
				MedianSellSecs: medianI(a.sellSecs), SellPrice: sellPrice[item]}
			for b := 0; b < addonBlocks; b++ {
				s.TypFloor[b] = medianI(a.mins[b])
				s.TypListed[b] = medianI(a.listed[b])
				if d := len(blockDays[b]); d > 0 {
					s.SoldPerDay[b] = (float64(a.soldLo[b]) + ambiguousWeight*float64(a.amb[b])) / float64(d)
				}
			}
			if a.lastT == latest[a.lastKind] {
				s.Floor, s.Listed = a.lastMin, a.lastListed
			}
			out = append(out, s)
		}
	}
	for i := range out {
		if out[i].Plain = !suffixed[out[i].Item]; !out[i].Plain {
			out[i].Usual = Usual{}
		}
	}
	return out, nil
}

// AddonVersion is the format of the addon's data file.
const AddonVersion = 2

// addonHours is how far ahead each schedule runs.
const addonHours = 48

const defaultTolerance = 0.03

// AddonParams tunes the sell/hold schedule.
type AddonParams struct {
	// Tolerance by house: a block is "sell" when its usual price is within this of the best block's
	// (1 = every hour sells). A house not listed uses defaultTolerance.
	Tolerance map[int64]float64
	MinEvents int     // sale events a house needs in the window to be advised on
	LowPrice  float64 // the current hour holds when the floor is under LowPrice × the block's usual...
	Surge     float64 // ...and more than Surge × the usual units are listed
	// BusyPerDay: the Tolerance applies only to commodities buying at least this many units a day
	// (the replay's 200th item sold ~115 a day on Blackwater, ~500 on Horde); others sell at any
	// hour with buyers.
	BusyPerDay float64
}

// DefaultAddonParams are the shipped settings.
func DefaultAddonParams() AddonParams {
	// From the replay in research/sellhold.py (Nov 21 – Dec 2, top 200 commodities a house): on
	// Horde, waiting for blocks within 3% of the best sold for 1.5–3% more per unit at about the
	// same sell-through; on Blackwater waiting made no difference, so it sells at any hour.
	return AddonParams{Tolerance: map[int64]float64{113: 0.03, 116: 1}, MinEvents: 10, LowPrice: 0.8, Surge: 1.5, BusyPerDay: 100}
}

// AddonHouse is what the addon needs for one item on one house.
type AddonHouse struct {
	Floor, Deposit int64  // copper per unit; Deposit for a 24 h listing
	Window         int64  // seconds a flip may be held before selling regardless
	Sched          string // addonHours chars, 'S' or 'H'; hour i starts at Start + i·3600
}

// AddonItem is one item: the house it sells best on and the advice per house.
type AddonItem struct {
	Best   int64
	Houses map[int64]AddonHouse
}

// AddonDealHouse is the deal limit for buying an item on one house (see DealLimit).
type AddonDealHouse struct {
	MaxBuy, Cap, SellAt, Net, SellHouse int64
	Near                                int64 // competing units near SellAt already taken off Cap
	Play                                string
}

// AddonDeal is an item's deal limits, by the house it is bought on.
type AddonDeal struct {
	Name string
	Buy  map[int64]AddonDealHouse
}

// AddonData is the whole file the addon reads.
type AddonData struct {
	Generated, Start int64
	Cut              map[int64]float64
	Items            map[int64]AddonItem
	// MinProfit is the least a suggested deal must make, in copper; Deals by item.
	MinProfit int64
	Deals     map[int64]AddonDeal
	// Ledges: limits for buying out units dumped under their usual price, by item, on LedgeHouse.
	LedgeHouse int64
	Ledges     map[int64]AddonLedge
	// Crafts: products worth crafting now, or only if the price recovers, by product item.
	Crafts map[int64]AddonCraft
	// Prices: what to list an item at, by item and house, also for items too thin for Items.
	Prices map[int64]map[int64]AddonPrice
}

// AddonPrice is what to list one unit at on a house (AskPrice) and why: the cheapest listing and
// what buyers usually pay, 0 when there is none. Few: only one or two purchases to go by. Vendor:
// what a vendor pays, set only when that beats selling at Ask after the cut.
type AddonPrice struct {
	Ask, Cheapest, Usual int64
	Few                  bool
	Vendor               int64
}

// addonFresh is how old a house's newest scan may be for its prices to go in the file: a stalled
// feed must not pass old prices off as current.
const addonFresh = 6 * 3600

// SellOn makes house the only one these items are priced and advised on.
func (d *AddonData) SellOn(house int64, items map[int64]bool) {
	for id := range items {
		if it, ok := d.Items[id]; ok {
			it.Best = house
			d.Items[id] = it
		}
		maps.DeleteFunc(d.Prices[id], func(h int64, _ AddonPrice) bool { return h != house })
		if len(d.Prices[id]) == 0 {
			delete(d.Prices, id)
		}
	}
}

// AddonCraft is a product's verdict for the addon (see profession.Signal): State now or hold
// (not "craft", which older addon code reads as cheap materials),
// Profit per craft at today's price and, on hold, Recover at the usual one.
type AddonCraft struct {
	State           string
	Profit, Recover int64
}

// addonMinProfit: Dave's floor for a deal worth showing, 1g.
const addonMinProfit = 10000

// addonWindow is how long a flip may be held: 12 h plus twice the median time a sold listing took,
// capped at 7 days; 72 h with no sales to go by.
func addonWindow(medianSellSecs int64) int64 {
	if medianSellSecs <= 0 {
		return 72 * 3600
	}
	return min(max(12*3600+2*medianSellSecs, 12*3600), 7*86400)
}

// PlanAddon turns the stats into per-item advice (pure: no DB).
func PlanAddon(stats []AddonStats, houses []FlipHouse, depositRate float64, p AddonParams, now time.Time) *AddonData {
	start := now.Truncate(time.Hour).Unix()
	d := &AddonData{Generated: now.Unix(), Start: start, Cut: map[int64]float64{}, Items: map[int64]AddonItem{},
		Prices: map[int64]map[int64]AddonPrice{}}
	byID := map[int64]FlipHouse{}
	for _, h := range houses {
		if h.ViewOnly || !h.Tracked {
			continue
		}
		byID[h.ID] = h
		d.Cut[h.ID] = h.Cut
	}
	bestNet := map[int64]float64{}
	for _, s := range stats {
		h, ok := byID[s.House]
		if !ok {
			continue
		}
		if ask := AskPrice(s.Floor, s.Usual.Price); ask > 0 && s.Plain && now.Unix()-s.ScanAt <= addonFresh {
			if d.Prices[s.Item] == nil {
				d.Prices[s.Item] = map[int64]AddonPrice{}
			}
			ap := AddonPrice{Ask: ask, Cheapest: s.Floor, Usual: s.Usual.Price, Few: s.Usual.Few}
			if float64(ask)*(1-h.Cut) < float64(s.SellPrice) {
				ap.Vendor = s.SellPrice
			}
			d.Prices[s.Item][s.House] = ap
		}
		if s.SaleEvents < p.MinEvents {
			continue
		}
		var maxTyp int64
		for _, v := range s.TypFloor {
			maxTyp = max(maxTyp, v)
		}
		if maxTyp == 0 {
			continue
		}
		mult := h.DepositMult
		if mult == 0 {
			mult = 1
		}
		dep := int64(math.Round(3 * float64(s.SellPrice) * depositRate * mult))
		tol, ok := p.Tolerance[s.House]
		if !ok {
			tol = defaultTolerance
		}
		var perDay float64
		for _, v := range s.SoldPerDay {
			perDay += v
		}
		if !s.Commodity || perDay < p.BusyPerDay {
			tol = 1 // the tolerance was only scored on busy commodities: elsewhere any hour with buyers
		}
		sched := make([]byte, addonHours)
		for i := range sched {
			b := addonBlock(start + int64(i)*3600)
			sched[i] = 'H'
			if s.TypFloor[b] > 0 && s.SoldPerDay[b] > 0 && float64(s.TypFloor[b]) >= (1-tol)*float64(maxTyp) {
				sched[i] = 'S'
			}
		}
		if b := addonBlock(start); s.Floor > 0 && s.TypFloor[b] > 0 && s.TypListed[b] > 0 &&
			float64(s.Floor) < p.LowPrice*float64(s.TypFloor[b]) && float64(s.Listed) > p.Surge*float64(s.TypListed[b]) {
			sched[0] = 'H'
		}
		it, ok := d.Items[s.Item]
		if !ok {
			it = AddonItem{Houses: map[int64]AddonHouse{}}
		}
		it.Houses[s.House] = AddonHouse{Floor: s.Floor, Deposit: dep, Window: addonWindow(s.MedianSellSecs), Sched: string(sched)}
		net := float64(maxTyp)*(1-h.Cut) - float64(dep)
		if prev, seen := bestNet[s.Item]; !seen || net > prev || (net == prev && s.House == 113) {
			it.Best, bestNet[s.Item] = s.House, net
		}
		d.Items[s.Item] = it
	}
	return d
}

// Lua renders the data as the addon's Data.lua (items sorted by id, so the output is stable).
func (d *AddonData) Lua() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "AHC_DATA = {\nv=%d,\ngenerated=%d,\nstart=%d,\ncut={", AddonVersion, d.Generated, d.Start)
	hs := slices.Sorted(maps.Keys(d.Cut))
	for i, h := range hs {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "[%d]=%s", h, strconv.FormatFloat(d.Cut[h], 'f', -1, 64))
	}
	b.WriteString("},\nitems={\n")
	for _, id := range slices.Sorted(maps.Keys(d.Items)) {
		it := d.Items[id]
		fmt.Fprintf(&b, "[%d]={best=%d,h={", id, it.Best)
		for i, h := range slices.Sorted(maps.Keys(it.Houses)) {
			x := it.Houses[h]
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "[%d]={f=%d,d=%d,w=%d,s=%s}", h, x.Floor, x.Deposit, x.Window, luaQuote(x.Sched))
		}
		b.WriteString("}},\n")
	}
	b.WriteString("},\ncrafts={\n")
	for _, id := range slices.Sorted(maps.Keys(d.Crafts)) {
		c := d.Crafts[id]
		fmt.Fprintf(&b, "[%d]={st=%s,n=%d", id, luaQuote(c.State), c.Profit)
		if c.Recover != 0 {
			fmt.Fprintf(&b, ",r=%d", c.Recover)
		}
		b.WriteString("},\n")
	}
	b.WriteString("},\nprices={\n")
	for _, id := range slices.Sorted(maps.Keys(d.Prices)) {
		fmt.Fprintf(&b, "[%d]={", id)
		for i, h := range slices.Sorted(maps.Keys(d.Prices[id])) {
			x := d.Prices[id][h]
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "[%d]={p=%d", h, x.Ask)
			if x.Cheapest > 0 {
				fmt.Fprintf(&b, ",c=%d", x.Cheapest)
			}
			if x.Usual > 0 {
				fmt.Fprintf(&b, ",u=%d", x.Usual)
			}
			if x.Few {
				b.WriteString(",f=1")
			}
			if x.Vendor > 0 {
				fmt.Fprintf(&b, ",v=%d", x.Vendor)
			}
			b.WriteByte('}')
		}
		b.WriteString("},\n")
	}
	fmt.Fprintf(&b, "},\nminprofit=%d,\ndeals={\n", d.MinProfit)
	for _, id := range slices.Sorted(maps.Keys(d.Deals)) {
		dl := d.Deals[id]
		fmt.Fprintf(&b, "[%d]={nm=%s,b={", id, luaQuote(dl.Name))
		for i, h := range slices.Sorted(maps.Keys(dl.Buy)) {
			x := dl.Buy[h]
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "[%d]={u=%d,n=%d,s=%d,h=%d,e=%d,c=%d,p=%s}", h, x.MaxBuy, x.Cap, x.SellAt, x.SellHouse, x.Net, x.Near, luaQuote(x.Play))
		}
		b.WriteString("}},\n")
	}
	b.WriteString("},\n")
	if d.LedgeHouse != 0 {
		fmt.Fprintf(&b, "ledgerule={house=%d,profit=%d,cost=%d,roi=%g,gap=%g,band=%g,clear=%d},\nledges={\n",
			d.LedgeHouse, resetMinProfit, resetMaxCost, resetMinROI, resetMinGap, resetShelfBand, resetClearH)
		for _, id := range slices.Sorted(maps.Keys(d.Ledges)) {
			l := d.Ledges[id]
			fmt.Fprintf(&b, "[%d]={nm=%s,t=%d,n=%d,d=%s,v={", id, luaQuote(l.Name), l.MaxShelf, l.MaxUnits, strconv.FormatFloat(l.Deposit, 'f', -1, 64))
			for i, p := range l.Paid {
				if i > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "%d,%d", p.Upto, p.Units)
			}
			b.WriteString("}},\n")
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	return b.Bytes()
}

// luaQuote quotes s as a Lua 5.1 string literal (WoW's Lua). Go's %q is not one: its \x and \u
// escapes mean something else in Lua 5.1. Bytes other than controls, quotes and backslashes go
// through as they are, so UTF-8 names stay readable.
func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03d", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// addonDays is how much history the addon's advice is built from.
const addonDays = 14

// BuildAddonData computes the addon file's data from the database as of now.
// deals: the deal inputs (BuildDealInputs) when the caller already has them, else nil to build them.
// closures: kept between calls by the collector (nil reads them all).
func BuildAddonData(ctx context.Context, st *store.Store, houses []FlipHouse, depositRate, ambiguousWeight float64, now time.Time, deals *FlipInputs, closures *StatsCache) (*AddonData, error) {
	stats, err := LoadAddonStats(ctx, st, houses, addonDays, ambiguousWeight, now, closures)
	if err != nil {
		return nil, err
	}
	d := PlanAddon(stats, houses, depositRate, DefaultAddonParams(), now)
	in := deals
	if in == nil {
		if in, err = BuildDealInputs(ctx, st, houses, depositRate, now); err != nil {
			return nil, err
		}
	}
	d.MinProfit = addonMinProfit
	d.Deals = map[int64]AddonDeal{}
	for _, l := range PlanDeals(in, FlipOptions{Style: StyleCasual, MinProfit: addonMinProfit}) {
		dl := d.Deals[l.Item]
		if dl.Buy == nil {
			dl = AddonDeal{Name: l.Name, Buy: map[int64]AddonDealHouse{}}
		}
		dl.Buy[l.BuyHouse] = AddonDealHouse{MaxBuy: l.MaxBuy, Cap: l.Cap, SellAt: l.SellAt, Net: l.Net, SellHouse: l.SellHouse, Near: l.Near, Play: string(l.Play)}
		d.Deals[l.Item] = dl
	}
	for _, h := range houses {
		if h.Faction != "horde" || h.ViewOnly || !h.Tracked { // the only house the rule was replayed on
			continue
		}
		d.LedgeHouse = h.ID
		if d.Ledges, err = LedgeLimits(ctx, st, in, h, now); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// RebuildAddonCache recomputes the addon file on a copy of the database (serve -rebuild), as of
// its newest scan, with the houses from the flip cache.
func RebuildAddonCache(ctx context.Context, st *store.Store, depositRate, ambiguousWeight float64) (*AddonData, error) {
	houses, err := CachedHouses(ctx, st)
	if err != nil {
		return nil, err
	}
	var last sql.NullInt64
	if err := st.DB.QueryRowContext(ctx, `SELECT MAX(fetched_at) FROM snapshot`).Scan(&last); err != nil {
		return nil, err
	}
	if !last.Valid {
		return nil, fmt.Errorf("no snapshots")
	}
	d, err := BuildAddonData(ctx, st, houses, depositRate, ambiguousWeight, time.Unix(last.Int64, 0), nil, nil)
	if err != nil {
		return nil, err
	}
	return d, st.SaveAddonCache(ctx, d.Generated, d.Lua())
}
