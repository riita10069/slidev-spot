// Package sqlite is the SQLite store, kept in a single file under DATA_DIR.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" driver

	"github.com/riita10069/slidev-spot/internal/auth"
)

// FileName is the database file created inside the data directory.
const FileName = "slidev-spot.db"

// migrations are applied in order; migration i has version i+1. Append only:
// never edit or reorder an entry once it has shipped.
// Times are INTEGER milliseconds since the Unix epoch, in UTC.
var migrations = []string{
	// 1: users, groups, memberships and sessions.
	// AUTOINCREMENT: a deleted user's or group's id is never handed out
	// again, so a stale request for a removed id cannot hit a newer row.
	`CREATE TABLE users (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		username      TEXT NOT NULL UNIQUE,
		role          TEXT NOT NULL CHECK (role IN ('admin', 'user')),
		password_hash TEXT NOT NULL,
		created_at    INTEGER NOT NULL
	);
	CREATE TABLE groups (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT NOT NULL UNIQUE,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE group_members (
		group_id INTEGER NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
		user_id  INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		PRIMARY KEY (group_id, user_id)
	);
	CREATE INDEX group_members_user_id ON group_members (user_id);
	CREATE TABLE sessions (
		token_hash TEXT PRIMARY KEY,
		user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL
	);
	CREATE INDEX sessions_user_id ON sessions (user_id);
	CREATE INDEX sessions_expires_at ON sessions (expires_at);`,
}

// querier is what *sql.DB and *sql.Tx have in common.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Store wraps the SQLite database. Inside InTx, db is the transaction and
// conn is nil.
type Store struct {
	conn *sql.DB
	db   querier
}

// Open creates dataDir if needed, opens dataDir/slidev-spot.db, applies the
// pending migrations and pings the database.
func Open(ctx context.Context, dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	path, err := filepath.Abs(filepath.Join(dataDir, FileName))
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}
	// A file: URI escapes characters such as '#', '?' and '%' in the path.
	// _txlock=immediate takes the write lock at BEGIN, so a transaction that
	// reads and then writes (InTx) waits for busy_timeout instead of failing
	// with SQLITE_BUSY when another writer got in between.
	dsn := url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: "_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate",
	}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	s := &Store{conn: db, db: db}
	if err := s.migrate(ctx, migrations); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	if err := s.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context, list []string) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
	)`); err != nil {
		return err
	}
	var current int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	if current > len(list) {
		return fmt.Errorf("database is at version %d, newer than this binary (%d)", current, len(list))
	}
	for i := current; i < len(list); i++ {
		if err := s.apply(ctx, i+1, list[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Store) apply(ctx context.Context, version int, stmt string) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, stmt); err == nil {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version) VALUES (?)`, version)
	}
	if err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// InTx implements auth.Repository: fn runs on a Store bound to one
// transaction, which commits when fn returns nil and rolls back otherwise.
// Called inside fn, InTx runs the nested fn in the same transaction.
func (s *Store) InTx(ctx context.Context, fn func(auth.Repository) error) error {
	if s.conn == nil {
		return fn(s)
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// Also on a panic in fn, so the write lock is never left held.
	defer tx.Rollback() // a no-op after Commit
	if err := fn(&Store{db: tx}); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error {
	return s.conn.PingContext(ctx)
}

// Close closes the database.
func (s *Store) Close() error {
	return s.conn.Close()
}
