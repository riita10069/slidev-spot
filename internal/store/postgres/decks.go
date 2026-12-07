package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

const deckColumns = `id, owner_id, name, title, tags, content_id, created_at, updated_at, visibility, version`

// deckColumnsOf is deckColumns qualified by the table alias d.
const deckColumnsOf = `d.id, d.owner_id, d.name, d.title, d.tags, d.content_id, d.created_at, d.updated_at, d.visibility, d.version`

// params collects the arguments of a query built in pieces and names each
// by its number.
type params []any

// add appends v and returns its placeholder.
func (p *params) add(v any) string {
	*p = append(*p, v)
	return "$" + strconv.Itoa(len(*p))
}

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

// tagsJSON is the JSON array of tags, [] for nil.
func tagsJSON(tags []string) (string, error) {
	if tags == nil {
		tags = []string{}
	}
	b, err := json.Marshal(tags)
	return string(b), err
}

// visibleTo returns the SQL predicate, on the decks row of the alias, that
// holds for the decks the viewer may see, adding its arguments to p: the
// SQL form of decks.Deck.VisibleTo for a signed-in viewer. A signed-out
// viewer matches nothing. Memberships are read by the query itself, so a
// user who left a group stops seeing its decks on the next request. Every
// query that lists or searches decks puts it in its WHERE, so no row of a
// deck the viewer may not see is ever read.
func visibleTo(alias string, viewer decks.Viewer, p *params) string {
	if viewer.UserID <= 0 {
		return `false`
	}
	user := p.add(viewer.UserID)
	return `(` + alias + `.owner_id = ` + user + ` OR ` + alias + `.visibility IN ('public', 'signed_in') OR (` +
		alias + `.visibility = 'groups' AND EXISTS (SELECT 1 FROM deck_groups dg
			JOIN group_members gm ON gm.group_id = dg.group_id
			WHERE dg.deck_id = ` + alias + `.id AND gm.user_id = ` + user + `)))`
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
		d.GroupIDs, err = s.ids(ctx, `SELECT group_id FROM deck_groups WHERE deck_id = $1 ORDER BY group_id`, d.ID)
	}
	return d, err
}

