package collector

import (
	"context"
	"fmt"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/config"
	"github.com/herrfennessey/ah-scanner/internal/profession"
	"github.com/herrfennessey/ah-scanner/internal/report"
	"github.com/herrfennessey/ah-scanner/internal/store"
	"github.com/herrfennessey/ah-scanner/internal/supply"
)

// craftKeepDays is how much batch cost history is kept: the 3-day signal plus a day.
const craftKeepDays = 4

// RefreshCraft prices every recipe's batch at each Horde scan since its last point (backfilling up
// to craftKeepDays from the auction history on a first run, like the Supply charts), prunes older
// points and returns the craft signal per product as of the newest scan. now and retentionDays come
// from the caller: the collector passes the clock and its auction retention, serve -rebuild a
// copy's newest scan and 0 (a clock-based cutoff would drop an older copy's whole history).
func RefreshCraft(ctx context.Context, st *store.Store, cfg config.Craft, house int64, now time.Time, retentionDays int) (map[int64]profession.Timing, error) {
	keep := now.Unix() - craftKeepDays*86400
	last, err := st.LastCraftPoint(ctx, house)
	if err != nil {
		return nil, err
	}
	// Redo the last hour too: a scan's halves can land in separate batches.
	since := max(last-3600, keep)
	if retentionDays > 0 {
		since = max(since, now.Unix()-int64(retentionDays)*86400)
	}
	times, err := supply.ScanTimes(ctx, st.DB, house, since)
	if err != nil {
		return nil, fmt.Errorf("craft scans: %w", err)
	}
	if len(times) > 0 {
		books, err := supply.LoadBooks(ctx, st.DB, house, since, profession.Reagents())
		if err != nil {
			return nil, fmt.Errorf("craft books: %w", err)
		}
		points := map[int64][]byte{}
		for _, t := range times {
			if t > now.Unix() {
				continue
			}
			b, err := profession.CraftPoint(books.At(t), cfg.BatchFor)
			if err != nil {
				return nil, err
			}
			points[t] = b
		}
		if err := st.ReplaceCraftPoints(ctx, house, since, points); err != nil {
			return nil, fmt.Errorf("craft points: %w", err)
		}
	}
	// Points strictly after keep, as ScanTimes lists them (so a backfill and a later prune agree).
	if _, err := st.PruneCraftHistory(ctx, house, keep+1); err != nil {
		return nil, fmt.Errorf("craft history: %w", err)
	}
	ps, err := st.CraftPoints(ctx, house, keep+1)
	if err != nil {
		return nil, err
	}
	return profession.Timings(ps, cfg.BatchFor)
}

// AddonCrafts converts the craft signal for the addon file.
func AddonCrafts(t map[int64]profession.Timing) map[int64]report.AddonCraft {
	out := make(map[int64]report.AddonCraft, len(t))
	for id, g := range t {
		out[id] = report.AddonCraft{State: g.State, Pct: g.Pct, Crafts: g.Crafts}
	}
	return out
}
