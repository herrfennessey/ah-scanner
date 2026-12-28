// Package buylist tracks sets the player buys piece by piece (a Darkmoon deck's cards, a craft's
// materials) and says which pieces are cheap enough to buy now. The Tracker page and the
// collector's push alerts both judge with Price.
package buylist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/orderbook"
)

const (
	// DefaultHours is how far back an item's usual price looks. Replayed on the Beasts cards
	// (Nov 30 - Dec 25), buying each at its 24-hour median beat buying the set at once by 10-19g, and
	// a 7-day median fell behind once a Darkmoon Faire pushed prices up.
	DefaultHours = 24
	chartDays    = 7
	staleBehind  = 2 * 3600 // a house this many seconds behind the other has a stalled feed
	minPoints    = 6        // fewer scans than this say nothing about a usual price
	maxItems     = 60
	maxUnits     = 100_000
	maxPaid      = 1_000_000_000_000
)

// Item is one thing on a list.
type Item struct {
	Item int64 `json:"item"`
	Need int64 `json:"need"`
	Have int64 `json:"have"`
	Paid int64 `json:"paid"` // copper spent on the ones you have, 0 = not recorded
}

// List is one set being collected.
type List struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Finished int64  `json:"finished"` // the item it makes, 0 = none
	Makes    int64  `json:"makes"`    // how many of Finished the items make, 0 = one
	Hours    int    `json:"hours"`    // window of the usual price
	Quiet    bool   `json:"quiet"`    // no push alerts
	Items    []Item `json:"items"`
}

// ErrInvalid wraps every complaint about a list's contents.
var ErrInvalid = errors.New("invalid list")

func (l *List) check() error {
	l.Name = strings.TrimSpace(l.Name)
	if l.Hours == 0 {
		l.Hours = DefaultHours
	}
	switch {
	case l.Name == "" || len(l.Name) > 100:
		return fmt.Errorf("%w: it needs a name of up to 100 characters", ErrInvalid)
	case l.Hours != 24 && l.Hours != 72 && l.Hours != 168:
		return fmt.Errorf("%w: hours must be 24, 72 or 168", ErrInvalid)
	case len(l.Items) > maxItems:
		return fmt.Errorf("%w: at most %d items", ErrInvalid, maxItems)
	}
	seen := map[int64]bool{}
	for _, it := range l.Items {
		if it.Item <= 0 || seen[it.Item] || it.Need < 1 || it.Need > maxUnits || it.Have < 0 || it.Have > maxUnits || it.Paid < 0 || it.Paid > maxPaid {
			return fmt.Errorf("%w: item %d", ErrInvalid, it.Item)
		}
		seen[it.Item] = true
	}
	return nil
}

// Change is an edit to one item: only the fields sent change, so two edits to the same line from
// different devices (or in quick succession) both stick.
type Change struct {
	Item int64  `json:"item"`
	Need *int64 `json:"need"`
	Have *int64 `json:"have"`
	Paid *int64 `json:"paid"`
}

// Apply changes an item's line, or adds it.
func (l *List) Apply(c Change) {
	it := Item{Item: c.Item}
	for _, x := range l.Items {
		if x.Item == c.Item {
			it = x
		}
	}
	if c.Need != nil {
		it.Need = *c.Need
	}
	if c.Have != nil {
		it.Have = *c.Have
	}
	if c.Paid != nil {
		it.Paid = *c.Paid
	}
	l.Set(it)
}

// Set replaces an item's line, or adds it.
func (l *List) Set(it Item) {
	for i := range l.Items {
		if l.Items[i].Item == it.Item {
			l.Items[i] = it
			return
		}
	}
	l.Items = append(l.Items, it)
}

// Remove drops an item.
func (l *List) Remove(item int64) {
	l.Items = slices.DeleteFunc(l.Items, func(x Item) bool { return x.Item == item })
}

// House is an auction house to buy on.
type House struct {
	ID      int64
	Faction string
	Cut     float64
}

