package store

import "testing"

// TestRevisedQuoteIDs covers the qa page's version-picker source: only
// quotes with an 'update' revision are listed; create/delete history alone
// doesn't qualify, and deleted-but-edited quotes still come back (the
// caller skips ones that no longer resolve).
func TestRevisedQuoteIDs(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	// a: created, then edited → listed.
	var a Quote
	a.Date = "2026-12-17"
	a.Lines = []Line{{0, "תום", "original"}}
	if err := st.CreateQuote(&a, "adam"); err != nil {
		t.Fatalf("create a: %v", err)
	}
	edited := a
	edited.Lines = []Line{{0, "תום", "edited"}}
	if err := st.UpdateQuote(&edited, "adam"); err != nil {
		t.Fatalf("update a: %v", err)
	}

	// b: created only → not listed.
	var b Quote
	b.Date = "2026-12-17"
	b.Lines = []Line{{0, "לואי", "never edited"}}
	if err := st.CreateQuote(&b, "adam"); err != nil {
		t.Fatalf("create b: %v", err)
	}

	// c: created, edited, then deleted → still listed (revision survives).
	var c Quote
	c.Date = "2026-12-17"
	c.Lines = []Line{{0, "לואי", "c original"}}
	if err := st.CreateQuote(&c, "adam"); err != nil {
		t.Fatalf("create c: %v", err)
	}
	cEdited := c
	cEdited.Lines = []Line{{0, "לואי", "c edited"}}
	if err := st.UpdateQuote(&cEdited, "adam"); err != nil {
		t.Fatalf("update c: %v", err)
	}
	if err := st.DeleteQuote(c.ID, "adam"); err != nil {
		t.Fatalf("delete c: %v", err)
	}

	ids, err := st.RevisedQuoteIDs()
	if err != nil {
		t.Fatalf("RevisedQuoteIDs: %v", err)
	}
	want := []int64{a.ID, c.ID}
	if len(ids) != len(want) || ids[0] != want[0] || ids[1] != want[1] {
		t.Fatalf("RevisedQuoteIDs = %v, want %v", ids, want)
	}
}
