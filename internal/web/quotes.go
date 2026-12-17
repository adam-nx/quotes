package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"quotes/internal/store"
)

// baseView is the data every page needs (the navbar: user picker).
type baseView struct {
	User  string
	Users []string
}

// monthOption is one entry in the month filter dropdown.
type monthOption struct {
	Value string // yyyy-mm
	Label string // "december 2025"
}

// filtersView backs the filter bar: current values plus dropdown options.
type filtersView struct {
	BasePath     string // "/quotes" or a kid path ("/tom") — form action + clear link
	Speaker      string
	FixedSpeaker bool   // kid page: speaker implied by the path — dropdown hidden
	Month        string // yyyy-mm
	Query        string
	Active       bool // any filter set? (controls "clear" + empty-state copy)
	Speakers     []store.Speaker
	Months       []monthOption
}

type listView struct {
	baseView
	Quotes   []store.Quote
	Kid      string // "" on the all-quotes list; "tom"/"louis" on preset pages
	Page     int
	NewerURL string // pager links, filters included
	OlderURL string
	HasNewer bool
	HasOlder bool
	Filters  filtersView
}

// revisionView is one entry in a quote's change history.
type revisionView struct {
	Kind    string // "added this quote", "edited this quote", …
	User    string
	Time    string
	Changes []store.Change
}

type quoteView struct {
	baseView
	Quote     store.Quote
	Revisions []revisionView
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
	Note    string // hint shown above the form (editing a past version)
}

// handleList shows the quotes, newest first (best match first when
// searching), paginated. The filter bar (speaker, month, search) feeds the
// same query string the pager keeps alive. htmx requests get just the list
// fragment; browsers get the full page.
//
// Kid pages (/tom, /louis) pass a basePath + fixed speaker: the list is
// preset to quotes with ≥1 line by that speaker (mixed conversations with
// אמא/אבא/סבא show up too — same semantics as the speaker filter). The
// speaker dropdown is hidden (the speaker is implied by the path) and the
// filter form action + pager urls keep the path. basePath "/quotes" + empty
// speaker is the plain all-quotes list (the landing lives at /).
func (s *Server) handleList(basePath, speaker string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fixed := speaker != ""
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || page < 0 {
			page = 0
		}

		fv := filtersView{
			BasePath:     basePath,
			Speaker:      speaker,
			FixedSpeaker: fixed,
			Month:        strings.TrimSpace(r.URL.Query().Get("month")),
			Query:        strings.TrimSpace(r.URL.Query().Get("q")),
		}
		var f store.Filter
		if fixed {
			// kid page: the speaker comes from the path, not the query
			f.Speaker = speaker
		} else {
			fv.Speaker = strings.TrimSpace(r.URL.Query().Get("speaker"))
			if fv.Speaker != "" {
				f.Speaker = fv.Speaker
			}
		}
		if fv.Month != "" {
			if t, err := time.Parse("2006-01", fv.Month); err == nil {
				f.From = t.Format("2006-01-02")
				f.To = t.AddDate(0, 1, -1).Format("2006-01-02")
			} else {
				fv.Month = "" // not a real month; drop it
			}
		}
		f.Query = fv.Query
		fv.Active = (!fixed && f.Speaker != "") || fv.Month != "" || f.Query != ""

		count, err := s.store.CountQuotes(f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		quotes, err := s.store.ListQuotes(f, pageSize, page*pageSize)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := s.fillFilterOptions(&fv); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// pager links keep the current filters (the kid path is in the
		// basePath, so the fixed speaker never appears as a param)
		params := url.Values{}
		if !fixed && fv.Speaker != "" {
			params.Set("speaker", fv.Speaker)
		}
		if fv.Month != "" {
			params.Set("month", fv.Month)
		}
		if fv.Query != "" {
			params.Set("q", fv.Query)
		}

		data := listView{
			baseView: newBase(r),
			Quotes:   quotes,
			Page:     page,
			NewerURL: pageURL(basePath, page-1, params),
			OlderURL: pageURL(basePath, page+1, params),
			HasNewer: page > 0,
			HasOlder: page*pageSize+len(quotes) < count,
			Filters:  fv,
		}
		if fixed {
			data.Kid = strings.TrimPrefix(basePath, "/")
		}
		if isHTMX(r) {
			s.render(w, http.StatusOK, "list", "listfragment", data)
			return
		}
		s.render(w, http.StatusOK, "list", "layout.html", data)
	}
}

