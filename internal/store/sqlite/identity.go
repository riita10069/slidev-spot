package sqlite

import (
	"context"
	"database/sql"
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

const userColumns = `id, username, role, password_hash, created_at`

type scanner interface{ Scan(dest ...any) error }

func scanUser(row scanner) (identity.User, error) {
	var (
		u       identity.User
		role    string
		created int64
	)
	if err := row.Scan(&u.ID, &u.Username, &role, &u.PasswordHash, &created); err != nil {
		return identity.User{}, err
	}
	u.Role = identity.Role(role)
	u.CreatedAt = fromMillis(created)
	return u, nil
}

func (s *Store) getUser(ctx context.Context, where string, arg any) (identity.User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE `+where+` = ?`, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, identity.ErrNotFound
	}
	return u, err
}

// GetUserByUsername implements auth.Repository.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (identity.User, error) {
	return s.getUser(ctx, "username", username)
}

// GetUserByID implements auth.Repository.
func (s *Store) GetUserByID(ctx context.Context, id int64) (identity.User, error) {
	return s.getUser(ctx, "id", id)
}

// ListUsers implements auth.Repository.
func (s *Store) ListUsers(ctx context.Context) ([]identity.User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, username, role, '', created_at FROM users ORDER BY username`)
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

// CreateGroup implements auth.Repository.
func (s *Store) CreateGroup(ctx context.Context, name string) (identity.Group, error) {
	g := identity.Group{Name: name}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO groups (name, created_at) VALUES (?, ?) RETURNING id`,
		name, millis(time.Now())).Scan(&g.ID)
	if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_UNIQUE {
		return identity.Group{}, identity.ErrGroupNameTaken
	}
	if err != nil {
		return identity.Group{}, err
	}
	return g, nil
}

// ListGroupsWithMembers implements auth.Repository.
func (s *Store) ListGroupsWithMembers(ctx context.Context) ([]auth.GroupWithMembers, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id, g.name, u.id, u.username, u.role, u.created_at
		FROM groups g
		LEFT JOIN group_members m ON m.group_id = g.id
		LEFT JOIN users u ON u.id = m.user_id
		ORDER BY g.name, g.id, u.username`)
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
			created  sql.NullInt64
		)
		if err := rows.Scan(&g.ID, &g.Name, &uid, &username, &role, &created); err != nil {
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
