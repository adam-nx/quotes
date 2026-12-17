package store

import "fmt"

// Change kinds used in Change.Kind.
const (
	ChangeChanged = "changed"
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
)

// Change is one field-level difference between two snapshots: the field
// label, what kind of change it was, and the before/after values ("speaker:
// text" for line fields, plain values for date and context).
type Change struct {
	Field  string // "date", "context", "line 3"…
	Kind   string // changed | added | removed
	Before string
	After  string
}

// DiffSnapshots computes the field-level changes between two snapshots (the
// before/after of an update revision). Returns nil when either side is
// missing (create/delete revisions) and an empty list when nothing changed.
func DiffSnapshots(before, after *Snapshot) []Change {
	if before == nil || after == nil {
		return nil
	}
	var out []Change
	if before.Date != after.Date {
		out = append(out, Change{Field: "date", Kind: ChangeChanged, Before: before.Date, After: after.Date})
	}
	appendValueChange(&out, "context", before.Context, after.Context)
	n := len(before.Lines)
	if len(after.Lines) > n {
		n = len(after.Lines)
	}
	for i := 0; i < n; i++ {
		switch {
		case i >= len(before.Lines):
			out = append(out, Change{Field: lineLabel(i), Kind: ChangeAdded, After: lineText(after.Lines[i])})
		case i >= len(after.Lines):
			out = append(out, Change{Field: lineLabel(i), Kind: ChangeRemoved, Before: lineText(before.Lines[i])})
		default:
			b, a := before.Lines[i], after.Lines[i]
			if b.Speaker != a.Speaker || b.Text != a.Text {
				out = append(out, Change{
					Field:  lineLabel(i),
					Kind:   ChangeChanged,
					Before: lineText(b),
					After:  lineText(a),
				})
			}
		}
	}
	return out
}

// appendValueChange adds a text field change, labelling empty→value as added
// and value→empty as removed.
func appendValueChange(out *[]Change, field, before, after string) {
	if before == after {
		return
	}
	kind := ChangeChanged
	switch {
	case before == "":
		kind = ChangeAdded
	case after == "":
		kind = ChangeRemoved
	}
	*out = append(*out, Change{Field: field, Kind: kind, Before: before, After: after})
}

// lineLabel names a line in diffs, 1-based like the form rows.
func lineLabel(i int) string { return fmt.Sprintf("line %d", i+1) }

// lineText renders a line the way the ui shows it: "speaker: text".
func lineText(l Line) string { return l.Speaker + ": " + l.Text }
