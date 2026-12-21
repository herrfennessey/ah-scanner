package profession

// Craft timing: is buying every material for a batch cheap right now? A batch is always bought
// whole at one scan (partial materials are dead weight), and judged against its own cost over
// the past few days. The rule and its evidence: research/crafttime.py and the craft timing design.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/store"
	"github.com/herrfennessey/ah-scanner/internal/supply"
)

// CraftVersion is the batch costing's version: bump it when BatchCost or CraftPoint price batches
// differently, so the collector rebuilds the history instead of judging new costs against old.
const CraftVersion = 4

const (
	// craftWindow is how far back a batch's cost is compared: markets move fast and often fall, so
	// a week lags (the replay: 4.7% saved with 3 days, 3.5% with 7).
	craftWindow = 3 * 86400
	// craftMinHistory is the least buyable history, oldest to newest point, before saying anything.
	craftMinHistory = 86400
)

// BatchCost is what buying every material for crafts crafts of r costs at one scan, through
// books (cheapest first), and whether the listings cover it all. Each listing is used once across
// the whole craft tree. A material that is itself a catalogued product (byItem) is bought, crafted,
// or partly both at the same scan, whichever makes the whole batch cheapest: every combination is
// tried, so crafting one material never uses up listings another needs when buying it would cover
// the batch. One that can be neither bought nor crafted makes the batch unbuyable. books is not changed.
func BatchCost(books map[int64][]supply.Level, r Recipe, crafts int64, byItem map[int64]Recipe) (int64, bool) {
	b := batchBook{lv: books} // options only ever take from a clone
	var best int64
	found := false
	for _, c := range b.reagents(r.Reagents, crafts, byItem, map[int64]bool{r.Item: true}) {
		if !found || c.cost < best {
			best, found = c.cost, true
		}
	}
	return best, found
}

// batchBook is the books as a batch uses them up. take replaces an item's levels instead of
// changing them, so a clone shares every level slice it hasn't taken from.
type batchBook struct {
	lv map[int64][]supply.Level
}

func (b batchBook) clone() batchBook {
	c := batchBook{lv: make(map[int64][]supply.Level, len(b.lv))}
	for k, v := range b.lv {
		c.lv[k] = v
	}
	return c
}

// take buys units of item, cheapest first; false (and nothing taken) when the listings run out.
func (b batchBook) take(item, units int64) (int64, bool) {
	if units <= 0 {
		return 0, true
	}
	lv := b.lv[item]
	var cost int64
	left := units
	n := 0
	for _, l := range lv {
		k := min(l.Q, left)
		cost += k * l.P
		left -= k
		n++
		if left == 0 {
			break
		}
	}
	if left > 0 {
		return 0, false
	}
	rest := append([]supply.Level(nil), lv[n-1:]...)
	used := units
	for _, l := range lv[:n-1] {
		used -= l.Q
	}
	rest[0].Q -= used
	if rest[0].Q == 0 {
		rest = rest[1:]
	}
	b.lv[item] = rest
	return cost, true
}

// choice is one way to get materials: what it costs and the books it leaves.
type choice struct {
	cost int64
	b    batchBook
}

// options lists the ways to get units of item from b: buying them all, and (never for an item
// already being crafted further up, path) mixing buying and crafting the cheapest way (mix).
func (b batchBook) options(item, units int64, byItem map[int64]Recipe, path map[int64]bool) []choice {
	var out []choice
	c := b.clone()
	if cost, ok := c.take(item, units); ok {
		out = append(out, choice{cost, c})
	}
	if _, ok := byItem[item]; ok && !path[item] {
		m := b.clone()
		if cost, ok := m.mix(item, units, byItem, path); ok {
			out = append(out, choice{cost, m})
		}
	}
	return out
}

