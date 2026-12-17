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

// msVariant is one layout experiment for the per-kid milestones pages.
type msVariant struct {
	Name  string // ?v= value + template-set suffix
	Label string // switcher text
}

// milestoneVariants are the layouts switchable with ?v= on the kid pages.
// timeline is the default; unknown values fall back to it rather than 404
// so links with a retired variant name keep working.
var milestoneVariants = []msVariant{
	{"timeline", "timeline"},
	{"cards", "cards"},
	{"journal", "journal"},
}

// milestoneVariantFromRequest picks the layout for a kid page: ?v= when it
// names a real variant, timeline otherwise.
func milestoneVariantFromRequest(r *http.Request) string {
	v := r.URL.Query().Get("v")
	for _, cand := range milestoneVariants {
		if cand.Name == v {
			return v
		}
	}
	return "timeline"
}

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
	Variant string
	Kids    []milestonesKidCard
}

// milestoneYear groups a kid's entries by year for the journal layout.
type milestoneYear struct {
	Year    int
	Entries []milestoneEntry
}

// milestonesKidView backs /milestones/{kid}.
type milestonesKidView struct {
	baseView
	Kid      string
	Other    string // the other kid — cross-link in the page head
	Variant  string
	Variants []msVariant
	Entries  []milestoneEntry
	Years    []milestoneYear // journal grouping (built alongside Entries)
}

// handleMilestones is the /milestones chooser: one card per kid linking to
// that kid's own milestones page. The card links carry the current ?v= so
// the chosen layout survives navigating between kids.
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
		Variant:  milestoneVariantFromRequest(r),
		Kids:     kids,
	})
}

// handleMilestonesKid is one kid's milestones page (/milestones/tom,
// /milestones/louis): chronological from the birth line, each entry with
// the kid's age at the time. The layout comes from ?v= (timeline default).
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
	years := make([]milestoneYear, 0)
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
		if y := milestoneYearOf(m.Date); len(years) == 0 || years[len(years)-1].Year != y {
			years = append(years, milestoneYear{Year: y})
		}
		years[len(years)-1].Entries = append(years[len(years)-1].Entries, e)
	}
	other := milestoneKids[1]
	if kid == milestoneKids[1] {
		other = milestoneKids[0]
	}
	s.render(w, http.StatusOK, "milestones-"+milestoneVariantFromRequest(r), "layout.html", milestonesKidView{
		baseView: newBase(r),
		Kid:      kid,
		Other:    other,
		Variant:  milestoneVariantFromRequest(r),
		Variants: milestoneVariants,
		Entries:  entries,
		Years:    years,
	})
}

// milestoneYearOf extracts the grouping year for the journal layout.
func milestoneYearOf(iso string) int {
	if t, err := time.Parse("2006-01-02", iso); err == nil {
		return t.Year()
	}
	return 0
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
