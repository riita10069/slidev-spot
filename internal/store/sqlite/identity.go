package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	sqlitedrv "modernc.org/sqlite"
	sqlitelib "modernc.org/sqlite/lib"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// errorCode returns the extended SQLite result code of err, or 0.
func errorCode(err error) int {
	var e *sqlitedrv.Error
	if errors.As(err, &e) {
		return e.Code()
	}
	return 0
}

func millis(t time.Time) int64 { return t.UnixMilli() }

func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

// CreateUser implements auth.Repository.
func (s *Store) CreateUser(ctx context.Context, username string, role identity.Role, passwordHash string) (identity.User, error) {
	u := identity.User{
		Username:     username,
		Role:         role,
		PasswordHash: passwordHash,
		CreatedAt:    fromMillis(millis(time.Now())),
	}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO users (username, role, password_hash, created_at) VALUES (?, ?, ?, ?) RETURNING id`,
		username, string(role), passwordHash, millis(u.CreatedAt)).Scan(&u.ID)
	if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_UNIQUE {
		return identity.User{}, identity.ErrUsernameTaken
	}
	if err != nil {
		return identity.User{}, err
	}
	return u, nil
}

// userColumns are the columns scanUser reads, in its order.
const userColumns = `id, username, role, password_hash, COALESCE(oidc_issuer, ''), COALESCE(oidc_subject, ''), created_at`

type scanner interface{ Scan(dest ...any) error }

func scanUser(row scanner) (identity.User, error) {
	var (
		u       identity.User
		role    string
		created int64
	)
	if err := row.Scan(&u.ID, &u.Username, &role, &u.PasswordHash, &u.Issuer, &u.Subject, &created); err != nil {
		return identity.User{}, err
	}
	u.Role = identity.Role(role)
	u.CreatedAt = fromMillis(created)
	return u, nil
}

func (s *Store) getUser(ctx context.Context, where string, arg any) (identity.User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE `+where, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, identity.ErrNotFound
	}
	return u, err
}

// GetUserByUsername implements auth.Repository. It finds local users only.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (identity.User, error) {
	return s.getUser(ctx, "username = ? AND oidc_issuer IS NULL", username)
}

// GetUserByID implements auth.Repository.
func (s *Store) GetUserByID(ctx context.Context, id int64) (identity.User, error) {
	return s.getUser(ctx, "id = ?", id)
}

// UpsertOIDCUser implements auth.Repository.
func (s *Store) UpsertOIDCUser(ctx context.Context, issuer, subject, username string) (identity.User, error) {
	return scanUser(s.db.QueryRowContext(ctx,
		`INSERT INTO users (username, role, password_hash, oidc_issuer, oidc_subject, created_at)
		VALUES (?, 'user', '', ?, ?, ?)
		ON CONFLICT (oidc_issuer, oidc_subject) WHERE oidc_issuer IS NOT NULL
		DO UPDATE SET username = excluded.username, role = 'user'
		RETURNING `+userColumns,
		username, issuer, subject, millis(time.Now())))
}

// ListUsers implements auth.Repository.
func (s *Store) ListUsers(ctx context.Context) ([]identity.User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, username, role, '', COALESCE(oidc_issuer, ''), COALESCE(oidc_subject, ''), created_at
		FROM users ORDER BY username, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []identity.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// execOne runs a statement that must change one row, and returns
// identity.ErrNotFound when it changed none.
func (s *Store) execOne(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return identity.ErrNotFound
	}
	return nil
}

// DeleteUser implements auth.Repository. The foreign keys remove the user's
// memberships and sessions.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	return s.execOne(ctx, `DELETE FROM users WHERE id = ?`, id)
}

// CountAdmins implements auth.Repository.
func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role = ?`, string(identity.RoleAdmin)).Scan(&n)
	return n, err
}

// CreateGroup implements auth.Repository. It creates local groups only.
func (s *Store) CreateGroup(ctx context.Context, name string) (identity.Group, error) {
	g := identity.Group{Name: name, Source: identity.GroupLocal}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO groups (name, source, created_at) VALUES (?, 'local', ?) RETURNING id`,
		name, millis(time.Now())).Scan(&g.ID)
	if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_UNIQUE {
		return identity.Group{}, identity.ErrGroupNameTaken
	}
	if err != nil {
		return identity.Group{}, err
	}
	return g, nil
}

// GetGroup implements auth.Repository.
func (s *Store) GetGroup(ctx context.Context, id int64) (identity.Group, error) {
	g := identity.Group{ID: id}
	err := s.db.QueryRowContext(ctx,
		`SELECT name, source FROM groups WHERE id = ?`, id).Scan(&g.Name, &g.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.Group{}, identity.ErrNotFound
	}
	if err != nil {
		return identity.Group{}, err
	}
	return g, nil
}

