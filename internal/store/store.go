// Package store owns the sqlite database: opening, migrations, seeding,
// and all queries (quotes, lines, speakers, revisions).
package store

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // pure-go sqlite driver, no cgo
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrNotFound is returned when a quote (or other row) does not exist.
var ErrNotFound = errors.New("not found")

// Users is the fixed list of people who add quotes ("who's adding?" picker).
// There is no auth; the choice is kept in a cookie and stamped on revisions.
var Users = []string{"adam", "natalie"}

// SeedSpeakers are the speakers we know about on day one (from the first
// quote in the files). Unknown speakers are auto-created at import time too.
var SeedSpeakers = []string{"סבא", "לואי", "תום"}

// memCounter gives every in-memory database its own unique name so parallel
// tests don't accidentally share one.
var memCounter atomic.Int64

// Store wraps the sqlite database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path, applies pending
// migrations and seeds the initial speakers. Use ":memory:" for tests.
//
// journal mode is deliberately the default rollback journal, not wal: the
// db file lives in ~/Dropbox (see the deployment in plan.md), and wal keeps
// recent commits in a -wal sidecar that could sync out of order and corrupt
// the cloud copy. the rollback journal leaves one consistent file on disk at
// all times, which is fine at this write volume.
func Open(path string) (*Store, error) {
	mem := path == "" || path == ":memory:"
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", path)
	if mem {
		dsn = fmt.Sprintf("file:quotes-mem-%d?mode=memory&cache=shared", memCounter.Add(1))
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if mem {
		// a single connection keeps the shared in-memory db coherent
		db.SetMaxOpenConns(1)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.backfillHashes(); err != nil {
		db.Close()
		return nil, fmt.Errorf("backfill content hashes: %w", err)
	}
	if err := s.seed(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// migrate applies embedded migrations in name order, tracking progress in
// PRAGMA user_version.
func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	names, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for i, name := range names {
		v := i + 1
		if v <= version {
			continue
		}
		body, err := migrationsFS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.Exec(string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v)); err != nil {
			return fmt.Errorf("migration %s: set version: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %s: commit: %w", name, err)
		}
	}
	return nil
}

// seed inserts the day-one speakers (idempotent).
func (s *Store) seed() error {
	for _, name := range SeedSpeakers {
		if _, err := s.db.Exec(
			`INSERT OR IGNORE INTO speakers (name, created_at) VALUES (?, ?)`,
			name, now(),
		); err != nil {
			return fmt.Errorf("seed speakers: %w", err)
		}
	}
	return nil
}
