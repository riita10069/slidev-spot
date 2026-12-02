package appserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

var ui = fstest.MapFS{
	"index.html":        {Data: []byte(`<!doctype html><html lang="en"><title>slidev-spot</title></html>`)},
	"assets/app.js":     {Data: []byte("console.log(1)")},
	"assets/style.css":  {Data: []byte("body{}")},
	".gitkeep":          {Data: nil},
	"assets/.hidden.js": {Data: []byte("x")},
}

func ready(v bool) *atomic.Bool {
	var b atomic.Bool
	b.Store(v)
	return &b
}

func pingOK(context.Context) error { return nil }

func do(t *testing.T, h http.Handler, method, target string) *http.Response {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec.Result()
}

func body(t *testing.T, res *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHealthz(t *testing.T) {
	tests := []struct {
		name   string
		ready  bool
		ping   func(context.Context) error
		status int
		body   string
	}{
		{"ready and store up", true, pingOK, http.StatusOK, "ok"},
		{"not ready", false, pingOK, http.StatusServiceUnavailable, ""},
		{"store down", true, func(context.Context) error { return errors.New("down") }, http.StatusServiceUnavailable, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := do(t, New(Options{UI: ui, Ready: ready(tt.ready), Ping: tt.ping}), http.MethodGet, "/healthz")
			if res.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.status)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
				t.Errorf("Content-Type = %q, want text/plain", ct)
			}
			if b := body(t, res); tt.body != "" && b != tt.body {
				t.Errorf("body = %q, want %q", b, tt.body)
			}
			if c := res.Header.Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("Set-Cookie = %v, want none", c)
			}
		})
	}
}

func TestHealthzFollowsReadyFlag(t *testing.T) {
	flag := ready(true)
	h := New(Options{UI: ui, Ready: flag, Ping: pingOK})
	if res := do(t, h, http.MethodGet, "/healthz"); res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	flag.Store(false)
	if res := do(t, h, http.MethodGet, "/healthz"); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status after clearing ready = %d, want 503", res.StatusCode)
	}
}

func TestStatic(t *testing.T) {
	const index = `<!doctype html><html lang="en"><title>slidev-spot</title></html>`
	tests := []struct {
		name, method, path string
		status             int
		body, ctype        string
	}{
		{"root serves index", "GET", "/", 200, index, "text/html"},
		{"index.html serves index", "GET", "/index.html", 200, index, "text/html"},
		{"asset", "GET", "/assets/app.js", 200, "console.log(1)", "text/javascript"},
		{"css asset", "GET", "/assets/style.css", 200, "body{}", "text/css"},
		{"HEAD asset", "HEAD", "/assets/app.js", 200, "", "text/javascript"},
		{"SPA route falls back", "GET", "/decks/abc", 200, index, "text/html"},
		{"directory falls back", "GET", "/assets/", 200, index, "text/html"},
		{"missing asset is 404", "GET", "/assets/missing.js", 404, "", "text/plain"},
		{"dotfile is 404", "GET", "/.gitkeep", 404, "", "text/plain"},
		{"nested dotfile is 404", "GET", "/assets/.hidden.js", 404, "", "text/plain"},
		{"POST is not allowed", "POST", "/", 405, "", "text/plain"},
	}
	f := newUIFixture(t, ui)
	token := f.signIn(adminName, adminPassword)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := f.sendWith(tt.method, tt.path, nil, token, nil)
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d", r.status, tt.status)
			}
			if tt.body != "" && r.body != tt.body {
				t.Errorf("body = %q, want %q", r.body, tt.body)
			}
			if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, tt.ctype) {
				t.Errorf("Content-Type = %q, want %s", ct, tt.ctype)
			}
			if c := r.header.Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("Set-Cookie = %v, want none", c)
			}
		})
	}
}

