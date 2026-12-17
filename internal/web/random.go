package web

import (
	"errors"
	"net/http"

	"quotes/internal/store"
)

// randomView backs the random-quote page: one rolled quote plus the
// "another →" re-roll controls.
type randomView struct {
	baseView
	Quote *store.Quote // nil when there are no quotes yet
}

// handleRandom shows one uniformly random quote (store.RandomQuote — a
// crypto/rand index over the quote count). The "another →" button rolls
// again in place: htmx requests get just the #random-quote fragment for the
// outerHTML swap, browsers get the full page (the plain link underneath
// re-rolls the old-fashioned way, so no-js still works).
func (s *Server) handleRandom(w http.ResponseWriter, r *http.Request) {
	q, err := s.store.RandomQuote()
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	v := randomView{baseView: newBase(r)}
	if err == nil {
		v.Quote = &q
	}
	if isHTMX(r) {
		s.render(w, http.StatusOK, "random", "randomfragment", v)
		return
	}
	s.render(w, http.StatusOK, "random", "layout.html", v)
}
