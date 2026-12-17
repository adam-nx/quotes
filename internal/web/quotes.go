package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"quotes/internal/store"
)

// baseView is the data every page needs (the navbar: user picker).
type baseView struct {
	User  string
	Users []string
}

type listView struct {
	baseView
	Quotes   []store.Quote
	Page     int
	Prev     int // page - 1, used when HasNewer
	Next     int // page + 1, used when HasOlder
	HasNewer bool
	HasOlder bool
}

type quoteView struct {
	baseView
	Quote store.Quote
}

// formRow is one line row in the quote form.
type formRow struct {
	Idx      int
	Speaker  string // existing speaker name (selects it in the dropdown)
	Text     string
	Speakers []store.Speaker
}

type formView struct {
	baseView
	Title   string
	Action  string
	Back    string
	Date    string
	Context string
	Rows    []formRow
	Err     string
}

// handleList shows the quotes, newest first, paginated. htmx requests get
// just the list fragment; browsers get the full page.
func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 0 {
		page = 0
	}
	count, err := s.store.CountQuotes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	quotes, err := s.store.ListQuotes(pageSize, page*pageSize)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := listView{
		baseView: newBase(r),
		Quotes:   quotes,
		Page:     page,
		Prev:     page - 1,
		Next:     page + 1,
		HasNewer: page > 0,
		HasOlder: page*pageSize+len(quotes) < count,
	}
	if isHTMX(r) {
		s.render(w, http.StatusOK, "list", "listfragment", data)
		return
	}
	s.render(w, http.StatusOK, "list", "layout.html", data)
}

// handleNew shows the blank add-quote form (date defaults to today).
func (s *Server) handleNew(w http.ResponseWriter, r *http.Request) {
	s.renderForm(w, r, formView{
		baseView: newBase(r),
		Title:    "add a quote",
		Action:   "/quotes/new",
		Back:     "/",
		Date:     today(),
		Rows:     []formRow{{Idx: 0}},
	})
}

// handleCreate stores the new quote and redirects to its page.
func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	in, err := quoteFromForm(r)
	if err == nil {
		err = s.store.CreateQuote(&in, userFromRequest(r))
	}
	if err != nil {
		s.formError(w, r, "add a quote", "/quotes/new", "/", err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/quotes/%d", in.ID), http.StatusSeeOther)
}

// handleQuote shows one quote rendered like the prompt.md example.
func (s *Server) handleQuote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	q, err := s.store.GetQuote(id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, http.StatusOK, "quote", "layout.html", quoteView{newBase(r), q})
}

// handleEdit shows the edit form pre-filled with the quote.
func (s *Server) handleEdit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	q, err := s.store.GetQuote(id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.renderForm(w, r, formView{
		baseView: newBase(r),
		Title:    "edit quote",
		Action:   fmt.Sprintf("/quotes/%d/edit", id),
		Back:     fmt.Sprintf("/quotes/%d", id),
		Date:     q.Date,
		Context:  q.Context,
		Rows:     rowsFromQuote(q),
	})
}

// handleUpdate replaces the quote's content (all lines) with the form values.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	in, err := quoteFromForm(r)
	if err == nil {
		in.ID = id
		err = s.store.UpdateQuote(&in, userFromRequest(r))
	}
	if err != nil {
		s.formError(w, r, "edit quote", fmt.Sprintf("/quotes/%d/edit", id),
			fmt.Sprintf("/quotes/%d", id), err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/quotes/%d", id), http.StatusSeeOther)
}

// handleDelete removes the quote (its content stays recoverable in revisions)
// and redirects back to the list.
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.store.DeleteQuote(id, userFromRequest(r)); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// renderForm fills in the speakers for the line-row selects and renders the
// form page.
func (s *Server) renderForm(w http.ResponseWriter, r *http.Request, v formView) {
	speakers, err := s.store.ListSpeakers()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for i := range v.Rows {
		v.Rows[i].Speakers = speakers
	}
	s.render(w, http.StatusOK, "form", "layout.html", v)
}

// formError re-renders the form with the error message on top, keeping what
// the user typed (read back from the posted form).
func (s *Server) formError(w http.ResponseWriter, r *http.Request, title, action, back string, formErr error) {
	speakers, err := s.store.ListSpeakers()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	v := formView{
		baseView: newBase(r),
		Title:    title,
		Action:   action,
		Back:     back,
		Date:     r.PostFormValue("date"),
		Context:  r.PostFormValue("context"),
		Rows:     rowsFromPost(r, speakers),
		Err:      formErr.Error(),
	}
	s.render(w, http.StatusUnprocessableEntity, "form", "layout.html", v)
}

// rowsFromQuote builds line rows from a stored quote (the edit form).
// speakers are filled in by renderForm.
func rowsFromQuote(q store.Quote) []formRow {
	rows := make([]formRow, len(q.Lines))
	for i, l := range q.Lines {
		rows[i] = formRow{Idx: i, Speaker: l.Speaker, Text: l.Text}
	}
	return rows
}

// rowsFromPost rebuilds form rows from the submitted values so validation
// errors don't wipe what the user typed.
func rowsFromPost(r *http.Request, speakers []store.Speaker) []formRow {
	var rows []formRow
	for i := 0; ; i++ {
		sp := r.PostFormValue(fmt.Sprintf("speaker_%d", i))
		newName := strings.TrimSpace(r.PostFormValue(fmt.Sprintf("speaker_new_%d", i)))
		text := r.PostFormValue(fmt.Sprintf("text_%d", i))
		if sp == "" && newName == "" && text == "" {
			break // ran out of rows
		}
		if sp == "__new__" || sp == "" {
			sp = newName
		}
		rows = append(rows, formRow{Idx: i, Speaker: sp, Text: text, Speakers: speakers})
	}
	return rows
}

// quoteFromForm reads the quote form. app.js renumbers the line rows
// client-side, so the fields are contiguous: speaker_N, speaker_new_N,
// text_N. Blank rows are skipped; incomplete rows fall through to the store's
// validation for a proper error message.
func quoteFromForm(r *http.Request) (store.Quote, error) {
	if err := r.ParseForm(); err != nil {
		return store.Quote{}, err
	}
	q := store.Quote{
		Date:    strings.TrimSpace(r.PostFormValue("date")),
		Context: strings.TrimSpace(r.PostFormValue("context")),
	}
	for i := 0; ; i++ {
		sp := r.PostFormValue(fmt.Sprintf("speaker_%d", i))
		newName := strings.TrimSpace(r.PostFormValue(fmt.Sprintf("speaker_new_%d", i)))
		text := strings.TrimSpace(r.PostFormValue(fmt.Sprintf("text_%d", i)))
		if sp == "" && newName == "" && text == "" {
			break // ran out of rows
		}
		if sp == "__new__" {
			sp = newName
		}
		if sp == "" && text == "" {
			continue // completely blank row
		}
		q.Lines = append(q.Lines, store.Line{Speaker: sp, Text: text})
	}
	return q, nil
}
