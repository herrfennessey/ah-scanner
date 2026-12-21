package report

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"sync"

	"github.com/herrfennessey/ah-scanner/internal/tracker"
)

// closureOverlap is how far back each refresh reads closures again: feeds are applied in batches,
// so a scan applied after a refresh can hold closures older than the newest one already read.
const closureOverlap = 3 * 3600

// StatsCache keeps what the addon's stats read between refreshes, so each refresh reads only what
// is new instead of the whole window (tens of millions of rows on a busy house): each scan's
// per-item prices (scans never change once stored), and the closed auctions it counts (certain
// and ambiguous ones) as compact counts per item for each closing time. A refresh drops what left
// the window, reads new scans, and reads closures again from just before the newest it has. Reset
// it when stored history changes (the collector does nightly).
type StatsCache struct {
	mu     sync.Mutex
	houses map[int64]*closureHouse
}

// NewStatsCache returns an empty cache; the first refresh of each house reads its whole window.
func NewStatsCache() *StatsCache { return &StatsCache{houses: map[int64]*closureHouse{}} }

// Reset forgets everything, so the next refresh reads the whole window again.
func (c *StatsCache) Reset() {
	c.mu.Lock()
	c.houses = map[int64]*closureHouse{}
	c.mu.Unlock()
}

type closureHouse struct {
	keys    []Key
	idx     map[Key]int32
	buckets map[int64]*closureBucket // by closed_at
	newest  int64
	scans   map[int64]*scanRows // by snapshot id
}

// scanRows: one scan's per-item lowest price and units listed. t: when the house published it.
type scanRows struct {
	kind string
	t    int64
	rows []scanRow
}

type scanRow struct {
	key, listed int32
	min         int64
}

// house returns a house's cached state, creating it empty.
func (c *StatsCache) house(id int64) *closureHouse {
	h := c.houses[id]
	if h == nil {
		h = &closureHouse{idx: map[Key]int32{}, buckets: map[int64]*closureBucket{}, scans: map[int64]*scanRows{}}
		c.houses[id] = h
	}
	return h
}

