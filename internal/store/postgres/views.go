package postgres

import (
	"context"
	"database/sql"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
)

// AddView implements decks.Repository.
func (s *Store) AddView(ctx context.Context, v decks.View) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO deck_views (deck_id, version, viewed_at, user_id) VALUES ($1, $2, $3, $4) RETURNING id`,
		v.DeckID, v.Version, millis(v.ViewedAt), sql.NullInt64{Int64: v.UserID, Valid: v.UserID > 0}).Scan(&id)
	if errorCode(err) == foreignKeyViolation {
		return 0, decks.ErrNotFound
	}
	return id, err
}

// viewsOf is the condition on the deck_views alias v of ViewStats' $1 (the
// deck), $2 (the version, 0 for any) and $3 (the excluded user, 0 for none;
// anonymous views are never excluded).
const viewsOf = ` v.deck_id = $1 AND ($2 = 0 OR v.version = $2) AND ($3 = 0 OR v.user_id IS NULL OR v.user_id <> $3)`

// ViewStats implements decks.Repository. A day is the UTC date of the
// whole seconds of viewed_at plus the offset, as SQLite's
// date(... / 1000, 'unixepoch') gives it.
func (s *Store) ViewStats(ctx context.Context, deckID string, f decks.ViewFilter, since time.Time, offset time.Duration) (decks.ViewCounts, error) {
	// The filter's zero values match every row.
	args := []any{deckID, f.Version, f.ExcludeUserID}
	c := decks.ViewCounts{Days: []decks.DayCount{}, Recent: []decks.RecentView{}}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deck_views v WHERE`+viewsOf, args...).Scan(&c.Total); err != nil {
		return decks.ViewCounts{}, err
	}
	err := s.each(ctx, `SELECT to_char(timestamp 'epoch' + ((v.viewed_at + $4) / 1000) * interval '1 second', 'YYYY-MM-DD') AS day,
		COUNT(*) FROM deck_views v WHERE`+viewsOf+` AND v.viewed_at >= $5 GROUP BY day ORDER BY day`,
		append(args, offset.Milliseconds(), millis(since)), func(rows *sql.Rows) error {
			var d decks.DayCount
			err := rows.Scan(&d.Day, &d.Count)
			c.Days = append(c.Days, d)
			return err
		})
	if err != nil {
		return decks.ViewCounts{}, err
	}
	err = s.each(ctx, `SELECT v.viewed_at, v.version, COALESCE(u.username, '')
		FROM deck_views v LEFT JOIN users u ON u.id = v.user_id
		WHERE`+viewsOf+` ORDER BY v.viewed_at DESC, v.id DESC LIMIT $4`,
		append(args, decks.StatsRecent), func(rows *sql.Rows) error {
			var (
				r  decks.RecentView
				at int64
			)
			err := rows.Scan(&at, &r.Version, &r.Username)
			r.ViewedAt = fromMillis(at)
			c.Recent = append(c.Recent, r)
			return err
		})
	if err != nil {
		return decks.ViewCounts{}, err
	}
	return c, nil
}

// each calls scan for every row of the query.
func (s *Store) each(ctx context.Context, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
