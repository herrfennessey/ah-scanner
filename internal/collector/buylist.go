package collector

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/buylist"
	"github.com/herrfennessey/ah-scanner/internal/report"
)

const (
	bargainFresh = 15 * time.Minute // older prices aren't worth a push
	bargainQuiet = 6 * time.Hour    // one push per item in this long...
	bargainDrop  = 0.90             // ...unless it falls this far under the price last pushed
	bargainFails = 2                // failed pushes a scan: a dead endpoint costs a timeout each
)

type bargain struct {
	at    time.Time
	price int64
}

// alertBargains pushes what the player still needs (the Tracker page's lists) and can buy at or
// under its usual price right now, one push per list. A side product: failures are only logged.
func (c *Collector) alertBargains(ctx context.Context, now time.Time) {
	if c.Cfg.Alert.URL == "" {
		return
	}
	lists, err := buylist.All(ctx, c.Store.DB)
	if err != nil {
		c.Log.Error("tracker alerts", "err", err)
		return
	}
	var houses []buylist.House
	for _, h := range c.Houses {
		if !h.ViewOnly && !h.PriceOnly {
			houses = append(houses, buylist.House{ID: h.ID, Faction: h.Faction, Cut: h.Cut})
		}
	}
	n := 0
	for _, l := range lists {
		if !l.Quiet {
			lists[n] = l
			n++
		}
	}
	if n == 0 || len(houses) == 0 {
		return
	}
	views, err := buylist.Price(ctx, c.Store.DB, houses, lists[:n], now)
	if err != nil {
		c.Log.Error("tracker alerts", "err", err)
		return
	}
	failed := 0
	for _, v := range views {
		if err := c.sendBargains(ctx, v, now); err != nil {
			if failed++; failed == bargainFails {
				return // the rest is retried after the next scan
			}
		}
	}
}

// sendBargains pushes one list's new bargains. An undelivered one is logged and returned.
func (c *Collector) sendBargains(ctx context.Context, v buylist.View, now time.Time) error {
	if c.bargains == nil {
		c.bargains = map[[2]int64]bargain{}
	}
	var fresh []buylist.Row
	for _, r := range v.Rows {
		left := r.Need - r.Have
		if left <= 0 || r.Ready*4 < left || r.Ready == 0 { // a few of many isn't worth a trip
			continue
		}
		// The cheapest listing may be on a house not scanned lately while the other just got cheap.
		asOf := r.AsOf
		for _, o := range r.Offers {
			asOf = max(asOf, o.AsOf)
		}
		if now.Sub(time.Unix(asOf, 0)) > bargainFresh {
			continue
		}
		if b, ok := c.bargains[[2]int64{v.ID, r.Item.Item}]; ok && now.Sub(b.at) < bargainQuiet && float64(r.Best) > bargainDrop*float64(b.price) {
			continue
		}
		fresh = append(fresh, r)
	}
	if len(fresh) == 0 {
		return nil
	}
	var names, lines []string
	for _, r := range fresh {
		names = append(names, r.Name)
		line := fmt.Sprintf("%s: %s on %s", r.Name, report.Gold(r.Best), houseName(r.Where))
		if r.Need > 1 { // they can be spread over both houses
			var at []string
			for _, o := range r.Offers {
				at = append(at, fmt.Sprintf("%d on %s up to %s", o.Units, houseName(o.Faction), report.Gold(o.UpTo)))
			}
			line = fmt.Sprintf("%s: %d of the %d you need, %s", r.Name, r.Ready, r.Need-r.Have, strings.Join(at, ", "))
		}
		lines = append(lines, fmt.Sprintf("%s (usually %s)", line, report.Gold(r.Usual)))
	}
	title := "Buy now: " + names[0]
	if len(names) > 1 {
		title += fmt.Sprintf(" and %d more", len(names)-1)
	}
	body := fmt.Sprintf("%s\n%s: %d of %d still to get.", strings.Join(lines, "\n"), v.Name, v.Remaining, len(v.Rows))
	if err := c.push(ctx, Push{Title: title, Priority: 4, Tags: []string{"shopping_cart"}, Page: "#/tracker", Body: body}); err != nil {
		c.Log.Warn("tracker alert not delivered, will retry after the next scan", "list", v.Name, "err", err)
		return err
	}
	for _, r := range fresh {
		c.bargains[[2]int64{v.ID, r.Item.Item}] = bargain{now, r.Best}
	}
	c.Log.Info("tracker alert", "list", v.Name, "items", len(fresh))
	return nil
}

func houseName(faction string) string {
	if faction == "" {
		return "the auction house"
	}
	return strings.ToUpper(faction[:1]) + faction[1:]
}
