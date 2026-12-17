package web

import (
	"fmt"
	"net/http"
	"time"

	"quotes/internal/store"
)

// kidBirth is each kid's birth date (their earliest milestone) — the base
// for the age chips on the kid pages and the "age …" line on the chooser.
// Kept as constants rather than derived from the earliest row so the chips
// stay right even if the birth line is ever edited db-first.
var kidBirth = map[string]string{
	"tom":   "2019-04-23",
	"louis": "2022-06-24",
}

// milestoneKids is the kid order across the milestones pages: tom first
// (the older kid) — both for the /milestones chooser cards and for the
// "other kid →" cross-link on the kid pages.
var milestoneKids = []string{"tom", "louis"}

// milestoneEntry is one milestone dressed up for the kid pages: its
// chronological number (1 = the birth line) and the kid's age at the time.
type milestoneEntry struct {
	store.Milestone
	Number int    // 1 = birth, counting up chronologically
	Age    string // "newborn", "3w", "7m", "2y", "2y 4m" — "~" prefix when approx
}

// milestonesKidCard backs one kid's card on the /milestones chooser.
type milestonesKidCard struct {
	Kid   string
	Born  string // dateFmt of the birth date — "tuesday 23rd april 2019"
	Age   string // age today — "7y 7m"
	Count int
}

// milestonesIndexView backs the /milestones chooser.
type milestonesIndexView struct {
	baseView
	Kids []milestonesKidCard
}

// milestonesKidView backs /milestones/{kid}.
type milestonesKidView struct {
	baseView
	Kid     string
	Other   string // the other kid — cross-link in the page head
	Entries []milestoneEntry
}

// handleMilestones is the /milestones chooser: one card per kid linking to
// that kid's own milestones page.
func (s *Server) handleMilestones(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListMilestones()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	counts := make(map[string]int, len(milestoneKids))
	for _, m := range all {
		counts[m.Kid]++
	}
	kids := make([]milestonesKidCard, 0, len(milestoneKids))
	for _, kid := range milestoneKids {
		kids = append(kids, milestonesKidCard{
			Kid:   kid,
			Born:  formatDate(kidBirth[kid]),
			Age:   ageAt(kidBirth[kid], today()),
			Count: counts[kid],
		})
	}
	s.render(w, http.StatusOK, "milestones", "layout.html", milestonesIndexView{
		baseView: newBase(r),
		Kids:     kids,
	})
}

// handleMilestonesKid is one kid's milestones page (/milestones/tom,
// /milestones/louis): chronological from the birth line, each entry with
// the kid's age at the time, laid out as a timeline. (A leftover ?v= from
// the review phase — when cards/journal variants existed — is simply
// ignored: there is only one layout now.)
func (s *Server) handleMilestonesKid(w http.ResponseWriter, r *http.Request) {
	kid := r.PathValue("kid")
	birth, ok := kidBirth[kid]
	if !ok {
		http.NotFound(w, r)
		return
	}
	all, err := s.store.ListMilestones()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	entries := make([]milestoneEntry, 0, len(all))
	for _, m := range all {
		if m.Kid != kid {
			continue
		}
		e := milestoneEntry{Milestone: m, Number: len(entries) + 1}
		if age := ageAt(birth, m.Date); age != "" {
			e.Age = age
			if m.Approx {
				e.Age = "~" + age
			}
		}
		entries = append(entries, e)
	}
	other := milestoneKids[1]
	if kid == milestoneKids[1] {
		other = milestoneKids[0]
	}
	s.render(w, http.StatusOK, "milestones-kid", "layout.html", milestonesKidView{
		baseView: newBase(r),
		Kid:      kid,
		Other:    other,
		Entries:  entries,
	})
}

// ageAt renders the time between two ISO dates the way the milestone pages
// show it: "newborn" for the first two weeks, then weeks ("3w"), months
// ("7m") through the first year, then "2y" / "2y 4m". "" when the date is
// unparseable or before the birth date (bad data — the chip just doesn't
// render).
func ageAt(birth, date string) string {
	b, err1 := time.Parse("2006-01-02", birth)
	d, err2 := time.Parse("2006-01-02", date)
	if err1 != nil || err2 != nil || d.Before(b) {
		return ""
	}
	// calendar-accurate years + months since birth: count whole years that
	// fit before the date, then whole months on top (AddDate clamps to the
	// 1st on month-end overflow, close enough for an age chip).
	years := d.Year() - b.Year()
	if b.AddDate(years, 0, 0).After(d) {
		years--
	}
	months := 0
	base := b.AddDate(years, 0, 0)
	if !base.Equal(d) {
		months = int(d.Month()) - int(base.Month()) + 12*(d.Year()-base.Year())
		if base.AddDate(0, months, 0).After(d) {
			months--
		}
	}
	days := int(d.Sub(b.AddDate(years, months, 0)).Hours() / 24)
	switch {
	case years == 0 && months == 0:
		if days < 14 {
			return "newborn"
		}
		return fmt.Sprintf("%dw", days/7)
	case years == 0:
		return fmt.Sprintf("%dm", months)
	case months == 0:
		return fmt.Sprintf("%dy", years)
	}
	return fmt.Sprintf("%dy %dm", years, months)
}
