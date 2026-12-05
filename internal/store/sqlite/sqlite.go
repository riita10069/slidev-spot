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

	// 2: SSO users and IdP groups. SQLite cannot change a column's
	// constraints in place, so users and groups are rebuilt (the 12 steps
	// of https://www.sqlite.org/lang_altertable.html#otheralter; apply runs
	// this with foreign keys off, so dropping the old tables removes no
	// memberships or sessions). An SSO user is a separate account from a
	// local user of the same username, so usernames are unique among local
	// users only, and an SSO user is unique by issuer and subject. A local
	// and an IdP group may have the same name.
	// The AUTOINCREMENT counters are carried over, so the ids of removed
	// users and groups stay retired.
	`CREATE TABLE users_new (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		username      TEXT NOT NULL,
		role          TEXT NOT NULL CHECK (role IN ('admin', 'user')),
		password_hash TEXT NOT NULL,
		oidc_issuer   TEXT,
		oidc_subject  TEXT,
		created_at    INTEGER NOT NULL,
		CHECK ((oidc_issuer IS NULL) = (oidc_subject IS NULL))
	);
	INSERT INTO users_new (id, username, role, password_hash, created_at)
		SELECT id, username, role, password_hash, created_at FROM users;
	DELETE FROM sqlite_sequence WHERE name = 'users_new';
	INSERT INTO sqlite_sequence (name, seq) SELECT 'users_new', seq FROM sqlite_sequence WHERE name = 'users';
	DROP TABLE users;
	ALTER TABLE users_new RENAME TO users;
	CREATE UNIQUE INDEX users_local_username ON users (username) WHERE oidc_issuer IS NULL;
	CREATE UNIQUE INDEX users_oidc_subject ON users (oidc_issuer, oidc_subject) WHERE oidc_issuer IS NOT NULL;

	CREATE TABLE groups_new (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT NOT NULL,
		source     TEXT NOT NULL DEFAULT 'local' CHECK (source IN ('local', 'idp')),
		created_at INTEGER NOT NULL,
		UNIQUE (source, name)
	);
	INSERT INTO groups_new (id, name, created_at) SELECT id, name, created_at FROM groups;
	DELETE FROM sqlite_sequence WHERE name = 'groups_new';
	INSERT INTO sqlite_sequence (name, seq) SELECT 'groups_new', seq FROM sqlite_sequence WHERE name = 'groups';
	DROP TABLE groups;
	ALTER TABLE groups_new RENAME TO groups;`,

	// 3: personal API tokens. Only the SHA-256 digest of a token is kept.
	// Names are not unique: a script may make a token of the same name
	// again and again.
	`CREATE TABLE api_tokens (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX api_tokens_user_id ON api_tokens (user_id);`,

	// 4: published decks and the server's secrets. A deck's files live
	// under DATA_DIR/decks/<id>/<content_id>; a user's decks go with the
	// user, and the startup sweep removes their files.
	`CREATE TABLE decks (
		id         TEXT PRIMARY KEY,
		owner_id   INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		title      TEXT NOT NULL,
		content_id TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		UNIQUE (owner_id, name)
	);
	CREATE INDEX decks_owner_updated ON decks (owner_id, updated_at);
	CREATE TABLE secrets (
		name  TEXT PRIMARY KEY,
		value BLOB NOT NULL
	);`,

	// 5: the search index of the decks. tags is a JSON array of the
	// normalized tags. deck_search holds one row per deck: its title, its
	// slides.md without the headmatter, and its tags joined by spaces. The
	// trigram tokenizer lets LIKE '%term%' use the index for terms of three
	// characters or more. A deck that goes, also by the cascade when its
	// owner is deleted, leaves the index through the trigger.
	`ALTER TABLE decks ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';
	CREATE VIRTUAL TABLE deck_search USING fts5(deck_id UNINDEXED, title, body, tags, tokenize='trigram');
	CREATE TRIGGER decks_search_ad AFTER DELETE ON decks BEGIN
		DELETE FROM deck_search WHERE deck_id = old.id;
	END;`,

	// 6: who may see a deck. A deck starts private, and keeps its level
	// and groups when it is published again. deck_groups holds the groups
	// of a deck of the groups level; a deck or group that goes takes its
	// rows with it, so a deleted group never lets anyone new in.
	`ALTER TABLE decks ADD COLUMN visibility TEXT NOT NULL DEFAULT 'private'
		CHECK (visibility IN ('private', 'groups', 'signed_in', 'public'));
	CREATE TABLE deck_groups (
		deck_id  TEXT NOT NULL REFERENCES decks (id) ON DELETE CASCADE,
		group_id INTEGER NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
		PRIMARY KEY (deck_id, group_id)
	);
	CREATE INDEX deck_groups_group_id ON deck_groups (group_id);`,

	// 7: share links. A link opens one deck to whoever holds its token
	// until expires_at; only the SHA-256 hex of the token is stored. A deck
	// that goes takes its links with it.
	`CREATE TABLE share_links (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		deck_id    TEXT NOT NULL REFERENCES decks (id) ON DELETE CASCADE,
		token_hash TEXT NOT NULL UNIQUE,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL
	);
	CREATE INDEX share_links_deck_id ON share_links (deck_id);
	CREATE INDEX share_links_expires_at ON share_links (expires_at);`,

	// 8: slidev-spot's OAuth authorization server for MCP clients. Only the
	// SHA-256 hex of codes, tokens and client secrets is stored. A client
	// gets in only through a user's consent: codes and tokens reference the
	// consent, so revoking it, or deleting its user or client, removes them.
	// redirect_uris, grant_types and audience are JSON arrays of strings.
	`CREATE TABLE oauth_clients (
		client_id     TEXT PRIMARY KEY,
		name          TEXT NOT NULL,
		redirect_uris TEXT NOT NULL,
		grant_types   TEXT NOT NULL,
		auth_method   TEXT NOT NULL CHECK (auth_method IN ('none', 'client_secret_post', 'client_secret_basic')),
		secret_hash   TEXT,
		created_at    INTEGER NOT NULL,
		CHECK ((auth_method = 'none') = (secret_hash IS NULL))
	);
	CREATE INDEX oauth_clients_created_at ON oauth_clients (created_at);
	CREATE TABLE oauth_consents (
		user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		client_id   TEXT NOT NULL REFERENCES oauth_clients (client_id) ON DELETE CASCADE,
		approved_at INTEGER NOT NULL,
		PRIMARY KEY (user_id, client_id)
	);
	CREATE INDEX oauth_consents_client_id ON oauth_consents (client_id);
	CREATE TABLE oauth_codes (
		code_hash      TEXT PRIMARY KEY,
		client_id      TEXT NOT NULL,
		user_id        INTEGER NOT NULL,
		redirect_uri   TEXT NOT NULL,
		code_challenge TEXT NOT NULL,
		scope          TEXT NOT NULL,
		audience       TEXT NOT NULL,
		expires_at     INTEGER NOT NULL,
		FOREIGN KEY (user_id, client_id) REFERENCES oauth_consents (user_id, client_id) ON DELETE CASCADE
	);
	CREATE INDEX oauth_codes_consent ON oauth_codes (user_id, client_id);
	CREATE INDEX oauth_codes_expires_at ON oauth_codes (expires_at);
	CREATE TABLE oauth_tokens (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		token_hash TEXT NOT NULL UNIQUE,
		kind       TEXT NOT NULL CHECK (kind IN ('access', 'refresh')),
		client_id  TEXT NOT NULL,
		user_id    INTEGER NOT NULL,
		scope      TEXT NOT NULL,
		audience   TEXT NOT NULL,
		expires_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		FOREIGN KEY (user_id, client_id) REFERENCES oauth_consents (user_id, client_id) ON DELETE CASCADE
	);
	CREATE INDEX oauth_tokens_consent ON oauth_tokens (user_id, client_id);
	CREATE INDEX oauth_tokens_expires_at ON oauth_tokens (expires_at);`,

	// 9: deck versions. Every publish adds a row that never changes (but
	// for the tags of a deck that predates them, which IndexDeck fills in
	// once); its files stay under DATA_DIR/decks/<deck_id>/<content_id>. decks keeps
	// the latest version's content, title and tags, and its number in
	// version. restored_from is the number of the version a rollback
	// brought back, NULL for an upload. Each deck stored before is its
	// version 1, published by its owner when it was last updated.
	`ALTER TABLE decks ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
	CREATE TABLE deck_versions (
		deck_id       TEXT NOT NULL REFERENCES decks (id) ON DELETE CASCADE,
		version       INTEGER NOT NULL CHECK (version > 0),
		content_id    TEXT NOT NULL,
		title         TEXT NOT NULL,
		tags          TEXT NOT NULL DEFAULT '[]',
		published_by  INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		published_at  INTEGER NOT NULL,
		restored_from INTEGER,
		PRIMARY KEY (deck_id, version)
	);
	CREATE INDEX deck_versions_published_by ON deck_versions (published_by);
	INSERT INTO deck_versions (deck_id, version, content_id, title, tags, published_by, published_at)
		SELECT id, 1, content_id, title, tags, owner_id, updated_at FROM decks;`,

	// 10: a share link shows one version, its number in version, or follows
	// the deck's latest version when version is NULL. A link made before
	// followed the latest; it is pinned to the version its deck has now,
	// as a new link is by default, so it stops following later publishes.
	`ALTER TABLE share_links ADD COLUMN version INTEGER CHECK (version > 0);
	UPDATE share_links SET version = (SELECT version FROM decks WHERE decks.id = share_links.deck_id);`,

	// 11: deck views, for the owner's statistics. A row is one opening of
	// one version and keeps nothing else about the viewer: no address,
	// user agent, session, link or token, and no page.
	// user_id is the signed-in viewer, NULL for an anonymous one; a deleted
	// user's views stay as anonymous ones. A version that goes, also with
	// its deck, takes its views with it. The index on user_id serves the
	// SET NULL when a user is deleted.
	`CREATE TABLE deck_views (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		deck_id       TEXT NOT NULL,
		version       INTEGER NOT NULL,
		viewed_at     INTEGER NOT NULL,
		user_id       INTEGER REFERENCES users (id) ON DELETE SET NULL,
		FOREIGN KEY (deck_id, version) REFERENCES deck_versions (deck_id, version) ON DELETE CASCADE
	);
	CREATE INDEX deck_views_deck_viewed_at ON deck_views (deck_id, viewed_at);
	CREATE INDEX deck_views_user_id ON deck_views (user_id);`,

	// 12: operation counts, for the admin's KPIs (internal/usage). A row is
	// how many operations of one kind came through one entry point in one
	// ISO week ("2026-W01"), and nothing else: no user, deck, title,
	// query or IP is stored.
	`CREATE TABLE operation_counts (
		week  TEXT NOT NULL,
		kind  TEXT NOT NULL,
		entry TEXT NOT NULL,
		count INTEGER NOT NULL,
		PRIMARY KEY (week, kind, entry)
	);`,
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
	return open(ctx, dataDir, migrations)
}

