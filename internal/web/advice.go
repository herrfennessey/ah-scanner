package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/report"
)

// Flips are planned per request from inputs the collector precomputes after each publish, so
// a request only applies the player's gold: no database scans.

type flipsResult struct {
	Flips      []report.Flip                 `json:"flips"`
	Gold       int64                         `json:"gold"`
	Style      report.Style                  `json:"style" jsonschema:"active, casual or away: how often the player comes back, which decides the plays offered"`
	ComputedAt int64                         `json:"computed_at"`
	Confidence string                        `json:"confidence" jsonschema:"early (<3 days of history), fair (<10 days) or good"`
	Funnel     map[string]*report.FlipFunnel `json:"funnel" jsonschema:"per route: how many items each rule rejected"`
	Alliance   string                        `json:"alliance" jsonschema:"tracked, price_only or missing: whether Alliance sales can be judged"`
}

// flipInputs returns the stored inputs, decoding them only when they change.
func (s *Server) flipInputs(ctx context.Context) (*report.FlipInputs, error) {
	t, err := s.Store.FlipCacheTime(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.flipCache != nil && s.flipCache.ComputedAt == t {
		in := s.flipCache
		s.mu.Unlock()
		return in, nil
	}
	s.mu.Unlock()
	if t == 0 {
		return nil, errors.New("flips aren't computed yet: they appear after the collector's first scan")
	}
	v, err, _ := s.group.Do("flips/"+strconv.FormatInt(t, 10), func() (any, error) {
		_, b, err := s.Store.LoadFlipCache(context.WithoutCancel(ctx))
		if err != nil {
			return nil, err
		}
		in := &report.FlipInputs{}
		if err := json.Unmarshal(b, in); err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.flipCache = in
		s.mu.Unlock()
		return in, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*report.FlipInputs), nil
}

// What the Flips page, /api/flips and the MCP flips tool plan with unless asked otherwise: a
// plan never asks you to carry more than 500 units, and a flip must make at least 1g (the
// planner's own floor, 10s, is what the backtest scores).
const (
	defaultMaxUnits  = 500
	defaultMinProfit = 10000 // 1g
)

// readerOptions is what a reader plans with. maxUnits <= 0 means defaultMaxUnits, and it is never
// more. minProfit < 0 means defaultMinProfit; anything under the planner's floor is the floor.
func readerOptions(gold int64, style string, limit int, maxUnits, minProfit int64) report.FlipOptions {
	if maxUnits <= 0 || maxUnits > defaultMaxUnits {
		maxUnits = defaultMaxUnits
	}
	if minProfit < 0 {
		minProfit = defaultMinProfit
	}
	minProfit = max(minProfit, report.MinProfitFloor)
	return report.FlipOptions{Gold: gold, Style: report.ParseStyle(style), Limit: limit, MaxUnits: maxUnits, MinProfit: minProfit}
}

func (s *Server) flips(ctx context.Context, gold int64, style string, limit int, maxUnits, minProfit int64) (*flipsResult, error) {
	in, err := s.flipInputs(ctx)
	if err != nil {
		return nil, err
	}
	o := readerOptions(gold, style, limit, maxUnits, minProfit)
	r := o.Style
	f, funnel, gold := report.PlanFlips(in, o)
	if f == nil {
		f = []report.Flip{}
	}
	ally := "missing"
	for _, h := range in.Houses {
		if h.Faction == "alliance" {
			ally = "price_only"
			if h.Tracked {
				ally = "tracked"
			}
		}
	}
	return &flipsResult{Flips: f, Gold: gold, Style: r, ComputedAt: in.ComputedAt, Confidence: in.Confidence(), Funnel: funnel, Alliance: ally}, nil
}

// apiFlipsVersion is a cheap poll for the page: the time the flip inputs were last rebuilt.
func (s *Server) apiFlipsVersion(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.FlipCacheTime(r.Context())
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, map[string]int64{"computed_at": t})
}

func (s *Server) apiFlips(w http.ResponseWriter, r *http.Request) {
	gold, _ := strconv.ParseFloat(r.URL.Query().Get("gold"), 64)
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		limit = 15
	}
	start := time.Now()
	maxUnits, _ := strconv.ParseInt(r.URL.Query().Get("max_units"), 10, 64)
	minProfit := int64(-1) // absent or unreadable: the default
	if v, err := strconv.ParseFloat(r.URL.Query().Get("min_profit"), 64); err == nil && v >= 0 {
		minProfit = int64(v * 10000)
	}
	res, err := s.flips(r.Context(), int64(gold*10000), styleParam(r), max(1, min(limit, 100)), maxUnits, minProfit)
	if err != nil {
		fail(w, 503, err)
		return
	}
	w.Header().Set("Server-Timing", "plan;dur="+strconv.FormatInt(time.Since(start).Milliseconds(), 10))
	writeJSON(w, res)
}

// styleParam reads ?style=, or the old ?risk= (low, medium, high map to away, casual, active).
func styleParam(r *http.Request) string {
	if v := r.URL.Query().Get("style"); v != "" {
		return v
	}
	return r.URL.Query().Get("risk")
}
