// Package web serves the htmx ui: quote list, add, edit, delete.
package web

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"quotes/internal/store"
	"quotes/static"
)

//go:embed templates/*.html
var tmplFS embed.FS

// pageSize is how many quotes one list page shows.
const pageSize = 20

// Server renders pages and mutates quotes through the store.
type Server struct {
	store *store.Store
	tmpl  map[string]*template.Template
}

// New parses all templates once. Since they're embedded this can only fail
// at build/test time, never in production.
func New(st *store.Store) (*Server, error) {
	funcs := template.FuncMap{
		"dateFmt":      formatDate,
		"dateFmtMonth": formatDateMonth,
		"dateFmtShort": formatDateShort,
		"dateFmtMY":    formatDateMY,
		"plainFmt":     formatPlain,
		"heClass":      heClass,
		// heDir emits whole attributes (dir/lang) in tag position, where
		// html/template only lets template.HTMLAttr-typed values through
		// verbatim — a plain string would render as ZgotmplZ.
		"heDir": func(v any) template.HTMLAttr { return template.HTMLAttr(heDir(v)) },
	}
	sets := map[string][]string{
		"list":                {"templates/layout.html", "templates/shared.html", "templates/list.html"},
		"quote":               {"templates/layout.html", "templates/shared.html", "templates/quote.html"},
		"form":                {"templates/layout.html", "templates/shared.html", "templates/form.html"},
		"milestones":          {"templates/layout.html", "templates/shared.html", "templates/milestones.html"},
		"milestones-timeline": {"templates/layout.html", "templates/shared.html", "templates/milestones-timeline.html"},
		"milestones-cards":    {"templates/layout.html", "templates/shared.html", "templates/milestones-cards.html"},
		"milestones-journal":  {"templates/layout.html", "templates/shared.html", "templates/milestones-journal.html"},
		"landing":             {"templates/layout.html", "templates/shared.html", "templates/landing.html"},
		"random":              {"templates/layout.html", "templates/shared.html", "templates/random.html"},
		"qa":                  {"templates/layout.html", "templates/shared.html", "templates/qa.html"},
	}
	tmpl := make(map[string]*template.Template, len(sets))
	for name, files := range sets {
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(tmplFS, files...)
		if err != nil {
			return nil, fmt.Errorf("parse %s templates: %w", name, err)
		}
		tmpl[name] = t
	}
	return &Server{store: st, tmpl: tmpl}, nil
}

// Routes builds the http handler with all ui routes (plus /healthz).
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static.FS))))
	// landing: the deterministic quote of the day. the full list lives at
	// /quotes; / with any query params (old bookmarks) redirects there.
	mux.HandleFunc("GET /{$}", s.handleLanding)
	// preset list views: the same list filtered to quotes with ≥1 line by
	// the kid (תום / לואי) — mixed conversations show up too. the path stays
	// in the filter form + pager urls; the speaker dropdown is hidden.
	mux.HandleFunc("GET /quotes", s.handleList("/quotes", ""))
	mux.HandleFunc("GET /tom", s.handleList("/tom", "תום"))
	mux.HandleFunc("GET /louis", s.handleList("/louis", "לואי"))
	mux.HandleFunc("GET /quotes/new", s.handleNew)
	mux.HandleFunc("POST /quotes/new", s.handleCreate)
	mux.HandleFunc("GET /quotes/{id}", s.handleQuote)
	mux.HandleFunc("GET /quotes/{id}/edit", s.handleEdit)
	mux.HandleFunc("POST /quotes/{id}/edit", s.handleUpdate)
	mux.HandleFunc("POST /quotes/{id}/delete", s.handleDelete)
	mux.HandleFunc("GET /milestones", s.handleMilestones)
	mux.HandleFunc("GET /milestones/{kid}", s.handleMilestonesKid)
	// random quote: one rolled quote, "another →" re-rolls it in place
	mux.HandleFunc("GET /random", s.handleRandom)
	// qa report: the audit write-up (embedded qa-report.md) with quote ids
	// linked to edit pages + a stored-versions picker for edited quotes
	mux.HandleFunc("GET /qa", s.handleQA)
	// json api for scripts + the llm import (no auth — vpn only)
	mux.HandleFunc("GET /api/speakers", s.apiSpeakers)
	mux.HandleFunc("GET /api/quotes", s.apiListQuotes)
	mux.HandleFunc("POST /api/quotes", s.apiCreateQuotes)
	mux.HandleFunc("GET /api/quotes/{id}", s.apiGetQuote)
	mux.HandleFunc("PUT /api/quotes/{id}", s.apiUpdateQuote)
	mux.HandleFunc("DELETE /api/quotes/{id}", s.apiDeleteQuote)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	return mux
}

