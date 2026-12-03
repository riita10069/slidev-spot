package appserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/oauth"
)

const oauthRedirect = "http://127.0.0.1:9/callback"

// The regular expressions the fixed-layer client reads the consent page
// with: the first form, and the hidden inputs in it.
var (
	consentFormRe  = regexp.MustCompile(`<form[^>]*action="([^"]+)"[^>]*>([\s\S]*?)</form>`)
	consentInputRe = regexp.MustCompile(`<input[^>]*name="([^"]+)"[^>]*value="([^"]*)"`)
	consentButton  = regexp.MustCompile(`<button[^>]*>`)
	base64URLRe    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// oauthClient is a client registered at /oauth/register.
type oauthClient struct {
	ID, Secret, Redirect string
	Method               string
}

// pkce is a code verifier and its S256 challenge.
type pkce struct{ verifier, challenge string }

func newPKCE() pkce {
	b := make([]byte, 32)
	rand.Read(b)
	v := base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(v))
	return pkce{verifier: v, challenge: base64.RawURLEncoding.EncodeToString(sum[:])}
}

// sendBody sends body as is with the content type, the session cookie and the
// headers.
func (f *apiFixture) sendBody(method, path, contentType, body, session string, headers map[string]string) reply {
	f.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, f.base+path, r)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: f.cookie, Value: session})
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return reply{rec.Code, rec.Result().Header, rec.Body.String()}
}

// postForm posts v form-encoded.
func (f *apiFixture) postForm(path string, v url.Values, session string, headers map[string]string) reply {
	f.t.Helper()
	return f.sendBody("POST", path, "application/x-www-form-urlencoded", v.Encode(), session, headers)
}

// get is a plain GET (no fetch metadata) with the session cookie and the headers.
func (f *apiFixture) get(path, session string, headers map[string]string) reply {
	f.t.Helper()
	return f.sendBody("GET", path, "", "", session, headers)
}

// register registers a client of name with the auth method and grants
// (nil for the default) at the one redirect URI oauthRedirect.
func (f *apiFixture) register(name, method string, grants []string) oauthClient {
	f.t.Helper()
	m := map[string]any{"client_name": name, "redirect_uris": []string{oauthRedirect}, "token_endpoint_auth_method": method}
	if grants != nil {
		m["grant_types"] = grants
	}
	r := f.send("POST", "/oauth/register", m, "")
	if r.status != http.StatusCreated {
		f.t.Fatalf("register: %d %s", r.status, r.body)
	}
	var out struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || out.ClientID == "" {
		f.t.Fatalf("register body %s: %v", r.body, err)
	}
	return oauthClient{ID: out.ClientID, Secret: out.ClientSecret, Redirect: oauthRedirect, Method: method}
}

// authorizeQuery is a good authorization request of c with p and state.
func authorizeQuery(c oauthClient, p pkce, state string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {c.ID},
		"redirect_uri":          {c.Redirect},
		"code_challenge":        {p.challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"scope":                 {"decks"},
	}
}

func authorizePath(q url.Values) string { return "/oauth/authorize?" + q.Encode() }

// consentForm is the first form of a consent page as the fixed-layer
// client reads it.
type consentForm struct {
	action string
	fields url.Values
	inner  string
}

func parseForms(t *testing.T, body string) []consentForm {
	t.Helper()
	var out []consentForm
	for _, m := range consentFormRe.FindAllStringSubmatch(body, -1) {
		fields := url.Values{}
		for _, in := range consentInputRe.FindAllStringSubmatch(m[2], -1) {
			fields.Add(in[1], in[2])
		}
		out = append(out, consentForm{action: m[1], fields: fields, inner: m[2]})
	}
	return out
}

// consent opens the authorization request at path as the session's user
// and returns the pending request's ID from the approve form.
func (f *apiFixture) consent(session, path string) string {
	f.t.Helper()
	r := f.get(path, session, nil)
	if r.status != http.StatusOK {
		f.t.Fatalf("authorize = %d %q %s, want the consent page", r.status, r.header.Get("Location"), r.body)
	}
	forms := parseForms(f.t, r.body)
	if len(forms) == 0 {
		f.t.Fatalf("no form on the consent page:\n%s", r.body)
	}
	id := forms[0].fields.Get("request")
	if id == "" {
		f.t.Fatalf("no request field in %v", forms[0].fields)
	}
	return id
}

func (f *apiFixture) decide(session, id, decision string) reply {
	f.t.Helper()
	return f.postForm(oauthDecisionPath, url.Values{"request": {id}, "decision": {decision}}, session, map[string]string{"Origin": f.base})
}

func (f *apiFixture) resume(session, id string) reply {
	f.t.Helper()
	return f.get(oauthContinuePath+"?"+url.Values{"request": {id}}.Encode(), session, nil)
}

