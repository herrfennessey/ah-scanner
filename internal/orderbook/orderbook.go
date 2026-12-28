// Package orderbook rebuilds a house's order book from the recorded auctions, now or at a past scan.
package orderbook

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// ItemInfo is display data for an item a page shows.
type ItemInfo struct {
	Name    string `json:"name"`
	Icon    string `json:"icon"`
	Quality int    `json:"quality"`
}

// Level is one price level of an order book: unit price and units, cheapest first.
type Level struct{ P, Q int64 }

// BuyCost is the cost of the cheapest qty units in book, and whether the book has that many.
func BuyCost(book []Level, qty int64) (int64, bool) {
	var cost int64
	for _, l := range book {
		take := min(l.Q, qty)
		cost += take * l.P
		qty -= take
		if qty == 0 {
			return cost, true
		}
	}
	return cost, qty <= 0
}

// auc is one listing's life on the house, for rebuilding the order book at any scan. qty is its
// last seen quantity; partials are the units bought from it, by time.
type auc struct {
	item, price, qty int64
	opened, closed   int64 // closed 0 = still open
	partials         []sale
}

type sale struct{ ts, units int64 }

// Books rebuilds a house's order book, for some items, at any scan since it was loaded.
type Books struct{ auctions []auc }

// LoadBooks reads the listings of items on houseID needed to rebuild their order books at scans
// after since (0 = all retained history).
func LoadBooks(ctx context.Context, db *sql.DB, houseID, since int64, items map[int64]bool) (*Books, error) {
	b := &Books{}
	return b, b.load(ctx, db, houseID, since, items)
}

func (s *Books) load(ctx context.Context, db *sql.DB, houseID, since int64, want map[int64]bool) error {
	if len(want) == 0 {
		return nil
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, fmt.Sprint(id))
	}
	in := strings.Join(ids, ",") // integers only: safe to inline
	rows, err := db.QueryContext(ctx, `SELECT kind, auction_id, item_id, unit_price, qty_last, first_seen, COALESCE(closed_at,0)
		FROM auction WHERE house_id=? AND variant='' AND unit_price > 0 AND item_id IN (`+in+`)
		AND (closed_at IS NULL OR closed_at > ?)`, houseID, since)
	if err != nil {
		return fmt.Errorf("auctions: %w", err)
	}
	type key struct {
		kind string
		id   int64
	}
	index := map[key]int{}
	for rows.Next() {
		var k key
		var a auc
		if err := rows.Scan(&k.kind, &k.id, &a.item, &a.price, &a.qty, &a.opened, &a.closed); err != nil {
			rows.Close()
			return err
		}
		index[k] = len(s.auctions)
		s.auctions = append(s.auctions, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// At(t) only adds back sales after t, and every t is after since.
	ev, err := db.QueryContext(ctx, `SELECT kind, auction_id, ts, units FROM sale_event
		WHERE house_id=? AND outcome='partial' AND ts > ? AND item_id IN (`+in+`)`, houseID, since)
	if err != nil {
		return fmt.Errorf("partial sales: %w", err)
	}
	defer ev.Close()
	for ev.Next() {
		var k key
		var e sale
		if err := ev.Scan(&k.kind, &k.id, &e.ts, &e.units); err != nil {
			return err
		}
		if i, ok := index[k]; ok {
			s.auctions[i].partials = append(s.auctions[i].partials, e)
		}
	}
	return ev.Err()
}

// At returns each item's order book as it stood at scan time t, cheapest first: listings seen by
// then and not yet gone, with their last seen quantity plus any units bought from them after t.
// Counting back from the end needs only sales after t, which retention keeps for any listing
// still open or closed after the retention cutoff (it may have pruned earlier ones).
func (s *Books) At(t int64) map[int64][]Level {
	type lv struct{ item, price int64 }
	qty := map[lv]int64{}
	for _, a := range s.auctions {
		if a.opened > t || (a.closed != 0 && a.closed <= t) {
			continue
		}
		q := a.qty
		for _, e := range a.partials {
			if e.ts > t {
				q += e.units
			}
		}
		if q > 0 {
			qty[lv{a.item, a.price}] += q
		}
	}
	books := map[int64][]Level{}
	for k, q := range qty {
		books[k.item] = append(books[k.item], Level{P: k.price, Q: q})
	}
	for _, b := range books {
		sort.Slice(b, func(i, j int) bool { return b[i].P < b[j].P })
	}
	return books
}

// ScanTimes lists a house's scans after since, as the data times auctions are stamped with. Gear
// and commodities publish separately, a few seconds to minutes apart; scans within 10 minutes
// count as one, at the later time, so both halves of the order book are in.
func ScanTimes(ctx context.Context, db *sql.DB, houseID, since int64) ([]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT COALESCE(NULLIF(last_modified,0), fetched_at) AS t FROM snapshot
		WHERE house_id=? AND COALESCE(NULLIF(last_modified,0), fetched_at) > ? ORDER BY t`, houseID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var t int64
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		if n := len(out); n > 0 && t-out[n-1] < 600 {
			out[n-1] = t
			continue
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
