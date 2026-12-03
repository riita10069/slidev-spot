package oauth_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

const publicURL = "https://spot.example.com"

var (
	mcp = publicURL + "/mcp"
	api = publicURL + "/api"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type fixture struct {
	ctx   context.Context
	store *sqlite.Store
	db    *sql.DB // the same file, to look at the rows
	svc   *oauth.Service
	clock *clock
	user  identity.User
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	store, err := sqlite.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	db, err := sql.Open("sqlite", filepath.Join(dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &clock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	f := &fixture{ctx: ctx, store: store, db: db, svc: oauth.New(store, publicURL+"/", c.now), clock: c}
	f.user = f.newUser(t, "aiko")
	return f
}

func (f *fixture) newUser(t *testing.T, name string) identity.User {
	t.Helper()
	u, err := f.store.CreateUser(f.ctx, name, identity.RoleUser, "x")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

const redirect = "http://127.0.0.1:33418/callback"

func (f *fixture) register(t *testing.T, m oauth.Metadata) (oauth.Client, string) {
	t.Helper()
	if m.RedirectURIs == nil {
		m.RedirectURIs = []string{redirect}
	}
	if m.ClientName == "" {
		m.ClientName = "Claude"
	}
	c, secret, err := f.svc.RegisterClient(f.ctx, m)
	if err != nil {
		t.Fatalf("RegisterClient(%+v) = %v", m, err)
	}
	return c, secret
}

// publicClient registers a public client with both grants, approved by
// the fixture's user.
func (f *fixture) publicClient(t *testing.T) oauth.Client {
	t.Helper()
	c, _ := f.register(t, oauth.Metadata{TokenEndpointAuthMethod: "none"})
	if err := f.svc.Approve(f.ctx, f.user.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	return c
}

const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk-and-more"

func challenge(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (f *fixture) code(t *testing.T, c oauth.Client, resources ...string) string {
	t.Helper()
	code, err := f.svc.IssueCode(f.ctx, oauth.CodeRequest{
		ClientID: c.ID, UserID: f.user.ID, RedirectURI: redirect,
		CodeChallenge: challenge(verifier), CodeChallengeMethod: "S256",
		Resources: resources,
	})
	if err != nil {
		t.Fatalf("IssueCode = %v", err)
	}
	return code
}

func (f *fixture) tokens(t *testing.T, c oauth.Client, resources ...string) oauth.Tokens {
	t.Helper()
	tok, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, f.code(t, c, resources...), redirect, verifier, nil)
	if err != nil {
		t.Fatalf("ExchangeCode = %v", err)
	}
	return tok
}

// lets reports whether the access token lets its bearer into resource as
// the fixture's user and the client.
func (f *fixture) lets(t *testing.T, raw, resource string, c oauth.Client) bool {
	t.Helper()
	uid, cid, err := f.svc.AuthenticateAccess(f.ctx, raw, resource)
	if err == nil {
		if uid != f.user.ID || cid != c.ID {
			t.Fatalf("AuthenticateAccess = %d, %s; want %d, %s", uid, cid, f.user.ID, c.ID)
		}
		return true
	}
	if !errors.Is(err, oauth.ErrInvalidToken) {
		t.Fatalf("AuthenticateAccess error = %v, want ErrInvalidToken", err)
	}
	return false
}

func TestRedirectURIRules(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		uri string
		ok  bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", true},
		{"https://example.com", true},
		{"https://example.com/cb?state=keep", true},
		{"http://127.0.0.1:33418/callback", true},
		{"http://127.0.0.1/callback", true},
		{"http://[::1]:8080/cb", true},
		{"http://localhost:6274/oauth/callback", true},
		{"com.example.app:/oauth2redirect", true},
		{"com.example.app://callback", true},
		{"http://example.com/cb", false},
		{"http://127.0.0.1.example.com/cb", false},
		{"http://localhost.example.com/cb", false},
		{"http://10.0.0.1/cb", false},
		{"https:///cb", false},
		{"https://example.com/cb#frag", false},
		{"https://example.com/cb#", false},
		{"https://user:pw@example.com/cb", false},
		{"https://example.com/a b", false},
		{"https://example.com/\ncb", false},
		{"javascript:alert(1)", false},
		{"JavaScript:alert(1)", false},
		{"data:text/html,<script>alert(1)</script>", false},
		{"file:///etc/passwd", false},
		{"myapp:/callback", false},
		{"/relative/cb", false},
		{"", false},
		{"https://example.com/" + strings.Repeat("a", 2000), false},
	} {
		_, _, err := f.svc.RegisterClient(f.ctx, oauth.Metadata{RedirectURIs: []string{tc.uri}, ClientName: "x"})
		if tc.ok && err != nil {
			t.Errorf("%q refused: %v", tc.uri, err)
		}
		if !tc.ok && !errors.Is(err, oauth.ErrInvalidRedirectURI) {
			t.Errorf("%q: err = %v, want ErrInvalidRedirectURI", tc.uri, err)
		}
	}
	// None at all, or one bad one among good ones.
	for _, uris := range [][]string{nil, {}, {redirect, "javascript:alert(1)"}} {
		if _, _, err := f.svc.RegisterClient(f.ctx, oauth.Metadata{RedirectURIs: uris, ClientName: "x"}); !errors.Is(err, oauth.ErrInvalidRedirectURI) {
			t.Errorf("redirect_uris %q: err = %v", uris, err)
		}
	}
}

func TestRegisterClient(t *testing.T) {
	f := newFixture(t)

	c, secret := f.register(t, oauth.Metadata{ClientName: "  Claude Code  ", RedirectURIs: []string{redirect, redirect}})
	if c.Name != "Claude Code" || !slices.Equal(c.RedirectURIs, []string{redirect}) ||
		!slices.Equal(c.GrantTypes, []string{"authorization_code", "refresh_token"}) ||
		c.AuthMethod != oauth.AuthSecretBasic || !c.CreatedAt.Equal(f.clock.now()) || len(c.ID) < 20 {
		t.Errorf("registered %+v", c)
	}
	if !strings.HasPrefix(secret, oauth.ClientSecretPrefix) || len(secret) < 40 {
		t.Errorf("secret %q", secret)
	}
	got, err := f.svc.Client(f.ctx, c.ID)
	if err != nil || got.ID != c.ID || got.Name != c.Name || !slices.Equal(got.RedirectURIs, c.RedirectURIs) ||
		!slices.Equal(got.GrantTypes, c.GrantTypes) || got.AuthMethod != c.AuthMethod || !got.CreatedAt.Equal(c.CreatedAt) {
		t.Errorf("Client = %+v, %v; want %+v", got, err, c)
	}
	if _, err := f.svc.Client(f.ctx, "nope"); !errors.Is(err, oauth.ErrInvalidClient) {
		t.Errorf("unknown client: %v", err)
	}
	// Only the digest of the secret is stored.
	if n := count(t, f, `SELECT COUNT(*) FROM oauth_clients WHERE secret_hash = ?`, oauth.Hash(secret)); n != 1 {
		t.Errorf("%d clients with the secret's digest", n)
	}
	if n := count(t, f, `SELECT COUNT(*) FROM oauth_clients WHERE secret_hash = ?`, secret); n != 0 {
		t.Error("the raw secret was stored")
	}

	pub, secret := f.register(t, oauth.Metadata{TokenEndpointAuthMethod: "none", GrantTypes: []string{"authorization_code"}, ResponseTypes: []string{"code"}})
	if secret != "" || pub.AuthMethod != oauth.AuthNone || !slices.Equal(pub.GrantTypes, []string{"authorization_code"}) || pub.Refreshes() {
		t.Errorf("public client %+v, secret %q", pub, secret)
	}
	if c2, s2 := f.register(t, oauth.Metadata{TokenEndpointAuthMethod: "client_secret_post"}); c2.ID == c.ID || s2 == "" || c2.AuthMethod != oauth.AuthSecretPost {
		t.Errorf("second client %+v, secret %q", c2, s2)
	}

	for _, m := range []oauth.Metadata{
		{ClientName: ""},
		{ClientName: "   "},
		{ClientName: strings.Repeat("あ", 101)},
		{ClientName: "bad\x00name"},
		{ClientName: "bad\nname"},
		{ClientName: "\xff"},
		{ClientName: "x", GrantTypes: []string{"client_credentials"}},
		{ClientName: "x", GrantTypes: []string{"refresh_token"}},
		{ClientName: "x", GrantTypes: []string{"implicit", "authorization_code"}},
		{ClientName: "x", ResponseTypes: []string{"token"}},
		{ClientName: "x", ResponseTypes: []string{"code", "id_token"}},
		{ClientName: "x", TokenEndpointAuthMethod: "private_key_jwt"},
	} {
		m.RedirectURIs = []string{redirect}
		if _, _, err := f.svc.RegisterClient(f.ctx, m); !errors.Is(err, oauth.ErrInvalidClientMetadata) {
			t.Errorf("%+v: err = %v, want ErrInvalidClientMetadata", m, err)
		}
	}
	if _, _, err := f.svc.RegisterClient(f.ctx, oauth.Metadata{ClientName: strings.Repeat("あ", 100), RedirectURIs: []string{redirect}}); err != nil {
		t.Errorf("a name of 100 characters: %v", err)
	}
}

func count(t *testing.T, f *fixture, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(f.ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestAudienceAndScope(t *testing.T) {
	f := newFixture(t)
	if f.svc.MCPResource() != mcp || f.svc.APIResource() != api {
		t.Fatalf("resources %s, %s", f.svc.MCPResource(), f.svc.APIResource())
	}
	for _, tc := range []struct {
		in   []string
		want []string
	}{
		{nil, []string{mcp, api}},
		{[]string{mcp}, []string{mcp}},
		{[]string{mcp + "/"}, []string{mcp}},
		{[]string{api}, []string{api}},
		{[]string{api, mcp}, []string{mcp, api}},
		{[]string{mcp, mcp + "/"}, []string{mcp}},
	} {
		if got, err := f.svc.Audience(tc.in); err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("Audience(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, in := range [][]string{
		{mcp + "//"}, {publicURL}, {publicURL + "/"}, {publicURL + "/mcp/x"}, {"https://evil.example.com/mcp"},
		{mcp, "https://evil.example.com/mcp"}, {""}, {"HTTPS://spot.example.com/mcp"},
	} {
		if _, err := f.svc.Audience(in); !errors.Is(err, oauth.ErrInvalidTarget) {
			t.Errorf("Audience(%q) err = %v, want ErrInvalidTarget", in, err)
		}
	}
	for _, s := range []string{"", "decks", " decks ", "decks decks"} {
		if got, err := oauth.NormalizeScope(s); err != nil || got != "decks" {
			t.Errorf("NormalizeScope(%q) = %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"admin", "decks admin", "openid", "Decks"} {
		if _, err := oauth.NormalizeScope(s); !errors.Is(err, oauth.ErrInvalidScope) {
			t.Errorf("NormalizeScope(%q) err = %v", s, err)
		}
	}
}

func TestIssueCodeChecks(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)
	ok := oauth.CodeRequest{ClientID: c.ID, UserID: f.user.ID, RedirectURI: redirect, CodeChallenge: challenge(verifier), CodeChallengeMethod: "S256"}
	for _, tc := range []struct {
		name string
		edit func(*oauth.CodeRequest)
		want error
	}{
		{"unknown client", func(r *oauth.CodeRequest) { r.ClientID = "nope" }, oauth.ErrInvalidClient},
		{"unregistered redirect", func(r *oauth.CodeRequest) { r.RedirectURI = "http://127.0.0.1:1/callback" }, oauth.ErrInvalidRedirectURI},
		{"redirect with a trailing slash", func(r *oauth.CodeRequest) { r.RedirectURI = redirect + "/" }, oauth.ErrInvalidRedirectURI},
		{"plain", func(r *oauth.CodeRequest) { r.CodeChallengeMethod = "plain"; r.CodeChallenge = verifier }, oauth.ErrInvalidRequest},
		{"no method", func(r *oauth.CodeRequest) { r.CodeChallengeMethod = "" }, oauth.ErrInvalidRequest},
		{"no challenge", func(r *oauth.CodeRequest) { r.CodeChallenge = "" }, oauth.ErrInvalidRequest},
		{"short challenge", func(r *oauth.CodeRequest) { r.CodeChallenge = r.CodeChallenge[:42] }, oauth.ErrInvalidRequest},
		{"padded challenge", func(r *oauth.CodeRequest) { r.CodeChallenge += "=" }, oauth.ErrInvalidRequest},
		{"bad scope", func(r *oauth.CodeRequest) { r.Scope = "admin" }, oauth.ErrInvalidScope},
		{"bad resource", func(r *oauth.CodeRequest) { r.Resources = []string{"https://evil.example.com/mcp"} }, oauth.ErrInvalidTarget},
		{"no consent", func(r *oauth.CodeRequest) { r.UserID = f.newUser(t, "ben").ID }, oauth.ErrAccessDenied},
		{"missing user", func(r *oauth.CodeRequest) { r.UserID = 999 }, oauth.ErrAccessDenied},
	} {
		r := ok
		tc.edit(&r)
		if code, err := f.svc.IssueCode(f.ctx, r); !errors.Is(err, tc.want) || code != "" {
			t.Errorf("%s: %q, %v; want %v", tc.name, code, err, tc.want)
		}
	}
	code, err := f.svc.IssueCode(f.ctx, ok)
	if err != nil || len(code) < 40 {
		t.Fatalf("IssueCode = %q, %v", code, err)
	}
	if n := count(t, f, `SELECT COUNT(*) FROM oauth_codes WHERE code_hash = ? AND scope = 'decks'`, oauth.Hash(code)); n != 1 {
		t.Errorf("%d codes stored by digest", n)
	}
}

func TestExchangeCode(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)

	tok := f.tokens(t, c)
	if !strings.HasPrefix(tok.AccessToken, oauth.AccessTokenPrefix) || !strings.HasPrefix(tok.RefreshToken, oauth.RefreshTokenPrefix) ||
		tok.ExpiresIn != time.Hour || tok.Scope != "decks" || !slices.Equal(tok.Audience, []string{mcp, api}) {
		t.Fatalf("tokens %+v", tok)
	}
	if !f.lets(t, tok.AccessToken, mcp, c) || !f.lets(t, tok.AccessToken, api, c) {
		t.Error("the access token does not work")
	}
	for _, raw := range []string{tok.AccessToken, tok.RefreshToken} {
		if n := count(t, f, `SELECT COUNT(*) FROM oauth_tokens WHERE token_hash = ?`, oauth.Hash(raw)); n != 1 {
			t.Errorf("%d rows by the digest of %s…", n, raw[:4])
		}
		if n := count(t, f, `SELECT COUNT(*) FROM oauth_tokens WHERE token_hash = ?`, raw); n != 0 {
			t.Error("a raw token was stored")
		}
	}

	// The code is single use, also after a successful exchange.
	code := f.code(t, c)
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("reused code: %v", err)
	}

	other, _ := f.register(t, oauth.Metadata{TokenEndpointAuthMethod: "none"})
	if err := f.svc.Approve(f.ctx, f.user.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		auth     oauth.ClientAuth
		redirect string
		verifier string
		want     error
	}{
		{"wrong verifier", oauth.ClientAuth{ID: c.ID}, redirect, strings.Replace(verifier, "d", "e", 1), oauth.ErrInvalidGrant},
		{"no verifier", oauth.ClientAuth{ID: c.ID}, redirect, "", oauth.ErrInvalidGrant},
		{"challenge as verifier", oauth.ClientAuth{ID: c.ID}, redirect, challenge(verifier), oauth.ErrInvalidGrant},
		{"wrong redirect_uri", oauth.ClientAuth{ID: c.ID}, "http://127.0.0.1:33418/other", verifier, oauth.ErrInvalidGrant},
		{"no redirect_uri", oauth.ClientAuth{ID: c.ID}, "", verifier, oauth.ErrInvalidGrant},
		{"another client", oauth.ClientAuth{ID: other.ID}, redirect, verifier, oauth.ErrInvalidGrant},
		{"unknown client", oauth.ClientAuth{ID: "nope"}, redirect, verifier, oauth.ErrInvalidClient},
		{"public client with a secret", oauth.ClientAuth{ID: c.ID, Secret: "sss_x"}, redirect, verifier, oauth.ErrInvalidClient},
	} {
		code := f.code(t, c)
		if _, err := f.svc.ExchangeCode(f.ctx, tc.auth, code, tc.redirect, tc.verifier, nil); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
		// A failed exchange uses the code up.
		if errors.Is(tc.want, oauth.ErrInvalidGrant) {
			if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidGrant) {
				t.Errorf("%s: the code still works after the failure: %v", tc.name, err)
			}
		}
	}
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, "", redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("no code: %v", err)
	}

	// The resource parameters of the token request narrow the audience to
	// resources the code is for; another resource is invalid_target, and an
	// unknown one does not use the code up.
	narrowed, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, f.code(t, c), redirect, verifier, []string{mcp + "/"})
	if err != nil || !slices.Equal(narrowed.Audience, []string{mcp}) {
		t.Errorf("narrowed to the MCP server: %+v, %v", narrowed.Audience, err)
	} else if f.lets(t, narrowed.AccessToken, api, c) || !f.lets(t, narrowed.AccessToken, mcp, c) {
		t.Error("the narrowed token is not for the MCP server alone")
	}
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, f.code(t, c, mcp), redirect, verifier, []string{api}); !errors.Is(err, oauth.ErrInvalidTarget) {
		t.Errorf("a resource the code is not for: %v", err)
	}
	code = f.code(t, c)
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, []string{"https://elsewhere.example/mcp"}); !errors.Is(err, oauth.ErrInvalidTarget) {
		t.Errorf("an unknown resource: %v", err)
	}
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil); err != nil {
		t.Errorf("the code after an unknown resource: %v", err)
	}
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, "made-up", redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("unknown code: %v", err)
	}

	// A code lives for 10 minutes, to the millisecond.
	code = f.code(t, c)
	f.clock.advance(10*time.Minute - time.Millisecond)
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil); err != nil {
		t.Errorf("code just before expiry: %v", err)
	}
	code = f.code(t, c)
	f.clock.advance(10 * time.Minute)
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("expired code: %v", err)
	}
}