// wantContinue checks that r is the decision's redirect to resume id.
func wantContinue(t *testing.T, r reply, id string) {
	t.Helper()
	to := oauthContinuePath + "?" + url.Values{"request": {id}}.Encode()
	if r.status != http.StatusFound || r.header.Get("Location") != to {
		t.Fatalf("decision = %d %q, want 302 %s (%s)", r.status, r.header.Get("Location"), to, r.body)
	}
}

// callback checks that r redirects to the client's redirect URI and
// returns that redirect's query.
func callback(t *testing.T, r reply, redirect string) url.Values {
	t.Helper()
	loc := r.header.Get("Location")
	if r.status != http.StatusFound || !strings.HasPrefix(loc, redirect+"?") {
		t.Fatalf("= %d %q, want 302 to %s?... (%s)", r.status, loc, redirect, r.body)
	}
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

// wantErrorPage checks that r is the HTML error page, 400, sending nobody anywhere.
func wantErrorPage(t *testing.T, r reply) {
	t.Helper()
	if r.status != http.StatusBadRequest || r.header.Get("Location") != "" ||
		!strings.HasPrefix(r.header.Get("Content-Type"), "text/html") || !strings.Contains(r.body, "<html") {
		t.Fatalf("= %d Location %q Content-Type %q, want the 400 error page (%s)", r.status, r.header.Get("Location"), r.header.Get("Content-Type"), r.body)
	}
	if strings.Contains(r.body, "<form") {
		t.Errorf("the error page has a form:\n%s", r.body)
	}
}

// approve walks the authorization of c with p and state as the session's
// user and returns the code.
func (f *apiFixture) approve(session string, c oauthClient, p pkce, state string) string {
	f.t.Helper()
	id := f.consent(session, authorizePath(authorizeQuery(c, p, state)))
	wantContinue(f.t, f.decide(session, id, "approve"), id)
	q := callback(f.t, f.resume(session, id), c.Redirect)
	if q.Get("state") != state || q.Get("code") == "" || q.Has("error") {
		f.t.Fatalf("callback query = %v", q)
	}
	return q.Get("code")
}

type oauthTokenReply struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	Description  string `json:"error_description"`
}

// token posts form to the token endpoint, with the headers.
func (f *apiFixture) token(form url.Values, headers map[string]string) (reply, oauthTokenReply) {
	f.t.Helper()
	r := f.postForm(oauthTokenPath, form, "", headers)
	var out oauthTokenReply
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		f.t.Fatalf("token body %q: %v", r.body, err)
	}
	if r.header.Get("Cache-Control") != "no-store" {
		f.t.Errorf("token Cache-Control = %q, want no-store", r.header.Get("Cache-Control"))
	}
	return r, out
}

func codeForm(c oauthClient, code, verifier string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.Redirect},
		"client_id": {c.ID}, "code_verifier": {verifier}}
}

// wantTokens checks a good token answer.
func wantTokens(t *testing.T, r reply, tok oauthTokenReply) {
	t.Helper()
	if r.status != http.StatusOK || tok.TokenType != "Bearer" || tok.ExpiresIn != 3600 || tok.Scope != "decks" ||
		!strings.HasPrefix(tok.AccessToken, oauth.AccessTokenPrefix) {
		t.Fatalf("token = %d %s", r.status, r.body)
	}
}

func wantTokenError(t *testing.T, r reply, tok oauthTokenReply, status int, code string) {
	t.Helper()
	if r.status != status || tok.Error != code || tok.AccessToken != "" {
		t.Fatalf("token = %d %s, want %d %s", r.status, r.body, status, code)
	}
}

func basicAuth(c oauthClient, secret string) map[string]string {
	return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString(
		[]byte(url.QueryEscape(c.ID)+":"+url.QueryEscape(secret)))}
}

func (f *apiFixture) accessUser(token string) int64 {
	f.t.Helper()
	uid, _, err := f.oauth.AuthenticateAccess(context.Background(), token, f.oauth.MCPResource())
	if err != nil {
		f.t.Fatalf("AuthenticateAccess: %v", err)
	}
	return uid
}

func (f *apiFixture) meID(session string) int64 {
	f.t.Helper()
	r := f.send("GET", "/api/me", nil, session)
	var me struct{ ID int64 }
	if r.status != http.StatusOK || json.Unmarshal([]byte(r.body), &me) != nil {
		f.t.Fatalf("/api/me = %d %s", r.status, r.body)
	}
	return me.ID
}

