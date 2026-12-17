package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"quotes/internal/store"
)

// milestoneFormView backs the add/edit milestone form (one template set,
// milestones-form.html — the same one set serves both, the way form.html
// serves quote new + edit).
type milestoneFormView struct {
	baseView
	Title  string // "add a milestone" / "edit milestone" — the h1 appends the kid
	Action string
	Back   string
	Kid    string // whose milestones the form saves back to
	Date   string
	Approx bool
	Text   string
	Err    string
}

// milestoneID parses the {id} path value into a milestone id — the edit
// routes (/milestones/{id}/edit) use it, the same way quote routes use
// pathID.
func milestoneID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("bad milestone id %q", r.PathValue("id"))
	}
	return id, nil
}

// milestoneFormFromPost reads the milestone form: a type=date input like the
// quotes form, an "approx" checkbox ("~ approximate date") and a text
// textarea. Store validation produces the error messages.
func milestoneFormFromPost(r *http.Request) (date, text string, approx bool, err error) {
	if err := r.ParseForm(); err != nil {
		return "", "", false, err
	}
	return strings.TrimSpace(r.PostFormValue("date")),
		strings.TrimSpace(r.PostFormValue("text")),
		r.PostFormValue("approx") != "",
		nil
}

// handleMilestoneNew shows the blank add form for one kid (date defaults to
// today, like the quote form). Unknown kids 404 — kidBirth is the validator,
// same as handleMilestonesKid.
func (s *Server) handleMilestoneNew(w http.ResponseWriter, r *http.Request) {
	kid := r.PathValue("kid")
	if _, ok := kidBirth[kid]; !ok {
		http.NotFound(w, r)
		return
	}
	s.renderMilestoneForm(w, r, http.StatusOK, milestoneFormView{
		Title:  "add a milestone",
		Action: "/milestones/" + kid + "/new",
		Back:   "/milestones/" + kid,
		Kid:    kid,
		Date:   today(),
	})
}

// handleMilestoneCreate stores the new milestone and redirects to the kid
// page. Validation failures re-render the form as 422 with the error on top
// and the typed input preserved (the quote-form pattern).
func (s *Server) handleMilestoneCreate(w http.ResponseWriter, r *http.Request) {
	kid := r.PathValue("kid")
	if _, ok := kidBirth[kid]; !ok {
		http.NotFound(w, r)
		return
	}
	v := milestoneFormView{ // for the error re-render
		Title:  "add a milestone",
		Action: "/milestones/" + kid + "/new",
		Back:   "/milestones/" + kid,
		Kid:    kid,
	}
	var err error
	if v.Date, v.Text, v.Approx, err = milestoneFormFromPost(r); err == nil {
		_, err = s.store.CreateMilestone(kid, v.Date, v.Approx, v.Text)
	}
	if err != nil {
		s.milestoneFormError(w, r, v, err)
		return
	}
	http.Redirect(w, r, "/milestones/"+kid, http.StatusSeeOther)
}

// handleMilestoneEdit shows the edit form pre-filled with the milestone —
// the kid comes from the loaded row, not the path. Unknown ids 404.
func (s *Server) handleMilestoneEdit(w http.ResponseWriter, r *http.Request) {
	id, err := milestoneID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	m, err := s.store.GetMilestone(id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.renderMilestoneForm(w, r, http.StatusOK, milestoneFormView{
		Title:  "edit milestone",
		Action: fmt.Sprintf("/milestones/%d/edit", m.ID),
		Back:   "/milestones/" + m.Kid,
		Kid:    m.Kid,
		Date:   m.Date,
		Approx: m.Approx,
		Text:   m.Text,
	})
}

// handleMilestoneUpdate saves the edited milestone and redirects to the kid
// page. The kid is the loaded row's (the ui doesn't offer moving a milestone
// between kids); validation failures re-render as 422 with the input kept.
func (s *Server) handleMilestoneUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := milestoneID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	existing, err := s.store.GetMilestone(id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	v := milestoneFormView{ // for the error re-render
		Title:  "edit milestone",
		Action: fmt.Sprintf("/milestones/%d/edit", id),
		Back:   "/milestones/" + existing.Kid,
		Kid:    existing.Kid,
	}
	if v.Date, v.Text, v.Approx, err = milestoneFormFromPost(r); err == nil {
		_, err = s.store.UpdateMilestone(id, existing.Kid, v.Date, v.Approx, v.Text)
	}
	if err != nil {
		s.milestoneFormError(w, r, v, err)
		return
	}
	http.Redirect(w, r, "/milestones/"+existing.Kid, http.StatusSeeOther)
}

// renderMilestoneForm fills in the navbar data and renders the form page.
func (s *Server) renderMilestoneForm(w http.ResponseWriter, r *http.Request, code int, v milestoneFormView) {
	v.baseView = newBase(r)
	s.render(w, code, "milestones-form", "layout.html", v)
}

// milestoneFormError re-renders the form as 422 with the error on top,
// keeping what the user typed (read back from the posted form).
func (s *Server) milestoneFormError(w http.ResponseWriter, r *http.Request, v milestoneFormView, formErr error) {
	v.Err = formErr.Error()
	s.renderMilestoneForm(w, r, http.StatusUnprocessableEntity, v)
}
