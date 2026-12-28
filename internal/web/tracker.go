package web

// The Tracker page: sets the player buys piece by piece. The judging is in internal/buylist. These
// are the server's only writes; like the rest of the UI they have no login, so keep the port on the
// local network.

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/buylist"
)

type trackerView struct {
	Lists  []buylist.View `json:"lists"`
	Decks  []buylist.Deck `json:"decks"`  // one-click starts
	Alerts bool           `json:"alerts"` // a push address is configured
}

// buyHouses are the houses the player can buy on.
func (s *Server) buyHouses(ctx context.Context) ([]buylist.House, error) {
	hs, err := s.houseList(ctx)
	if err != nil {
		return nil, err
	}
	var out []buylist.House
	for _, h := range hs {
		if !h.ViewOnly && h.Tracked {
			out = append(out, buylist.House{ID: h.ID, Faction: h.Faction, Cut: h.Cut})
		}
	}
	return out, nil
}

// apiTrackerSearch finds items to track by name (?q=), listed now or not. &new=1 is for starting a list, which
// can also be for a craft that comes with random suffixes.
func (s *Server) apiTrackerSearch(w http.ResponseWriter, r *http.Request) {
	houses, err := s.buyHouses(r.Context())
	if err != nil {
		fail(w, 500, err)
		return
	}
	hits, err := buylist.Search(r.Context(), s.Store.DB, houses, r.URL.Query().Get("q"), r.URL.Query().Get("new") == "1")
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, map[string]any{"rows": hits})
}

func (s *Server) apiTracker(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	houses, err := s.buyHouses(ctx)
	if err != nil {
		fail(w, 500, err)
		return
	}
	lists, err := buylist.All(ctx, s.Store.DB)
	if err != nil {
		fail(w, 500, err)
		return
	}
	views, err := buylist.Price(ctx, s.Store.DB, houses, lists, time.Now())
	if err != nil {
		fail(w, 500, err)
		return
	}
	decks, err := buylist.Decks(ctx, s.Store.DB)
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, trackerView{Lists: views, Decks: decks, Alerts: s.Cfg.Alert.URL != ""})
}

// apiTrackerCreate starts a list for an item: {"item": 19228}.
func (s *Server) apiTrackerCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Item int64 `json:"item"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	l, err := buylist.New(r.Context(), s.Store.DB, in.Item)
	if err == nil {
		l.ID, err = buylist.Create(r.Context(), s.Write, l)
	}
	if err != nil {
		failList(w, err)
		return
	}
	writeJSON(w, map[string]int64{"id": l.ID})
}

// apiTrackerChange changes only the fields sent: name, hours, quiet, set (add one item, or change the fields sent of it)
// or remove (an item id).
func (s *Server) apiTrackerChange(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 404, buylist.ErrNotFound)
		return
	}
	var in struct {
		Name   *string         `json:"name"`
		Hours  *int            `json:"hours"`
		Quiet  *bool           `json:"quiet"`
		Set    *buylist.Change `json:"set"`
		Remove int64           `json:"remove"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	err = buylist.Update(r.Context(), s.Write, id, func(l *buylist.List) error {
		if in.Name != nil {
			l.Name = *in.Name
		}
		if in.Hours != nil {
			l.Hours = *in.Hours
		}
		if in.Quiet != nil {
			l.Quiet = *in.Quiet
		}
		if in.Set != nil {
			l.Apply(*in.Set)
		}
		if in.Remove != 0 {
			l.Remove(in.Remove)
		}
		return nil
	})
	if err != nil {
		failList(w, err)
		return
	}
	writeJSON(w, map[string]int64{"id": id})
}

func (s *Server) apiTrackerDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 404, buylist.ErrNotFound)
		return
	}
	if err := buylist.Delete(r.Context(), s.Write, id); err != nil {
		failList(w, err)
		return
	}
	writeJSON(w, map[string]int64{"id": id})
}

// readJSON decodes a small JSON body. Insisting on the content type makes a browser ask before
// another site may send one, and that is never granted.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send application/json"))
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		fail(w, 400, err)
		return false
	}
	return true
}

func failList(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, buylist.ErrNotFound):
		fail(w, 404, err)
	case errors.Is(err, buylist.ErrInvalid):
		fail(w, 400, err)
	default:
		fail(w, 500, err)
	}
}
