package web

import (
	"errors"
	"net/http"

	"quotes/internal/store"
)

// landingView backs the landing page: the quote of the day plus links out to
// the rest of the site (every page is reachable from here).
type landingView struct {
	baseView
	Quote *store.Quote // nil when there are no quotes yet
}

// handleLanding shows the landing page: the deterministic quote of the day,
// stable within a day (seed = today's ISO date hashed over the quote count,
// see store.DailyQuote) and changing at midnight.
//
// The full list used to live at /; those urls — /?speaker=…&q=…, old
// bookmarks — now 301-redirect to the same params on /quotes (permanent: the
// list is not coming back to /). Bare / (no query) is the landing.
func (s *Server) handleLanding(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		http.Redirect(w, r, "/quotes?"+r.URL.RawQuery, http.StatusMovedPermanently)
		return
	}
	q, err := s.store.DailyQuote(today())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	v := landingView{baseView: newBase(r)}
	if err == nil {
		v.Quote = &q
	}
	s.render(w, http.StatusOK, "landing", "layout.html", v)
}
