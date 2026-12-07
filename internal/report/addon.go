package report

import (
	"context"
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
	SaleEvents     int                  // sale events and closures (sold or maybe sold) in the window
	MedianSellSecs int64                // median time to sell of certain-sold auctions (0 = none)
	Floor, Listed  int64                // latest scan; 0 when none is listed now
	SellPrice      int64                // vendor price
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
	lastT       int64
	lastKind    string
	lastMin     int64
	lastListed  int64
}

// LoadAddonStats computes AddonStats for every item on the tradable, tracked houses in a few
// batched scans (no per-item queries: the per-item sell analysis is far too slow for thousands).
func LoadAddonStats(ctx context.Context, st *store.Store, houses []FlipHouse, days int, ambiguousWeight float64, now time.Time) ([]AddonStats, error) {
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

	var out []AddonStats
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

		irows, err := st.DB.QueryContext(ctx, `SELECT s.kind, COALESCE(NULLIF(s.last_modified,0), s.fetched_at), i.item_id, i.variant,
			COALESCE(i.min_unit,0), COALESCE(i.listed_qty,0)
			FROM snapshot s JOIN item_snapshot i ON i.snapshot_id=s.id
			WHERE s.house_id=? AND s.fetched_at>=?`, h.ID, since)
		if err != nil {
			return nil, err
		}
		for irows.Next() {
			var kind string
			var t, min, listed int64
			var k Key
			if err := irows.Scan(&kind, &t, &k.Item, &k.Variant, &min, &listed); err != nil {
				irows.Close()
				return nil, err
			}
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
		}
		irows.Close()
		if err := irows.Err(); err != nil {
			return nil, err
		}

		erows, err := st.DB.QueryContext(ctx, `SELECT item_id, variant, ts, 0, outcome, units FROM sale_event WHERE house_id=? AND ts>=?
			UNION ALL
			SELECT item_id, variant, closed_at, first_seen, outcome, qty_last FROM auction WHERE house_id=? AND closed_at>=?`,
			h.ID, since, h.ID, since)
		if err != nil {
			return nil, err
		}
		for erows.Next() {
			var k Key
			var t, first, units int64
			var outcome string
			if err := erows.Scan(&k.Item, &k.Variant, &t, &first, &outcome, &units); err != nil {
				erows.Close()
				return nil, err
			}
			a := acc[k]
			if a == nil {
				continue // never snapshotted in the window: nothing to price it by
			}
			b := addonBlock(t)
			switch {
			case tracker.Certain(outcome):
				a.soldLo[b] += units
				a.events++
				if first > 0 && t > first {
					a.sellSecs = append(a.sellSecs, t-first)
				}
			case tracker.Ambiguous(outcome):
				a.amb[b] += units
				a.events++
			}
		}
		erows.Close()
		if err := erows.Err(); err != nil {
			return nil, err
		}

		// One variant per item: the most-snapshotted.
		pick := map[int64]Key{}
		for k, a := range acc {
			if p, ok := pick[k.Item]; !ok || a.rows > acc[p].rows || (a.rows == acc[p].rows && k.Variant < p.Variant) {
				pick[k.Item] = k
			}
		}
		for item, k := range pick {
			a := acc[k]
			s := AddonStats{Item: item, House: h.ID, Variant: k.Variant, SaleEvents: a.events,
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
	return out, nil
}
