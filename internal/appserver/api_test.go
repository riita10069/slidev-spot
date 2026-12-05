package appserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/oidc"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
	"github.com/riita10069/slidev-spot/internal/usage"
)

const (
	appURL        = "http://127.0.0.1:3000"
	decksURL      = "http://127.0.0.1:3001"
	adminName     = "root"
	adminPassword = "admin-password-1"
)

type apiFixture struct {
	t      *testing.T
	h      http.Handler
	opts   Options // what h serves from
	store  *sqlite.Store
	dir    string // DATA_DIR of the store
	users  *auth.Service
	decks  *decks.Service
	grants *decks.Grants
	oauth  *oauth.Service
	base   string // PUBLIC_URL; requests go to it
	cookie string // the session cookie's name
}

// newAPIFixture serves the app origin on PUBLIC_URL publicURL over a fresh
// store with the admin "root", logging to log.
func newAPIFixture(t *testing.T, publicURL string, log *slog.Logger) *apiFixture {
	t.Helper()
	return newFixture(t, publicURL, ui, log, nil)
}

// newUIFixture serves the files in u on appURL; see newAPIFixture.
func newUIFixture(t *testing.T, u fs.FS) *apiFixture {
	t.Helper()
	return newFixture(t, appURL, u, nil, nil)
}

// laterEachCall is time.Now, except that each call is at least a
// millisecond (what the store keeps of a time) after the one before, so
// decks published one after the other are ordered without sleeping.
func laterEachCall() func() time.Time {
	var mu sync.Mutex
	var last time.Time
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if next := last.Add(time.Millisecond); now.Before(next) {
			now = next
		}
		last = now
		return now
	}
}

// newFixture serves u on publicURL over a fresh store with the admin
// "root", with single sign-on through p when it is not nil.
func newFixture(t *testing.T, publicURL string, u fs.FS, log *slog.Logger, p *oidc.Provider) *apiFixture {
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
	env := map[string]string{"ADMIN_USERNAME": adminName, "ADMIN_PASSWORD": adminPassword}
	if _, _, err := users.Bootstrap(ctx, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	deckService := decks.New(store, decks.NewStorage(dir), laterEachCall(), slog.New(slog.DiscardHandler))
	grants, err := decks.LoadGrants(ctx, store, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	oauthService := oauth.New(store, publicURL, laterEachCall())
	views := decks.NewViews(deckService, grants)
	opts := Options{UI: u, Ready: ready(true), Ping: store.Ping, Users: users, Decks: deckService,
		PublicURL: publicURL, DecksURL: decksURL, Grants: grants, Views: views, OIDC: p, OAuth: oauthService, Log: log,
		KPIs: usage.NewService(store, time.Now)}
	h := New(opts)
	cookie := SessionCookie
	if strings.HasPrefix(publicURL, "https:") {
		cookie = "__Host-" + SessionCookie
	}
	return &apiFixture{t: t, h: h, opts: opts, store: store, dir: dir, users: users, decks: deckService, grants: grants, oauth: oauthService, base: publicURL, cookie: cookie}
}

type reply struct {
	status int
	header http.Header
	body   string
}

// cookie returns the session cookie that r sets, under either name.
func (r reply) cookie(t *testing.T) *http.Cookie {
	t.Helper()
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if strings.TrimPrefix(c.Name, "__Host-") == SessionCookie {
			return c
		}
	}
	t.Fatalf("no %s cookie in %v", SessionCookie, r.header.Values("Set-Cookie"))
	return nil
}

// send makes a request as the app's own page would: from f.base, with a JSON
// body when in is not nil.
func (f *apiFixture) send(method, path string, in any, token string) reply {
	f.t.Helper()
	return f.sendWith(method, path, in, token, map[string]string{"Origin": f.base})
}

func (f *apiFixture) sendWith(method, path string, in any, token string, headers map[string]string) reply {
	f.t.Helper()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			f.t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, f.base+path, body)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: f.cookie, Value: token})
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return reply{rec.Code, rec.Result().Header, rec.Body.String()}
}

func (f *apiFixture) signIn(username, password string) string {
	f.t.Helper()
	r := f.send("POST", "/api/session", map[string]string{"username": username, "password": password}, "")
	if r.status != http.StatusNoContent {
		f.t.Fatalf("sign in %s: status %d %s", username, r.status, r.body)
	}
	return r.cookie(f.t).Value
}

func (f *apiFixture) createUser(admin, username, password, role string) int64 {
	f.t.Helper()
	r := f.send("POST", "/api/admin/users", map[string]string{"username": username, "password": password, "role": role}, admin)
	if r.status != http.StatusCreated {
		f.t.Fatalf("create %s: status %d %s", username, r.status, r.body)
	}
	var u struct{ ID int64 }
	if err := json.Unmarshal([]byte(r.body), &u); err != nil {
		f.t.Fatal(err)
	}
	return u.ID
}

