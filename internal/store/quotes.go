package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"math/big"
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

// Validate reports whether a quote payload is well-formed (the same check
// the write methods run). Exported for the json api, which wants to answer
// 422 before touching a write path.
func Validate(q *Quote) error { return q.validate() }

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

// CreateQuote inserts a new quote (auto-creating unknown speakers) and records
// a 'create' revision for user.
func (s *Store) CreateQuote(q *Quote, user string) error {
	if err := q.validate(); err != nil {
		return err
	}
	q.normalize()
	ts := now()
	hash, err := quoteHash(q)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		`INSERT INTO quotes (quote_date, context, content_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		q.Date, nullContext(q.Context), hash, ts, ts,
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
	if err := syncFTS(tx, q); err != nil {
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
	hash, err := quoteHash(q)
	if err != nil {
		return err
	}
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
		`UPDATE quotes SET quote_date = ?, context = ?, content_hash = ?, updated_at = ? WHERE id = ?`,
		q.Date, nullContext(q.Context), hash, now(), q.ID,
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
	if err := syncFTS(tx, q); err != nil {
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
	if _, err := tx.Exec(`DELETE FROM quotes_fts WHERE quote_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// GetQuote returns one quote with its ordered lines.
func (s *Store) GetQuote(id int64) (Quote, error) {
	return getQuoteTx(s.db, id)
}

// DailyQuote returns the deterministic "quote of the day" for a seed string —
// the caller passes today's ISO date. fnv-1a (64-bit) of the seed modulo the
// total quote count picks the offset into quotes ordered by id, so the pick
// is stable across reloads within a day, changes at midnight, and is never
// random per load. ErrNotFound when there are no quotes.
func (s *Store) DailyQuote(seed string) (Quote, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM quotes`).Scan(&count); err != nil {
		return Quote{}, err
	}
	if count == 0 {
		return Quote{}, ErrNotFound
	}
	h := fnv.New64a()
	h.Write([]byte(seed))
	var id int64
	if err := s.db.QueryRow(
		`SELECT id FROM quotes ORDER BY id LIMIT 1 OFFSET ?`,
		h.Sum64()%uint64(count),
	).Scan(&id); err != nil {
		return Quote{}, err
	}
	return getQuoteTx(s.db, id)
}

// RandomQuote returns a uniformly random quote: a crypto/rand index over the
// total quote count, resolved exactly like DailyQuote — quotes ordered by id,
// one at the rolled offset (ids have gaps after deletes, so never id = n+1).
// ErrNotFound when there are no quotes.
func (s *Store) RandomQuote() (Quote, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM quotes`).Scan(&count); err != nil {
		return Quote{}, err
	}
	if count == 0 {
		return Quote{}, ErrNotFound
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(count)))
	if err != nil {
		return Quote{}, err
	}
	var id int64
	if err := s.db.QueryRow(
		`SELECT id FROM quotes ORDER BY id LIMIT 1 OFFSET ?`,
		n.Int64(),
	).Scan(&id); err != nil {
		return Quote{}, err
	}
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

// ftsBody is the text indexed for a quote: context, then every speaker name
// and line text, all concatenated — one searchable blob per quote.
func ftsBody(q *Quote) string {
	var sb strings.Builder
	sb.WriteString(q.Context)
	for _, l := range q.Lines {
		sb.WriteString(" ")
		sb.WriteString(l.Speaker)
		sb.WriteString(" ")
		sb.WriteString(l.Text)
	}
	return sb.String()
}

// syncFTS (re)writes the quote's row in the search index. Called inside the
// create/update transactions so the index never drifts from the content.
func syncFTS(tx *sql.Tx, q *Quote) error {
	if _, err := tx.Exec(`DELETE FROM quotes_fts WHERE quote_id = ?`, q.ID); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO quotes_fts (quote_id, body) VALUES (?, ?)`, q.ID, ftsBody(q))
	return err
}

// queryer is the common subset of *sql.DB and *sql.Tx — both satisfy it, so
// getQuoteTx can run inside a transaction or on the pool without duplicating
// the scanning logic.
type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}