// mix gets units of item from b one craft's worth at a time: either buys the fewest listed units
// that save one craft (a craft makes Per, so with 10 needed at 2 per craft, buying 1 saves none and
// buying 2 saves one), or crafts once (its materials got the same way), whichever is cheaper.
// Listings and a craft's materials only get dearer as they are used, so each step takes the
// cheaper source, and a batch neither source covers alone can be covered by both. Items on path
// are only bought. On false, b is part used: callers mix on a clone.
func (b *batchBook) mix(item, units int64, byItem map[int64]Recipe, path map[int64]bool) (int64, bool) {
	r, ok := byItem[item]
	if !ok || path[item] {
		return b.take(item, units)
	}
	p := map[int64]bool{item: true}
	for k := range path {
		p[k] = true
	}
	per := max(r.Per, 1)
	var total int64
	for left := units; left > 0; {
		cb := b.clone()
		cc, cok := int64(0), true
		for _, x := range r.Reagents {
			c, ok := cb.mix(x.Item, x.Qty, byItem, p)
			if !ok {
				cok = false
				break
			}
			cc += c
		}
		if !cok {
			// No craft left: the rest must be bought.
			c, ok := b.take(item, left)
			return total + c, ok
		}
		k := (left-1)%per + 1 // units whose purchase saves one craft
		bb := b.clone()
		if bc, ok := bb.take(item, k); ok && bc <= cc {
			*b = bb
			total, left = total+bc, left-k
			// Crafting costs the same until a craft happens, so each further group of per units
			// listed at a price where per of them cost no more than cc saves a craft too: buy them
			// all at once instead of one step each.
			if lv := b.lv[item]; len(lv) > 0 && lv[0].P*per <= cc {
				if m := min(lv[0].Q, left) / per * per; m > 0 {
					c, _ := b.take(item, m) // m is listed
					total, left = total+c, left-m
				}
			}
			continue
		}
		*b = cb
		total, left = total+cc, left-per
	}
	return total, true
}

// reagents lists every way to get all of xs for crafts crafts from b.
func (b batchBook) reagents(xs []Reagent, crafts int64, byItem map[int64]Recipe, path map[int64]bool) []choice {
	if len(xs) == 0 {
		return []choice{{0, b}}
	}
	var out []choice
	for _, o := range b.options(xs[0].Item, xs[0].Qty*crafts, byItem, path) {
		for _, rest := range o.b.reagents(xs[1:], crafts, byItem, path) {
			out = append(out, choice{o.cost + rest.cost, rest.b})
		}
	}
	return out
}

// Point is a batch's cost at one scan; Cost -1 means the listings couldn't cover it.
type Point struct {
	TS   int64
	Cost int64
}

// Timing says whether now is a good time to buy a batch's materials.
type Timing struct {
	// State: craft (at or under the median), wait (over it), noprofit (cheap, but under the target
	// profit: set by ApplyTiming), short (not buyable now), new (under a day of history).
	State  string  `json:"state"`
	Crafts int64   `json:"crafts"`
	Cost   int64   `json:"cost"`   // the batch now
	Median int64   `json:"median"` // over the past 3 days
	Pct    float64 `json:"pct"`    // (Cost - Median) / Median
	Since  int64   `json:"since"`  // oldest point the median used
	At     int64   `json:"at"`     // the scan it judges (the newest point)
}

// TimeCraft judges the newest point of hist (ascending by time) against the median of the buyable
// points in the craftWindow before it. An even count takes the lower middle: it leans to "wait".
func TimeCraft(hist []Point, crafts int64) Timing {
	g := Timing{State: "new", Crafts: crafts}
	if len(hist) == 0 {
		return g
	}
	now := hist[len(hist)-1]
	g.Cost, g.At = now.Cost, now.TS
	var w []int64
	var first, last int64
	for _, p := range hist[:len(hist)-1] {
		if p.TS < now.TS-craftWindow || p.TS >= now.TS || p.Cost < 0 {
			continue
		}
		if len(w) == 0 {
			first = p.TS
		}
		last = p.TS
		w = append(w, p.Cost)
	}
	if len(w) > 0 {
		sort.Slice(w, func(i, j int) bool { return w[i] < w[j] })
		g.Median, g.Since = w[(len(w)-1)/2], first
		if g.Median > 0 && now.Cost >= 0 {
			g.Pct = float64(now.Cost-g.Median) / float64(g.Median)
		}
	}
	switch {
	case now.Cost < 0:
		g.State, g.Cost, g.Pct = "short", 0, math.NaN()
	case len(w) == 0 || last-first < craftMinHistory:
		g.State = "new"
	case now.Cost <= g.Median:
		g.State = "craft"
	default:
		g.State = "wait"
	}
	if math.IsNaN(g.Pct) {
		g.Pct = 0
	}
	return g
}

// Timings judges every product in points (craft_history rows, oldest first) at the newest one.
// crafts gives a product's batch size from its profession key.
func Timings(points []store.CraftPoint, crafts func(prof string) int64) (map[int64]Timing, error) {
	hist := map[int64][]Point{}
	for _, p := range points {
		var m map[string]int64
		if err := json.Unmarshal(p.Data, &m); err != nil {
			return nil, fmt.Errorf("craft point %d: %w", p.TS, err)
		}
		for k, c := range m {
			id, err := strconv.ParseInt(k, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("craft point %d: item %q", p.TS, k)
			}
			hist[id] = append(hist[id], Point{TS: p.TS, Cost: c})
		}
	}
	out := map[int64]Timing{}
	if len(points) == 0 {
		return out, nil
	}
	newest := points[len(points)-1].TS
	for _, prof := range All() {
		n := crafts(prof.Key)
		for _, r := range prof.Recipes {
			h := hist[r.Item]
			if len(h) == 0 || h[len(h)-1].TS != newest {
				continue // not priced at the newest scan (BoP, or new to the catalogue)
			}
			if _, done := out[r.Item]; !done {
				out[r.Item] = TimeCraft(h, n)
			}
		}
	}
	return out, nil
}

