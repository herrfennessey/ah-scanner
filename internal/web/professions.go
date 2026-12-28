package web

// The Professions page: every recipe of a profession, costed from Horde materials and priced on
// each tradeable house. The pricing is in internal/profession.

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/orderbook"
	"github.com/herrfennessey/ah-scanner/internal/profession"
)

// maxMinProfit bounds the minimum profit (100,000g), far above any craft and far below overflow.
const maxMinProfit = 1_000_000_000

type professionInfo struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Recipes int    `json:"recipes"`
	// MinProfit is the default minimum profit per craft, in copper.
	MinProfit int64 `json:"min_profit"`
}

type professionView struct {
	Profession   string                       `json:"profession"`
	Name         string                       `json:"name"`
	ClientBuild  string                       `json:"client_build"`
	APIBuild     string                       `json:"api_build"`
	Houses       []profession.HouseInfo       `json:"houses"`
	DepositHours int                          `json:"deposit_hours"`
	DepositRate  float64                      `json:"deposit_rate"` // of vendor price, before the house multiplier
	Min          int64                        `json:"min"`          // profit a craft must make, copper
	Recovery     profession.Odds              `json:"recovery"`     // how often a dipped price came back
	AsOf         int64                        `json:"as_of"`
	Rows         []profession.Row             `json:"rows"`
	Items        map[int64]orderbook.ItemInfo `json:"items"`
}

// apiProfessions lists the professions with a catalogue, or prices one (?prof=leatherworking,
// optional &min= profit per craft, in copper).
func (s *Server) apiProfessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.URL.Query().Get("prof")
	if key == "" {
		var out []professionInfo
		for _, p := range profession.All() {
			out = append(out, professionInfo{p.Key, p.Name, len(p.Recipes), profession.DefaultMinProfit(p.Key)})
		}
		writeJSON(w, out)
		return
	}
	p, ok := profession.Find(key)
	if !ok {
		fail(w, 404, errUnknown("profession", key))
		return
	}
	least := profession.DefaultMinProfit(p.Key)
	if t := r.URL.Query().Get("min"); t != "" {
		v, err := strconv.ParseInt(t, 10, 64)
		if err != nil || v < 0 || v > maxMinProfit {
			fail(w, 400, errUnknown("min", t))
			return
		}
		least = v
	}
	mats, err := s.houseByName(ctx, "horde")
	if err != nil {
		fail(w, 500, err)
		return
	}
	hs, err := s.houseList(ctx)
	if err != nil {
		fail(w, 500, err)
		return
	}
	// Tradeable houses that track sales, materials house first; windows end at the newest scan.
	var houses []profession.HouseInfo
	var newest int64
	for _, h := range append([]House{mats}, hs...) {
		if h.ViewOnly || !h.Tracked || (len(houses) > 0 && h.ID == mats.ID) {
			continue
		}
		houses = append(houses, profession.HouseInfo{ID: h.ID, Name: h.Name, Faction: h.Faction, Cut: h.Cut, DepositMult: h.depositMult})
		newest = max(newest, h.LastScan)
	}
	if newest == 0 {
		newest = time.Now().Unix()
	}
	// The cache is keyed by snapshot id: two feeds can share a fetched_at second.
	var gen int64
	if err := s.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM snapshot`).Scan(&gen); err != nil {
		fail(w, 500, err)
		return
	}
	m, houses, err := s.professionMarket(ctx, p, mats.ID, houses, newest, gen)
	if err != nil {
		fail(w, 500, err)
		return
	}
	tm, err := s.craftTimings(ctx, mats.ID)
	if err != nil {
		fail(w, 500, err)
		return
	}
	o := profession.Opts{Houses: houses, DepositRate: s.Cfg.DepositRate, MinProfit: least}
	rows := profession.Rows(p, m, o)
	profession.ApplyTiming(rows, tm)
	writeJSON(w, professionView{
		Profession: p.Key, Name: p.Name, ClientBuild: profession.ClientBuild, APIBuild: profession.APIBuild,
		Houses: houses, DepositHours: 8, DepositRate: s.Cfg.DepositRate, Min: least, Recovery: profession.RecoveryOdds(p.Key), AsOf: newest,
		Rows: rows, Items: m.Info,
	})
}

// profCached is a profession's loaded market as of one scan. Loading reads a week of purchases on
// every house (seconds on production data); pricing it (Rows) is instant, so a new minimum re-prices
// from the cache.
type profCached struct {
	gen    int64 // MAX(snapshot.id) it was loaded at
	m      *profession.Market
	houses []profession.HouseInfo
}

func (s *Server) professionMarket(ctx context.Context, p profession.Profession, mats int64, houses []profession.HouseInfo, newest, gen int64) (*profession.Market, []profession.HouseInfo, error) {
	s.mu.Lock()
	c, ok := s.profCache[p.Key]
	s.mu.Unlock()
	if ok && c.gen == gen {
		return c.m, c.houses, nil
	}
	// One load per profession and scan, however many requests arrive while it runs.
	v, err, _ := s.group.Do(fmt.Sprintf("profession:%s:%d", p.Key, gen), func() (any, error) {
		m, hs, err := profession.Load(context.WithoutCancel(ctx), s.Store.DB, p, mats, houses, time.Unix(newest, 0))
		if err != nil {
			return nil, err
		}
		c := profCached{gen, m, hs}
		s.mu.Lock()
		if s.profCache == nil {
			s.profCache = map[string]profCached{}
		}
		s.profCache[p.Key] = c
		s.mu.Unlock()
		return c, nil
	})
	if err != nil {
		return nil, nil, err
	}
	c = v.(profCached)
	return c.m, c.houses, nil
}

// craftCached is the craft signal as of the newest craft history point (the collector writes one
// after each scan, so the snapshot generation would go stale before it lands).
type craftCached struct {
	last int64
	t    map[int64]profession.Timing
}

// craftTimings reads the last 4 days of batch costs on the materials house and judges each
// recipe at the newest point.
func (s *Server) craftTimings(ctx context.Context, house int64) (map[int64]profession.Timing, error) {
	last, err := s.Store.LastCraftPoint(ctx, house)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	c := s.craftCache
	s.mu.Unlock()
	if c.t != nil && c.last == last {
		return c.t, nil
	}
	ps, err := s.Store.CraftPoints(ctx, house, last-4*86400+1)
	if err != nil {
		return nil, err
	}
	t, err := profession.Timings(ps, s.Cfg.Craft.BatchFor)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.craftCache = craftCached{last, t}
	s.mu.Unlock()
	return t, nil
}

type unknownErr struct{ what, v string }

func (e unknownErr) Error() string { return "unknown " + e.what + " " + strconv.Quote(e.v) }

func errUnknown(what, v string) error { return unknownErr{what, v} }
