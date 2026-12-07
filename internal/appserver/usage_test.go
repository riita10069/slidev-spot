package appserver

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/usage"
)

// fakeUsage is a usage.Repository that keeps the counts in memory, by
// "kind/entry", or that fails every write when err is set.
type fakeUsage struct {
	mu     sync.Mutex
	counts map[string]int64
	err    error
}

func (u *fakeUsage) AddOperation(_ context.Context, _, kind, entry string, n int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.err != nil {
		return u.err
	}
	if u.counts == nil {
		u.counts = map[string]int64{}
	}
	u.counts[kind+"/"+entry] += n
	return nil
}

func (u *fakeUsage) OperationCounts(context.Context, string, string) ([]usage.Count, error) {
	return nil, nil
}

// counter serves the fixture again with a recorder over a fakeUsage.
type counter struct {
	t    *testing.T
	repo *fakeUsage
	rec  *usage.Recorder
}

// countUsage makes f count into a new fakeUsage that fails with err when
// it is not nil, logging to log (discarded when nil).
func (f *apiFixture) countUsage(err error, log *slog.Logger) *counter {
	f.t.Helper()
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	c := &counter{t: f.t, repo: &fakeUsage{err: err}}
	c.rec = usage.NewRecorder(c.repo, time.Now, log)
	f.t.Cleanup(c.rec.Close)
	f.opts.Usage = c.rec
	f.h = New(f.opts)
	return c
}

// counts waits for the recorder to write what it queued and returns the
// counts.
func (c *counter) counts() map[string]int64 {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.rec.Flush(ctx); err != nil {
		c.t.Fatal(err)
	}
	c.repo.mu.Lock()
	defer c.repo.mu.Unlock()
	return maps.Clone(c.repo.counts)
}

// want fails unless the counts are exactly w (nil or empty for none).
func (c *counter) want(step string, w map[string]int64) {
	c.t.Helper()
	got := c.counts()
	if len(got) == 0 && len(w) == 0 {
		return
	}
	if !maps.Equal(got, w) {
		c.t.Fatalf("%s: counts = %v, want %v", step, got, w)
	}
}

