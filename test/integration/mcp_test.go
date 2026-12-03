//go:build integration

package integration

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// mcpRedirect is the redirect URI the test's clients register. Nothing
// listens there: the test reads the code from the Location header.
const mcpRedirect = "http://127.0.0.1:9/callback"

// agent is what an MCP client learns and keeps: the endpoints it found
// from the server URL alone, and the secrets it was given. Every secret
// is also kept in seen, for the log scan.
type agent struct {
	p                            *product
	mcp                          string // the MCP server URL
	resource                     string // the PRM's resource
	authorize, token, register   string
	clientID, secret, authMethod string
	seen                         *[]string
}

type tokens struct {
	Access  string `json:"access_token"`
	Type    string `json:"token_type"`
	Expires int64  `json:"expires_in"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
}

var resourceMetadata = regexp.MustCompile(`^Bearer resource_metadata="([^"]+)", scope="decks"`)

// discover walks from the MCP server URL alone, as a client does: the 401
// names the protected resource metadata (RFC 9728), which names the
// authorization server, whose metadata (RFC 8414) names the endpoints.
func discover(t *testing.T, p *product, seen *[]string) *agent {
	t.Helper()
	a := &agent{p: p, mcp: p.app + "/mcp", seen: seen}
	res := p.do(t, newClient(t, "mcp"), "POST", a.mcp, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`),
		map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
	if res.status != http.StatusUnauthorized {
		t.Fatalf("POST /mcp without a token = %d %s, want 401", res.status, res.body)
	}
	m := resourceMetadata.FindStringSubmatch(res.res.Header.Get("WWW-Authenticate"))
	if m == nil {
		t.Fatalf("WWW-Authenticate = %q, want a resource_metadata URL", res.res.Header.Get("WWW-Authenticate"))
	}
	var prm struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		Scopes               []string `json:"scopes_supported"`
	}
	getJSON(t, p, m[1], &prm)
	if prm.Resource != a.mcp || len(prm.AuthorizationServers) != 1 {
		t.Fatalf("PRM %s = %+v, want the resource %s and one authorization server", m[1], prm, a.mcp)
	}
	a.resource = prm.Resource
	issuer := prm.AuthorizationServers[0]
	u, err := url.Parse(issuer)
	if err != nil {
		t.Fatal(err)
	}
	// RFC 8414 section 3: the well-known part goes before the issuer's path.
	u.Path = "/.well-known/oauth-authorization-server" + strings.TrimSuffix(u.Path, "/")
	var as struct {
		Issuer        string   `json:"issuer"`
		Authorize     string   `json:"authorization_endpoint"`
		Token         string   `json:"token_endpoint"`
		Register      string   `json:"registration_endpoint"`
		Methods       []string `json:"code_challenge_methods_supported"`
		ResponseTypes []string `json:"response_types_supported"`
	}
	getJSON(t, p, u.String(), &as)
	if as.Issuer != issuer || as.Authorize == "" || as.Token == "" || as.Register == "" ||
		strings.Join(as.Methods, ",") != "S256" || strings.Join(as.ResponseTypes, ",") != "code" {
		t.Fatalf("AS metadata = %+v, want the issuer %s, the endpoints and S256", as, issuer)
	}
	a.authorize, a.token, a.register = as.Authorize, as.Token, as.Register
	return a
}

func getJSON(t *testing.T, p *product, u string, out any) {
	t.Helper()
	res := p.getAs(t, newClient(t, "mcp"), u, nil)
	if res.status != http.StatusOK || res.res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("GET %s = %d %s", u, res.status, res.body)
	}
	if err := json.Unmarshal([]byte(res.body), out); err != nil {
		t.Fatalf("GET %s: %v: %s", u, err, res.body)
	}
}

// registered registers a new client of a (RFC 7591) with the auth method:
// "none" for a public client, or client_secret_basic.
func (a *agent) registered(t *testing.T, name, method string) *agent {
	t.Helper()
	c := *a
	body, _ := json.Marshal(map[string]any{
		"client_name":                name,
		"redirect_uris":              []string{mcpRedirect},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_method": method,
	})
	res := a.p.do(t, newClient(t, "mcp"), "POST", a.register, body, map[string]string{"Content-Type": "application/json"})
	var got struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
		Method string `json:"token_endpoint_auth_method"`
	}
	if res.status != http.StatusCreated || json.Unmarshal([]byte(res.body), &got) != nil || got.ID == "" || got.Method != method || (method == "none") != (got.Secret == "") {
		t.Fatalf("register %s = %d %s", name, res.status, res.body)
	}
	c.clientID, c.secret, c.authMethod = got.ID, got.Secret, got.Method
	if got.Secret != "" {
		*a.seen = append(*a.seen, got.Secret)
	}
	return &c
}

var (
	formAction   = regexp.MustCompile(`<form method="post" action="([^"]+)">`)
	requestInput = regexp.MustCompile(`<input type="hidden" name="request" value="([^"]+)">`)
)

