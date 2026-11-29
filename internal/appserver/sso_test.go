package appserver

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oidc"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

const (
	ssoClient = "slidev-spot"
	ssoSecret = "sso-client-secret-value"
)

var (
	ssoKeyOnce sync.Once
	ssoKey     *rsa.PrivateKey
)

// fakeIdP is an httptest OpenID Connect provider. The test hands it, per
// authorization code, the claims to sign; its token endpoint checks the
// PKCE verifier against the challenge the start redirect carried.
type fakeIdP struct {
	srv *httptest.Server
	mu  sync.Mutex
	// codes maps an authorization code to its challenge and claims.
	codes  map[string]fakeGrant
	tamper func(string) string // applied to the id_token it returns
	issued []string            // every code and token it gave out
}

type fakeGrant struct {
	challenge string
	claims    map[string]any
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	ssoKeyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		ssoKey = k
	})
	i := &fakeIdP{codes: map[string]fakeGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 i.srv.URL,
			"authorization_endpoint": i.srv.URL + "/authorize",
			"token_endpoint":         i.srv.URL + "/token",
			"jwks_uri":               i.srv.URL + "/jwks",
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		pub := ssoKey.PublicKey
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": b64url(pub.N.Bytes()), "e": b64url(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		id, secret, _ := r.BasicAuth()
		i.mu.Lock()
		defer i.mu.Unlock()
		g, ok := i.codes[r.PostForm.Get("code")]
		delete(i.codes, r.PostForm.Get("code"))
		if !ok || id != ssoClient || secret != ssoSecret || oidc.Challenge(r.PostForm.Get("code_verifier")) != g.challenge {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		tok := signJWT(t, g.claims)
		if i.tamper != nil {
			tok = i.tamper(tok)
		}
		access := "access-" + oidc.RandomString()
		i.issued = append(i.issued, tok, access)
		json.NewEncoder(w).Encode(map[string]string{"id_token": tok, "access_token": access, "token_type": "Bearer"})
	})
	i.srv = httptest.NewServer(mux)
	t.Cleanup(i.srv.Close)
	return i
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func signJWT(t *testing.T, claims map[string]any) string {
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	body, err := json.Marshal(claims)
	if err != nil {
		t.Error(err)
	}
	in := b64url(hdr) + "." + b64url(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, ssoKey, crypto.SHA256, sum[:])
	if err != nil {
		t.Error(err)
	}
	return in + "." + b64url(sig)
}

// grant registers a fresh code for the started sign-in fl with the claims
// of a good ID token for it, changed by edit when not nil.
func (i *fakeIdP) grant(fl ssoFlow, sub string, groups []string, edit func(map[string]any)) string {
	claims := map[string]any{
		"iss":    i.srv.URL,
		"aud":    ssoClient,
		"sub":    sub,
		"email":  sub + "@example.com",
		"groups": groups,
		"nonce":  fl.nonce,
		"iat":    time.Now().Unix(),
		"exp":    time.Now().Add(5 * time.Minute).Unix(),
	}
	if edit != nil {
		edit(claims)
	}
	code := "code-" + oidc.RandomString()
	i.mu.Lock()
	i.codes[code] = fakeGrant{challenge: fl.challenge, claims: claims}
	i.issued = append(i.issued, code)
	i.mu.Unlock()
	return code
}

type ssoFixture struct {
	*apiFixture
	idp *fakeIdP
	log *bytes.Buffer
}

func newSSOFixture(t *testing.T, publicURL string) *ssoFixture {
	t.Helper()
	i := newFakeIdP(t)
	var logs bytes.Buffer
	p := oidc.New(oidc.Config{Issuer: i.srv.URL, ClientID: ssoClient, ClientSecret: ssoSecret})
	f := newFixture(t, publicURL, ui, slog.New(slog.NewTextHandler(&syncWriter{w: &logs}, nil)), p)
	return &ssoFixture{apiFixture: f, idp: i, log: &logs}
}

type syncWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// ssoFlow is a sign-in that start sent to the provider.
type ssoFlow struct {
	authorize *url.URL // the provider's authorization URL
	state     string
	nonce     string
	challenge string
	binding   *http.Cookie
}

// navigate makes a top-level navigation to path, as a browser does when a
// link or a redirect from site sends it there, with the cookies.
func (f *ssoFixture) navigate(path, site string, cookies ...*http.Cookie) reply {
	f.t.Helper()
	req := httptest.NewRequest("GET", f.base+path, nil)
	req.Header.Set("Sec-Fetch-Site", site)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Dest", "document")
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return reply{rec.Code, rec.Result().Header, rec.Body.String()}
}

func cookieNamed(r reply, name string) *http.Cookie {
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (f *ssoFixture) begin(next string) ssoFlow {
	f.t.Helper()
	path := ssoStartPath
	if next != "" {
		path += "?" + url.Values{"next": {next}}.Encode()
	}
	r := f.navigate(path, "same-origin")
	if r.status != http.StatusFound {
		f.t.Fatalf("start = %d %s", r.status, r.body)
	}
	to, err := url.Parse(r.header.Get("Location"))
	if err != nil || !strings.HasPrefix(to.String(), f.idp.srv.URL+"/authorize?") {
		f.t.Fatalf("start went to %q, want the provider's authorize endpoint", r.header.Get("Location"))
	}
	name := bindingCookie
	if strings.HasPrefix(f.base, "https:") {
		name = "__Host-" + bindingCookie
	}
	c := cookieNamed(r, name)
	if c == nil {
		f.t.Fatalf("start set no %s cookie: %v", name, r.header.Values("Set-Cookie"))
	}
	if strings.TrimPrefix(c.Name, "__Host-") == SessionCookie {
		f.t.Fatal("start set a session cookie")
	}
	q := to.Query()
	return ssoFlow{authorize: to, state: q.Get("state"), nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), binding: c}
}

// back is the provider's redirect to the callback with query q, a
// cross-site navigation carrying the binding cookie (SameSite=Lax lets it
// through) and any extra cookies.
func (f *ssoFixture) back(fl ssoFlow, q url.Values, extra ...*http.Cookie) reply {
	f.t.Helper()
	return f.navigate(ssoCallbackPath+"?"+q.Encode(), "cross-site", append([]*http.Cookie{fl.binding}, extra...)...)
}

