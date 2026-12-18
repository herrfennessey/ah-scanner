package collector

import (
	"context"
	"fmt"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/report"
)

const (
	resetFresh = 15 * time.Minute // older scans aren't worth an alert: dumps sell within the hour
	resetQuiet = 12 * time.Hour   // one alert per item in this long
	resetMax   = 3                // alerts a scan
)

// alertResets pushes the price resets in the newest commodity scan of the Horde house (the only one
// they were tested on). A side product: failures are only logged.
func (c *Collector) alertResets(ctx context.Context, in *report.FlipInputs, now time.Time) {
	if c.Cfg.Alert.URL == "" || !c.Cfg.Alert.Resets {
		return
	}
	for _, h := range in.Houses {
		if h.Faction != "horde" || h.ViewOnly || !h.Tracked {
			continue
		}
		var scan int64
		err := c.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(fetched_at),0) FROM snapshot WHERE house_id=? AND kind='commodity'`, h.ID).Scan(&scan)
		if err != nil {
			c.Log.Error("reset alerts", "err", err)
			return
		}
		if now.Sub(time.Unix(scan, 0)) > resetFresh {
			return
		}
		r, err := report.FindResets(ctx, c.Store, in, h, now, report.ResetOptions{MinProfit: int64(c.Cfg.Alert.ResetMinGold * 10000)})
		if err != nil {
			c.Log.Error("reset alerts", "err", err)
			return
		}
		c.sendResets(ctx, r, now)
	}
}

func (c *Collector) sendResets(ctx context.Context, rs []report.Reset, now time.Time) {
	if c.resets == nil {
		c.resets = map[int64]time.Time{}
	}
	tried := 0 // failed sends count too: a dead endpoint costs a timeout each
	for _, r := range rs {
		if at, ok := c.resets[r.Item]; ok && now.Sub(at) < resetQuiet {
			continue
		}
		if tried == resetMax {
			return
		}
		tried++
		err := c.push(ctx, Push{Title: "Buy out: " + r.Name, Priority: 4, Tags: []string{"moneybag"}, Page: fmt.Sprintf("#/item/%d", r.Item),
			Body: fmt.Sprintf("Buy all %d at %s or less on Horde (%s), then relist at %s: about %s profit if they all sell.\nBuyers took %d at that price or more in the last 12 hours (%d purchases): about %d hours to sell them all at that pace. Skip it if most of the cheap ones are gone.",
				r.Units, report.Gold(r.BuyUpTo), report.Gold(r.Cost), report.Gold(r.SellAt), report.Gold(r.Profit), r.Paid12, r.Bought12, r.Hours)})
		if err != nil {
			c.Log.Warn("reset alert not delivered, will retry after the next scan", "item", r.Name, "err", err)
			continue
		}
		c.resets[r.Item] = now
		c.Log.Info("reset alert", "item", r.Name, "units", r.Units, "buy_up_to", r.BuyUpTo, "sell_at", r.SellAt, "profit", r.Profit)
	}
}
