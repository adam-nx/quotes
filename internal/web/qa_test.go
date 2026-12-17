package web

import (
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"quotes/internal/store"
)

// newQAQuote creates a quote and edits it once, so it lands in the qa
// page's version picker with two stored versions. Returns the quote's id
// and the update revision.
func newQAQuote(t *testing.T, st *store.Store) (int64, int64) {
	t.Helper()
	q := store.Quote{
		Date:  "2025-12-12",
		Lines: []store.Line{{Position: 0, Speaker: "תום", Text: "original line"}},
	}
	if err := st.CreateQuote(&q, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	q.Lines = []store.Line{{Position: 0, Speaker: "תום", Text: "edited line"}}
	if err := st.UpdateQuote(&q, "adam"); err != nil {
		t.Fatalf("update: %v", err)
	}
	revs, err := st.ListRevisions(q.ID)
	if err != nil {
		t.Fatalf("revisions: %v", err)
	}
	for _, rev := range revs {
		if rev.Kind == "update" {
			return q.ID, rev.ID
		}
	}
	t.Fatalf("no update revision for quote %d", q.ID)
	return 0, 0
}

// TestQAPageReportRenders: /qa renders the embedded audit report, drops
// its own title line (the page has an h1), and linkifies quote-id mentions
// to edit pages.
func TestQAPageReportRenders(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/qa", nil)
	if code != http.StatusOK {
		t.Fatalf("/qa = %d, want 200", code)
	}
	for _, want := range []string{
		"<h1>qa report</h1>",
		"<h2>the numbers</h2>",
		`<a href="/quotes/182/edit">id 182</a>`, // "id 182" mention
		`<a href="/quotes/126/edit">id 126</a>+<a href="/quotes/127/edit">127</a>`, // the 126+127 chain
		`<a href="/qa">qa report</a>`, // nav menu link
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/qa body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "qa report — db vs") {
		t.Errorf("/qa should drop the report's own title line, it doubles up with the page h1:\n%s", body)
	}
}

// TestQAPageVersionPicker: an edited quote shows both stored versions as
// cards — the current one plus the pre-edit snapshot — each linking to
// the edit form pre-filled from it.
func TestQAPageVersionPicker(t *testing.T) {
	st, ts := newTestServer(t)
	id, _ := newQAQuote(t, st)
	code, body := getBody(t, ts, "/qa", nil)
	if code != http.StatusOK {
		t.Fatalf("/qa = %d, want 200", code)
	}
	for _, want := range []string{
		`<a href="/quotes/` + itoa(id) + `">quote #` + itoa(id) + `</a>`,
		"<p class=\"date\">current</p>",
		"before adam&#39;s edit",
		"original line",
		"edited line",
		`href="/quotes/` + itoa(id) + `/edit"`,
		"side=before",
		"edit this version →",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/qa body missing %q:\n%s", want, body)
		}
	}
	if got := strings.Count(body, `class="quote version`); got != 2 {
		t.Errorf("version cards = %d, want 2 (current + pre-edit):\n%s", got, body)
	}
}

