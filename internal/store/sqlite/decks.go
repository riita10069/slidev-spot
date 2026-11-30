package sqlite

import (
	"context"
	"database/sql"
	"errors"

	sqlitelib "modernc.org/sqlite/lib"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
)

const deckColumns = `id, owner_id, name, title, content_id, created_at, updated_at`

func scanDeck(row scanner) (decks.Deck, error) {
	var (
		d                decks.Deck
		created, updated int64
	)
	if err := row.Scan(&d.ID, &d.OwnerID, &d.Name, &d.Title, &d.ContentID, &created, &updated); err != nil {
		return decks.Deck{}, err
	}
	d.CreatedAt, d.UpdatedAt = fromMillis(created), fromMillis(updated)
	return d, nil
}

func (s *Store) getDeck(ctx context.Context, where string, args ...any) (decks.Deck, error) {
	d, err := scanDeck(s.db.QueryRowContext(ctx, `SELECT `+deckColumns+` FROM decks WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return decks.Deck{}, decks.ErrNotFound
	}
	return d, err
}

// UpsertDeck implements decks.Repository. The read of the old content ID
// and the write run in one transaction.
func (s *Store) UpsertDeck(ctx context.Context, d decks.Deck) (stored decks.Deck, prevContentID string, err error) {
	err = s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		err := tx.db.QueryRowContext(ctx,
			`SELECT content_id FROM decks WHERE owner_id = ? AND name = ?`, d.OwnerID, d.Name).Scan(&prevContentID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		stored, err = scanDeck(tx.db.QueryRowContext(ctx,
			`INSERT INTO decks (`+deckColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (owner_id, name) DO UPDATE SET
				title = excluded.title, content_id = excluded.content_id, updated_at = excluded.updated_at
			RETURNING `+deckColumns,
			d.ID, d.OwnerID, d.Name, d.Title, d.ContentID, millis(d.CreatedAt), millis(d.UpdatedAt)))
		if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
			return decks.ErrNotFound
		}
		return err
	})
	if err != nil {
		return decks.Deck{}, "", err
	}
	return stored, prevContentID, nil
}

// GetDeck implements decks.Repository.
func (s *Store) GetDeck(ctx context.Context, id string) (decks.Deck, error) {
	return s.getDeck(ctx, `id = ?`, id)
}

// GetDeckByName implements decks.Repository.
func (s *Store) GetDeckByName(ctx context.Context, ownerID int64, name string) (decks.Deck, error) {
	return s.getDeck(ctx, `owner_id = ? AND name = ?`, ownerID, name)
}

// ListDecksByOwner implements decks.Repository.
func (s *Store) ListDecksByOwner(ctx context.Context, ownerID int64) ([]decks.Deck, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+deckColumns+` FROM decks WHERE owner_id = ? ORDER BY updated_at DESC, id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []decks.Deck{}
	for rows.Next() {
		d, err := scanDeck(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// ContentIDs implements decks.Repository.
func (s *Store) ContentIDs(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, content_id FROM decks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]string{}
	for rows.Next() {
		var id, content string
		if err := rows.Scan(&id, &content); err != nil {
			return nil, err
		}
		ids[id] = content
	}
	return ids, rows.Err()
}

// GetOrCreateSecret implements decks.Repository.
func (s *Store) GetOrCreateSecret(ctx context.Context, name string, fresh []byte) ([]byte, error) {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO secrets (name, value) VALUES (?, ?) ON CONFLICT (name) DO NOTHING`, name, fresh); err != nil {
		return nil, err
	}
	var value []byte
	err := s.db.QueryRowContext(ctx, `SELECT value FROM secrets WHERE name = ?`, name).Scan(&value)
	return value, err
}
