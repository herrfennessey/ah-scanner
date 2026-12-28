package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/report"
	"github.com/herrfennessey/ah-scanner/internal/rollup"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

// FlipHouses maps the resolved houses to what the flip planner needs.
func (c *Collector) FlipHouses() []report.FlipHouse {
	var out []report.FlipHouse
	for _, h := range c.Houses {
		out = append(out, report.FlipHouse{ID: h.ID, Faction: h.Faction, Cut: h.Cut, DepositMult: h.Deposit, ViewOnly: h.ViewOnly, Tracked: !h.PriceOnly})
	}
	return out
}

// HordeHouse is the tracked Horde house, or 0. Crafting materials are bought there.
func (c *Collector) HordeHouse() int64 {
	for _, h := range c.Houses {
		if h.Faction == "horde" && !h.ViewOnly && !h.PriceOnly {
			return h.ID
		}
	}
	return 0
}

// RefreshAfterPublish brings today's daily rows up to date and precomputes the flip inputs and
// the addon file, so the pages and MCP answer instantly from fresh data. Runs after every batch
// with new data.
func (c *Collector) RefreshAfterPublish(ctx context.Context) error {
	start := time.Now()
	c.alertBargains(ctx, start) // first: a cheap card is often gone within the hour
	local := start.In(rollup.Berlin)
	if _, err := rollup.Range(ctx, c.Store.DB, local, local, rollup.Options{AmbiguousWeight: c.Cfg.AmbiguousWeight}); err != nil {
		return fmt.Errorf("rollup: %w", err)
	}
	// One pass over the evidence for every item with sales: the addon's deal limits use it all, the
	// flips the items listed under their value (identical to BuildFlipInputs).
	deals, err := report.BuildDealInputs(ctx, c.Store, c.FlipHouses(), c.Cfg.DepositRate, time.Now())
	if err != nil {
		return fmt.Errorf("flip inputs: %w", err)
	}
	c.alertResets(ctx, deals, time.Now()) // first: a dump is often gone within the hour
	in := deals.FlipSubset()
	b, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("flip inputs: %w", err)
	}
	if err := c.Store.SaveFlipCache(ctx, in.ComputedAt, b); err != nil {
		return fmt.Errorf("flip cache: %w", err)
	}
	days := max(0, c.Cfg.FlipHistoryDays)
	if days > 0 {
		// Kept per scan so the backtest replays what the planner saw instead of rebuilding it.
		if err := c.Store.SaveFlipHistory(ctx, in.ComputedAt, store.FlipHistoryLive, report.InputsVersion, report.CompressInputs(b)); err != nil {
			return fmt.Errorf("flip history: %w", err)
		}
	}
	// Pruned even at 0 days, so turning the history off drops what was kept.
	cutoff := in.ComputedAt - int64(days)*86400
	if days == 0 {
		cutoff = in.ComputedAt + 1
	}
	if _, err := c.Store.PruneFlipHistory(ctx, cutoff); err != nil {
		return fmt.Errorf("flip history: %w", err)
	}
	c.Log.Info("flips refreshed", "items", len(in.Items), "bytes", len(b), "took", time.Since(start).Round(time.Millisecond))
	// Like the addon file, the craft history and verdicts are side products: a failure is only logged.
	if house := c.HordeHouse(); house != 0 {
		cs := time.Now()
		now := time.Now()
		// The materials' cost history, for the Professions page.
		if _, err := RefreshCraft(ctx, c.Store, c.Cfg.Craft, house, now, c.Cfg.AuctionRetentionDays); err != nil {
			c.Log.Error("craft refresh", "err", err)
		}
		var err error
		if c.crafts, err = CraftSignals(ctx, c.Store, c.FlipHouses(), c.Cfg.DepositRate, house, now); err != nil {
			c.crafts = nil // never leave an old verdict in a fresh addon file
			c.Log.Error("craft verdicts", "err", err)
		} else {
			c.Log.Info("craft refreshed", "products", len(c.crafts), "took", time.Since(cs).Round(time.Millisecond))
		}
	}
	// The addon file is a side product: a failure is only logged.
	if err := c.RefreshAddon(ctx, deals); err != nil {
		c.Log.Error("addon refresh", "err", err)
	}
	return nil
}

// refresh runs RefreshAfterPublish from the collect loops, where a failure is only logged.
func (c *Collector) refresh(ctx context.Context) {
	if err := c.RefreshAfterPublish(ctx); err != nil {
		c.Log.Error("refresh after publish", "err", err)
	}
}
