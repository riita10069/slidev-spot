package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/riita10069/slidev-spot/internal/appserver"
	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decksorigin"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestServeAndShutdown(t *testing.T) {
	store, err := sqlite.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	var ready atomic.Bool
	appLn, decksLn := listen(t), listen(t)
	origins := []origin{
		{appLn, newServer(appserver.New(appserver.Options{UI: fstest.MapFS{}, Ready: &ready, Ping: store.Ping}))},
		{decksLn, newServer(decksorigin.New(decksorigin.Options{}))},
	}
	ready.Store(true)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, slog.New(slog.DiscardHandler), &ready, origins) }()

	app := "http://" + appLn.Addr().String()
	decks := "http://" + decksLn.Addr().String()
	if code, body := get(t, app+"/healthz"); code != 200 || body != "ok" {
		t.Fatalf("app /healthz = %d %q, want 200 ok", code, body)
	}
	if code, _ := get(t, decks+"/healthz"); code != 404 {
		t.Fatalf("decks /healthz = %d, want 404", code)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after cancel")
	}
	if ready.Load() {
		t.Error("ready still set after shutdown")
	}
	for _, addr := range []string{app, decks} {
		if _, err := http.Get(addr + "/healthz"); err == nil {
			t.Errorf("%s still accepts requests after shutdown", addr)
		}
	}
}

func TestServeStopsAllWhenOneFails(t *testing.T) {
	var ready atomic.Bool
	ready.Store(true)
	good, broken := listen(t), listen(t)
	broken.Close() // Serve on a closed listener fails at once.
	origins := []origin{
		{good, newServer(decksorigin.New(decksorigin.Options{}))},
		{broken, newServer(decksorigin.New(decksorigin.Options{}))},
	}

	done := make(chan error, 1)
	go func() { done <- serve(context.Background(), slog.New(slog.DiscardHandler), &ready, origins) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("serve() = nil, want the listener error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after a server failed")
	}
	if ready.Load() {
		t.Error("ready still set after a server failed")
	}
	if _, err := http.Get("http://" + good.Addr().String() + "/"); err == nil {
		t.Error("the healthy origin still accepts requests")
	}
}

// tokenFixture is a data directory with a local admin "admin", an SSO
// account also named "admin" and an SSO account "aiko@example.com", held
// open the way a running server holds it.
type tokenFixture struct {
	dir                  string
	users                *auth.Service
	admin, ssoAdmin, sso identity.User
}

func newTokenFixture(t *testing.T) tokenFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := sqlite.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	users, err := auth.New(store, identity.MinCost, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "token-test-admin-pw"}
	admin, _, err := users.Bootstrap(ctx, func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	sso := func(sub, name string) identity.User {
		in, err := users.SignInExternal(ctx, auth.ExternalIdentity{Issuer: "http://idp.test", Subject: sub, Username: name})
		if err != nil {
			t.Fatal(err)
		}
		return in.User
	}
	return tokenFixture{dir: dir, users: users, admin: admin, ssoAdmin: sso("u-admin", "admin"), sso: sso("u-aiko", "aiko@example.com")}
}

// run runs the token command with DATA_DIR set to the fixture's directory
// plus extra variables.
func (f tokenFixture) run(t *testing.T, extra map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	env := map[string]string{"DATA_DIR": f.dir}
	for k, v := range extra {
		env[k] = v
	}
	var out, errOut bytes.Buffer
	code = runToken(context.Background(), args, func(k string) string { return env[k] }, &out, &errOut)
	return code, out.String(), errOut.String()
}

// tokenFor checks a successful run and returns the user its token signs in as.
func (f tokenFixture) tokenFor(t *testing.T, code int, stdout, stderr string) identity.User {
	t.Helper()
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	raw, ok := strings.CutSuffix(stdout, "\n")
	if !ok || strings.Contains(raw, "\n") || !strings.HasPrefix(raw, identity.APITokenPrefix) {
		t.Fatalf("stdout %q, want one line with the token", stdout)
	}
	u, err := f.users.AuthenticateToken(context.Background(), raw)
	if err != nil {
		t.Fatalf("the token does not sign in: %v", err)
	}
	return u
}

