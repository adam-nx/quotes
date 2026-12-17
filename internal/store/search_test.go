package store

import "testing"

// createQuote is a helper: one quote, one line, fixed date 2025-12-12.
func createQuote(t *testing.T, st *Store, date, text string) Quote {
	t.Helper()
	q := Quote{Date: date, Lines: []Line{{0, "סבא", text}}}
	if err := st.CreateQuote(&q, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	return q
}

func searchIDs(t *testing.T, st *Store, f Filter) []int64 {
	t.Helper()
	quotes, err := st.ListQuotes(f, 100, 0)
	if err != nil {
		t.Fatalf("list %+v: %v", f, err)
	}
	ids := make([]int64, len(quotes))
	for i, q := range quotes {
		ids[i] = q.ID
	}
	return ids
}

func contains(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func TestSearchEnglish(t *testing.T) {
	st := openTestStore(t)
	hello := createQuote(t, st, "2025-12-12", "hello world")
	createQuote(t, st, "2025-12-13", "i want a banana")

	for _, q := range []string{"hello", "HELLO", "hello world"} {
		if ids := searchIDs(t, st, Filter{Query: q}); !contains(ids, hello.ID) {
			t.Errorf("search %q: expected quote %d, got %v", q, hello.ID, ids)
		}
	}
	// substring of the word, not a prefix — trigram handles it
	if ids := searchIDs(t, st, Filter{Query: "llo w"}); !contains(ids, hello.ID) {
		t.Errorf("mid-word search should match: %v", ids)
	}
	// nothing else matched for a stricter query
	if ids := searchIDs(t, st, Filter{Query: "hello world"}); len(ids) != 1 || ids[0] != hello.ID {
		t.Errorf("exact search should return only the one quote: %v", ids)
	}
}

func TestSearchHebrewAndTypo(t *testing.T) {
	st := openTestStore(t)
	in := Quote{
		Date: "2025-12-12",
		Lines: []Line{
			{0, "סבא", "אז תגיד לתום שתורו."},
			{0, "לואי", "תורו תום!"},
		},
	}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// plain hebrew substring
	for _, q := range []string{"תגיד", "תורו", "אז תגיד"} {
		if ids := searchIDs(t, st, Filter{Query: q}); !contains(ids, in.ID) {
			t.Errorf("search %q: expected quote %d, got %v", q, in.ID, ids)
		}
	}
	// typo: תגיד → תגיז still shares the trigrams "תגי" (and misses "גיד")
	if ids := searchIDs(t, st, Filter{Query: "תגיז"}); !contains(ids, in.ID) {
		t.Errorf("typo search תגיז should match אז תגיד לתום שתורו: %v", ids)
	}
	// english typo: "helo" shares the trigram "hel" with "hello world"
	hello := createQuote(t, st, "2025-12-13", "hello world")
	if ids := searchIDs(t, st, Filter{Query: "helo"}); !contains(ids, hello.ID) {
		t.Errorf("typo search helo should match hello world: %v", ids)
	}
}

func TestSearchSpeakerAndContext(t *testing.T) {
	st := openTestStore(t)
	in := Quote{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines:   []Line{{0, "לואי", "לא"}},
	}
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// speaker names and context are part of the indexed body
	for _, q := range []string{"לואי", "רמיקוב"} {
		if ids := searchIDs(t, st, Filter{Query: q}); !contains(ids, in.ID) {
			t.Errorf("search %q: expected quote %d, got %v", q, in.ID, ids)
		}
	}
}

func TestSearchShortQueryFallsBackToLike(t *testing.T) {
	st := openTestStore(t)
	migdal := createQuote(t, st, "2025-12-12", "בוא נבנה מגדל")

	// 2 hebrew chars: below the trigram threshold, plain LIKE
	ids := searchIDs(t, st, Filter{Query: "מג"})
	if !contains(ids, migdal.ID) {
		t.Errorf("short query מג should match via like: %v", ids)
	}
	// a 1-char query with LIKE wildcards must not match everything
	if ids := searchIDs(t, st, Filter{Query: "%"}); len(ids) != 0 {
		t.Errorf("wildcard %% should be literal, got %v", ids)
	}
	// 2-char english query is also a LIKE (case-insensitive for ascii)
	ab := createQuote(t, st, "2025-12-13", "Ab")
	if ids := searchIDs(t, st, Filter{Query: "ab"}); !contains(ids, ab.ID) {
		t.Errorf("short query ab should match via like: %v", ids)
	}
}

func TestSearchRankedByRelevance(t *testing.T) {
	st := openTestStore(t)
	// newest quote only shares one trigram; older one contains the full
	// phrase, so bm25 must rank it first despite the date order.
	createQuote(t, st, "2025-12-12", "helicopter")
	exact := createQuote(t, st, "2025-01-01", "hello world")

	quotes, err := st.ListQuotes(Filter{Query: "hello"}, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(quotes) != 2 {
		t.Fatalf("expected both quotes, got %d", len(quotes))
	}
	if quotes[0].ID != exact.ID {
		t.Errorf("best match should rank first: got order %v", []int64{quotes[0].ID, quotes[1].ID})
	}
}

func TestFilterBySpeaker(t *testing.T) {
	st := openTestStore(t)
	a := Quote{Date: "2025-12-12", Lines: []Line{{0, "סבא", "שלום"}}}
	if err := st.CreateQuote(&a, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	b := Quote{Date: "2025-12-13", Lines: []Line{
		{0, "לואי", "לא"},
		{1, "סבא", "בסדר"},
	}}
	if err := st.CreateQuote(&b, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	ids := searchIDs(t, st, Filter{Speaker: "לואי"})
	if len(ids) != 1 || ids[0] != b.ID {
		t.Errorf("speaker filter לואי: got %v, want [%d] (any line by them)", ids, b.ID)
	}
	ids = searchIDs(t, st, Filter{Speaker: "סבא"})
	if len(ids) != 2 {
		t.Errorf("speaker filter סבא should match both quotes: %v", ids)
	}
}

func TestFilterByDateRange(t *testing.T) {
	st := openTestStore(t)
	createQuote(t, st, "2025-11-30", "november")
	createQuote(t, st, "2025-12-01", "first")
	dec := createQuote(t, st, "2025-12-31", "last")

	// month bounds are inclusive on both ends
	ids := searchIDs(t, st, Filter{From: "2025-12-01", To: "2025-12-31"})
	if len(ids) != 2 {
		t.Errorf("december only: got %v", ids)
	}
	if !contains(ids, dec.ID) {
		t.Errorf("last day of month missing: %v", ids)
	}
	// unknown speaker filters to nothing
	if ids := searchIDs(t, st, Filter{Speaker: "no one"}); len(ids) != 0 {
		t.Errorf("unknown speaker should match nothing: %v", ids)
	}
}

func TestFiltersCombine(t *testing.T) {
	st := openTestStore(t)
	createQuote(t, st, "2025-11-01", "old banana")
	decoy := Quote{Date: "2025-12-01", Lines: []Line{{0, "לואי", "banana"}}}
	if err := st.CreateQuote(&decoy, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	want := Quote{Date: "2025-12-02", Lines: []Line{{0, "סבא", "banana split"}}}
	if err := st.CreateQuote(&want, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	f := Filter{Speaker: "סבא", From: "2025-12-01", To: "2025-12-31", Query: "banana"}
	ids := searchIDs(t, st, f)
	if len(ids) != 1 || ids[0] != want.ID {
		t.Errorf("combined filter: got %v, want [%d]", ids, want.ID)
	}
	n, err := st.CountQuotes(f)
	if err != nil || n != 1 {
		t.Errorf("count with combined filter = %d, err %v; want 1", n, err)
	}
}

func TestFTSStaysInSync(t *testing.T) {
	st := openTestStore(t)
	q := createQuote(t, st, "2025-12-12", "alpha beta")
	if ids := searchIDs(t, st, Filter{Query: "alpha"}); len(ids) != 1 {
		t.Fatalf("search right after create: %v", ids)
	}

	// update: old text stops matching, new text starts
	q.Lines[0].Text = "gamma delta"
	if err := st.UpdateQuote(&q, "adam"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if ids := searchIDs(t, st, Filter{Query: "alpha"}); len(ids) != 0 {
		t.Errorf("old text still matches after update: %v", ids)
	}
	if ids := searchIDs(t, st, Filter{Query: "gamma"}); !contains(ids, q.ID) {
		t.Errorf("new text does not match after update: %v", ids)
	}

	// delete: nothing matches
	if err := st.DeleteQuote(q.ID, "adam"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if ids := searchIDs(t, st, Filter{Query: "gamma"}); len(ids) != 0 {
		t.Errorf("deleted quote still matches: %v", ids)
	}
}

func TestListMonths(t *testing.T) {
	st := openTestStore(t)
	createQuote(t, st, "2025-11-01", "one")
	createQuote(t, st, "2025-12-01", "two")
	createQuote(t, st, "2025-12-02", "three")
	createQuote(t, st, "2024-01-01", "four")

	months, err := st.ListMonths()
	if err != nil {
		t.Fatalf("list months: %v", err)
	}
	want := []string{"2025-12", "2025-11", "2024-01"}
	if len(months) != len(want) {
		t.Fatalf("months = %v, want %v", months, want)
	}
	for i, m := range want {
		if months[i] != m {
			t.Errorf("months = %v, want %v", months, want)
			break
		}
	}
}
