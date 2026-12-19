// Package store owns the SQLite connection and the SQL statements. All access
// to the database goes through a Queries value bound either to the connection
// pool (reads) or to a transaction (writes).
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// ErrNotFound is returned when a row does not exist (or is soft-deleted when
// the caller asked for an active row).
var ErrNotFound = errors.New("not found")

// ErrConflict is returned by store constraints when a uniqueness precondition
// fails (for example two active branches for the same note/parent pair).
var ErrConflict = errors.New("conflict")

// DBTX is satisfied by both *sql.DB and *sql.Tx.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Store wraps the SQLite database handle.
type Store struct {
	db *sql.DB
	mu sync.Mutex
}

// Open opens (creating if needed) the SQLite database at path and applies the
// schema. A single connection is kept so transactions never race each other
// inside one process.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("empty database path")
	}
	if !isMemory(path) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create data directory: %w", err)
		}
	}

	dsn := path
	if isMemory(path) {
		dsn = "file::memory:?cache=shared"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA foreign_keys = OFF",
	}
	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply %q: %w", pragma, err)
		}
	}

	// Older Go-created databases may contain duplicate entity_changes rows while
	// the schema had no unique (entityName, entityId) index. Deduplicate before
	// applying the original Trilium schema with its unique index.
	_, _ = db.Exec(`DELETE FROM entity_changes WHERE id NOT IN (
		SELECT MAX(id) FROM entity_changes GROUP BY entityName, entityId
	)`)

	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	return &Store{db: db}, nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB exposes the underlying handle for diagnostics.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Read returns a Queries bound to the pool (for reads and single statements).
func (s *Store) Read() *Queries {
	return &Queries{q: s.db}
}

// Tx runs fn inside a transaction. The Queries passed to fn is bound to the
// transaction; using the Store's pool inside fn would deadlock because the
// pool holds a single connection. Never call Read or Tx from inside fn.
func (s *Store) Tx(ctx context.Context, fn func(q *Queries) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()

	if err := fn(&Queries{q: tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// Queries groups the SQL methods over one connection or transaction.
type Queries struct {
	q DBTX
}

func isMemory(path string) bool {
	return path == ":memory:" || path == "file::memory:?cache=shared"
}

// isNoRows reports whether err is sql.ErrNoRows.
func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
