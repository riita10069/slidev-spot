package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sqlitelib "modernc.org/sqlite/lib"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

const deckColumns = `id, owner_id, name, title, tags, content_id, created_at, updated_at, visibility, version`

// deckColumnsOf is deckColumns qualified by the table alias d.
const deckColumnsOf = `d.id, d.owner_id, d.name, d.title, d.tags, d.content_id, d.created_at, d.updated_at, d.visibility, d.version`

// scanDeck reads the deckColumns of row and then the extra columns.
func scanDeck(row scanner, extra ...any) (decks.Deck, error) {
	var (
		d                decks.Deck
		tags             string
		created, updated int64
	)
	dest := append([]any{&d.ID, &d.OwnerID, &d.Name, &d.Title, &tags, &d.ContentID, &created, &updated, &d.Visibility, &d.Version}, extra...)
	if err := row.Scan(dest...); err != nil {
		return decks.Deck{}, err
	}
	if err := json.Unmarshal([]byte(tags), &d.Tags); err != nil {
		return decks.Deck{}, fmt.Errorf("deck %s: tags: %w", d.ID, err)
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	d.CreatedAt, d.UpdatedAt = fromMillis(created), fromMillis(updated)
	return d, nil
}

// visibleTo returns the SQL predicate, on the decks row of the alias, that
// holds for the decks the viewer may see, and its arguments: the SQL form of
// decks.Deck.VisibleTo for a signed-in viewer. A signed-out viewer matches
// nothing. Memberships are read by the query itself, so a user who left a
// group stops seeing its decks on the next request. Every query that lists
// or searches decks puts it in its WHERE, so no row of a deck the viewer may
// not see is ever read.
func visibleTo(alias string, viewer decks.Viewer) (string, []any) {
	if viewer.UserID <= 0 {
		return `0`, nil
	}
	return `(` + alias + `.owner_id = ? OR ` + alias + `.visibility IN ('public', 'signed_in') OR (` +
			alias + `.visibility = 'groups' AND EXISTS (SELECT 1 FROM deck_groups dg
			JOIN group_members gm ON gm.group_id = dg.group_id
			WHERE dg.deck_id = ` + alias + `.id AND gm.user_id = ?)))`,
		[]any{viewer.UserID, viewer.UserID}
}

func (s *Store) getDeck(ctx context.Context, where string, args ...any) (decks.Deck, error) {
	d, err := scanDeck(s.db.QueryRowContext(ctx, `SELECT `+deckColumns+` FROM decks WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return decks.Deck{}, decks.ErrNotFound
	}
	if err != nil {
		return decks.Deck{}, err
	}
	if d.Visibility == decks.VisibilityGroups {
		d.GroupIDs, err = s.ids(ctx, `SELECT group_id FROM deck_groups WHERE deck_id = ? ORDER BY group_id`, d.ID)
	}
	return d, err
}

// ids returns the one integer column of the query's rows, never nil.
func (s *Store) ids(ctx context.Context, query string, args ...any) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// UserGroupIDs implements decks.Repository.
func (s *Store) UserGroupIDs(ctx context.Context, userID int64) ([]int64, error) {
	return s.ids(ctx, `SELECT group_id FROM group_members WHERE user_id = ? ORDER BY group_id`, userID)
}

// SetVisibility implements decks.Repository. The update of the level and
// the replacement of the groups run in one transaction.
func (s *Store) SetVisibility(ctx context.Context, deckID string, v decks.Visibility, groupIDs []int64) error {
	return s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		if err := tx.execOne(ctx, `UPDATE decks SET visibility = ? WHERE id = ?`, string(v), deckID); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM deck_groups WHERE deck_id = ?`, deckID); err != nil {
			return err
		}
		for _, g := range groupIDs {
			_, err := tx.db.ExecContext(ctx,
				`INSERT INTO deck_groups (deck_id, group_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, deckID, g)
			if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
				return decks.ErrInvalidGroups
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// DeckGroups implements decks.Repository.
func (s *Store) DeckGroups(ctx context.Context, deckID string) ([]identity.Group, error) {
	return s.groups(ctx, `SELECT g.id, g.name, g.source FROM deck_groups dg
		JOIN groups g ON g.id = dg.group_id WHERE dg.deck_id = ? ORDER BY g.name, g.id`, deckID)
}

// UserGroups implements decks.Repository.
func (s *Store) UserGroups(ctx context.Context, userID int64) ([]identity.Group, error) {
	return s.groups(ctx, `SELECT g.id, g.name, g.source FROM group_members m
		JOIN groups g ON g.id = m.group_id WHERE m.user_id = ? ORDER BY g.name, g.id`, userID)
}

// groups runs query, which selects id, name and source, with arg; never nil.
func (s *Store) groups(ctx context.Context, query string, arg any) ([]identity.Group, error) {
	rows, err := s.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []identity.Group{}
	for rows.Next() {
		var g identity.Group
		if err := rows.Scan(&g.ID, &g.Name, &g.Source); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

// UpsertDeck implements decks.Repository. The write of the row, the new
// version and the replacement of the deck's search row run in one
// transaction.
func (s *Store) UpsertDeck(ctx context.Context, d decks.Deck, body string) (stored decks.Deck, err error) {
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return decks.Deck{}, err
	}
	err = s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		stored, err = scanDeck(tx.db.QueryRowContext(ctx,
			`INSERT INTO decks (`+deckColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'private', 1)
			ON CONFLICT (owner_id, name) DO UPDATE SET
				title = excluded.title, tags = excluded.tags, content_id = excluded.content_id,
				updated_at = excluded.updated_at,
				version = (SELECT COALESCE(MAX(v.version), 0) + 1 FROM deck_versions v WHERE v.deck_id = decks.id)
			RETURNING `+deckColumns,
			d.ID, d.OwnerID, d.Name, d.Title, string(tagsJSON), d.ContentID, millis(d.CreatedAt), millis(d.UpdatedAt)))
		if errorCode(err) == sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY {
			return decks.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO deck_versions
			(deck_id, version, content_id, title, tags, published_by, published_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			stored.ID, stored.Version, stored.ContentID, stored.Title, string(tagsJSON), d.OwnerID, millis(d.UpdatedAt)); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM deck_search WHERE deck_id = ?`, stored.ID); err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO deck_search (deck_id, title, body, tags) VALUES (?, ?, ?, ?)`,
			stored.ID, stored.Title, body, strings.Join(stored.Tags, " "))
		return err
	})
	if err != nil {
		return decks.Deck{}, err
	}
	return stored, nil
}

// GetDeck implements decks.Repository.
func (s *Store) GetDeck(ctx context.Context, id string) (decks.Deck, error) {
	return s.getDeck(ctx, `id = ?`, id)
}

const versionColumns = `v.deck_id, v.version, v.content_id, v.title, v.tags, v.published_by, u.username,
	v.published_at, COALESCE(v.restored_from, 0)`

// versionsQuery selects the versionColumns of the deck's versions; a
// caller may append more conditions and an ORDER BY.
const versionsQuery = `SELECT ` + versionColumns + ` FROM deck_versions v
	JOIN users u ON u.id = v.published_by WHERE v.deck_id = ?`

// DeleteDeck implements decks.Repository. The foreign keys remove the
// deck's versions with their views, its share links and its groups; deck_search is emptied by the decks_search_ad trigger.
func (s *Store) DeleteDeck(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM decks WHERE id = ?`, id)
}

func scanVersion(row scanner) (decks.Version, error) {
	var (
		v         decks.Version
		tags      string
		published int64
	)
	if err := row.Scan(&v.DeckID, &v.Number, &v.ContentID, &v.Title, &tags, &v.PublishedBy, &v.PublisherName,
		&published, &v.RestoredFrom); err != nil {
		return decks.Version{}, err
	}
	if err := json.Unmarshal([]byte(tags), &v.Tags); err != nil {
		return decks.Version{}, fmt.Errorf("deck %s version %d: tags: %w", v.DeckID, v.Number, err)
	}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	v.PublishedAt = fromMillis(published)
	return v, nil
}

// ListVersions implements decks.Repository.
func (s *Store) ListVersions(ctx context.Context, deckID string) ([]decks.Version, error) {
	rows, err := s.db.QueryContext(ctx, versionsQuery+` ORDER BY v.version DESC`, deckID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []decks.Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// GetVersion implements decks.Repository.
func (s *Store) GetVersion(ctx context.Context, deckID string, n int) (decks.Version, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx, versionsQuery+` AND v.version = ?`, deckID, n))
	if errors.Is(err, sql.ErrNoRows) {
		return decks.Version{}, decks.ErrNotFound
	}
	return v, err
}

// AddVersion implements decks.Repository. The update of the deck, the new
// version and the replacement of the deck's search row run in one
// transaction.
func (s *Store) AddVersion(ctx context.Context, deckID string, v decks.Version, body string) (stored decks.Deck, err error) {
	tags := v.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return decks.Deck{}, err
	}
	var restored any
	if v.RestoredFrom > 0 {
		restored = v.RestoredFrom
	}
	err = s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		stored, err = scanDeck(tx.db.QueryRowContext(ctx, `UPDATE decks SET
				title = ?, tags = ?, content_id = ?, updated_at = ?,
				version = (SELECT COALESCE(MAX(v.version), 0) + 1 FROM deck_versions v WHERE v.deck_id = decks.id)
			WHERE id = ? RETURNING `+deckColumns,
			v.Title, string(tagsJSON), v.ContentID, millis(v.PublishedAt), deckID))
		if errors.Is(err, sql.ErrNoRows) {
			return decks.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO deck_versions
			(deck_id, version, content_id, title, tags, published_by, published_at, restored_from) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			stored.ID, stored.Version, stored.ContentID, stored.Title, string(tagsJSON), v.PublishedBy, millis(v.PublishedAt), restored); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM deck_search WHERE deck_id = ?`, stored.ID); err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO deck_search (deck_id, title, body, tags) VALUES (?, ?, ?, ?)`,
			stored.ID, stored.Title, body, strings.Join(stored.Tags, " "))
		return err
	})
	if err != nil {
		return decks.Deck{}, err
	}
	return stored, nil
}

// GetDeckByName implements decks.Repository.
func (s *Store) GetDeckByName(ctx context.Context, ownerID int64, name string) (decks.Deck, error) {
	return s.getDeck(ctx, `owner_id = ? AND name = ?`, ownerID, name)
}

// ListVisibleDecks implements decks.Repository.
func (s *Store) ListVisibleDecks(ctx context.Context, viewer decks.Viewer) ([]decks.Deck, error) {
	visible, args := visibleTo("d", viewer)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+deckColumnsOf+` FROM decks d WHERE `+visible+` ORDER BY d.updated_at DESC, d.id`, args...)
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

// SearchDecks implements decks.Repository. Each term must occur in the
// title, the body or the tags; LIKE lets the trigram index narrow the rows
// (SQLite plans the ORs of one term as one index scan per column; it cannot
// use the index when the pattern needs an ESCAPE), and instr on the lower-cased
// column then matches the term literally, so % and _ are plain characters.
// SQLite's lower() and LIKE fold ASCII letters only. Without terms the
// index is not read, so decks without a search row are listed too.
func (s *Store) SearchDecks(ctx context.Context, viewer decks.Viewer, terms []string, tag string) ([]decks.SearchHit, error) {
	query, args := searchQuery(viewer, terms, tag)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []decks.SearchHit{}
	for rows.Next() {
		var h decks.SearchHit
		if h.Deck, err = scanDeck(rows, &h.Body); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// searchQuery builds the SELECT of SearchDecks and its arguments.
func searchQuery(viewer decks.Viewer, terms []string, tag string) (string, []any) {
	visible, args := visibleTo("d", viewer)
	from, body := `decks d`, `''`
	where := []string{visible}
	var titleMatch []string
	var titleArgs []any
	if len(terms) > 0 {
		// CROSS JOIN keeps deck_search the outer loop: decks is looked up
		// by its primary key, while deck_search has no index on deck_id.
		from, body = `deck_search s CROSS JOIN decks d ON d.id = s.deck_id`, `s.body`
		match := func(col string) string {
			return `(` + col + ` LIKE ? AND instr(lower(` + col + `), ?) > 0)`
		}
		for _, t := range terms {
			like, folded := "%"+t+"%", decks.FoldASCII(t)
			where = append(where, `(`+match("s.title")+` OR `+match("s.body")+` OR `+match("s.tags")+`)`)
			args = append(args, like, folded, like, folded, like, folded)
			titleMatch = append(titleMatch, match("s.title"))
			titleArgs = append(titleArgs, like, folded)
		}
	}
	if tag != "" {
		where = append(where, `EXISTS (SELECT 1 FROM json_each(d.tags) WHERE value = ?)`)
		args = append(args, tag)
	}
	order := `d.updated_at DESC, d.id`
	if len(titleMatch) > 0 {
		order = `(` + strings.Join(titleMatch, ` OR `) + `) DESC, ` + order
		args = append(args, titleArgs...)
	}
	return `SELECT ` + deckColumnsOf + `, ` + body + ` FROM ` + from +
		` WHERE ` + strings.Join(where, ` AND `) + ` ORDER BY ` + order, args
}

// UnindexedDecks implements decks.Repository.
func (s *Store) UnindexedDecks(ctx context.Context) ([]decks.Deck, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deckColumnsOf+` FROM decks d
		WHERE d.id NOT IN (SELECT deck_id FROM deck_search) ORDER BY d.id`)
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

// IndexDeck implements decks.Repository. The check of the content ID and
// the writes run in one transaction.
func (s *Store) IndexDeck(ctx context.Context, id, contentID string, tags []string, body string) error {
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		var title string
		err := tx.db.QueryRowContext(ctx,
			`UPDATE decks SET tags = ? WHERE id = ? AND content_id = ? RETURNING title`,
			string(tagsJSON), id, contentID).Scan(&title)
		if errors.Is(err, sql.ErrNoRows) {
			return decks.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE deck_versions SET tags = ? WHERE deck_id = ? AND content_id = ?`,
			string(tagsJSON), id, contentID); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM deck_search WHERE deck_id = ?`, id); err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO deck_search (deck_id, title, body, tags) VALUES (?, ?, ?, ?)`,
			id, title, body, strings.Join(tags, " "))
		return err
	})
}

// ContentIDs implements decks.Repository. A deck's current content is
// always one of its versions'.
func (s *Store) ContentIDs(ctx context.Context) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT deck_id, content_id FROM deck_versions ORDER BY deck_id, version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string][]string{}
	for rows.Next() {
		var id, content string
		if err := rows.Scan(&id, &content); err != nil {
			return nil, err
		}
		ids[id] = append(ids[id], content)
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
