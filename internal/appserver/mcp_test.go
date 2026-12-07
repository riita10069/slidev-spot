package appserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

const mcpChallenge = `Bearer resource_metadata="` + appURL + `/.well-known/oauth-protected-resource/mcp", scope="decks"`

// mcpPost posts body as is to /mcp with the bearer token (none when "")
// and the headers, as an MCP client does: no Origin, no cookie.
func (f *apiFixture) mcpPost(body, token string, headers map[string]string) reply {
	f.t.Helper()
	req := httptest.NewRequest("POST", f.base+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return reply{rec.Code, rec.Result().Header, rec.Body.String()}
}

type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// rpc sends one JSON-RPC request and returns its reply, which must be a
// 200 application/json.
func (f *apiFixture) rpc(token, method string, params any) rpcReply {
	f.t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	r := f.mcpPost(string(b), token, nil)
	if r.status != http.StatusOK || r.header.Get("Content-Type") != "application/json" {
		f.t.Fatalf("%s = %d %v %s", method, r.status, r.header, r.body)
	}
	var out rpcReply
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || out.JSONRPC != "2.0" || string(out.ID) != "7" {
		f.t.Fatalf("%s reply %s: %v", method, r.body, err)
	}
	return out
}

type toolReply struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
	raw               string
}

// tool calls the tool and returns its result; the text must be the JSON of
// the structured content, or the error's text with none.
func (f *apiFixture) tool(token, name string, args any) toolReply {
	f.t.Helper()
	r := f.rpc(token, "tools/call", map[string]any{"name": name, "arguments": args})
	if r.Error != nil {
		f.t.Fatalf("%s: error %+v", name, r.Error)
	}
	var out toolReply
	if err := json.Unmarshal(r.Result, &out); err != nil || len(out.Content) != 1 || out.Content[0].Type != "text" {
		f.t.Fatalf("%s result %s: %v", name, r.Result, err)
	}
	out.raw = string(r.Result)
	if out.IsError {
		if out.StructuredContent != nil {
			f.t.Errorf("%s error has structured content: %s", name, r.Result)
		}
	} else if !jsonEqual(out.Content[0].Text, string(out.StructuredContent)) {
		f.t.Errorf("%s text %s is not the structured content %s", name, out.Content[0].Text, out.StructuredContent)
	}
	return out
}

func (r toolReply) text() string { return r.Content[0].Text }