func want(t *testing.T, r reply, status int, body string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d (body %s)", r.status, status, r.body)
	}
	if body != "" && strings.TrimSpace(r.body) != body {
		t.Fatalf("body = %s, want %s", r.body, body)
	}
}

// errBody is the exact JSON body writeError sends for code. It panics on a
// code without its own sentence, so a test cannot expect the generic one by
// accident.
func errBody(code string) string {
	msg, ok := errorMessages[code]
	if !ok {
		panic("no error message for code " + code)
	}
	b, err := json.Marshal(map[string]map[string]string{"error": {"code": code, "message": msg}})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestErrorShape(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, http.StatusTeapot, "no_such_code")
	if rec.Code != http.StatusTeapot || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var got struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	if got.Error.Code != "no_such_code" || got.Error.Message != genericErrorMessage {
		t.Errorf("unknown code body = %s", rec.Body)
	}

	// Every code the API can send has its own sentence.
	codes := []string{"unauthenticated", "invalid_token", "invalid_credentials", "too_many_attempts", "forbidden", "not_found", "invalid_request", "internal"}
	for _, e := range []*identity.Error{
		identity.ErrInvalidUsername, identity.ErrInvalidPassword, identity.ErrInvalidRole,
		identity.ErrUsernameTaken, identity.ErrGroupNameTaken, identity.ErrInvalidGroupName,
		identity.ErrLastAdmin, identity.ErrNotFound, identity.ErrIdPGroup,
		identity.ErrInvalidTokenName,
		decks.ErrInvalidName, decks.ErrMissingSlides, decks.ErrMissingIndex, decks.ErrInvalidArchive, decks.ErrTooLarge,
		decks.ErrInvalidVisibility, decks.ErrInvalidGroups, decks.ErrInvalidExpiry, decks.ErrInvalidVersion,
	} {
		codes = append(codes, e.Code())
	}
	for _, c := range codes {
		if errorMessages[c] == "" {
			t.Errorf("code %q has no message", c)
		}
	}
}

func TestSignInCookie(t *testing.T) {
	for _, tt := range []struct {
		publicURL, name string
		secure          bool
	}{{appURL, "slidev_spot_session", false}, {"https://slides.example.com", "__Host-slidev_spot_session", true}} {
		t.Run(tt.publicURL, func(t *testing.T) {
			f := newAPIFixture(t, tt.publicURL, nil)
			r := f.send("POST", "/api/session", map[string]string{"username": adminName, "password": adminPassword}, "")
			want(t, r, http.StatusNoContent, "")
			c := r.cookie(t)
			if c.Name != tt.name || c.Value == "" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" ||
				c.MaxAge != int(auth.SessionTTL.Seconds()) || c.Secure != tt.secure {
				t.Errorf("cookie = %+v, want %s, host-only, Path=/, HttpOnly, SameSite=Lax, Max-Age=%d, Secure=%v",
					c, tt.name, int(auth.SessionTTL.Seconds()), tt.secure)
			}
			for _, v := range r.header.Values("Set-Cookie") {
				if strings.Contains(strings.ToLower(v), "domain=") {
					t.Errorf("Set-Cookie %q has a Domain", v)
				}
			}
			me := f.sendWith("GET", "/api/me", nil, c.Value, nil)
			// The other name is not a session.
			req := httptest.NewRequest("GET", tt.publicURL+"/api/me", nil)
			other := SessionCookie
			if !tt.secure {
				other = "__Host-" + SessionCookie
			}
			req.AddCookie(&http.Cookie{Name: other, Value: c.Value})
			rec := httptest.NewRecorder()
			f.h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("GET /api/me with the cookie named %s = %d, want 401", other, rec.Code)
			}
			if me.status != http.StatusOK || !strings.Contains(me.body, `"username":"root"`) || !strings.Contains(me.body, `"role":"admin"`) {
				t.Errorf("GET /api/me = %d %s", me.status, me.body)
			}
			if strings.Contains(me.body, "hash") || strings.Contains(me.body, "$2") {
				t.Errorf("GET /api/me leaks a hash: %s", me.body)
			}
		})
	}
}