func TestOAuthFlowWithLocalSignIn(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Test Agent", "none", nil)
	if c.Secret != "" {
		t.Fatalf("a public client got a secret %q", c.Secret)
	}
	p := newPKCE()
	state := "state-" + randomID(t)
	path := authorizePath(authorizeQuery(c, p, state))

	// Signed out: to the sign-in page and back to this very request.
	r := f.get(path, "", nil)
	if r.status != http.StatusFound {
		t.Fatalf("signed out authorize = %d %s", r.status, r.body)
	}
	loc, err := url.Parse(r.header.Get("Location"))
	if err != nil || loc.Path != signInPath || loc.Host != "" {
		t.Fatalf("signed out authorize went to %q", r.header.Get("Location"))
	}
	reqURI := httptest.NewRequest("GET", f.base+path, nil).URL.RequestURI()
	if next := loc.Query().Get("next"); next != reqURI || next != path {
		t.Fatalf("next = %q, want %q", next, reqURI)
	}

	// Signed in: the consent page, read as the fixed-layer client does.
	session := f.signIn(adminName, adminPassword)
	r = f.get(path, session, nil)
	if r.status != http.StatusOK {
		t.Fatalf("signed in authorize = %d %s", r.status, r.body)
	}
	forms := parseForms(t, r.body)
	if len(forms) == 0 {
		t.Fatalf("no form:\n%s", r.body)
	}
	form := forms[0]
	if form.action != oauthDecisionPath {
		t.Errorf("action = %q, want %s", form.action, oauthDecisionPath)
	}
	id := form.fields.Get("request")
	if len(form.fields) != 2 || len(form.fields["request"]) != 1 || len(form.fields["decision"]) != 1 ||
		form.fields.Get("decision") != "approve" || !base64URLRe.MatchString(id) {
		t.Fatalf("fields = %v, want exactly request=<base64url> and decision=approve", form.fields)
	}
	buttons := consentButton.FindAllString(form.inner, -1)
	if len(buttons) != 1 || !strings.HasPrefix(buttons[0], `<button type="submit"`) || strings.Contains(buttons[0], "name=") {
		t.Errorf("buttons = %q, want one <button type=\"submit\" without a name", buttons)
	}

	// The decision posts the fields and goes on to resume.
	r = f.postForm(form.action, form.fields, session, map[string]string{"Origin": f.base})
	wantContinue(t, r, id)
	r = f.get(r.header.Get("Location"), session, nil)
	q := callback(t, r, oauthRedirect)
	code := q.Get("code")
	if q.Get("state") != state || code == "" || len(q) != 2 {
		t.Fatalf("callback query = %v", q)
	}

	// Resume and the decision work once.
	wantErrorPage(t, f.resume(session, id))
	wantErrorPage(t, f.decide(session, id, "approve"))

	// The code for tokens.
	r, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(t, r, tok)
	if uid := f.accessUser(tok.AccessToken); uid != f.meID(session) {
		t.Errorf("the token is user %d's, want the signed-in user's %d", uid, f.meID(session))
	}
	if _, _, err := f.oauth.AuthenticateAccess(context.Background(), tok.AccessToken, f.oauth.APIResource()); err != nil {
		t.Errorf("without resource=, the token is for the API too: %v", err)
	}
}

// randomID is 16 random bytes in base64url.
func randomID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestOAuthSignedOutWithSSO(t *testing.T) {
	f := newSSOFixture(t, appURL)
	c := f.register("SSO Agent", "none", nil)
	p := newPKCE()
	state := "sso-state-" + randomID(t)
	path := authorizePath(authorizeQuery(c, p, state))

	r := f.navigate(path, "cross-site")
	start := ssoStartPath + "?" + url.Values{"next": {path}}.Encode()
	if r.status != http.StatusFound || r.header.Get("Location") != start {
		t.Fatalf("signed out authorize = %d %q, want 302 %s", r.status, r.header.Get("Location"), start)
	}
	loc, _ := url.Parse(r.header.Get("Location"))
	next := loc.Query().Get("next")
	if next != path {
		t.Fatalf("next = %q, want %q", next, path)
	}

	// Through the provider and back to the request, now signed in.
	fl := f.begin(next)
	r = f.back(fl, url.Values{"code": {f.idp.grant(fl, "dana", nil, nil)}, "state": {fl.state}})
	if r.status != http.StatusFound || r.header.Get("Location") != path {
		t.Fatalf("callback = %d %q, want 302 %s (%s)", r.status, r.header.Get("Location"), path, f.log)
	}
	session := r.cookie(t)
	r = f.navigate(r.header.Get("Location"), "cross-site", session)
	if r.status != http.StatusOK || !strings.Contains(r.body, "dana@example.com") {
		t.Fatalf("authorize after SSO = %d %s", r.status, r.body)
	}
	forms := parseForms(t, r.body)
	if len(forms) != 2 || forms[0].fields.Get("decision") != "approve" {
		t.Fatalf("forms = %+v", forms)
	}
	id := forms[0].fields.Get("request")
	wantContinue(t, f.decide(session.Value, id, "approve"), id)
	code := callback(t, f.resume(session.Value, id), oauthRedirect).Get("code")
	rr, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(t, rr, tok)
	if uid := f.accessUser(tok.AccessToken); uid != f.meID(session.Value) {
		t.Errorf("token user %d, want %d", uid, f.meID(session.Value))
	}
}

func TestOAuthPKCEMismatch(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	code := f.approve(session, c, p, "s1")

	r, tok := f.token(codeForm(c, code, newPKCE().verifier), nil)
	wantTokenError(t, r, tok, http.StatusBadRequest, "invalid_grant")
	// The failed attempt used the code up.
	r, tok = f.token(codeForm(c, code, p.verifier), nil)
	wantTokenError(t, r, tok, http.StatusBadRequest, "invalid_grant")
}

