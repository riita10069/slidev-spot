package appserver

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"
)

type listedClient struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ApprovedAt string `json:"approvedAt"`
}

func (f *apiFixture) clients(session string) []listedClient {
	f.t.Helper()
	r := f.send("GET", "/api/oauth/clients", nil, session)
	want(f.t, r, http.StatusOK, "")
	var out struct {
		Clients []listedClient `json:"clients"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || out.Clients == nil {
		f.t.Fatalf("clients = %s (%v)", r.body, err)
	}
	return out.Clients
}

// approvedClient registers a public client of the name and approves it as
// the session's user, returning its access token for /mcp and /api.
func (f *apiFixture) approvedClient(session, name string) (string, oauthClient) {
	f.t.Helper()
	c := f.register(name, "none", nil)
	p := newPKCE()
	code := f.approve(session, c, p, "s")
	r, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(f.t, r, tok)
	return tok.AccessToken, c
}

func TestOAuthClients(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "alice", "alice-password", "user")
	f.createUser(admin, "bob", "bob-password", "user")
	alice := f.signIn("alice", "alice-password")
	bob := f.signIn("bob", "bob-password")
	ping := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

	want(t, f.send("GET", "/api/oauth/clients", nil, alice), http.StatusOK, `{"clients":[]}`)

	before := time.Now().Add(-time.Second)
	claudeTok, claude := f.approvedClient(alice, "Claude")
	playbookTok, playbook := f.approvedClient(alice, "formica-playbook")
	bobTok, bobs := f.approvedClient(bob, "Bob's agent")

	// The caller's own, the latest approved first, with RFC 3339 UTC times.
	list := f.clients(alice)
	if len(list) != 2 || list[0].ID != playbook.ID || list[0].Name != "formica-playbook" ||
		list[1].ID != claude.ID || list[1].Name != "Claude" {
		t.Fatalf("alice's clients = %+v", list)
	}
	for _, c := range list {
		at, err := time.Parse(time.RFC3339, c.ApprovedAt)
		if err != nil || at.Location() != time.UTC || at.Before(before) || at.After(time.Now().Add(time.Second)) {
			t.Errorf("approvedAt = %q (%v)", c.ApprovedAt, err)
		}
	}
	if got := f.clients(bob); len(got) != 1 || got[0].ID != bobs.ID {
		t.Errorf("bob's clients = %+v", got)
	}

	// Another user's client, a missing one and an empty-looking one are the
	// same 404, and nothing changes.
	notFound := errBody("not_found")
	for _, id := range []string{bobs.ID, "no-such-client", url.PathEscape("a/b"), "%20"} {
		want(t, f.send("DELETE", "/api/oauth/clients/"+id, nil, alice), http.StatusNotFound, notFound)
	}
	if r := f.mcpPost(ping, bobTok, nil); r.status != http.StatusOK {
		t.Errorf("bob's token after alice's tries = %d %s", r.status, r.body)
	}

	// The write checks: a page on another origin, or a body that is not
	// JSON, cannot revoke with the cookie.
	r := f.sendWith("DELETE", "/api/oauth/clients/"+claude.ID, nil, alice, map[string]string{"Origin": "https://evil.example"})
	want(t, r, http.StatusForbidden, "")
	r = f.sendBody("DELETE", "/api/oauth/clients/"+claude.ID, "text/plain", "x", alice, map[string]string{"Origin": f.base})
	want(t, r, http.StatusForbidden, errBody("forbidden"))
	// Signed out: the same 401 as for any route.
	want(t, f.send("GET", "/api/oauth/clients", nil, ""), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.send("DELETE", "/api/oauth/clients/"+claude.ID, nil, ""), http.StatusUnauthorized, errBody("unauthenticated"))

	// An OAuth token can neither list nor revoke, not even its own client.
	for _, tt := range []struct{ method, path string }{
		{"GET", "/api/oauth/clients"},
		{"DELETE", "/api/oauth/clients/" + claude.ID},
		{"DELETE", "/api/oauth/clients/" + playbook.ID},
	} {
		want(t, f.bearer(tt.method, tt.path, nil, claudeTok), http.StatusForbidden, errBody("forbidden"))
	}
	if len(f.clients(alice)) != 2 {
		t.Fatal("an OAuth token revoked a client")
	}

	// Revoke: 204, gone from the list, and its token is refused on the next
	// request, on /mcp and on /api alike; the other client keeps working.
	if r := f.mcpPost(ping, playbookTok, nil); r.status != http.StatusOK {
		t.Fatalf("playbook token before the revoke = %d %s", r.status, r.body)
	}
	want(t, f.send("DELETE", "/api/oauth/clients/"+playbook.ID, nil, alice), http.StatusNoContent, "")
	if got := f.clients(alice); len(got) != 1 || got[0].ID != claude.ID {
		t.Errorf("after the revoke = %+v", got)
	}
	if r := f.mcpPost(ping, playbookTok, nil); r.status != http.StatusUnauthorized ||
		r.header.Get("WWW-Authenticate") != mcpChallenge+`, error="invalid_token"` {
		t.Errorf("revoked token on /mcp = %d %q %s", r.status, r.header.Get("WWW-Authenticate"), r.body)
	}
	wantInvalidToken(t, f.bearer("GET", "/api/decks", nil, playbookTok))
	if r := f.mcpPost(ping, claudeTok, nil); r.status != http.StatusOK {
		t.Errorf("the other client's token = %d %s", r.status, r.body)
	}
	// Twice is 404.
	want(t, f.send("DELETE", "/api/oauth/clients/"+playbook.ID, nil, alice), http.StatusNotFound, notFound)

	// A personal API token, the user's own credential like the session,
	// may manage the clients too.
	cli := f.createToken(alice, "cli").Token
	want(t, f.bearer("DELETE", "/api/oauth/clients/"+claude.ID, nil, cli), http.StatusNoContent, "")
	want(t, f.send("GET", "/api/oauth/clients", nil, alice), http.StatusOK, `{"clients":[]}`)
}

// Without the OAuth service nobody has clients.
func TestOAuthClientsWithoutOAuth(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	f.h = New(Options{UI: ui, Ready: ready(true), Ping: f.store.Ping, Users: f.users, Decks: f.decks,
		PublicURL: appURL, DecksURL: decksURL, Grants: f.grants})
	admin := f.signIn(adminName, adminPassword)
	want(t, f.send("GET", "/api/oauth/clients", nil, admin), http.StatusOK, `{"clients":[]}`)
	want(t, f.send("DELETE", "/api/oauth/clients/x", nil, admin), http.StatusNotFound, errBody("not_found"))
}
