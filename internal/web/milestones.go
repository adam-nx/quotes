package web

import (
	"net/http"

	"quotes/internal/store"
)

// milestoneSection is one kid's block on the milestones page: a heading with
// an anchor (kid pages link here later) and that kid's entries in
// chronological order — the birth line is the earliest date, so it opens
// the section.
type milestoneSection struct {
	Kid        string // "tom" | "louis"; doubles as the anchor id
	Title      string
	Milestones []store.Milestone
}

// milestonesView backs the /milestones page.
type milestonesView struct {
	baseView
	Sections []milestoneSection
}

// milestoneSectionOrder is the order the page shows the kids in: tom first
// (the older kid), then louis. ListMilestones orders kids alphabetically
// (louis before tom) — the page groups by kid itself and picks its own order.
var milestoneSectionOrder = []milestoneSection{
	{Kid: "tom", Title: "tom"},
	{Kid: "louis", Title: "louis"},
}

// handleMilestones shows the milestones, one section per kid, each opened by
// the birth line then chronological. Read-only: new milestones are added
// db-first for now.
func (s *Server) handleMilestones(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListMilestones()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	byKid := make(map[string][]store.Milestone, len(milestoneSectionOrder))
	for _, m := range all {
		byKid[m.Kid] = append(byKid[m.Kid], m)
	}
	sections := make([]milestoneSection, len(milestoneSectionOrder))
	for i, sec := range milestoneSectionOrder {
		sec.Milestones = byKid[sec.Kid]
		sections[i] = sec
	}
	s.render(w, http.StatusOK, "milestones", "layout.html", milestonesView{
		baseView: newBase(r),
		Sections: sections,
	})
}