func TestOAuthCodeReuse(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	code := f.approve(session, c, p, "s1")

	r, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(t, r, tok)
	r, tok = f.token(codeForm(c, code, p.verifier), nil)
	wantTokenError(t, r, tok, http.StatusBadRequest, "invalid_grant")
}

func TestOAuthAuthorizeErrors(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	good := func() url.Values { return authorizeQuery(c, p, "st-1") }

	// No redirect to an address nobody registered: the error page.
	for name, edit := range map[string]func(url.Values){
		"unregistered redirect": func(q url.Values) { q.Set("redirect_uri", "http://127.0.0.1:9/other") },
		"redirect with a slash": func(q url.Values) { q.Set("redirect_uri", oauthRedirect+"/") },
		"evil redirect":         func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") },
		"unknown client_id":     func(q url.Values) { q.Set("client_id", "no-such-client") },
		"duplicated client_id":  func(q url.Values) { q.Add("client_id", c.ID) },
		"duplicated redirect":   func(q url.Values) { q.Add("redirect_uri", oauthRedirect) },
		"no client_id":          func(q url.Values) { q.Del("client_id") },
		"no redirect_uri":       func(q url.Values) { q.Del("redirect_uri") },
	} {
		t.Run(name, func(t *testing.T) {
			q := good()
			edit(q)
			for _, s := range []string{"", session} {
				r := f.get(authorizePath(q), s, nil)
				wantErrorPage(t, r)
			}
		})
	}

	// Any other bad parameter goes back to the client with error= and state.
	for _, tt := range []struct {
		name, code string
		edit       func(url.Values)
	}{
		{"response_type token", "unsupported_response_type", func(q url.Values) { q.Set("response_type", "token") }},
		{"no response_type", "invalid_request", func(q url.Values) { q.Del("response_type") }},
		{"no code_challenge", "invalid_request", func(q url.Values) { q.Del("code_challenge") }},
		{"method plain", "invalid_request", func(q url.Values) {
			q.Set("code_challenge_method", "plain")
			q.Set("code_challenge", p.verifier)
		}},
		{"no method", "invalid_request", func(q url.Values) { q.Del("code_challenge_method") }},
		{"bad challenge", "invalid_request", func(q url.Values) { q.Set("code_challenge", "short") }},
		{"duplicated state", "invalid_request", func(q url.Values) { q.Add("state", "st-2") }},
		{"scope admin", "invalid_scope", func(q url.Values) { q.Set("scope", "admin") }},
		{"scope decks admin", "invalid_scope", func(q url.Values) { q.Set("scope", "decks admin") }},
		{"resource elsewhere", "invalid_target", func(q url.Values) { q.Set("resource", "https://elsewhere/") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := good()
			tt.edit(q)
			// Signed in or not, the request is refused before any sign-in.
			for _, s := range []string{"", session} {
				back := callback(t, f.get(authorizePath(q), s, nil), oauthRedirect)
				wantState := "st-1"
				if tt.name == "duplicated state" {
					wantState = ""
				}
				if back.Get("error") != tt.code || back.Get("state") != wantState || back.Has("code") {
					t.Errorf("callback query = %v, want error=%s state=%q", back, tt.code, wantState)
				}
			}
		})
	}

	// The resources this server issues tokens for are fine.
	q := good()
	q["resource"] = []string{f.oauth.MCPResource(), f.oauth.APIResource() + "/"}
	f.consent(session, authorizePath(q))
}

func TestOAuthDeny(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	id := f.consent(session, authorizePath(authorizeQuery(c, p, "deny-state")))
	wantContinue(t, f.decide(session, id, "deny"), id)
	q := callback(t, f.resume(session, id), oauthRedirect)
	if q.Get("error") != "access_denied" || q.Get("state") != "deny-state" || q.Has("code") {
		t.Fatalf("callback query = %v", q)
	}
	// Approving afterwards does not work either.
	wantErrorPage(t, f.decide(session, id, "approve"))
	// No consent was recorded.
	if cs, err := f.oauth.ListConsents(context.Background(), f.meID(session)); err != nil || len(cs) != 0 {
		t.Errorf("consents after a deny = %v, %v", cs, err)
	}
}

