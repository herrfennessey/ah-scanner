package web

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/buylist"
	"github.com/herrfennessey/ah-scanner/internal/report"
)

// addonData serves the in-game addon's Data.lua, precomputed after each publish, with what's still
// needed for the Tracker's lists as they are now.
func (s *Server) addonData(w http.ResponseWriter, r *http.Request) {
	_, b, err := s.Store.LoadAddonCache(r.Context())
	if err != nil {
		fail(w, 500, err)
		return
	}
	if b == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("no addon data yet"))
		return
	}
	wants, err := s.addonWants(r.Context())
	if err != nil {
		// Without them a sync would empty the shopping list in the game; failing it keeps the old file.
		fail(w, 500, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(report.AppendWants(b, wants))
}

// addonWants is what the Tracker's lists still need, an item on several lists added up.
func (s *Server) addonWants(ctx context.Context) (map[int64]report.AddonWant, error) {
	lists, err := buylist.All(ctx, s.Store.DB)
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	houses, err := s.buyHouses(ctx)
	if err != nil {
		return nil, err
	}
	views, err := buylist.Price(ctx, s.Store.DB, houses, lists, time.Now())
	if err != nil {
		return nil, err
	}
	out := map[int64]report.AddonWant{}
	for _, v := range views {
		for _, r := range v.Rows {
			id := r.Item.Item
			w := out[id]
			w.Name = r.Name
			// Finished lists count here too: the addon takes what you carry off this total, and what
			// you carry may be theirs.
			w.Need += r.Need
			if left := r.Need - r.Have; left > 0 {
				w.Left += left
				if w.For != "" {
					w.For += ", "
				}
				w.For += v.Name
				if r.Usual > 0 && (w.MaxBuy == 0 || r.Usual < w.MaxBuy) { // lists can look back over different windows
					w.MaxBuy = r.Usual
				}
			}
			out[id] = w
		}
	}
	maps.DeleteFunc(out, func(_ int64, w report.AddonWant) bool { return w.Left == 0 })
	return out, nil
}
