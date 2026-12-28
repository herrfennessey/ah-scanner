package buylist

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/herrfennessey/ah-scanner/internal/orderbook"
	"github.com/herrfennessey/ah-scanner/internal/profession"
)

const maxHits = 8

// Hit is an item a search found.
type Hit struct {
	ID int64 `json:"id"`
	orderbook.ItemInfo
	Min   int64  `json:"min"`   // cheapest listing at the last scan, 0 = none
	Where string `json:"where"` // the house it's on
}

// recipeFor is the first known recipe that makes an item from materials.
func recipeFor(item int64) (profession.Recipe, bool) {
	for _, p := range profession.All() {
		for _, r := range p.Recipes {
			if r.Item == item && len(r.Reagents) > 0 {
				return r, true
			}
		}
	}
	return profession.Recipe{}, false
}

// Search finds items by name among everything ever seen and every known craft, listed now or not.
// Best match first: the exact name, names starting with it, then the rest; listed ones first in each.
// Random-suffix gear is left out, except, with crafts, what a known recipe makes: a new list for it
// tracks the materials.
func Search(ctx context.Context, db *sql.DB, houses []House, q string, crafts bool) ([]Hit, error) {
	q = strings.ToLower(strings.TrimSpace(q))
	out := []Hit{}
	if q == "" {
		return out, nil
	}
	found := map[int64]Hit{}
	// instr, not LIKE: a typed % or _ is just a character.
	rows, err := db.QueryContext(ctx, `SELECT id, name, COALESCE(icon,''), COALESCE(quality,1) FROM item WHERE instr(lower(name), ?) > 0`, q)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.ID, &h.Name, &h.Icon, &h.Quality); err != nil {
			return nil, err
		}
		found[h.ID] = h
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range profession.All() {
		for _, r := range p.Recipes {
			if _, ok := found[r.Item]; !ok && r.Item != 0 && len(r.Reagents) > 0 && strings.Contains(strings.ToLower(r.Name), q) {
				found[r.Item] = Hit{ID: r.Item, ItemInfo: orderbook.ItemInfo{Name: r.Name, Quality: 1}}
			}
		}
	}
	if len(found) == 0 {
		return out, nil
	}
	ids := map[int64]bool{}
	for id := range found {
		ids[id] = true
	}
	for _, house := range houses {
		if err := addListed(ctx, db, house, idList(ids), found); err != nil {
			return nil, err
		}
	}
	for _, h := range found {
		out = append(out, h)
	}
	rank := func(h Hit) int {
		n := strings.ToLower(h.Name)
		switch {
		case n == q:
			return 0
		case strings.HasPrefix(n, q):
			return 1
		}
		return 2
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if x, y := rank(a), rank(b); x != y {
			return x < y
		}
		if (a.Min > 0) != (b.Min > 0) {
			return a.Min > 0
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	// Random-suffix gear is priced per suffix, which a list can't tell apart.
	kept := out[:0]
	for _, h := range out {
		var suffixed bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM item_snapshot WHERE item_id=? AND variant > '')`, h.ID).Scan(&suffixed); err != nil {
			return nil, err
		}
		if suffixed {
			if _, ok := recipeFor(h.ID); !ok || !crafts {
				continue
			}
		}
		if kept = append(kept, h); len(kept) == maxHits {
			break
		}
	}
	return kept, nil
}

// addListed fills in the lowest price at a house's last scan where it beats what's there.
func addListed(ctx context.Context, db *sql.DB, house House, in string, found map[int64]Hit) error {
	rows, err := db.QueryContext(ctx, `SELECT item_id, MIN(min_unit) FROM item_snapshot
		WHERE snapshot_id IN (SELECT MAX(id) FROM snapshot WHERE house_id=? GROUP BY kind) AND item_id IN (`+in+`) AND variant='' AND min_unit > 0
		GROUP BY item_id`, house.ID)
	if err != nil {
		return fmt.Errorf("listed: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, p int64
		if err := rows.Scan(&id, &p); err != nil {
			return err
		}
		if h := found[id]; h.Min == 0 || p < h.Min {
			h.Min, h.Where = p, house.Faction
			found[id] = h
		}
	}
	return rows.Err()
}
