package mcp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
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
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
	"github.com/riita10069/slidev-spot/internal/usage"
)

const publicURL = "http://spot.test"

// fakeUsage is a usage.Repository that keeps the counts by "kind/entry".
type fakeUsage struct {
	mu sync.Mutex
	n  map[string]int64
}

func (f *fakeUsage) AddOperation(_ context.Context, _, kind, entry string, n int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n[kind+"/"+entry] += n
	return nil
}

func (f *fakeUsage) OperationCounts(context.Context, string, string) ([]usage.Count, error) {
	return nil, nil
}

type fixture struct {
	t        *testing.T
	h        http.Handler
	decks    *decks.Service
	repo     *fakeUsage
	recorder *usage.Recorder // nil without usage
	alice    identity.User
	bob      identity.User
	aliceTok string
}

// newFixture serves the MCP server over a fresh store with the users alice
// and bob, counting the tool calls in a fakeUsage when counted is true.
func newFixture(t *testing.T, counted bool) *fixture {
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
	env := map[string]string{"ADMIN_USERNAME": "root", "ADMIN_PASSWORD": "root-password"}
	admin, _, err := users.Bootstrap(ctx, func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, repo: &fakeUsage{n: map[string]int64{}}}
	if f.alice, err = users.CreateUser(ctx, admin, "alice", "alice-password", identity.RoleUser); err != nil {
		t.Fatal(err)
	}
	if f.bob, err = users.CreateUser(ctx, admin, "bob", "bob-password", identity.RoleUser); err != nil {
		t.Fatal(err)
	}
	f.decks = decks.New(store, decks.NewStorage(dir), time.Now, slog.New(slog.DiscardHandler))
	oauthService := oauth.New(store, publicURL, time.Now)
	f.aliceTok = mcpToken(t, oauthService, f.alice.ID)
	o := Options{Decks: f.decks, Users: users, OAuth: oauthService, PublicURL: publicURL}
	if counted {
		f.recorder = usage.NewRecorder(f.repo, time.Now, slog.New(slog.DiscardHandler))
		t.Cleanup(f.recorder.Close)
		o.Usage = f.recorder
	}
	f.h = New(o)
	return f
}