func (f *ssoFixture) sessions() int {
	f.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestSSOStart(t *testing.T) {
	for _, tt := range []struct {
		publicURL string
		secure    bool
	}{{appURL, false}, {"https://slides.example.com", true}} {
		t.Run(tt.publicURL, func(t *testing.T) {
			f := newSSOFixture(t, tt.publicURL)
			fl := f.begin("/admin")
			q := fl.authorize.Query()
			for k, v := range map[string]string{
				"response_type":         "code",
				"client_id":             ssoClient,
				"redirect_uri":          tt.publicURL + "/auth/oidc/callback",
				"code_challenge_method": "S256",
				"scope":                 oidc.Scope,
			} {
				if q.Get(k) != v {
					t.Errorf("%s = %q, want %q", k, q.Get(k), v)
				}
			}
			if len(fl.challenge) != 43 || len(fl.state) < 32 || len(fl.nonce) < 32 || fl.state == fl.nonce {
				t.Errorf("challenge %q, state %q, nonce %q", fl.challenge, fl.state, fl.nonce)
			}
			c := fl.binding
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" ||
				c.Secure != tt.secure || c.MaxAge != int(oidc.PendingTTL.Seconds()) || len(c.Value) < 32 {
				t.Errorf("binding cookie = %+v", c)
			}
			// A second start gets a new state, nonce and binding.
			if fl2 := f.begin(""); fl2.state == fl.state || fl2.nonce == fl.nonce || fl2.binding.Value == c.Value {
				t.Error("a second start reused the first one's values")
			}
		})
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "/",
		"/":                 "/",
		"/admin":            "/admin",
		"/decks/a?page=2":   "/decks/a?page=2",
		"/decks/a b":        "/decks/a%20b",
		"admin":             "/",
		"https://evil.test": "/",
		"//evil.test":       "/",
		`/\evil.test`:       "/",
		"/\t/evil.test":     "/",
		"/\n/evil.test":     "/",
		"/signin":           "/",
		"/SignIn?next=/x":   "/",
		"/signin/x":         "/",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// SC-001 in the handler: the provider's redirect, a cross-site navigation,
// signs the user in with their IdP groups and goes on to next.
func TestSSOCallbackSignsIn(t *testing.T) {
	f := newSSOFixture(t, appURL)
	admin := f.signIn(adminName, adminPassword)

	fl := f.begin("/admin")
	r := f.back(fl, url.Values{"code": {f.idp.grant(fl, "aiko", []string{"sales", "everyone"}, nil)}, "state": {fl.state}})
	if r.status != http.StatusFound || r.header.Get("Location") != "/admin" {
		t.Fatalf("callback = %d %q, want 302 /admin (%s)", r.status, r.header.Get("Location"), f.log)
	}
	sess := r.cookie(t)
	if !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode || sess.Path != "/" || sess.Value == "" {
		t.Errorf("session cookie = %+v", sess)
	}
	if c := cookieNamed(r, bindingCookie); c == nil || c.MaxAge >= 0 {
		t.Errorf("binding cookie not cleared: %v", r.header.Values("Set-Cookie"))
	}
	want(t, f.send("GET", "/api/me", nil, sess.Value), http.StatusOK,
		`{"id":2,"username":"aiko@example.com","role":"user","source":"sso"}`)
	want(t, f.send("GET", "/api/admin/groups", nil, admin), http.StatusOK,
		`{"groups":[{"id":2,"name":"everyone","source":"idp","members":[{"id":2,"username":"aiko@example.com","role":"user","source":"sso"}]},`+
			`{"id":1,"name":"sales","source":"idp","members":[{"id":2,"username":"aiko@example.com","role":"user","source":"sso"}]}]}`)

	// The callback cannot be replayed.
	r = f.back(fl, url.Values{"code": {f.idp.grant(fl, "aiko", nil, nil)}, "state": {fl.state}})
	if r.status != http.StatusFound || r.header.Get("Location") != "/signin?error=sso_failed" {
		t.Errorf("replayed callback = %d %q", r.status, r.header.Get("Location"))
	}

	// Signing in again ends the browser's old session, and the groups follow
	// the new token.
	fl = f.begin("")
	r = f.back(fl, url.Values{"code": {f.idp.grant(fl, "aiko", []string{"everyone"}, nil)}, "state": {fl.state}},
		&http.Cookie{Name: SessionCookie, Value: sess.Value})
	if r.status != http.StatusFound || r.header.Get("Location") != "/" {
		t.Fatalf("second callback = %d %q", r.status, r.header.Get("Location"))
	}
	want(t, f.send("GET", "/api/me", nil, sess.Value), http.StatusUnauthorized, `{"error":"unauthenticated"}`)
	want(t, f.send("GET", "/api/me", nil, r.cookie(t).Value), http.StatusOK, "")
	want(t, f.send("GET", "/api/admin/groups", nil, admin), http.StatusOK,
		`{"groups":[{"id":2,"name":"everyone","source":"idp","members":[{"id":2,"username":"aiko@example.com","role":"user","source":"sso"}]},`+
			`{"id":1,"name":"sales","source":"idp","members":[]}]}`)

	// SC-006: nothing the provider issued, nor the secret, reaches the log.
	out := f.log.String()
	for _, s := range append(f.idp.issued, ssoSecret, fl.state, fl.nonce) {
		if strings.Contains(out, s) {
			t.Errorf("the log contains %q:\n%s", s, out)
		}
	}
}

func TestSSOCallbackRejects(t *testing.T) {
	ok := func(f *ssoFixture, fl ssoFlow) url.Values {
		return url.Values{"code": {f.idp.grant(fl, "ben", []string{"engineering"}, nil)}, "state": {fl.state}}
	}
	for _, tt := range []struct {
		name   string
		reason string
		call   func(f *ssoFixture, fl ssoFlow) reply
	}{
		{"unknown state", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			q := ok(f, fl)
			q.Set("state", oidc.RandomString())
			return f.back(fl, q)
		}},
		{"no state", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			q := ok(f, fl)
			q.Del("state")
			return f.back(fl, q)
		}},
		{"no binding cookie", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			return f.navigate(ssoCallbackPath+"?"+ok(f, fl).Encode(), "cross-site")
		}},
		{"another browser's binding", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			other := f.begin("")
			fl.binding = other.binding
			return f.back(fl, ok(f, fl))
		}},
		{"wrong nonce", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			code := f.idp.grant(fl, "ben", nil, func(c map[string]any) { c["nonce"] = "other-nonce" })
			return f.back(fl, url.Values{"code": {code}, "state": {fl.state}})
		}},
		{"wrong aud", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			code := f.idp.grant(fl, "ben", nil, func(c map[string]any) { c["aud"] = "another-app" })
			return f.back(fl, url.Values{"code": {code}, "state": {fl.state}})
		}},
		{"wrong issuer", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			code := f.idp.grant(fl, "ben", nil, func(c map[string]any) { c["iss"] = "https://evil.example" })
			return f.back(fl, url.Values{"code": {code}, "state": {fl.state}})
		}},
		{"expired token", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			code := f.idp.grant(fl, "ben", nil, func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })
			return f.back(fl, url.Values{"code": {code}, "state": {fl.state}})
		}},
		{"tampered token", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			// The claims say admin groups the provider did not sign.
			f.idp.tamper = func(tok string) string {
				parts := strings.Split(tok, ".")
				body, _ := base64.RawURLEncoding.DecodeString(parts[1])
				body = bytes.Replace(body, []byte(`"engineering"`), []byte(`"admins"`), 1)
				return parts[0] + "." + b64url(body) + "." + parts[2]
			}
			return f.back(fl, ok(f, fl))
		}},
		{"unknown code", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			return f.back(fl, url.Values{"code": {"made-up"}, "state": {fl.state}})
		}},
		{"no code", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			return f.back(fl, url.Values{"state": {fl.state}})
		}},
		{"access denied at the provider", "sso_failed", func(f *ssoFixture, fl ssoFlow) reply {
			return f.back(fl, url.Values{"error": {"access_denied"}, "state": {fl.state}})
		}},
		{"provider temporarily unavailable", "sso_unavailable", func(f *ssoFixture, fl ssoFlow) reply {
			return f.back(fl, url.Values{"error": {"temporarily_unavailable"}, "state": {fl.state}})
		}},
		{"provider down at the exchange", "sso_unavailable", func(f *ssoFixture, fl ssoFlow) reply {
			q := ok(f, fl)
			f.idp.srv.Close()
			return f.back(fl, q)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newSSOFixture(t, appURL)
			fl := f.begin("/admin")
			r := tt.call(f, fl)
			if r.status != http.StatusFound || r.header.Get("Location") != "/signin?error="+tt.reason {
				t.Fatalf("callback = %d %q, want 302 /signin?error=%s", r.status, r.header.Get("Location"), tt.reason)
			}
			for _, c := range (&http.Response{Header: r.header}).Cookies() {
				if c.Name == SessionCookie {
					t.Errorf("a failed callback set the session cookie: %+v", c)
				}
			}
			if n := f.sessions(); n != 0 {
				t.Errorf("%d sessions after a failed callback, want 0", n)
			}
			users, _ := f.users.ListUsers(context.Background(), identity.User{Role: identity.RoleAdmin})
			if len(users) != 1 {
				t.Errorf("users = %v, want only the admin", users)
			}
			out := f.log.String()
			if !strings.Contains(out, "sso sign-in failed") {
				t.Errorf("no failure log line:\n%s", out)
			}
			for _, s := range append(f.idp.issued, ssoSecret, "made-up") {
				if strings.Contains(out, s) {
					t.Errorf("the log contains %q:\n%s", s, out)
				}
			}
		})
	}
}

