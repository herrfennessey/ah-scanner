package collector

import (
	"context"
	"fmt"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/profession"
	"github.com/herrfennessey/ah-scanner/internal/report"
)

// RefreshAddon rebuilds the in-game addon's data file and stores it for the web server. deals: the
// deal inputs built for this refresh (nil builds them).
func (c *Collector) RefreshAddon(ctx context.Context, deals *report.FlipInputs) error {
	start := time.Now()
	at := start
	if deals != nil {
		at = time.Unix(deals.ComputedAt, 0)
	}
	if c.stats == nil {
		c.stats = report.NewStatsCache()
	}
	d, err := report.BuildAddonData(ctx, c.Store, c.FlipHouses(), c.Cfg.DepositRate, c.Cfg.AmbiguousWeight, at, deals, c.stats)
	if err != nil {
		return fmt.Errorf("addon data: %w", err)
	}
	d.Crafts = AddonCrafts(c.crafts, at)
	if h := c.SupplyHouse(); h != 0 {
		d.SellOn(h, profession.Products()) // crafts hardly ever sell on Blackwater
	}
	b := d.Lua()
	if err := c.Store.SaveAddonCache(ctx, d.Generated, b); err != nil {
		return fmt.Errorf("addon cache: %w", err)
	}
	c.Log.Info("addon refreshed", "items", len(d.Items), "bytes", len(b), "took", time.Since(start).Round(time.Millisecond))
	return nil
}