func TestOAuthDecisionByAnotherUser(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "mallory", "mallory-password-1", "user")
	mallory := f.signIn("mallory", "mallory-password-1")

	id := f.consent(admin, authorizePath(authorizeQuery(c, p, "st")))
	for _, d := range []string{"approve", "deny"} {
		wantErrorPage(t, f.decide(mallory, id, d))
	}
	wantErrorPage(t, f.decide("", id, "approve"))
	// Nor can they resume it.
	wantErrorPage(t, f.resume(mallory, id))

	wantContinue(t, f.decide(admin, id, "approve"), id)
	// Not even once decided.
	wantErrorPage(t, f.resume(mallory, id))
	code := callback(t, f.resume(admin, id), oauthRedirect).Get("code")
	r, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(t, r, tok)
	if uid := f.accessUser(tok.AccessToken); uid != f.meID(admin) {
		t.Errorf("token user %d, want the admin %d", uid, f.meID(admin))
	}

	// A decision from another origin is refused, by isolate or by the
	// decision's own check.
	id = f.consent(admin, authorizePath(authorizeQuery(c, p, "st")))
	r = f.postForm(oauthDecisionPath, url.Values{"request": {id}, "decision": {"approve"}}, admin, map[string]string{"Origin": "https://evil.example"})
	if r.status != http.StatusForbidden || r.header.Get("Location") != "" {
		t.Errorf("foreign Origin decision = %d %q", r.status, r.header.Get("Location"))
	}
	r = f.postForm(oauthDecisionPath, url.Values{"request": {id}, "decision": {"approve"}}, admin, map[string]string{"Referer": "https://evil.example/page"})
	if r.status != http.StatusForbidden || r.header.Get("Location") != "" {
		t.Errorf("foreign Referer decision = %d %q", r.status, r.header.Get("Location"))
	}
	wantContinue(t, f.decide(admin, id, "approve"), id)
}

func TestOAuthRefreshRotation(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", []string{"authorization_code", "refresh_token"})
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	code := f.approve(session, c, p, "st")
	r, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(t, r, tok)
	if !strings.HasPrefix(tok.RefreshToken, oauth.RefreshTokenPrefix) {
		t.Fatalf("refresh_token = %q", tok.RefreshToken)
	}

	refresh := func(rt string) (reply, oauthTokenReply) {
		return f.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {c.ID}}, nil)
	}
	r, next := refresh(tok.RefreshToken)
	wantTokens(t, r, next)
	if next.RefreshToken == "" || next.RefreshToken == tok.RefreshToken || next.AccessToken == tok.AccessToken {
		t.Fatalf("refresh gave %+v after %+v", next, tok)
	}
	if uid := f.accessUser(next.AccessToken); uid != f.meID(session) {
		t.Errorf("refreshed token user %d", uid)
	}
	r, old := refresh(tok.RefreshToken)
	wantTokenError(t, r, old, http.StatusBadRequest, "invalid_grant")
	r, again := refresh(next.RefreshToken)
	wantTokens(t, r, again)

	// A client without the refresh grant gets no refresh token.
	once := f.register("Once", "none", []string{"authorization_code"})
	code = f.approve(session, once, p, "st")
	r, tok = f.token(codeForm(once, code, p.verifier), nil)
	wantTokens(t, r, tok)
	if tok.RefreshToken != "" || strings.Contains(r.body, "refresh_token") {
		t.Errorf("a client without the refresh grant got %s", r.body)
	}
}

func TestOAuthConfidentialClient(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	r := f.send("POST", "/oauth/register", map[string]any{"client_name": "Server App", "redirect_uris": []string{oauthRedirect},
		"token_endpoint_auth_method": "client_secret_basic"}, "")
	if r.status != http.StatusCreated || r.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("register = %d %s", r.status, r.body)
	}
	var reg map[string]any
	if err := json.Unmarshal([]byte(r.body), &reg); err != nil {
		t.Fatal(err)
	}
	secret, _ := reg["client_secret"].(string)
	if !strings.HasPrefix(secret, oauth.ClientSecretPrefix) {
		t.Fatalf("client_secret = %v", reg["client_secret"])
	}
	if exp, ok := reg["client_secret_expires_at"]; !ok || exp != float64(0) {
		t.Errorf("client_secret_expires_at = %v (present %v), want 0", exp, ok)
	}
	if reg["token_endpoint_auth_method"] != "client_secret_basic" || reg["client_name"] != "Server App" {
		t.Errorf("registration = %v", reg)
	}
	c := oauthClient{ID: reg["client_id"].(string), Secret: secret, Redirect: oauthRedirect}

	// A public client's registration has neither.
	r = f.send("POST", "/oauth/register", map[string]any{"client_name": "CLI", "redirect_uris": []string{oauthRedirect},
		"token_endpoint_auth_method": "none"}, "")
	if r.status != http.StatusCreated || strings.Contains(r.body, "client_secret") {
		t.Errorf("public registration = %d %s", r.status, r.body)
	}

	p := newPKCE()
	session := f.signIn(adminName, adminPassword)

	// Basic auth works.
	code := f.approve(session, c, p, "st")
	form := codeForm(c, code, p.verifier)
	form.Del("client_id")
	rr, tok := f.token(form, basicAuth(c, c.Secret))
	wantTokens(t, rr, tok)

	// A wrong secret is invalid_client, with a challenge for Basic.
	code = f.approve(session, c, p, "st")
	form = codeForm(c, code, p.verifier)
	form.Del("client_id")
	rr, tok = f.token(form, basicAuth(c, oauth.ClientSecretPrefix+"wrong"))
	wantTokenError(t, rr, tok, http.StatusUnauthorized, "invalid_client")
	if !strings.HasPrefix(rr.header.Get("WWW-Authenticate"), "Basic") {
		t.Errorf("WWW-Authenticate = %q", rr.header.Get("WWW-Authenticate"))
	}
	// No secret at all is invalid_client too.
	rr, tok = f.token(codeForm(c, code, p.verifier), nil)
	wantTokenError(t, rr, tok, http.StatusUnauthorized, "invalid_client")
	// The secret in the form works (the code was not used by the failures:
	// the client authenticates first).
	form = codeForm(c, code, p.verifier)
	form.Set("client_secret", c.Secret)
	rr, tok = f.token(form, nil)
	wantTokens(t, rr, tok)
	if uid := f.accessUser(tok.AccessToken); uid != f.meID(session) {
		t.Errorf("token user %d", uid)
	}
	// Both ways at once is refused.
	code = f.approve(session, c, p, "st")
	form = codeForm(c, code, p.verifier)
	form.Set("client_secret", c.Secret)
	rr, tok = f.token(form, basicAuth(c, c.Secret))
	wantTokenError(t, rr, tok, http.StatusBadRequest, "invalid_request")
}

