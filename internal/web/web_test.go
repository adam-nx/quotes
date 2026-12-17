package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"quotes/internal/store"
)

// newTestServer spins up the full ui on an in-memory store.
func newTestServer(t *testing.T) (*store.Store, *httptest.Server) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	srv, err := New(st)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)
	t.Cleanup(func() { st.Close() })
	return st, ts
}

// noRedirect returns a client that does not follow redirects, so tests can
// assert on them.
func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func getBody(t *testing.T, ts *httptest.Server, path string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, string(body)
}

func postForm(t *testing.T, ts *httptest.Server, path string, form url.Values, cookies ...*http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := noRedirect().Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func TestListEmptyState(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/quotes", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /quotes = %d", code)
	}
	if !strings.Contains(body, "no quotes yet") {
		t.Errorf("empty state missing:\n%s", body)
	}
}

func TestListRendersQuoteWithDate(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines: []store.Line{
			{Speaker: "סבא", Text: "יש לנו עוד מה להוריד?"},
			{Speaker: "לואי", Text: "לא"},
		},
	}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	code, body := getBody(t, ts, "/quotes", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /quotes = %d", code)
	}
	for _, want := range []string{"friday 12th december 2025", "(משחקים רמיקוב)", "סבא", "לואי", "לא"} {
		if !strings.Contains(body, want) {
			t.Errorf("list missing %q:\n%s", want, body)
		}
	}
}

func TestCreateQuoteFormFlow(t *testing.T) {
	st, ts := newTestServer(t)

	form := url.Values{}
	form.Set("date", "2025-12-16")
	form.Set("context", "(in the car)")
	form.Set("speaker_0", "סבא")
	form.Set("text_0", "ready to go?")
	// second line: a brand-new speaker via the inline "+ new speaker…" path
	form.Set("speaker_1", "__new__")
	form.Set("speaker_new_1", "אמא")
	form.Set("text_1", "almost!")

	res, body := postForm(t, ts, "/quotes/new", form)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /quotes/new = %d, body:\n%s", res.StatusCode, body)
	}
	if loc := res.Header.Get("Location"); loc != "/quotes/1" {
		t.Errorf("redirect location = %q, want /quotes/1", loc)
	}

	// the new speaker must have been auto-created
	var found bool
	speakers, _ := st.ListSpeakers()
	for _, sp := range speakers {
		if sp.Name == "אמא" {
			found = true
		}
	}
	if !found {
		t.Errorf("inline new speaker not auto-created: %v", speakers)
	}

	// quote page shows everything we typed
	code, body := getBody(t, ts, "/quotes/1", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /quotes/1 = %d", code)
	}
	for _, want := range []string{"tuesday 16th december 2025", "(in the car)", "ready to go?", "almost!"} {
		if !strings.Contains(body, want) {
			t.Errorf("quote page missing %q", want)
		}
	}
}

func TestCreateQuoteValidationErrorKeepsInput(t *testing.T) {
	_, ts := newTestServer(t)
	form := url.Values{}
	form.Set("date", "2025-12-16")
	form.Set("speaker_0", "סבא")
	form.Set("text_0", "") // blank text → store validation error
	res, body := postForm(t, ts, "/quotes/new", form)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("POST /quotes/new = %d, want 422", res.StatusCode)
	}
	if !strings.Contains(body, "text is required") {
		t.Errorf("error message missing:\n%s", body)
	}
	// what the user typed must survive the re-render
	if !strings.Contains(body, "value=\"2025-12-16\"") {
		t.Errorf("date input not preserved on error:\n%s", body)
	}
}

func TestUpdate(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "original line"}}}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	form := url.Values{}
	form.Set("date", "2025-12-13")
	form.Set("speaker_0", "לואי")
	form.Set("text_0", "edited line")
	res, body := postForm(t, ts, "/quotes/1/edit", form)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST edit = %d, body:\n%s", res.StatusCode, body)
	}

	q, err := st.GetQuote(1)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if q.Date != "2025-12-13" || len(q.Lines) != 1 || q.Lines[0].Text != "edited line" {
		t.Errorf("update not persisted: %+v", q)
	}

	// delete is api-only: the web route is gone and the quote page shows
	// no delete button
	res, body = postForm(t, ts, "/quotes/1/delete", url.Values{})
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("POST delete = %d, want 404", res.StatusCode)
	}
	_, body = getBody(t, ts, "/quotes/1", nil)
	if strings.Contains(body, "delete") {
		t.Errorf("quote page shows a delete option:\n%s", body)
	}
}

func TestHTMXListFragment(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/quotes", map[string]string{"HX-Request": "true"})
	if code != http.StatusOK {
		t.Fatalf("GET / (htmx) = %d", code)
	}
	if strings.Contains(body, "<html") {
		t.Errorf("htmx response should be a fragment, got a full page:\n%s", body)
	}
	if !strings.Contains(body, `id="quotes-list"`) {
		t.Errorf("fragment missing its container:\n%s", body)
	}
}

// showTopSwap: the hx-swap modifier that scrolls the fresh list top into view
// after a pager click or filter submit (plan item 4, stable viewport).
const showTopSwap = `hx-swap="outerHTML show:#quotes-list:top"`

func TestPaginationLinks(t *testing.T) {
	st, ts := newTestServer(t)
	for i := 0; i < pageSize+1; i++ {
		q := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "line"}}}
		if err := st.CreateQuote(&q, "adam"); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	_, body := getBody(t, ts, "/quotes", nil)
	if !strings.Contains(body, "older →") || strings.Contains(body, "← newer") {
		t.Errorf("page 1 should show only an older link")
	}
	if !strings.Contains(body, showTopSwap) {
		t.Errorf("pager link should scroll the fresh list top into view:\n%s", body)
	}
	_, body = getBody(t, ts, "/quotes?page=1", nil)
	if !strings.Contains(body, "← newer") || strings.Contains(body, "older →") {
		t.Errorf("last page should show only a newer link")
	}
	if !strings.Contains(body, showTopSwap) {
		t.Errorf("pager link should scroll the fresh list top into view:\n%s", body)
	}
	code, _ := getBody(t, ts, "/quotes?page=99", nil)
	if code != http.StatusOK {
		t.Errorf("page 99 = %d, want 200 (empty)", code)
	}
}

func TestFilterBarOptions(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "line"}}}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	code, body := getBody(t, ts, "/quotes", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /quotes = %d", code)
	}
	for _, want := range []string{
		`<select name="speaker"`,
		`<option value="">all speakers</option>`,
		`<option value="סבא">סבא</option>`,
		`<select name="month"`,
		`<option value="2025-12">december 2025</option>`,
		`name="q"`,
		showTopSwap,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("filter bar missing %q:\n%s", want, body)
		}
	}
}

