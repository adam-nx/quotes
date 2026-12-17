package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// Snapshot is the full content of a quote at one point in time, as stored in
// the revisions log: everything except the id. create revisions keep only
// After, delete revisions only Before, update revisions both — enough to
// diff any change and recover any delete.
type Snapshot struct {
	Date    string `json:"date"`
	Context string `json:"context,omitempty"`
	Lines   []Line `json:"lines"`
}

// snapshot marshals the quote's content for storage in a revision row.
func (q *Quote) snapshot() (string, error) {
	b, err := json.Marshal(Snapshot{Date: q.Date, Context: q.Context, Lines: q.Lines})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Revision is one recorded change: who changed a quote, when, and the full
// content before and/or after.
type Revision struct {
	ID        int64
	QuoteID   int64
	Kind      string // "create" | "update" | "delete"
	User      string
	Before    *Snapshot // nil on create
	After     *Snapshot // nil on delete
	ChangedAt string    // RFC3339 (UTC)
}

// ListRevisions returns a quote's change history, newest first.
func (s *Store) ListRevisions(quoteID int64) ([]Revision, error) {
	rows, err := s.db.Query(
		`SELECT id, quote_id, kind, user, before_json, after_json, changed_at
		 FROM revisions WHERE quote_id = ?
		 ORDER BY changed_at DESC, id DESC`, quoteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var revs []Revision
	for rows.Next() {
		var r Revision
		var before, after sql.NullString
		if err := rows.Scan(&r.ID, &r.QuoteID, &r.Kind, &r.User, &before, &after, &r.ChangedAt); err != nil {
			return nil, err
		}
		if r.Before, err = parseSnapshot(before); err != nil {
			return nil, err
		}
		if r.After, err = parseSnapshot(after); err != nil {
			return nil, err
		}
		revs = append(revs, r)
	}
	return revs, rows.Err()
}

// RevisedQuoteIDs returns the ids of quotes with an 'update' revision —
// quotes that were edited after their import — ordered by id. The qa
// page lists their stored versions side by side. Ids whose quote was
// deleted afterwards still come back (revisions outlive quotes); callers
// skip the ones that no longer resolve to a live quote.
func (s *Store) RevisedQuoteIDs() ([]int64, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT quote_id FROM revisions WHERE kind = 'update' ORDER BY quote_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// parseSnapshot decodes a stored snapshot json; NULL or "" maps to nil (the
// side that doesn't exist for create/delete revisions).
func parseSnapshot(raw sql.NullString) (*Snapshot, error) {
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}
	var sn Snapshot
	if err := json.Unmarshal([]byte(raw.String), &sn); err != nil {
		return nil, fmt.Errorf("decode snapshot: %w", err)
	}
	return &sn, nil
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