func TestSSOStartWhenTheProviderIsDown(t *testing.T) {
	f := newSSOFixture(t, appURL)
	f.idp.srv.Close()
	r := f.navigate(ssoStartPath, "same-origin")
	if r.status != http.StatusFound || r.header.Get("Location") != "/signin?error=sso_unavailable" {
		t.Fatalf("start = %d %q, want 302 /signin?error=sso_unavailable", r.status, r.header.Get("Location"))
	}
	if len(r.header.Values("Set-Cookie")) != 0 {
		t.Errorf("start set cookies: %v", r.header.Values("Set-Cookie"))
	}
	if !strings.Contains(f.log.String(), "category=unavailable") {
		t.Errorf("log:\n%s", f.log)
	}
}

// With SSO on, the pages tell the UI so; with it off the routes are unknown
// pages like any other and the pages say nothing.
func TestSSOPagesAndRoutes(t *testing.T) {
	on := newSSOFixture(t, appURL)
	r := on.navigate("/signin", "none")
	if r.status != http.StatusOK || !strings.Contains(r.body, `<html lang="en" data-sso="on"`) {
		t.Errorf("SSO on: GET /signin = %d %s", r.status, r.body)
	}

	off := newAPIFixture(t, appURL, nil)
	r = off.sendWith("GET", "/signin", nil, "", nil)
	if r.status != http.StatusOK || strings.Contains(r.body, "data-sso") || !strings.Contains(r.body, `<html lang="en"`) {
		t.Errorf("SSO off: GET /signin = %d %s", r.status, r.body)
	}
	for _, p := range []string{ssoStartPath, ssoCallbackPath} {
		r := off.sendWith("GET", p+"?state=x&code=y", nil, "", nil)
		next := "/signin?" + url.Values{"next": {p}}.Encode()
		if r.status != http.StatusFound || r.header.Get("Location") != next {
			t.Errorf("SSO off: GET %s = %d %q, want 302 %s", p, r.status, r.header.Get("Location"), next)
		}
		admin := off.signIn(adminName, adminPassword)
		if r := off.sendWith("GET", p, nil, admin, nil); r.status != http.StatusOK || !strings.Contains(r.body, "<html") {
			t.Errorf("SSO off, signed in: GET %s = %d, want the SPA", p, r.status)
		}
	}
}