func TestOAuthConsentPage(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	name := `<b>Evil & "co"</b>`
	c := f.register(name, "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	path := authorizePath(authorizeQuery(c, p, "st"))

	for _, tt := range []struct {
		accept, lang, approve, deny string
	}{
		{"ja", "ja", "許可する", "拒否する"},
		{"ja-JP,ja;q=0.9,en;q=0.5", "ja", "許可する", "拒否する"},
		{"en", "en", "Allow", "Deny"},
		{"", "en", "Allow", "Deny"},
	} {
		t.Run(tt.accept, func(t *testing.T) {
			r := f.get(path, session, map[string]string{"Accept-Language": tt.accept})
			if r.status != http.StatusOK {
				t.Fatalf("authorize = %d %s", r.status, r.body)
			}
			if !strings.Contains(r.body, `<html lang="`+tt.lang+`">`) {
				t.Errorf("no <html lang=%q>:\n%s", tt.lang, r.body)
			}
			h := r.header
			if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
				h.Get("X-Frame-Options") != "DENY" || h.Get("Cache-Control") != "no-store" ||
				// no-referrer would make a browser post the form with
				// "Origin: null", which the decision refuses.
				h.Get("Referrer-Policy") != "same-origin" ||
				!strings.HasPrefix(h.Get("Content-Type"), "text/html") {
				t.Errorf("headers = %v", h)
			}
			if strings.Contains(r.body, "<b>Evil") || !strings.Contains(r.body, `&lt;b&gt;Evil &amp; &#34;co&#34;&lt;/b&gt;`) {
				t.Errorf("the client name is not escaped:\n%s", r.body)
			}
			if !strings.Contains(r.body, "<strong>127.0.0.1:9</strong>") || !strings.Contains(r.body, "<strong>"+adminName+"</strong>") {
				t.Errorf("the page does not name the host and the user:\n%s", r.body)
			}
			forms := parseForms(t, r.body)
			if len(forms) != 2 {
				t.Fatalf("%d forms, want 2", len(forms))
			}
			a, d := forms[0], forms[1]
			if a.fields.Get("decision") != "approve" || d.fields.Get("decision") != "deny" ||
				a.fields.Get("request") != d.fields.Get("request") || a.action != oauthDecisionPath || d.action != oauthDecisionPath {
				t.Errorf("forms = %+v", forms)
			}
			if !strings.Contains(a.inner, ">"+tt.approve+"</button>") || !strings.Contains(d.inner, ">"+tt.deny+"</button>") {
				t.Errorf("buttons: %q / %q, want %s / %s", a.inner, d.inner, tt.approve, tt.deny)
			}
		})
	}

	// The error page is in the language too.
	r := f.get("/oauth/authorize?client_id=x&redirect_uri=y", "", map[string]string{"Accept-Language": "ja"})
	wantErrorPage(t, r)
	if !strings.Contains(r.body, `<html lang="ja">`) || !strings.Contains(r.body, "この要求は使えません") {
		t.Errorf("ja error page:\n%s", r.body)
	}
	if r.header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("error page headers = %v", r.header)
	}
}

