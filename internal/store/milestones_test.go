package store

import "testing"

func TestListMilestonesEmpty(t *testing.T) {
	st := openTestStore(t)
	got, err := st.ListMilestones()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty list, got %d", len(got))
	}
}

func TestCreateListMilestones(t *testing.T) {
	st := openTestStore(t)
	// inserted out of order to prove the list sorts by kid, date
	ins := []struct {
		kid    string
		date   string
		approx bool
		text   string
	}{
		{"louis", "2023-03-18", false, "עומד לבד"},
		{"tom", "2019-05-01", false, "first steps"},
		{"louis", "2022-06-24", true, "first word"},
		{"tom", "2019-04-23", false, "born 06:14, 3.042kg"},
		{"louis", "2022-06-24", false, "born 13:16, 2.726kg"},
	}
	for _, in := range ins {
		if _, err := st.CreateMilestone(in.kid, in.date, in.approx, in.text); err != nil {
			t.Fatalf("create %s %s: %v", in.kid, in.date, err)
		}
	}
	got, err := st.ListMilestones()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != len(ins) {
		t.Fatalf("expected %d milestones, got %d", len(ins), len(got))
	}
	// expected: kid, date, text — grouped by kid, chronological within kid,
	// same-day entries in insertion (id) order
	want := []struct{ kid, date, text string }{
		{"louis", "2022-06-24", "first word"},
		{"louis", "2022-06-24", "born 13:16, 2.726kg"},
		{"louis", "2023-03-18", "עומד לבד"},
		{"tom", "2019-04-23", "born 06:14, 3.042kg"},
		{"tom", "2019-05-01", "first steps"},
	}
	seenTom := false
	for i, m := range got {
		if m.ID == 0 || m.CreatedAt == "" {
			t.Errorf("%d: id/created_at not set: %+v", i, m)
		}
		// kids must be grouped: once we've seen tom, no louis may follow
		if m.Kid == "tom" {
			seenTom = true
		}
		if m.Kid == "louis" && seenTom {
			t.Errorf("%d: louis entry after tom block: %+v", i, m)
		}
		if m.Kid != want[i].kid || m.Date != want[i].date || m.Text != want[i].text {
			t.Errorf("%d: got (%s, %s, %s), want (%s, %s, %s)",
				i, m.Kid, m.Date, m.Text, want[i].kid, want[i].date, want[i].text)
		}
	}
	// the approx flag round-trips
	if !got[0].Approx {
		t.Errorf("first milestone should be approx, got %+v", got[0])
	}
	if got[1].Approx || got[2].Approx || got[3].Approx || got[4].Approx {
		t.Errorf("unexpected approx flags: %+v", got)
	}
}

func TestCreateMilestoneValidation(t *testing.T) {
	st := openTestStore(t)
	cases := []struct {
		name   string
		kid    string
		date   string
		approx bool
		text   string
	}{
		{"unknown kid", "yael", "2025-01-01", false, "first steps"},
		{"kid is a speaker name", "תום", "2025-01-01", false, "first steps"},
		{"kid empty", "", "2025-01-01", false, "first steps"},
		{"missing date", "tom", "", false, "first steps"},
		{"non-iso date", "tom", "12-12-2025", false, "first steps"},
		{"slash date", "tom", "24/06/2022", false, "first steps"},
		{"empty text", "tom", "2025-01-01", false, "   "},
	}
	for _, c := range cases {
		if _, err := st.CreateMilestone(c.kid, c.date, c.approx, c.text); err == nil {
			t.Errorf("%s: expected error, got none", c.name)
		}
	}
	// nothing half-landed
	got, err := st.ListMilestones()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("failed creates must not write rows, got %d", len(got))
	}
}