// Offer is what to buy of an item on one house.
type Offer struct {
	Faction string `json:"faction"`
	Units   int64  `json:"units"`
	UpTo    int64  `json:"up_to"` // dearest of them
	AsOf    int64  `json:"as_of"` // the house's newest scan with this item
}

// Statuses of a Row.
const (
	Done    = "done"    // you have them all
	Buy     = "buy"     // everything still needed is listed at or under the usual price
	BuySome = "some"    // part of it is
	Wait    = "wait"    // listed, but dearer than usual
	None    = "none"    // not listed
	Unknown = "unknown" // too little price history to judge
)

// Row is an item priced now.
type Row struct {
	Item
	orderbook.ItemInfo
	Status string  `json:"status"`
	Best   int64   `json:"best"`    // cheapest listing now, 0 = none
	Where  string  `json:"where"`   // the house it's on
	AsOf   int64   `json:"as_of"`   // that house's newest scan with this item
	Usual  int64   `json:"usual"`   // median lowest price over the list's window: buy at or under it
	Ready  int64   `json:"ready"`   // units still needed that are listed at or under Usual
	Offers []Offer `json:"offers"`  // where those are
	Cost   int64   `json:"cost"`    // everything still needed, bought now
	CostOK bool    `json:"cost_ok"` // enough is listed for it
	// Chart is the lowest price of any house by hour over the last 7 days: [unix time, copper].
	Chart [][2]int64 `json:"chart"`
}

// View is a list priced now.
type View struct {
	List
	Rows      []Row `json:"rows"`
	Spent     int64 `json:"spent"`
	Now       int64 `json:"now"`    // everything still needed, at today's listings
	NowOK     bool  `json:"now_ok"` // enough is listed
	AtUsual   int64 `json:"at_usual"`
	UsualOK   bool  `json:"usual_ok"`
	Whole     *Row  `json:"whole,omitempty"`     // the finished item, as many as the pieces make
	WholeNet  int64 `json:"whole_net,omitempty"` // what selling them at the cheapest Horde price leaves after the cut
	Remaining int   `json:"remaining"`           // items not complete
	Cheaper   bool  `json:"cheaper,omitempty"`   // buying the finished item costs less than the missing pieces
}

type point struct {
	house, t, price int64
}