// CraftPoint prices every timed recipe's batch in one scan's books, as craft_history stores it:
// {product id: copper, -1 = not buyable}. BoP products are left out (they can't be sold).
func CraftPoint(books map[int64][]supply.Level, crafts func(prof string) int64) ([]byte, error) {
	byItem := map[int64]Recipe{}
	for _, p := range All() {
		for _, r := range p.Recipes {
			if _, ok := byItem[r.Item]; !ok {
				byItem[r.Item] = r
			}
		}
	}
	out := map[string]int64{}
	for _, p := range All() {
		n := crafts(p.Key)
		for _, r := range p.Recipes {
			k := strconv.FormatInt(r.Item, 10)
			if _, done := out[k]; done || r.BoP {
				continue
			}
			c, ok := BatchCost(books, r, n, byItem)
			if !ok {
				c = -1
			}
			out[k] = c
		}
	}
	return json.Marshal(out)
}

// Reagents is every material of every catalogued recipe.
func Reagents() map[int64]bool {
	out := map[int64]bool{}
	for _, p := range All() {
		for _, r := range p.Recipes {
			for _, x := range r.Reagents {
				out[x.Item] = true
			}
		}
	}
	return out
}

// Products is every catalogued product that can be sold (not bind on pickup).
func Products() map[int64]bool {
	out := map[int64]bool{}
	for _, p := range All() {
		for _, r := range p.Recipes {
			if !r.BoP {
				out[r.Item] = true
			}
		}
	}
	return out
}

// ApplyTiming attaches each recipe's craft signal to its row. A cheap batch ("craft") must also
// clear o.Target per craft at its batch cost (cost ÷ crafts) on its best house, priced at what
// buyers paid there; otherwise, or with no buyers' price to go by, it is "noprofit".
func ApplyTiming(rows []Row, t map[int64]Timing, o Opts) {
	cut := map[int64]float64{}
	for _, h := range o.Houses {
		cut[h.ID] = h.Cut
	}
	for i := range rows {
		g, ok := t[rows[i].Item]
		if !ok {
			continue
		}
		if g.State == "craft" {
			best, priced := 0.0, false
			for _, h := range rows[i].Houses {
				// A buyers' price is enough: the batch cost already priced every material, crafting
				// the ones not listed, so the row's own CostOK (direct materials only) doesn't apply.
				if h.State != "priced" || h.List <= 0 {
					continue
				}
				p := float64(h.List)*(1-cut[h.House])*float64(max(rows[i].Per, 1)) - float64(g.Cost)/float64(max(g.Crafts, 1))
				if !priced || p > best {
					best, priced = p, true
				}
			}
			if !priced || best < float64(o.Target) {
				g.State = "noprofit"
			}
		}
		rows[i].Timing = &g
	}
}

// DefaultTarget is the profit per craft a recipe is priced for unless asked otherwise: 50 silver,
// the Professions page's default and the addon's bar for "craft now".
const DefaultTarget = 5000

// Qualify applies ApplyTiming's profit check to the whole craft signal at DefaultTarget, loading
// the market of each profession with a cheap batch as of now. houses: the materials house first,
// then the other houses a craft may sell on. t is left unchanged.
func Qualify(ctx context.Context, db *sql.DB, mats int64, houses []HouseInfo, now time.Time, depositRate float64, t map[int64]Timing) (map[int64]Timing, error) {
	out := make(map[int64]Timing, len(t))
	for id, g := range t {
		out[id] = g
	}
	for _, p := range All() {
		cheap := false
		for _, r := range p.Recipes {
			cheap = cheap || t[r.Item].State == "craft"
		}
		if !cheap {
			continue
		}
		m, hs, err := Load(ctx, db, p, mats, houses, now)
		if err != nil {
			return nil, fmt.Errorf("%s market: %w", p.Key, err)
		}
		rows := Rows(p, m, Opts{Houses: hs, DepositRate: depositRate, Target: DefaultTarget})
		ApplyTiming(rows, t, Opts{Houses: hs, DepositRate: depositRate, Target: DefaultTarget})
		for _, r := range rows {
			if r.Timing != nil {
				out[r.Item] = *r.Timing
			}
		}
	}
	return out, nil
}
