package collector

import (
	"context"
	"fmt"
	"strings"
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
	// Points priced with another batch size or costing version would be judged against costs that
	// mean something else: start the history again.
	sig := craftSignature(cfg)
	key := fmt.Sprintf("craft.signature.%d", house)
	old, err := st.Meta(ctx, key)
	if err != nil {
		return nil, err
	}
	if old != sig {
		last = 0
		if err := st.ReplaceCraftPoints(ctx, house, 0, nil); err != nil {
			return nil, fmt.Errorf("craft history reset: %w", err)
		}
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
	if old != sig {
		if err := st.SetMeta(ctx, key, sig); err != nil {
			return nil, err
		}
	}
	if _, err := st.PruneCraftHistory(ctx, house, keep+1); err != nil {
		return nil, fmt.Errorf("craft history: %w", err)
	}
	ps, err := st.CraftPoints(ctx, house, keep+1)
	if err != nil {
		return nil, err
	}
	return profession.Timings(ps, cfg.BatchFor)
}

// craftSignature names what the stored costs were priced with: the costing version and every
// profession's batch size.
func craftSignature(cfg config.Craft) string {
	var b strings.Builder
	fmt.Fprintf(&b, "v%d", profession.CraftVersion)
	for _, p := range profession.All() {
		fmt.Fprintf(&b, " %s=%d", p.Key, cfg.BatchFor(p.Key))
	}
	return b.String()
}

// craftFresh is how old a craft signal may be in the addon file: a stalled Horde feed or a failing
// refresh must not leave "craft now" standing on old prices inside a freshly stamped file.
const craftFresh = 6 * 3600

// AddonCrafts converts the verdicts worth a tooltip line (craft, hold) for the addon file, leaving
// out those judged more than craftFresh before now.
func AddonCrafts(t map[int64]profession.Signal, now time.Time) map[int64]report.AddonCraft {
	out := make(map[int64]report.AddonCraft, len(t))
	for id, g := range t {
		if g.At < now.Unix()-craftFresh {
			continue
		}
		switch g.Verdict {
		case profession.VerdictCraft:
			out[id] = report.AddonCraft{State: g.Verdict, Profit: g.Profit}
		case profession.VerdictHold:
			out[id] = report.AddonCraft{State: g.Verdict, Profit: g.Profit, Recover: g.Recover}
		}
	}
	return out
}

// CraftSignals judges every craftable product as the Professions page does, so the tooltip and the
// page agree. houses: as FlipHouses; mats: the materials house.
func CraftSignals(ctx context.Context, st *store.Store, houses []report.FlipHouse, depositRate float64, mats int64, now time.Time) (map[int64]profession.Signal, error) {
	return profession.Signals(ctx, st.DB, mats, CraftHouses(houses, mats), now, depositRate)
}

// CraftHouses lists the houses a craft is priced on, as the Professions page does: the materials
// house first, then every other house that is tradeable and tracks sales.
func CraftHouses(houses []report.FlipHouse, mats int64) []profession.HouseInfo {
	var first, rest []profession.HouseInfo
	for _, h := range houses {
		if h.ViewOnly || !h.Tracked {
			continue
		}
		hi := profession.HouseInfo{ID: h.ID, Faction: h.Faction, Cut: h.Cut, DepositMult: h.DepositMult}
		if h.ID == mats {
			first = append(first, hi)
		} else {
			rest = append(rest, hi)
		}
	}
	return append(first, rest...)
}