// render executes the named template of the named set ("list", "quote",
// "form", "milestones", "landing") with the given status code.
func (s *Server) render(w http.ResponseWriter, code int, set, tmplName string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := s.tmpl[set].ExecuteTemplate(w, tmplName, data); err != nil {
		// headers and part of the body are already written; just log.
		log.Printf("render %s/%s: %v", set, tmplName, err)
	}
}

// isHTMX reports whether the request came from htmx, in which case handlers
// render just the fragment instead of a full page.
func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// userFromRequest picks the "who's adding?" user from the cookie, defaulting
// to adam. The domain is vpn-only, so there is no auth beyond this.
func userFromRequest(r *http.Request) string {
	if c, err := r.Cookie("user"); err == nil {
		for _, u := range store.Users {
			if u == c.Value {
				return c.Value
			}
		}
	}
	return "adam"
}

// newBase is the data the navbar needs on every page.
func newBase(r *http.Request) baseView {
	return baseView{User: userFromRequest(r), Users: store.Users}
}

// clock is the package's time source — a var so tests can pin "today" (the
// landing pick and the add-form default date depend on it).
var clock = time.Now

// today is the default value for the date field on the add form, and the seed
// for the quote of the day (host tz ISO date).
func today() string { return clock().Format("2006-01-02") }

// formatDate renders an ISO date like the example in prompt.md:
// "sunday 12th december 2025" (lowercase english, computed weekday).
func formatDate(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso // not a real date; show it raw rather than nothing
	}
	return fmt.Sprintf("%s %d%s %s %d",
		strings.ToLower(t.Weekday().String()),
		t.Day(), ordinal(t.Day()),
		strings.ToLower(t.Month().String()),
		t.Year(),
	)
}

// formatDateMonth renders an ISO date as "march 2023" — the fuzzy month-year
// form for approximate ("~") milestone dates, shown as "around march 2023".
func formatDateMonth(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso // not a real date; show it raw rather than nothing
	}
	return fmt.Sprintf("%s %d", strings.ToLower(t.Month().String()), t.Year())
}

// formatDateShort renders an ISO date as "23 apr" — the compact column form
// in the journal milestone layout (the year sits in the section heading).
func formatDateShort(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return fmt.Sprintf("%d %s", t.Day(), strings.ToLower(t.Month().String())[:3])
}

// formatDateMY renders an ISO date as "mar 2023" — the compact
// approximate-date form for the journal layout ("~ mar 2023"), matching
// formatDateMonth's month-year meaning without the long month name.
func formatDateMY(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return fmt.Sprintf("%s %d", strings.ToLower(t.Month().String())[:3], t.Year())
}

// formatTime renders a stored timestamp like "17 dec 2026, 14:32 utc".
// Revisions are stored in UTC and shown as-is — the timestamps are clues,
// not legal records. ("jan" lowercase is not a Go layout token — the
// month token is "Jan", lowercased after formatting for the ui copy.)
func formatTime(rfc3339 string) string {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return rfc3339 // not a real timestamp; show it raw
	}
	return strings.ToLower(t.Format("2 Jan 2006, 15:04")) + " utc"
}

// ordinal is the english day suffix: 1st, 2nd, 3rd, 4th… 11th–13th.
func ordinal(n int) string {
	if n%100 >= 11 && n%100 <= 13 {
		return "th"
	}
	switch n % 10 {
	case 1:
		return "st"
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
}

// formatPlain renders a quote as shareable plain text, the same shape as the
// quote page: dateFmt date line, optional context, then "speaker: text" per
// line. It goes verbatim into the copy button's data-copy attribute (the go
// template escapes it there; the browser decodes it back), so js never has to
// reconstruct the formatting — hebrew and nikud survive as stored.
//
// Accepts a *store.Quote as well as a store.Quote: the landing template's
// with-block passes the pointer, the list and quote pages pass the value.
func formatPlain(v any) string {
	var q store.Quote
	switch t := v.(type) {
	case store.Quote:
		q = t
	case *store.Quote:
		if t == nil {
			return ""
		}
		q = *t
	default:
		return ""
	}
	var b strings.Builder
	b.WriteString(formatDate(q.Date))
	if q.Context != "" {
		b.WriteString("\n")
		b.WriteString(q.Context)
	}
	for _, l := range q.Lines {
		b.WriteString("\n")
		b.WriteString(l.Speaker)
		b.WriteString(": ")
		b.WriteString(l.Text)
	}
	return b.String()
}

// pathID parses the {id} path value into a quote id.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("bad quote id %q", r.PathValue("id"))
	}
	return id, nil
}
