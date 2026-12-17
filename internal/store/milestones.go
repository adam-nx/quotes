package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Milestone is one dated development milestone for one of the kids (first
// words, first steps…) — the lists at the top of the original source files.
// approx marks a "~" date, rendered with a "~" prefix in the ui.
type Milestone struct {
	ID        int64  `json:"id"`
	Kid       string `json:"kid"`    // "tom" or "louis"
	Date      string `json:"date"`   // ISO yyyy-mm-dd
	Approx    bool   `json:"approx"` // "~" dates → "~"-prefixed dateFmt in the ui
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
}

// validKid reports whether kid is one of the two children milestones are
// tracked for.
func validKid(kid string) bool { return kid == "tom" || kid == "louis" }

// validate checks the invariants for a milestone payload (used by create).
func (m *Milestone) validate() error {
	if !validKid(m.Kid) {
		return fmt.Errorf("kid must be \"tom\" or \"louis\", got %q", m.Kid)
	}
	if m.Date == "" {
		return errors.New("date is required")
	}
	if _, err := time.Parse("2006-01-02", m.Date); err != nil {
		return fmt.Errorf("date must be yyyy-mm-dd: %w", err)
	}
	if strings.TrimSpace(m.Text) == "" {
		return errors.New("text is required")
	}
	return nil
}

// CreateMilestone inserts a new milestone for kid, stamping created_at now.
// This is what the one-time import used and what the add form posts through;
// milestones stay revision-less (no before/after snapshots, no dedupe, no
// fts) — delete exists only at the store/db level, there is no ui for it.
func (s *Store) CreateMilestone(kid, date string, approx bool, text string) (Milestone, error) {
	m := Milestone{Kid: kid, Date: date, Approx: approx, Text: text}
	if err := m.validate(); err != nil {
		return Milestone{}, err
	}
	m.Text = strings.TrimSpace(m.Text)
	m.CreatedAt = now()
	var approxInt int
	if approx {
		approxInt = 1
	}
	res, err := s.db.Exec(
		`INSERT INTO milestones (kid, date, approx, text, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		m.Kid, m.Date, approxInt, m.Text, m.CreatedAt,
	)
	if err != nil {
		return Milestone{}, err
	}
	m.ID, err = res.LastInsertId()
	if err != nil {
		return Milestone{}, err
	}
	return m, nil
}

// GetMilestone returns one milestone by id, ErrNotFound when it doesn't
// exist (mirrors GetQuote).
func (s *Store) GetMilestone(id int64) (Milestone, error) {
	var m Milestone
	var approx int
	err := s.db.QueryRow(
		`SELECT id, kid, date, approx, text, created_at
		 FROM milestones WHERE id = ?`, id,
	).Scan(&m.ID, &m.Kid, &m.Date, &approx, &m.Text, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Milestone{}, ErrNotFound
	}
	if err != nil {
		return Milestone{}, err
	}
	m.Approx = approx != 0
	return m, nil
}

// UpdateMilestone loads the milestone (ErrNotFound when the id is unknown),
// validates the new values with the same rules as create, and rewrites
// kid/date/approx/text — created_at stays as it was. Kid changes are allowed
// here (the store doesn't care) but the web ui keeps the loaded kid.
func (s *Store) UpdateMilestone(id int64, kid, date string, approx bool, text string) (Milestone, error) {
	before, err := s.GetMilestone(id)
	if err != nil {
		return Milestone{}, err
	}
	m := Milestone{ID: id, Kid: kid, Date: date, Approx: approx, Text: text}
	if err := m.validate(); err != nil {
		return Milestone{}, err
	}
	m.Text = strings.TrimSpace(m.Text)
	var approxInt int
	if approx {
		approxInt = 1
	}
	res, err := s.db.Exec(
		`UPDATE milestones SET kid = ?, date = ?, approx = ?, text = ? WHERE id = ?`,
		m.Kid, m.Date, approxInt, m.Text, m.ID,
	)
	if err != nil {
		return Milestone{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Milestone{}, ErrNotFound
	}
	m.CreatedAt = before.CreatedAt
	return m, nil
}

// ListMilestones returns all milestones ordered by kid, then date (the id
// tiebreak keeps same-day entries stable). The milestones page groups them
// into one section per kid itself.
func (s *Store) ListMilestones() ([]Milestone, error) {
	rows, err := s.db.Query(
		`SELECT id, kid, date, approx, text, created_at
		 FROM milestones ORDER BY kid, date, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Milestone
	for rows.Next() {
		var m Milestone
		var approx int
		if err := rows.Scan(&m.ID, &m.Kid, &m.Date, &approx, &m.Text, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.Approx = approx != 0
		out = append(out, m)
	}
	return out, rows.Err()
}
