package decksorigin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/appserver"
	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

func TestEveryPathIsNotFound(t *testing.T) {
	h := New()
	for _, tt := range []struct{ method, path string }{
		{"GET", "/"},
		{"GET", "/healthz"},
		{"GET", "/index.html"},
		{"GET", "/decks/abc/index.html"},
		{"HEAD", "/"},
		{"POST", "/api/decks"},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			res := rec.Result()
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("status = %d, want 404", res.StatusCode)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
				t.Errorf("Content-Type = %q, want text/plain", ct)
			}
			if v := res.Header.Get("X-Content-Type-Options"); v != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", v)
			}
			if c := res.Header.Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("Set-Cookie = %v, want none", c)
			}
		})
	}
}

// The decks origin serves the uploader's JavaScript, so a valid app session
// cookie must give it nothing: it neither reads nor sets the cookie, and the
// app's API is not reachable through it.
func TestSessionCookieGivesNoAccess(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	users, err := auth.New(store, identity.MinCost, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ADMIN_USERNAME": "root", "ADMIN_PASSWORD": "admin-password-1"}
	if _, _, err := users.Bootstrap(ctx, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	s, err := users.SignIn(ctx, "root", "admin-password-1")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: appserver.SessionCookie, Value: s.Token}

	// The cookie works on the app origin...
	app := appserver.New(appserver.Options{Users: users, PublicURL: "http://127.0.0.1:3000"})
	req := httptest.NewRequest("GET", "http://127.0.0.1:3000/api/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"root"`) {
		t.Fatalf("app GET /api/me = %d %s, want the signed-in admin", rec.Code, rec.Body)
	}

	// ...and gets nothing on the decks origin.
	h := New()
	for _, tt := range []struct{ method, path string }{
		{"GET", "/api/me"},
		{"GET", "/api/admin/users"},
		{"POST", "/api/admin/users"},
		{"DELETE", "/api/session"},
		{"GET", "/"},
	} {
		req := httptest.NewRequest(tt.method, "http://127.0.0.1:3001"+tt.path, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s with the cookie = %d, want 404", tt.method, tt.path, rec.Code)
		}
		if b := rec.Body.String(); strings.Contains(b, "root") || strings.Contains(b, "admin") {
			t.Errorf("%s %s with the cookie answered %q", tt.method, tt.path, b)
		}
		if c := rec.Result().Header.Values("Set-Cookie"); len(c) != 0 {
			t.Errorf("%s %s Set-Cookie = %v, want none", tt.method, tt.path, c)
		}
	}
	// The session is still live: the decks origin did not touch it.
	if _, err := users.Authenticate(ctx, s.Token); err != nil {
		t.Errorf("session after the decks origin requests: %v", err)
	}
}