func TestSignInFailuresLookTheSame(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	wrong := f.send("POST", "/api/session", map[string]string{"username": adminName, "password": "wrong-password"}, "")
	unknown := f.send("POST", "/api/session", map[string]string{"username": "nobody", "password": "wrong-password"}, "")
	want(t, wrong, http.StatusUnauthorized, errBody("invalid_credentials"))
	if wrong.status != unknown.status || wrong.body != unknown.body || len(wrong.header) != len(unknown.header) {
		t.Fatalf("wrong password %d %v %q, unknown user %d %v %q", wrong.status, wrong.header, wrong.body, unknown.status, unknown.header, unknown.body)
	}
	for k := range wrong.header {
		if wrong.header.Get(k) != unknown.header.Get(k) {
			t.Errorf("header %s: %q vs %q", k, wrong.header.Get(k), unknown.header.Get(k))
		}
	}
	if len(wrong.header.Values("Set-Cookie")) != 0 {
		t.Errorf("a failed sign-in set a cookie")
	}
}

func TestSignInThrottled(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	var r reply
	for range 10 {
		r = f.send("POST", "/api/session", map[string]string{"username": adminName, "password": "wrong-password"}, "")
		if r.status == http.StatusTooManyRequests {
			break
		}
	}
	want(t, r, http.StatusTooManyRequests, errBody("too_many_attempts"))
	r = f.send("POST", "/api/session", map[string]string{"username": adminName, "password": adminPassword}, "")
	want(t, r, http.StatusTooManyRequests, errBody("too_many_attempts"))
}

func TestSignedOutGetsOne401(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	var first reply
	for i, p := range []string{"/api/me", "/api/admin/users", "/api/does-not-exist", "/api/admin/groups/1", "/api", "/api/session"} {
		for _, token := range []string{"", "not-a-session"} {
			r := f.sendWith("GET", p, nil, token, nil)
			want(t, r, http.StatusUnauthorized, errBody("unauthenticated"))
			if i == 0 && token == "" {
				first = r
			} else if r.body != first.body || r.header.Get("Content-Type") != first.header.Get("Content-Type") {
				t.Errorf("GET %s: %q %q differs from %q %q", p, r.body, r.header.Get("Content-Type"), first.body, first.header.Get("Content-Type"))
			}
		}
	}
	// A state-changing request from the app's page gets the same answer.
	r := f.send("DELETE", "/api/admin/users/1", nil, "")
	if r.status != first.status || r.body != first.body {
		t.Errorf("DELETE signed out = %d %q", r.status, r.body)
	}
}

func TestAdminRoutesRefuseNonAdmins(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "alice", "alice-password", "user")
	alice := f.signIn("alice", "alice-password")
	for _, tt := range []struct {
		method, path string
		in           any
	}{
		{"GET", "/api/admin/users", nil},
		{"POST", "/api/admin/users", map[string]string{"username": "mallory", "password": "mallory-password", "role": "admin"}},
		{"DELETE", "/api/admin/users/1", nil},
		{"GET", "/api/admin/groups", nil},
		{"POST", "/api/admin/groups", map[string]string{"name": "sales"}},
		{"DELETE", "/api/admin/groups/1", nil},
		{"PUT", "/api/admin/groups/1/members/2", nil},
		{"DELETE", "/api/admin/groups/1/members/2", nil},
		{"GET", "/api/admin/does-not-exist", nil},
	} {
		r := f.send(tt.method, tt.path, tt.in, alice)
		if r.status != http.StatusForbidden || strings.TrimSpace(r.body) != errBody("forbidden") {
			t.Errorf("%s %s as a user = %d %s, want 403 forbidden", tt.method, tt.path, r.status, r.body)
		}
	}
	// Nothing changed.
	users, err := f.users.ListUsers(context.Background(), identity.User{Role: identity.RoleAdmin})
	if err != nil || len(users) != 2 {
		t.Fatalf("users = %v, %v; want root and alice", users, err)
	}
	me := f.send("GET", "/api/me", nil, alice)
	want(t, me, http.StatusOK, "")
	if !strings.Contains(me.body, `"role":"user"`) {
		t.Errorf("GET /api/me = %s", me.body)
	}
}

func TestAdminAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	aliceID := f.createUser(admin, "Alice", "alice-password", "")

	want(t, f.send("POST", "/api/admin/users", map[string]string{"username": "alice", "password": "another-password"}, admin),
		http.StatusConflict, errBody("username_taken"))
	want(t, f.send("POST", "/api/admin/users", map[string]string{"username": "bob", "password": "short"}, admin),
		http.StatusBadRequest, errBody("invalid_password"))
	want(t, f.send("POST", "/api/admin/users", map[string]string{"username": "bad name", "password": "bob-password"}, admin),
		http.StatusBadRequest, errBody("invalid_username"))
	want(t, f.send("POST", "/api/admin/users", map[string]string{"username": "bob", "password": "bob-password", "role": "owner"}, admin),
		http.StatusBadRequest, errBody("invalid_role"))
	r := f.sendWith("POST", "/api/admin/users", nil, admin, map[string]string{"Origin": appURL, "Content-Type": "application/json"})
	want(t, r, http.StatusBadRequest, errBody("invalid_request"))

	r = f.send("GET", "/api/admin/users", nil, admin)
	want(t, r, http.StatusOK, `{"users":[{"id":`+itoa(aliceID)+`,"username":"alice","role":"user","source":"local"},{"id":1,"username":"root","role":"admin","source":"local"}]}`)

	r = f.send("POST", "/api/admin/groups", map[string]string{"name": "sales"}, admin)
	want(t, r, http.StatusCreated, `{"id":1,"name":"sales","source":"local","members":[]}`)
	want(t, f.send("POST", "/api/admin/groups", map[string]string{"name": "sales"}, admin), http.StatusConflict, errBody("group_name_taken"))
	want(t, f.send("POST", "/api/admin/groups", map[string]string{"name": " "}, admin), http.StatusBadRequest, errBody("invalid_group_name"))

	want(t, f.send("PUT", "/api/admin/groups/1/members/"+itoa(aliceID), nil, admin), http.StatusNoContent, "")
	want(t, f.send("PUT", "/api/admin/groups/1/members/"+itoa(aliceID), nil, admin), http.StatusNoContent, "")
	want(t, f.send("PUT", "/api/admin/groups/1/members/999", nil, admin), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("PUT", "/api/admin/groups/999/members/1", nil, admin), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("PUT", "/api/admin/groups/x/members/1", nil, admin), http.StatusNotFound, errBody("not_found"))
	r = f.send("GET", "/api/admin/groups", nil, admin)
	want(t, r, http.StatusOK, `{"groups":[{"id":1,"name":"sales","source":"local","members":[{"id":`+itoa(aliceID)+`,"username":"alice","role":"user","source":"local"}]}]}`)

	want(t, f.send("DELETE", "/api/admin/groups/1/members/"+itoa(aliceID), nil, admin), http.StatusNoContent, "")
	want(t, f.send("GET", "/api/admin/groups", nil, admin), http.StatusOK, `{"groups":[{"id":1,"name":"sales","source":"local","members":[]}]}`)
	want(t, f.send("DELETE", "/api/admin/groups/1", nil, admin), http.StatusNoContent, "")
	want(t, f.send("DELETE", "/api/admin/groups/1", nil, admin), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("DELETE", "/api/admin/users/999", nil, admin), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("GET", "/api/admin/nothing-here", nil, admin), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("PATCH", "/api/me", nil, admin), http.StatusNotFound, errBody("not_found"))

	for _, p := range []string{"/api/admin/users", "/api/admin/groups", "/api/me"} {
		if r := f.send("GET", p, nil, admin); strings.Contains(r.body, "$2") || strings.Contains(strings.ToLower(r.body), "hash") {
			t.Errorf("GET %s leaks a hash: %s", p, r.body)
		}
	}
	if r.header.Get("Access-Control-Allow-Origin") != "" || r.header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers = %v, want no CORS and Cache-Control no-store", r.header)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestDeletingTheLastAdmin(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	want(t, f.send("DELETE", "/api/admin/users/1", nil, admin), http.StatusConflict, errBody("last_admin"))
	want(t, f.send("GET", "/api/me", nil, admin), http.StatusOK, "")
}

// SC-004: a cookie stops working once its session ends.
func TestOldCookieAfterSignOutAndDelete(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)

	r := f.send("DELETE", "/api/session", nil, admin)
	want(t, r, http.StatusNoContent, "")
	if c := r.cookie(t); c.Value != "" || c.MaxAge >= 0 || !c.HttpOnly {
		t.Errorf("sign-out cookie = %+v, want it expired", c)
	}
	want(t, f.send("GET", "/api/me", nil, admin), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.send("DELETE", "/api/session", nil, admin), http.StatusUnauthorized, errBody("unauthenticated"))

	admin = f.signIn(adminName, adminPassword)
	bobID := f.createUser(admin, "bob", "bob-password", "admin")
	bob := f.signIn("bob", "bob-password")
	want(t, f.send("GET", "/api/admin/users", nil, bob), http.StatusOK, "")
	want(t, f.send("DELETE", "/api/admin/users/"+itoa(bobID), nil, admin), http.StatusNoContent, "")
	for _, p := range []string{"/api/me", "/api/admin/users"} {
		want(t, f.send("GET", p, nil, bob), http.StatusUnauthorized, errBody("unauthenticated"))
	}
}

