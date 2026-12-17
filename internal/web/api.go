// json api for curl/scripts and the llm import (see plan.md): no auth —
// the domain lives inside the vpn. All responses are json; errors come back
// as {"error": "…"} with a real status. POST /api/quotes accepts one quote
// object or an array, and ?dedupe=true makes import retries safe.
package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"quotes/internal/store"
)

// maxAPIBody caps api request bodies. Imports are chunked, so 8 mb is far
// beyond plenty.
const maxAPIBody = 8 << 20

// apiQuoteInput is one quote as posted to the api: date, optional context,
// ordered lines, and the optional acting user.
type apiQuoteInput struct {
	Date    string       `json:"date"`
	Context string       `json:"context,omitempty"`
	Lines   []store.Line `json:"lines"`
	User    string       `json:"user,omitempty"`
}

// quote converts the input into a store quote (date/context trimmed; the
// store's normalize renumbers line positions).
func (in apiQuoteInput) quote() store.Quote {
	return store.Quote{
		Date:    strings.TrimSpace(in.Date),
		Context: strings.TrimSpace(in.Context),
		Lines:   in.Lines,
	}
}

// user picks the acting user for an api write: the body's user field when it
// names a real user, else the "who's adding?" cookie, else adam.
func (in apiQuoteInput) user(r *http.Request) string {
	if u := strings.TrimSpace(in.User); u != "" {
		for _, known := range store.Users {
			if u == known {
				return u
			}
		}
	}
	return userFromRequest(r)
}

// apiSpeakers handles GET /api/speakers — the list an import script matches
// and normalizes speaker names against.
func (s *Server) apiSpeakers(w http.ResponseWriter, r *http.Request) {
	speakers, err := s.store.ListSpeakers()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "list speakers: %v", err)
		return
	}
	if speakers == nil {
		speakers = []store.Speaker{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"speakers": speakers})
}

// apiListQuotes handles GET /api/quotes?speaker=&from=&to=&q=&limit=&offset=
// — the same filters as the ui (fts5 trigram search included).
func (s *Server) apiListQuotes(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query()
	f := store.Filter{
		Speaker: strings.TrimSpace(p.Get("speaker")),
		From:    strings.TrimSpace(p.Get("from")),
		To:      strings.TrimSpace(p.Get("to")),
		Query:   strings.TrimSpace(p.Get("q")),
	}
	for _, d := range []string{f.From, f.To} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				apiError(w, http.StatusBadRequest, "from/to must be yyyy-mm-dd")
				return
			}
		}
	}
	limit := 50
	if v := p.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			apiError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		if n > 200 {
			n = 200
		}
		limit = n
	}
	offset := 0
	if v := p.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			apiError(w, http.StatusBadRequest, "offset must be a non-negative number")
			return
		}
		offset = n
	}

	total, err := s.store.CountQuotes(f)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "count quotes: %v", err)
		return
	}
	quotes, err := s.store.ListQuotes(f, limit, offset)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "list quotes: %v", err)
		return
	}
	if quotes == nil {
		quotes = []store.Quote{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":  total,
		"limit":  limit,
		"offset": offset,
		"quotes": quotes,
	})
}