func TestFilterBySpeakerAndMonth(t *testing.T) {
	st, ts := newTestServer(t)
	old := store.Quote{Date: "2025-11-01", Lines: []store.Line{{Speaker: "סבא", Text: "november line"}}}
	if err := st.CreateQuote(&old, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	new := store.Quote{Date: "2025-12-12", Lines: []store.Line{
		{Speaker: "סבא", Text: "december line"},
		{Speaker: "לואי", Text: "me too"},
	}}
	if err := st.CreateQuote(&new, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// speaker filter: only quotes with a line by לואי
	_, body := getBody(t, ts, "/quotes?speaker="+url.QueryEscape("לואי"), nil)
	if !strings.Contains(body, "december line") || strings.Contains(body, "november line") {
		t.Errorf("speaker filter wrong:\n%s", body)
	}

	// month filter + selected option round-trips
	_, body = getBody(t, ts, "/quotes?month=2025-11", nil)
	if !strings.Contains(body, "november line") || strings.Contains(body, "december line") {
		t.Errorf("month filter wrong:\n%s", body)
	}
	if !strings.Contains(body, `<option value="2025-11" selected>`) {
		t.Errorf("month option not marked selected:\n%s", body)
	}

	// filters + no match → the filtered empty state, with a way out
	_, body = getBody(t, ts, "/quotes?q=nothingmatches", nil)
	if !strings.Contains(body, "no quotes match") || !strings.Contains(body, "clear filters") {
		t.Errorf("filtered empty state missing:\n%s", body)
	}
}

func TestSearchRendersAndKeepsFiltersInPager(t *testing.T) {
	st, ts := newTestServer(t)
	// enough quotes for a second page
	for i := 0; i < pageSize+1; i++ {
		q := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "banana line"}}}
		if err := st.CreateQuote(&q, "adam"); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	other := store.Quote{Date: "2025-12-13", Lines: []store.Line{{Speaker: "לואי", Text: "unrelated"}}}
	if err := st.CreateQuote(&other, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// search hits the fts index and keeps the query in the pager link
	_, body := getBody(t, ts, "/quotes?q=banana", nil)
	if !strings.Contains(body, "banana line") || strings.Contains(body, "unrelated") {
		t.Errorf("search results wrong:\n%s", body)
	}
	if !strings.Contains(body, `href="/quotes?page=1&amp;q=banana"`) {
		t.Errorf("pager link should keep the search query:\n%s", body)
	}
}

func TestHTMXFragmentWithFilters(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "hello world"}}}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	code, body := getBody(t, ts, "/quotes?q=hello", map[string]string{"HX-Request": "true"})
	if code != http.StatusOK {
		t.Fatalf("GET / (htmx) = %d", code)
	}
	if strings.Contains(body, "<html") {
		t.Errorf("htmx response should be a fragment:\n%s", body)
	}
	if !strings.Contains(body, "hello world") {
		t.Errorf("fragment should show the search hit:\n%s", body)
	}
}

func TestQuotePageHistory(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{Date: "2025-12-12", Context: "(בבית)", Lines: []store.Line{
		{Speaker: "סבא", Text: "original"},
		{Speaker: "לואי", Text: "second"},
	}}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// natalie edits: date and one line change, context cleared, line added
	form := url.Values{}
	form.Set("date", "2025-12-13")
	form.Set("speaker_0", "סבא")
	form.Set("text_0", "edited")
	form.Set("speaker_1", "לואי")
	form.Set("text_1", "second")
	form.Set("speaker_2", "תום")
	form.Set("text_2", "added line")
	res, body := postForm(t, ts, "/quotes/1/edit", form, &http.Cookie{Name: "user", Value: "natalie"})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST edit = %d, body:\n%s", res.StatusCode, body)
	}

	code, body := getBody(t, ts, "/quotes/1", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /quotes/1 = %d", code)
	}
	for _, want := range []string{
		"<summary>history</summary>",
		"added this quote",
		"edited this quote",
		`class="change change-changed"`,
		`class="change change-added"`,
		`class="change change-removed"`,
		// field-level diff: old text struck, new text added
		"<del>friday 12th december 2025</del>", "<ins>saturday 13th december 2025</ins>",
		`<del dir="auto">(בבית)</del>`,
		"<del dir=\"auto\">סבא: original</del>", "<ins dir=\"auto\">סבא: edited</ins>",
		"<ins dir=\"auto\">תום: added line</ins>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("history missing %q:\n%s", want, body)
		}
	}
	// both users are stamped on their own revisions
	if !strings.Contains(body, "natalie") || !strings.Contains(body, "adam") {
		t.Errorf("history should name both users:\n%s", body)
	}
}

func TestNotFound(t *testing.T) {
	_, ts := newTestServer(t)
	if code, _ := getBody(t, ts, "/quotes/9999", nil); code != http.StatusNotFound {
		t.Errorf("missing quote = %d, want 404", code)
	}
	if code, _ := getBody(t, ts, "/quotes/abc", nil); code != http.StatusNotFound {
		t.Errorf("bad id = %d, want 404", code)
	}
}

func TestHealthz(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/healthz", nil)
	if code != http.StatusOK || strings.TrimSpace(body) != "ok" {
		t.Errorf("GET /healthz = %d %q", code, body)
	}
}

func TestUserCookie(t *testing.T) {
	_, ts := newTestServer(t)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.AddCookie(&http.Cookie{Name: "user", Value: "natalie"})
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), `<option value="natalie" selected`) {
		t.Errorf("user picker should show natalie selected")
	}
	// unknown users fall back to adam
	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req2.AddCookie(&http.Cookie{Name: "user", Value: "evil"})
	res2, err := ts.Client().Do(req2)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer res2.Body.Close()
	body2, _ := io.ReadAll(res2.Body)
	if !strings.Contains(string(body2), `<option value="adam" selected`) {
		t.Errorf("unknown user should fall back to adam")
	}
}

// TestMilestonesChooserPage: /milestones is a chooser — one card per kid
// linking to that kid's own page, the card links carrying the current
// layout (?v=) so navigation between kids keeps the chosen design.
func TestMilestonesChooserPage(t *testing.T) {
	st, ts := newTestServer(t)
	seed := func(kid, date string, approx bool, text string) {
		t.Helper()
		if _, err := st.CreateMilestone(kid, date, approx, text); err != nil {
			t.Fatalf("create milestone %s %s: %v", kid, date, err)
		}
	}
	seed("tom", "2021-02-02", false, "first word")
	seed("tom", "2019-04-23", false, "born 6:14, 3.042kg")
	seed("louis", "2022-06-24", false, "born at 13:16, 2.726kg")
	pinClock(t, time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))

	code, body := getBody(t, ts, "/milestones", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones = %d", code)
	}
	for _, want := range []string{
		// one card per kid, tom first (the older kid), ages as of today
		`<a class="kid-card" href="/milestones/tom">`,
		`<a class="kid-card" href="/milestones/louis">`,
		"born tuesday 23rd april 2019",
		"born friday 24th june 2022",
		"2 milestones · age 7y 7m",
		"1 milestone · age 4y 5m",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("milestones chooser missing %q:\n%s", want, body)
		}
	}
	if strings.Index(body, `href="/milestones/tom"`) > strings.Index(body, `href="/milestones/louis"`) {
		t.Errorf("tom card should come before louis:\n%s", body)
	}
	// the chooser lists kids, not entries — those live on the kid pages
	if strings.Contains(body, "first word") {
		t.Errorf("chooser should not render entries:\n%s", body)
	}
}