// oneLine checks that a failed run wrote nothing on stdout and exactly one
// line, mentioning want, on stderr.
func oneLine(t *testing.T, code, wantCode int, stdout, stderr, want string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("exit %d, want %d (stderr %q)", code, wantCode, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout %q, want nothing", stdout)
	}
	if strings.Count(stderr, "\n") != 1 || !strings.HasSuffix(stderr, "\n") || !strings.HasPrefix(stderr, "slidev-spot token") {
		t.Errorf("stderr %q, want one slidev-spot token line", stderr)
	}
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr %q does not mention %q", stderr, want)
	}
}

func TestTokenCreate(t *testing.T) {
	f := newTokenFixture(t)
	// The other variables don't matter, even ones the server refuses.
	broken := map[string]string{"PORT": "nope", "OIDC_ISSUER": "http://idp.test"}
	code, out, errOut := f.run(t, broken, "create", "--user", "aiko@example.com", "--name", "formica-playbook")
	if u := f.tokenFor(t, code, out, errOut); u.ID != f.sso.ID {
		t.Errorf("token signs in as %q (%d), want the SSO account %d", u.Username, u.ID, f.sso.ID)
	}
	tokens, err := f.users.ListTokens(context.Background(), f.sso)
	if err != nil || len(tokens) != 1 || tokens[0].Name != "formica-playbook" {
		t.Errorf("tokens = %+v, %v; want one named formica-playbook", tokens, err)
	}
	// -h is not an error.
	if code, out, errOut := f.run(t, nil, "create", "-h"); code != 0 || !strings.HasPrefix(out, "usage:") || errOut != "" {
		t.Errorf("-h = %d %q %q", code, out, errOut)
	}
}

func TestTokenCreateAmbiguous(t *testing.T) {
	f := newTokenFixture(t)
	code, out, errOut := f.run(t, nil, "create", "--user", "admin", "--name", "cli")
	oneLine(t, code, 1, out, errOut, "--local or --sso")
	code, out, errOut = f.run(t, nil, "create", "--user", "admin", "--name", "cli", "--local")
	if u := f.tokenFor(t, code, out, errOut); u.ID != f.admin.ID {
		t.Errorf("--local token signs in as %d, want the local admin %d", u.ID, f.admin.ID)
	}
	code, out, errOut = f.run(t, nil, "create", "--sso", "--user", "admin", "--name", "cli")
	if u := f.tokenFor(t, code, out, errOut); u.ID != f.ssoAdmin.ID {
		t.Errorf("--sso token signs in as %d, want the SSO admin %d", u.ID, f.ssoAdmin.ID)
	}
}

