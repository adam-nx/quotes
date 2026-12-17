package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"quotes/internal/store"
)

// apiCall sends a json api request and returns the status and body.
func apiCall(t *testing.T, ts *httptest.Server, method, path, body string, cookies ...*http.Cookie) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, string(b)
}

// decodeAPI unmarshals an api response body into a map.
func decodeAPI(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("bad json response: %v\n%s", err, body)
	}
	return m
}

// countItems returns the length of a json array field.
func countItems(t *testing.T, res map[string]any, field string) int {
	t.Helper()
	arr, ok := res[field].([]any)
	if !ok {
		t.Fatalf("response field %q is not a list: %v", field, res)
	}
	return len(arr)
}

const exampleJSON = `{"date":"2025-12-12","context":"(משחקים רמיקוב)",` +
	`"lines":[{"speaker":"סבא","text":"יש לנו עוד מה להוריד?"},{"speaker":"לואי","text":"לא"}]}`

func TestAPICreateSingle(t *testing.T) {
	st, ts := newTestServer(t)
	code, body := apiCall(t, ts, "POST", "/api/quotes", exampleJSON)
	if code != http.StatusCreated {
		t.Fatalf("POST /api/quotes = %d, body:\n%s", code, body)
	}
	res := decodeAPI(t, body)
	if n := countItems(t, res, "created"); n != 1 {
		t.Fatalf("expected 1 created quote, got %d", n)
	}
	created := res["created"].([]any)[0].(map[string]any)
	if id := created["id"].(float64); id == 0 {
		t.Errorf("created quote has no id: %v", created)
	}
	if created["date"] != "2025-12-12" || created["context"] != "(משחקים רמיקוב)" {
		t.Errorf("created quote round-trip wrong: %v", created)
	}

	// GET round-trips the same content
	code, body = apiCall(t, ts, "GET", "/api/quotes/1", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/quotes/1 = %d, body:\n%s", code, body)
	}
	for _, want := range []string{"יש לנו עוד מה להוריד?", "לואי", "2025-12-12"} {
		if !strings.Contains(body, want) {
			t.Errorf("GET quote missing %q:\n%s", want, body)
		}
	}

	// the revision is stamped with the default user (adam — no cookie, no body user)
	revs, err := st.ListRevisions(1)
	if err != nil || len(revs) != 1 {
		t.Fatalf("revisions: %v %v", revs, err)
	}
	if revs[0].Kind != "create" || revs[0].User != "adam" {
		t.Errorf("revision = %+v, want create by adam", revs[0])
	}
}

func TestAPIBulkCreateAndDedupe(t *testing.T) {
	st, ts := newTestServer(t)
	chunk := `[{"date":"2025-12-12","lines":[{"speaker":"סבא","text":"one"}]},` +
		`{"date":"2025-12-13","lines":[{"speaker":"לואי","text":"two"}]}]`

	// bulk create
	code, body := apiCall(t, ts, "POST", "/api/quotes", chunk)
	if code != http.StatusCreated {
		t.Fatalf("POST bulk = %d, body:\n%s", code, body)
	}
	if res := decodeAPI(t, body); countItems(t, res, "created") != 2 {
		t.Fatalf("expected 2 created, got %v", res)
	}

	// the same chunk again with dedupe=true → everything skipped, nothing new
	code, body = apiCall(t, ts, "POST", "/api/quotes?dedupe=true", chunk)
	if code != http.StatusOK {
		t.Fatalf("deduped re-post = %d (want 200, nothing created), body:\n%s", code, body)
	}
	if res := decodeAPI(t, body); countItems(t, res, "created") != 0 || countItems(t, res, "skipped") != 2 {
		t.Fatalf("dedupe response wrong: %v", res)
	}
	_, body = apiCall(t, ts, "GET", "/api/quotes", "")
	if res := decodeAPI(t, body); res["total"].(float64) != 2 {
		t.Fatalf("deduped re-post changed the total: %v", res)
	}

	// a mixed chunk: one duplicate, one new — only the new one is created
	mixed := `[{"date":"2025-12-12","lines":[{"speaker":"סבא","text":"one"}]},` +
		`{"date":"2025-12-14","lines":[{"speaker":"אמא","text":"three"}]}]`
	code, body = apiCall(t, ts, "POST", "/api/quotes?dedupe=true", mixed)
	if code != http.StatusCreated {
		t.Fatalf("mixed chunk = %d, body:\n%s", code, body)
	}
	if res := decodeAPI(t, body); countItems(t, res, "created") != 1 || countItems(t, res, "skipped") != 1 {
		t.Fatalf("mixed chunk response wrong: %v", res)
	}
	// the new speaker was auto-created by the api
	speakers, _ := st.ListSpeakers()
	var found bool
	for _, sp := range speakers {
		if sp.Name == "אמא" {
			found = true
		}
	}
	if !found {
		t.Errorf("unknown speaker not auto-created via api: %v", speakers)
	}

	// without dedupe, exact duplicates are allowed (kids repeat themselves)
	code, body = apiCall(t, ts, "POST", "/api/quotes", chunk)
	if code != http.StatusCreated {
		t.Fatalf("duplicate post without dedupe = %d, body:\n%s", code, body)
	}
	_, body = apiCall(t, ts, "GET", "/api/quotes", "")
	if res := decodeAPI(t, body); res["total"].(float64) != 5 {
		t.Fatalf("expected total 5 after un-deduped post, got %v", res)
	}
}

