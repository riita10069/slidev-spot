package appserver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
	h := New(Options{UI: ui, Ready: ready(true), Ping: pingOK})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := do(t, h, tt.method, tt.path)
			if res.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.status)
			}
			if tt.body != "" {
				if b := body(t, res); b != tt.body {
					t.Errorf("body = %q, want %q", b, tt.body)
				}
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, tt.ctype) {
				t.Errorf("Content-Type = %q, want %s", ct, tt.ctype)
			}
			if c := res.Header.Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("Set-Cookie = %v, want none", c)
			}
		})
	}
}

func TestStaticWithoutIndex(t *testing.T) {
	h := New(Options{UI: fstest.MapFS{"assets/app.js": {Data: []byte("x")}}, Ready: ready(true), Ping: pingOK})
	for _, p := range []string{"/", "/index.html", "/decks/abc"} {
		if res := do(t, h, http.MethodGet, p); res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", p, res.StatusCode)
		}
	}
	if res := do(t, h, http.MethodGet, "/assets/app.js"); res.StatusCode != http.StatusOK {
		t.Errorf("asset status = %d, want 200", res.StatusCode)
	}
}

func TestEmptyUIStillServesHealthz(t *testing.T) {
	h := New(Options{UI: fstest.MapFS{".gitkeep": {}}, Ready: ready(true), Ping: pingOK})
	if res := do(t, h, http.MethodGet, "/healthz"); res.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", res.StatusCode)
	}
	if res := do(t, h, http.MethodGet, "/"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("/ status = %d, want 404", res.StatusCode)
	}
}

func TestIndexLanguage(t *testing.T) {
	tests := []struct {
		name, path, accept, want string
	}{
		{"ja", "/", "ja", `<html lang="ja">`},
		{"ja-JP browser", "/", "ja-JP,ja;q=0.9,en;q=0.8", `<html lang="ja">`},
		{"en", "/", "en", `<html lang="en">`},
		{"no header", "/", "", `<html lang="en">`},
		{"unsupported", "/", "fr", `<html lang="en">`},
		{"index.html", "/index.html", "ja", `<html lang="ja">`},
		{"SPA fallback", "/decks/abc", "ja", `<html lang="ja">`},
	}
	h := New(Options{UI: ui, Ready: ready(true), Ping: pingOK})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.accept != "" {
				req.Header.Set("Accept-Language", tt.accept)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			if res.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.StatusCode)
			}
			if b := body(t, res); !strings.Contains(b, tt.want) || strings.Count(b, "<html") != 1 {
				t.Errorf("body = %q, want it to contain %s", b, tt.want)
			}
			if v := res.Header.Get("Vary"); v != "Accept-Language" {
				t.Errorf("Vary = %q, want Accept-Language", v)
			}
			if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
				t.Errorf("Cache-Control = %q, want no-cache", cc)
			}
		})
	}
}

func TestIndexLanguageJoinsHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add("Accept-Language", "fr")
	req.Header.Add("Accept-Language", "ja;q=0.5")
	rec := httptest.NewRecorder()
	New(Options{UI: ui, Ready: ready(true), Ping: pingOK}).ServeHTTP(rec, req)
	if b := rec.Body.String(); !strings.Contains(b, `<html lang="ja">`) {
		t.Errorf("body = %q, want lang ja", b)
	}
}

func TestAssetCaching(t *testing.T) {
	h := New(Options{UI: fstest.MapFS{
		"index.html":    {Data: []byte(`<html lang="en"></html>`)},
		"assets/app.js": {Data: []byte("x")},
		"favicon.svg":   {Data: []byte("<svg/>")},
	}, Ready: ready(true), Ping: pingOK})
	tests := []struct{ path, want string }{
		{"/assets/app.js", "public, max-age=31536000, immutable"},
		{"/favicon.svg", ""},
		{"/assets/missing.js", ""},
	}
	for _, tt := range tests {
		res := do(t, h, http.MethodGet, tt.path)
		if cc := res.Header.Get("Cache-Control"); cc != tt.want {
			t.Errorf("GET %s Cache-Control = %q, want %q", tt.path, cc, tt.want)
		}
		if v := res.Header.Get("Vary"); v != "" {
			t.Errorf("GET %s Vary = %q, want none", tt.path, v)
		}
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
