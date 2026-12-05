package postgres

import (
	"context"
	"database/sql"

	"github.com/riita10069/slidev-spot/internal/usage"
)

// AddOperation implements usage.Repository.
func (s *Store) AddOperation(ctx context.Context, week, kind, entry string, n int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO operation_counts (week, kind, entry, count) VALUES ($1, $2, $3, $4)
		ON CONFLICT (week, kind, entry) DO UPDATE SET count = operation_counts.count + excluded.count`,
		week, kind, entry, n)
	return err
}

// OperationCounts implements usage.Repository.
func (s *Store) OperationCounts(ctx context.Context, fromWeek, toWeek string) ([]usage.Count, error) {
	counts := []usage.Count{}
	err := s.each(ctx, `SELECT week, kind, entry, count FROM operation_counts
		WHERE week >= $1 AND week <= $2 ORDER BY week, kind, entry`,
		[]any{fromWeek, toWeek}, func(rows *sql.Rows) error {
			var c usage.Count
			err := rows.Scan(&c.Week, &c.Kind, &c.Entry, &c.N)
			counts = append(counts, c)
			return err
		})
	if err != nil {
		return nil, err
	}
	return counts, nil
}
