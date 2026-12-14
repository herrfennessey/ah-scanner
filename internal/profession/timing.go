package profession

// Craft timing: is buying every material for a batch cheap right now? A batch is always bought
// whole at one scan (partial materials are dead weight), and judged against its own cost over
// the past few days. The rule and its evidence: research/crafttime.py and the craft timing design.

import (
	"math"
	"sort"

	"github.com/herrfennessey/ah-scanner/internal/supply"
)

const (
	// craftWindow is how far back a batch's cost is compared: markets move fast and often fall, so
	// a week lags (the replay: 4.7% saved with 3 days, 3.5% with 7).
	craftWindow = 3 * 86400
	// craftMinHistory is the least buyable history, oldest to newest point, before saying anything.
	craftMinHistory = 86400
)

// BatchCost is what buying every material for crafts crafts of r costs at one scan, through
// books (cheapest first), and whether the listings cover it all. Each listing is used once across
// the whole craft tree. A material that is itself a catalogued product (byItem) costs the cheaper of
// buying its whole quantity or crafting it at the same scan; one that can be neither bought nor
// crafted makes the batch unbuyable. books is not changed.
func BatchCost(books map[int64][]supply.Level, r Recipe, crafts int64, byItem map[int64]Recipe) (int64, bool) {
	b := batchBook{lv: books} // need() only ever takes from a clone
	return b.craft(r, crafts, byItem, map[int64]bool{r.Item: true})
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

func (b *batchBook) need(item, units int64, byItem map[int64]Recipe, path map[int64]bool) (int64, bool) {
	var best int64
	var bestBook batchBook
	found := false
	c1 := b.clone()
	if c, ok := c1.take(item, units); ok {
		best, bestBook, found = c, c1, true
	}
	if r, ok := byItem[item]; ok && !path[item] {
		per := max(r.Per, 1)
		c2 := b.clone()
		p := map[int64]bool{item: true}
		for k := range path {
			p[k] = true
		}
		if c, ok := c2.craft(r, (units+per-1)/per, byItem, p); ok && (!found || c < best) {
			best, bestBook, found = c, c2, true
		}
	}
	if found {
		*b = bestBook
	}
	return best, found
}

func (b *batchBook) craft(r Recipe, crafts int64, byItem map[int64]Recipe, path map[int64]bool) (int64, bool) {
	var total int64
	for _, x := range r.Reagents {
		c, ok := b.need(x.Item, x.Qty*crafts, byItem, path)
		if !ok {
			return 0, false
		}
		total += c
	}
	return total, true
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
}

// TimeCraft judges the newest point of hist (ascending by time) against the median of the buyable
// points in the craftWindow before it. An even count takes the lower middle: it leans to "wait".
func TimeCraft(hist []Point, crafts int64) Timing {
	g := Timing{State: "new", Crafts: crafts}
	if len(hist) == 0 {
		return g
	}
	now := hist[len(hist)-1]
	g.Cost = now.Cost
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