// SC-002: the entry point is the credential that was checked: an API
// token is the CLI, an OAuth access token for the API or a call to /mcp
// is MCP, and a session cookie (or none) is the screen. Each counted
// operation is counted once, when it succeeded; reads are not counted.
func TestUsageEntryPoints(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.countUsage(nil, nil)
	alice, _, aliceSession := f.usersWithTokens()
	apiToken, _ := f.oauthToken(aliceSession, f.oauth.APIResource())
	mcpToken, _ := f.oauthToken(aliceSession, f.oauth.MCPResource())
	c.want("signing in and making tokens", nil)

	// Publishing: the CLI's token, then the OAuth token, then the cookie
	// from the app's page.
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	c.want("publish with an API token", map[string]int64{"publish_new/cli": 1})
	want(t, f.publish(apiToken, deckForm(t, "talk", pagesOfThree)...), http.StatusOK, "")
	body, ct := form(t, deckForm(t, "talk", pagesOfThree)...)
	want(t, f.raw("POST", "/api/decks", body, map[string]string{"Origin": appURL, "Content-Type": ct}, aliceSession), http.StatusOK, "")
	want(t, f.publish(apiToken, deckForm(t, "other", "# Other")...), http.StatusCreated, "")
	got := map[string]int64{"publish_new/cli": 1, "publish_version/mcp": 1, "publish_version/screen": 1, "publish_new/mcp": 1}
	c.want("publish through each entry", got)

	// Searching, with q or tag, through each entry; listing is not
	// counted.
	want(t, f.bearer("GET", "/api/decks?q=One", nil, alice), http.StatusOK, "")
	want(t, f.bearer("GET", "/api/decks?tag=x", nil, apiToken), http.StatusOK, "")
	want(t, f.send("GET", "/api/decks?q=One", nil, aliceSession), http.StatusOK, "")
	want(t, f.bearer("GET", "/api/decks", nil, alice), http.StatusOK, "")
	want(t, f.send("GET", "/api/decks", nil, aliceSession), http.StatusOK, "")
	got["search/cli"], got["search/mcp"], got["search/screen"] = 1, 1, 1
	c.want("search through each entry", got)

	// An API token sent with the cookie is the CLI: the cookie is
	// ignored, and no header names the entry.
	want(t, f.sendWith("GET", "/api/decks?q=One", nil, aliceSession,
		map[string]string{"Authorization": "Bearer " + alice, "Origin": appURL}), http.StatusOK, "")
	got["search/cli"]++
	c.want("token with a cookie", got)

	// Visibility, share links and restoring.
	vis := map[string]any{"level": "signed_in", "groups": []int64{}}
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", vis, alice), http.StatusOK, "")
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", vis, apiToken), http.StatusOK, "")
	want(t, f.send("PUT", "/api/decks/"+d.ID+"/visibility", vis, aliceSession), http.StatusOK, "")
	l := f.link(apiToken, d.ID, nil)
	want(t, f.send("DELETE", "/api/decks/"+d.ID+"/links/"+strconv.FormatInt(l.ID, 10), nil, aliceSession), http.StatusNoContent, "")
	want(t, f.bearer("POST", "/api/decks/"+d.ID+"/rollback", map[string]any{"version": 1}, alice), http.StatusCreated, "")
	got["visibility/cli"], got["visibility/mcp"], got["visibility/screen"] = 1, 2, 2
	got["restore/cli"] = 1
	c.want("visibility, links and restore", got)

	// Reads are not counted: the deck, its versions, stats, visibility,
	// links, the profile, tokens and administration.
	for _, p := range []string{"/api/decks/" + d.ID, "/api/decks/" + d.ID + "/versions", "/api/decks/" + d.ID + "/versions/1",
		"/api/decks/" + d.ID + "/stats", "/api/decks/" + d.ID + "/visibility", "/api/decks/" + d.ID + "/links", "/api/me", "/api/me/groups"} {
		want(t, f.bearer("GET", p, nil, alice), http.StatusOK, "")
		want(t, f.bearer("GET", p, nil, apiToken), http.StatusOK, "")
		want(t, f.send("GET", p, nil, aliceSession), http.StatusOK, "")
	}
	want(t, f.send("GET", "/api/tokens", nil, aliceSession), http.StatusOK, "")
	want(t, f.send("GET", "/api/admin/users", nil, f.signIn(adminName, adminPassword)), http.StatusOK, "")
	c.want("reads", got)

	// /mcp is MCP.
	if r := f.tool(mcpToken, "search_decks", map[string]any{"query": "One"}); r.IsError {
		t.Fatalf("search_decks = %s", r.raw)
	}
	if r := f.tool(mcpToken, "read_deck", map[string]any{"deck_id": d.ID}); r.IsError {
		t.Fatalf("read_deck = %s", r.raw)
	}
	if r := f.tool(mcpToken, "set_visibility", map[string]any{"deck_id": d.ID, "level": "public"}); r.IsError {
		t.Fatalf("set_visibility = %s", r.raw)
	}
	got["search/mcp"]++
	got["open/mcp"]++
	got["visibility/mcp"]++
	c.want("/mcp", got)

	// Opens are counted where the view is recorded, under the screen,
	// whatever opened the deck: the deck's page, signed in or out, and a
	// share link.
	f.openView(viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession)), aliceSession)
	f.openView(viewKeyOf(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice)), "")
	token := linkToken(t, f.link(alice, d.ID, nil))
	r := f.sendWith("POST", "/api/views", map[string]any{"key": viewKeyOf(t, f.sendWith("GET", "/api/shared/"+token, nil, "", nil))}, "",
		map[string]string{"Origin": appURL, "Authorization": "Bearer " + apiToken})
	want(t, r, http.StatusNoContent, "")
	got["open/screen"] = 3
	got["visibility/cli"]++
	c.want("views", got)
	// Deleting: the cookie from the app's page, then the CLI's token. An
	// OAuth token for the API may not delete, so MCP has none.
	gone := decodeDeck(t, f.publish(alice, deckForm(t, "gone", "# Gone")...))
	got["publish_new/cli"]++
	want(t, f.bearer("DELETE", "/api/decks/"+gone.ID, nil, apiToken), http.StatusForbidden, errBody("forbidden"))
	want(t, f.send("DELETE", "/api/decks/"+d.ID, nil, aliceSession), http.StatusNoContent, "")
	want(t, f.bearer("DELETE", "/api/decks/"+gone.ID, nil, alice), http.StatusNoContent, "")
	got["delete/screen"], got["delete/cli"] = 1, 1
	c.want("delete", got)
}

