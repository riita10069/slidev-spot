package appserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

// oauthToken walks the authorization of a new public client as the
// session's user and returns its access token and the client; with
// resource set, the token is asked for that resource only.
func (f *apiFixture) oauthToken(session, resource string) (string, oauthClient) {
	f.t.Helper()
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	code := f.approve(session, c, p, "s")
	form := codeForm(c, code, p.verifier)
	if resource != "" {
		form.Set("resource", resource)
	}
	r, tok := f.token(form, nil)
	wantTokens(f.t, r, tok)
	return tok.AccessToken, c
}

func TestOAuthMetadata(t *testing.T) {
	for _, publicURL := range []string{appURL, appURL + "/"} {
		f := newAPIFixture(t, publicURL, nil)
		f.base = appURL // requests go to the origin, without the slash
		server := map[string]any{
			"issuer":                                appURL,
			"authorization_endpoint":                appURL + "/oauth/authorize",
			"token_endpoint":                        appURL + "/oauth/token",
			"registration_endpoint":                 appURL + "/oauth/register",
			"response_types_supported":              []any{"code"},
			"grant_types_supported":                 []any{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":      []any{"S256"},
			"token_endpoint_auth_methods_supported": []any{"none", "client_secret_post", "client_secret_basic"},
			"scopes_supported":                      []any{"decks"},
		}
		resource := map[string]any{
			"resource":                 appURL + "/mcp",
			"authorization_servers":    []any{appURL},
			"scopes_supported":         []any{"decks"},
			"bearer_methods_supported": []any{"header"},
		}
		session := f.signIn(adminName, adminPassword)
		for _, tt := range []struct {
			path string
			want map[string]any
		}{
			{"/.well-known/oauth-authorization-server", server},
			{"/.well-known/oauth-protected-resource", resource},
			{"/.well-known/oauth-protected-resource/mcp", resource},
		} {
			// The same document signed out and signed in.
			for _, s := range []string{"", session} {
				r := f.sendWith("GET", tt.path, nil, s, nil)
				if r.status != http.StatusOK {
					t.Fatalf("%s %s = %d %s", publicURL, tt.path, r.status, r.body)
				}
				var got map[string]any
				if err := json.Unmarshal([]byte(r.body), &got); err != nil {
					t.Fatalf("%s body %q: %v", tt.path, r.body, err)
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("%s (PUBLIC_URL %s) = %v, want %v", tt.path, publicURL, got, tt.want)
				}
				h := r.header
				if h.Get("Content-Type") != "application/json" || h.Get("Cache-Control") != "public, max-age=300" ||
					h.Get("X-Content-Type-Options") != "nosniff" || len(h.Values("Set-Cookie")) != 0 {
					t.Errorf("%s headers = %v", tt.path, h)
				}
			}
			if r := f.sendWith("HEAD", tt.path, nil, "", nil); r.status != http.StatusOK ||
				r.header.Get("Content-Type") != "application/json" {
				t.Errorf("HEAD %s = %d %v", tt.path, r.status, r.header)
			}
		}
		// Everything else under /.well-known stays a plain 404.
		for _, p := range []string{
			"/.well-known", "/.well-known/", "/.well-known/openid-configuration",
			"/.well-known/oauth-authorization-server/", "/.well-known/oauth-protected-resource/api",
			"/.well-known/OAuth-Authorization-Server", "/.well-known/oauth-protected-resource/mcp/x",
		} {
			if r := f.sendWith("GET", p, nil, "", nil); r.status != http.StatusNotFound || r.header.Get("Location") != "" {
				t.Errorf("GET %s = %d %v, want a plain 404", p, r.status, r.header)
			}
		}
	}
}

// Without the OAuth service there is no metadata either.
func TestNoOAuthNoMetadata(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	h := New(Options{UI: ui, Ready: ready(true), Ping: f.store.Ping, Users: f.users, Decks: f.decks,
		PublicURL: appURL, DecksURL: decksURL, Grants: f.grants})
	for _, p := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource"} {
		f.h = h
		if r := f.sendWith("GET", p, nil, "", nil); r.status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, r.status)
		}
	}
}

func TestOAuthTokenOnTheAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	tok, _ := f.oauthToken(admin, "")

	// The deck routes: list, publish, read, change the visibility, links.
	want(t, f.bearer("GET", "/api/decks", nil, tok), http.StatusOK, "")
	r := f.publish(tok, deckForm(t, "agent-talk", "# Agent talk")...)
	want(t, r, http.StatusCreated, "")
	d := decodeDeck(t, r)
	if !d.Owner {
		t.Errorf("the token's deck is not its user's: %s", r.body)
	}
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, tok), http.StatusOK, "")
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "signed_in"}, tok), http.StatusOK, "")
	want(t, f.bearer("POST", "/api/decks/"+d.ID+"/links", map[string]any{}, tok), http.StatusCreated, "")
	want(t, f.bearer("GET", "/api/decks/no-such-deck", nil, tok), http.StatusNotFound, errBody("not_found"))
	// The session sees what the token published.
	if list := decodeDecks(t, f.send("GET", "/api/decks", nil, admin)); len(list) != 1 || list[0].ID != d.ID {
		t.Errorf("the admin's decks = %v", deckIDs(list))
	}

	// The token acts as the admin, with the role of a user.
	r = f.bearer("GET", "/api/me", nil, tok)
	want(t, r, http.StatusOK, "")
	var me struct {
		Username, Role string
	}
	if err := json.Unmarshal([]byte(r.body), &me); err != nil || me.Username != adminName || me.Role != "user" {
		t.Errorf("/api/me = %s, want %s with role user", r.body, adminName)
	}
	want(t, f.bearer("GET", "/api/me/groups", nil, tok), http.StatusOK, "")

	// Everything else is the same 403, admin routes, tokens and unknown
	// paths alike.
	forbidden := errBody("forbidden")
	for _, tt := range []struct{ method, path string }{
		{"GET", "/api/tokens"},
		{"POST", "/api/tokens"},
		{"DELETE", "/api/tokens/1"},
		{"GET", "/api/admin/users"},
		{"POST", "/api/admin/users"},
		{"DELETE", "/api/admin/users/1"},
		{"GET", "/api/admin/groups"},
		{"GET", "/api/oauth/clients"},
		{"DELETE", "/api/oauth/clients/x"},
		{"GET", "/api/mcp-clients"},
		{"DELETE", "/api/mcp-clients/x"},
		{"GET", "/api/no-such-route"},
		{"GET", "/api"},
		{"GET", "/api/"},
		{"DELETE", "/api/decks"},
		{"DELETE", "/api/decks/" + d.ID},
		{"DELETE", "/api/decks/" + missingDeck},
		{"POST", "/api/me"},
		{"GET", "/api/me/tokens"},
		{"GET", "/api/decks/../tokens"},
		{"GET", "/api/decks//x"},
	} {
		in := any(nil)
		if tt.method == "POST" {
			in = map[string]string{"username": "eve", "password": "eve-password", "role": "admin", "name": "x"}
		}
		r := f.bearer(tt.method, tt.path, in, tok)
		want(t, r, http.StatusForbidden, forbidden)
	}
	// Nothing was made: no user, no token.
	if list := f.send("GET", "/api/admin/users", nil, admin); list.status != http.StatusOK || strings.Contains(list.body, "eve") {
		t.Errorf("users = %s", list.body)
	}
	want(t, f.send("GET", "/api/tokens", nil, admin), http.StatusOK, `{"tokens":[]}`)
	// Nor was the deck deleted.
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, tok), http.StatusOK, "")
}

func TestOAuthTokenForMCPOnlyIsRefusedOnTheAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	tok, _ := f.oauthToken(admin, appURL+"/mcp")
	for _, p := range []string{"/api/decks", "/api/me", "/api/tokens", "/api/admin/users"} {
		wantInvalidToken(t, f.bearer("GET", p, nil, tok))
	}
	// And the refresh token is no access token.
	wantInvalidToken(t, f.bearer("GET", "/api/decks", nil, "sso_not-a-token"))
}

func TestOAuthTokenExpiredOrRevoked(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "alice", "alice-password", "user")
	alice := f.signIn("alice", "alice-password")

	// Revoked: the user takes the client's consent away.
	revoked, c := f.oauthToken(alice, "")
	want(t, f.bearer("GET", "/api/decks", nil, revoked), http.StatusOK, "")
	if err := f.oauth.RevokeConsent(context.Background(), f.meID(alice), c.ID); err != nil {
		t.Fatal(err)
	}
	wantInvalidToken(t, f.bearer("GET", "/api/decks", nil, revoked))

	// Expired: the token's hour is over.
	expired, _ := f.oauthToken(alice, "")
	want(t, f.bearer("GET", "/api/decks", nil, expired), http.StatusOK, "")
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE oauth_tokens SET expires_at = 0 WHERE kind = 'access'`); err != nil {
		t.Fatal(err)
	}
	wantInvalidToken(t, f.bearer("GET", "/api/decks", nil, expired))
	wantInvalidToken(t, f.bearer("GET", "/api/me", nil, expired))
	wantInvalidToken(t, f.bearer("GET", "/api/tokens", nil, expired))

	// A deleted user's token works for nothing.
	gone, _ := f.oauthToken(alice, "")
	want(t, f.send("DELETE", "/api/admin/users/"+itoa(f.meID(alice)), nil, admin), http.StatusNoContent, "")
	wantInvalidToken(t, f.bearer("GET", "/api/decks", nil, gone))
}