// Price judges lists on the houses given, from the listings open now and past scans.
func Price(ctx context.Context, db *sql.DB, houses []House, lists []List, now time.Time) ([]View, error) {
	want := map[int64]bool{}
	for _, l := range lists {
		for _, it := range l.Items {
			want[it.Item] = true
		}
		if l.Finished != 0 {
			want[l.Finished] = true
		}
	}
	out := make([]View, 0, len(lists))
	if len(want) == 0 {
		for _, l := range lists {
			out = append(out, View{List: l, Rows: []Row{}})
		}
		return out, nil
	}
	in := idList(want)
	info, err := loadInfo(ctx, db, in)
	if err != nil {
		return nil, err
	}
	hist, err := loadPrices(ctx, db, in, houses, now.Unix()-chartDays*86400)
	if err != nil {
		return nil, err
	}
	books := make([]map[int64][]orderbook.Level, len(houses))
	for i, h := range houses {
		b, err := orderbook.LoadBooks(ctx, db, h.ID, now.Unix(), want)
		if err != nil {
			return nil, err
		}
		books[i] = b.At(now.Unix())
	}
	for _, l := range lists {
		v := View{List: l, Rows: []Row{}, NowOK: true, UsualOK: true}
		from := now.Unix() - int64(l.Hours)*3600
		for _, it := range l.Items {
			r := priceItem(it, info[it.Item], hist[it.Item], houses, books, from)
			v.Rows = append(v.Rows, r)
			v.Spent += it.Paid
			left := max(0, it.Need-it.Have)
			if left == 0 {
				continue
			}
			v.Remaining++
			v.Now += r.Cost
			v.NowOK = v.NowOK && r.CostOK
			v.AtUsual += r.Usual * left
			v.UsualOK = v.UsualOK && r.Usual > 0
		}
		if l.Finished != 0 {
			makes := max(1, l.Makes)
			w := priceItem(Item{Item: l.Finished, Need: makes}, info[l.Finished], hist[l.Finished], houses, books, from)
			v.Whole = &w
			v.Cheaper = v.Remaining > 0 && w.CostOK && v.NowOK && w.Cost < v.Now
			for i, h := range houses {
				if b := books[i][l.Finished]; h.Faction == "horde" && len(b) > 0 {
					v.WholeNet = int64(float64(b[0].P*makes) * (1 - h.Cut))
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func priceItem(it Item, info orderbook.ItemInfo, hist []point, houses []House, books []map[int64][]orderbook.Level, from int64) Row {
	r := Row{Item: it, ItemInfo: info, Offers: []Offer{}, Chart: chart(hist)}
	if rc, ok := recipeFor(it.Item); ok && r.Name == "" {
		r.Name, r.Quality = rc.Name, 1
	}
	if r.Name == "" {
		r.Name = fmt.Sprintf("Item #%d", it.Item)
	}
	// The usual price is the cheaper house's: that's where you'd buy it on a normal day.
	byHouse := map[int64][]int64{}
	seen := map[int64]int64{}
	for _, p := range hist {
		if p.t >= from {
			byHouse[p.house] = append(byHouse[p.house], p.price)
		}
		seen[p.house] = max(seen[p.house], p.t)
	}
	for _, h := range houses {
		if ps := byHouse[h.ID]; len(ps) >= minPoints {
			if m := median(ps); r.Usual == 0 || m < r.Usual {
				r.Usual = m
			}
		}
	}
	type lot struct {
		house int
		orderbook.Level
	}
	// A stalled feed's listings stay open in the database. Next to a house with current prices they'd
	// pass for buyable, and hide its bargains, so they're left out.
	var newest int64
	for _, t := range seen {
		newest = max(newest, t)
	}
	var lots []lot
	for i, h := range houses {
		if newest-seen[h.ID] > staleBehind {
			continue
		}
		for _, l := range books[i][it.Item] {
			lots = append(lots, lot{i, l})
		}
	}
	sort.SliceStable(lots, func(a, b int) bool { return lots[a].P < lots[b].P })
	if len(lots) > 0 {
		h := houses[lots[0].house]
		r.Best, r.Where, r.AsOf = lots[0].P, h.Faction, seen[h.ID]
	}
	left := max(0, it.Need-it.Have)
	rest := left
	offers := make([]Offer, len(houses))
	for _, l := range lots {
		take := min(rest, l.Q)
		if take == 0 {
			break
		}
		rest -= take
		r.Cost += take * l.P
		if l.P <= r.Usual {
			r.Ready += take
			o := &offers[l.house]
			o.Faction, o.UpTo, o.AsOf = houses[l.house].Faction, l.P, seen[houses[l.house].ID]
			o.Units += take
		}
	}
	r.CostOK = rest == 0
	for _, o := range offers {
		if o.Units > 0 {
			r.Offers = append(r.Offers, o)
		}
	}
	switch {
	case left == 0:
		r.Status = Done
	case len(lots) == 0:
		r.Status = None
	case r.Usual == 0:
		r.Status = Unknown
	case r.Ready == left:
		r.Status = Buy
	case r.Ready > 0:
		r.Status = BuySome
	default:
		r.Status = Wait
	}
	return r
}

func median(xs []int64) int64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// chart is the lowest price of any house in each hour.
func chart(hist []point) [][2]int64 {
	low := map[int64]int64{}
	for _, p := range hist {
		h := p.t - p.t%3600
		if v, ok := low[h]; !ok || p.price < v {
			low[h] = p.price
		}
	}
	out := make([][2]int64, 0, len(low))
	for t, p := range low {
		out = append(out, [2]int64{t, p})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func idList(ids map[int64]bool) string {
	s := make([]string, 0, len(ids))
	for id := range ids {
		s = append(s, fmt.Sprint(id))
	}
	return strings.Join(s, ",") // integers only: safe to inline
}

func loadInfo(ctx context.Context, db *sql.DB, in string) (map[int64]orderbook.ItemInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(name,''), COALESCE(icon,''), COALESCE(quality,1) FROM item WHERE id IN (`+in+`)`)
	if err != nil {
		return nil, fmt.Errorf("items: %w", err)
	}
	defer rows.Close()
	out := map[int64]orderbook.ItemInfo{}
	for rows.Next() {
		var id int64
		var m orderbook.ItemInfo
		if err := rows.Scan(&id, &m.Name, &m.Icon, &m.Quality); err != nil {
			return nil, err
		}
		out[id] = m
	}
	return out, rows.Err()
}

func loadPrices(ctx context.Context, db *sql.DB, in string, houses []House, from int64) (map[int64][]point, error) {
	hs := map[int64]bool{}
	for _, h := range houses {
		hs[h.ID] = true
	}
	// When the prices were true (store.Snapshot.DataTime), not when they were downloaded: catching up
	// after downtime doesn't make old listings fresh.
	const at = `COALESCE(NULLIF(s.last_modified,0), s.fetched_at)`
	rows, err := db.QueryContext(ctx, `SELECT x.item_id, s.house_id, `+at+`, x.min_unit FROM item_snapshot x JOIN snapshot s ON s.id = x.snapshot_id
		WHERE x.item_id IN (`+in+`) AND x.variant='' AND x.min_unit > 0 AND `+at+` >= ? AND s.house_id IN (`+idList(hs)+`)`, from)
	if err != nil {
		return nil, fmt.Errorf("price history: %w", err)
	}
	defer rows.Close()
	out := map[int64][]point{}
	for rows.Next() {
		var id int64
		var p point
		if err := rows.Scan(&id, &p.house, &p.t, &p.price); err != nil {
			return nil, err
		}
		out[id] = append(out[id], p)
	}
	return out, rows.Err()
}

var ranks = []string{"Ace", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight"}

// Deck is a Darkmoon deck whose eight cards are all known items.
type Deck struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	cards []int64 // Ace to Eight
}

// Decks finds the decks by name: "Beasts Deck" is made of the Ace to the Eight of Beasts.
func Decks(ctx context.Context, db *sql.DB) ([]Deck, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name FROM item WHERE name LIKE '% Deck' OR name LIKE '% of %' ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byName := map[string]int64{} // the lowest id of a name
	for rows.Next() {
		var id int64
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		byName[n] = id
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Deck{}
	for n, id := range byName {
		suit, ok := strings.CutSuffix(n, " Deck")
		if !ok {
			continue
		}
		d := Deck{ID: id, Name: n}
		for _, r := range ranks {
			if c := byName[r+" of "+suit]; c != 0 {
				d.cards = append(d.cards, c)
			}
		}
		if len(d.cards) == len(ranks) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// New starts a list for an item: a deck's cards, a known recipe's materials for one craft, or just
// the item itself.
func New(ctx context.Context, db *sql.DB, item int64) (List, error) {
	var name string
	err := db.QueryRowContext(ctx, `SELECT COALESCE(name,'') FROM item WHERE id=?`, item).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return List{}, err
	}
	recipe, craft := recipeFor(item)
	if name == "" {
		name = recipe.Name // a craft never seen on the auction house
	}
	if name == "" {
		return List{}, fmt.Errorf("%w: unknown item %d", ErrInvalid, item)
	}
	l := List{Name: name, Hours: DefaultHours, Finished: item}
	decks, err := Decks(ctx, db)
	if err != nil {
		return List{}, err
	}
	for _, d := range decks {
		if d.ID == item {
			for _, c := range d.cards {
				l.Set(Item{Item: c, Need: 1})
			}
			return l, nil
		}
	}
	if craft {
		l.Makes = recipe.Per
		for _, m := range recipe.Reagents {
			l.Set(Item{Item: m.Item, Need: m.Qty})
		}
		return l, nil
	}
	l.Finished = 0
	l.Set(Item{Item: item, Need: 1})
	return l, nil
}