// SC-006: what is refused or fails is not counted.
func TestUsageNotCountedOnFailure(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	bobSession := f.signIn("bob", "bob-password")
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "signed_in"}, alice), http.StatusOK, "")
	hidden := decodeDeck(t, f.publish(alice, deckForm(t, "hidden", pagesOfThree)...))
	revoked := f.createToken(aliceSession, "old")
	want(t, f.send("DELETE", "/api/tokens/"+strconv.FormatInt(revoked.ID, 10), nil, aliceSession), http.StatusNoContent, "")
	bobMCP, _ := f.oauthToken(bobSession, f.oauth.MCPResource())
	bobAPI, _ := f.oauthToken(bobSession, f.oauth.APIResource())
	aliceAPI, _ := f.oauthToken(aliceSession, f.oauth.APIResource())
	adminSession := f.signIn(adminName, adminPassword)
	adminToken := f.createToken(adminSession, "cli").Token
	used := viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, bobSession))
	f.openView(used, bobSession)
	gone := viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, bobSession))
	c := f.countUsage(nil, nil)

	// A publish with a revoked token, or a token for /mcp only.
	wantInvalidToken(t, f.publish(revoked.Token, deckForm(t, "talk", pagesOfThree)...))
	wantInvalidToken(t, f.publish(bobMCP, deckForm(t, "talk", pagesOfThree)...))
	// A publish that is not complete, or too large a query.
	want(t, f.publish(alice, field("name", "talk")), http.StatusBadRequest, "")
	want(t, f.bearer("GET", "/api/decks?q="+strings.Repeat("a", maxQueryBytes+1), nil, alice), http.StatusBadRequest, "")
	// Someone else's deck, a missing one, and what is not valid.
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "public"}, bob), http.StatusNotFound, "")
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "everyone"}, alice), http.StatusBadRequest, "")
	want(t, f.bearer("PUT", "/api/decks/nope/visibility", map[string]any{"level": "public"}, bobAPI), http.StatusNotFound, "")
	want(t, f.bearer("POST", "/api/decks/"+d.ID+"/rollback", map[string]any{"version": 9}, alice), http.StatusBadRequest, "")
	want(t, f.bearer("POST", "/api/decks/"+d.ID+"/rollback", map[string]any{"version": 1}, bob), http.StatusNotFound, "")
	want(t, f.bearer("POST", "/api/decks/"+d.ID+"/links", map[string]any{"expiresIn": 1}, alice), http.StatusBadRequest, "")
	want(t, f.bearer("POST", "/api/decks/"+d.ID+"/links", nil, bob), http.StatusNotFound, "")
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/999", nil, alice), http.StatusNotFound, "")
	// A view key already used, one whose viewer may no longer see the
	// deck, and one that is not a key.
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "private"}, alice), http.StatusOK, "")
	c.want("setup", map[string]int64{"visibility/cli": 1})
	c.repo.mu.Lock()
	c.repo.counts = nil
	c.repo.mu.Unlock()
	for _, key := range []string{used, gone, "not-a-key"} {
		want(t, f.send("POST", "/api/views", map[string]any{"key": key}, bobSession), http.StatusNotFound, errBody("not_found"))
	}
	want(t, f.send("POST", "/api/views", map[string]any{}, ""), http.StatusBadRequest, "")
	// MCP: a hidden deck, someone else's deck, an unknown tool and a bad
	// token.
	wantToolError(t, f.tool(bobMCP, "read_deck", map[string]any{"deck_id": hidden.ID}), "No deck with this deck_id was found. Check the id, or use search_decks to find the deck_id of a deck you can see.")
	if r := f.tool(bobMCP, "set_visibility", map[string]any{"deck_id": hidden.ID, "level": "public"}); !r.IsError {
		t.Fatalf("set_visibility of a hidden deck = %s", r.raw)
	}
	if r := f.tool(bobMCP, "search_decks", map[string]any{}); !r.IsError {
		t.Fatalf("search_decks without a query = %s", r.raw)
	}
	if r := f.rpc(bobMCP, "tools/call", map[string]any{"name": "delete_deck", "arguments": map[string]any{}}); r.Error == nil {
		t.Fatalf("unknown tool = %s", r.Result)
	}
	want(t, f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_decks","arguments":{"query":"One"}}}`, bobAPI, nil), http.StatusUnauthorized, "")
	// A delete by anyone but the owner, of a missing deck, with an OAuth
	// token, signed out, or from another page.
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID, nil, bob), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("DELETE", "/api/decks/"+d.ID, nil, bobSession), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("DELETE", "/api/decks/"+d.ID, nil, adminSession), http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID, nil, adminToken), http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("DELETE", "/api/decks/"+missingDeck, nil, alice), http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID, nil, aliceAPI), http.StatusForbidden, errBody("forbidden"))
	want(t, f.send("DELETE", "/api/decks/"+d.ID, nil, ""), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.sendWith("DELETE", "/api/decks/"+d.ID, nil, aliceSession, map[string]string{"Origin": "https://evil.example"}), http.StatusForbidden, "")
	c.want("failures", nil)
}