// Admins cannot edit the groups the provider fills.
func TestIdPGroupIsReadOnly(t *testing.T) {
	f := newSSOFixture(t, appURL)
	admin := f.signIn(adminName, adminPassword)
	fl := f.begin("")
	if r := f.back(fl, url.Values{"code": {f.idp.grant(fl, "chika", []string{"everyone"}, nil)}, "state": {fl.state}}); r.header.Get("Location") != "/" {
		t.Fatalf("callback = %d %q", r.status, r.header.Get("Location"))
	}
	// Group 1 is "everyone" from the provider, user 2 is chika.
	want(t, f.send("PUT", "/api/admin/groups/1/members/1", nil, admin), http.StatusConflict, `{"error":"idp_group"}`)
	want(t, f.send("DELETE", "/api/admin/groups/1/members/2", nil, admin), http.StatusConflict, `{"error":"idp_group"}`)
	want(t, f.send("DELETE", "/api/admin/groups/1", nil, admin), http.StatusConflict, `{"error":"idp_group"}`)
	// A local group of the same name is the admins' own.
	want(t, f.send("POST", "/api/admin/groups", map[string]string{"name": "everyone"}, admin), http.StatusCreated,
		`{"id":2,"name":"everyone","source":"local","members":[]}`)
	want(t, f.send("PUT", "/api/admin/groups/2/members/2", nil, admin), http.StatusNoContent, "")
}
