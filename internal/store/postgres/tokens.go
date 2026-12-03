package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// CreateAPIToken implements auth.Repository.
func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash string, createdAt time.Time) (identity.APIToken, error) {
	t := identity.APIToken{UserID: userID, Name: name, CreatedAt: fromMillis(millis(createdAt))}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO api_tokens (user_id, name, token_hash, created_at) VALUES ($1, $2, $3, $4) RETURNING id`,
		userID, name, tokenHash, millis(createdAt)).Scan(&t.ID)
	if errorCode(err) == foreignKeyViolation {
		return identity.APIToken{}, identity.ErrNotFound
	}
	if err != nil {
		return identity.APIToken{}, err
	}
	return t, nil
}

// ListAPITokens implements auth.Repository.
func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]identity.APIToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, name, created_at FROM api_tokens WHERE user_id = $1
		ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tokens := []identity.APIToken{}
	for rows.Next() {
		var (
			t       identity.APIToken
			created int64
		)
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &created); err != nil {
			return nil, err
		}
		t.CreatedAt = fromMillis(created)
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

// DeleteAPIToken implements auth.Repository.
func (s *Store) DeleteAPIToken(ctx context.Context, userID, id int64) error {
	return s.execOne(ctx, `DELETE FROM api_tokens WHERE id = $1 AND user_id = $2`, id, userID)
}

// GetAPITokenUserID implements auth.Repository.
func (s *Store) GetAPITokenUserID(ctx context.Context, tokenHash string) (int64, error) {
	var userID int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id FROM api_tokens WHERE token_hash = $1`, tokenHash).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, identity.ErrNotFound
	}
	return userID, err
}