func TestAPIValidationAndAtomicity(t *testing.T) {
	_, ts := newTestServer(t)

	// no lines
	code, body := apiCall(t, ts, "POST", "/api/quotes", `{"date":"2025-12-12","lines":[]}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "at least one line") {
		t.Fatalf("no-lines post = %d %q", code, body)
	}
	// bad date
	code, body = apiCall(t, ts, "POST", "/api/quotes",
		`{"date":"12/12/2025","lines":[{"speaker":"סבא","text":"x"}]}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "date") {
		t.Fatalf("bad-date post = %d %q", code, body)
	}
	// not json at all
	code, body = apiCall(t, ts, "POST", "/api/quotes", `this is not json`)
	if code != http.StatusBadRequest || !strings.Contains(body, `"error"`) {
		t.Fatalf("garbage post = %d %q", code, body)
	}

	// one bad item fails the whole chunk — and nothing half-lands
	chunk := `[{"date":"2025-12-12","lines":[{"speaker":"סבא","text":"ok"}]},` +
		`{"date":"","lines":[{"speaker":"סבא","text":"no date"}]}]`
	code, body = apiCall(t, ts, "POST", "/api/quotes", chunk)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "quotes[1]") {
		t.Fatalf("bad-item post = %d %q, want 422 naming quotes[1]", code, body)
	}
	_, body = apiCall(t, ts, "GET", "/api/quotes", "")
	if res := decodeAPI(t, body); res["total"].(float64) != 0 {
		t.Fatalf("failed chunk must not write anything: %v", res)
	}
}

func TestAPIListFiltersAndPaging(t *testing.T) {
	st, ts := newTestServer(t)
	seed := []store.Quote{
		{Date: "2025-11-01", Lines: []store.Line{{Speaker: "סבא", Text: "november line"}}},
		{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "december banana"}}},
		{Date: "2025-12-13", Lines: []store.Line{{Speaker: "לואי", Text: "me too"}}},
	}
	for i := range seed {
		if err := st.CreateQuote(&seed[i], "adam"); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	// all quotes, newest first, total + round trip
	code, body := apiCall(t, ts, "GET", "/api/quotes", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/quotes = %d", code)
	}
	res := decodeAPI(t, body)
	if res["total"].(float64) != 3 || countItems(t, res, "quotes") != 3 {
		t.Fatalf("list wrong: %v", res)
	}
	first := res["quotes"].([]any)[0].(map[string]any)
	if first["date"] != "2025-12-13" {
		t.Errorf("newest first broken: %v", first)
	}

	// speaker filter
	_, body = apiCall(t, ts, "GET", "/api/quotes?speaker="+("לואי"), "")
	if res := decodeAPI(t, body); res["total"].(float64) != 1 {
		t.Errorf("speaker filter wrong: %v", res)
	}
	// date range
	_, body = apiCall(t, ts, "GET", "/api/quotes?from=2025-12-01&to=2025-12-31", "")
	if res := decodeAPI(t, body); res["total"].(float64) != 2 {
		t.Errorf("date filter wrong: %v", res)
	}
	// search (hits the fts5 trigram index like the ui)
	_, body = apiCall(t, ts, "GET", "/api/quotes?q=banana", "")
	if res := decodeAPI(t, body); res["total"].(float64) != 1 {
		t.Errorf("search wrong: %v", res)
	}
	// limit/offset paging
	_, body = apiCall(t, ts, "GET", "/api/quotes?limit=2&offset=1", "")
	res = decodeAPI(t, body)
	if res["total"].(float64) != 3 || countItems(t, res, "quotes") != 2 {
		t.Fatalf("paging wrong: %v", res)
	}
	if q := res["quotes"].([]any)[0].(map[string]any); q["date"] != "2025-12-12" {
		t.Errorf("offset 1 should start at the second-newest: %v", q)
	}

	// bad params are rejected, not silently ignored
	for _, p := range []string{"from=nope", "limit=x", "limit=0", "offset=-1"} {
		if code, _ := apiCall(t, ts, "GET", "/api/quotes?"+p, ""); code != http.StatusBadRequest {
			t.Errorf("GET /api/quotes?%s = %d, want 400", p, code)
		}
	}
}