// fillFilterOptions loads the dropdown options for the filter bar.
func (s *Server) fillFilterOptions(fv *filtersView) error {
	speakers, err := s.store.ListSpeakers()
	if err != nil {
		return err
	}
	fv.Speakers = speakers
	months, err := s.store.ListMonths()
	if err != nil {
		return err
	}
	fv.Months = make([]monthOption, len(months))
	for i, m := range months {
		label := m
		if t, err := time.Parse("2006-01", m); err == nil {
			label = fmt.Sprintf("%s %d", strings.ToLower(t.Month().String()), t.Year())
		}
		fv.Months[i] = monthOption{Value: m, Label: label}
	}
	return nil
}

// pageURL builds a pager link that keeps the current filters and the given
// base path ("/quotes" for the all-quotes list, "/tom" or "/louis" on kid
// pages).
func pageURL(path string, page int, filters url.Values) string {
	v := make(url.Values, len(filters)+1)
	for k, vals := range filters {
		v[k] = append([]string(nil), vals...)
	}
	v.Set("page", strconv.Itoa(page))
	return path + "?" + v.Encode()
}

// handleNew shows the blank add-quote form (date defaults to today).
func (s *Server) handleNew(w http.ResponseWriter, r *http.Request) {
	s.renderForm(w, r, formView{
		baseView: newBase(r),
		Title:    "add a quote",
		Action:   "/quotes/new",
		Back:     "/quotes",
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
		s.formError(w, r, "add a quote", "/quotes/new", "/quotes", err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/quotes/%d", in.ID), http.StatusSeeOther)
}

// handleQuote shows one quote rendered like the prompt.md example, plus its
// change history (who, when, field-level diff).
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
	history, err := s.historyFor(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, http.StatusOK, "quote", "layout.html", quoteView{newBase(r), q, history})
}

// historyFor builds the change-history view models for a quote, newest first.
func (s *Server) historyFor(id int64) ([]revisionView, error) {
	revs, err := s.store.ListRevisions(id)
	if err != nil {
		return nil, err
	}
	out := make([]revisionView, len(revs))
	for i, rev := range revs {
		out[i] = revisionView{
			Kind:    kindLabel(rev.Kind),
			User:    rev.User,
			Time:    formatTime(rev.ChangedAt),
			Changes: store.DiffSnapshots(rev.Before, rev.After),
		}
	}
	return out, nil
}

// kindLabel names a revision kind for the history list.
func kindLabel(kind string) string {
	switch kind {
	case "create":
		return "added this quote"
	case "update":
		return "edited this quote"
	case "delete":
		return "deleted this quote"
	}
	return kind
}

// handleEdit shows the edit form pre-filled with the quote — or, with a
// ?rev=&side= pair (the qa page's version picker links here), with one
// stored revision snapshot instead, so a past version can be edited and
// re-saved as the current one.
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
	v := formView{
		baseView: newBase(r),
		Title:    "edit quote",
		Action:   fmt.Sprintf("/quotes/%d/edit", id),
		Back:     fmt.Sprintf("/quotes/%d", id),
		Date:     q.Date,
		Context:  q.Context,
		Rows:     rowsFromQuote(q),
	}
	if revQS := r.URL.Query().Get("rev"); revQS != "" {
		revID, err := strconv.ParseInt(revQS, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		revs, err := s.store.ListRevisions(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sn, label, err := versionForEdit(revs, revID, r.URL.Query().Get("side"))
		if err != nil {
			if errors.Is(err, errNoVersion) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		v.Date, v.Context = sn.Date, sn.Context
		v.Rows = rowsFromSnapshot(sn)
		v.Note = label + " — saving will make it the current version"
	}
	s.renderForm(w, r, v)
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
	http.Redirect(w, r, "/quotes", http.StatusSeeOther)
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

// rowsFromSnapshot builds line rows from a stored revision snapshot —
// the pre-fill when editing a past version.
func rowsFromSnapshot(sn *store.Snapshot) []formRow {
	rows := make([]formRow, len(sn.Lines))
	for i, l := range sn.Lines {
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