func jsonEqual(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

// wantToolError fails unless r is a tool error with the text.
func wantToolError(t *testing.T, r toolReply, text string) {
	t.Helper()
	if !r.IsError || r.text() != text {
		t.Errorf("result = %s, want the error %q", r.raw, text)
	}
}

// wantToolErrorHas fails unless r is a tool error whose text has every part.
func wantToolErrorHas(t *testing.T, r toolReply, parts ...string) {
	t.Helper()
	if !r.IsError {
		t.Errorf("result = %s, want an error", r.raw)
		return
	}
	for _, p := range parts {
		if !strings.Contains(r.text(), p) {
			t.Errorf("error %q lacks %q", r.text(), p)
		}
	}
}

// mcpUsers makes the users alice, bob and carol and gives each an OAuth
// access token for the MCP server and the API. alice owns the decks, bob
// shares her group "team", and carol is in no group.
type mcpUsers struct {
	alice, bob, carol  string // access tokens
	aliceUser, bobUser identity.User
	team               identity.Group
}

func (f *apiFixture) mcpUsers() mcpUsers {
	f.t.Helper()
	admin := f.signIn(adminName, adminPassword)
	var u mcpUsers
	for _, p := range []struct {
		name string
		tok  *string
	}{{"alice", &u.alice}, {"bob", &u.bob}, {"carol", &u.carol}} {
		f.createUser(admin, p.name, p.name+"-password", "user")
		*p.tok, _ = f.oauthToken(f.signIn(p.name, p.name+"-password"), "")
	}
	u.aliceUser, u.bobUser = mustUser(f.t, f, "alice"), mustUser(f.t, f, "bob")
	u.team = f.group("team", u.aliceUser, u.bobUser)
	return u
}

// deckOf publishes slides as the token's deck of the name at the level
// (with the group for the groups level) and returns its ID.
func (f *apiFixture) deckOf(token, name, slides string, level decks.Visibility, groups ...int64) string {
	f.t.Helper()
	r := f.publish(token, deckForm(f.t, name, slides)...)
	want(f.t, r, http.StatusCreated, "")
	d := decodeDeck(f.t, r)
	if groups == nil {
		groups = []int64{}
	}
	want(f.t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": level, "groups": groups}, token), http.StatusOK, "")
	return d.ID
}

func TestMCPHandshake(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	tok, _ := f.oauthToken(f.signIn(adminName, adminPassword), "")

	for _, tt := range []struct{ asked, got string }{
		{"2025-11-25", "2025-11-25"},
		{"2025-06-18", "2025-06-18"},
		{"2025-03-26", "2025-03-26"},
		{"2024-11-05", "2025-11-25"},
		{"2099-01-01", "2025-11-25"},
	} {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "a", "method": "initialize",
			"params": map[string]any{"protocolVersion": tt.asked, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}}})
		r := f.mcpPost(string(b), tok, nil)
		if r.status != http.StatusOK || r.header.Get("Content-Type") != "application/json" || r.header.Get("Mcp-Session-Id") != "" {
			t.Fatalf("initialize %s = %d %v %s", tt.asked, r.status, r.header, r.body)
		}
		var got struct {
			ID     string `json:"id"`
			Result struct {
				ProtocolVersion string         `json:"protocolVersion"`
				Capabilities    map[string]any `json:"capabilities"`
				ServerInfo      struct{ Name, Version string }
				Instructions    string `json:"instructions"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(r.body), &got); err != nil {
			t.Fatal(err)
		}
		res := got.Result
		if got.ID != "a" || res.ProtocolVersion != tt.got || !reflect.DeepEqual(res.Capabilities, map[string]any{"tools": map[string]any{}}) ||
			res.ServerInfo.Name != "slidev-spot" || res.ServerInfo.Version == "" || res.Instructions == "" {
			t.Errorf("initialize %s = %s", tt.asked, r.body)
		}
	}

	// Notifications and responses are accepted with no body.
	for _, body := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`,
		`{"jsonrpc":"2.0","id":3,"result":{}}`,
	} {
		if r := f.mcpPost(body, tok, nil); r.status != http.StatusAccepted || r.body != "" {
			t.Errorf("%s = %d %q", body, r.status, r.body)
		}
	}

	if r := f.rpc(tok, "ping", nil); r.Error != nil || string(r.Result) != "{}" {
		t.Errorf("ping = %+v %s", r.Error, r.Result)
	}
	// Any supported MCP-Protocol-Version header, or none, is served.
	for _, v := range []string{"2025-11-25", "2025-06-18", "2025-03-26"} {
		if r := f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, tok, map[string]string{"MCP-Protocol-Version": v}); r.status != http.StatusOK {
			t.Errorf("ping with version %s = %d %s", v, r.status, r.body)
		}
	}

	// JSON-RPC errors.
	for _, tt := range []struct {
		body   string
		status int
		code   int
		id     string
	}{
		{`{"jsonrpc":"2.0","id":1,`, 400, -32700, "null"},
		{``, 400, -32700, "null"},
		{`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, 400, -32600, "null"},
		{`[]`, 400, -32600, "null"},
		{`"ping"`, 400, -32600, "null"},
		{`{"jsonrpc":"1.0","id":1,"method":"ping"}`, 400, -32600, "1"},
		{`{"id":1,"method":"ping"}`, 400, -32600, "1"},
		{`{"jsonrpc":"2.0","id":null,"method":"ping"}`, 400, -32600, "null"},
		{`{"jsonrpc":"2.0","id":{},"method":"ping"}`, 400, -32600, "null"},
		{`{"jsonrpc":"2.0","id":1,"method":5}`, 400, -32600, "null"},
		{`{"jsonrpc":"2.0","id":1}`, 400, -32600, "1"},
		{`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, 200, -32601, "1"},
		{`{"jsonrpc":"2.0","id":"x","method":"nope"}`, 200, -32601, `"x"`},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`, 200, -32602, "1"},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[]}`, 200, -32602, "1"},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delete_everything"}}`, 200, -32602, "1"},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_deck","arguments":"x"}}`, 200, -32602, "1"},
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":"x"}`, 200, -32602, "1"},
	} {
		r := f.mcpPost(tt.body, tok, nil)
		var got rpcReply
		if err := json.Unmarshal([]byte(r.body), &got); err != nil || r.status != tt.status || got.Error == nil ||
			got.Error.Code != tt.code || string(got.ID) != tt.id || got.Error.Message == "" || r.header.Get("Content-Type") != "application/json" {
			t.Errorf("%s = %d %s, want %d with code %d and id %s", tt.body, r.status, r.body, tt.status, tt.code, tt.id)
		}
	}

	// An unsupported protocol version header is a 400.
	for _, v := range []string{"2024-11-05", "latest"} {
		r := f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, tok, map[string]string{"MCP-Protocol-Version": v})
		if r.status != http.StatusBadRequest {
			t.Errorf("MCP-Protocol-Version %s = %d %s", v, r.status, r.body)
		}
	}

	// Only POST: no event stream, no session to end.
	for _, m := range []string{"GET", "DELETE", "PUT", "HEAD"} {
		req := httptest.NewRequest(m, appURL+"/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
			t.Errorf("%s /mcp = %d Allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}

	// A page on another origin is refused, a token or not.
	for _, origin := range []string{"http://evil.example", "http://127.0.0.1:3001"} {
		r := f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, tok, map[string]string{"Origin": origin})
		if r.status != http.StatusForbidden {
			t.Errorf("Origin %s = %d %s", origin, r.status, r.body)
		}
	}
	if r := f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, tok, map[string]string{"Origin": appURL}); r.status != http.StatusOK {
		t.Errorf("Origin of the app = %d %s", r.status, r.body)
	}

	// A body over the limit.
	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", 70<<10) + `"}}`
	if r := f.mcpPost(big, tok, nil); r.status != http.StatusRequestEntityTooLarge {
		t.Errorf("big body = %d", r.status)
	}
}

func TestMCPToolsList(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	tok, _ := f.oauthToken(f.signIn(adminName, adminPassword), "")
	r := f.rpc(tok, "tools/list", map[string]any{})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	var got struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			InputSchema struct {
				Type                 string                    `json:"type"`
				Properties           map[string]map[string]any `json:"properties"`
				Required             []string                  `json:"required"`
				AdditionalProperties bool                      `json:"additionalProperties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(r.Result, &got); err != nil {
		t.Fatal(err)
	}
	type schema struct {
		props    map[string]string // name: type
		required []string
	}
	wantTools := map[string]schema{
		"search_decks":   {map[string]string{"query": "string", "tag": "string"}, nil},
		"read_deck":      {map[string]string{"deck_id": "string", "from_page": "integer", "to_page": "integer"}, []string{"deck_id"}},
		"set_visibility": {map[string]string{"deck_id": "string", "level": "string", "groups": "array"}, []string{"deck_id", "level"}},
	}
	var names []string
	for _, tool := range got.Tools {
		names = append(names, tool.Name)
		// Deleting a deck is left to its owner's session and CLI.
		if strings.Contains(strings.ToLower(tool.Name), "delete") {
			t.Errorf("tool %s deletes", tool.Name)
		}
		w, ok := wantTools[tool.Name]
		if !ok {
			t.Errorf("unexpected tool %s", tool.Name)
			continue
		}
		s := tool.InputSchema
		props := map[string]string{}
		for k, v := range s.Properties {
			props[k], _ = v["type"].(string)
			if d, _ := v["description"].(string); d == "" {
				t.Errorf("%s.%s has no description", tool.Name, k)
			}
		}
		if s.Type != "object" || !reflect.DeepEqual(props, w.props) || !reflect.DeepEqual(s.Required, w.required) || s.AdditionalProperties {
			t.Errorf("%s schema = %+v", tool.Name, s)
		}
		if !strings.Contains(tool.Description, "search_decks") && tool.Name != "search_decks" {
			t.Errorf("%s does not say where deck_id comes from: %s", tool.Name, tool.Description)
		}
	}
	if !reflect.DeepEqual(names, []string{"search_decks", "read_deck", "set_visibility"}) {
		t.Errorf("tools = %v", names)
	}
	var level map[string]any
	for _, tool := range got.Tools {
		if tool.Name == "set_visibility" {
			level = tool.InputSchema.Properties["level"]
		}
	}
	if !reflect.DeepEqual(level["enum"], []any{"private", "groups", "signed_in", "public"}) {
		t.Errorf("level = %v", level)
	}
}