func TestAPIUpdateDelete(t *testing.T) {
	st, ts := newTestServer(t)
	in := store.Quote{Date: "2025-12-12", Lines: []store.Line{{Speaker: "סבא", Text: "original"}}}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// PUT replaces the content and stamps the body user on the revision
	code, body := apiCall(t, ts, "PUT", "/api/quotes/1",
		`{"date":"2025-12-13","lines":[{"speaker":"תום","text":"edited"}],"user":"natalie"}`)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d, body:\n%s", code, body)
	}
	if res := decodeAPI(t, body); res["date"] != "2025-12-13" {
		t.Errorf("PUT response wrong: %v", res)
	}
	q, err := st.GetQuote(1)
	if err != nil || q.Lines[0].Text != "edited" {
		t.Fatalf("update not persisted: %v %v", q, err)
	}
	revs, _ := st.ListRevisions(1)
	if len(revs) != 2 || revs[0].Kind != "update" || revs[0].User != "natalie" {
		t.Fatalf("update revision wrong: %+v", revs)
	}
	// hash follows the new content
	if id, err := st.FindDuplicate(&q); err != nil || id != 1 {
		t.Errorf("updated content should hash to quote 1: id=%d err=%v", id, err)
	}

	// PUT validation + missing quote
	if code, _ := apiCall(t, ts, "PUT", "/api/quotes/1", `{"date":"2025-12-13","lines":[]}`); code != http.StatusUnprocessableEntity {
		t.Errorf("PUT with no lines = %d, want 422", code)
	}
	if code, _ := apiCall(t, ts, "PUT", "/api/quotes/999", exampleJSON); code != http.StatusNotFound {
		t.Errorf("PUT missing = %d, want 404", code)
	}

	// DELETE, then everything 404s
	code, body = apiCall(t, ts, "DELETE", "/api/quotes/1", "")
	if code != http.StatusOK || !strings.Contains(body, `"deleted":true`) {
		t.Fatalf("DELETE = %d %q", code, body)
	}
	if code, _ := apiCall(t, ts, "GET", "/api/quotes/1", ""); code != http.StatusNotFound {
		t.Errorf("GET deleted = %d, want 404", code)
	}
	if code, _ := apiCall(t, ts, "DELETE", "/api/quotes/1", ""); code != http.StatusNotFound {
		t.Errorf("DELETE again = %d, want 404", code)
	}

	// the content stays recoverable in the revisions log
	revs, _ = st.ListRevisions(1)
	if len(revs) != 3 || revs[0].Kind != "delete" || revs[0].Before == nil {
		t.Fatalf("delete revision must keep the content: %+v", revs)
	}
	if revs[0].Before.Lines[0].Text != "edited" {
		t.Errorf("delete revision content wrong: %+v", revs[0].Before)
	}
}

func TestAPISpeakers(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := apiCall(t, ts, "POST", "/api/quotes",
		`{"date":"2025-12-12","lines":[{"speaker":"אמא","text":"hi"}]}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	code, body = apiCall(t, ts, "GET", "/api/speakers", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/speakers = %d", code)
	}
	res := decodeAPI(t, body)
	speakers, ok := res["speakers"].([]any)
	if !ok || len(speakers) == 0 {
		t.Fatalf("speakers response wrong: %v", res)
	}
	names := map[string]bool{}
	for _, sp := range speakers {
		names[sp.(map[string]any)["name"].(string)] = true
	}
	for _, want := range append([]string{"אמא"}, store.SeedSpeakers...) {
		if !names[want] {
			t.Errorf("speakers missing %q: %v", want, names)
		}
	}
}

func TestAPIUserResolution(t *testing.T) {
	st, ts := newTestServer(t)
	quote := `"lines":[{"speaker":"סבא","text":"user test"}]`

	// body user wins when it names a real user
	if code, _ := apiCall(t, ts, "POST", "/api/quotes", `{"date":"2025-12-12","user":"natalie",`+quote+`}`); code != http.StatusCreated {
		t.Fatalf("create 1 = %d", code)
	}
	revs, _ := st.ListRevisions(1)
	if revs[0].User != "natalie" {
		t.Errorf("body user = %q, want natalie", revs[0].User)
	}

	// unknown body user falls back to the cookie
	cookie := &http.Cookie{Name: "user", Value: "natalie"}
	if code, _ := apiCall(t, ts, "POST", "/api/quotes", `{"date":"2025-12-12","user":"stranger",`+quote+`}`, cookie); code != http.StatusCreated {
		t.Fatalf("create 2 = %d", code)
	}
	revs, _ = st.ListRevisions(2)
	if revs[0].User != "natalie" {
		t.Errorf("unknown body user + cookie = %q, want natalie", revs[0].User)
	}

	// no valid body user and no cookie → adam
	if code, _ := apiCall(t, ts, "POST", "/api/quotes", `{"date":"2025-12-12","user":"stranger",`+quote+`}`); code != http.StatusCreated {
		t.Fatalf("create 3 = %d", code)
	}
	revs, _ = st.ListRevisions(3)
	if revs[0].User != "adam" {
		t.Errorf("unknown body user, no cookie = %q, want adam", revs[0].User)
	}
}

func TestAPIQuote404s(t *testing.T) {
	_, ts := newTestServer(t)
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		if code, _ := apiCall(t, ts, m, "/api/quotes/999", exampleJSON); code != http.StatusNotFound {
			t.Errorf("%s missing quote = %d, want 404", m, code)
		}
	}
	if code, _ := apiCall(t, ts, "GET", "/api/quotes/abc", ""); code != http.StatusNotFound {
		t.Errorf("GET bad id = %d, want 404", code)
	}
}