// eachScan calls fn for every item row of the house's scans fetched at or after since, oldest
// scan first, reading only the scans it doesn't have yet.
func (c *StatsCache) eachScan(ctx context.Context, db *sql.DB, house, since int64, fn func(kind string, t int64, k Key, min, listed int64)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.house(house)
	rows, err := db.QueryContext(ctx, `SELECT id, kind, COALESCE(NULLIF(last_modified,0), fetched_at)
		FROM snapshot WHERE house_id=? AND fetched_at>=?`, house, since)
	if err != nil {
		return err
	}
	type scan struct {
		id, t int64
		kind  string
	}
	var in []scan
	for rows.Next() {
		var s scan
		if err := rows.Scan(&s.id, &s.kind, &s.t); err != nil {
			rows.Close()
			return err
		}
		in = append(in, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	keep := map[int64]bool{}
	for _, s := range in {
		keep[s.id] = true
	}
	for id := range h.scans {
		if !keep[id] {
			delete(h.scans, id)
		}
	}
	slices.SortFunc(in, func(a, b scan) int { return int(a.id - b.id) })
	for _, s := range in {
		sc := h.scans[s.id]
		if sc == nil {
			sc = &scanRows{kind: s.kind, t: s.t}
			r, err := db.QueryContext(ctx, `SELECT item_id, variant, COALESCE(min_unit,0), COALESCE(listed_qty,0)
				FROM item_snapshot WHERE snapshot_id=?`, s.id)
			if err != nil {
				return err
			}
			for r.Next() {
				var k Key
				var min, listed int64
				if err := r.Scan(&k.Item, &k.Variant, &min, &listed); err != nil {
					r.Close()
					return err
				}
				sc.rows = append(sc.rows, scanRow{key: h.key(k), listed: int32(listed), min: min})
			}
			r.Close()
			if err := r.Err(); err != nil {
				return err
			}
			h.scans[s.id] = sc
		}
		for _, row := range sc.rows {
			fn(sc.kind, sc.t, h.keys[row.key], row.min, int64(row.listed))
		}
	}
	return nil
}

// closureBucket: the closures at one closing time. Units fit in int32 per item and time.
type closureBucket struct {
	recs []closureRec
	secs []closureSecs
	paid []closurePaid
}

type closureRec struct{ key, soldLo, amb, events int32 }

type closureSecs struct{ key, secs int32 } // time to sell of one certain-sold auction

type closurePaid struct{ key, price int32 } // unit price of one auction the tracker called sold

func (h *closureHouse) key(k Key) int32 {
	i, ok := h.idx[k]
	if !ok {
		i = int32(len(h.keys))
		h.keys = append(h.keys, k)
		h.idx[k] = i
	}
	return i
}

// readClosures reads a house's closures closed at or after from into buckets.
func readClosures(ctx context.Context, db *sql.DB, h *closureHouse, house, from int64) error {
	rows, err := db.QueryContext(ctx, `SELECT item_id, variant, closed_at, first_seen, outcome, qty_last, COALESCE(unit_price,0)
		FROM auction WHERE house_id=? AND closed_at>=? AND outcome IN (?,?,?,?)`,
		house, from, tracker.Sold, tracker.Partial, tracker.Cancelled, tracker.ExpiredOrSold)
	if err != nil {
		return err
	}
	defer rows.Close()
	at := map[[2]int64]int{} // (closed_at, key) -> rec index in its bucket
	for rows.Next() {
		var k Key
		var t, first, units, price int64
		var outcome string
		if err := rows.Scan(&k.Item, &k.Variant, &t, &first, &outcome, &units, &price); err != nil {
			return err
		}
		b := h.buckets[t]
		if b == nil {
			b = &closureBucket{}
			h.buckets[t] = b
		}
		ki := h.key(k)
		ri, ok := at[[2]int64{t, int64(ki)}]
		if !ok {
			ri = len(b.recs)
			b.recs = append(b.recs, closureRec{key: ki})
			at[[2]int64{t, int64(ki)}] = ri
		}
		r := &b.recs[ri]
		if tracker.Certain(outcome) {
			r.soldLo += int32(units)
			r.events++
			if first > 0 && t > first {
				b.secs = append(b.secs, closureSecs{key: ki, secs: int32(t - first)})
			}
			// Only the plain variant is priced; a price past int32 (over 200,000g) is no market price.
			if outcome == tracker.Sold && k.Variant == "" && units > 0 && price > 0 && price <= math.MaxInt32 {
				b.paid = append(b.paid, closurePaid{key: ki, price: int32(price)})
			}
		} else {
			r.amb += int32(units)
		}
		h.newest = max(h.newest, t)
	}
	return rows.Err()
}

// each calls fn for every cached closure count of a house with closed_at >= since, secs for each
// time to sell and paid for each price a plain item sold at, after bringing
// the house up to date: the whole window on first use, else from closureOverlap before the newest.
func (c *StatsCache) each(ctx context.Context, db *sql.DB, house, since int64, fn func(k Key, t int64, r closureRec), secs func(k Key, s int64), paid func(k Key, t, price int64)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.house(house)
	from := since
	if h.newest > 0 {
		from = max(since, h.newest-closureOverlap)
	}
	for t := range h.buckets {
		if t < since || t >= from {
			delete(h.buckets, t)
		}
	}
	if err := readClosures(ctx, db, h, house, from); err != nil {
		delete(c.houses, house) // half read: start over next time
		return err
	}
	for t, b := range h.buckets {
		for _, r := range b.recs {
			fn(h.keys[r.key], t, r)
		}
		for _, s := range b.secs {
			secs(h.keys[s.key], int64(s.secs))
		}
		for _, p := range b.paid {
			paid(h.keys[p.key], t, int64(p.price))
		}
	}
	return nil
}