// ListGroupsWithMembers implements auth.Repository.
func (s *Store) ListGroupsWithMembers(ctx context.Context) ([]auth.GroupWithMembers, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id, g.name, g.source, u.id, u.username, u.role, u.oidc_issuer, u.oidc_subject, u.created_at
		FROM groups g
		LEFT JOIN group_members m ON m.group_id = g.id
		LEFT JOIN users u ON u.id = m.user_id
		ORDER BY g.name, g.id, u.username, u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []auth.GroupWithMembers{}
	for rows.Next() {
		var (
			g        identity.Group
			uid      sql.NullInt64
			username sql.NullString
			role     sql.NullString
			issuer   sql.NullString
			subject  sql.NullString
			created  sql.NullInt64
		)
		if err := rows.Scan(&g.ID, &g.Name, &g.Source, &uid, &username, &role, &issuer, &subject, &created); err != nil {
			return nil, err
		}
		if len(groups) == 0 || groups[len(groups)-1].Group.ID != g.ID {
			groups = append(groups, auth.GroupWithMembers{Group: g, Members: []identity.User{}})
		}
		if uid.Valid {
			last := &groups[len(groups)-1]
			last.Members = append(last.Members, identity.User{
				ID:        uid.Int64,
				Username:  username.String,
				Role:      identity.Role(role.String),
				Issuer:    issuer.String,
				Subject:   subject.String,
				CreatedAt: fromMillis(created.Int64),
			})
		}
	}
	return groups, rows.Err()
}

// DeleteGroup implements auth.Repository. The foreign keys remove its
// memberships.
func (s *Store) DeleteGroup(ctx context.Context, id int64) error {
	return s.execOne(ctx, `DELETE FROM groups WHERE id = ?`, id)
}

// AddMember implements auth.Repository.
func (s *Store) AddMember(ctx context.Context, groupID, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO group_members (group_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`,
		groupID, userID)
	if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
		return identity.ErrNotFound
	}
	return err
}

// ReplaceIdPGroups implements auth.Repository. It runs in one transaction.
func (s *Store) ReplaceIdPGroups(ctx context.Context, userID int64, names []string) error {
	if names == nil {
		names = []string{}
	}
	list, err := json.Marshal(names)
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		// "WHERE true" lets SQLite parse the ON CONFLICT of an INSERT ... SELECT.
		if _, err := tx.db.ExecContext(ctx,
			`INSERT INTO groups (name, source, created_at)
			SELECT value, 'idp', ? FROM json_each(?) WHERE true
			ON CONFLICT (source, name) DO NOTHING`,
			millis(time.Now()), string(list)); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx,
			`DELETE FROM group_members WHERE user_id = ? AND group_id IN (
				SELECT id FROM groups WHERE source = 'idp'
				AND name NOT IN (SELECT value FROM json_each(?)))`,
			userID, string(list)); err != nil {
			return err
		}
		_, err := tx.db.ExecContext(ctx,
			`INSERT INTO group_members (group_id, user_id)
			SELECT id, ? FROM groups WHERE source = 'idp'
			AND name IN (SELECT value FROM json_each(?))
			ON CONFLICT DO NOTHING`,
			userID, string(list))
		if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
			return identity.ErrNotFound
		}
		return err
	})
}

// RemoveMember implements auth.Repository.
func (s *Store) RemoveMember(ctx context.Context, groupID, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM group_members WHERE group_id = ? AND user_id = ?`, groupID, userID)
	return err
}

// CreateSession implements auth.Repository.
func (s *Store) CreateSession(ctx context.Context, sess identity.Session) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		sess.TokenHash, sess.UserID, millis(sess.CreatedAt), millis(sess.ExpiresAt))
	if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
		return identity.ErrNotFound
	}
	return err
}

// GetSession implements auth.Repository.
func (s *Store) GetSession(ctx context.Context, tokenHash string, now time.Time) (identity.Session, error) {
	sess := identity.Session{TokenHash: tokenHash}
	var created, expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, created_at, expires_at FROM sessions WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, millis(now)).Scan(&sess.UserID, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.Session{}, identity.ErrNotFound
	}
	if err != nil {
		return identity.Session{}, err
	}
	sess.CreatedAt, sess.ExpiresAt = fromMillis(created), fromMillis(expires)
	return sess, nil
}

// DeleteSession implements auth.Repository.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// DeleteSessionsForUser implements auth.Repository.
func (s *Store) DeleteSessionsForUser(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// DeleteExpiredSessions implements auth.Repository.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, millis(now))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
