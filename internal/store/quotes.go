package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Line is one spoken line inside a quote: who said it, and what.
type Line struct {
	Position int    `json:"position"`
	Speaker  string `json:"speaker"`
	Text     string `json:"text"`
}

// Quote is a dated, ordered set of lines with optional context.
type Quote struct {
	ID      int64  `json:"id"`
	Date    string `json:"date"` // ISO yyyy-mm-dd — the date it was said
	Context string `json:"context,omitempty"`
	Lines   []Line `json:"lines"`
}

// validate checks the invariants for a quote payload (used by create and
// update, and later by the json api).
func (q *Quote) validate() error {
	if q.Date == "" {
		return errors.New("date is required")
	}
	if _, err := time.Parse("2006-01-02", q.Date); err != nil {
		return fmt.Errorf("date must be yyyy-mm-dd: %w", err)
	}
	if len(q.Lines) == 0 {
		return errors.New("at least one line is required")
	}
	for i, l := range q.Lines {
		if strings.TrimSpace(l.Speaker) == "" {
			return fmt.Errorf("line %d: speaker is required", i+1)
		}
		if strings.TrimSpace(l.Text) == "" {
			return fmt.Errorf("line %d: text is required", i+1)
		}
	}
	return nil
}

// normalize cleans up user input: trimmed context, trimmed speakers/text and
// positions renumbered 0..n-1.
func (q *Quote) normalize() {
	q.Context = strings.TrimSpace(q.Context)
	for i := range q.Lines {
		q.Lines[i].Position = i
		q.Lines[i].Speaker = strings.TrimSpace(q.Lines[i].Speaker)
		q.Lines[i].Text = strings.TrimSpace(q.Lines[i].Text)
	}
}

// nullContext maps an empty context to sql NULL.
func nullContext(c string) any {
	if c == "" {
		return nil
	}
	return c
}

// snapshotJSON is the full content snapshot stored in revisions (create =
// after only, delete = before only, update = both).
type snapshotJSON struct {
	Date    string `json:"date"`
	Context string `json:"context,omitempty"`
	Lines   []Line `json:"lines"`
}