// apiCreateQuotes handles POST /api/quotes: one quote object or an array.
// ?dedupe=true skips quotes whose exact content already exists — including
// an earlier item of the same request — so llm-import retries never
// double-add anything. Every item is validated before anything is written;
// one bad item fails the whole request and nothing half-lands.
func (s *Server) apiCreateQuotes(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxAPIBody))
	if err != nil {
		apiError(w, http.StatusBadRequest, "read body: %v", err)
		return
	}
	var inputs []apiQuoteInput
	if isArrayJSON(raw) {
		if err := json.Unmarshal(raw, &inputs); err != nil {
			apiError(w, http.StatusBadRequest, "invalid quotes array: %v", err)
			return
		}
	} else {
		var in apiQuoteInput
		if err := json.Unmarshal(raw, &in); err != nil {
			apiError(w, http.StatusBadRequest, "invalid quote: %v", err)
			return
		}
		inputs = []apiQuoteInput{in}
	}
	if len(inputs) == 0 {
		apiError(w, http.StatusBadRequest, "no quotes in request")
		return
	}
	for i, in := range inputs {
		q := in.quote()
		if err := store.Validate(&q); err != nil {
			apiError(w, http.StatusUnprocessableEntity, "quotes[%d]: %v", i, err)
			return
		}
	}

	dedupe := isTrue(r.URL.Query().Get("dedupe"))
	created := []store.Quote{}
	skipped := []store.Quote{}
	for i, in := range inputs {
		q := in.quote()
		if dedupe {
			id, err := s.store.FindDuplicate(&q)
			if err != nil {
				apiError(w, http.StatusInternalServerError, "dedupe check quotes[%d]: %v", i, err)
				return
			}
			if id != 0 {
				existing, err := s.store.GetQuote(id)
				if err != nil {
					apiError(w, http.StatusInternalServerError, "load duplicate quotes[%d]: %v", i, err)
					return
				}
				skipped = append(skipped, existing)
				continue
			}
		}
		if err := s.store.CreateQuote(&q, in.user(r)); err != nil {
			apiError(w, http.StatusInternalServerError, "create quotes[%d]: %v", i, err)
			return
		}
		created = append(created, q)
	}

	code := http.StatusOK
	if len(created) > 0 {
		code = http.StatusCreated
	}
	writeJSON(w, code, map[string]any{"created": created, "skipped": skipped})
}

// apiGetQuote handles GET /api/quotes/{id}.
func (s *Server) apiGetQuote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		apiError(w, http.StatusNotFound, "quote not found")
		return
	}
	q, err := s.store.GetQuote(id)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "quote %d not found", id)
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "get quote: %v", err)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

// apiUpdateQuote handles PUT /api/quotes/{id} — same body as POST; the whole
// content (date, context, lines) is replaced.
func (s *Server) apiUpdateQuote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		apiError(w, http.StatusNotFound, "quote not found")
		return
	}
	var in apiQuoteInput
	if err := json.NewDecoder(io.LimitReader(r.Body, maxAPIBody)).Decode(&in); err != nil {
		apiError(w, http.StatusBadRequest, "invalid quote: %v", err)
		return
	}
	q := in.quote()
	q.ID = id
	if err := store.Validate(&q); err != nil {
		apiError(w, http.StatusUnprocessableEntity, "%v", err)
		return
	}
	if err := s.store.UpdateQuote(&q, in.user(r)); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			apiError(w, http.StatusNotFound, "quote %d not found", id)
			return
		}
		apiError(w, http.StatusInternalServerError, "update quote: %v", err)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

// apiDeleteQuote handles DELETE /api/quotes/{id}. The full content stays
// recoverable in the revisions log.
func (s *Server) apiDeleteQuote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		apiError(w, http.StatusNotFound, "quote not found")
		return
	}
	if err := s.store.DeleteQuote(id, userFromRequest(r)); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			apiError(w, http.StatusNotFound, "quote %d not found", id)
			return
		}
		apiError(w, http.StatusInternalServerError, "delete quote: %v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// writeJSON writes v as a json response with the given status.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api write: %v", err)
	}
}

// apiError writes {"error": msg} with the given status.
func apiError(w http.ResponseWriter, code int, format string, args ...any) {
	writeJSON(w, code, map[string]string{"error": fmt.Sprintf(format, args...)})
}

// isArrayJSON reports whether the json payload is an array (vs an object) —
// POST accepts one quote or many.
func isArrayJSON(b []byte) bool {
	for _, c := range b {
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		}
		return c == '['
	}
	return false
}

// isTrue parses a ?flag=true|1 query value.
func isTrue(v string) bool { return v == "true" || v == "1" }