// TestMilestonesKidPages: one page per kid — chronological from the birth
// line, each entry with an age chip; the other kid's entries stay out and
// unknown kids 404.
func TestMilestonesKidPages(t *testing.T) {
	st, ts := newTestServer(t)
	seed := func(kid, date string, approx bool, text string) {
		t.Helper()
		if _, err := st.CreateMilestone(kid, date, approx, text); err != nil {
			t.Fatalf("create milestone %s %s: %v", kid, date, err)
		}
	}
	// inserted out of order on purpose: the page shows chronology, not row order
	seed("tom", "2021-02-02", false, "first word")
	seed("tom", "2019-04-23", false, "born 6:14, 3.042kg")
	seed("louis", "2023-03-20", true, "climbs everything")
	seed("louis", "2022-06-24", false, "born at 13:16, 2.726kg")

	code, body := getBody(t, ts, "/milestones/tom", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones/tom = %d", code)
	}
	for _, want := range []string{
		"<h1>tom</h1>",
		// cross-link to the other kid
		`<a class="muted" href="/milestones/louis">louis →</a>`,
		// the timeline layout, birth line first
		`<ol class="timeline">`,
		`<li class="tl-item birth">`,
		"tuesday 23rd april 2019",
		"born 6:14, 3.042kg",
		// age chips: the birth line is the first moment, "first word" at 1y 9m
		`<span class="age-chip">newborn</span>`,
		`<span class="age-chip">1y 9m</span>`,
		// bidi on the milestone text
		`<p class="tl-text" dir="auto">`,
		// back links
		`<a href="/milestones">← milestones</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/milestones/tom missing %q:\n%s", want, body)
		}
	}
	// the review-phase layout switcher is gone, and a leftover ?v= from an
	// old link is simply ignored — there is only one layout now
	if strings.Contains(body, "ms-switcher") {
		t.Errorf("the layout switcher should be gone:\n%s", body)
	}
	_, body2 := getBody(t, ts, "/milestones/tom?v=cards", nil)
	if !strings.Contains(body2, `<ol class="timeline">`) || strings.Contains(body2, "ms-switcher") {
		t.Errorf("leftover ?v= should be ignored:\n%s", body2)
	}
	for _, banned := range []string{"climbs everything", "born at 13:16"} {
		if strings.Contains(body, banned) {
			t.Errorf("/milestones/tom should not show louis entries (%q):\n%s", banned, body)
		}
	}
	if strings.Index(body, "born 6:14") > strings.Index(body, "first word") {
		t.Errorf("milestones not chronological: birth should come before later entries")
	}

	// louis: approx dates read "~"-prefixed and the age chip carries the ~
	code, body = getBody(t, ts, "/milestones/louis", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones/louis = %d", code)
	}
	for _, want := range []string{
		"~monday 20th march 2023",
		`<span class="age-chip">~8m</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/milestones/louis missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "around") {
		t.Errorf("approx milestone should read %q, not \"around …\":\n%s", "~monday 20th march 2023", body)
	}

	// unknown kids 404
	res, _ := getBody(t, ts, "/milestones/other", nil)
	if res != http.StatusNotFound {
		t.Errorf("GET /milestones/other = %d, want 404", res)
	}
}

func TestMilestonesPageEmptyState(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/milestones/tom", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones/tom = %d", code)
	}
	if !strings.Contains(body, "no milestones for tom yet.") {
		t.Errorf("empty kid page should say so:\n%s", body)
	}
	// the chooser still lists both kids (birth dates are constants)
	_, body = getBody(t, ts, "/milestones", nil)
	if !strings.Contains(body, "0 milestones") {
		t.Errorf("chooser should show zero counts:\n%s", body)
	}
	if !strings.Contains(body, `href="/milestones/tom"`) {
		t.Errorf("chooser should still link both kids:\n%s", body)
	}
}

// TestAgeAt: the age chips on the kid pages — newborn/weeks through the
// first year, then months, then years (+months). Bad or pre-birth dates
// render no chip at all.
func TestAgeAt(t *testing.T) {
	cases := []struct{ birth, date, want string }{
		{"2019-04-23", "2019-04-23", "newborn"},
		{"2019-04-23", "2019-05-05", "newborn"},
		{"2019-04-23", "2019-05-20", "3w"},
		{"2019-04-23", "2019-06-15", "1m"},
		{"2019-04-23", "2020-03-28", "11m"},
		{"2019-04-23", "2021-02-02", "1y 9m"},
		{"2019-04-23", "2022-04-23", "3y"},
		{"2022-06-24", "2023-03-20", "8m"},
		{"2019-04-23", "2019-04-22", ""},
		{"", "2019-04-23", ""},
		{"2019-04-23", "", ""},
		{"2019-04-23", "garbage", ""},
	}
	for _, c := range cases {
		if got := ageAt(c.birth, c.date); got != c.want {
			t.Errorf("ageAt(%q, %q) = %q, want %q", c.birth, c.date, got, c.want)
		}
	}
}