// SC-007: a store that cannot keep the counts changes nothing in the
// replies: not their status, not their body.
func TestUsageFailureLeavesRepliesAlone(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	var logs bytes.Buffer
	failing := errors.New("the disk is full")

	// Without counting, then with a store that fails every count: the same
	// publish and the same view answer the same.
	type pair struct{ publish, list, views reply }
	run := func(name string) pair {
		var p pair
		p.publish = f.publish(alice, deckForm(t, name, pagesOfThree)...)
		p.list = f.bearer("GET", "/api/decks", nil, alice)
		p.views = f.send("POST", "/api/views", map[string]any{"key": viewKeyOf(t, f.send("GET", "/api/decks/"+decodeDeck(t, p.publish).ID, nil, aliceSession))}, aliceSession)
		return p
	}
	before := run("before")
	c := f.countUsage(failing, slog.New(slog.NewTextHandler(&logs, nil)))
	after := run("after")
	again := f.publish(alice, deckForm(t, "after", pagesOfThree)...)
	c.want("failing store", nil)
	if !strings.Contains(logs.String(), "usage: cannot write operation count") || !strings.Contains(logs.String(), failing.Error()) {
		t.Fatalf("log = %s, want the failed writes", logs.String())
	}
	// The log names the kind and the entry, never the deck.
	if d := decodeDeck(t, after.publish); strings.Contains(logs.String(), d.ID) || strings.Contains(logs.String(), "One") {
		t.Errorf("log names the deck: %s", logs.String())
	}

	for _, r := range []struct {
		name          string
		before, after reply
		status        int
	}{
		{"publish", before.publish, after.publish, http.StatusCreated},
		{"views", before.views, after.views, http.StatusNoContent},
	} {
		if r.before.status != r.status || r.after.status != r.status {
			t.Errorf("%s: status %d before, %d after, want %d", r.name, r.before.status, r.after.status, r.status)
		}
		if !maps.EqualFunc(r.before.header, r.after.header, func(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }) {
			t.Errorf("%s: headers %v before, %v after", r.name, r.before.header, r.after.header)
		}
	}
	if before.views.body != "" || after.views.body != "" {
		t.Errorf("views body %q before, %q after, want none", before.views.body, after.views.body)
	}
	// A publish answers the deck as the list shows it, byte for byte, with
	// or without counting.
	for _, r := range []struct {
		name          string
		publish, list reply
	}{{"before", before.publish, before.list}, {"after", after.publish, after.list}} {
		pub := strings.TrimSpace(r.publish.body)
		if !strings.Contains(r.list.body, pub) {
			t.Errorf("%s: publish body %s is not in the list %s", r.name, pub, r.list.body)
		}
	}
	want(t, again, http.StatusOK, "")
	list := f.bearer("GET", "/api/decks", nil, alice).body
	if !strings.Contains(list, strings.TrimSpace(again.body)) {
		t.Errorf("new version body %s is not in the list %s", again.body, list)
	}
}

