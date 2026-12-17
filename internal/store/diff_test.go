package store

import (
	"reflect"
	"testing"
)

func TestDiffSnapshots(t *testing.T) {
	before := &Snapshot{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines: []Line{
			{0, "סבא", "יש לנו עוד מה להוריד?"},
			{0, "לואי", "לא"},
			{0, "סבא", "אז תגיד לתום שתורו."},
		},
	}
	after := &Snapshot{
		Date: "2025-12-13",
		Lines: []Line{
			{0, "סבא", "יש לנו עוד מה להוריד?"},
			{0, "לואי", "כן"},
			{0, "אמא", "בואו נאכל"},
		},
	}
	got := DiffSnapshots(before, after)
	want := []Change{
		{Field: "date", Kind: ChangeChanged, Before: "2025-12-12", After: "2025-12-13"},
		{Field: "context", Kind: ChangeRemoved, Before: "(משחקים רמיקוב)"},
		{Field: "line 2", Kind: ChangeChanged, Before: "לואי: לא", After: "לואי: כן"},
		{Field: "line 3", Kind: ChangeChanged, Before: "סבא: אז תגיד לתום שתורו.", After: "אמא: בואו נאכל"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("diff =\n%+v\nwant\n%+v", got, want)
	}
}

func TestDiffSnapshotsAddedRemovedLines(t *testing.T) {
	before := &Snapshot{Date: "2025-12-12", Lines: []Line{{0, "לואי", "לא"}}}
	after := &Snapshot{
		Date:    "2025-12-12",
		Context: "(בבית)",
		Lines: []Line{
			{0, "לואי", "לא"},
			{0, "תום", "תורי!"},
		},
	}
	got := DiffSnapshots(before, after)
	want := []Change{
		{Field: "context", Kind: ChangeAdded, After: "(בבית)"},
		{Field: "line 2", Kind: ChangeAdded, After: "תום: תורי!"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("diff =\n%+v\nwant\n%+v", got, want)
	}

	// and the other way round: the line was removed, context cleared
	got = DiffSnapshots(after, before)
	want = []Change{
		{Field: "context", Kind: ChangeRemoved, Before: "(בבית)"},
		{Field: "line 2", Kind: ChangeRemoved, Before: "תום: תורי!"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reverse diff =\n%+v\nwant\n%+v", got, want)
	}
}

func TestDiffSnapshotsIdentical(t *testing.T) {
	sn := &Snapshot{Date: "2025-12-12", Context: "same", Lines: []Line{{0, "לואי", "לא"}}}
	if got := DiffSnapshots(sn, sn); len(got) != 0 {
		t.Errorf("identical snapshots should have no changes, got %+v", got)
	}
}

func TestDiffSnapshotsMissingSide(t *testing.T) {
	// create revisions have no before, delete revisions no after → no diff
	if got := DiffSnapshots(nil, &Snapshot{Date: "2025-01-01"}); got != nil {
		t.Errorf("nil before should be no changes, got %+v", got)
	}
	if got := DiffSnapshots(&Snapshot{Date: "2025-01-01"}, nil); got != nil {
		t.Errorf("nil after should be no changes, got %+v", got)
	}
}