func TestPageGate(t *testing.T) {
	const index = `<!doctype html><html lang="en"><title>slidev-spot</title></html>`
	f := newUIFixture(t, ui)
	token := f.signIn(adminName, adminPassword)
	tests := []struct {
		name, method, path, token string
		status                    int
		location, body            string
	}{
		// Signed out, every page, missing or not, gets the same redirect,
		// which only names the page's own path to go on to after signing in.
		{"root", "GET", "/", "", 302, "/signin", ""},
		{"index.html", "GET", "/index.html", "", 302, "/signin", ""},
		{"SPA route", "GET", "/decks/abc", "", 302, "/signin?next=%2Fdecks%2Fabc", ""},
		{"missing SPA route", "GET", "/no/such/page", "", 302, "/signin?next=%2Fno%2Fsuch%2Fpage", ""},
		{"admin", "GET", "/admin", "", 302, "/signin?next=%2Fadmin", ""},
		{"query is not echoed", "GET", "/decks/abc?next=//evil.example", "", 302, "/signin?next=%2Fdecks%2Fabc", ""},
		{"missing asset", "GET", "/assets/missing.js", "", 302, "/signin", ""},
		{"dotfile", "GET", "/.gitkeep", "", 302, "/signin", ""},
		{"directory", "GET", "/assets/", "", 302, "/signin?next=%2Fassets", ""},
		{"HEAD page", "HEAD", "/decks/abc", "", 302, "/signin?next=%2Fdecks%2Fabc", ""},
		{"unknown token", "GET", "/", "not-a-session", 302, "/signin", ""},
		// The sign-in page and the UI's files are public.
		{"sign-in page", "GET", "/signin", "", 200, "", index},
		{"sign-in page with slash", "GET", "/signin/", "", 200, "", index},
		{"sign-in page in another case", "GET", "/SignIn", "", 200, "", index},
		{"asset", "GET", "/assets/app.js", "", 200, "", "console.log(1)"},
		// Signed in, the sign-in page sends you home.
		{"signed in sign-in page", "GET", "/signin", token, 302, "/", ""},
		{"signed in sign-in page in another case", "GET", "/SIGNIN", token, 302, "/", ""},
		{"signed in asset", "GET", "/assets/app.js", token, 200, "", "console.log(1)"},
		// Nothing is published under /.well-known: a 404 to everyone, so an
		// OAuth client does not take the sign-in page for metadata.
		{"well-known", "GET", "/.well-known/oauth-authorization-server", "", 404, "", ""},
		{"well-known root", "GET", "/.well-known", "", 404, "", ""},
		{"signed in well-known", "GET", "/.well-known/oauth-protected-resource", token, 404, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := f.sendWith(tt.method, tt.path, nil, tt.token, nil)
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d", r.status, tt.status)
			}
			if got := r.header.Get("Location"); got != tt.location {
				t.Errorf("Location = %q, want %q", got, tt.location)
			}
			if tt.location != "" {
				if cc := r.header.Get("Cache-Control"); cc != "no-store" {
					t.Errorf("Cache-Control = %q, want no-store", cc)
				}
				if strings.Contains(r.body, "abc") || strings.Contains(r.body, "next") {
					t.Errorf("redirect body echoes the path: %q", r.body)
				}
			}
			if tt.body != "" && r.body != tt.body {
				t.Errorf("body = %q, want %q", r.body, tt.body)
			}
			if c := r.header.Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("Set-Cookie = %v, want none", c)
			}
		})
	}
}

// The admin screen opens for admins only; anyone else signed in goes home.
func TestPageGateAdmin(t *testing.T) {
	const index = `<!doctype html><html lang="en"><title>slidev-spot</title></html>`
	f := newUIFixture(t, ui)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "aiko", "aiko-password", "user")
	user := f.signIn("aiko", "aiko-password")
	for _, p := range []string{"/admin", "/admin/", "/admin/users", "/Admin", "/ADMIN/groups"} {
		t.Run(p, func(t *testing.T) {
			r := f.sendWith("GET", p, nil, user, nil)
			if r.status != http.StatusFound || r.header.Get("Location") != "/" {
				t.Fatalf("user GET %s = %d %q, want 302 /", p, r.status, r.header.Get("Location"))
			}
			if cc := r.header.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
			r = f.sendWith("GET", p, nil, admin, nil)
			if r.status != http.StatusOK || r.body != index {
				t.Fatalf("admin GET %s = %d %q, want the index", p, r.status, r.body)
			}
		})
	}
	// Pages that only start with the same letters are not the admin's.
	if r := f.sendWith("GET", "/administrators", nil, user, nil); r.status != http.StatusOK {
		t.Errorf("user GET /administrators = %d, want 200", r.status)
	}
	// The admin API still refuses the user.
	if r := f.send("GET", "/api/admin/users", nil, user); r.status != http.StatusForbidden {
		t.Errorf("user GET /api/admin/users = %d, want 403", r.status)
	}
}