// SC-003: every recorded view is one open in the deck's stats and one
// screen open in the counts.
func TestUsageOpensMatchStats(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	bobSession := f.signIn("bob", "bob-password")
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "public"}, alice), http.StatusOK, "")
	c := f.countUsage(nil, nil)
	start := decodeStats(t, f.bearer("GET", "/api/decks/"+d.ID+"/stats", nil, alice)).Total

	const n = 7
	sessions := []string{"", aliceSession, bobSession}
	for i := range n {
		s := sessions[i%len(sessions)]
		f.openView(viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, s)), s)
	}
	total := decodeStats(t, f.bearer("GET", "/api/decks/"+d.ID+"/stats", nil, alice)).Total
	if total-start != n {
		t.Errorf("stats total %d -> %d, want %d more", start, total, n)
	}
	c.want("opens", map[string]int64{"open/screen": n})
}

// The admin's KPIs show each delete once, under the entry it came through,
// and nothing for the refused ones.
func TestUsageDeleteInKPIs(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	f.countIntoStore()
	alice, bob, aliceSession := f.usersWithTokens()
	admin := f.signIn(adminName, adminPassword)
	adminToken := f.createToken(admin, "cli").Token
	aliceAPI, _ := f.oauthToken(aliceSession, f.oauth.APIResource())
	one := decodeDeck(t, f.publish(alice, deckForm(t, "one", "# One")...))
	two := decodeDeck(t, f.publish(alice, deckForm(t, "two", "# Two")...))

	want(t, f.bearer("DELETE", "/api/decks/"+one.ID, nil, bob), http.StatusNotFound, "")
	want(t, f.send("DELETE", "/api/decks/"+one.ID, nil, admin), http.StatusNotFound, "")
	want(t, f.bearer("DELETE", "/api/decks/"+one.ID, nil, adminToken), http.StatusNotFound, "")
	want(t, f.bearer("DELETE", "/api/decks/"+missingDeck, nil, alice), http.StatusNotFound, "")
	want(t, f.bearer("DELETE", "/api/decks/"+one.ID, nil, aliceAPI), http.StatusForbidden, "")
	want(t, f.send("DELETE", "/api/decks/"+one.ID, nil, ""), http.StatusUnauthorized, "")
	want(t, f.send("DELETE", "/api/decks/"+one.ID, nil, aliceSession), http.StatusNoContent, "")
	want(t, f.bearer("DELETE", "/api/decks/"+two.ID, nil, alice), http.StatusNoContent, "")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.opts.Usage.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	weeks := kpis(t, f.send("GET", "/api/admin/kpis", nil, admin))
	if len(weeks) == 0 {
		t.Fatal("no weeks")
	}
	got := weeks[len(weeks)-1].Counts["delete"]
	if w := map[string]int64{"screen": 1, "cli": 1, "mcp": 0}; !maps.Equal(got, w) {
		t.Errorf("this week's deletes = %v, want %v", got, w)
	}
}