// TestNavMenu: the layout's navigation is one <details class="menu">
// dropdown (details/summary is keyboard-focusable, no JS needed to
// open/close) whose .menu-links panel carries every page — so all pages
// stay reachable from the topbar. brand, the topbar "+ add quote" button
// (TestTopbarAddQuoteOnEveryPage) and the user picker stay in the bar.
func TestNavMenu(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{"/", "/quotes", "/tom", "/louis", "/milestones", "/milestones/tom", "/milestones/louis", "/random", "/quotes/new"} {
		_, body := getBody(t, ts, path, nil)
		if !strings.Contains(body, `<details class="menu">`) {
			t.Errorf("%s missing the nav menu details:\n%s", path, body)
		}
		if !strings.Contains(body, `<span aria-hidden="true">☰</span><span class="vh">menu</span>`) {
			t.Errorf("%s menu summary should be the ☰ glyph + visually-hidden label:\n%s", path, body)
		}
		for _, want := range []string{
			`<a href="/">home</a>`,
			`<a href="/quotes">all quotes</a>`,
			`<a href="/tom">tom</a>`,
			`<a href="/louis">louis</a>`,
			`<a href="/milestones">milestones</a>`,
			`<a href="/random">random</a>`,
			`<a href="/quotes/new">+ add quote</a>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("nav menu on %s missing %q:\n%s", path, want, body)
			}
		}
	}
}

// topbarAddBtn: the layout's global add entry — a primary button next to
// the user picker (margin-left: auto on the button groups the pair right),
// with the word "quote" in a span so narrow phones can clip it to "+ add".
const topbarAddBtn = `<a class="btn primary topbar-add" href="/quotes/new">+ add <span class="topbar-add-word">quote</span></a>`

// TestTopbarAddQuoteOnEveryPage: the "+ add quote" button lives in the
// topbar (layout), so it renders on every page and precedes the user
// picker; the list page-heads (/quotes, /tom, /louis) no longer carry a
// duplicate of their own — the .page-head keeps just the h1 (kid pages:
// + their "milestones →" link).
func TestTopbarAddQuoteOnEveryPage(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{"/", "/quotes", "/tom", "/louis", "/milestones", "/milestones/tom", "/milestones/louis", "/random", "/quotes/new"} {
		_, body := getBody(t, ts, path, nil)
		if !strings.Contains(body, topbarAddBtn) {
			t.Errorf("%s missing the topbar + add quote button:\n%s", path, body)
		}
		if strings.Index(body, `class="topbar-add"`) > strings.Index(body, `id="user-select"`) {
			t.Errorf("%s the add button should sit before the user picker:\n%s", path, body)
		}
	}
	for _, path := range []string{"/quotes", "/tom", "/louis"} {
		_, body := getBody(t, ts, path, nil)
		if strings.Contains(body, `<a class="btn primary" href="/quotes/new">+ add quote</a>`) {
			t.Errorf("%s page-head should not carry its own + add quote button:\n%s", path, body)
		}
		if !strings.Contains(body, `class="page-head"`) {
			t.Errorf("%s should keep its page-head (h1 row):\n%s", path, body)
		}
	}
}

// faviconLink: the layout's icon link — a hand-rolled svg (terracotta tile,
// cream speech-bubble line glyph, the landing app's icon family) served from
// the embedded static fs, no /favicon.ico needed.
const faviconLink = `<link rel="icon" href="/static/favicon.svg" type="image/svg+xml">`

// TestFavicon: the icon link renders from the layout on every page, and the
// asset itself serves with the svg content type.
func TestFavicon(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{"/", "/quotes", "/tom", "/louis", "/milestones", "/milestones/tom", "/milestones/louis", "/random", "/quotes/new", "/qa"} {
		_, body := getBody(t, ts, path, nil)
		if !strings.Contains(body, faviconLink) {
			t.Errorf("%s missing the favicon link:\n%s", path, body)
		}
	}
	resp, err := ts.Client().Get(ts.URL + "/static/favicon.svg")
	if err != nil {
		t.Fatalf("get favicon: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /static/favicon.svg = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Errorf("favicon content-type = %q, want image/svg+xml", ct)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read favicon: %v", err)
	}
	if !strings.Contains(string(body), `<svg xmlns="http://www.w3.org/2000/svg"`) {
		t.Errorf("favicon body is not the svg:\n%s", body)
	}
}

// seedQuote creates one quote so kid-page tests don't repeat the boilerplate.
func seedQuote(t *testing.T, st *store.Store, date string, lines ...store.Line) {
	t.Helper()
	q := store.Quote{Date: date, Lines: lines}
	if err := st.CreateQuote(&q, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
}

// seedMilestone creates one milestone so the milestone-form tests don't
// repeat the boilerplate. Returns the stored row (id + created_at included).
func seedMilestone(t *testing.T, st *store.Store, kid, date string, approx bool, text string) store.Milestone {
	t.Helper()
	m, err := st.CreateMilestone(kid, date, approx, text)
	if err != nil {
		t.Fatalf("create milestone %s %s: %v", kid, date, err)
	}
	return m
}

// TestMilestoneNewForm: the add form renders for both kids (with today's
// date pre-filled) and 404s for unknown kids.
func TestMilestoneNewForm(t *testing.T) {
	_, ts := newTestServer(t)
	pinClock(t, time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	for _, kid := range []string{"tom", "louis"} {
		code, body := getBody(t, ts, "/milestones/"+kid+"/new", nil)
		if code != http.StatusOK {
			t.Fatalf("GET /milestones/%s/new = %d", kid, code)
		}
		for _, want := range []string{
			"<h1>add a milestone · " + kid + "</h1>",
			`action="/milestones/` + kid + `/new"`,
			`type="date" name="date" value="2026-12-17"`,
			`type="checkbox" name="approx"`,
			`<textarea id="m-text" name="text"`,
			`class="btn primary" type="submit">save</button>`,
			`href="/milestones/` + kid + `">cancel</a>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("/milestones/%s/new missing %q:\n%s", kid, want, body)
			}
		}
	}
	// unknown kids 404 (kidBirth is the validator)
	if code, _ := getBody(t, ts, "/milestones/other/new", nil); code != http.StatusNotFound {
		t.Errorf("GET /milestones/other/new = %d, want 404", code)
	}
	if code, _ := getBody(t, ts, "/milestones/edit", nil); code != http.StatusNotFound {
		t.Errorf("GET /milestones/edit = %d, want 404 (bad kid)", code)
	}
}

// TestMilestoneCreateFlow: POST the add form → redirect to the kid page, the
// entry shows up there with the ~-prefixed date + ~ age chip (approx=on).
func TestMilestoneCreateFlow(t *testing.T) {
	st, ts := newTestServer(t)
	form := url.Values{}
	form.Set("date", "2020-03-28")
	form.Set("approx", "on")
	form.Set("text", "first steps")
	res, body := postForm(t, ts, "/milestones/tom/new", form)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /milestones/tom/new = %d, body:\n%s", res.StatusCode, body)
	}
	if loc := res.Header.Get("Location"); loc != "/milestones/tom" {
		t.Errorf("redirect location = %q, want /milestones/tom", loc)
	}
	// stored, and only for tom
	if m, err := st.GetMilestone(1); err != nil || m.Kid != "tom" || !m.Approx || m.Text != "first steps" {
		t.Errorf("stored milestone wrong: %+v (%v)", m, err)
	}
	code, body := getBody(t, ts, "/milestones/tom", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones/tom = %d", code)
	}
	for _, want := range []string{
		"~saturday 28th march 2020",
		`<span class="age-chip">~11m</span>`,
		"first steps",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("kid page missing %q:\n%s", want, body)
		}
	}
	_, body = getBody(t, ts, "/milestones/louis", nil)
	if strings.Contains(body, "first steps") {
		t.Errorf("louis page should not show tom entries:\n%s", body)
	}
}

// TestMilestoneCreateValidationKeepsInput: bad date / empty text re-render
// the form as 422 with the error on top and the typed input preserved.
func TestMilestoneCreateValidationKeepsInput(t *testing.T) {
	_, ts := newTestServer(t)
	for _, c := range []struct{ name, date, text string }{
		{"bad date", "28/03/2020", "first steps"},
		{"empty text", "2020-03-28", "   "},
	} {
		form := url.Values{}
		form.Set("date", c.date)
		form.Set("approx", "on")
		form.Set("text", c.text)
		res, body := postForm(t, ts, "/milestones/louis/new", form)
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: POST = %d, want 422", c.name, res.StatusCode)
		}
		if !strings.Contains(body, `<p class="error" role="alert">`) {
			t.Errorf("%s: error banner missing:\n%s", c.name, body)
		}
		// typed input survives the re-render (date raw, approx checked, text trimmed)
		if !strings.Contains(body, `value="`+c.date+`"`) {
			t.Errorf("%s: date not preserved:\n%s", c.name, body)
		}
		if !strings.Contains(body, `type="checkbox" name="approx" checked`) {
			t.Errorf("%s: approx checkbox should stay checked:\n%s", c.name, body)
		}
	}
	// a failed create writes nothing
	if code, _ := getBody(t, ts, "/milestones/louis", nil); code != http.StatusOK {
		t.Fatalf("GET /milestones/louis = %d", code)
	}
}