func TestOAuthLogHasNoSecrets(t *testing.T) {
	var buf syncBuffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f := newAPIFixture(t, appURL, log)
	public := f.register("Agent", "none", []string{"authorization_code", "refresh_token"})
	conf := f.register("Server", "client_secret_post", nil)
	session := f.signIn(adminName, adminPassword)
	state := "distinctive-state-" + randomID(t)
	p := newPKCE()

	var secrets []string
	// The public client's whole flow, with a refresh.
	id := f.consent(session, authorizePath(authorizeQuery(public, p, state)))
	wantContinue(t, f.decide(session, id, "approve"), id)
	code := callback(t, f.resume(session, id), oauthRedirect).Get("code")
	wantErrorPage(t, f.resume(session, id)) // refused
	r, tok := f.token(codeForm(public, code, p.verifier), nil)
	wantTokens(t, r, tok)
	r, next := f.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok.RefreshToken}, "client_id": {public.ID}}, nil)
	wantTokens(t, r, next)
	r, old := f.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok.RefreshToken}, "client_id": {public.ID}}, nil)
	wantTokenError(t, r, old, http.StatusBadRequest, "invalid_grant")
	secrets = append(secrets, id, code, tok.AccessToken, tok.RefreshToken, next.AccessToken, next.RefreshToken, p.verifier, p.challenge)

	// The confidential client's, with its secret and a wrong verifier.
	p2 := newPKCE()
	id2 := f.consent(session, authorizePath(authorizeQuery(conf, p2, state)))
	wantContinue(t, f.decide(session, id2, "approve"), id2)
	code2 := callback(t, f.resume(session, id2), oauthRedirect).Get("code")
	form := codeForm(conf, code2, newPKCE().verifier)
	form.Set("client_secret", conf.Secret)
	r, bad := f.token(form, nil)
	wantTokenError(t, r, bad, http.StatusBadRequest, "invalid_grant")
	secrets = append(secrets, id2, code2, conf.Secret, p2.verifier, form.Get("code_verifier"), state)

	out := buf.String()
	for _, s := range secrets {
		if s == "" {
			t.Fatal("an empty secret to look for")
		}
		if strings.Contains(out, s) {
			t.Errorf("the log contains %q:\n%s", s, out)
		}
	}
	if !regexp.MustCompile(`(?m)"oauth request refused".*category=\S+`).MatchString(out) {
		t.Errorf("no refused line with a category:\n%s", out)
	}
	for _, want := range []string{"endpoint=continue category=invalid_request", "endpoint=token category=invalid_grant"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log has no %q:\n%s", want, out)
		}
	}
}

func TestOAuthRegisterErrors(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	for _, tt := range []struct {
		name, contentType, body, code string
	}{
		{"javascript redirect", "application/json", `{"client_name":"A","redirect_uris":["javascript:alert(1)"]}`, "invalid_redirect_uri"},
		{"no redirect", "application/json", `{"client_name":"A"}`, "invalid_redirect_uri"},
		{"no client_name", "application/json", `{"redirect_uris":["` + oauthRedirect + `"]}`, "invalid_client_metadata"},
		{"implicit grant", "application/json", `{"client_name":"A","redirect_uris":["` + oauthRedirect + `"],"grant_types":["implicit"]}`, "invalid_client_metadata"},
		{"unknown auth method", "application/json", `{"client_name":"A","redirect_uris":["` + oauthRedirect + `"],"token_endpoint_auth_method":"private_key_jwt"}`, "invalid_client_metadata"},
		{"not JSON", "application/json", `client_name=A`, "invalid_client_metadata"},
		{"form content type", "application/x-www-form-urlencoded", `{"client_name":"A","redirect_uris":["` + oauthRedirect + `"]}`, "invalid_client_metadata"},
		{"too large", "application/json", `{"client_name":"A","redirect_uris":["` + oauthRedirect + `"],"x":"` + strings.Repeat("a", 65<<10) + `"}`, "invalid_client_metadata"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := f.sendBody("POST", "/oauth/register", tt.contentType, tt.body, "", nil)
			var e struct {
				Error       string `json:"error"`
				Description string `json:"error_description"`
			}
			if r.status != http.StatusBadRequest || json.Unmarshal([]byte(r.body), &e) != nil || e.Error != tt.code || e.Description == "" {
				t.Fatalf("register = %d %s, want 400 %s", r.status, r.body, tt.code)
			}
		})
	}
	// The same body under the size limit registers.
	r := f.sendBody("POST", "/oauth/register", "application/json", `{"client_name":"A","redirect_uris":["`+oauthRedirect+`"],"x":"`+strings.Repeat("a", 60<<10)+`"}`, "", nil)
	if r.status != http.StatusCreated {
		t.Errorf("register under the limit = %d %s", r.status, r.body)
	}
	// A registration from another origin's page is refused.
	r = f.sendBody("POST", "/oauth/register", "application/json", `{"client_name":"A","redirect_uris":["`+oauthRedirect+`"]}`, "", map[string]string{"Origin": "https://evil.example"})
	if r.status != http.StatusForbidden {
		t.Errorf("foreign Origin register = %d", r.status)
	}
}

