//go:build integration

package integration

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/riita10069/slidev-spot/internal/config"
)

// dbVar selects where every product the tests start keeps its data:
// sqliteDB (the default), the SQLite file in DATA_DIR, or postgresDB, a
// fresh database on the PostgreSQL server of TEST_DATABASE_URL. make
// test-integration runs the package once per combination with filesVar.
const (
	dbVar      = "INTEGRATION_DB"
	sqliteDB   = "sqlite"
	postgresDB = "postgres"
)

// dbBackend is the backend dbVar names.
func dbBackend(t *testing.T) string {
	t.Helper()
	switch b := os.Getenv(dbVar); b {
	case "", sqliteDB:
		return sqliteDB
	case postgresDB:
		return postgresDB
	default:
		t.Fatalf("%s=%q; want %s or %s", dbVar, b, sqliteDB, postgresDB)
		return ""
	}
}

// databases maps the DATA_DIR of every product on postgresDB to its
// DATABASE_URL, which productEnv passes to the product and to its token
// command.
var databases sync.Map

// newDatabase gives the product that will run on dataDir its database. On
// postgresDB that is a fresh database spot_it_<random> on the server of
// TEST_DATABASE_URL, as its user, dropped when the test ends; start the
// product after this call, so it has stopped before the database goes.
// On sqliteDB the product makes its file in DATA_DIR itself.
func newDatabase(t *testing.T, dataDir string) {
	t.Helper()
	if dbBackend(t) == sqliteDB {
		return
	}
	admin := os.Getenv("TEST_DATABASE_URL")
	u, err := url.Parse(admin)
	if admin == "" || err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatalf("%s=%s needs TEST_DATABASE_URL, a postgres:// URL", dbVar, postgresDB)
	}
	db, err := sql.Open("pgx", admin)
	if err != nil {
		t.Fatal(err)
	}
	name := "spot_it_" + randomHex(6)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		db.Close()
		t.Fatalf("CREATE DATABASE %s: %v", name, err)
	}
	t.Cleanup(func() {
		defer db.Close()
		databases.Delete(dataDir)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := db.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("DROP DATABASE %s: %v", name, err)
		}
	})
	u.Path, u.RawPath = "/"+name, ""
	databases.Store(dataDir, u.String())
}

// databaseURL is the DATABASE_URL of the product on dataDir, or "" for the
// SQLite file in dataDir.
func databaseURL(dataDir string) string {
	v, _ := databases.Load(dataDir)
	s, _ := v.(string)
	return s
}

// productDB is the database of a running product, opened by the test to
// change what no setting can, such as an expiry.
type productDB struct {
	db       *sql.DB
	postgres bool
}

// openProductDB opens the database of the product on dataDir, on either
// backend, until the test ends.
func openProductDB(t *testing.T, dataDir string) *productDB {
	t.Helper()
	d := &productDB{}
	var err error
	if u := databaseURL(dataDir); u != "" {
		d.db, err = sql.Open("pgx", u)
		d.postgres = true
	} else {
		d.db, err = sql.Open("sqlite", "file:"+filepath.Join(dataDir, "slidev-spot.db")+"?_pragma=busy_timeout(5000)")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.db.Close() })
	return d
}

// Exec runs query, written with ? placeholders, with args.
func (d *productDB) Exec(query string, args ...any) (sql.Result, error) {
	return d.db.Exec(d.rebind(query), args...)
}

// Query runs query, written with ? placeholders, with args.
func (d *productDB) Query(query string, args ...any) (*sql.Rows, error) {
	return d.db.Query(d.rebind(query), args...)
}

// rebind numbers the ? placeholders of query as $1, $2, ... for pgx. The
// tests' queries have no ? inside a string literal.
func (d *productDB) rebind(query string) string {
	if !d.postgres {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// redactedURL is a PostgreSQL URL as the product logs it, with the password
// hidden; testName is a database or bucket the tests name.
var (
	redactedURL = regexp.MustCompile(`postgres(?:ql)?://[^\s"@/:]*:xxxxx@[^\s"]*`)
	testName    = regexp.MustCompile(`spot[_-]it[_-][0-9a-z_-]+`)
)

// checkNoDatabasePassword fails t when out, the output of the product on
// dataDir, has the password of TEST_DATABASE_URL, which every database
// the tests make uses. A weak test password can equal the user or be part
// of a word the product logs anyway (the rig's is "spot", its user name and
// part of slidev-spot), so those words are left out of the check: DATA_DIR,
// the URL with its password hidden, the databases and buckets the tests
// name, the user
// as the driver names it (user=<user>), the product's name and
// database=postgres. A password anywhere else, as in an unredacted URL or
// password=<password>, fails.
func checkNoDatabasePassword(t *testing.T, out, dataDir string) {
	t.Helper()
	db := config.DB{URL: os.Getenv("TEST_DATABASE_URL")}
	secrets := db.Secrets()
	if len(secrets) == 0 {
		return
	}
	out = strings.ReplaceAll(out, dataDir, "<DATA_DIR>")
	out = redactedURL.ReplaceAllString(out, "<DATABASE_URL>")
	out = testName.ReplaceAllString(out, "<test name>")
	if u, err := url.Parse(db.URL); err == nil && u.User.Username() != "" {
		out = strings.ReplaceAll(out, "user="+u.User.Username(), "user=<user>")
	}
	out = strings.ReplaceAll(out, "slidev-spot", "<name>")
	out = strings.ReplaceAll(out, "database=postgres", "database=<postgres>")
	for _, s := range secrets {
		if strings.Contains(out, s) {
			t.Errorf("the product's output has the password of TEST_DATABASE_URL, shown as <secret>:\n%s", hideSecrets(out))
			return
		}
	}
}

// databaseSecret is the password of the made-up DATABASE_URL the refusal
// test gives the product.
const databaseSecret = "integration-db-password"

// When the database cannot be reached, or does not exist, the product
// refuses to start in one line that says so, without the password.
func TestStartWithUnreachableDatabase(t *testing.T) {
	t.Run("unreachable server", func(t *testing.T) {
		// Nothing listens on a port freePort just closed.
		port := strconv.Itoa(freePort(t))
		line := refusedStart(t, "DATABASE_URL=postgres://integration:"+databaseSecret+"@127.0.0.1:"+port+"/spot_it_unreachable?sslmode=disable&password="+databaseSecret)
		if want := "cannot reach PostgreSQL at postgres://integration:xxxxx@127.0.0.1:" + port + "/spot_it_unreachable:"; !strings.Contains(line, want) {
			t.Errorf("output = %q, want it to say %q", line, want)
		}
		if strings.Contains(line, databaseSecret) {
			t.Errorf("the output has the password: %q", line)
		}
	})

	// A database that does not exist needs a server that answers: the one
	// of TEST_DATABASE_URL, which make test-integration passes whenever it
	// runs on PostgreSQL.
	if admin := os.Getenv("TEST_DATABASE_URL"); admin != "" {
		t.Run("missing database", func(t *testing.T) {
			u, err := url.Parse(admin)
			if err != nil {
				t.Fatal(err)
			}
			name := "spot_it_missing_" + randomHex(6)
			u.Path, u.RawPath = "/"+name, ""
			line := refusedStart(t, "DATABASE_URL="+u.String())
			want := "cannot reach PostgreSQL at " + config.DB{URL: u.String()}.Redacted() + ":"
			if !strings.Contains(line, want) || !strings.Contains(line, name) {
				t.Errorf("output = %q, want it to say %q", line, want)
			}
		})
	}
}