func TestConfidentialClient(t *testing.T) {
	f := newFixture(t)
	c, secret := f.register(t, oauth.Metadata{GrantTypes: []string{"authorization_code"}})
	if err := f.svc.Approve(f.ctx, f.user.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "sss_wrong", secret + "x", strings.ToUpper(secret)} {
		if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID, Secret: s}, f.code(t, c), redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidClient) {
			t.Errorf("secret %q: %v", s, err)
		}
	}
	tok, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID, Secret: secret}, f.code(t, c), redirect, verifier, nil)
	if err != nil || tok.AccessToken == "" {
		t.Fatalf("ExchangeCode with the secret = %+v, %v", tok, err)
	}
	// Without the refresh_token grant there is no refresh token, and no
	// refresh.
	if tok.RefreshToken != "" {
		t.Errorf("refresh token %q for a client without the grant", tok.RefreshToken)
	}
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID, Secret: secret}, "ssr_x"); !errors.Is(err, oauth.ErrUnauthorizedClient) {
		t.Errorf("Refresh without the grant: %v", err)
	}
}

func TestAccessTokenChecks(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)

	mcpOnly := f.tokens(t, c, mcp)
	if !f.lets(t, mcpOnly.AccessToken, mcp, c) {
		t.Error("an MCP token does not open /mcp")
	}
	for _, r := range []string{api, mcp + "/", publicURL, ""} {
		if f.lets(t, mcpOnly.AccessToken, r, c) {
			t.Errorf("an MCP token opens %q", r)
		}
	}
	apiOnly := f.tokens(t, c, api+"/")
	if f.lets(t, apiOnly.AccessToken, mcp, c) || !f.lets(t, apiOnly.AccessToken, api, c) {
		t.Error("an API token's audience is wrong")
	}

	tok := f.tokens(t, c)
	for _, raw := range []string{"", "ssa_", "ssa_made-up", tok.RefreshToken, strings.TrimPrefix(tok.AccessToken, "ssa_"), "ssp_" + strings.TrimPrefix(tok.AccessToken, "ssa_")} {
		if f.lets(t, raw, mcp, c) {
			t.Errorf("%q lets in", raw)
		}
	}
	// A refresh token with an access prefix is still a refresh token.
	if f.lets(t, "ssa_"+strings.TrimPrefix(tok.RefreshToken, "ssr_"), mcp, c) {
		t.Error("a re-prefixed refresh token lets in")
	}

	// An access token lives for an hour, to the millisecond.
	f.clock.advance(time.Hour - time.Millisecond)
	if !f.lets(t, tok.AccessToken, mcp, c) {
		t.Error("the access token died early")
	}
	f.clock.advance(time.Millisecond)
	if f.lets(t, tok.AccessToken, mcp, c) {
		t.Error("an expired access token lets in")
	}
}

