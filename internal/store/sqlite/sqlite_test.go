package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenCreatesNestedDirAndFile(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "a", "b", "data")

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, FileName)); err != nil || fi.IsDir() {
		t.Fatalf("database file not created: %v", err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}

	pragmas := map[string]string{
		"journal_mode": "wal",
		"foreign_keys": "1",
		"busy_timeout": "5000",
	}
	for name, want := range pragmas {
		var got string
		if err := s.db.QueryRowContext(ctx, "PRAGMA "+name).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", name, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %q, want %q", name, got, want)
		}
	}

	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&n); err != nil {
		t.Fatalf("schema_migrations missing: %v", err)
	}
	if n != len(migrations) {
		t.Errorf("schema_migrations has %d rows, want %d", n, len(migrations))
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen error = %v", err)
	}
	if err := s2.Ping(ctx); err != nil {
		t.Fatalf("Ping() after reopen error = %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("Close() after reopen error = %v", err)
	}
}

func TestMigrateAppliesInOrderOnce(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	// Open applied the real migrations; these come after them.
	base := len(migrations)
	list := append(slices.Clone(migrations),
		`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`,
		`INSERT INTO t (v) VALUES ('one')`,
	)
	if err := s.migrate(ctx, list); err != nil {
		t.Fatalf("migrate() error = %v", err)
	}
	// Running again must not re-apply the INSERT.
	if err := s.migrate(ctx, list); err != nil {
		t.Fatalf("second migrate() error = %v", err)
	}
	var rows int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM t").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("table t has %d rows, want 1", rows)
	}
	var version int
	if err := s.db.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != base+2 {
		t.Errorf("schema version = %d, want %d", version, base+2)
	}

	// Migration base+3 commits; base+4 fails after its first statement ran,
	// so its table is rolled back and the version stays at base+3.
	bad := append(slices.Clone(list),
		`CREATE TABLE u (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE w (id INTEGER); NOT SQL`)
	if err := s.migrate(ctx, bad); err == nil {
		t.Fatal("migrate() with invalid SQL succeeded")
	}
	if err := s.db.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != base+3 {
		t.Errorf("schema version after failure = %d, want %d", version, base+3)
	}
	for table, want := range map[string]int{"u": 1, "w": 0} {
		var n int
		if err := s.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("table %s exists %d times, want %d", table, n, want)
		}
	}

	// A database newer than the binary is refused.
	if err := s.migrate(ctx, list[:base+1]); err == nil {
		t.Fatal("migrate() with a shorter list succeeded")
	}
}

// The data dir cannot be created below a regular file. Unlike a chmod'ed
// directory, this holds for root too.
func TestOpenUnwritableDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), filepath.Join(file, "data")); err == nil {
		s.Close()
		t.Fatal("Open() below a regular file succeeded")
	}
}

func TestOpenEscapesPath(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "a#b?c%d e")
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("database file not at the expected path: %v", err)
	}
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
}

func TestOpenRelativeDir(t *testing.T) {
	t.Chdir(t.TempDir())
	s, err := Open(context.Background(), "./data")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join("data", FileName)); err != nil {
		t.Fatalf("database file not created under ./data: %v", err)
	}
}
