package sqlite

import (
	"reflect"
	"testing"

	"github.com/riita10069/slidev-spot/internal/usage"
)

var _ usage.Repository = (*Store)(nil)

// operation_counts keeps a count per week, kind and entry point and nothing
// else: no user, deck, title, query or IP (SC-004).
func TestOperationCountsColumns(t *testing.T) {
	s, ctx := openTest(t)
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM pragma_table_info('operation_counts') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"week", "kind", "entry", "count"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("operation_counts columns = %v, want exactly %v", got, want)
	}
}