// On the default port, the browser's Origin has no port and is the app's.
func TestMCPOriginOnTheDefaultPort(t *testing.T) {
	f := newAPIFixture(t, "https://spot.example", nil)
	tok, _ := f.oauthToken(f.signIn(adminName, adminPassword), "")
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for origin, status := range map[string]int{
		"https://spot.example":      http.StatusOK,
		"http://spot.example":       http.StatusForbidden,
		"https://other.example":     http.StatusForbidden,
		"https://spot.example:8443": http.StatusForbidden,
		"null":                      http.StatusForbidden,
	} {
		if r := f.mcpPost(ping, tok, map[string]string{"Origin": origin}); r.status != status {
			t.Errorf("Origin %s = %d %s, want %d", origin, r.status, r.body, status)
		}
	}
}

// Every way of not having a valid MCP token is the same 401 with the
// challenge that points at the resource metadata.
func TestMCPRefusesTokens(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "alice", "alice-password", "user")
	alice := f.signIn("alice", "alice-password")
	ping := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

	wantChallenge := func(name string, r reply, sent bool) {
		t.Helper()
		h := mcpChallenge
		if sent {
			h += `, error="invalid_token"`
		}
		if r.status != http.StatusUnauthorized || r.header.Get("WWW-Authenticate") != h || strings.Contains(r.body, "search_decks") {
			t.Errorf("%s = %d %q %s", name, r.status, r.header.Get("WWW-Authenticate"), r.body)
		}
	}

	wantChallenge("no token", f.mcpPost(ping, "", nil), false)
	// A session cookie is no token.
	req := httptest.NewRequest("POST", appURL+"/mcp", strings.NewReader(ping))
	req.AddCookie(&http.Cookie{Name: f.cookie, Value: alice})
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	wantChallenge("session cookie", reply{rec.Code, rec.Result().Header, rec.Body.String()}, false)

	for _, h := range []string{"Basic YTpi", "Bearer", "Bearer ", "bearer a b", "Token x"} {
		wantChallenge(h, f.mcpPost(ping, "", map[string]string{"Authorization": h}), true)
	}
	wantChallenge("unknown token", f.mcpPost(ping, "ssa_not-a-token", nil), true)
	wantChallenge("personal API token", f.mcpPost(ping, f.createToken(alice, "cli").Token, nil), true)
	apiOnly, _ := f.oauthToken(alice, appURL+"/api")
	want(t, f.bearer("GET", "/api/decks", nil, apiOnly), http.StatusOK, "")
	wantChallenge("token for the API only", f.mcpPost(ping, apiOnly, nil), true)
	mcpOnly, _ := f.oauthToken(alice, appURL+"/mcp")
	if r := f.mcpPost(ping, mcpOnly, nil); r.status != http.StatusOK {
		t.Errorf("token for /mcp = %d %s", r.status, r.body)
	}

	// Revoked: the user takes the client's consent away.
	revoked, c := f.oauthToken(alice, "")
	if r := f.mcpPost(ping, revoked, nil); r.status != http.StatusOK {
		t.Fatalf("fresh token = %d %s", r.status, r.body)
	}
	if err := f.oauth.RevokeConsent(context.Background(), f.meID(alice), c.ID); err != nil {
		t.Fatal(err)
	}
	wantChallenge("revoked consent", f.mcpPost(ping, revoked, nil), true)

	// Expired.
	expired, _ := f.oauthToken(alice, "")
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE oauth_tokens SET expires_at = 0 WHERE kind = 'access'`); err != nil {
		t.Fatal(err)
	}
	wantChallenge("expired token", f.mcpPost(ping, expired, nil), true)

	// A deleted user's token.
	gone, _ := f.oauthToken(alice, "")
	want(t, f.send("DELETE", "/api/admin/users/"+itoa(f.meID(alice)), nil, admin), http.StatusNoContent, "")
	wantChallenge("deleted user", f.mcpPost(ping, gone, nil), true)

	// The challenge's URL is where the metadata is.
	if r := f.get("/.well-known/oauth-protected-resource/mcp", "", nil); r.status != http.StatusOK || !strings.Contains(r.body, `"resource":"`+appURL+`/mcp"`) {
		t.Errorf("resource metadata = %d %s", r.status, r.body)
	}
}

// Without the OAuth service there is no MCP server.
func TestNoOAuthNoMCP(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	f.h = New(Options{UI: ui, Ready: ready(true), Ping: f.store.Ping, Users: f.users, Decks: f.decks,
		PublicURL: appURL, DecksURL: decksURL, Grants: f.grants})
	if r := f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, "x", nil); r.status == http.StatusOK || r.status == http.StatusUnauthorized {
		t.Errorf("POST /mcp = %d %s", r.status, r.body)
	}
}

type mcpHit struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	URL     string   `json:"url"`
	Snippet string   `json:"snippet"`
}

func searchHits(t *testing.T, r toolReply) ([]mcpHit, bool) {
	t.Helper()
	if r.IsError {
		t.Fatalf("search = %s", r.raw)
	}
	var out struct {
		Decks []mcpHit `json:"decks"`
		More  *bool    `json:"more"`
	}
	if err := json.Unmarshal(r.StructuredContent, &out); err != nil || out.Decks == nil || out.More == nil {
		t.Fatalf("search content %s: %v", r.StructuredContent, err)
	}
	return out.Decks, *out.More
}

func hitIDs(hits []mcpHit) []string {
	ids := []string{}
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return ids
}

func TestMCPSearchDecks(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	u := f.mcpUsers()
	private := f.deckOf(u.alice, "private", "---\ntags: [retro]\n---\n# Private retro\n\nnext steps", decks.VisibilityPrivate)
	group := f.deckOf(u.alice, "group", "---\ntags: [retro]\n---\n# Group retro\n\nnext steps", decks.VisibilityGroups, u.team.ID)
	signedIn := f.deckOf(u.alice, "signed-in", "# Signed-in retro\n\nnext steps", decks.VisibilitySignedIn)
	public := f.deckOf(u.alice, "public", "---\ntags: [retro]\n---\n# Public retro\n\nnext steps <b>bold</b>", decks.VisibilityPublic)

	for _, tt := range []struct {
		name, tok string
		want      []string
	}{
		{"owner", u.alice, []string{public, signedIn, group, private}},
		{"group member", u.bob, []string{public, signedIn, group}},
		{"outsider", u.carol, []string{public, signedIn}},
	} {
		hits, more := searchHits(t, f.tool(tt.tok, "search_decks", map[string]any{"query": "retro"}))
		if !reflect.DeepEqual(hitIDs(hits), tt.want) || more {
			t.Errorf("%s: retro = %v more %v, want %v", tt.name, hitIDs(hits), more, tt.want)
		}
	}
	// The hits' fields, and the tag alone or with words.
	hits, _ := searchHits(t, f.tool(u.carol, "search_decks", map[string]any{"query": "bold"}))
	if len(hits) != 1 || (hits[0].ID != public || hits[0].Title != "Public retro" ||
		!reflect.DeepEqual(hits[0].Tags, []string{"retro"}) || hits[0].URL != appURL+"/decks/"+public || !strings.Contains(hits[0].Snippet, "bold")) {
		t.Errorf("bold = %+v", hits)
	}
	for _, tt := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"tag": "retro"}, []string{public, group}},
		{map[string]any{"query": "", "tag": "Retro"}, []string{public, group}},
		{map[string]any{"query": "group", "tag": "retro"}, []string{group}},
		{map[string]any{"query": "private"}, []string{}},
		{map[string]any{"query": "no-such-word"}, []string{}},
	} {
		if hits, _ := searchHits(t, f.tool(u.bob, "search_decks", tt.args)); !reflect.DeepEqual(hitIDs(hits), tt.want) {
			t.Errorf("bob %v = %v, want %v", tt.args, hitIDs(hits), tt.want)
		}
	}

	// Arguments that do not fit.
	for _, args := range []map[string]any{{}, {"query": "  "}, {"query": "", "tag": " "}} {
		wantToolError(t, f.tool(u.bob, "search_decks", args), "Give a query (words to find), a tag, or both.")
	}
	wantToolErrorHas(t, f.tool(u.bob, "search_decks", map[string]any{"query": 5}), "query must be a string")
	wantToolErrorHas(t, f.tool(u.bob, "search_decks", map[string]any{"q": "retro"}), `Unknown argument "q"`, "query and tag")
	wantToolErrorHas(t, f.tool(u.bob, "search_decks", map[string]any{"query": strings.Repeat("a ", 600)}), "too long")
}

func TestMCPSearchShowsTwentyAndMore(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	u := f.mcpUsers()
	for i := range 21 {
		f.deckOf(u.alice, "d"+strconv.Itoa(i), "# Many "+strconv.Itoa(i), decks.VisibilityPrivate)
	}
	hits, more := searchHits(t, f.tool(u.alice, "search_decks", map[string]any{"query": "many"}))
	if len(hits) != 20 || !more {
		t.Errorf("many = %d hits, more %v", len(hits), more)
	}
	hits, more = searchHits(t, f.tool(u.alice, "search_decks", map[string]any{"query": "many 20"}))
	if len(hits) != 1 || more {
		t.Errorf("many 20 = %d hits, more %v", len(hits), more)
	}
}

type mcpRead struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	PageCount int    `json:"page_count"`
	Pages     []struct {
		Page      int    `json:"page"`
		URL       string `json:"url"`
		Markdown  string `json:"markdown"`
		Truncated bool   `json:"truncated"`
	} `json:"pages"`
	NextFromPage *int `json:"next_from_page"`
}

func readOf(t *testing.T, r toolReply) mcpRead {
	t.Helper()
	if r.IsError {
		t.Fatalf("read = %s", r.raw)
	}
	var out mcpRead
	if err := json.Unmarshal(r.StructuredContent, &out); err != nil || out.Pages == nil {
		t.Fatalf("read content %s: %v", r.StructuredContent, err)
	}
	return out
}

const threePages = "---\ntitle: Retro\n---\n# Retro\n\nhello\n\n---\n\n# Next steps\n\nShip <it>\n\n---\nhide: true\n---\n\n# Hidden\n\n---\n\n# Thanks\n"

func TestMCPReadDeck(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	u := f.mcpUsers()
	ids := map[decks.Visibility]string{
		decks.VisibilityPrivate:  f.deckOf(u.alice, "private", threePages, decks.VisibilityPrivate),
		decks.VisibilityGroups:   f.deckOf(u.alice, "group", threePages, decks.VisibilityGroups, u.team.ID),
		decks.VisibilitySignedIn: f.deckOf(u.alice, "signed-in", threePages, decks.VisibilitySignedIn),
		decks.VisibilityPublic:   f.deckOf(u.alice, "public", threePages, decks.VisibilityPublic),
	}
	missing := f.tool(u.carol, "read_deck", map[string]any{"deck_id": missingDeck})
	wantToolError(t, missing, "No deck with this deck_id was found. Check the id, or use search_decks to find the deck_id of a deck you can see.")

	for level, id := range ids {
		for _, tt := range []struct {
			name, tok string
			sees      bool
		}{
			{"owner", u.alice, true},
			{"group member", u.bob, level != decks.VisibilityPrivate},
			{"outsider", u.carol, level == decks.VisibilitySignedIn || level == decks.VisibilityPublic},
		} {
			r := f.tool(tt.tok, "read_deck", map[string]any{"deck_id": id})
			if !tt.sees {
				// The same bytes as a deck that does not exist.
				if r.raw != missing.raw {
					t.Errorf("%s reads %s deck: %s, want %s", tt.name, level, r.raw, missing.raw)
				}
				continue
			}
			got := readOf(t, r)
			if got.ID != id || got.Title != "Retro" || got.URL != appURL+"/decks/"+id || got.PageCount != 3 || len(got.Pages) != 3 || got.NextFromPage != nil {
				t.Errorf("%s reads %s deck: %s", tt.name, level, r.raw)
				continue
			}
			for i, md := range []string{"# Retro\n\nhello", "# Next steps\n\nShip <it>", "# Thanks"} {
				p := got.Pages[i]
				if p.Page != i+1 || p.URL != appURL+"/decks/"+id+"/"+strconv.Itoa(i+1) || p.Markdown != md || p.Truncated {
					t.Errorf("%s page %d = %+v", tt.name, i+1, p)
				}
			}
		}
	}

	id := ids[decks.VisibilitySignedIn]
	if r := f.tool(u.carol, "read_deck", map[string]any{"deck_id": id}); !strings.Contains(r.text(), "Ship <it>") {
		t.Errorf("the text escapes the Markdown's HTML: %s", r.text())
	}
	pagesOf := func(args map[string]any) []int {
		got := readOf(t, f.tool(u.carol, "read_deck", args))
		var ns []int
		for _, p := range got.Pages {
			ns = append(ns, p.Page)
		}
		return ns
	}
	for _, tt := range []struct {
		args map[string]any
		want []int
	}{
		{map[string]any{"deck_id": id, "from_page": 2}, []int{2, 3}},
		{map[string]any{"deck_id": id, "from_page": 2, "to_page": 2}, []int{2}},
		{map[string]any{"deck_id": id, "to_page": 1}, []int{1}},
		{map[string]any{"deck_id": id, "to_page": 9}, []int{1, 2, 3}},
		{map[string]any{"deck_id": id, "from_page": 3.0}, []int{3}},
	} {
		if got := pagesOf(tt.args); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%v = pages %v, want %v", tt.args, got, tt.want)
		}
	}
	// 3.0 on the wire is page 3, and a huge to_page the last page.
	raw := f.mcpPost(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_deck","arguments":{"deck_id":"`+id+`","from_page":3.0,"to_page":1e300}}}`, u.carol, nil)
	if raw.status != http.StatusOK || !strings.Contains(raw.body, `"pages":[{"page":3,`) || strings.Contains(raw.body, `"isError":true`) {
		t.Errorf("from_page 3.0 = %d %s", raw.status, raw.body)
	}
	for _, tt := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "deck_id is required"},
		{map[string]any{"deck_id": ""}, "deck_id is required"},
		{map[string]any{"deck_id": id, "from_page": 4}, "The deck has 3 pages. Give from_page from 1 to 3."},
		{map[string]any{"deck_id": id, "from_page": 0}, "numbered from 1"},
		{map[string]any{"deck_id": id, "to_page": -1}, "numbered from 1"},
		{map[string]any{"deck_id": id, "from_page": 3, "to_page": 2}, "to_page must not be less than from_page"},
		{map[string]any{"deck_id": id, "from_page": 1.5}, "from_page must be a whole number"},
		{map[string]any{"deck_id": id, "from_page": "2"}, "from_page must be a whole number"},
		{map[string]any{"deck_id": 12}, "deck_id must be a string"},
		{map[string]any{"deck_id": id, "page": 2}, `Unknown argument "page"`},
	} {
		wantToolErrorHas(t, f.tool(u.carol, "read_deck", tt.args), tt.want)
	}
	// Arguments are checked before the deck, so a hidden deck's errors
	// are those of any deck; one the deck's pages decide is the missing deck's.
	if r := f.tool(u.carol, "read_deck", map[string]any{"deck_id": ids[decks.VisibilityPrivate], "from_page": 4}); r.raw != missing.raw {
		t.Errorf("hidden deck past its pages = %s", r.raw)
	}
}