func TestWritesMustComeFromTheApp(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	signIn := map[string]string{"username": adminName, "password": adminPassword}
	newUser := map[string]string{"username": "eve", "password": "eve-password", "role": "admin"}
	for _, tt := range []struct {
		name    string
		path    string
		in      any
		headers map[string]string
	}{
		{"deck on the decks origin", "/api/admin/users", newUser, map[string]string{"Origin": "http://127.0.0.1:3001"}},
		{"another site", "/api/admin/users", newUser, map[string]string{"Origin": "https://evil.example"}},
		{"opaque origin", "/api/admin/users", newUser, map[string]string{"Origin": "null"}},
		{"browser without Origin or Referer", "/api/admin/users", newUser, map[string]string{"Sec-Fetch-Site": "same-origin"}},
		{"Referer from the deck", "/api/admin/users", newUser, map[string]string{"Referer": "http://127.0.0.1:3001/deck/"}},
		{"form post from the app", "/api/admin/users", newUser, map[string]string{"Origin": appURL, "Content-Type": "application/x-www-form-urlencoded"}},
		{"text/plain from the app", "/api/admin/users", newUser, map[string]string{"Origin": appURL, "Content-Type": "text/plain"}},
		{"login CSRF from the deck", "/api/session", signIn, map[string]string{"Origin": "http://127.0.0.1:3001", "Sec-Fetch-Site": "same-site"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := f.sendWith("POST", tt.path, tt.in, admin, tt.headers)
			if r.status != http.StatusForbidden {
				t.Fatalf("status = %d %s, want 403", r.status, r.body)
			}
			if len(r.header.Values("Set-Cookie")) != 0 || r.header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("headers = %v", r.header)
			}
		})
	}
	// The Referer is enough when a browser sends no Origin.
	r := f.sendWith("POST", "/api/admin/users", newUser, admin, map[string]string{"Referer": appURL + "/admin"})
	want(t, r, http.StatusCreated, "")
	users, err := f.users.ListUsers(context.Background(), identity.User{Role: identity.RoleAdmin})
	if err != nil || len(users) != 2 {
		t.Fatalf("users = %v, %v; want only root and the eve from the app", users, err)
	}
}

// A client that is not a page in a browser (no Origin, Referer or
// Sec-Fetch-Site, like curl or a script) is checked like any other: signed
// out it gets the same 401 as every /api path, and it can sign in and act
// with its cookie. Its body must still be JSON, so a form post from a
// browser that sent none of the headers is refused.
func TestWritesFromNonBrowserClients(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	none := map[string]string{}
	newUser := map[string]string{"username": "eve", "password": "eve-password"}
	want(t, f.sendWith("POST", "/api/admin/users", newUser, "", none), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.sendWith("DELETE", "/api/admin/users/1", nil, "", none), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.sendWith("POST", "/api/session", map[string]string{"username": adminName, "password": "wrong-password"}, "", none),
		http.StatusUnauthorized, errBody("invalid_credentials"))

	r := f.sendWith("POST", "/api/session", map[string]string{"username": adminName, "password": adminPassword}, "", none)
	want(t, r, http.StatusNoContent, "")
	token := r.cookie(t).Value
	want(t, f.sendWith("POST", "/api/admin/users", newUser, token, none), http.StatusCreated, "")
	for _, ct := range []string{"application/x-www-form-urlencoded", "text/plain", "multipart/form-data; boundary=x"} {
		r := f.sendWith("POST", "/api/admin/groups", map[string]string{"name": "sales"}, token, map[string]string{"Content-Type": ct})
		want(t, r, http.StatusForbidden, errBody("forbidden"))
	}
	want(t, f.sendWith("DELETE", "/api/session", nil, token, none), http.StatusNoContent, "")
	want(t, f.sendWith("GET", "/api/me", nil, token, none), http.StatusUnauthorized, errBody("unauthenticated"))
}

// syncBuffer collects log output from concurrent handlers.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// SC-006: nothing secret reaches the log through a whole session.
func TestLogHasNoSecrets(t *testing.T) {
	var buf syncBuffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f := newAPIFixture(t, appURL, log)
	ctx := context.Background()

	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "carol", "carol-password", "user")
	f.send("POST", "/api/session", map[string]string{"username": "carol", "password": "wrong-password"}, "")
	carol := f.signIn("carol", "carol-password")
	apiToken := f.createToken(carol, "cli")
	want(t, f.bearer("GET", "/api/me", nil, apiToken.Token), http.StatusOK, "")
	want(t, f.bearer("POST", "/api/tokens", map[string]string{"name": "agent"}, apiToken.Token), http.StatusCreated, "")
	want(t, f.bearer("DELETE", "/api/tokens/"+itoa(apiToken.ID), nil, apiToken.Token), http.StatusNoContent, "")
	want(t, f.bearer("GET", "/api/me", nil, apiToken.Token), http.StatusUnauthorized, errBody("invalid_token"))
	want(t, f.send("DELETE", "/api/session", nil, carol), http.StatusNoContent, "")
	want(t, f.send("DELETE", "/api/session", nil, admin), http.StatusNoContent, "")

	out := buf.String()
	for _, want := range []string{"path=/api/session", "path=/api/admin/users", "path=/api/tokens", "status=204", "status=201", "status=401"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log has no %q, so the test saw no requests:\n%s", want, out)
		}
	}
	secrets := map[string]string{
		"admin password": adminPassword, "carol's password": "carol-password", "wrong password": "wrong-password",
		"admin token": admin, "carol's token": carol,
		"admin token digest": identity.HashSessionToken(admin), "carol's token digest": identity.HashSessionToken(carol),
		"API token": apiToken.Token, "API token digest": identity.HashAPIToken(apiToken.Token), "API token prefix": identity.APITokenPrefix,
		"cookie name": SessionCookie, "bcrypt prefix": "$2",
	}
	for _, name := range []string{adminName, "carol"} {
		u, err := f.store.GetUserByUsername(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		secrets[name+"'s hash"] = u.PasswordHash
	}
	for what, s := range secrets {
		if s == "" {
			t.Fatalf("%s is empty", what)
		}
		if strings.Contains(out, s) {
			t.Errorf("log contains the %s:\n%s", what, out)
		}
	}
}