// TestMilestoneEditFlow: the edit form pre-fills from the stored row, and
// POST updates the fields (approx round-trips) with created_at untouched.
func TestMilestoneEditFlow(t *testing.T) {
	st, ts := newTestServer(t)
	m := seedMilestone(t, st, "louis", "2023-03-20", true, "climbs everything")

	// pre-filled form
	code, body := getBody(t, ts, "/milestones/1/edit", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones/1/edit = %d", code)
	}
	for _, want := range []string{
		"<h1>edit milestone · louis</h1>",
		`action="/milestones/1/edit"`,
		`value="2023-03-20"`,
		`type="checkbox" name="approx" checked`,
		">climbs everything</textarea>",
		`href="/milestones/louis">cancel</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit form missing %q:\n%s", want, body)
		}
	}

	// POST: date + text change, approx flips off
	form := url.Values{}
	form.Set("date", "2023-03-21")
	form.Set("text", "climbs the wardrobe")
	res, body := postForm(t, ts, "/milestones/1/edit", form)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST edit = %d, body:\n%s", res.StatusCode, body)
	}
	if loc := res.Header.Get("Location"); loc != "/milestones/louis" {
		t.Errorf("redirect location = %q, want /milestones/louis", loc)
	}
	got, err := st.GetMilestone(m.ID)
	if err != nil {
		t.Fatalf("get after edit: %v", err)
	}
	if got.Date != "2023-03-21" || got.Approx || got.Text != "climbs the wardrobe" || got.Kid != "louis" {
		t.Errorf("edit not persisted: %+v", got)
	}
	if got.CreatedAt != m.CreatedAt {
		t.Errorf("created_at must stay: got %q, want %q", got.CreatedAt, m.CreatedAt)
	}

	// kid page shows the new content, no chip ~ prefix anymore (approx off)
	_, body = getBody(t, ts, "/milestones/louis", nil)
	for _, want := range []string{"tuesday 21st march 2023", "climbs the wardrobe"} {
		if !strings.Contains(body, want) {
			t.Errorf("kid page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "~8m") {
		t.Errorf("age chip should lose the ~ prefix (approx off):\n%s", body)
	}

	// validation failure on edit → 422 with input preserved, row untouched
	form = url.Values{}
	form.Set("date", "21/03/2023")
	form.Set("text", "edited text")
	res, body = postForm(t, ts, "/milestones/1/edit", form)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("bad date edit = %d, want 422", res.StatusCode)
	}
	if !strings.Contains(body, "edited text") {
		t.Errorf("typed text should survive the 422:\n%s", body)
	}
	got, _ = st.GetMilestone(m.ID)
	if got.Text != "climbs the wardrobe" {
		t.Errorf("failed edit must not write: %+v", got)
	}
}

// TestMilestoneEditNotFound: unknown or malformed ids 404 on both GET and
// POST — /milestones/{id}/edit routes to the edit handler, not the kid page.
func TestMilestoneEditNotFound(t *testing.T) {
	st, ts := newTestServer(t)
	seedMilestone(t, st, "tom", "2019-04-23", false, "born 6:14, 3.042kg")
	for _, path := range []string{"/milestones/999/edit", "/milestones/abc/edit", "/milestones/0/edit"} {
		if code, _ := getBody(t, ts, path, nil); code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, code)
		}
		form := url.Values{}
		form.Set("date", "2020-01-01")
		form.Set("text", "x")
		res, _ := postForm(t, ts, path, form)
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, res.StatusCode)
		}
	}
}

// TestMilestonesKidPageHasAddAndEditLinks: the kid page carries the
// "+ add milestone" primary button in its page head and a muted "edit" link
// on every timeline entry.
func TestMilestonesKidPageHasAddAndEditLinks(t *testing.T) {
	st, ts := newTestServer(t)
	seedMilestone(t, st, "tom", "2019-04-23", false, "born 6:14, 3.042kg")
	seedMilestone(t, st, "tom", "2021-02-02", false, "first word")
	code, body := getBody(t, ts, "/milestones/tom", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones/tom = %d", code)
	}
	if !strings.Contains(body, `<a class="btn primary" href="/milestones/tom/new">+ add milestone</a>`) {
		t.Errorf("kid page missing the + add milestone button:\n%s", body)
	}
	if got := strings.Count(body, `<a class="muted tl-edit" href="/milestones/`); got != 2 {
		t.Errorf("kid page should carry 2 edit links, got %d:\n%s", got, body)
	}
	if !strings.Contains(body, `<a class="muted tl-edit" href="/milestones/1/edit">edit</a>`) {
		t.Errorf("kid page missing the first entry's edit link:\n%s", body)
	}
}

// TestMilestonesRouting: the 3-segment milestone routes coexist with the
// 2-segment kid page — {id}/edit follows /quotes/{id}/edit, and {kid}/new
// routes to the add form for a real kid name (RegisterRoutes would panic at
// setup time if the patterns collided).
func TestMilestonesRouting(t *testing.T) {
	st, ts := newTestServer(t)
	seedMilestone(t, st, "tom", "2019-04-23", false, "born 6:14, 3.042kg")

	// /milestones/tom → the kid page (h1 + timeline), not a form
	_, body := getBody(t, ts, "/milestones/tom", nil)
	if !strings.Contains(body, "<h1>tom</h1>") || !strings.Contains(body, `<ol class="timeline">`) {
		t.Errorf("/milestones/tom should be the kid page:\n%s", body)
	}

	// /milestones/tom/new → the add form (kid from the path)
	code, body := getBody(t, ts, "/milestones/tom/new", nil)
	if code != http.StatusOK || !strings.Contains(body, `action="/milestones/tom/new"`) {
		t.Errorf("/milestones/tom/new should be the add form:\n%s", body)
	}

	// /milestones/1/edit → the edit form for the stored milestone (would be
	// 404 if the {id} were mistaken for a kid)
	code, body = getBody(t, ts, "/milestones/1/edit", nil)
	if code != http.StatusOK || !strings.Contains(body, "<h1>edit milestone · tom</h1>") {
		t.Errorf("/milestones/1/edit should be the edit form:\n%s", body)
	}
}

func TestKidPagesPrefilter(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12",
		store.Line{Speaker: "תום", Text: "tom line"},
		store.Line{Speaker: "אמא", Text: "mixed conversation"},
	)
	seedQuote(t, st, "2025-12-11", store.Line{Speaker: "לואי", Text: "louis line"})
	seedQuote(t, st, "2025-12-10", store.Line{Speaker: "סבא", Text: "grown-up line"})

	// /tom: quotes with ≥1 tom line — mixed conversations included
	code, body := getBody(t, ts, "/tom", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /tom = %d", code)
	}
	for _, want := range []string{"tom line", "mixed conversation", "<h1>tom</h1>"} {
		if !strings.Contains(body, want) {
			t.Errorf("/tom missing %q:\n%s", want, body)
		}
	}
	for _, banned := range []string{"louis line", "grown-up line"} {
		if strings.Contains(body, banned) {
			t.Errorf("/tom should not show %q:\n%s", banned, body)
		}
	}

	// /louis mirrors it
	_, body = getBody(t, ts, "/louis", nil)
	for _, want := range []string{"louis line", "<h1>louis</h1>"} {
		if !strings.Contains(body, want) {
			t.Errorf("/louis missing %q:\n%s", want, body)
		}
	}
	for _, banned := range []string{"tom line", "mixed conversation", "grown-up line"} {
		if strings.Contains(body, banned) {
			t.Errorf("/louis should not show %q:\n%s", banned, body)
		}
	}
}