func (q *Quote) snapshot() (string, error) {
	b, err := json.Marshal(snapshotJSON{Date: q.Date, Context: q.Context, Lines: q.Lines})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CreateQuote inserts a new quote (auto-creating unknown speakers) and records
// a 'create' revision for user.
func (s *Store) CreateQuote(q *Quote, user string) error {
	if err := q.validate(); err != nil {
		return err
	}
	q.normalize()
	ts := now()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		`INSERT INTO quotes (quote_date, context, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		q.Date, nullContext(q.Context), ts, ts,
	)
	if err != nil {
		return err
	}
	q.ID, err = res.LastInsertId()
	if err != nil {
		return err
	}
	if err := insertLines(tx, q); err != nil {
		return err
	}
	after, err := q.snapshot()
	if err != nil {
		return err
	}
	if err := insertRevision(tx, q.ID, "create", user, "", after); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateQuote replaces the quote's content (date, context, all lines) and
// records an 'update' revision with before/after snapshots. Unknown
// speakers are auto-created.
func (s *Store) UpdateQuote(q *Quote, user string) error {
	if err := q.validate(); err != nil {
		return err
	}
	q.normalize()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	before, err := getQuoteTx(tx, q.ID)
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	res, err := tx.Exec(
		`UPDATE quotes SET quote_date = ?, context = ?, updated_at = ? WHERE id = ?`,
		q.Date, nullContext(q.Context), now(), q.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM lines WHERE quote_id = ?`, q.ID); err != nil {
		return err
	}
	if err := insertLines(tx, q); err != nil {
		return err
	}
	beforeJSON, err := before.snapshot()
	if err != nil {
		return err
	}
	afterJSON, err := q.snapshot()
	if err != nil {
		return err
	}
	if err := insertRevision(tx, q.ID, "update", user, beforeJSON, afterJSON); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteQuote removes the quote (lines cascade) and records a 'delete'
// revision holding the full content, so deletes are recoverable.
func (s *Store) DeleteQuote(id int64, user string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	before, err := getQuoteTx(tx, id)
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM quotes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	beforeJSON, err := before.snapshot()
	if err != nil {
		return err
	}
	if err := insertRevision(tx, id, "delete", user, beforeJSON, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// GetQuote returns one quote with its ordered lines.
func (s *Store) GetQuote(id int64) (Quote, error) {
	return getQuoteTx(s.db, id)
}

// getQuoteTx fetches one quote with its ordered lines; it works both on a
// *sql.Tx (inside create/update/delete) and on the pool itself.
func getQuoteTx(q queryer, id int64) (Quote, error) {
	var out Quote
	err := q.QueryRow(
		`SELECT id, quote_date, COALESCE(context, '') FROM quotes WHERE id = ?`, id,
	).Scan(&out.ID, &out.Date, &out.Context)
	if errors.Is(err, sql.ErrNoRows) {
		return Quote{}, ErrNotFound
	}
	if err != nil {
		return Quote{}, err
	}
	rows, err := q.Query(
		`SELECT l.position, sp.name, l.text
		 FROM lines l JOIN speakers sp ON sp.id = l.speaker_id
		 WHERE l.quote_id = ?
		 ORDER BY l.position`, id)
	if err != nil {
		return Quote{}, err
	}
	defer rows.Close()
	out.Lines = nil
	for rows.Next() {
		var l Line
		if err := rows.Scan(&l.Position, &l.Speaker, &l.Text); err != nil {
			return Quote{}, err
		}
		out.Lines = append(out.Lines, l)
	}
	return out, rows.Err()
}

// insertLines writes the quote's lines, auto-creating unknown speakers.
func insertLines(tx *sql.Tx, q *Quote) error {
	for _, l := range q.Lines {
		speakerID, err := getOrCreateSpeakerTx(tx, l.Speaker)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO lines (quote_id, position, speaker_id, text) VALUES (?, ?, ?, ?)`,
			q.ID, l.Position, speakerID, l.Text,
		); err != nil {
			return err
		}
	}
	return nil
}

// insertRevision records a change in the history log.
func insertRevision(tx *sql.Tx, quoteID int64, kind, user, before, after string) error {
	beforeJSON, afterJSON := nullContext(before), nullContext(after)
	_, err := tx.Exec(
		`INSERT INTO revisions (quote_id, kind, user, before_json, after_json, changed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		quoteID, kind, user, beforeJSON, afterJSON, now(),
	)
	return err
}

// ListQuotes returns a page of quotes, newest first (by quote_date, then id).
// Lines are fetched in a second query so pagination counts quotes, not rows.
func (s *Store) ListQuotes(limit, offset int) ([]Quote, error) {
	rows, err := s.db.Query(
		`SELECT id, quote_date, COALESCE(context, '')
		 FROM quotes
		 ORDER BY quote_date DESC, id DESC
		 LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var quotes []Quote
	for rows.Next() {
		var q Quote
		if err := rows.Scan(&q.ID, &q.Date, &q.Context); err != nil {
			return nil, err
		}
		quotes = append(quotes, q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(quotes) == 0 {
		return quotes, nil
	}

	ids := make([]string, len(quotes))
	args := make([]any, len(quotes))
	for i, q := range quotes {
		ids[i] = "?"
		args[i] = q.ID
	}
	lineRows, err := s.db.Query(
		`SELECT l.quote_id, l.position, sp.name, l.text
		 FROM lines l JOIN speakers sp ON sp.id = l.speaker_id
		 WHERE l.quote_id IN (`+strings.Join(ids, ",")+`)
		 ORDER BY l.quote_id, l.position`, args...)
	if err != nil {
		return nil, err
	}
	defer lineRows.Close()
	byID := make(map[int64]*Quote, len(quotes))
	for i := range quotes {
		byID[quotes[i].ID] = &quotes[i]
	}
	for lineRows.Next() {
		var quoteID int64
		var l Line
		if err := lineRows.Scan(&quoteID, &l.Position, &l.Speaker, &l.Text); err != nil {
			return nil, err
		}
		q := byID[quoteID]
		q.Lines = append(q.Lines, l)
	}
	return quotes, lineRows.Err()
}

// CountQuotes returns the total number of quotes (for pagination).
func (s *Store) CountQuotes() (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM quotes`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// queryer is the common subset of *sql.DB and *sql.Tx — both satisfy it, so
// getQuoteTx can run inside a transaction or on the pool without duplicating
// the scanning logic.
type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}