// A script on the decks port of the same host can plant a second cookie of
// the same name on a narrower Path, which the browser sends first; with two
// session cookies the request is signed out rather than run as either one.
func TestTwoSessionCookiesAreSignedOut(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "mallory", "mallory-password", "user")
	mallory := f.signIn("mallory", "mallory-password")
	for _, pair := range [][2]string{{mallory, admin}, {admin, mallory}, {admin, admin}} {
		req := httptest.NewRequest("GET", appURL+"/api/me", nil)
		req.Header.Set("Cookie", SessionCookie+"="+pair[0]+"; "+SessionCookie+"="+pair[1])
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != errBody("unauthenticated") {
			t.Errorf("two session cookies = %d %s, want 401", rec.Code, rec.Body)
		}
	}
}

// The Host check in isolate lets a page on 127.0.0.1 through when the app
// is reached there, but writes must still come from PUBLIC_URL's origin.
func TestWritesNeedPublicURLOrigin(t *testing.T) {
	f := newAPIFixture(t, "http://localhost:3000", nil)
	f.base = appURL // reached at http://127.0.0.1:3000, Origin and Host agree
	r := f.send("POST", "/api/session", map[string]string{"username": adminName, "password": adminPassword}, "")
	want(t, r, http.StatusForbidden, errBody("forbidden"))
	if c := r.header.Values("Set-Cookie"); len(c) != 0 {
		t.Errorf("Set-Cookie = %v, want none", c)
	}
	s, err := f.users.SignIn(context.Background(), adminName, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	r = f.send("POST", "/api/admin/users", map[string]string{"username": "eve", "password": "eve-password"}, s.Token)
	want(t, r, http.StatusForbidden, errBody("forbidden"))

	// From PUBLIC_URL's origin both work; the Origin decides over a
	// Referer from elsewhere.
	f.base = "http://localhost:3000"
	r = f.sendWith("POST", "/api/admin/users", map[string]string{"username": "eve", "password": "eve-password"}, s.Token,
		map[string]string{"Origin": f.base, "Referer": "http://127.0.0.1:3001/deck/"})
	want(t, r, http.StatusCreated, "")
	r = f.sendWith("POST", "/api/admin/users", map[string]string{"username": "frank", "password": "frank-password"}, s.Token,
		map[string]string{"Origin": "http://127.0.0.1:3000", "Referer": f.base + "/admin"})
	want(t, r, http.StatusForbidden, "")
}

func TestDomainStatus(t *testing.T) {
	for e, want := range map[*identity.Error]int{
		identity.ErrNotFound:         http.StatusNotFound,
		identity.ErrIdPGroup:         http.StatusConflict,
		identity.ErrInvalidTokenName: http.StatusBadRequest,
		decks.ErrInvalidArchive:      http.StatusBadRequest,
		decks.ErrTooLarge:            http.StatusRequestEntityTooLarge,
		decks.ErrInvalidVisibility:   http.StatusBadRequest,
		decks.ErrInvalidGroups:       http.StatusBadRequest,
		decks.ErrInvalidVersion:      http.StatusBadRequest,
	} {
		if got := domainStatus(e); got != want {
			t.Errorf("domainStatus(%s) = %d, want %d", e.Code(), got, want)
		}
	}
}

type createdToken struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
	Token     string `json:"token"`
}

// createToken makes an API token named name with the session cookie.
func (f *apiFixture) createToken(session, name string) createdToken {
	f.t.Helper()
	r := f.send("POST", "/api/tokens", map[string]string{"name": name}, session)
	want(f.t, r, http.StatusCreated, "")
	var c createdToken
	if err := json.Unmarshal([]byte(r.body), &c); err != nil {
		f.t.Fatal(err)
	}
	return c
}