// After sign-out the same cookie gets the redirect again.
func TestPageGateAfterSignOut(t *testing.T) {
	f := newUIFixture(t, ui)
	token := f.signIn(adminName, adminPassword)
	if r := f.sendWith("GET", "/", nil, token, nil); r.status != http.StatusOK {
		t.Fatalf("signed in GET / = %d", r.status)
	}
	if r := f.send("DELETE", "/api/session", nil, token); r.status != http.StatusNoContent {
		t.Fatalf("sign out = %d %s", r.status, r.body)
	}
	if r := f.sendWith("GET", "/", nil, token, nil); r.status != http.StatusFound || r.header.Get("Location") != "/signin" {
		t.Fatalf("GET / after sign-out = %d %q, want 302 /signin", r.status, r.header.Get("Location"))
	}
}

// A store failure while checking the session is a 500, not a page or a
// redirect.
func TestPageGateStoreDown(t *testing.T) {
	f := newUIFixture(t, ui)
	token := f.signIn(adminName, adminPassword)
	f.store.Close()
	if r := f.sendWith("GET", "/", nil, token, nil); r.status != http.StatusInternalServerError {
		t.Fatalf("GET / with the store closed = %d, want 500", r.status)
	}
}

func TestStaticWithoutIndex(t *testing.T) {
	f := newUIFixture(t, fstest.MapFS{"assets/app.js": {Data: []byte("x")}})
	token := f.signIn(adminName, adminPassword)
	for _, p := range []string{"/", "/index.html", "/decks/abc", "/signin"} {
		tok := token
		if p == "/signin" {
			tok = ""
		}
		if r := f.sendWith(http.MethodGet, p, nil, tok, nil); r.status != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", p, r.status)
		}
	}
	if r := f.sendWith(http.MethodGet, "/assets/app.js", nil, "", nil); r.status != http.StatusOK {
		t.Errorf("asset status = %d, want 200", r.status)
	}
}

func TestEmptyUIStillServesHealthz(t *testing.T) {
	f := newUIFixture(t, fstest.MapFS{".gitkeep": {}})
	token := f.signIn(adminName, adminPassword)
	if r := f.sendWith(http.MethodGet, "/healthz", nil, "", nil); r.status != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", r.status)
	}
	if r := f.sendWith(http.MethodGet, "/", nil, token, nil); r.status != http.StatusNotFound {
		t.Fatalf("/ status = %d, want 404", r.status)
	}
}