func TestRefreshRotation(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)
	first := f.tokens(t, c, mcp)

	f.clock.advance(2 * time.Hour) // the access token is dead, the refresh token is not
	second, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, first.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh = %v", err)
	}
	if second.AccessToken == first.AccessToken || second.RefreshToken == first.RefreshToken || second.RefreshToken == "" ||
		second.Scope != "decks" || !slices.Equal(second.Audience, []string{mcp}) {
		t.Fatalf("refreshed %+v", second)
	}
	if !f.lets(t, second.AccessToken, mcp, c) || f.lets(t, second.AccessToken, api, c) {
		t.Error("the refreshed access token does not keep the audience")
	}
	// The old refresh token is gone.
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, first.RefreshToken); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("old refresh token: %v", err)
	}
	// Another client cannot use it, and does not burn it by trying.
	other, _ := f.register(t, oauth.Metadata{TokenEndpointAuthMethod: "none"})
	for _, raw := range []string{second.RefreshToken} {
		if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: other.ID}, raw); !errors.Is(err, oauth.ErrInvalidGrant) {
			t.Errorf("another client's refresh: %v", err)
		}
	}
	for _, raw := range []string{"", "ssr_made-up", second.AccessToken} {
		if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, raw); !errors.Is(err, oauth.ErrInvalidGrant) {
			t.Errorf("Refresh(%q): %v", raw, err)
		}
	}
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: "nope"}, second.RefreshToken); !errors.Is(err, oauth.ErrInvalidClient) {
		t.Errorf("unknown client: %v", err)
	}

	// A refresh token lives for 30 days.
	f.clock.advance(30*24*time.Hour - time.Millisecond)
	third, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, second.RefreshToken)
	if err != nil {
		t.Fatalf("refresh just before expiry: %v", err)
	}
	f.clock.advance(30 * 24 * time.Hour)
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, third.RefreshToken); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("expired refresh token: %v", err)
	}
}