// TestQAPageSkipsDeletedQuotes: an edited-then-deleted quote has update
// revisions but no live quote — the qa page leaves it out.
func TestQAPageSkipsDeletedQuotes(t *testing.T) {
	st, ts := newTestServer(t)
	id, _ := newQAQuote(t, st)
	if err := st.DeleteQuote(id, "adam"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	code, body := getBody(t, ts, "/qa", nil)
	if code != http.StatusOK {
		t.Fatalf("/qa = %d, want 200", code)
	}
	if strings.Contains(body, "quote #"+itoa(id)) {
		t.Errorf("/qa should not list deleted quote %d:\n%s", id, body)
	}
}

// TestEditFromRevision: /quotes/{id}/edit?rev=&side= pre-fills the form
// with a stored revision snapshot; bad pairs 404.
func TestEditFromRevision(t *testing.T) {
	st, ts := newTestServer(t)
	id, revID := newQAQuote(t, st)
	base := "/quotes/" + itoa(id) + "/edit"

	// before → the pre-edit content, with the note.
	code, body := getBody(t, ts, base+"?rev="+itoa(revID)+"&side=before", nil)
	if code != http.StatusOK {
		t.Fatalf("edit?before = %d, want 200", code)
	}
	for _, want := range []string{
		"original line",
		"editing the version from before adam&#39;s edit",
		"saving will make it the current version",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit?before missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "edited line") {
		t.Errorf("edit?before should carry the pre-edit text, not the current one:\n%s", body)
	}

	// after → the post-edit content.
	_, body = getBody(t, ts, base+"?rev="+itoa(revID)+"&side=after", nil)
	if !strings.Contains(body, "edited line") {
		t.Errorf("edit?after should pre-fill the post-edit text:\n%s", body)
	}

	// plain edit → the current content, no note.
	_, body = getBody(t, ts, base, nil)
	if !strings.Contains(body, "edited line") || strings.Contains(body, "editing the version") {
		t.Errorf("plain edit should pre-fill the current text with no note:\n%s", body)
	}

	for _, bad := range []string{
		"?rev=99999&side=before", // unknown revision
		"?rev=" + itoa(revID),    // no side
		"?rev=" + itoa(revID) + "&side=banana",
		"?rev=abc&side=before",
	} {
		if code, _ = getBody(t, ts, base+bad, nil); code != http.StatusNotFound {
			t.Errorf("edit%s = %d, want 404", bad, code)
		}
	}
}

// TestFlaggedQuoteIDs: the flagged index is built from the report's id
// mentions — chains included, range starts excluded, unique + ascending.
func TestFlaggedQuoteIDs(t *testing.T) {
	md := "ids 1–125 tom, ids 126–209 louis. see id 126+127 and id 182. " +
		"also (ids 15, 16, 59) and ids 176, 124. id 182 again."
	got := flaggedQuoteIDs(md)
	want := []int64{15, 16, 59, 124, 126, 127, 176, 182}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("flaggedQuoteIDs = %v, want %v", got, want)
	}
}

// TestQAPageFlaggedList: the flagged index lists every mentioned quote
// that exists — not unmentioned ones — with its snippet, an edit link,
// and an "edited" marker when the version picker holds its versions.
func TestQAPageFlaggedList(t *testing.T) {
	st, ts := newTestServer(t)
	// id 1 — the report mentions it (ids 1, 9, 54 …). id 2 — it doesn't.
	seedQuote(t, st, "2025-12-12", store.Line{Position: 0, Speaker: "תום", Text: "first quote"})
	seedQuote(t, st, "2025-12-13", store.Line{Position: 0, Speaker: "לואי", Text: "second quote"})
	upd := store.Quote{ID: 1, Date: "2025-12-12",
		Lines: []store.Line{{Position: 0, Speaker: "תום", Text: "first quote, edited"}}}
	if err := st.UpdateQuote(&upd, "adam"); err != nil {
		t.Fatalf("update: %v", err)
	}
	code, body := getBody(t, ts, "/qa", nil)
	if code != http.StatusOK {
		t.Fatalf("/qa = %d, want 200", code)
	}
	if got := strings.Count(body, `class="flag-entry"`); got != 1 {
		t.Errorf("flag entries = %d, want 1 (only mentioned quotes that exist):\n%s", got, body)
	}
	for _, want := range []string{
		`<a class="flag-qid" href="/quotes/1">#1</a>`,
		"first quote, edited",
		`<a class="btn flag-edit" href="/quotes/1/edit">edit</a>`,
		`<a class="flag-edited" href="#versions">edited</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/qa body missing %q:\n%s", want, body)
		}
	}
	for _, no := range []string{`">#2</a>`, "second quote"} {
		if strings.Contains(body, no) {
			t.Errorf("/qa body should not list unmentioned quote 2:\n%s", body)
		}
	}
}

// itoa keeps the assertions below readable.
func itoa(n int64) string { return strconv.FormatInt(n, 10) }
