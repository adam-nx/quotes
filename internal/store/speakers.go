package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// Speaker is someone who can be quoted.
type Speaker struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ListSpeakers returns all speakers ordered by name.
func (s *Store) ListSpeakers() ([]Speaker, error) {
	rows, err := s.db.Query(`SELECT id, name FROM speakers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Speaker
	for rows.Next() {
		var sp Speaker
		if err := rows.Scan(&sp.ID, &sp.Name); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// GetOrCreateSpeaker returns the speaker with the given name, creating it
// if it doesn't exist yet. This is how both the ui's "add speaker inline"
// and the api's auto-create work.
func (s *Store) GetOrCreateSpeaker(name string) (Speaker, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Speaker{}, fmt.Errorf("speaker name is required")
	}
	if _, err := s.db.Exec(
		`INSERT OR IGNORE INTO speakers (name, created_at) VALUES (?, ?)`,
		name, now(),
	); err != nil {
		return Speaker{}, err
	}
	var sp Speaker
	err := s.db.QueryRow(`SELECT id, name FROM speakers WHERE name = ?`, name).Scan(&sp.ID, &sp.Name)
	if err != nil {
		return Speaker{}, err
	}
	return sp, nil
}

// getOrCreateSpeakerTx is the in-transaction variant used by quote
// create/update.
func getOrCreateSpeakerTx(tx *sql.Tx, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("speaker name is required")
	}
	if _, err := tx.Exec(
		`INSERT OR IGNORE INTO speakers (name, created_at) VALUES (?, ?)`,
		name, now(),
	); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM speakers WHERE name = ?`, name).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}