func TestTokenCreateFailures(t *testing.T) {
	f := newTokenFixture(t)
	missing := filepath.Join(t.TempDir(), "nowhere")
	const dbPassword = "token-db-pw"
	for _, c := range []struct {
		name string
		env  map[string]string
		args []string
		code int
		want string
	}{
		{"unknown user", nil, []string{"create", "--user", "nobody", "--name", "cli"}, 1, "first sign-in"},
		{"local only", nil, []string{"create", "--user", "aiko@example.com", "--name", "cli", "--local"}, 1, `no local account is named "aiko@example.com"`},
		{"invalid name", nil, []string{"create", "--user", "admin", "--local", "--name", "  "}, 1, "--name must be"},
		{"long name", nil, []string{"create", "--user", "admin", "--local", "--name", strings.Repeat("x", 65)}, 1, "--name must be"},
		{"no database", map[string]string{"DATA_DIR": missing}, []string{"create", "--user", "admin", "--name", "cli"}, 1, "no database at"},
		{"bad DATABASE_URL", map[string]string{"DATABASE_URL": "mysql://u:" + dbPassword + "@127.0.0.1/x"}, []string{"create", "--user", "admin", "--name", "cli"}, 1, "DATABASE_URL must be a postgres:// or postgresql:// URL"},
		// With DATABASE_URL, DATA_DIR holds no database to look for.
		{"unreachable PostgreSQL", map[string]string{"DATABASE_URL": "postgres://u:" + dbPassword + "@127.0.0.1:1/x", "DATA_DIR": missing}, []string{"create", "--user", "admin", "--name", "cli"}, 1, "cannot reach PostgreSQL at postgres://u:xxxxx@127.0.0.1:1/x: "},
		{"no --user", nil, []string{"create", "--name", "cli"}, 2, "--user is required"},
		{"no --name", nil, []string{"create", "--user", "admin"}, 2, "--name is required"},
		{"no flags", nil, []string{"create"}, 2, "--user is required"},
		{"both sources", nil, []string{"create", "--user", "admin", "--name", "cli", "--local", "--sso"}, 2, "together"},
		{"extra argument", nil, []string{"create", "--user", "admin", "--name", "cli", "more"}, 2, `unexpected argument "more"`},
		{"unknown flag", nil, []string{"create", "--user", "admin", "--name", "cli", "--admin"}, 2, "not defined: -admin"},
		{"flag without value", nil, []string{"create", "--user"}, 2, "needs an argument"},
		{"unknown subcommand", nil, []string{"list"}, 2, `unknown subcommand "list"`},
		{"no subcommand", nil, nil, 2, "missing subcommand"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out, errOut := f.run(t, c.env, c.args...)
			oneLine(t, code, c.code, out, errOut, c.want)
			if strings.Contains(errOut, dbPassword) {
				t.Errorf("stderr %q has the database password", errOut)
			}
			if c.code == 2 && !strings.Contains(errOut, "usage:") {
				t.Errorf("usage error %q does not show the usage", errOut)
			}
		})
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("the missing DATA_DIR was created: %v", err)
	}
	for _, u := range []identity.User{f.admin, f.ssoAdmin, f.sso} {
		if tokens, err := f.users.ListTokens(context.Background(), u); err != nil || len(tokens) != 0 {
			t.Errorf("%s has tokens %+v, %v after failures only", u.Username, tokens, err)
		}
	}
}

// run refuses a DATABASE_URL it cannot use in one line without the
// password, before it writes anything to DATA_DIR.
func TestRunRefusesDatabase(t *testing.T) {
	const pw = "run-db-pw"
	for _, c := range []struct{ name, url, want string }{
		{"not postgres", "mysql://u:" + pw + "@127.0.0.1/x", "DATABASE_URL must be a postgres:// or postgresql:// URL"},
		{"unreachable", "postgres://u:" + pw + "@127.0.0.1:1/x", "cannot reach PostgreSQL at postgres://u:xxxxx@127.0.0.1:1/x: "},
		{"unreachable, password in the query", "postgres://u@127.0.0.1:1/x?password=" + pw, "cannot reach PostgreSQL at postgres://u@127.0.0.1:1/x: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, k := range []string{"PORT", "DECKS_PORT", "PUBLIC_URL", "DECKS_URL", "OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET",
				"S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_REGION"} {
				t.Setenv(k, "")
			}
			dataDir := filepath.Join(t.TempDir(), "data")
			t.Setenv("DATA_DIR", dataDir)
			t.Setenv("DATABASE_URL", c.url)
			var logged bytes.Buffer
			err := run(time.Now(), slog.New(slog.NewTextHandler(&logged, nil)))
			if err == nil {
				t.Fatal("run() = nil, want an error")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.want) || strings.Contains(msg, "\n") || strings.Contains(msg, pw) || strings.Contains(logged.String(), pw) {
				t.Errorf("run() = %q (logged %q), want one line with %q and no password", msg, logged.String(), c.want)
			}
			if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
				t.Errorf("DATA_DIR was written: %v", err)
			}
		})
	}
}

// Without DATABASE_URL the store is the SQLite file in DATA_DIR, as before.
func TestOpenStoreDefaultsToSQLite(t *testing.T) {
	dir := t.TempDir()
	s, err := openStore(context.Background(), config.DB{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, ok := s.(*sqlite.Store); !ok {
		t.Errorf("openStore() = %T, want *sqlite.Store", s)
	}
	if _, err := os.Stat(filepath.Join(dir, sqlite.FileName)); err != nil {
		t.Errorf("no %s in DATA_DIR: %v", sqlite.FileName, err)
	}
}