func TestMCPReadDeckIsCapped(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	u := f.mcpUsers()
	page := strings.Repeat("あ", 10<<10) // 30 KB
	var md strings.Builder
	for i := range 8 {
		if i > 0 {
			md.WriteString("\n---\n\n")
		}
		md.WriteString("# P" + strconv.Itoa(i+1) + "\n\n" + page + "\n")
	}
	// A page alone over the cap is cut, whole characters only.
	md.WriteString("\n---\n\n" + strings.Repeat("い", 50<<10) + "\n")
	id := f.deckOf(u.alice, "long", md.String(), decks.VisibilityPrivate)

	got := readOf(t, f.tool(u.alice, "read_deck", map[string]any{"deck_id": id}))
	if got.PageCount != 9 || len(got.Pages) != 3 || got.NextFromPage == nil || *got.NextFromPage != 4 {
		t.Fatalf("read = %d pages of %d, next %v", len(got.Pages), got.PageCount, got.NextFromPage)
	}
	got = readOf(t, f.tool(u.alice, "read_deck", map[string]any{"deck_id": id, "from_page": 7}))
	if len(got.Pages) != 2 || got.Pages[0].Page != 7 || got.NextFromPage == nil || *got.NextFromPage != 9 {
		t.Errorf("from 7 = %d pages, next %v", len(got.Pages), got.NextFromPage)
	}
	got = readOf(t, f.tool(u.alice, "read_deck", map[string]any{"deck_id": id, "from_page": 9}))
	if len(got.Pages) != 1 || !got.Pages[0].Truncated || got.NextFromPage != nil || len(got.Pages[0].Markdown) > 100<<10 ||
		!strings.HasPrefix(strings.Repeat("い", 50<<10), got.Pages[0].Markdown) || len(got.Pages[0].Markdown) < 99<<10 {
		t.Errorf("page 9 = %d bytes, truncated %v, next %v", len(got.Pages[0].Markdown), got.Pages[0].Truncated, got.NextFromPage)
	}
	got = readOf(t, f.tool(u.alice, "read_deck", map[string]any{"deck_id": id, "from_page": 8}))
	if len(got.Pages) != 1 || got.Pages[0].Page != 8 || got.NextFromPage == nil || *got.NextFromPage != 9 {
		t.Errorf("from 8 = %d pages, next %v", len(got.Pages), got.NextFromPage)
	}
}