func TestIndexLanguage(t *testing.T) {
	tests := []struct {
		name, path, accept, want string
		signedIn                 bool
	}{
		{"ja", "/", "ja", `<html lang="ja">`, true},
		{"ja-JP browser", "/", "ja-JP,ja;q=0.9,en;q=0.8", `<html lang="ja">`, true},
		{"en", "/", "en", `<html lang="en">`, true},
		{"no header", "/", "", `<html lang="en">`, true},
		{"unsupported", "/", "fr", `<html lang="en">`, true},
		{"index.html", "/index.html", "ja", `<html lang="ja">`, true},
		{"SPA fallback", "/decks/abc", "ja", `<html lang="ja">`, true},
		{"sign-in page ja", "/signin", "ja", `<html lang="ja">`, false},
		{"sign-in page en", "/signin", "en", `<html lang="en">`, false},
	}
	f := newUIFixture(t, ui)
	token := f.signIn(adminName, adminPassword)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tok := ""
			if tt.signedIn {
				tok = token
			}
			r := f.sendWith(http.MethodGet, tt.path, nil, tok, map[string]string{"Accept-Language": tt.accept})
			if r.status != http.StatusOK {
				t.Fatalf("status = %d, want 200", r.status)
			}
			if !strings.Contains(r.body, tt.want) || strings.Count(r.body, "<html") != 1 {
				t.Errorf("body = %q, want it to contain %s", r.body, tt.want)
			}
			if v := r.header.Get("Vary"); v != "Accept-Language" {
				t.Errorf("Vary = %q, want Accept-Language", v)
			}
			if cc := r.header.Get("Cache-Control"); cc != "no-cache" {
				t.Errorf("Cache-Control = %q, want no-cache", cc)
			}
		})
	}
}

func TestIndexLanguageJoinsHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/signin", nil)
	req.Header.Add("Accept-Language", "fr")
	req.Header.Add("Accept-Language", "ja;q=0.5")
	rec := httptest.NewRecorder()
	newUIFixture(t, ui).h.ServeHTTP(rec, req)
	if b := rec.Body.String(); !strings.Contains(b, `<html lang="ja">`) {
		t.Errorf("body = %q, want lang ja", b)
	}
}

func TestAssetCaching(t *testing.T) {
	f := newUIFixture(t, fstest.MapFS{
		"index.html":    {Data: []byte(`<html lang="en"></html>`)},
		"assets/app.js": {Data: []byte("x")},
		"favicon.svg":   {Data: []byte("<svg/>")},
	})
	token := f.signIn(adminName, adminPassword)
	tests := []struct{ path, want string }{
		{"/assets/app.js", "public, max-age=31536000, immutable"},
		{"/favicon.svg", ""},
		{"/assets/missing.js", ""},
	}
	for _, tt := range tests {
		r := f.sendWith(http.MethodGet, tt.path, nil, token, nil)
		if cc := r.header.Get("Cache-Control"); cc != tt.want {
			t.Errorf("GET %s Cache-Control = %q, want %q", tt.path, cc, tt.want)
		}
		if v := r.header.Get("Vary"); v != "" {
			t.Errorf("GET %s Vary = %q, want none", tt.path, v)
		}
	}
}

// npx fetches the CLI's package without a session; it keeps its name across
// versions, so it is revalidated on every fetch.
func TestCLIPackage(t *testing.T) {
	pkg := []byte("\x1f\x8b package")
	f := newUIFixture(t, fstest.MapFS{
		"index.html":          {Data: []byte(`<html lang="en"></html>`)},
		"cli/slidev-spot.tgz": {Data: pkg},
	})
	r := f.sendWith(http.MethodGet, "/cli/slidev-spot.tgz", nil, "", nil)
	if r.status != http.StatusOK || r.body != string(pkg) {
		t.Fatalf("GET /cli/slidev-spot.tgz signed out = %d %q, want 200 and the package", r.status, r.body)
	}
	if ct, cc := r.header.Get("Content-Type"), r.header.Get("Cache-Control"); ct != "application/gzip" || cc != "no-cache" {
		t.Errorf("Content-Type %q, Cache-Control %q; want application/gzip, no-cache", ct, cc)
	}
}

// The language rewrite looks for the literal <html lang="en" that
// ui/index.html ships; keep the two in step.
func TestUIIndexShipsRewritableLang(t *testing.T) {
	b, err := os.ReadFile("../../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `<html lang="en"`) {
		t.Fatal(`ui/index.html has no <html lang="en"; the server cannot set the language`)
	}
}

// cliFixture serves the app origin with tgz as the packed CLI, over the
// store and services of a fresh newUIFixture.
func cliFixture(t *testing.T, tgz []byte) *apiFixture {
	t.Helper()
	f := newUIFixture(t, ui)
	f.h = New(Options{UI: ui, Ready: ready(true), Ping: f.store.Ping, Users: f.users, Decks: f.decks,
		PublicURL: appURL, DecksURL: decksURL, Grants: f.grants, CLITarball: tgz})
	return f
}

