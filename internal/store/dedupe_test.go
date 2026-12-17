package store

import (
	"path/filepath"
	"testing"
)

func TestFindDuplicate(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// exact same content → the stored id
	dup := exampleQuote()
	id, err := st.FindDuplicate(&dup)
	if err != nil {
		t.Fatalf("find duplicate: %v", err)
	}
	if id != in.ID {
		t.Errorf("duplicate of quote %d reported as %d", in.ID, id)
	}

	// whitespace differences normalize away → still the same quote
	dup = exampleQuote()
	dup.Lines[1].Speaker = "  לואי "
	dup.Lines[1].Text = " לא  "
	id, err = st.FindDuplicate(&dup)
	if err != nil {
		t.Fatalf("find padded duplicate: %v", err)
	}
	if id != in.ID {
		t.Errorf("padded duplicate reported as %d, want %d", id, in.ID)
	}

	// changed text → no duplicate
	other := exampleQuote()
	other.Lines[1].Text = "כן"
	if id, err = st.FindDuplicate(&other); err != nil || id != 0 {
		t.Errorf("different text should not be a duplicate: id=%d err=%v", id, err)
	}

	// different date → no duplicate
	other = exampleQuote()
	other.Date = "2025-12-13"
	if id, err = st.FindDuplicate(&other); err != nil || id != 0 {
		t.Errorf("different date should not be a duplicate: id=%d err=%v", id, err)
	}

	// a different context is a different quote
	other = exampleQuote()
	other.Context = "(בבית)"
	if id, err = st.FindDuplicate(&other); err != nil || id != 0 {
		t.Errorf("different context should not be a duplicate: id=%d err=%v", id, err)
	}
}

func TestUpdateQuoteRenamesHash(t *testing.T) {
	st := openTestStore(t)
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	updated := exampleQuote()
	updated.ID = in.ID
	updated.Date = "2025-12-13"
	if err := st.UpdateQuote(&updated, "adam"); err != nil {
		t.Fatalf("update: %v", err)
	}

	// the old content no longer matches anything…
	old := exampleQuote()
	id, err := st.FindDuplicate(&old)
	if err != nil {
		t.Fatalf("find old content: %v", err)
	}
	if id != 0 {
		t.Errorf("old content still hashes to quote %d after update", id)
	}
	// …the new content hashes to the stored id
	if id, err = st.FindDuplicate(&updated); err != nil || id != in.ID {
		t.Errorf("new content should hash to quote %d: id=%d err=%v", in.ID, id, err)
	}
}

// TestContentHashBackfill simulates a db from before the content_hash column
// (migration 003): wipe the hashes, reopen, and the backfill on open must
// restore them so dedupe keeps working.
func TestContentHashBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quotes.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	in := exampleQuote()
	if err := st.CreateQuote(&in, "adam"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.db.Exec(`UPDATE quotes SET content_hash = ''`); err != nil {
		t.Fatalf("wipe hashes: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	dup := exampleQuote()
	id, err := st2.FindDuplicate(&dup)
	if err != nil {
		t.Fatalf("find duplicate after reopen: %v", err)
	}
	if id != in.ID {
		t.Errorf("hashes were not backfilled on open: got id %d, want %d", id, in.ID)
	}
}
