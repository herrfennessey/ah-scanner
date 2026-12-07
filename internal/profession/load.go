package profession

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/report"
	"github.com/herrfennessey/ah-scanner/internal/supply"
)

// volumeDays is the window volume and purchases are read over.
const volumeDays = 7

// Load reads what Rows needs for p in a few bulk queries: the order book of every reagent on the
// materials house (Horde), and on each house in houses the product's purchases, open listings,
// closures and daily volume. Windows end at now, which should be the newest scan, so a copy of
// the database prices as of its own data. It returns houses with AsOf, Days and Partial set.
func Load(ctx context.Context, db *sql.DB, p Profession, mats int64, houses []HouseInfo, now time.Time) (*Market, []HouseInfo, error) {
	m := &Market{Now: now.Unix(), Mats: map[int64][]supply.Level{}, Products: map[int64]map[int64]*ProductHouse{},
		Vendor: map[int64]int64{}, BoP: map[int64]bool{}, Names: map[int64]string{}}
	reagentSet, productSet, allSet := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, r := range p.Recipes {
		productSet[r.Item], allSet[r.Item] = true, true
		for _, x := range r.Reagents {
			reagentSet[x.Item], allSet[x.Item] = true, true
		}
	}
	reagents, products, all := ids(reagentSet), ids(productSet), ids(allSet)

	if err := each(ctx, db, `SELECT item_id, unit_price, SUM(qty_last) FROM auction
		WHERE house_id=? AND closed_at IS NULL AND unit_price>0 AND variant='' AND item_id IN (SELECT value FROM json_each(?))
		GROUP BY item_id, unit_price ORDER BY item_id, unit_price`, []any{mats, reagents}, func(r *sql.Rows) error {
		var id int64
		var l supply.Level
		if err := r.Scan(&id, &l.P, &l.Q); err != nil {
			return err
		}
		m.Mats[id] = append(m.Mats[id], l)
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("reagent books: %w", err)
	}

	if err := each(ctx, db, `SELECT id, COALESCE(name,''), COALESCE(sell_price,0), COALESCE(json_extract(tooltip,'$.binding.type'),'')
		FROM item WHERE id IN (SELECT value FROM json_each(?))`, []any{all}, func(r *sql.Rows) error {
		var id, sell int64
		var name, bind string
		if err := r.Scan(&id, &name, &sell, &bind); err != nil {
			return err
		}
		m.Names[id], m.Vendor[id], m.BoP[id] = name, sell, bind == "ON_ACQUIRE"
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("items: %w", err)
	}

	out := make([]HouseInfo, len(houses))
	since := m.Now - volumeDays*86400
	for i, h := range houses {
		ph := func(item int64) *ProductHouse {
			byHouse := m.Products[item]
			if byHouse == nil {
				byHouse = map[int64]*ProductHouse{}
				m.Products[item] = byHouse
			}
			if byHouse[h.ID] == nil {
				byHouse[h.ID] = &ProductHouse{}
			}
			return byHouse[h.ID]
		}
		var asOf sql.NullInt64
		if err := db.QueryRowContext(ctx, `SELECT MAX(fetched_at) FROM snapshot WHERE house_id=?`, h.ID).Scan(&asOf); err != nil {
			return nil, nil, err
		}
		h.AsOf = asOf.Int64

		daily, w, err := report.LoadDaily(ctx, db, h.ID, volumeDays, now)
		if err != nil {
			return nil, nil, fmt.Errorf("daily %d: %w", h.ID, err)
		}
		h.Days, h.Partial = w.Days, w.Partial
		for k, d := range daily {
			if !productSet[k.Item] {
				continue
			}
			x := ph(k.Item)
			x.Seen = true
			x.SoldLo += d.SoldLo
			x.SoldEst += d.SoldEst
			x.SoldHi += d.SoldHi
			if k.Variant == "" {
				x.BlankLo += d.SoldLo
			} else if d.SoldLo > 0 {
				if x.Variants == nil {
					x.Variants = map[string]float64{}
				}
				x.Variants[k.Variant] += d.SoldLo
			}
		}

		// Purchases as the tracker classified them: partial commodity buys and closures it called
		// sold, as the flip evidence reads them.
		if err := each(ctx, db, `SELECT item_id, ts, units, unit_price FROM sale_event
				WHERE house_id=? AND ts>? AND ts<=? AND outcome='partial' AND variant='' AND item_id IN (SELECT value FROM json_each(?))
			UNION ALL
			SELECT item_id, closed_at, qty_last, unit_price FROM auction
				WHERE house_id=? AND closed_at>? AND closed_at<=? AND outcome='sold' AND variant='' AND item_id IN (SELECT value FROM json_each(?))`,
			[]any{h.ID, since, m.Now, products, h.ID, since, m.Now, products}, func(r *sql.Rows) error {
				var id int64
				var s Sale
				if err := r.Scan(&id, &s.TS, &s.Units, &s.Price); err != nil {
					return err
				}
				if s.Price > 0 && s.Units > 0 {
					x := ph(id)
					x.Sales = append(x.Sales, s)
				}
				return nil
			}); err != nil {
			return nil, nil, fmt.Errorf("sales %d: %w", h.ID, err)
		}

		if err := each(ctx, db, `SELECT item_id, unit_price, SUM(qty_last) FROM auction
			WHERE house_id=? AND closed_at IS NULL AND unit_price>0 AND variant='' AND item_id IN (SELECT value FROM json_each(?))
			GROUP BY item_id, unit_price ORDER BY item_id, unit_price`, []any{h.ID, products}, func(r *sql.Rows) error {
			var id int64
			var l supply.Level
			if err := r.Scan(&id, &l.P, &l.Q); err != nil {
				return err
			}
			x := ph(id)
			x.Listed = append(x.Listed, l)
			x.Seen = true
			return nil
		}); err != nil {
			return nil, nil, fmt.Errorf("listings %d: %w", h.ID, err)
		}

		if err := each(ctx, db, `SELECT item_id, COUNT(*) FROM auction
			WHERE house_id=? AND closed_at>? AND closed_at<=? AND outcome IN ('sold','expired_or_sold') AND variant=''
				AND item_id IN (SELECT value FROM json_each(?)) GROUP BY item_id`, []any{h.ID, since, m.Now, products}, func(r *sql.Rows) error {
			var id, n int64
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			x := ph(id)
			x.Closures, x.Seen = n, true
			return nil
		}); err != nil {
			return nil, nil, fmt.Errorf("closures %d: %w", h.ID, err)
		}
		out[i] = h
	}
	return m, out, nil
}

func ids(set map[int64]bool) string {
	l := make([]int64, 0, len(set))
	for id := range set {
		l = append(l, id)
	}
	b, _ := json.Marshal(l)
	return string(b)
}

func each(ctx context.Context, db *sql.DB, q string, args []any, fn func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
