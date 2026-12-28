package profession

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/orderbook"
	"github.com/herrfennessey/ah-scanner/internal/report"
)

// volumeDays is the window volume is averaged over, saleDays the one purchases are read over.
const (
	volumeDays = 7
	saleDays   = 14
)

// Load reads what Rows needs for p in a few bulk queries: the order book of every reagent on the
// materials house (Horde), and on each house in houses the product's purchases, open listings,
// closures and daily volume. Windows end at now, which should be the newest scan, so a copy of
// the database prices as of its own data. It returns houses with AsOf, Days and Partial set.
func Load(ctx context.Context, db *sql.DB, p Profession, mats int64, houses []HouseInfo, now time.Time) (*Market, []HouseInfo, error) {
	m := &Market{Now: now.Unix(), Mats: map[int64][]orderbook.Level{}, Products: map[int64]map[int64]*ProductHouse{},
		Vendor: map[int64]int64{}, BoP: map[int64]bool{}, Variable: map[int64]bool{}, Names: map[int64]string{}, Info: map[int64]orderbook.ItemInfo{}}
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
		var l orderbook.Level
		if err := r.Scan(&id, &l.P, &l.Q); err != nil {
			return err
		}
		m.Mats[id] = append(m.Mats[id], l)
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("reagent books: %w", err)
	}

	if err := each(ctx, db, `SELECT id, COALESCE(name,''), COALESCE(sell_price,0), COALESCE(json_extract(tooltip,'$.binding.type'),''), COALESCE(icon,''), COALESCE(quality,1)
		FROM item WHERE id IN (SELECT value FROM json_each(?))`, []any{all}, func(r *sql.Rows) error {
		var id, sell int64
		var name, bind, icon string
		var quality int
		if err := r.Scan(&id, &name, &sell, &bind, &icon, &quality); err != nil {
			return err
		}
		m.Names[id], m.Vendor[id], m.BoP[id] = name, sell, bind == "ON_ACQUIRE"
		m.Info[id] = orderbook.ItemInfo{Name: name, Icon: icon, Quality: quality}
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("items: %w", err)
	}

	out := make([]HouseInfo, len(houses))
	got := make([]map[int64]*ProductHouse, len(houses))
	vars := make([]map[int64]bool, len(houses))
	errs := make([]error, len(houses))
	var wg sync.WaitGroup
	for i, h := range houses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], vars[i], out[i], errs[i] = loadHouse(ctx, db, h, productSet, products, m.Now, now)
		}()
	}
	wg.Wait()
	for i, h := range out {
		if errs[i] != nil {
			return nil, nil, errs[i]
		}
		for item := range vars[i] {
			m.Variable[item] = true
		}
		for item, x := range got[i] {
			if m.Products[item] == nil {
				m.Products[item] = map[int64]*ProductHouse{}
			}
			m.Products[item][h.ID] = x
		}
	}
	return m, out, nil
}

// loadHouse reads one house's products: daily volume, purchases and open listings.
func loadHouse(ctx context.Context, db *sql.DB, h HouseInfo, productSet map[int64]bool, products string, end int64, now time.Time) (map[int64]*ProductHouse, map[int64]bool, HouseInfo, error) {
	got := map[int64]*ProductHouse{}
	variable := map[int64]bool{}
	since := end - saleDays*86400
	ph := func(item int64) *ProductHouse {
		if got[item] == nil {
			got[item] = &ProductHouse{}
		}
		return got[item]
	}
	var asOf, stale sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(t), MIN(t) FROM (SELECT MAX(fetched_at) AS t FROM snapshot WHERE house_id=? GROUP BY kind)`,
		h.ID).Scan(&asOf, &stale); err != nil {
		return nil, nil, h, err
	}
	h.AsOf, h.StaleAsOf = asOf.Int64, stale.Int64

	daily, w, err := report.LoadDailyItems(ctx, db, h.ID, volumeDays, now, products)
	if err != nil {
		return nil, nil, h, fmt.Errorf("daily %d: %w", h.ID, err)
	}
	h.Days, h.Partial = w.Days, w.Partial
	for k, d := range daily {
		if !productSet[k.Item] {
			continue
		}
		x := ph(k.Item)
		x.Seen = true
		if k.Variant == "" {
			x.Closures += d.Ended
		}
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
	if err := each(ctx, db, `SELECT item_id, unit_price, CASE WHEN ts>? THEN 1 WHEN ts>? THEN 7 ELSE 14 END, COUNT(*), SUM(units) FROM (
			SELECT item_id, ts, units, unit_price FROM sale_event
				WHERE house_id=? AND ts>? AND ts<=? AND outcome='partial' AND variant='' AND item_id IN (SELECT value FROM json_each(?))
			UNION ALL
			SELECT item_id, closed_at, qty_last, unit_price FROM auction
				WHERE house_id=? AND closed_at>? AND closed_at<=? AND outcome='sold' AND variant='' AND item_id IN (SELECT value FROM json_each(?)))
		WHERE unit_price>0 AND units>0 GROUP BY 1, 2, 3`,
		[]any{end - 86400, end - 7*86400, h.ID, since, end, products, h.ID, since, end, products}, func(r *sql.Rows) error {
			var id int64
			var s Sale
			if err := r.Scan(&id, &s.Price, &s.Days, &s.N, &s.Units); err != nil {
				return err
			}
			x := ph(id)
			x.Sales = append(x.Sales, s)
			return nil
		}); err != nil {
		return nil, nil, h, fmt.Errorf("sales %d: %w", h.ID, err)
	}

	if err := each(ctx, db, `SELECT item_id, unit_price, SUM(qty_last) FROM auction
		WHERE house_id=? AND closed_at IS NULL AND unit_price>0 AND variant='' AND item_id IN (SELECT value FROM json_each(?))
		GROUP BY item_id, unit_price ORDER BY item_id, unit_price`, []any{h.ID, products}, func(r *sql.Rows) error {
		var id int64
		var l orderbook.Level
		if err := r.Scan(&id, &l.P, &l.Q); err != nil {
			return err
		}
		x := ph(id)
		x.Listed = append(x.Listed, l)
		x.Seen = true
		return nil
	}); err != nil {
		return nil, nil, h, fmt.Errorf("listings %d: %w", h.ID, err)
	}

	// All-time history: whether the item was ever traded here, and whether it comes in more than
	// one variant (random suffixes) or only a suffixed one. A property of the item, not of this
	// week's volume.
	if err := each(ctx, db, `SELECT item_id, COUNT(DISTINCT variant), MAX(variant<>'') FROM item_daily
		WHERE house_id=? AND item_id IN (SELECT value FROM json_each(?)) GROUP BY item_id`, []any{h.ID, products}, func(r *sql.Rows) error {
		var id, n int64
		var suffixed bool
		if err := r.Scan(&id, &n, &suffixed); err != nil {
			return err
		}
		ph(id).Seen = true
		if n > 1 || suffixed {
			variable[id] = true
		}
		return nil
	}); err != nil {
		return nil, nil, h, fmt.Errorf("history %d: %w", h.ID, err)
	}
	if err := each(ctx, db, `SELECT DISTINCT item_id FROM auction WHERE house_id=? AND closed_at IS NULL AND variant<>''
		AND item_id IN (SELECT value FROM json_each(?))`, []any{h.ID, products}, func(r *sql.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		ph(id).Seen = true
		variable[id] = true
		return nil
	}); err != nil {
		return nil, nil, h, fmt.Errorf("suffixed listings %d: %w", h.ID, err)
	}
	return got, variable, h, nil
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