func TestKidPageHidesSpeakerDropdown(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "תום", Text: "line"})

	// kid page: no speaker dropdown (it's implied), month + search stay
	_, body := getBody(t, ts, "/tom", nil)
	if strings.Contains(body, `<select name="speaker"`) {
		t.Errorf("/tom should hide the speaker dropdown:\n%s", body)
	}
	for _, want := range []string{`<select name="month"`, `name="q"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/tom missing %q:\n%s", want, body)
		}
	}

	// the all-quotes list keeps the dropdown
	_, body = getBody(t, ts, "/quotes", nil)
	if !strings.Contains(body, `<select name="speaker"`) {
		t.Errorf("/quotes should show the speaker dropdown:\n%s", body)
	}
}

func TestKidPageFiltersKeepPath(t *testing.T) {
	st, ts := newTestServer(t)
	for i := 0; i < pageSize+1; i++ {
		seedQuote(t, st, "2025-12-12", store.Line{Speaker: "תום", Text: "banana line"})
	}
	seedQuote(t, st, "2025-12-13", store.Line{Speaker: "סבא", Text: "unrelated"})

	// pager keeps the kid path, with and without other filters
	_, body := getBody(t, ts, "/tom", nil)
	if !strings.Contains(body, `href="/tom?page=1"`) {
		t.Errorf("/tom pager should keep the kid path:\n%s", body)
	}
	_, body = getBody(t, ts, "/tom?q=banana", nil)
	if !strings.Contains(body, `href="/tom?page=1&amp;q=banana"`) {
		t.Errorf("/tom pager should keep the kid path + search:\n%s", body)
	}
	if !strings.Contains(body, `action="/tom"`) {
		t.Errorf("/tom filter form should post back to the kid path:\n%s", body)
	}

	// month filter works within the kid page; the filtered empty state's
	// way out keeps the path too
	_, body = getBody(t, ts, "/tom?month=2025-11", nil)
	if !strings.Contains(body, "no quotes match") {
		t.Errorf("/tom?month=2025-11 should be empty (no tom quotes in november):\n%s", body)
	}
	if !strings.Contains(body, `href="/tom">clear filters`) {
		t.Errorf("/tom clear-filters should keep the kid path:\n%s", body)
	}

	// search on the kid page finds tom lines and excludes other kids
	_, body = getBody(t, ts, "/tom?q=banana", nil)
	if !strings.Contains(body, "banana line") || strings.Contains(body, "unrelated") {
		t.Errorf("/tom?q=banana results wrong:\n%s", body)
	}
}

func TestKidPageHTMXFragment(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "תום", Text: "hello world"})
	code, body := getBody(t, ts, "/tom?q=hello", map[string]string{"HX-Request": "true"})
	if code != http.StatusOK {
		t.Fatalf("GET /tom (htmx) = %d", code)
	}
	if strings.Contains(body, "<html") {
		t.Errorf("htmx response should be a fragment:\n%s", body)
	}
	if !strings.Contains(body, "hello world") {
		t.Errorf("fragment should show the search hit:\n%s", body)
	}
}

func TestKidPageLinksToMilestones(t *testing.T) {
	_, ts := newTestServer(t)
	_, body := getBody(t, ts, "/tom", nil)
	if !strings.Contains(body, `href="/milestones/tom"`) {
		t.Errorf("/tom should link to its own milestones page:\n%s", body)
	}
	_, body = getBody(t, ts, "/louis", nil)
	if !strings.Contains(body, `href="/milestones/louis"`) {
		t.Errorf("/louis should link to its own milestones page:\n%s", body)
	}
}

// pinClock overrides the package clock for a test, restoring it after.
func pinClock(t *testing.T, ts time.Time) {
	t.Helper()
	old := clock
	clock = func() time.Time { return ts }
	t.Cleanup(func() { clock = old })
}

// getNoRedirect does a GET without following redirects, so tests can assert
// on them.
func getNoRedirect(t *testing.T, ts *httptest.Server, path string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	res, err := noRedirect().Do(req)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func TestLandingRendersQuoteOfTheDayAndLinks(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "landing pick line"})

	code, body := getBody(t, ts, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("GET / = %d", code)
	}
	// the quote of the day, linked to its own page
	for _, want := range []string{
		"<h1>quote of the day</h1>",
		"landing pick line",
		`href="/quotes/1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("landing missing %q:\n%s", want, body)
		}
	}
	// it's the landing, not the list: no filter bar, no list container
	for _, banned := range []string{`id="quotes-list"`, `<select name="speaker"`, `<select name="month"`} {
		if strings.Contains(body, banned) {
			t.Errorf("landing should not render the list ui (%q):\n%s", banned, body)
		}
	}
}

func TestLandingEmptyState(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("GET / = %d", code)
	}
	if !strings.Contains(body, "no quotes yet") || !strings.Contains(body, `href="/quotes/new"`) {
		t.Errorf("empty landing should link to the add form:\n%s", body)
	}
	// the muted links line renders on the empty landing too — the page
	// stays navigable before the first quote exists
	if !strings.Contains(body, `class="landing-nav muted"`) {
		t.Errorf("empty landing should keep the muted links line:\n%s", body)
	}
}

// TestLandingMutedLinksLine: below the quote of the day sits one quiet
// centered line of plain muted links (tom · louis · milestones · all
// quotes · random) — the old .landing-links button cards are gone, and no
// .btn appears in the page content (the only + add quote entry is the
// topbar's, asserted in TestTopbarAddQuoteOnEveryPage).
func TestLandingMutedLinksLine(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "line"})
	_, body := getBody(t, ts, "/", nil)
	for _, want := range []string{
		`<p class="landing-nav muted">`,
		`<a href="/tom">tom</a>`,
		`<a href="/louis">louis</a>`,
		`<a href="/milestones">milestones</a>`,
		`<a href="/quotes">all quotes</a>`,
		`<a href="/random">random</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("landing links line missing %q:\n%s", want, body)
		}
	}
	for _, banned := range []string{"landing-links", `<a class="btn" href="/`} {
		if strings.Contains(body, banned) {
			t.Errorf("landing links should be plain muted links, not button cards (%q):\n%s", banned, body)
		}
	}
}

func TestLandingPickDeterministic(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-10", store.Line{Speaker: "סבא", Text: "alpha line"})
	seedQuote(t, st, "2025-12-11", store.Line{Speaker: "סבא", Text: "beta line"})
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "gamma line"})

	// same day → same pick, across loads
	pinClock(t, time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local))
	_, first := getBody(t, ts, "/", nil)
	_, second := getBody(t, ts, "/", nil)
	pick := func(body string) string {
		for _, text := range []string{"alpha line", "beta line", "gamma line"} {
			if strings.Contains(body, text) {
				return text
			}
		}
		t.Fatalf("landing shows none of the quotes:\n%s", body)
		return ""
	}
	if pick(first) != pick(second) {
		t.Errorf("pick changed between reloads: %q vs %q", pick(first), pick(second))
	}

	// across days the pick changes (loop a fixed date range — fnv is
	// deterministic, so this is stable test to test run)
	seen := map[string]bool{}
	for i := 0; i < 365; i++ {
		pinClock(t, time.Date(2026, 1, 1, 9, 0, 0, 0, time.Local).AddDate(0, 0, i))
		_, body := getBody(t, ts, "/", nil)
		seen[pick(body)] = true
	}
	if len(seen) < 2 {
		t.Errorf("pick should differ across days, always got %v", seen)
	}
}