type mcpVisibility struct {
	ID     string   `json:"id"`
	Level  string   `json:"level"`
	Groups []string `json:"groups"`
}

func TestMCPSetVisibility(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	u := f.mcpUsers()
	ids := map[decks.Visibility]string{
		decks.VisibilityPrivate:  f.deckOf(u.alice, "private", "# P", decks.VisibilityPrivate),
		decks.VisibilityGroups:   f.deckOf(u.alice, "group", "# G", decks.VisibilityGroups, u.team.ID),
		decks.VisibilitySignedIn: f.deckOf(u.alice, "signed-in", "# S", decks.VisibilitySignedIn),
		decks.VisibilityPublic:   f.deckOf(u.alice, "public", "# P", decks.VisibilityPublic),
	}
	missing := f.tool(u.carol, "set_visibility", map[string]any{"deck_id": missingDeck, "level": "public"})
	wantToolError(t, missing, "No deck with this deck_id was found. Check the id, or use search_decks to find the deck_id of a deck you can see.")
	if read := f.tool(u.carol, "read_deck", map[string]any{"deck_id": missingDeck}); read.raw != missing.raw {
		t.Errorf("read_deck's missing deck %s != set_visibility's %s", read.raw, missing.raw)
	}
	levelOf := func(id string) decks.Visibility {
		d, err := f.store.GetDeck(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Visibility
	}

	// Who may not change it: the group member and the outsider, who get the
	// missing deck's answer for what they cannot see.
	for level, id := range ids {
		for _, tt := range []struct {
			name, tok string
			sees      bool
		}{
			{"group member", u.bob, level != decks.VisibilityPrivate},
			{"outsider", u.carol, level == decks.VisibilitySignedIn || level == decks.VisibilityPublic},
		} {
			r := f.tool(tt.tok, "set_visibility", map[string]any{"deck_id": id, "level": "public"})
			if tt.sees {
				wantToolError(t, r, "Only the deck's owner can change who sees it.")
			} else if r.raw != missing.raw {
				t.Errorf("%s sets %s deck: %s, want %s", tt.name, level, r.raw, missing.raw)
			}
			if got := levelOf(id); got != level {
				t.Errorf("%s changed %s deck to %s", tt.name, level, got)
			}
		}
	}

	// The owner.
	id := ids[decks.VisibilityPrivate]
	set := func(args map[string]any) mcpVisibility {
		t.Helper()
		args["deck_id"] = id
		r := f.tool(u.alice, "set_visibility", args)
		if r.IsError {
			t.Fatalf("%v = %s", args, r.raw)
		}
		var out mcpVisibility
		if err := json.Unmarshal(r.StructuredContent, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := set(map[string]any{"level": "groups", "groups": []string{"team"}}); !reflect.DeepEqual(got, mcpVisibility{id, "groups", []string{"team"}}) {
		t.Errorf("groups team = %+v", got)
	}
	// bob sees it now.
	if r := f.tool(u.bob, "read_deck", map[string]any{"deck_id": id}); r.IsError {
		t.Errorf("bob cannot read the team's deck: %s", r.raw)
	}
	for _, level := range []string{"signed_in", "public", "private"} {
		if got := set(map[string]any{"level": level}); !reflect.DeepEqual(got, mcpVisibility{id, level, []string{}}) {
			t.Errorf("%s = %+v", level, got)
		}
		if got := levelOf(id); string(got) != level {
			t.Errorf("stored level = %s, want %s", got, level)
		}
	}
	if r := f.tool(u.bob, "read_deck", map[string]any{"deck_id": id}); r.raw != f.tool(u.bob, "read_deck", map[string]any{"deck_id": missingDeck}).raw {
		t.Errorf("bob still reads the private deck: %s", r.raw)
	}

	// Group names: alice also has a group of bob's that she is not in, an
	// IdP group named like a local one, and one of its own.
	f.group("theirs", u.bobUser)
	f.group("design", u.aliceUser)
	if err := f.store.ReplaceIdPGroups(t.Context(), u.aliceUser.ID, []string{"design", "eng"}); err != nil {
		t.Fatal(err)
	}
	try := func(args map[string]any) toolReply {
		args["deck_id"] = id
		return f.tool(u.alice, "set_visibility", args)
	}
	wantToolError(t, try(map[string]any{"level": "groups", "groups": []string{"design"}}),
		`Two of your groups are named "design", one local and one from the identity provider. Write "local:design" or "idp:design" to choose one.`)
	wantToolError(t, try(map[string]any{"level": "groups", "groups": []string{"theirs"}}),
		`You are not a member of a group named "theirs". Your groups are "local:design", "idp:design", "eng", "team".`)
	wantToolErrorHas(t, try(map[string]any{"level": "groups"}), `needs at least one name in groups`, `"eng", "team"`)
	wantToolErrorHas(t, try(map[string]any{"level": "groups", "groups": []string{}}), `needs at least one name in groups`)
	wantToolError(t, try(map[string]any{"level": "public", "groups": []string{"team"}}),
		`groups goes only with level "groups". Leave groups out for this level.`)
	wantToolErrorHas(t, try(map[string]any{"level": "everyone"}), `level must be one of "private"`)
	wantToolErrorHas(t, try(map[string]any{}), `level must be one of "private"`)
	wantToolErrorHas(t, try(map[string]any{"level": "groups", "groups": "team"}), "groups must be a list of strings")
	wantToolErrorHas(t, try(map[string]any{"level": "public", "visibility": "public"}), `Unknown argument "visibility"`)
	if got := levelOf(id); got != decks.VisibilityPrivate {
		t.Errorf("a refused call changed the level to %s", got)
	}
	got := set(map[string]any{"level": "groups", "groups": []string{"local:design", "idp:design", " eng ", "team", "team"}})
	if got.Level != "groups" || len(got.Groups) != 4 {
		t.Errorf("four groups = %+v", got)
	}
	groups, err := f.store.DeckGroups(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, g := range groups {
		names = append(names, string(g.Source)+":"+g.Name)
	}
	slices.Sort(names)
	if !reflect.DeepEqual(names, []string{"idp:design", "idp:eng", "local:design", "local:team"}) {
		t.Errorf("deck groups = %v", names)
	}
	// carol, in no group, is told so.
	carols := f.deckOf(u.carol, "carols", "# C", decks.VisibilityPrivate)
	wantToolErrorHas(t, f.tool(u.carol, "set_visibility", map[string]any{"deck_id": carols, "level": "groups", "groups": []string{"team"}}),
		"not a member of any group")
	// An admin's token acts as a user: no admin reaches others' decks.
	admin, _ := f.oauthToken(f.signIn(adminName, adminPassword), "")
	if r := f.tool(admin, "set_visibility", map[string]any{"deck_id": carols, "level": "public"}); r.raw != missing.raw {
		t.Errorf("admin sets carol's deck: %s", r.raw)
	}
}

// One log line per tool call, with the tool and the user only.
func TestMCPLog(t *testing.T) {
	var buf syncBuffer
	f := newAPIFixture(t, appURL, slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	u := f.mcpUsers()
	id := f.deckOf(u.alice, "secret-name", "# Secret title", decks.VisibilityPrivate)
	before := buf.String()
	f.tool(u.alice, "search_decks", map[string]any{"query": "secretword"})
	f.tool(u.alice, "read_deck", map[string]any{"deck_id": id})
	f.tool(u.alice, "set_visibility", map[string]any{"deck_id": id, "level": "public"})
	log := strings.TrimPrefix(buf.String(), before)
	var calls []string
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, "mcp tool call") {
			calls = append(calls, line)
		}
	}
	if len(calls) != 3 {
		t.Fatalf("tool call lines = %q", calls)
	}
	for i, name := range []string{"search_decks", "read_deck", "set_visibility"} {
		if !strings.Contains(calls[i], "tool="+name) || !strings.Contains(calls[i], "user="+itoa(u.aliceUser.ID)) {
			t.Errorf("line %d = %q", i, calls[i])
		}
	}
	for _, secret := range []string{"secretword", id, u.alice, "public", "Secret title"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log has %q:\n%s", secret, log)
		}
	}
}