// The packed CLI is served to anyone, so npx can fetch it without a session.
func TestCLITarball(t *testing.T) {
	tgz := []byte("\x1f\x8b\x08\x00 not really a tarball")
	sum := sha256.Sum256(tgz)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	f := cliFixture(t, tgz)
	token := f.signIn(adminName, adminPassword)
	for _, tt := range []struct {
		name, method, token, body string
	}{
		{"signed out", "GET", "", string(tgz)},
		{"signed in", "GET", token, string(tgz)},
		{"HEAD", "HEAD", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := f.sendWith(tt.method, "/cli/slidev-spot.tgz", nil, tt.token, nil)
			if r.status != http.StatusOK {
				t.Fatalf("status = %d, want 200", r.status)
			}
			for k, want := range map[string]string{
				"Content-Type":           "application/gzip",
				"X-Content-Type-Options": "nosniff",
				"Cache-Control":          "no-cache",
				"ETag":                   etag,
				"Content-Length":         strconv.Itoa(len(tgz)),
			} {
				if got := r.header.Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
			if r.body != tt.body {
				t.Errorf("body = %q, want %q", r.body, tt.body)
			}
			if c := r.header.Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("Set-Cookie = %v, want none", c)
			}
		})
	}

	t.Run("conditional GET", func(t *testing.T) {
		r := f.sendWith("GET", "/cli/slidev-spot.tgz", nil, "", map[string]string{"If-None-Match": etag})
		if r.status != http.StatusNotModified {
			t.Fatalf("status = %d, want 304", r.status)
		}
		if r.body != "" {
			t.Errorf("body = %q, want none", r.body)
		}
		r = f.sendWith("GET", "/cli/slidev-spot.tgz", nil, "", map[string]string{"If-None-Match": `"stale"`})
		if r.status != http.StatusOK || r.body != string(tgz) {
			t.Errorf("stale ETag: status = %d, body = %q, want 200 with the tarball", r.status, r.body)
		}
	})

	t.Run("cross-origin fetch is refused", func(t *testing.T) {
		r := f.sendWith("GET", "/cli/slidev-spot.tgz", nil, "", map[string]string{
			"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
		})
		if r.status != http.StatusForbidden || r.body != refusal {
			t.Errorf("status = %d, body = %q, want 403 refusal", r.status, r.body)
		}
	})

	// Only the one path is public; its neighbours are pages behind the gate.
	for _, p := range []string{"/cli", "/cli/", "/cli/other.tgz", "/cli/slidev-spot.tgz/x", "/CLI/slidev-spot.tgz"} {
		t.Run("gated "+p, func(t *testing.T) {
			r := f.sendWith("GET", p, nil, "", nil)
			if r.status != http.StatusFound || !strings.HasPrefix(r.header.Get("Location"), signInPath) {
				t.Errorf("status = %d, Location = %q, want 302 to %s", r.status, r.header.Get("Location"), signInPath)
			}
			if strings.Contains(r.body, string(tgz)) {
				t.Errorf("body holds the tarball")
			}
		})
	}

	t.Run("not for other methods", func(t *testing.T) {
		r := f.sendWith("POST", "/cli/slidev-spot.tgz", nil, "", nil)
		if r.status != http.StatusMethodNotAllowed {
			t.Errorf("status = %d, want 405", r.status)
		}
	})
}

// A binary built without the pack answers a plain 404 there, to anyone.
func TestCLITarballMissing(t *testing.T) {
	f := cliFixture(t, nil)
	for _, method := range []string{"GET", "HEAD"} {
		r := f.sendWith(method, "/cli/slidev-spot.tgz", nil, "", nil)
		if r.status != http.StatusNotFound || r.header.Get("Location") != "" {
			t.Errorf("%s: status = %d, Location = %q, want a plain 404", method, r.status, r.header.Get("Location"))
		}
	}
}