// code walks the authorization code flow with PKCE for the user in a new
// browser: the authorize request sends it to sign in, it signs in with
// POST /api/session, comes back to the consent page, approves and goes on
// to the redirect URI. It returns the code, its verifier and the browser.
func (a *agent) code(t *testing.T, user, password string, resources ...string) (string, string, *client) {
	t.Helper()
	p := a.p
	verifier := randomHex(32)
	sum := sha256.Sum256([]byte(verifier))
	state := randomHex(8)
	*a.seen = append(*a.seen, verifier, state)
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {a.clientID},
		"redirect_uri":          {mcpRedirect},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"scope":                 {"decks"},
	}
	if len(resources) > 0 {
		q["resource"] = resources
	}
	b := newClient(t, user+"'s browser")
	start := p.getAs(t, b, a.authorize+"?"+q.Encode(), nil)
	signin, err := url.Parse(start.res.Header.Get("Location"))
	if start.status != http.StatusFound || err != nil || signin.Path != "/signin" || !strings.HasPrefix(signin.Query().Get("next"), "/oauth/authorize?") {
		t.Fatalf("signed-out authorize = %d %q, want the sign-in page with next", start.status, start.res.Header.Get("Location"))
	}
	in := p.do(t, b, "POST", p.app+"/api/session", []byte(`{"username":"`+user+`","password":"`+password+`"}`),
		map[string]string{"Origin": p.app, "Content-Type": "application/json"})
	if in.status != http.StatusNoContent {
		t.Fatalf("sign in %s = %d %s", user, in.status, in.body)
	}
	consent := p.getAs(t, b, p.app+signin.Query().Get("next"), nil)
	action, request := formAction.FindStringSubmatch(consent.body), requestInput.FindStringSubmatch(consent.body)
	if consent.status != http.StatusOK || action == nil || request == nil || !strings.Contains(consent.body, user) {
		t.Fatalf("consent page = %d %s, want a form naming %s", consent.status, consent.body, user)
	}
	*a.seen = append(*a.seen, request[1])
	decided := p.do(t, b, "POST", p.app+action[1], []byte(url.Values{"request": {request[1]}, "decision": {"approve"}}.Encode()),
		map[string]string{"Origin": p.app, "Content-Type": "application/x-www-form-urlencoded"})
	if decided.status != http.StatusSeeOther && decided.status != http.StatusFound {
		t.Fatalf("decision = %d %s, want a redirect", decided.status, decided.body)
	}
	next := decided.res.Header.Get("Location")
	if !strings.HasPrefix(next, "/oauth/authorize/continue?") {
		t.Fatalf("decision went to %q, want /oauth/authorize/continue", next)
	}
	cont := p.getAs(t, b, p.app+next, nil)
	back, err := url.Parse(cont.res.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(back.String(), mcpRedirect+"?") || back.Query().Get("state") != state || back.Query().Get("code") == "" {
		t.Fatalf("continue = %d %q, want the redirect URI with the code and the state", cont.status, cont.res.Header.Get("Location"))
	}
	code := back.Query().Get("code")
	*a.seen = append(*a.seen, code)
	return code, verifier, b
}

