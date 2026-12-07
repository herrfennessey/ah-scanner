package collector

import (
	"context"
	"fmt"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/report"
)

// RefreshAddon rebuilds the in-game addon's data file and stores it for the web server.
func (c *Collector) RefreshAddon(ctx context.Context) error {
	start := time.Now()
	d, err := report.BuildAddonData(ctx, c.Store, c.FlipHouses(), c.Cfg.DepositRate, c.Cfg.AmbiguousWeight, start)
	if err != nil {
		return fmt.Errorf("addon data: %w", err)
	}
	b := d.Lua()
	if err := c.Store.SaveAddonCache(ctx, d.Generated, b); err != nil {
		return fmt.Errorf("addon cache: %w", err)
	}
	c.Log.Info("addon refreshed", "items", len(d.Items), "bytes", len(b), "took", time.Since(start).Round(time.Millisecond))
	return nil
}