// bearer makes a request as the CLI does: with the API token and no
// Origin, Referer or cookie.
func (f *apiFixture) bearer(method, path string, in any, token string) reply {
	f.t.Helper()
	return f.sendWith(method, path, in, "", map[string]string{"Authorization": "Bearer " + token})
}

func wantInvalidToken(t *testing.T, r reply) {
	t.Helper()
	want(t, r, http.StatusUnauthorized, errBody("invalid_token"))
	if got := r.header.Get("WWW-Authenticate"); got != `Bearer error="invalid_token"` {
		t.Errorf("WWW-Authenticate = %q", got)
	}
}

func TestTokenAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "alice", "alice-password", "user")
	alice := f.signIn("alice", "alice-password")

	want(t, f.send("GET", "/api/tokens", nil, alice), http.StatusOK, `{"tokens":[]}`)
	first := f.createToken(alice, "  laptop ")
	if first.Name != "laptop" || !strings.HasPrefix(first.Token, identity.APITokenPrefix) || first.ID <= 0 {
		t.Fatalf("created = %+v", first)
	}
	if at, err := time.Parse(time.RFC3339, first.CreatedAt); err != nil || time.Since(at) > time.Minute {
		t.Errorf("createdAt = %q (%v)", first.CreatedAt, err)
	}

	// The token works with no Origin, Referer or cookie, for reads and writes.
	me := f.bearer("GET", "/api/me", nil, first.Token)
	want(t, me, http.StatusOK, "")
	if !strings.Contains(me.body, `"username":"alice"`) {
		t.Errorf("GET /api/me with the token = %s", me.body)
	}
	r := f.bearer("POST", "/api/tokens", map[string]string{"name": "agent"}, first.Token)
	want(t, r, http.StatusCreated, "")
	var second createdToken
	if err := json.Unmarshal([]byte(r.body), &second); err != nil || second.Token == "" || second.Token == first.Token {
		t.Fatalf("second token = %s (%v)", r.body, err)
	}
	want(t, f.bearer("POST", "/api/tokens", map[string]string{"name": " "}, first.Token), http.StatusBadRequest, errBody("invalid_token_name"))
	want(t, f.bearer("POST", "/api/tokens", nil, first.Token), http.StatusBadRequest, errBody("invalid_request"))

	// Newest first, and the raw tokens are never listed.
	list := f.bearer("GET", "/api/tokens", nil, second.Token)
	want(t, list, http.StatusOK, `{"tokens":[{"id":`+itoa(second.ID)+`,"name":"agent","createdAt":"`+second.CreatedAt+`"},{"id":`+itoa(first.ID)+`,"name":"laptop","createdAt":"`+first.CreatedAt+`"}]}`)
	if strings.Contains(list.body, identity.APITokenPrefix) {
		t.Errorf("the list shows a raw token: %s", list.body)
	}

	// The token decides who acts; an admin's cookie beside it is ignored.
	r = f.sendWith("GET", "/api/admin/users", nil, admin, map[string]string{"Authorization": "Bearer " + first.Token})
	want(t, r, http.StatusForbidden, errBody("forbidden"))
	want(t, f.bearer("POST", "/api/admin/users", map[string]string{"username": "mallory", "password": "mallory-password", "role": "admin"}, first.Token),
		http.StatusForbidden, errBody("forbidden"))
	want(t, f.bearer("GET", "/api/admin/nothing-here", nil, first.Token), http.StatusForbidden, errBody("forbidden"))
	adminToken := f.createToken(admin, "admin cli")
	want(t, f.bearer("GET", "/api/admin/users", nil, adminToken.Token), http.StatusOK, "")
	want(t, f.bearer("GET", "/api/tokens", nil, adminToken.Token), http.StatusOK,
		`{"tokens":[{"id":`+itoa(adminToken.ID)+`,"name":"admin cli","createdAt":"`+adminToken.CreatedAt+`"}]}`)

	// Another user's token, a missing one or a bad id is not found.
	for _, p := range []string{"/api/tokens/" + itoa(adminToken.ID), "/api/tokens/999", "/api/tokens/x", "/api/tokens/0"} {
		want(t, f.bearer("DELETE", p, nil, first.Token), http.StatusNotFound, errBody("not_found"))
	}
	want(t, f.bearer("GET", "/api/me", nil, adminToken.Token), http.StatusOK, "")

	// SC-008: a revoked token stops working at once; the others keep going.
	want(t, f.bearer("DELETE", "/api/tokens/"+itoa(second.ID), nil, first.Token), http.StatusNoContent, "")
	wantInvalidToken(t, f.bearer("GET", "/api/me", nil, second.Token))
	wantInvalidToken(t, f.bearer("POST", "/api/tokens", map[string]string{"name": "again"}, second.Token))
	want(t, f.bearer("DELETE", "/api/tokens/"+itoa(second.ID), nil, first.Token), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("DELETE", "/api/tokens/"+itoa(first.ID), nil, alice), http.StatusNoContent, "")
	wantInvalidToken(t, f.bearer("GET", "/api/me", nil, first.Token))
	want(t, f.send("GET", "/api/tokens", nil, alice), http.StatusOK, `{"tokens":[]}`)
}

