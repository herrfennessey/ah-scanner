package web

import (
	"errors"
	"net/http"
)

// addonData serves the in-game addon's Data.lua, precomputed after each publish.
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
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}