// mcpToken gets the user an access token for the MCP server through the
// authorization code flow of a public client with PKCE.
func mcpToken(t *testing.T, s *oauth.Service, userID int64) string {
	t.Helper()
	ctx := context.Background()
	const redirect = "http://127.0.0.1:9999/callback"
	c, _, err := s.RegisterClient(ctx, oauth.Metadata{RedirectURIs: []string{redirect}, ClientName: "test",
		TokenEndpointAuthMethod: string(oauth.AuthNone)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(ctx, userID, c.ID); err != nil {
		t.Fatal(err)
	}
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	code, err := s.IssueCode(ctx, oauth.CodeRequest{ClientID: c.ID, UserID: userID, RedirectURI: redirect,
		CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]), CodeChallengeMethod: "S256",
		Scope: oauth.Scope, Resources: []string{s.MCPResource()}})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.ExchangeCode(ctx, oauth.ClientAuth{ID: c.ID}, code, redirect, verifier, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tok.AccessToken
}

// publish makes slides the user's deck of the name at the level and
// returns its ID.
func (f *fixture) publish(user identity.User, name, slides string, level decks.Visibility) string {
	f.t.Helper()
	ctx := context.Background()
	u, err := f.decks.NewUpload()
	if err != nil {
		f.t.Fatal(err)
	}
	defer u.Close()
	if err := u.Slides(strings.NewReader(slides)); err != nil {
		f.t.Fatal(err)
	}
	if err := u.Dist(bytes.NewReader(indexTgz(f.t))); err != nil {
		f.t.Fatal(err)
	}
	d, _, err := u.Commit(ctx, user, name)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.decks.SetVisibility(ctx, user, d.ID, level, nil); err != nil {
		f.t.Fatal(err)
	}
	return d.ID
}

// indexTgz is a gzip tar of a dist with only index.html.
func indexTgz(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	body := "<!doctype html><title>deck</title>"
	if err := tw.WriteHeader(&tar.Header{Name: "index.html", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	io.WriteString(tw, body)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// post sends one JSON-RPC request with the token (none when "") as an MCP
// client does, without an Origin, and returns the status and body.
func (f *fixture) post(token, method string, params any) (int, string) {
	f.t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req := httptest.NewRequest("POST", publicURL+Path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// tool calls the tool as alice and reports whether its result is an
// error; a JSON-RPC error fails the test.
func (f *fixture) tool(name string, args any) (isError bool) {
	f.t.Helper()
	status, body := f.post(f.aliceTok, "tools/call", map[string]any{"name": name, "arguments": args})
	var r struct {
		Result *struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &r); status != http.StatusOK || err != nil || r.Result == nil {
		f.t.Fatalf("%s = %d %s", name, status, body)
	}
	return r.Result.IsError
}

// counts flushes the recorder and returns what it wrote.
func (f *fixture) counts() map[string]int64 {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.recorder.Flush(ctx); err != nil {
		f.t.Fatal(err)
	}
	f.repo.mu.Lock()
	defer f.repo.mu.Unlock()
	return maps.Clone(f.repo.n)
}

func wantCounts(t *testing.T, got, want map[string]int64) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("counts = %v, want %v", got, want)
	}
}

func TestToolCallsThatSucceedAreCounted(t *testing.T) {
	f := newFixture(t, true)
	own := f.publish(f.alice, "plan", "# Quarterly plan\n\nbananas for everyone\n", decks.VisibilityPrivate)
	shared := f.publish(f.bob, "notes", "# Bob's notes\n\nhello\n", decks.VisibilitySignedIn)

	if f.tool("search_decks", map[string]any{"query": "bananas"}) {
		t.Fatal("search_decks failed")
	}
	wantCounts(t, f.counts(), map[string]int64{"search/mcp": 1})

	if f.tool("read_deck", map[string]any{"deck_id": own}) {
		t.Fatal("read_deck of own deck failed")
	}
	wantCounts(t, f.counts(), map[string]int64{"search/mcp": 1, "open/mcp": 1})
	if f.tool("read_deck", map[string]any{"deck_id": shared, "from_page": 1, "to_page": 1}) {
		t.Fatal("read_deck of a signed_in deck failed")
	}
	wantCounts(t, f.counts(), map[string]int64{"search/mcp": 1, "open/mcp": 2})

	if f.tool("set_visibility", map[string]any{"deck_id": own, "level": "signed_in"}) {
		t.Fatal("set_visibility failed")
	}
	wantCounts(t, f.counts(), map[string]int64{"search/mcp": 1, "open/mcp": 2, "visibility/mcp": 1})
}

func TestFailedAndOtherCallsAreNotCounted(t *testing.T) {
	f := newFixture(t, true)
	hidden := f.publish(f.bob, "secret", "# Secret\n\nbananas\n", decks.VisibilityPrivate)
	shared := f.publish(f.bob, "notes", "# Notes\n\nhello\n", decks.VisibilitySignedIn)

	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"read_deck", map[string]any{"deck_id": hidden}},
		{"read_deck", map[string]any{"deck_id": "no-such-deck"}},
		{"read_deck", map[string]any{}},
		{"set_visibility", map[string]any{"deck_id": hidden, "level": "public"}},
		{"set_visibility", map[string]any{"deck_id": shared, "level": "public"}},
		{"search_decks", map[string]any{}},
		{"search_decks", map[string]any{"query": "  "}},
		{"search_decks", map[string]any{"query": "bananas", "page": 2}},
	} {
		if !f.tool(c.name, c.args) {
			t.Errorf("%s %v succeeded, want isError", c.name, c.args)
		}
	}

	status, body := f.post(f.aliceTok, "tools/call", map[string]any{"name": "delete_deck", "arguments": map[string]any{}})
	if status != http.StatusOK || !strings.Contains(body, `"error"`) || !strings.Contains(body, "Unknown tool") {
		t.Errorf("unknown tool = %d %s", status, body)
	}
	for _, tok := range []string{"", "not-a-token"} {
		if status, body := f.post(tok, "tools/call", map[string]any{"name": "search_decks", "arguments": map[string]any{"query": "bananas"}}); status != http.StatusUnauthorized {
			t.Errorf("token %q = %d %s, want 401", tok, status, body)
		}
	}
	for _, m := range []struct {
		method string
		params any
	}{
		{"initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}}},
		{"tools/list", nil},
		{"ping", nil},
	} {
		if status, body := f.post(f.aliceTok, m.method, m.params); status != http.StatusOK || !strings.Contains(body, `"result"`) {
			t.Errorf("%s = %d %s", m.method, status, body)
		}
	}
	wantCounts(t, f.counts(), map[string]int64{})
}

func TestToolCallsWorkWithoutUsage(t *testing.T) {
	f := newFixture(t, false)
	id := f.publish(f.alice, "plan", "# Plan\n\nbananas\n", decks.VisibilityPrivate)
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"search_decks", map[string]any{"query": "bananas"}},
		{"read_deck", map[string]any{"deck_id": id}},
		{"set_visibility", map[string]any{"deck_id": id, "level": "public"}},
	} {
		if f.tool(c.name, c.args) {
			t.Errorf("%s failed without usage", c.name)
		}
	}
	if len(f.repo.n) != 0 {
		t.Errorf("counts = %v without a recorder", f.repo.n)
	}
}