// tokenRequest posts the form to the token endpoint as the client
// authenticates and returns the answer.
func (a *agent) tokenRequest(t *testing.T, form url.Values) answer {
	t.Helper()
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	if a.authMethod == "client_secret_basic" {
		h["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(url.QueryEscape(a.clientID)+":"+url.QueryEscape(a.secret)))
	} else {
		form.Set("client_id", a.clientID)
	}
	return a.p.do(t, newClient(t, "mcp"), "POST", a.token, []byte(form.Encode()), h)
}

func (a *agent) issued(t *testing.T, what string, res answer) tokens {
	t.Helper()
	var tk tokens
	if res.status != http.StatusOK || json.Unmarshal([]byte(res.body), &tk) != nil || tk.Access == "" || tk.Refresh == "" ||
		tk.Type != "Bearer" || tk.Scope != "decks" || tk.Expires <= 0 || res.res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s = %d %v %s, want tokens", what, res.status, res.res.Header, res.body)
	}
	*a.seen = append(*a.seen, tk.Access, tk.Refresh)
	return tk
}

// exchange trades the code for tokens.
func (a *agent) exchange(t *testing.T, code, verifier string, resources ...string) tokens {
	t.Helper()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {mcpRedirect}, "code_verifier": {verifier}}
	if len(resources) > 0 {
		form["resource"] = resources
	}
	return a.issued(t, "the code exchange", a.tokenRequest(t, form))
}

// signedIn is the whole flow for the user: tokens, and the browser that
// stays signed in.
func (a *agent) signedIn(t *testing.T, user, password string, resources ...string) (tokens, *client) {
	t.Helper()
	code, verifier, b := a.code(t, user, password, resources...)
	return a.exchange(t, code, verifier, resources...), b
}