func TestRevokeConsent(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)
	tok := f.tokens(t, c)
	pending := f.code(t, c)

	ben := f.newUser(t, "ben")
	if err := f.svc.RevokeConsent(f.ctx, ben.ID, c.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("revoking another user's consent: %v", err)
	}
	if err := f.svc.RevokeConsent(f.ctx, f.user.ID, "nope"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("revoking a missing consent: %v", err)
	}
	if !f.lets(t, tok.AccessToken, mcp, c) {
		t.Fatal("a failed revoke killed the token")
	}

	if err := f.svc.RevokeConsent(f.ctx, f.user.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if f.lets(t, tok.AccessToken, mcp, c) {
		t.Error("the access token works after the revoke")
	}
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, tok.RefreshToken); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("refresh after the revoke: %v", err)
	}
	if _, err := f.svc.ExchangeCode(f.ctx, oauth.ClientAuth{ID: c.ID}, pending, redirect, verifier, nil); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("a code from before the revoke: %v", err)
	}
	if err := f.svc.RevokeConsent(f.ctx, f.user.ID, c.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("second revoke: %v", err)
	}
	if _, err := f.svc.IssueCode(f.ctx, oauth.CodeRequest{ClientID: c.ID, UserID: f.user.ID, RedirectURI: redirect, CodeChallenge: challenge(verifier), CodeChallengeMethod: "S256"}); !errors.Is(err, oauth.ErrAccessDenied) {
		t.Errorf("a code after the revoke: %v", err)
	}
	// Approving again works, with fresh tokens only.
	if err := f.svc.Approve(f.ctx, f.user.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if f.lets(t, tok.AccessToken, mcp, c) {
		t.Error("an old token came back with the new consent")
	}
	if !f.lets(t, f.tokens(t, c).AccessToken, mcp, c) {
		t.Error("a new token does not work")
	}
}

