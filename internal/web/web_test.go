package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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
	code, body := getBody(t, ts, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("GET / = %d", code)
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
	code, body := getBody(t, ts, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("GET / = %d", code)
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
	if loc := res.Header.Get("Location"); loc != "/" {
		t.Errorf("delete redirect = %q", loc)
	}
	if code, _ := getBody(t, ts, "/quotes/1", nil); code != http.StatusNotFound {
		t.Errorf("GET deleted quote = %d, want 404", code)
	}
}

func TestHTMXListFragment(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := getBody(t, ts, "/", map[string]string{"HX-Request": "true"})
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

func TestPaginationLinks(t *testing.T) {
	st, ts := newTestServer(t)
	for i := 0; i < pageSize+1; i++ {
		q := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "line"}}}
		if err := st.CreateQuote(&q, "adam"); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	_, body := getBody(t, ts, "/", nil)
	if !strings.Contains(body, "older →") || strings.Contains(body, "← newer") {
		t.Errorf("page 1 should show only an older link")
	}
	_, body = getBody(t, ts, "/?page=1", nil)
	if !strings.Contains(body, "← newer") || strings.Contains(body, "older →") {
		t.Errorf("last page should show only a newer link")
	}
	code, _ := getBody(t, ts, "/?page=99", nil)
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
	code, body := getBody(t, ts, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("GET / = %d", code)
	}
	for _, want := range []string{
		`<select name="speaker"`,
		`<option value="">all speakers</option>`,
		`<option value="סבא">סבא</option>`,
		`<select name="month"`,
		`<option value="2025-12">december 2025</option>`,
		`name="q"`,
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
	_, body := getBody(t, ts, "/?speaker="+url.QueryEscape("לואי"), nil)
	if !strings.Contains(body, "december line") || strings.Contains(body, "november line") {
		t.Errorf("speaker filter wrong:\n%s", body)
	}

	// month filter + selected option round-trips
	_, body = getBody(t, ts, "/?month=2025-11", nil)
	if !strings.Contains(body, "november line") || strings.Contains(body, "december line") {
		t.Errorf("month filter wrong:\n%s", body)
	}
	if !strings.Contains(body, `<option value="2025-11" selected>`) {
		t.Errorf("month option not marked selected:\n%s", body)
	}

	// filters + no match → the filtered empty state, with a way out
	_, body = getBody(t, ts, "/?q=nothingmatches", nil)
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
	_, body := getBody(t, ts, "/?q=banana", nil)
	if !strings.Contains(body, "banana line") || strings.Contains(body, "unrelated") {
		t.Errorf("search results wrong:\n%s", body)
	}
	if !strings.Contains(body, `href="/?page=1&amp;q=banana"`) {
		t.Errorf("pager link should keep the search query:\n%s", body)
	}
}

func TestHTMXFragmentWithFilters(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "hello world"}}}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	code, body := getBody(t, ts, "/?q=hello", map[string]string{"HX-Request": "true"})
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
