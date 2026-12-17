package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// dedupe: every quote row carries a content_hash — sha256 over its
// normalized snapshot json — so POST /api/quotes?dedupe=true can skip
// quotes whose exact content already exists (see the import flow in
// plan.md).

// quoteHash returns the dedupe hash of a quote's normalized content: date,
// context, and every line's speaker + text in order, with whitespace
// trimmed and positions renumbered. Two quotes hash the same iff their
// content matches after normalization.
func quoteHash(q *Quote) (string, error) {
	c := *q
	c.Lines = append([]Line(nil), q.Lines...)
	c.normalize()
	b, err := json.Marshal(Snapshot{Date: c.Date, Context: c.Context, Lines: c.Lines})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// FindDuplicate returns the id of the existing quote whose content exactly
// matches q (after normalization), or 0 when there is none.
func (s *Store) FindDuplicate(q *Quote) (int64, error) {
	h, err := quoteHash(q)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRow(
		`SELECT id FROM quotes WHERE content_hash = ? ORDER BY id LIMIT 1`, h,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

// backfillHashes fills in content_hash for rows written before the column
// existed (migration 003 adds it as ”). Runs on every open; an indexed
// no-op once every row has a hash.
func (s *Store) backfillHashes() error {
	rows, err := s.db.Query(`SELECT id FROM quotes WHERE content_hash = ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		q, err := getQuoteTx(s.db, id)
		if err != nil {
			return fmt.Errorf("backfill quote %d: %w", id, err)
		}
		h, err := quoteHash(&q)
		if err != nil {
			return fmt.Errorf("backfill quote %d: %w", id, err)
		}
		if _, err := s.db.Exec(
			`UPDATE quotes SET content_hash = ? WHERE id = ?`, h, id,
		); err != nil {
			return fmt.Errorf("backfill quote %d: %w", id, err)
		}
	}
	return nil
}