func TestDeletedUserLosesTokens(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)
	tok := f.tokens(t, c)
	if err := f.store.DeleteUser(f.ctx, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if f.lets(t, tok.AccessToken, mcp, c) {
		t.Error("a deleted user's token lets in")
	}
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, tok.RefreshToken); !errors.Is(err, oauth.ErrInvalidGrant) {
		t.Errorf("a deleted user's refresh: %v", err)
	}
	if err := f.svc.Approve(f.ctx, f.user.ID, c.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("Approve for a deleted user: %v", err)
	}
}

func TestListConsents(t *testing.T) {
	f := newFixture(t)
	if got, err := f.svc.ListConsents(f.ctx, f.user.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ListConsents of none = %#v, %v", got, err)
	}
	a, _ := f.register(t, oauth.Metadata{ClientName: "A", TokenEndpointAuthMethod: "none"})
	b, _ := f.register(t, oauth.Metadata{ClientName: "B", TokenEndpointAuthMethod: "none"})
	approve := func(u identity.User, c oauth.Client) {
		t.Helper()
		if err := f.svc.Approve(f.ctx, u.ID, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	t0 := f.clock.now()
	approve(f.user, a)
	f.clock.advance(time.Minute)
	approve(f.user, b)
	approve(f.newUser(t, "ben"), a)
	want := []oauth.Consent{{ClientID: b.ID, ClientName: "B", ApprovedAt: t0.Add(time.Minute)}, {ClientID: a.ID, ClientName: "A", ApprovedAt: t0}}
	if got, err := f.svc.ListConsents(f.ctx, f.user.ID); err != nil || !slices.Equal(got, want) {
		t.Errorf("ListConsents = %+v, %v; want %+v", got, err, want)
	}
	// Approving again moves the client to the top.
	f.clock.advance(time.Minute)
	approve(f.user, a)
	if got, _ := f.svc.ListConsents(f.ctx, f.user.ID); len(got) != 2 || got[0].ClientID != a.ID || !got[0].ApprovedAt.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("after approving A again: %+v", got)
	}
	if err := f.svc.Approve(f.ctx, f.user.ID, "nope"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("Approve of a missing client: %v", err)
	}
}

func TestDeleteExpired(t *testing.T) {
	f := newFixture(t)
	c := f.publicClient(t)
	unused, _ := f.register(t, oauth.Metadata{TokenEndpointAuthMethod: "none"})
	tok := f.tokens(t, c)
	_ = f.code(t, c)

	if n, err := f.svc.DeleteExpired(f.ctx); err != nil || n != 0 {
		t.Fatalf("DeleteExpired with nothing expired = %d, %v", n, err)
	}
	// After an hour the code and the access token are gone; the refresh
	// token and the unused client (registered under a day ago) stay.
	f.clock.advance(time.Hour)
	if n, err := f.svc.DeleteExpired(f.ctx); err != nil || n != 2 {
		t.Errorf("DeleteExpired after an hour = %d, %v; want 2", n, err)
	}
	if n := count(t, f, `SELECT COUNT(*) FROM oauth_codes`); n != 0 {
		t.Errorf("%d codes left", n)
	}
	if n := count(t, f, `SELECT COUNT(*) FROM oauth_tokens WHERE kind = 'refresh'`); n != 1 {
		t.Errorf("%d refresh tokens left", n)
	}
	// After a day the client nobody approved goes; the approved one stays.
	f.clock.advance(23 * time.Hour)
	if n, err := f.svc.DeleteExpired(f.ctx); err != nil || n != 1 {
		t.Errorf("DeleteExpired after a day = %d, %v; want 1", n, err)
	}
	if _, err := f.svc.Client(f.ctx, unused.ID); !errors.Is(err, oauth.ErrInvalidClient) {
		t.Errorf("the unused client is still there: %v", err)
	}
	if _, err := f.svc.Client(f.ctx, c.ID); err != nil {
		t.Errorf("the approved client went: %v", err)
	}
	if _, err := f.svc.Refresh(f.ctx, oauth.ClientAuth{ID: c.ID}, tok.RefreshToken); err != nil {
		t.Errorf("the refresh token went: %v", err)
	}
	// Once its last consent is revoked, an old client goes too, and a
	// refresh token goes when it expires.
	if err := f.svc.RevokeConsent(f.ctx, f.user.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := f.svc.DeleteExpired(f.ctx); err != nil || n != 1 {
		t.Errorf("DeleteExpired after the revoke = %d, %v; want 1", n, err)
	}
	for _, table := range []string{"oauth_clients", "oauth_consents", "oauth_codes", "oauth_tokens"} {
		if n := count(t, f, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
}