func TestBadAuthorizationHeader(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	tok := f.createToken(admin, "cli")
	for _, v := range []string{
		"", "Bearer", "Bearer ", tok.Token, "Basic " + tok.Token, "Token " + tok.Token, "Bearer " + tok.Token + " x",
		"Bearer\t" + tok.Token, "Bearer ssp_unknown", "Bearer " + strings.TrimPrefix(tok.Token, identity.APITokenPrefix),
	} {
		// A valid cookie beside a bad header does not rescue it.
		r := f.sendWith("GET", "/api/me", nil, admin, map[string]string{"Authorization": v})
		if v == "" {
			req := httptest.NewRequest("GET", appURL+"/api/me", nil)
			req.Header["Authorization"] = []string{""}
			req.AddCookie(&http.Cookie{Name: f.cookie, Value: admin})
			rec := httptest.NewRecorder()
			f.h.ServeHTTP(rec, req)
			r = reply{rec.Code, rec.Result().Header, rec.Body.String()}
		}
		t.Run(v, func(t *testing.T) { wantInvalidToken(t, r) })
	}
	// Sent twice, even the same valid token is refused.
	req := httptest.NewRequest("GET", appURL+"/api/me", nil)
	req.Header.Add("Authorization", "Bearer "+tok.Token)
	req.Header.Add("Authorization", "Bearer "+tok.Token)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	wantInvalidToken(t, reply{rec.Code, rec.Result().Header, rec.Body.String()})

	// The scheme is case-insensitive.
	for _, scheme := range []string{"bearer", "BEARER", "beAreR"} {
		want(t, f.sendWith("GET", "/api/me", nil, "", map[string]string{"Authorization": scheme + " " + tok.Token}), http.StatusOK, "")
	}
	// A signed-out request with no Authorization header is unchanged.
	want(t, f.sendWith("GET", "/api/me", nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))
}

// The session's sign-in and sign-out use the cookie only, and a cookie
// write keeps its CSRF check.
func TestTokensAndTheSession(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	tok := f.createToken(admin, "cli")
	auth := map[string]string{"Origin": appURL, "Authorization": "Bearer " + tok.Token}

	// A token does not sign out, and does not stop a sign-in from the app.
	want(t, f.bearer("DELETE", "/api/session", nil, tok.Token), http.StatusUnauthorized, errBody("unauthenticated"))
	r := f.sendWith("POST", "/api/session", map[string]string{"username": adminName, "password": adminPassword}, "", auth)
	want(t, r, http.StatusNoContent, "")
	again := r.cookie(t).Value
	// Nor does it skip the sign-in's write check.
	want(t, f.sendWith("POST", "/api/session", map[string]string{"username": adminName, "password": adminPassword}, "",
		map[string]string{"Referer": "http://127.0.0.1:3001/deck/", "Authorization": "Bearer " + tok.Token}), http.StatusForbidden, errBody("forbidden"))
	want(t, f.sendWith("DELETE", "/api/session", nil, again, auth), http.StatusNoContent, "")
	want(t, f.send("GET", "/api/me", nil, again), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.bearer("GET", "/api/me", nil, tok.Token), http.StatusOK, "")

	// Cookie writes from elsewhere, or with a body that is not JSON, are
	// still refused.
	for _, h := range []map[string]string{
		{"Referer": "http://127.0.0.1:3001/deck/"},
		{"Sec-Fetch-Site": "same-origin"},
		{"Origin": appURL, "Content-Type": "text/plain"},
	} {
		want(t, f.sendWith("POST", "/api/tokens", map[string]string{"name": "stolen"}, admin, h), http.StatusForbidden, errBody("forbidden"))
		if h["Content-Type"] == "" {
			want(t, f.sendWith("DELETE", "/api/tokens/"+itoa(tok.ID), nil, admin, h), http.StatusForbidden, errBody("forbidden"))
		}
	}
	want(t, f.bearer("GET", "/api/tokens", nil, tok.Token), http.StatusOK,
		`{"tokens":[{"id":`+itoa(tok.ID)+`,"name":"cli","createdAt":"`+tok.CreatedAt+`"}]}`)
}
