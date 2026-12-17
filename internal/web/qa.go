package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	qdoc "quotes" // module root: embeds qa-report.md
	"quotes/internal/store"
)

// qa page: the audit write-up from qa-report.md rendered as html (quote
// ids linked to their edit pages), plus a version picker for every quote
// that was edited after import — each stored version on its own card,
// linking to the edit form pre-filled with that version.

// qaMarkdown is the renderer for the report: gfm for its tables, default
// (safe) html — goldmark escapes any raw html in the source.
var qaMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// qaReportHTML renders the embedded report. The leading "# …" title line
// is dropped (the page renders its own h1) and every quote-id mention
// becomes a link to that quote's edit page.
func qaReportHTML() (template.HTML, error) {
	var buf bytes.Buffer
	if err := qaMarkdown.Convert([]byte(linkifyQuoteIDs(dropTitle(qdoc.QAReport))), &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

// dropTitle removes the report's first "# …" line so it doesn't double up
// with the page's own h1.
func dropTitle(md string) string {
	if !strings.HasPrefix(md, "# ") {
		return md
	}
	if i := strings.IndexByte(md, '\n'); i >= 0 {
		return md[i+1:]
	}
	return ""
}

// idMention matches "id 182" / "ids 69" plus any directly attached
// "+127" / ", 21" chain — how the report cites quote ids. Each number
// becomes a link to that quote's edit page. Word boundaries keep
// non-mention numbers (dates, counts) untouched.
var (
	idMention = regexp.MustCompile(`\b(ids?) (\d+)((?:[+,][ \t]*\d+)*)`)
	chainNum  = regexp.MustCompile(`([+,])([ \t]*)(\d+)`)
)

// linkifyQuoteIDs rewrites the report's id mentions to markdown links.
func linkifyQuoteIDs(md string) string {
	return idMention.ReplaceAllStringFunc(md, func(m string) string {
		p := idMention.FindStringSubmatch(m)
		var b strings.Builder
		fmt.Fprintf(&b, "[%s %s](/quotes/%s/edit)", p[1], p[2], p[2])
		// continuation numbers in the chain keep their separators and
		// link on the bare number: "ids 126+127" → the 127 links too.
		b.WriteString(chainNum.ReplaceAllStringFunc(p[3], func(c string) string {
			q := chainNum.FindStringSubmatch(c)
			return q[1] + q[2] + "[" + q[3] + "](/quotes/" + q[3] + "/edit)"
		}))
		return b.String()
	})
}

// versionView is one stored version of an edited quote: the content plus
// the edit link that pre-fills the form from it.
type versionView struct {
	Label   string
	Q       store.Quote
	EditURL string
}

// flaggedView is one quote the report mentions, in the flagged index.
type flaggedView struct {
	ID      int64
	Date    string
	Snippet string
	Edited  bool // has stored versions → the picker below shows them
}

// revisedView groups the stored versions of one edited quote.
type revisedView struct {
	QuoteID  int64
	Date     string
	Versions []versionView
}

// qaView backs the qa page.
type qaView struct {
	baseView
	Flagged []flaggedView
	Revised []revisedView
	Report  template.HTML
}

// handleQA serves the qa report page. The flagged index lists every
// quote the report mentions; the version picker lists each quote with an
// update revision (newest change label first): the current version, then
// every distinct historical snapshot — before/after per edit — so two
// versions can be compared side by side and either one edited from.
func (s *Server) handleQA(w http.ResponseWriter, r *http.Request) {
	report, err := qaReportHTML()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := qaView{baseView: newBase(r), Report: report}
	ids, err := s.store.RevisedQuoteIDs()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	revisedSet := make(map[int64]bool, len(ids))
	for _, id := range ids {
		revisedSet[id] = true
	}
	for _, id := range ids {
		q, err := s.store.GetQuote(id)
		if errors.Is(err, store.ErrNotFound) {
			continue // deleted since — not part of the audit view
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		revs, err := s.store.ListRevisions(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		key, err := snapshotKey(q.Date, q.Context, q.Lines)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rv := revisedView{
			QuoteID: id,
			Date:    q.Date,
			Versions: []versionView{{
				Label:   "current",
				Q:       q,
				EditURL: fmt.Sprintf("/quotes/%d/edit", id),
			}},
		}
		seen := map[string]bool{key: true}
		// newest first: an edit's After is the version the next-newer
		// edit started from (already in the list); its Before is the older
		// version worth showing.
		for _, rev := range revs {
			for _, side := range []struct {
				sn    *store.Snapshot
				label string
				side  string
			}{
				{rev.Before, fmt.Sprintf("before %s's edit · %s", rev.User, formatTime(rev.ChangedAt)), "before"},
				{rev.After, fmt.Sprintf("after %s's edit · %s", rev.User, formatTime(rev.ChangedAt)), "after"},
			} {
				if side.sn == nil {
					continue
				}
				key, err := snapshotKey(side.sn.Date, side.sn.Context, side.sn.Lines)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				rv.Versions = append(rv.Versions, versionView{
					Label: side.label,
					Q:     store.Quote{ID: id, Date: side.sn.Date, Context: side.sn.Context, Lines: side.sn.Lines},
					EditURL: fmt.Sprintf("/quotes/%d/edit?rev=%d&side=%s",
						id, rev.ID, side.side),
				})
			}
		}
		data.Revised = append(data.Revised, rv)
	}

	// flagged index: every quote id the report mentions, in one list.
	for _, id := range flaggedQuoteIDs(qdoc.QAReport) {
		q, err := s.store.GetQuote(id)
		if errors.Is(err, store.ErrNotFound) {
			continue // e.g. deleted, or a test db that holds fewer quotes
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		data.Flagged = append(data.Flagged, flaggedView{
			ID:      id,
			Date:    q.Date,
			Snippet: snippetOf(q),
			Edited:  revisedSet[id],
		})
	}
	s.render(w, http.StatusOK, "qa", "layout.html", data)
}

// flaggedMention matches the same id mentions as idMention, plus an
// optional trailing "–125" range: a mention like "ids 1–125" names a
// span of ids, not one flagged quote, so the caller skips range matches.
var flaggedMention = regexp.MustCompile(`\bids? (\d+)((?:[+,][ \t]*\d+)*)(–\d+)?`)

// flaggedQuoteIDs collects every quote id the report mentions, except
// range starts. Unique, ascending — the flagged index lists them in id
// order.
func flaggedQuoteIDs(md string) []int64 {
	seen := map[int64]bool{}
	var ids []int64
	add := func(s string) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 || seen[n] {
			return
		}
		seen[n] = true
		ids = append(ids, n)
	}
	for _, m := range flaggedMention.FindAllStringSubmatch(md, -1) {
		if m[3] != "" {
			continue // "ids 1–125" — a range, not a flagged quote
		}
		add(m[1])
		for _, c := range chainNum.FindAllStringSubmatch(m[2], -1) {
			add(c[3])
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// snippetOf gives the one-line preview for the flagged index: the first
// line as "speaker: text", trimmed to 100 runes.
func snippetOf(q store.Quote) string {
	if len(q.Lines) == 0 {
		return ""
	}
	s := q.Lines[0].Speaker + ": " + q.Lines[0].Text
	if r := []rune(s); len(r) > 100 {
		return string(r[:100]) + "…"
	}
	return s
}

// snapshotKey is the canonical identity of a version — the same snapshot
// json the store persists — used to dedupe version cards.
func snapshotKey(date, context string, lines []store.Line) (string, error) {
	b, err := json.Marshal(store.Snapshot{Date: date, Context: context, Lines: lines})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// errNoVersion flags a bad/unknown ?rev=&side= pair on the edit page.
var errNoVersion = errors.New("no such version")

// versionForEdit resolves the ?rev=&side= params of the edit page to a
// stored snapshot of that quote, plus a human label for the form note.
func versionForEdit(revs []store.Revision, revID int64, side string) (*store.Snapshot, string, error) {
	if revID <= 0 || (side != "before" && side != "after") {
		return nil, "", errNoVersion
	}
	for _, rev := range revs {
		if rev.ID != revID {
			continue
		}
		sn := rev.After
		if side == "before" {
			sn = rev.Before
		}
		if sn == nil {
			return nil, "", errNoVersion
		}
		return sn, fmt.Sprintf("editing the version from %s %s's edit on %s",
			side, rev.User, formatTime(rev.ChangedAt)), nil
	}
	return nil, "", errNoVersion
}