// ids returns the one integer column of the query's rows, never nil.
func (s *Store) ids(ctx context.Context, query string, args ...any) ([]int64, error) {
	ids := []int64{}
	err := s.each(ctx, query, args, func(rows *sql.Rows) error {
		var id int64
		err := rows.Scan(&id)
		ids = append(ids, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// decks returns the decks of the query, which selects deckColumnsOf; never
// nil.
func (s *Store) decks(ctx context.Context, query string, args ...any) ([]decks.Deck, error) {
	list := []decks.Deck{}
	err := s.each(ctx, query, args, func(rows *sql.Rows) error {
		d, err := scanDeck(rows)
		list = append(list, d)
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// UserGroupIDs implements decks.Repository.
func (s *Store) UserGroupIDs(ctx context.Context, userID int64) ([]int64, error) {
	return s.ids(ctx, `SELECT group_id FROM group_members WHERE user_id = $1 ORDER BY group_id`, userID)
}

// SetVisibility implements decks.Repository. The update of the level and
// the replacement of the groups run in one transaction.
func (s *Store) SetVisibility(ctx context.Context, deckID string, v decks.Visibility, groupIDs []int64) error {
	return s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		if err := tx.execOne(ctx, `UPDATE decks SET visibility = $1 WHERE id = $2`, string(v), deckID); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM deck_groups WHERE deck_id = $1`, deckID); err != nil {
			return err
		}
		for _, g := range groupIDs {
			_, err := tx.db.ExecContext(ctx,
				`INSERT INTO deck_groups (deck_id, group_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, deckID, g)
			if errorCode(err) == foreignKeyViolation {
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
		JOIN groups g ON g.id = dg.group_id WHERE dg.deck_id = $1 ORDER BY g.name, g.id`, deckID)
}

// UserGroups implements decks.Repository.
func (s *Store) UserGroups(ctx context.Context, userID int64) ([]identity.Group, error) {
	return s.groups(ctx, `SELECT g.id, g.name, g.source FROM group_members m
		JOIN groups g ON g.id = m.group_id WHERE m.user_id = $1 ORDER BY g.name, g.id`, userID)
}

// groups runs query, which selects id, name and source, with arg; never nil.
func (s *Store) groups(ctx context.Context, query string, arg any) ([]identity.Group, error) {
	groups := []identity.Group{}
	err := s.each(ctx, query, []any{arg}, func(rows *sql.Rows) error {
		var g identity.Group
		err := rows.Scan(&g.ID, &g.Name, &g.Source)
		groups = append(groups, g)
		return err
	})
	if err != nil {
		return nil, err
	}
	return groups, nil
}

// nextVersion is the number of the deck row's next version, for an UPDATE
// of decks.
const nextVersion = `(SELECT COALESCE(MAX(v.version), 0) + 1 FROM deck_versions v WHERE v.deck_id = decks.id)`

// index replaces the deck's search row with its title, body and tags.
func (s *Store) index(ctx context.Context, id, title, body string, tags []string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO deck_search (deck_id, title, body, tags) VALUES ($1, $2, $3, $4)
		ON CONFLICT (deck_id) DO UPDATE SET title = excluded.title, body = excluded.body, tags = excluded.tags`,
		id, title, body, strings.Join(tags, " "))
	return err
}

// UpsertDeck implements decks.Repository. The write of the row, the new
// version and the replacement of the deck's search row run in one
// transaction.
func (s *Store) UpsertDeck(ctx context.Context, d decks.Deck, body string) (stored decks.Deck, err error) {
	tags, err := tagsJSON(d.Tags)
	if err != nil {
		return decks.Deck{}, err
	}
	err = s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		stored, err = scanDeck(tx.db.QueryRowContext(ctx,
			`INSERT INTO decks (`+deckColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'private', 1)
			ON CONFLICT (owner_id, name) DO UPDATE SET
				title = excluded.title, tags = excluded.tags, content_id = excluded.content_id,
				updated_at = excluded.updated_at, version = `+nextVersion+`
			RETURNING `+deckColumns,
			d.ID, d.OwnerID, d.Name, d.Title, tags, d.ContentID, millis(d.CreatedAt), millis(d.UpdatedAt)))
		if errorCode(err) == foreignKeyViolation {
			return decks.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO deck_versions
			(deck_id, version, content_id, title, tags, published_by, published_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			stored.ID, stored.Version, stored.ContentID, stored.Title, tags, d.OwnerID, millis(d.UpdatedAt)); err != nil {
			return err
		}
		return tx.index(ctx, stored.ID, stored.Title, body, stored.Tags)
	})
	if err != nil {
		return decks.Deck{}, err
	}
	return stored, nil
}

// GetDeck implements decks.Repository.
func (s *Store) GetDeck(ctx context.Context, id string) (decks.Deck, error) {
	return s.getDeck(ctx, `id = $1`, id)
}

const versionColumns = `v.deck_id, v.version, v.content_id, v.title, v.tags, v.published_by, u.username,
	v.published_at, COALESCE(v.restored_from, 0)`

// versionsQuery selects the versionColumns of the deck's versions; a
// caller may append more conditions and an ORDER BY.
const versionsQuery = `SELECT ` + versionColumns + ` FROM deck_versions v
	JOIN users u ON u.id = v.published_by WHERE v.deck_id = $1`

// DeleteDeck implements decks.Repository. The foreign keys remove the
// deck's versions with their views, its share links and its groups; deck_search has its own cascade.
func (s *Store) DeleteDeck(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM decks WHERE id = $1`, id)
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
	list := []decks.Version{}
	err := s.each(ctx, versionsQuery+` ORDER BY v.version DESC`, []any{deckID}, func(rows *sql.Rows) error {
		v, err := scanVersion(rows)
		list = append(list, v)
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// GetVersion implements decks.Repository.
func (s *Store) GetVersion(ctx context.Context, deckID string, n int) (decks.Version, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx, versionsQuery+` AND v.version = $2`, deckID, n))
	if errors.Is(err, sql.ErrNoRows) {
		return decks.Version{}, decks.ErrNotFound
	}
	return v, err
}

// AddVersion implements decks.Repository. The update of the deck, the new
// version and the replacement of the deck's search row run in one
// transaction.
func (s *Store) AddVersion(ctx context.Context, deckID string, v decks.Version, body string) (stored decks.Deck, err error) {
	tags, err := tagsJSON(v.Tags)
	if err != nil {
		return decks.Deck{}, err
	}
	restored := sql.NullInt64{Int64: int64(v.RestoredFrom), Valid: v.RestoredFrom > 0}
	err = s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		stored, err = scanDeck(tx.db.QueryRowContext(ctx, `UPDATE decks SET
				title = $1, tags = $2, content_id = $3, updated_at = $4, version = `+nextVersion+`
			WHERE id = $5 RETURNING `+deckColumns,
			v.Title, tags, v.ContentID, millis(v.PublishedAt), deckID))
		if errors.Is(err, sql.ErrNoRows) {
			return decks.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO deck_versions
			(deck_id, version, content_id, title, tags, published_by, published_at, restored_from) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			stored.ID, stored.Version, stored.ContentID, stored.Title, tags, v.PublishedBy, millis(v.PublishedAt), restored); err != nil {
			return err
		}
		return tx.index(ctx, stored.ID, stored.Title, body, stored.Tags)
	})
	if err != nil {
		return decks.Deck{}, err
	}
	return stored, nil
}

// GetDeckByName implements decks.Repository.
func (s *Store) GetDeckByName(ctx context.Context, ownerID int64, name string) (decks.Deck, error) {
	return s.getDeck(ctx, `owner_id = $1 AND name = $2`, ownerID, name)
}

// ListVisibleDecks implements decks.Repository.
func (s *Store) ListVisibleDecks(ctx context.Context, viewer decks.Viewer) ([]decks.Deck, error) {
	var p params
	visible := visibleTo("d", viewer, &p)
	return s.decks(ctx, `SELECT `+deckColumnsOf+` FROM decks d WHERE `+visible+` ORDER BY d.updated_at DESC, d.id`, p...)
}

// foldedColumn is the SQL expression of the column with its ASCII letters
// in lower case and every other character as it is, as SQLite's lower()
// and decks.FoldASCII fold. The trigram indexes of deck_search are on
// these expressions, so they must stay exactly as the migration has them.
func foldedColumn(col string) string {
	return `translate(` + col + `, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz')`
}

// likeEscaper makes a term a LIKE pattern that matches only itself, with
// the default escape character, the backslash.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// SearchDecks implements decks.Repository. Each term must occur in the
// title, the body or the tags with ASCII case ignored: strpos on the
// folded column matches the folded term literally, so % and _ are plain
// characters and non-ASCII letters are not folded, as with SQLite's
// lower() and instr(). The LIKE of the same folded, escaped term next to
// it lets the trigram index on the folded column narrow the rows. Without
// terms deck_search is not read, so decks without a search row are listed
// too.
func (s *Store) SearchDecks(ctx context.Context, viewer decks.Viewer, terms []string, tag string) ([]decks.SearchHit, error) {
	query, args := searchQuery(viewer, terms, tag)
	hits := []decks.SearchHit{}
	err := s.each(ctx, query, args, func(rows *sql.Rows) error {
		var h decks.SearchHit
		var err error
		h.Deck, err = scanDeck(rows, &h.Body)
		hits = append(hits, h)
		return err
	})
	if err != nil {
		return nil, err
	}
	return hits, nil
}

// searchQuery builds the SELECT of SearchDecks and its arguments.
func searchQuery(viewer decks.Viewer, terms []string, tag string) (string, []any) {
	var p params
	from, body := `decks d`, `''`
	where := []string{visibleTo("d", viewer, &p)}
	var titleMatch []string
	if len(terms) > 0 {
		from, body = `deck_search s JOIN decks d ON d.id = s.deck_id`, `s.body`
		for _, t := range terms {
			folded := decks.FoldASCII(t)
			like, term := p.add("%"+likeEscaper.Replace(folded)+"%"), p.add(folded)
			match := func(col string) string {
				f := foldedColumn(col)
				return `(` + f + ` LIKE ` + like + ` AND strpos(` + f + `, ` + term + `) > 0)`
			}
			where = append(where, `(`+match("s.title")+` OR `+match("s.body")+` OR `+match("s.tags")+`)`)
			titleMatch = append(titleMatch, match("s.title"))
		}
	}
	if tag != "" {
		where = append(where, `d.tags @> jsonb_build_array(`+p.add(tag)+`::text)`)
	}
	order := `d.updated_at DESC, d.id`
	if len(titleMatch) > 0 {
		order = `(` + strings.Join(titleMatch, ` OR `) + `) DESC, ` + order
	}
	return `SELECT ` + deckColumnsOf + `, ` + body + ` FROM ` + from +
		` WHERE ` + strings.Join(where, ` AND `) + ` ORDER BY ` + order, p
}

// UnindexedDecks implements decks.Repository.
func (s *Store) UnindexedDecks(ctx context.Context) ([]decks.Deck, error) {
	return s.decks(ctx, `SELECT `+deckColumnsOf+` FROM decks d
		WHERE NOT EXISTS (SELECT 1 FROM deck_search s WHERE s.deck_id = d.id) ORDER BY d.id`)
}

// IndexDeck implements decks.Repository. The check of the content ID and
// the writes run in one transaction.
func (s *Store) IndexDeck(ctx context.Context, id, contentID string, tags []string, body string) error {
	if tags == nil {
		tags = []string{}
	}
	list, err := tagsJSON(tags)
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		var title string
		err := tx.db.QueryRowContext(ctx,
			`UPDATE decks SET tags = $1 WHERE id = $2 AND content_id = $3 RETURNING title`,
			list, id, contentID).Scan(&title)
		if errors.Is(err, sql.ErrNoRows) {
			return decks.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE deck_versions SET tags = $1 WHERE deck_id = $2 AND content_id = $3`,
			list, id, contentID); err != nil {
			return err
		}
		return tx.index(ctx, id, title, body, tags)
	})
}

// ContentIDs implements decks.Repository. A deck's current content is
// always one of its versions'.
func (s *Store) ContentIDs(ctx context.Context) (map[string][]string, error) {
	ids := map[string][]string{}
	err := s.each(ctx, `SELECT deck_id, content_id FROM deck_versions ORDER BY deck_id, version`, nil,
		func(rows *sql.Rows) error {
			var id, content string
			err := rows.Scan(&id, &content)
			ids[id] = append(ids[id], content)
			return err
		})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// GetOrCreateSecret implements decks.Repository.
func (s *Store) GetOrCreateSecret(ctx context.Context, name string, fresh []byte) ([]byte, error) {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO secrets (name, value) VALUES ($1, $2) ON CONFLICT (name) DO NOTHING`, name, fresh); err != nil {
		return nil, err
	}
	var value []byte
	err := s.db.QueryRowContext(ctx, `SELECT value FROM secrets WHERE name = $1`, name).Scan(&value)
	return value, err
}