func (a *agent) refresh(t *testing.T, refresh string) answer {
	t.Helper()
	return a.tokenRequest(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

// rpc posts one JSON-RPC request to /mcp with the access token and returns
// the HTTP answer.
func (a *agent) rpc(t *testing.T, access, method string, params any) answer {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	return a.p.do(t, newClient(t, "mcp"), "POST", a.mcp, body, map[string]string{
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"Mcp-Protocol-Version": "2025-06-18",
		"Authorization":        "Bearer " + access,
	})
}

type toolAnswer struct {
	text    string // the result's one text, the JSON of the answer or the error
	isError bool
	raw     string // the whole HTTP answer, to compare two
}

// call calls the tool and decodes its answer into out unless it is an error.
func (a *agent) call(t *testing.T, access, tool string, args any, out any) toolAnswer {
	t.Helper()
	res := a.rpc(t, access, "tools/call", map[string]any{"name": tool, "arguments": args})
	var r struct {
		Result struct {
			Content []struct{ Type, Text string } `json:"content"`
			IsError bool                          `json:"isError"`
		} `json:"result"`
	}
	if res.status != http.StatusOK || json.Unmarshal([]byte(res.body), &r) != nil || len(r.Result.Content) != 1 {
		t.Fatalf("%s = %d %s", tool, res.status, res.body)
	}
	got := toolAnswer{r.Result.Content[0].Text, r.Result.IsError, res.text}
	if !got.isError && out != nil {
		if err := json.Unmarshal([]byte(got.text), out); err != nil {
			t.Fatalf("%s: %v: %s", tool, err, got.text)
		}
	}
	return got
}

// wantInvalidToken fails unless /mcp answers 401 with the challenge and
// invalid_token for the access token.
func (a *agent) wantInvalidToken(t *testing.T, what, access string) {
	t.Helper()
	res := a.rpc(t, access, "tools/list", nil)
	want := `Bearer resource_metadata="` + a.p.app + `/.well-known/oauth-protected-resource/mcp", scope="decks", error="invalid_token"`
	if res.status != http.StatusUnauthorized || res.res.Header.Get("WWW-Authenticate") != want {
		t.Errorf("%s on /mcp = %d %q %s, want 401 with %q", what, res.status, res.res.Header.Get("WWW-Authenticate"), res.body, want)
	}
}

// apiStatus is the status of GET path on /api with the access token.
func (a *agent) apiStatus(t *testing.T, access, path string) int {
	t.Helper()
	return a.p.getAs(t, newClient(t, "agent"), a.p.app+path, map[string]string{"Authorization": "Bearer " + access}).status
}

// The slides of the deck the agent publishes: three pages, the last one
// with the next steps.
const retroSlides = "---\ntitle: Kiwano retrospective\ntags: [retro]\n---\n\n# Kiwano retrospective\n\nHow the kiwano launch went.\n\n" +
	"---\n\n# What went well\n\nThe kiwano beta shipped on time.\n\n" +
	"---\n\n# Next steps\n\nMove the kiwano billing to the new plan.\n"

// TestMCP walks what an MCP client does from the server URL alone (SC-002
// of #7): discovery, registration, the authorization code flow with PKCE
// through local sign-in and consent, the code exchange and a refresh;
// then publishing with the OAuth token and the three tools, a second user
// who learns nothing of a deck she may not see, the tokens /mcp refuses
// (SC-004), and the server log, which shows no token, code or secret
// (SC-006).
func TestMCP(t *testing.T) {
	p := startProduct(t, "")
	admin := p.token(t, "admin")
	ids := map[string]int64{}
	for _, u := range []string{"aiko", "ben"} {
		var got apiUser
		p.sendJSON(t, admin, "POST", "/api/admin/users", `{"username":"`+u+`","password":"`+u+`-password-1","role":"user"}`, http.StatusCreated, &got)
		ids[u] = got.ID
	}
	var team apiGroup
	p.sendJSON(t, admin, "POST", "/api/admin/groups", `{"name":"team"}`, http.StatusCreated, &team)
	p.sendJSON(t, admin, "PUT", "/api/admin/groups/"+strconv.FormatInt(team.ID, 10)+"/members/"+strconv.FormatInt(ids["aiko"], 10), "", http.StatusNoContent, nil)

	var seen []string // every token, code, secret, verifier and state handed out
	server := discover(t, p, &seen)
	claude := server.registered(t, "Claude", "client_secret_basic")

	first, aikoBrowser := claude.signedIn(t, "aiko", "aiko-password-1")
	refreshed := claude.issued(t, "the refresh", claude.refresh(t, first.Refresh))
	if refreshed.Access == first.Access || refreshed.Refresh == first.Refresh {
		t.Errorf("the refresh gave the same tokens again")
	}
	t.Run("a refresh token works once", func(t *testing.T) {
		if res := claude.refresh(t, first.Refresh); res.status != http.StatusBadRequest || !strings.Contains(res.body, `"invalid_grant"`) {
			t.Errorf("the used refresh token = %d %s, want 400 invalid_grant", res.status, res.body)
		}
	})
	aiko := refreshed.Access
	bearer := map[string]string{"Authorization": "Bearer " + aiko}

	var me struct{ Username string }
	p.sendJSON(t, bearer, "GET", "/api/me", "", http.StatusOK, &me)
	if me.Username != "aiko" {
		t.Fatalf("GET /api/me with the OAuth token = %+v, want aiko", me)
	}
	body, ct := deckForm(t, "kiwano-retro", []byte(retroSlides), map[string][]byte{"index.html": []byte("<p>kiwano")})
	pub := p.do(t, newClient(t, "agent"), "POST", p.app+"/api/decks", body, map[string]string{"Content-Type": ct, "Authorization": bearer["Authorization"]})
	var deck struct{ ID string }
	if pub.status != http.StatusCreated || json.Unmarshal([]byte(pub.body), &deck) != nil || deck.ID == "" {
		t.Fatalf("publish with the OAuth token = %d %s", pub.status, pub.body)
	}
	deckURL := p.app + "/decks/" + deck.ID

	t.Run("search_decks", func(t *testing.T) {
		var found struct {
			Decks []struct {
				ID, Title, URL, Snippet string
				Tags                    []string
			}
			More bool
		}
		if r := server.call(t, aiko, "search_decks", map[string]any{"query": "kiwano billing"}, &found); r.isError {
			t.Fatalf("search_decks = %s", r.text)
		}
		if len(found.Decks) != 1 || found.More {
			t.Fatalf("search_decks = %+v, want the one deck", found)
		}
		d := found.Decks[0]
		if d.ID != deck.ID || d.Title != "Kiwano retrospective" || d.URL != deckURL || strings.Join(d.Tags, ",") != "retro" || !strings.Contains(d.Snippet, "kiwano") {
			t.Errorf("search_decks hit = %+v, want the deck at %s with a snippet", d, deckURL)
		}
	})

	t.Run("read_deck", func(t *testing.T) {
		var read struct {
			ID, Title, URL string
			PageCount      int `json:"page_count"`
			Pages          []struct {
				Page          int
				URL, Markdown string
			}
		}
		if r := server.call(t, aiko, "read_deck", map[string]any{"deck_id": deck.ID}, &read); r.isError {
			t.Fatalf("read_deck = %s", r.text)
		}
		if read.ID != deck.ID || read.URL != deckURL || read.PageCount != 3 || len(read.Pages) != 3 {
			t.Fatalf("read_deck = %+v, want 3 pages", read)
		}
		for i, pg := range read.Pages {
			if pg.Page != i+1 || pg.URL != deckURL+"/"+strconv.Itoa(i+1) {
				t.Errorf("page %d = %d at %s, want %s/%d", i+1, pg.Page, pg.URL, deckURL, i+1)
			}
		}
		if !strings.Contains(read.Pages[2].Markdown, "# Next steps") || !strings.Contains(read.Pages[2].Markdown, "Move the kiwano billing to the new plan.") {
			t.Errorf("page 3 = %q, want the next steps", read.Pages[2].Markdown)
		}
		if r := server.call(t, aiko, "read_deck", map[string]any{"deck_id": deck.ID, "from_page": 3, "to_page": 3}, &read); r.isError || len(read.Pages) != 1 || read.Pages[0].Page != 3 {
			t.Errorf("read_deck of page 3 = %s", r.text)
		}
		// The page URL opens the app's page of the deck.
		if page := p.getAs(t, newClient(t, "signed out"), deckURL+"/3", nil); page.status != http.StatusFound {
			t.Errorf("signed-out GET %s/3 = %d, want the sign-in redirect", deckURL, page.status)
		}
		if page := p.getAs(t, aikoBrowser, deckURL+"/3", nil); page.status != http.StatusOK || !strings.Contains(page.body, "<html") {
			t.Errorf("aiko's GET %s/3 = %d, want the app's page", deckURL, page.status)
		}
	})

	t.Run("set_visibility", func(t *testing.T) {
		var got struct {
			ID, Level string
			Groups    []string
		}
		if r := server.call(t, aiko, "set_visibility", map[string]any{"deck_id": deck.ID, "level": "groups", "groups": []string{"team"}}, &got); r.isError {
			t.Fatalf("set_visibility = %s", r.text)
		}
		if got.ID != deck.ID || got.Level != "groups" || strings.Join(got.Groups, ",") != "team" {
			t.Errorf("set_visibility = %+v, want groups [team]", got)
		}
		var vis struct {
			Level  string
			Groups []struct{ ID int64 }
		}
		p.sendJSON(t, bearer, "GET", "/api/decks/"+deck.ID+"/visibility", "", http.StatusOK, &vis)
		if vis.Level != "groups" || len(vis.Groups) != 1 || vis.Groups[0].ID != team.ID {
			t.Errorf("GET visibility after set_visibility = %+v, want the team group", vis)
		}
	})

	// Ben is not in the team: every tool answers him as for a deck that
	// does not exist, byte for byte.
	cursor := server.registered(t, "Cursor", "none")
	benTokens, _ := cursor.signedIn(t, "ben", "ben-password-1")
	ben := benTokens.Access
	t.Run("another user learns nothing", func(t *testing.T) {
		none := server.call(t, ben, "search_decks", map[string]any{"query": "zzznothing"}, nil)
		if s := server.call(t, ben, "search_decks", map[string]any{"query": "kiwano"}, nil); s.raw != none.raw || s.isError {
			t.Errorf("ben's search_decks kiwano =\n%s\nwant the answer to a search for nothing:\n%s", s.raw, none.raw)
		}
		if s := server.call(t, ben, "search_decks", map[string]any{"tag": "retro"}, nil); s.text != none.text {
			t.Errorf("ben's search_decks tag retro = %s, want %s", s.text, none.text)
		}
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"read_deck", map[string]any{"from_page": 3}},
			{"set_visibility", map[string]any{"level": "public"}},
		} {
			hidden, missing := map[string]any{"deck_id": deck.ID}, map[string]any{"deck_id": missingID}
			for k, v := range c.args {
				hidden[k], missing[k] = v, v
			}
			h := server.call(t, ben, c.tool, hidden, nil)
			m := server.call(t, ben, c.tool, missing, nil)
			if !h.isError || h.raw != m.raw || strings.Contains(h.raw, "iwano") {
				t.Errorf("ben's %s of the team deck =\n%s\nwant a missing deck's answer:\n%s", c.tool, h.raw, m.raw)
			}
		}
		var vis struct{ Level string }
		p.sendJSON(t, bearer, "GET", "/api/decks/"+deck.ID+"/visibility", "", http.StatusOK, &vis)
		if vis.Level != "groups" {
			t.Errorf("after ben's set_visibility the level is %q, want groups", vis.Level)
		}
		// Ben's token works: once the deck is for everyone signed in, he
		// finds it.
		if r := server.call(t, aiko, "set_visibility", map[string]any{"deck_id": deck.ID, "level": "signed_in"}, nil); r.isError {
			t.Fatalf("set_visibility signed_in = %s", r.text)
		}
		var found struct{ Decks []struct{ ID string } }
		if server.call(t, ben, "search_decks", map[string]any{"query": "kiwano"}, &found); len(found.Decks) != 1 || found.Decks[0].ID != deck.ID {
			t.Errorf("ben's search_decks of the signed-in deck = %+v, want it", found)
		}
	})

	t.Run("tokens /mcp refuses", func(t *testing.T) {
		// A token for /api alone works there and not on /mcp; one for
		// /mcp alone, the other way round.
		apiOnly, _ := claude.signedIn(t, "aiko", "aiko-password-1", p.app+"/api")
		if s := claude.apiStatus(t, apiOnly.Access, "/api/me"); s != http.StatusOK {
			t.Errorf("the /api token on GET /api/me = %d, want 200", s)
		}
		claude.wantInvalidToken(t, "a token for /api alone", apiOnly.Access)
		mcpOnly, _ := claude.signedIn(t, "aiko", "aiko-password-1", server.resource)
		if r := server.call(t, mcpOnly.Access, "search_decks", map[string]any{"query": "kiwano"}, nil); r.isError {
			t.Errorf("the /mcp token on search_decks = %s", r.text)
		}
		if s := claude.apiStatus(t, mcpOnly.Access, "/api/me"); s != http.StatusUnauthorized {
			t.Errorf("the /mcp token on GET /api/me = %d, want 401", s)
		}

		// No setting lowers the hour an access token lives, so the test
		// moves its expiry into the past in the product's own database.
		expiring := server.registered(t, "Expiring", "none")
		exp, _ := expiring.signedIn(t, "aiko", "aiko-password-1")
		if r := server.call(t, exp.Access, "search_decks", map[string]any{"query": "kiwano"}, nil); r.isError {
			t.Fatalf("the fresh token = %s", r.text)
		}
		db, err := sql.Open("sqlite", "file:"+filepath.Join(p.dataDir, "slidev-spot.db")+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		res, err := db.Exec(`UPDATE oauth_tokens SET expires_at = ? WHERE client_id = ? AND kind = 'access'`, time.Now().Add(-time.Second).UnixMilli(), expiring.clientID)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("expiring the access token changed %d rows, want 1", n)
		}
		expiring.wantInvalidToken(t, "an expired token", exp.Access)
		if s := expiring.apiStatus(t, exp.Access, "/api/me"); s != http.StatusUnauthorized {
			t.Errorf("an expired token on GET /api/me = %d, want 401", s)
		}
		// Its refresh token still gives a new one.
		renewed := expiring.issued(t, "the refresh of an expired token", expiring.refresh(t, exp.Refresh))

		// Revoking the client on Settings ends its tokens at once.
		del := p.do(t, aikoBrowser, "DELETE", p.app+"/api/oauth/clients/"+url.PathEscape(expiring.clientID), nil, map[string]string{"Origin": p.app})
		if del.status != http.StatusNoContent {
			t.Fatalf("DELETE /api/oauth/clients/{id} = %d %s", del.status, del.body)
		}
		expiring.wantInvalidToken(t, "a revoked token", renewed.Access)
		if s := expiring.apiStatus(t, renewed.Access, "/api/me"); s != http.StatusUnauthorized {
			t.Errorf("a revoked token on GET /api/me = %d, want 401", s)
		}
		if res := expiring.refresh(t, renewed.Refresh); res.status != http.StatusBadRequest || !strings.Contains(res.body, `"invalid_grant"`) {
			t.Errorf("a revoked refresh token = %d %s, want 400 invalid_grant", res.status, res.body)
		}
		// The other clients go on.
		if r := server.call(t, aiko, "search_decks", map[string]any{"query": "kiwano"}, nil); r.isError {
			t.Errorf("Claude's token after revoking another client = %s", r.text)
		}
		for _, tok := range []string{"", "ssp_not-a-token", "not-a-token"} {
			res := server.rpc(t, tok, "tools/list", nil)
			if res.status != http.StatusUnauthorized {
				t.Errorf("POST /mcp with the token %q = %d, want 401", tok, res.status)
			}
		}
	})

	t.Run("the log holds no token, code or secret", func(t *testing.T) {
		out := p.logs.String()
		if len(seen) < 25 {
			t.Fatalf("only %d secrets seen", len(seen))
		}
		for _, s := range seen {
			if len(s) < 8 {
				t.Fatalf("the secret %q is too short to look for", s)
			}
			if strings.Contains(out, s) {
				t.Errorf("the product output contains %q", s)
			}
		}
		for _, s := range []string{"kiwano billing", "zzznothing", `"deck_id"`, "Bearer"} {
			if strings.Contains(out, s) {
				t.Errorf("the product output shows a tool's arguments or a header: %q", s)
			}
		}
		for _, want := range []string{"msg=\"mcp tool call\" tool=search_decks", "tool=read_deck", "tool=set_visibility", "msg=\"oauth request refused\" endpoint=token category=invalid_grant"} {
			if !strings.Contains(out, want) {
				t.Errorf("no log line with %s:\n%s", want, out)
			}
		}
	})
}
