//go:build integration

package postgres

import (
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
)

// plan returns the text plan of the query with sequential scans turned
// off, so an index that can serve it shows up even on an empty table.
func plan(t *testing.T, s *Store, query string, args []any) string {
	t.Helper()
	ctx := t.Context()
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(ctx, `EXPLAIN `+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

// The terms, Japanese ones too, can be looked up in the trigram indexes on
// the folded columns; a search without terms does not read deck_search.
func TestSearchDecksUsesIndex(t *testing.T) {
	s, _ := openTest(t)
	query, args := searchQuery(decks.Viewer{UserID: 1}, []string{"Cache", "導入事例"}, "sales")
	got := plan(t, s, query, args)
	for _, index := range []string{"deck_search_title", "deck_search_body", "deck_search_tags"} {
		if !strings.Contains(got, "Index Scan on "+index) {
			t.Errorf("query plan does not use %s:\n%s", index, got)
		}
	}
	if strings.Contains(got, "Seq Scan on deck_search") {
		t.Errorf("query plan scans deck_search:\n%s", got)
	}

	query, args = searchQuery(decks.Viewer{UserID: 1}, nil, "sales")
	if got := plan(t, s, query, args); strings.Contains(got, "deck_search") {
		t.Errorf("a search without terms reads deck_search:\n%s", got)
	}
}
