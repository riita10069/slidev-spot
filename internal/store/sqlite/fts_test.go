package sqlite

import (
	"database/sql"
	"testing"
)

// TestFTS5Trigram checks that the driver has FTS5 with the trigram
// tokenizer, which the deck index (migration 5) needs: LIKE on a column
// finds a substring of Japanese text and ignores ASCII case.
func TestFTS5Trigram(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE VIRTUAL TABLE t USING fts5(a, tokenize='trigram');
		INSERT INTO t (a) VALUES ('営業の導入事例'), ('Redis CACHE'), ('other')`); err != nil {
		t.Fatalf("fts5 trigram: %v", err)
	}
	for q, want := range map[string]int{"%導入%": 1, "%cache%": 1, "%導入事例%": 1, "%無い%": 0, "%he%": 2} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM t WHERE a LIKE ?`, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("LIKE %q: %d rows, want %d", q, n, want)
		}
	}
}
