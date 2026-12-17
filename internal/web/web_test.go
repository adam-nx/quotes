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

func TestUpdateAndDelete(t *testing.T) {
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

	res, _ = postForm(t, ts, "/quotes/1/delete", url.Values{})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST delete = %d", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); loc != "/quotes" {
		t.Errorf("delete redirect = %q", loc)
	}
	if code, _ := getBody(t, ts, "/quotes/1", nil); code != http.StatusNotFound {
		t.Errorf("GET deleted quote = %d, want 404", code)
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

func TestMilestonesPage(t *testing.T) {
	st, ts := newTestServer(t)
	seed := func(kid, date string, approx bool, text string) {
		t.Helper()
		if _, err := st.CreateMilestone(kid, date, approx, text); err != nil {
			t.Fatalf("create milestone %s %s: %v", kid, date, err)
		}
	}
	// inserted out of order on purpose: the page shows each kid chronologically
	seed("tom", "2021-02-02", false, "first word")
	seed("tom", "2019-04-23", false, "born 6:14, 3.042kg")
	seed("louis", "2023-03-20", true, "climbs everything")
	seed("louis", "2022-06-24", false, "born at 13:16, 2.726kg")

	code, body := getBody(t, ts, "/milestones", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones = %d", code)
	}
	for _, want := range []string{
		// both kids get their own section (tom first — the older kid)
		`<section class="kid" id="tom">`,
		`<section class="kid" id="louis">`,
		"<h2>tom</h2>",
		"<h2>louis</h2>",
		// birth lines open each section
		"born 6:14, 3.042kg",
		"born at 13:16, 2.726kg",
		// exact dates use dateFmt, approx dates read "around <month year>"
		"tuesday 23rd april 2019",
		"around march 2023",
		// bidi on the milestone text
		`<p class="text" dir="auto">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("milestones page missing %q:\n%s", want, body)
		}
	}
	// approx dates use the month-year form, not the full dateFmt
	if strings.Contains(body, "20th march 2023") {
		t.Errorf("approx milestone should read %q, not a full date:\n%s", "around march 2023", body)
	}
	// chronological within each kid: birth line first, later entries after
	for _, pair := range [][2]string{
		{"born 6:14, 3.042kg", "first word"},
		{"born at 13:16, 2.726kg", "climbs everything"},
	} {
		if strings.Index(body, pair[0]) > strings.Index(body, pair[1]) {
			t.Errorf("milestones not chronological: %q should come before %q", pair[0], pair[1])
		}
	}
	// tom section (older kid) comes before louis
	if strings.Index(body, `<section class="kid" id="tom">`) > strings.Index(body, `<section class="kid" id="louis">`) {
		t.Errorf("tom section should come before louis")
	}
}

func TestMilestonesPageEmptyState(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/milestones", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /milestones = %d", code)
	}
	if !strings.Contains(body, "none yet.") {
		t.Errorf("empty sections should say %q:\n%s", "none yet.", body)
	}
}

// TestNavMenu: the layout's navigation is one <details class="menu">
// dropdown (details/summary is keyboard-focusable, no JS needed to
// open/close) whose .menu-links panel carries every page — so all pages
// stay reachable from the topbar. brand + the user picker stay in the bar.
func TestNavMenu(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{"/", "/quotes", "/tom", "/louis", "/milestones", "/random", "/quotes/new"} {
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

// seedQuote creates one quote so kid-page tests don't repeat the boilerplate.
func seedQuote(t *testing.T, st *store.Store, date string, lines ...store.Line) {
	t.Helper()
	q := store.Quote{Date: date, Lines: lines}
	if err := st.CreateQuote(&q, "adam"); err != nil {
		t.Fatalf("create: %v", err)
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

func TestKidPageLinksToMilestonesAnchor(t *testing.T) {
	_, ts := newTestServer(t)
	_, body := getBody(t, ts, "/tom", nil)
	if !strings.Contains(body, `href="/milestones#tom"`) {
		t.Errorf("/tom should link to its milestones anchor:\n%s", body)
	}
	_, body = getBody(t, ts, "/louis", nil)
	if !strings.Contains(body, `href="/milestones#louis"`) {
		t.Errorf("/louis should link to its milestones anchor:\n%s", body)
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
}

func TestLandingLinksOut(t *testing.T) {
	st, ts := newTestServer(t)
	seedQuote(t, st, "2025-12-12", store.Line{Speaker: "סבא", Text: "line"})
	_, body := getBody(t, ts, "/", nil)
	for _, want := range []string{
		`href="/tom"`, `href="/louis"`, `href="/milestones"`,
		`href="/quotes"`, `href="/random"`, `href="/quotes/new"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("landing missing link %q:\n%s", want, body)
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
// targets (data-id → app.js navigates to the edit flow) and carry the
// icon-only copy button whose data-copy attribute holds the shareable plain
// text, rendered server-side so hebrew survives verbatim. The quote page gets
// the button but not the tap (edit/delete already live there); milestone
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
			t.Errorf("%s card missing data-id (tap-to-edit target):\n%s", path, body)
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
	_, body = getBody(t, ts, "/milestones", nil)
	for _, banned := range []string{`aria-label="copy quote"`, "data-id"} {
		if strings.Contains(body, banned) {
			t.Errorf("milestone cards should not carry %q:\n%s", banned, body)
		}
	}
}

func TestToastElementOnEveryPage(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{"/", "/quotes", "/tom", "/milestones", "/random", "/quotes/new"} {
		_, body := getBody(t, ts, path, nil)
		if !strings.Contains(body, `<div id="toast" class="toast" aria-live="polite" hidden>`) {
			t.Errorf("%s missing the toast element:\n%s", path, body)
		}
	}
}

// TestHebrewAlignmentClasses: server-side detection — a quote is hebrew when
// the majority of its letters (context + line texts, digits/punct/space
// ignored) are hebrew → class "he" on the card → right-aligned css. english
// quotes get no class; a hebrew card with an english line keeps the class
// while dir="auto" still handles that line's bidi.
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
	// english context + one short hebrew word → english majority → no class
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
		`<article class="quote" data-id="4">`,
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

// TestMilestonesHebrewAlignment: hebrew milestone text → he class on the
// card, english text → plain card. Digits don't count (birth lines are
// mostly numbers).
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

	_, body := getBody(t, ts, "/milestones", nil)
	if got := strings.Count(body, `<article class="quote he" dir="rtl" lang="he">`); got != 1 {
		t.Errorf("hebrew milestone should render exactly one he card, got %d:\n%s", got, body)
	}
	if got := strings.Count(body, `<article class="quote">`); got != 1 {
		t.Errorf("english milestone should render exactly one plain card, got %d:\n%s", got, body)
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
// with the same card wiring as the landing (tap-to-edit, copy, link to the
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
			`<article class="quote single" data-id="`, // tap-to-edit
			`aria-label="copy quote"`,                 // copy button
			`class="date"><a href="/quotes/`,          // link to the quote page
			rerollBtn,
			`<p class="muted"><a href="/random">another →</a></p>`, // no-js fallback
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
