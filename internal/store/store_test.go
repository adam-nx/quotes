package store

import (
	"errors"
	"testing"
	"time"
)

// exampleQuote is the sample quote from prompt.md.
func exampleQuote() Quote {
	return Quote{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines: []Line{
			{0, "סבא", "יש לנו עוד מה להוריד?"},
			{0, "לואי", "לא"},
			{0, "סבא", "אז תגיד לתום שתורו."},
			{0, "לואי", "תורו תום!"},
		},
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestOpenSeedsSpeakers(t *testing.T) {
	st := openTestStore(t)
	speakers, err := st.ListSpeakers()
	if err != nil {
		t.Fatalf("list speakers: %v", err)
	}
	if len(speakers) != len(SeedSpeakers) {
		t.Fatalf("expected %d seeded speakers, got %d", len(SeedSpeakers), len(speakers))
	}
	// users are a fixed list, not a table
	if len(Users) != 2 {
		t.Errorf("expected 2 fixed users, got %v", Users)
	}
}

func TestCreateGetQuote(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if in.ID == 0 {
		t.Fatal("create did not set the id")
	}

	got, err := st.GetQuote(in.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Date != in.Date || got.Context != in.Context {
		t.Errorf("date/context mismatch: got %+v", got)
	}
	if len(got.Lines) != len(in.Lines) {
		t.Fatalf("expected %d lines, got %d", len(in.Lines), len(got.Lines))
	}
	for i, l := range got.Lines {
		if l.Position != i {
			t.Errorf("line %d: position = %d, want %d", i, l.Position, i)
		}
		if l.Speaker != in.Lines[i].Speaker || l.Text != in.Lines[i].Text {
			t.Errorf("line %d mismatch: got %+v", i, l)
		}
	}
}

func TestCreateQuoteAutoCreatesSpeaker(t *testing.T) {
	st := openTestStore(t)
	in := Quote{
		Date:  "2025-12-13",
		Lines: []Line{{0, "דוד איתמר", "בוא נבנה מגדל"}},
	}
	if err := st.CreateQuote(&in, "natalie"); err != nil {
		t.Fatalf("create: %v", err)
	}
	speakers, err := st.ListSpeakers()
	if err != nil {
		t.Fatalf("list speakers: %v", err)
	}
	var found bool
	for _, sp := range speakers {
		if sp.Name == "דוד איתמר" {
			found = true
		}
	}
	if !found {
		t.Errorf("unknown speaker was not auto-created: %v", speakers)
	}
}

func TestCreateQuoteValidation(t *testing.T) {
	st := openTestStore(t)
	noDate := exampleQuote()
	noDate.Date = ""
	if err := st.CreateQuote(&noDate, "adam"); err == nil {
		t.Error("expected error for missing date")
	}
	badDate := exampleQuote()
	badDate.Date = "12-12-2025"
	if err := st.CreateQuote(&badDate, "adam"); err == nil {
		t.Error("expected error for non-iso date")
	}
	noLines := Quote{Date: "2025-12-12"}
	if err := st.CreateQuote(&noLines, "adam"); err == nil {
		t.Error("expected error for quote with no lines")
	}
	emptyText := exampleQuote()
	emptyText.Lines[1].Text = "   "
	if err := st.CreateQuote(&emptyText, "adam"); err == nil {
		t.Error("expected error for empty line text")
	}
}

func TestListQuotesNewestFirst(t *testing.T) {
	st := openTestStore(t)
	dates := []string{"2025-01-01", "2025-12-12", "2025-06-15"}
	for _, d := range dates {
		q := exampleQuote()
		q.Date = d
		if err := st.CreateQuote(&q, "adam"); err != nil {
			t.Fatalf("create %s: %v", d, err)
		}
	}
	got, err := st.ListQuotes(Filter{}, 2, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 quotes, got %d", len(got))
	}
	if got[0].Date != "2025-12-12" || got[1].Date != "2025-06-15" {
		t.Errorf("newest first order broken: %v then %v", got[0].Date, got[1].Date)
	}
	if len(got[0].Lines) != 4 {
		t.Errorf("lines not loaded for %v: %+v", got[0].Date, got[0].Lines)
	}

	got, err = st.ListQuotes(Filter{}, 2, 2)
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(got) != 1 || got[0].Date != "2025-01-01" {
		t.Errorf("page 2 wrong: %+v", got)
	}

	n, err := st.CountQuotes(Filter{})
	if err != nil || n != 3 {
		t.Errorf("count = %d, err = %v; want 3", n, err)
	}
}

func TestUpdateQuote(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	in.Context = ""
	in.Lines = in.Lines[:2]
	in.Lines[1].Text = "כן"
	if err := st.UpdateQuote(&in, "natalie"); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := st.GetQuote(in.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Context != "" || len(got.Lines) != 2 || got.Lines[1].Text != "כן" {
		t.Errorf("update not persisted: %+v", got)
	}
}

func TestUpdateQuoteNotFound(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	in.ID = 999
	if err := st.UpdateQuote(&in, "adam"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListRevisions(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	in.Date = "2025-12-13"
	in.Context = ""
	in.Lines = in.Lines[:2]
	in.Lines[1].Text = "כן"
	if err := st.UpdateQuote(&in, "natalie"); err != nil {
		t.Fatalf("update: %v", err)
	}

	revs, err := st.ListRevisions(in.ID)
	if err != nil {
		t.Fatalf("list revisions: %v", err)
	}
	if len(revs) != 2 {
		t.Fatalf("expected 2 revisions, got %d", len(revs))
	}
	// newest first
	up, cr := revs[0], revs[1]
	if up.Kind != "update" || cr.Kind != "create" {
		t.Fatalf("order wrong: %s before %s", up.Kind, cr.Kind)
	}
	// update: full snapshots on both sides
	if up.User != "natalie" || up.Before == nil || up.After == nil {
		t.Fatalf("update revision = %+v", up)
	}
	if up.Before.Date != "2025-12-12" || up.After.Date != "2025-12-13" {
		t.Errorf("date snapshots wrong: %q → %q", up.Before.Date, up.After.Date)
	}
	if up.Before.Context != "(משחקים רמיקוב)" || up.After.Context != "" {
		t.Errorf("context snapshots wrong: %q → %q", up.Before.Context, up.After.Context)
	}
	if len(up.Before.Lines) != 4 || len(up.After.Lines) != 2 {
		t.Errorf("line snapshots wrong: %d → %d", len(up.Before.Lines), len(up.After.Lines))
	}
	if up.After.Lines[1].Text != "כן" {
		t.Errorf("after snapshot line 2 = %+v", up.After.Lines[1])
	}
	// create: after only
	if cr.User != "adam" || cr.Before != nil || cr.After == nil {
		t.Fatalf("create revision = %+v", cr)
	}
	if cr.After.Date != "2025-12-12" || len(cr.After.Lines) != 4 {
		t.Errorf("create snapshot wrong: %+v", cr.After)
	}
}

func TestListRevisionsEmpty(t *testing.T) {
	st := openTestStore(t)
	revs, err := st.ListRevisions(42)
	if err != nil {
		t.Fatalf("list revisions: %v", err)
	}
	if len(revs) != 0 {
		t.Errorf("unknown quote should have no revisions, got %d", len(revs))
	}
}

func TestDeleteQuoteKeepsRevision(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.UpdateQuote(&in, "natalie"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := st.DeleteQuote(in.ID, "natalie"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	if _, err := st.GetQuote(in.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}
	n, err := st.CountQuotes(Filter{})
	if err != nil || n != 0 {
		t.Errorf("count after delete = %d, err = %v; want 0", n, err)
	}

	// create + update + delete revisions must all survive the delete
	rows, err := st.db.Query(
		`SELECT kind, user, before_json IS NOT NULL, after_json IS NOT NULL
		 FROM revisions WHERE quote_id = ? ORDER BY id`, in.ID)
	if err != nil {
		t.Fatalf("revisions query: %v", err)
	}
	defer rows.Close()
	type rev struct {
		kind      string
		user      string
		hasBefore bool
		hasAfter  bool
	}
	var got []rev
	for rows.Next() {
		var r rev
		if err := rows.Scan(&r.kind, &r.user, &r.hasBefore, &r.hasAfter); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, r)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 revisions, got %d", len(got))
	}
	want := []rev{{"create", "adam", false, true}, {"update", "natalie", true, true}, {"delete", "natalie", true, false}}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("revision %d = %+v, want %+v", i, got[i], w)
		}
	}
}

func TestDeleteQuoteNotFound(t *testing.T) {
	st := openTestStore(t)
	if err := st.DeleteQuote(999, "adam"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestDailyQuote(t *testing.T) {
	st := openTestStore(t)
	// empty store: no pick, not a panic
	if _, err := st.DailyQuote("2026-12-17"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty store: expected ErrNotFound, got %v", err)
	}

	dates := []string{"2025-01-01", "2025-06-15", "2025-12-12"}
	for _, d := range dates {
		q := exampleQuote()
		q.Date = d
		if err := st.CreateQuote(&q, "adam"); err != nil {
			t.Fatalf("create %s: %v", d, err)
		}
	}

	// same seed → same quote, with its lines
	q, err := st.DailyQuote("2026-12-17")
	if err != nil {
		t.Fatalf("daily quote: %v", err)
	}
	again, err := st.DailyQuote("2026-12-17")
	if err != nil {
		t.Fatalf("daily quote again: %v", err)
	}
	if q.ID != again.ID {
		t.Errorf("same seed picked %d then %d", q.ID, again.ID)
	}
	if len(q.Lines) != 4 {
		t.Errorf("daily quote lines not loaded: %+v", q.Lines)
	}

	// different seeds land on quotes that exist, and differ across days
	seen := map[int64]bool{q.ID: true}
	for i := 0; i < 365; i++ {
		seed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format("2006-01-02")
		pick, err := st.DailyQuote(seed)
		if err != nil {
			t.Fatalf("daily quote %s: %v", seed, err)
		}
		if pick.Date != dates[0] && pick.Date != dates[1] && pick.Date != dates[2] {
			t.Fatalf("pick %s not one of the quotes", pick.Date)
		}
		seen[pick.ID] = true
	}
	if len(seen) < 2 {
		t.Errorf("picks should differ across days, saw %v", seen)
	}
}

func TestRandomQuote(t *testing.T) {
	st := openTestStore(t)
	// empty store: no pick, not a panic
	if _, err := st.RandomQuote(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty store: expected ErrNotFound, got %v", err)
	}

	dates := []string{"2025-01-01", "2025-06-15", "2025-12-12"}
	for _, d := range dates {
		q := exampleQuote()
		q.Date = d
		if err := st.CreateQuote(&q, "adam"); err != nil {
			t.Fatalf("create %s: %v", d, err)
		}
	}

	// every pick is a real quote with its lines loaded, and the picks
	// differ across calls (crypto/rand over 3 quotes — 50 rolls)
	seen := map[int64]bool{}
	for i := 0; i < 50; i++ {
		q, err := st.RandomQuote()
		if err != nil {
			t.Fatalf("random quote: %v", err)
		}
		if q.Date != dates[0] && q.Date != dates[1] && q.Date != dates[2] {
			t.Fatalf("pick %s not one of the quotes", q.Date)
		}
		if len(q.Lines) != 4 {
			t.Fatalf("random quote lines not loaded: %+v", q.Lines)
		}
		seen[q.ID] = true
	}
	if len(seen) < 2 {
		t.Errorf("picks should differ across calls, saw %v", seen)
	}
}

func TestGetOrCreateSpeakerIdempotent(t *testing.T) {
	st := openTestStore(t)
	a, err := st.GetOrCreateSpeaker("לואי")
	if err != nil {
		t.Fatalf("get or create: %v", err)
	}
	b, err := st.GetOrCreateSpeaker("לואי")
	if err != nil {
		t.Fatalf("get or create again: %v", err)
	}
	if a.ID != b.ID {
		t.Errorf("same name returned different ids: %d vs %d", a.ID, b.ID)
	}
	if _, err := st.GetOrCreateSpeaker("   "); err == nil {
		t.Error("expected error for empty speaker name")
	}
}