func TestLandingRedirectsOldQueryURLs(t *testing.T) {
	_, ts := newTestServer(t)

	// bare / is the landing, no redirect
	res, body := getNoRedirect(t, ts, "/")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200 (landing):\n%s", res.StatusCode, body)
	}

	// / with query params → same params on /quotes, permanently
	for _, tc := range []struct{ in, want string }{
		{"/?q=test", "/quotes?q=test"},
		{"/?speaker=%D7%9C%D7%95%D7%90%D7%99", "/quotes?speaker=%D7%9C%D7%95%D7%90%D7%99"},
		{"/?speaker=%D7%9C%D7%95%D7%90%D7%99&page=2&q=hello", "/quotes?speaker=%D7%9C%D7%95%D7%90%D7%99&page=2&q=hello"},
	} {
		res, _ := getNoRedirect(t, ts, tc.in)
		if res.StatusCode != http.StatusMovedPermanently {
			t.Errorf("GET %s = %d, want 301", tc.in, res.StatusCode)
		}
		if loc := res.Header.Get("Location"); loc != tc.want {
			t.Errorf("GET %s redirected to %q, want %q", tc.in, loc, tc.want)
		}
	}
}

// TestQuoteCardsTapAndCopy: cards on the list, kid pages and landing are tap
// targets (data-id → app.js navigates to the quote page) and carry the
// icon-only copy button whose data-copy attribute holds the shareable plain
// text, rendered server-side so hebrew survives verbatim. The quote page gets
// the button but not the tap (edit already lives there); milestone
// cards get neither.
func TestQuoteCardsTapAndCopy(t *testing.T) {
	st, ts := newTestServer(t)
	// lines by both kids → the quote shows up on /tom and /louis as well
	in := store.Quote{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines: []store.Line{
			{Speaker: "סבא", Text: "יש לנו עוד מה להוריד?"},
			{Speaker: "לואי", Text: "לא"},
			{Speaker: "תום", Text: "me too"},
		},
	}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// the shareable plain text, verbatim in the data-copy attribute —
	// html/template escapes quotes etc. but leaves newlines raw inside the
	// quoted attribute, and the browser decodes it all back verbatim
	want := "friday 12th december 2025\n(משחקים רמיקוב)\nסבא: יש לנו עוד מה להוריד?\nלואי: לא\nתום: me too"
	wantAttr := `data-copy="` + want + `"`

	for _, path := range []string{"/quotes", "/tom", "/louis", "/"} {
		code, body := getBody(t, ts, path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, code)
		}
		if !strings.Contains(body, `data-id="1"`) {
			t.Errorf("%s card missing data-id (tap-to-view target):\n%s", path, body)
		}
		if !strings.Contains(body, `aria-label="copy quote"`) {
			t.Errorf("%s card missing the copy button:\n%s", path, body)
		}
		if !strings.Contains(body, wantAttr) {
			t.Errorf("%s copy button payload wrong, want:\n%s\nbody:\n%s", path, wantAttr, body)
		}
	}

	// htmx swaps re-render the cards: the fragment carries the same wiring
	code, body := getBody(t, ts, "/quotes", map[string]string{"HX-Request": "true"})
	if code != http.StatusOK {
		t.Fatalf("GET /quotes (htmx) = %d", code)
	}
	for _, want := range []string{`data-id="1"`, `aria-label="copy quote"`} {
		if !strings.Contains(body, want) {
			t.Errorf("htmx fragment missing %q:\n%s", want, body)
		}
	}

	// quote page: copy button yes, tap target no
	_, body = getBody(t, ts, "/quotes/1", nil)
	if !strings.Contains(body, `aria-label="copy quote"`) {
		t.Errorf("quote page missing the copy button:\n%s", body)
	}
	if strings.Contains(body, `data-id="1"`) {
		t.Errorf("quote page card should not be a tap target:\n%s", body)
	}

	// milestones are not quotes: no copy button, no tap target, but the
	// toast element (layout) is on every page
	if _, err := st.CreateMilestone("tom", "2019-04-23", false, "born 6:14, 3.042kg"); err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	_, body = getBody(t, ts, "/milestones/tom", nil)
	for _, banned := range []string{`aria-label="copy quote"`, "data-id"} {
		if strings.Contains(body, banned) {
			t.Errorf("milestone cards should not carry %q:\n%s", banned, body)
		}
	}
}

func TestToastElementOnEveryPage(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{"/", "/quotes", "/tom", "/milestones", "/milestones/tom", "/random", "/quotes/new"} {
		_, body := getBody(t, ts, path, nil)
		if !strings.Contains(body, `<div id="toast" class="toast" aria-live="polite" hidden>`) {
			t.Errorf("%s missing the toast element:\n%s", path, body)
		}
	}
}