func TestOAuthTokenErrors(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	code := f.approve(session, c, p, "st")
	for _, tt := range []struct {
		name   string
		status int
		code   string
		edit   func(url.Values)
	}{
		{"unknown client", 401, "invalid_client", func(v url.Values) { v.Set("client_id", "nope") }},
		{"no client", 401, "invalid_client", func(v url.Values) { v.Del("client_id") }},
		{"public client with a secret", 401, "invalid_client", func(v url.Values) { v.Set("client_secret", "x") }},
		{"no grant_type", 400, "invalid_request", func(v url.Values) { v.Del("grant_type") }},
		{"password grant", 400, "unsupported_grant_type", func(v url.Values) { v.Set("grant_type", "password") }},
		{"no verifier", 400, "invalid_request", func(v url.Values) { v.Del("code_verifier") }},
		{"repeated code", 400, "invalid_request", func(v url.Values) { v.Add("code", "x") }},
		{"resource elsewhere", 400, "invalid_target", func(v url.Values) { v.Set("resource", "https://elsewhere/") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := codeForm(c, code, p.verifier)
			tt.edit(v)
			r, tok := f.token(v, nil)
			wantTokenError(t, r, tok, tt.status, tt.code)
			if r.header.Get("WWW-Authenticate") != "" {
				t.Errorf("WWW-Authenticate without Basic: %q", r.header.Get("WWW-Authenticate"))
			}
		})
	}
	// None of those used the code; it still works, narrowed to the MCP server.
	v := codeForm(c, code, p.verifier)
	v.Set("resource", f.oauth.MCPResource())
	r, tok := f.token(v, nil)
	wantTokens(t, r, tok)
	if _, _, err := f.oauth.AuthenticateAccess(context.Background(), tok.AccessToken, f.oauth.APIResource()); err == nil {
		t.Error("a token narrowed to the MCP server lets into the API")
	}
	// A JSON body is not the token endpoint's.
	rr := f.sendBody("POST", oauthTokenPath, "application/json", `{"grant_type":"authorization_code"}`, "", nil)
	if rr.status != http.StatusBadRequest || !strings.Contains(rr.body, `"invalid_request"`) {
		t.Errorf("JSON token request = %d %s", rr.status, rr.body)
	}
}

// Behind https PUBLIC_URL, with the __Host- cookie, the flow is the same.
func TestOAuthFlowOnHTTPS(t *testing.T) {
	f := newAPIFixture(t, "https://slides.example.com", nil)
	c := f.register("Agent", "none", nil)
	p := newPKCE()
	session := f.signIn(adminName, adminPassword)
	code := f.approve(session, c, p, "st")
	r, tok := f.token(codeForm(c, code, p.verifier), nil)
	wantTokens(t, r, tok)
	if uid := f.accessUser(tok.AccessToken); uid != f.meID(session) {
		t.Errorf("token user %d", uid)
	}
	if _, _, err := f.oauth.AuthenticateAccess(context.Background(), tok.AccessToken, "https://slides.example.com/mcp"); err != nil {
		t.Errorf("the token is not for PUBLIC_URL/mcp: %v", err)
	}
}

// TestAuthorizationsExpireAndMakeRoom checks the pending consent store with
// a clock of its own: a request lasts authorizationTTL, only for its user,
// and a full store drops the expired ones and then the oldest.
func TestAuthorizationsExpireAndMakeRoom(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newAuthorizations(2, func() time.Time { return now })

	id := s.put(authorization{userID: 1})
	if _, ok := s.claim(id, 2); ok {
		t.Error("another user claimed the request")
	}
	if _, ok := s.take(id, 1); ok {
		t.Error("an unanswered request was taken")
	}
	if _, ok := s.claim(id, 1); !ok {
		t.Fatal("the user could not claim the request")
	}
	s.settle(id, "http://127.0.0.1:9/callback?code=c")
	if to, ok := s.take(id, 1); !ok || to != "http://127.0.0.1:9/callback?code=c" {
		t.Fatalf("take = %q, %v", to, ok)
	}
	if _, ok := s.take(id, 1); ok {
		t.Error("the request was taken twice")
	}

	// At authorizationTTL the request is gone, before and after the answer.
	unanswered := s.put(authorization{userID: 1})
	answered := s.put(authorization{userID: 1})
	if _, ok := s.claim(answered, 1); !ok {
		t.Fatal("claim")
	}
	s.settle(answered, "http://127.0.0.1:9/callback?code=c")
	now = now.Add(authorizationTTL - time.Nanosecond)
	if _, ok := s.live(unanswered, 1); !ok {
		t.Error("the request expired early")
	}
	now = now.Add(time.Nanosecond)
	if _, ok := s.claim(unanswered, 1); ok {
		t.Error("an expired request was claimed")
	}
	if _, ok := s.take(answered, 1); ok {
		t.Error("an expired request was taken")
	}

	// Full of expired requests: they all go.
	fresh := s.put(authorization{userID: 1})
	if len(s.m) != 1 || s.m[fresh] == nil {
		t.Fatalf("after making room: %d requests", len(s.m))
	}
	// Full of live ones: the oldest goes.
	now = now.Add(time.Second)
	second := s.put(authorization{userID: 1})
	now = now.Add(time.Second)
	third := s.put(authorization{userID: 1})
	if len(s.m) != 2 || s.m[fresh] != nil || s.m[second] == nil || s.m[third] == nil {
		t.Errorf("the oldest request was not the one dropped: %d requests", len(s.m))
	}
}