func open(ctx context.Context, dataDir string, list []string) (*Store, error) {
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
	if err := s.migrate(ctx, list); err != nil {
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

// apply runs one migration in a transaction with foreign keys off, so that
// a migration can rebuild a table without the DROP TABLE cascading into the
// rows that reference it. Before it commits, PRAGMA foreign_key_check must
// find no broken reference. The pragma has no effect inside a transaction,
// so it is set on a dedicated connection around it.
func (s *Store) apply(ctx context.Context, version int, stmt string) (err error) {
	conn, err := s.conn.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() {
		// On a failure here Open closes the whole database, so the
		// connection never serves a query without foreign keys.
		if _, onErr := conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON`); onErr != nil {
			err = errors.Join(err, onErr)
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, stmt); err == nil {
		if err = foreignKeyCheck(ctx, tx); err == nil {
			_, err = tx.ExecContext(ctx,
				`INSERT INTO schema_migrations (version) VALUES (?)`, version)
		}
	}
	if err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// foreignKeyCheck fails when any row references a missing row.
func foreignKeyCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var (
			table, parent string
			rowid         sql.NullInt64
			fk            int
		)
		if err := rows.Scan(&table, &rowid, &parent, &fk); err != nil {
			return err
		}
		return fmt.Errorf("foreign key check: a row of %s (rowid %d) references a missing row of %s", table, rowid.Int64, parent)
	}
	return rows.Err()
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