// TestHebrewAlignmentClasses: server-side detection — a quote is hebrew when
// any letter in its content (context + line texts, digits/punct/space
// ignored) is hebrew → class "he" on the card → right-aligned css. pure
// english quotes get no class; a hebrew card with an english line keeps the
// class while dir="auto" still handles that line's bidi.
func TestHebrewAlignmentClasses(t *testing.T) {
	st, ts := newTestServer(t)
	// hebrew context + lines → he
	seedQuote(t, st, "2025-12-12",
		store.Line{Speaker: "סבא", Text: "יש לנו עוד מה להוריד?"},
		store.Line{Speaker: "לואי", Text: "לא"},
	)
	// english-only → no class
	seedQuote(t, st, "2025-12-13",
		store.Line{Speaker: "adam", Text: "hello world"},
	)
	// hebrew card with an english line → still he
	seedQuote(t, st, "2025-12-14",
		store.Line{Speaker: "לואי", Text: "אני רוצה מים"},
		store.Line{Speaker: "תום", Text: "me too"},
	)
	// english context + one short hebrew word → still he (any hebrew flips it)
	q := store.Quote{
		Date:    "2025-12-15",
		Context: "(playing remicob)",
		Lines:   []store.Line{{Speaker: "adam", Text: "say שלום please"}},
	}
	if err := st.CreateQuote(&q, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	_, body := getBody(t, ts, "/quotes", nil)
	for _, want := range []string{
		`<article class="quote he" dir="rtl" lang="he" data-id="1">`,
		`<article class="quote" data-id="2">`,
		`<article class="quote he" dir="rtl" lang="he" data-id="3">`,
		`<article class="quote he" dir="rtl" lang="he" data-id="4">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/quotes missing %q:\n%s", want, body)
		}
	}
	// mixed card: the english line keeps its per-element bidi
	if !strings.Contains(body, `<span class="text" dir="auto">me too</span>`) {
		t.Errorf("english line in a hebrew card should keep dir=\"auto\":\n%s", body)
	}

	// the quote page card aligns the same way; the history/diff block does not
	_, body = getBody(t, ts, "/quotes/1", nil)
	if !strings.Contains(body, `<article class="quote single he" dir="rtl" lang="he">`) {
		t.Errorf("quote page card missing the he class:\n%s", body)
	}
	if !strings.Contains(body, `<details class="history">`) {
		t.Errorf("history/diff should stay unaligned:\n%s", body)
	}
}

// TestMilestonesHebrewAlignment: hebrew milestone text → he class + rtl
// base direction on the timeline entry, english text → plain entry.
// Digits don't count (birth lines are mostly numbers).
func TestMilestonesHebrewAlignment(t *testing.T) {
	st, ts := newTestServer(t)
	seed := func(kid, date string, approx bool, text string) {
		t.Helper()
		if _, err := st.CreateMilestone(kid, date, approx, text); err != nil {
			t.Fatalf("create milestone %s %s: %v", kid, date, err)
		}
	}
	seed("tom", "2021-02-02", false, "first word")
	seed("louis", "2022-06-24", false, "נולד ב-13:16, 2.726kg")

	// hebrew entry carries he + dir, english stays plain
	_, body := getBody(t, ts, "/milestones/louis", nil)
	if !strings.Contains(body, `<li class="tl-item birth he" dir="rtl" lang="he">`) {
		t.Errorf("hebrew milestone should carry the he class + rtl dir:\n%s", body)
	}
	_, body = getBody(t, ts, "/milestones/tom", nil)
	if strings.Count(body, `dir="rtl"`) != 0 || strings.Count(body, `class="he`) != 0 {
		t.Errorf("english milestone should stay plain:\n%s", body)
	}
}

// TestLandingHebrewPickAlignment: the daily quote carries the same alignment
// rule. A single quote is the pick for any pinned day (offset mod 1), so the
// class follows its content.
func TestLandingHebrewPickAlignment(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12",
		store.Line{Speaker: "סבא", Text: "יש לנו עוד מה להוריד?"},
	)
	pinClock(t, time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local))
	_, body := getBody(t, ts, "/", nil)
	if !strings.Contains(body, `<article class="quote single he" dir="rtl" lang="he" data-id="1">`) {
		t.Errorf("hebrew landing pick should carry the he class:\n%s", body)
	}
}

// TestLandingEnglishPickNoClass: an english-only pick stays left-aligned.
func TestLandingEnglishPickNoClass(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12",
		store.Line{Speaker: "adam", Text: "hello world"},
	)
	pinClock(t, time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local))
	_, body := getBody(t, ts, "/", nil)
	if !strings.Contains(body, `<article class="quote single" data-id="1">`) {
		t.Errorf("english landing pick should render a plain card:\n%s", body)
	}
}

// rerollBtn is the "another →" button: hx-get re-rolls the card in place
// (outerHTML swap of the #random-quote wrapper).
const rerollBtn = `<button class="btn primary" type="button" hx-get="/random" hx-target="#random-quote" hx-swap="outerHTML">another →</button>`

// TestRandomPageRendersAndRerolls: /random shows one of the seeded quotes
// with the same card wiring as the landing (tap-to-view, copy, link to the
// quote page) plus the "another →" re-roll controls; across rolls more than
// one quote shows up.
func TestRandomPageRendersAndRerolls(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-10", store.Line{Speaker: "סבא", Text: "alpha line"})
	seedQuote(t, st, "2025-12-11", store.Line{Speaker: "סבא", Text: "beta line"})
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "gamma line"})

	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		code, body := getBody(t, ts, "/random", nil)
		if code != http.StatusOK {
			t.Fatalf("GET /random = %d", code)
		}
		if !strings.Contains(body, "<h1>random quote</h1>") {
			t.Errorf("roll %d missing the heading:\n%s", i, body)
		}
		// exactly one of the seeded quotes, with the card wiring
		roll := ""
		for _, text := range []string{"alpha line", "beta line", "gamma line"} {
			if strings.Contains(body, text) {
				roll = text
			}
		}
		if roll == "" {
			t.Fatalf("roll %d showed none of the quotes:\n%s", i, body)
		}
		seen[roll] = true
		for _, want := range []string{
			`<article class="quote single" data-id="`, // tap-to-view
			`aria-label="copy quote"`,                 // copy button
			`class="date"><a href="/quotes/`,          // link to the quote page
			rerollBtn,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("roll %d missing %q:\n%s", i, want, body)
			}
		}
	}
	if len(seen) < 2 {
		t.Errorf("rolls should show more than one quote, saw %v", seen)
	}
}

func TestRandomPageEmptyState(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/random", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /random = %d", code)
	}
	if !strings.Contains(body, "no quotes yet") || !strings.Contains(body, `href="/quotes/new"`) {
		t.Errorf("empty random page should show the empty state + add link:\n%s", body)
	}
	// no re-roll controls without quotes
	if strings.Contains(body, "another →") {
		t.Errorf("empty random page should not offer a re-roll:\n%s", body)
	}
}

// TestRandomPageHTMXFragment: the "another →" swap fetches /random with
// HX-Request and must get just the #random-quote wrapper (heading and layout
// stay put) — with the re-roll button inside, so the fresh roll stays
// re-rollable.
func TestRandomPageHTMXFragment(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "hello world"})
	code, body := getBody(t, ts, "/random", map[string]string{"HX-Request": "true"})
	if code != http.StatusOK {
		t.Fatalf("GET /random (htmx) = %d", code)
	}
	if strings.Contains(body, "<html") {
		t.Errorf("htmx response should be a fragment, got a full page:\n%s", body)
	}
	if strings.Contains(body, "<h1>") {
		t.Errorf("fragment should not repeat the page heading:\n%s", body)
	}
	for _, want := range []string{
		`id="random-quote"`,
		"hello world",
		rerollBtn,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("htmx fragment missing %q:\n%s", want, body)
		}
	}
}

// TestRandomPageControlsAboveCard: the re-roll controls render above the
// quote card — the card's height varies per roll, so controls below it would
// land at a different height every swap. asserted by order (index of the
// button < index of the card start), not just presence, on both the full
// page and the htmx fragment.
func TestRandomPageControlsAboveCard(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "hello world"})
	for _, tc := range []struct {
		name string
		hx   map[string]string
	}{
		{"full page", nil},
		{"htmx fragment", map[string]string{"HX-Request": "true"}},
	} {
		code, body := getBody(t, ts, "/random", tc.hx)
		if code != http.StatusOK {
			t.Fatalf("%s: GET /random = %d", tc.name, code)
		}
		btn := strings.Index(body, rerollBtn)
		if btn < 0 {
			t.Errorf("%s: missing the re-roll button:\n%s", tc.name, body)
			continue
		}
		card := strings.Index(body, `class="quote`)
		if card < 0 {
			t.Errorf("%s: missing the quote card:\n%s", tc.name, body)
			continue
		}
		if btn > card {
			t.Errorf("%s: re-roll button at %d should precede the card at %d:\n%s", tc.name, btn, card, body)
		}
		if !strings.Contains(body, `class="random-controls"`) {
			t.Errorf("%s: missing the random-controls wrapper:\n%s", tc.name, body)
		}
	}
}
