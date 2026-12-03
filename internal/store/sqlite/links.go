package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	sqlitelib "modernc.org/sqlite/lib"

	"github.com/riita10069/slidev-spot/internal/decks"
)

// CreateShareLink implements decks.Repository.
func (s *Store) CreateShareLink(ctx context.Context, l decks.ShareLink, tokenHash string) (decks.ShareLink, error) {
	l.CreatedAt, l.ExpiresAt = fromMillis(millis(l.CreatedAt)), fromMillis(millis(l.ExpiresAt))
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO share_links (deck_id, version, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		l.DeckID, sql.NullInt64{Int64: l.Version, Valid: l.Version > 0}, tokenHash, millis(l.CreatedAt), millis(l.ExpiresAt)).Scan(&l.ID)
	if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
		return decks.ShareLink{}, decks.ErrNotFound
	}
	if err != nil {
		return decks.ShareLink{}, err
	}
	return l, nil
}

// ListShareLinks implements decks.Repository.
func (s *Store) ListShareLinks(ctx context.Context, deckID string, now time.Time) ([]decks.ShareLink, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, deck_id, version, created_at, expires_at FROM share_links
		WHERE deck_id = ? AND expires_at > ? ORDER BY created_at DESC, id DESC`, deckID, millis(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []decks.ShareLink{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// DeleteShareLink implements decks.Repository.
func (s *Store) DeleteShareLink(ctx context.Context, deckID string, id int64) error {
	return s.execOne(ctx, `DELETE FROM share_links WHERE id = ? AND deck_id = ?`, id, deckID)
}

// GetShareLinkByHash implements decks.Repository.
func (s *Store) GetShareLinkByHash(ctx context.Context, tokenHash string, now time.Time) (decks.ShareLink, error) {
	return s.getLink(ctx, "token_hash", tokenHash, now)
}

// GetShareLink implements decks.Repository.
func (s *Store) GetShareLink(ctx context.Context, id int64, now time.Time) (decks.ShareLink, error) {
	return s.getLink(ctx, "id", id, now)
}

// DeleteExpiredShareLinks implements decks.Repository.
func (s *Store) DeleteExpiredShareLinks(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM share_links WHERE expires_at <= ?`, millis(now))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// getLink returns the live link whose column (a fixed name, never input)
// is key.
func (s *Store) getLink(ctx context.Context, column string, key any, now time.Time) (decks.ShareLink, error) {
	l, err := scanLink(s.db.QueryRowContext(ctx,
		`SELECT id, deck_id, version, created_at, expires_at FROM share_links
		WHERE `+column+` = ? AND expires_at > ?`, key, millis(now)))
	if errors.Is(err, sql.ErrNoRows) {
		return decks.ShareLink{}, decks.ErrNotFound
	}
	return l, err
}

func scanLink(row interface{ Scan(...any) error }) (decks.ShareLink, error) {
	var (
		l                decks.ShareLink
		version          sql.NullInt64
		created, expires int64
	)
	if err := row.Scan(&l.ID, &l.DeckID, &version, &created, &expires); err != nil {
		return decks.ShareLink{}, err
	}
	l.Version = version.Int64
	l.CreatedAt, l.ExpiresAt = fromMillis(created), fromMillis(expires)
	return l, nil
}
