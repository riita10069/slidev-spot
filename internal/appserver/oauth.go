package appserver

import (
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/mcp"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/oidc"
)

// The OAuth endpoints of the authorization server (see internal/oauth).
// They exist only when Options.OAuth is set, and so does the metadata that
// points clients at them (see oauthMetadata).
const (
	oauthRegisterPath  = "/oauth/register"
	oauthAuthorizePath = "/oauth/authorize"
	oauthDecisionPath  = "/oauth/authorize/decision"
	oauthContinuePath  = "/oauth/authorize/continue"
	oauthTokenPath     = "/oauth/token"
)

// Where the metadata is published: the authorization server's (RFC 8414)
// and the protected resource's (RFC 9728), at the root and under the path
// of the resource, /mcp, where an MCP client looks first.
const (
	authServerMetadataPath = "/.well-known/oauth-authorization-server"
	resourceMetadataPath   = "/.well-known/oauth-protected-resource"
)

// metadataCacheControl lets a client or a proxy keep a metadata document for
// a few minutes; it is the same for everyone and changes only with
// PUBLIC_URL.
const metadataCacheControl = "public, max-age=300"

type authServerMetadata struct {
	Issuer                   string             `json:"issuer"`
	AuthorizationEndpoint    string             `json:"authorization_endpoint"`
	TokenEndpoint            string             `json:"token_endpoint"`
	RegistrationEndpoint     string             `json:"registration_endpoint"`
	ResponseTypes            []string           `json:"response_types_supported"`
	GrantTypes               []string           `json:"grant_types_supported"`
	CodeChallengeMethods     []string           `json:"code_challenge_methods_supported"`
	TokenEndpointAuthMethods []oauth.AuthMethod `json:"token_endpoint_auth_methods_supported"`
	Scopes                   []string           `json:"scopes_supported"`
}

type resourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	Scopes               []string `json:"scopes_supported"`
	BearerMethods        []string `json:"bearer_methods_supported"`
}

// oauthMetadata returns the metadata documents by their paths, for the
// server at publicURL (without a trailing slash, the issuer). The resource
// is the MCP server; the deck API takes the same tokens but is not
// advertised.
func oauthMetadata(svc *oauth.Service, publicURL string) map[string][]byte {
	mustJSON := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err) // plain strings and slices of them
		}
		return append(b, '\n')
	}
	server := mustJSON(authServerMetadata{
		Issuer:                   publicURL,
		AuthorizationEndpoint:    publicURL + oauthAuthorizePath,
		TokenEndpoint:            publicURL + oauthTokenPath,
		RegistrationEndpoint:     publicURL + oauthRegisterPath,
		ResponseTypes:            []string{"code"},
		GrantTypes:               []string{"authorization_code", "refresh_token"},
		CodeChallengeMethods:     []string{"S256"},
		TokenEndpointAuthMethods: []oauth.AuthMethod{oauth.AuthNone, oauth.AuthSecretPost, oauth.AuthSecretBasic},
		Scopes:                   []string{oauth.Scope},
	})
	resource := mustJSON(resourceMetadata{
		Resource:             svc.MCPResource(),
		AuthorizationServers: []string{publicURL},
		Scopes:               []string{oauth.Scope},
		BearerMethods:        []string{"header"},
	})
	return map[string][]byte{
		authServerMetadataPath:   server,
		resourceMetadataPath:     resource,
		mcp.ResourceMetadataPath: resource,
	}
}

// serveMetadata answers with a metadata document.
func serveMetadata(w http.ResponseWriter, doc []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", metadataCacheControl)
	w.Write(doc)
}

// authorizationTTL is how long a user has from the consent page to the
// redirect back to the client; maxAuthorizations bounds the requests kept
// in memory meanwhile, each a few hundred bytes.
const (
	authorizationTTL  = 10 * time.Minute
	maxAuthorizations = 10_000
)

// oauthServer serves the OAuth endpoints. Codes, tokens, secrets, states
// and verifiers are never logged: the request log has no query or body,
// and a refused request logs its endpoint and error code only.
type oauthServer struct {
	svc     *oauth.Service
	api     *api // the session and the user behind it
	sso     bool // a signed-out user signs in through the provider
	pending *authorizations
	log     *slog.Logger
}

func newOAuth(svc *oauth.Service, a *api, sso bool, log *slog.Logger) *oauthServer {
	return &oauthServer{svc: svc, api: a, sso: sso, pending: newAuthorizations(maxAuthorizations, time.Now), log: log}
}

func (o *oauthServer) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+oauthRegisterPath, o.register)
	mux.HandleFunc("GET "+oauthAuthorizePath, o.authorize)
	mux.HandleFunc("POST "+oauthDecisionPath, o.decide)
	mux.HandleFunc("GET "+oauthContinuePath, o.resume)
	mux.HandleFunc("POST "+oauthTokenPath, o.token)
}

// oauthErrorJSON is the error body of the register and token endpoints
// (RFC 6749 section 5.2, RFC 7591 section 3.2.2).
type oauthErrorJSON struct {
	Error       string `json:"error"`
	Description string `json:"error_description,omitempty"`
}

var oauthErrorDescriptions = map[string]string{
	"invalid_request":         "The request is missing a parameter, repeats one, or is not form-encoded.",
	"invalid_client":          "The client is unknown or did not authenticate as it registered.",
	"invalid_grant":           "The code or refresh token is not valid, was used, has expired, or does not match.",
	"unauthorized_client":     "The client did not register this grant type.",
	"unsupported_grant_type":  "The grant type must be authorization_code or refresh_token.",
	"invalid_scope":           "The only scope is decks.",
	"invalid_target":          "The resource is not one this server issues tokens for.",
	"invalid_redirect_uri":    "Give 1 to 10 redirect URIs: https, http on a loopback address, or a private-use scheme, without a fragment.",
	"invalid_client_metadata": "Give a client_name and only the authorization_code and refresh_token grants, the code response type and a known token_endpoint_auth_method.",
	"server_error":            "Something went wrong on the server.",
}

func writeOAuthError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, oauthErrorJSON{Error: code, Description: oauthErrorDescriptions[code]})
}

// refused logs a refused request by its endpoint and error code only.
func (o *oauthServer) refused(endpoint, code string) {
	o.log.Warn("oauth request refused", "endpoint", endpoint, "category", code)
}

// unexpected logs a failure that is not the request's fault.
func (o *oauthServer) unexpected(endpoint string, err error) {
	o.log.Error("oauth: unexpected failure", "endpoint", endpoint, "err", err)
}

// oauthCode is the error code of a domain error, "" for any other.
func oauthCode(err error) string {
	var de *identity.Error
	if errors.As(err, &de) {
		return de.Code()
	}
	return ""
}

// registrationJSON is the answer of a registration (RFC 7591 section 3.2.1).
type registrationJSON struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientSecret            string   `json:"client_secret,omitempty"`
	ClientSecretExpiresAt   *int64   `json:"client_secret_expires_at,omitempty"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// register is dynamic client registration (RFC 7591): anyone may register
// a client; it can do nothing until a user approves it. A client no user
// approves is removed after a day (oauth.UnusedClientTTL).
func (o *oauthServer) register(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var m oauth.Metadata
	if err != nil || mt != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&m) != nil {
		o.refused("register", "invalid_client_metadata")
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata")
		return
	}
	c, secret, err := o.svc.RegisterClient(r.Context(), m)
	if code := oauthCode(err); code != "" {
		o.refused("register", code)
		writeOAuthError(w, http.StatusBadRequest, code)
		return
	}
	if err != nil {
		o.unexpected("register", err)
		writeOAuthError(w, http.StatusInternalServerError, "server_error")
		return
	}
	out := registrationJSON{
		ClientID:                c.ID,
		ClientIDIssuedAt:        c.CreatedAt.Unix(),
		ClientSecret:            secret,
		ClientName:              c.Name,
		RedirectURIs:            c.RedirectURIs,
		GrantTypes:              c.GrantTypes,
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: string(c.AuthMethod),
	}
	if secret != "" {
		never := int64(0) // the secret does not expire
		out.ClientSecretExpiresAt = &never
	}
	writeJSON(w, http.StatusCreated, out)
}

// authorize starts an authorization (RFC 6749 section 4.1.1 with PKCE). An
// unknown client or a redirect URI it did not register gets an error page
// and no redirect, so the endpoint never sends anyone to an address nobody
// registered. Any other bad parameter goes back to the client with error=.
// A signed-out user is sent to sign in and then back here; a signed-in one
// gets the consent page.
func (o *oauthServer) authorize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	one := func(k string) (string, bool) {
		vs := q[k]
		if len(vs) > 1 {
			return "", false
		}
		return q.Get(k), true
	}
	clientID, okID := one("client_id")
	redirectURI, okURI := one("redirect_uri")
	if !okID || !okURI || clientID == "" || redirectURI == "" {
		o.refused("authorize", "invalid_request")
		o.page(w, r, http.StatusBadRequest, pageData{Problem: problemClient})
		return
	}
	c, err := o.svc.Client(ctx, clientID)
	if err == nil && !c.AllowsRedirect(redirectURI) {
		err = oauth.ErrInvalidRedirectURI
	}
	if code := oauthCode(err); code != "" {
		o.refused("authorize", code)
		o.page(w, r, http.StatusBadRequest, pageData{Problem: problemClient})
		return
	}
	if err != nil {
		o.unexpected("authorize", err)
		o.page(w, r, http.StatusInternalServerError, pageData{Problem: problemServer})
		return
	}

	state, okState := one("state")
	back := func(code string) {
		o.refused("authorize", code)
		redirect(w, withParams(redirectURI, "error", code, "state", state))
	}
	if !okState {
		back("invalid_request")
		return
	}
	responseType, ok1 := one("response_type")
	challenge, ok2 := one("code_challenge")
	method, ok3 := one("code_challenge_method")
	scope, ok4 := one("scope")
	switch {
	case !ok1 || !ok2 || !ok3 || !ok4 || responseType == "":
		back("invalid_request")
		return
	case responseType != "code":
		back("unsupported_response_type")
		return
	case method != "S256" || !oauth.ValidChallenge(challenge):
		back("invalid_request")
		return
	}
	if scope, err = oauth.NormalizeScope(scope); err != nil {
		back("invalid_scope")
		return
	}
	resources := q["resource"]
	if _, err := o.svc.Audience(resources); err != nil {
		back("invalid_target")
		return
	}

	user, err := o.api.users.Authenticate(ctx, o.api.sessionToken(r))
	if errors.Is(err, auth.ErrUnauthenticated) {
		// Back to this very request once signed in. The sign-in page
		// is the UI's; with single sign-on the provider is.
		next := url.Values{"next": {r.URL.RequestURI()}}.Encode()
		if o.sso {
			redirect(w, ssoStartPath+"?"+next)
		} else {
			redirect(w, signInPath+"?"+next)
		}
		return
	}
	if err != nil {
		o.unexpected("authorize", err)
		o.page(w, r, http.StatusInternalServerError, pageData{Problem: problemServer})
		return
	}
	id := o.pending.put(authorization{
		userID: user.ID,
		state:  state,
		request: oauth.CodeRequest{
			ClientID: c.ID, UserID: user.ID, RedirectURI: redirectURI,
			CodeChallenge: challenge, CodeChallengeMethod: method,
			Scope: scope, Resources: resources,
		},
	})
	o.page(w, r, http.StatusOK, pageData{
		Client:   c.Name,
		User:     user.Username,
		Host:     redirectHost(redirectURI),
		Request:  id,
		Decision: oauthDecisionPath,
	})
}

// decide records the user's answer on the consent page: approve gives the
// client a code, deny an access_denied. Only the user the page was shown
// to can answer, once. It answers with a redirect to resume on the app, so
// the browser's form post ends on this server, and resume then sends it on
// to the client.
func (o *oauthServer) decide(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !o.sameOrigin(r) {
		o.refused("decision", "forbidden")
		o.page(w, r, http.StatusForbidden, pageData{Problem: problemExpired})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	user, err := o.api.users.Authenticate(ctx, o.api.sessionToken(r))
	if err != nil && !errors.Is(err, auth.ErrUnauthenticated) {
		o.unexpected("decision", err)
		o.page(w, r, http.StatusInternalServerError, pageData{Problem: problemServer})
		return
	}
	decision := ""
	id := ""
	if r.ParseForm() == nil {
		decision, id = r.PostForm.Get("decision"), r.PostForm.Get("request")
	}
	if decision != "approve" && decision != "deny" {
		o.refused("decision", "invalid_request")
		o.page(w, r, http.StatusBadRequest, pageData{Problem: problemExpired})
		return
	}
	a, ok := authorization{}, false
	if err == nil {
		a, ok = o.pending.claim(id, user.ID)
	}
	if !ok {
		o.refused("decision", "invalid_request")
		o.page(w, r, http.StatusBadRequest, pageData{Problem: problemExpired})
		return
	}
	to := withParams(a.request.RedirectURI, "error", "access_denied", "state", a.state)
	if decision == "approve" {
		code, err := o.approve(r, a.request)
		if c := oauthCode(err); c != "" {
			// The client went away meanwhile (an unused one is removed
			// after a day), or so did the user.
			o.refused("decision", c)
			o.page(w, r, http.StatusBadRequest, pageData{Problem: problemClient})
			return
		}
		if err != nil {
			o.unexpected("decision", err)
			o.page(w, r, http.StatusInternalServerError, pageData{Problem: problemServer})
			return
		}
		to = withParams(a.request.RedirectURI, "code", code, "state", a.state)
	}
	o.pending.settle(id, to)
	redirect(w, oauthContinuePath+"?"+url.Values{"request": {id}}.Encode())
}

func (o *oauthServer) approve(r *http.Request, req oauth.CodeRequest) (string, error) {
	if err := o.svc.Approve(r.Context(), req.UserID, req.ClientID); err != nil {
		return "", err
	}
	return o.svc.IssueCode(r.Context(), req)
}

// sameOrigin is the CSRF check of the decision form, on top of isolate's:
// a browser's Origin (or Referer) must be PUBLIC_URL's origin. A request
// with neither is not from a page in a browser.
func (o *oauthServer) sameOrigin(r *http.Request) bool {
	if o.api.origin == "" {
		return false
	}
	src := r.Header.Get("Origin")
	if src == "" {
		src = r.Header.Get("Referer")
	}
	if src == "" {
		return true
	}
	got, err := config.Origin("Origin", src)
	return err == nil && got == o.api.origin
}

// resume sends the user who decided on to the client's redirect URI, with
// the code or the error; it works once.
func (o *oauthServer) resume(w http.ResponseWriter, r *http.Request) {
	user, err := o.api.users.Authenticate(r.Context(), o.api.sessionToken(r))
	if err != nil && !errors.Is(err, auth.ErrUnauthenticated) {
		o.unexpected("continue", err)
		o.page(w, r, http.StatusInternalServerError, pageData{Problem: problemServer})
		return
	}
	to, ok := "", false
	if err == nil {
		to, ok = o.pending.take(r.URL.Query().Get("request"), user.ID)
	}
	if !ok {
		o.refused("continue", "invalid_request")
		o.page(w, r, http.StatusBadRequest, pageData{Problem: problemExpired})
		return
	}
	redirect(w, to)
}

// oauthTokenJSON is the answer of the token endpoint (RFC 6749 section 5.1).
type oauthTokenJSON struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope"`
}

// token is the token endpoint (RFC 6749 sections 4.1.3 and 6): a code with
// its PKCE verifier, or a refresh token, for an access token. The client
// authenticates with client_id alone (none), or with its secret in the
// form or in a Basic Authorization header.
func (o *oauthServer) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	basic := false
	fail := func(code string) {
		o.refused("token", code)
		status := http.StatusBadRequest
		if code == "invalid_client" {
			status = http.StatusUnauthorized
			if basic {
				w.Header().Set("WWW-Authenticate", `Basic realm="slidev-spot"`)
			}
		}
		writeOAuthError(w, status, code)
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err != nil || mt != "application/x-www-form-urlencoded" || r.ParseForm() != nil {
		fail("invalid_request")
		return
	}
	form := r.PostForm
	for k, vs := range form {
		if len(vs) > 1 && k != "resource" {
			fail("invalid_request")
			return
		}
	}
	client := oauth.ClientAuth{ID: form.Get("client_id"), Secret: form.Get("client_secret")}
	if _, ok := r.Header["Authorization"]; ok {
		basic = true
		id, secret, ok := r.BasicAuth()
		if ok {
			id, err = url.QueryUnescape(id)
		}
		if ok && err == nil {
			secret, err = url.QueryUnescape(secret)
		}
		if !ok || err != nil || id == "" {
			fail("invalid_client")
			return
		}
		// One way of authenticating at a time (RFC 6749 section 2.3).
		if form.Has("client_secret") || (client.ID != "" && client.ID != id) {
			fail("invalid_request")
			return
		}
		client = oauth.ClientAuth{ID: id, Secret: secret}
	}
	if client.ID == "" {
		fail("invalid_client")
		return
	}

	var t oauth.Tokens
	switch grant := form.Get("grant_type"); grant {
	case oauth.GrantAuthorizationCode:
		code, redirectURI, verifier := form.Get("code"), form.Get("redirect_uri"), form.Get("code_verifier")
		if code == "" || redirectURI == "" || verifier == "" {
			fail("invalid_request")
			return
		}
		t, err = o.svc.ExchangeCode(r.Context(), client, code, redirectURI, verifier, form["resource"])
	case oauth.GrantRefreshToken:
		if form.Get("refresh_token") == "" {
			fail("invalid_request")
			return
		}
		// The scope may be given again, but there is only the one.
		if _, err := oauth.NormalizeScope(form.Get("scope")); err != nil {
			fail("invalid_scope")
			return
		}
		t, err = o.svc.Refresh(r.Context(), client, form.Get("refresh_token"))
	case "":
		fail("invalid_request")
		return
	default:
		fail("unsupported_grant_type")
		return
	}
	if code := oauthCode(err); code != "" {
		fail(code)
		return
	}
	if err != nil {
		o.unexpected("token", err)
		writeOAuthError(w, http.StatusInternalServerError, "server_error")
		return
	}
	writeJSON(w, http.StatusOK, oauthTokenJSON{
		AccessToken:  t.AccessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(t.ExpiresIn / time.Second),
		RefreshToken: t.RefreshToken,
		Scope:        t.Scope,
	})
}

// withParams returns uri with the non-empty values of the key, value pairs
// kv added to its query.
func withParams(uri string, kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	sep := "?"
	switch {
	case strings.HasSuffix(uri, "?") || strings.HasSuffix(uri, "&"):
		sep = ""
	case strings.Contains(uri, "?"):
		sep = "&"
	}
	return uri + sep + v.Encode()
}

// redirectHost is what the consent page names as where the user goes back
// to: the host of the redirect URI, or the scheme of an app's private-use
// one (com.example.app:/cb).
func redirectHost(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	if u.Host != "" {
		return u.Host
	}
	return u.Scheme
}

// authorization is a request waiting on the consent page, then, once the
// user decided, the address resume sends the browser to.
type authorization struct {
	userID  int64 // the user the consent page was shown to
	request oauth.CodeRequest
	state   string
	expires time.Time
	claimed bool   // the user answered
	to      string // where resume goes; "" until the answer is recorded
}

// authorizations keeps the requests between the consent page and the
// redirect back to the client in memory, by a random ID, for
// authorizationTTL. It holds at most max; when full, the one closest to
// expiry makes room (see oidc.PendingStore).
type authorizations struct {
	mu  sync.Mutex
	m   map[string]*authorization
	max int
	now func() time.Time
}

func newAuthorizations(max int, now func() time.Time) *authorizations {
	return &authorizations{m: make(map[string]*authorization), max: max, now: now}
}

// put keeps a and returns its new ID, base64url.
func (s *authorizations) put(a authorization) string {
	id := oidc.RandomString()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.m) >= s.max {
		s.makeRoom(now)
	}
	a.expires = now.Add(authorizationTTL)
	s.m[id] = &a
	return id
}

func (s *authorizations) makeRoom(now time.Time) {
	var oldest *authorization
	oldestID := ""
	for id, a := range s.m {
		if !now.Before(a.expires) {
			delete(s.m, id)
			continue
		}
		if oldest == nil || a.expires.Before(oldest.expires) {
			oldest, oldestID = a, id
		}
	}
	if len(s.m) >= s.max {
		delete(s.m, oldestID)
	}
}

// live returns the unexpired request of the id shown to the user; it is
// called with mu held.
func (s *authorizations) live(id string, userID int64) (*authorization, bool) {
	a, ok := s.m[id]
	if !ok || !s.now().Before(a.expires) || a.userID != userID {
		return nil, false
	}
	return a, true
}

// claim marks the request of the id as answered by its user and returns
// it; it fails for any other user, an expired request, and the second time.
func (s *authorizations) claim(id string, userID int64) (authorization, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.live(id, userID)
	if !ok || a.claimed {
		return authorization{}, false
	}
	a.claimed = true
	return *a, true
}

// settle records where resume sends the browser for the claimed request.
func (s *authorizations) settle(id, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.m[id]; ok {
		a.to = to
	}
}

// take removes the settled request of the id and returns where it goes; it
// fails for any other user, an expired or unsettled request, and the
// second time.
func (s *authorizations) take(id string, userID int64) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.live(id, userID)
	if !ok || a.to == "" {
		return "", false
	}
	delete(s.m, id)
	return a.to, true
}

// The problems the page can show instead of the consent.
const (
	problemClient  = "client"  // unknown client or unregistered redirect URI
	problemExpired = "expired" // no such request for this user, or answered
	problemServer  = "server"
)

// pageData fills consentPage: the consent when Problem is "".
type pageData struct {
	Lang     string
	T        consentText
	Problem  string
	Client   string // the client's registered name
	User     string // the username the client acts as
	Host     string // where the user goes back to
	Request  string // the pending request's ID
	Decision string // the decision form's action
}

// consentText is every string of the page, in one language. Sentences
// with a name in them are split around it, so the name is escaped and
// emphasised and each language keeps its own word order.
type consentText struct {
	Title, ActAs2, ActAs3, Access, Return1, Return2, Approve, Deny string
	ProblemTitle, ProblemClient, ProblemExpired, ProblemServer     string
}

var consentTexts = map[string]consentText{
	"en": {
		Title:          "Allow access to your decks?",
		ActAs2:         " will act as ",
		ActAs3:         ".",
		Access:         "It can find and read the decks you may see, and change who can see the decks you own. It gets no admin rights.",
		Return1:        "Either way, you go back to ",
		Return2:        ".",
		Approve:        "Allow",
		Deny:           "Deny",
		ProblemTitle:   "This request cannot be used",
		ProblemClient:  "The app that sent you here is not registered, or asked to come back to an address it did not register. Go back to the app and try again.",
		ProblemExpired: "This request has expired or was already answered. Start again from the app.",
		ProblemServer:  "Something went wrong on the server. Try again from the app in a moment.",
	},
	"ja": {
		Title:          "資料へのアクセスを許可しますか",
		ActAs2:         " は ",
		ActAs3:         " として動きます。",
		Access:         "あなたが見られる資料を探して読み、あなたの資料を見せる範囲を変えられます。管理者の権限は使えません。",
		Return1:        "どちらを選んでも ",
		Return2:        " に戻ります。",
		Approve:        "許可する",
		Deny:           "拒否する",
		ProblemTitle:   "この要求は使えません",
		ProblemClient:  "ここへ送ったアプリが登録されていないか、登録していないアドレスへ戻ろうとしました。アプリに戻ってやり直してください。",
		ProblemExpired: "この要求は期限が切れたか、もう答えてあります。アプリからやり直してください。",
		ProblemServer:  "サーバーで問題が起きました。しばらくしてからアプリでやり直してください。",
	},
}

// page answers with consentPage in the language of Accept-Language. It
// may not be framed (clickjacking the Allow button), stored, or run any
// script, and it sends no Referer to the client. (Not no-referrer: a
// browser then sends "Origin: null" with the form, which sameOrigin refuses.)
func (o *oauthServer) page(w http.ResponseWriter, r *http.Request, status int, d pageData) {
	d.Lang = pickLang(strings.Join(r.Header.Values("Accept-Language"), ","))
	d.T = consentTexts[d.Lang]
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Vary", "Accept-Language")
	w.WriteHeader(status)
	if err := consentPage.Execute(w, d); err != nil {
		o.unexpected("page", err)
	}
}

// consentPage is the consent page and the error page. The first form is
// the approval: clients that walk the flow without a browser read it.
var consentPage = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Problem}}{{.T.ProblemTitle}}{{else}}{{.T.Title}}{{end}} · slidev-spot</title>
<style>
:root {
  color-scheme: light;
  --bg: #f6f6f7; --surface: #ffffff; --border: #e1e1e5; --border-strong: #c6c6cd;
  --muted: #52525b; --text: #18181b; --accent: #4f46e5;
  --shadow: 0 1px 2px rgb(0 0 0 / 0.04), 0 12px 32px -12px rgb(0 0 0 / 0.12);
}
@media (prefers-color-scheme: dark) {
  :root {
    color-scheme: dark;
    --bg: #0e0e11; --surface: #16161a; --border: #2a2a31; --border-strong: #3e3e47;
    --muted: #b4b4bd; --text: #f3f3f5; --accent: #8b85ff;
    --shadow: 0 1px 2px rgb(0 0 0 / 0.4), 0 16px 40px -16px rgb(0 0 0 / 0.6);
  }
}
* { box-sizing: border-box; }
body {
  margin: 0; min-height: 100vh; display: grid; place-items: center; padding: 3rem 1rem;
  background: radial-gradient(56rem 28rem at 50% -8rem, color-mix(in srgb, var(--accent) 12%, transparent), transparent), var(--bg);
  color: var(--text);
  font: 1rem/1.65 system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', 'Hiragino Sans', 'Noto Sans JP', sans-serif;
}
main {
  width: min(100%, 30rem); padding: 2rem; border: 1px solid var(--border); border-radius: 1.5rem;
  background: var(--surface); box-shadow: var(--shadow); animation: rise 200ms ease-out;
}
.brand { margin: 0 0 1.5rem; font-weight: 700; letter-spacing: -0.015em; }
.brand::before {
  content: ""; display: inline-block; width: 0.75rem; height: 0.75rem; margin-right: 0.5rem;
  border-radius: 0.25rem; background: var(--accent); vertical-align: 0.05em;
}
h1 { margin: 0 0 1rem; font-size: 1.6rem; line-height: 1.3; letter-spacing: -0.015em; }
p { margin: 0 0 0.75rem; overflow-wrap: anywhere; }
.muted { color: var(--muted); }
strong { font-weight: 650; }
.actions { display: flex; flex-wrap: wrap; gap: 0.75rem; margin-top: 1.75rem; }
.actions form { flex: 1 1 10rem; margin: 0; }
button {
  width: 100%; min-height: 3rem; padding: 0.5rem 1.25rem; border-radius: 0.75rem;
  font: inherit; font-weight: 600; cursor: pointer; transition: background-color 120ms, transform 120ms;
}
button:active { transform: translateY(1px); }
button:focus-visible { outline: 3px solid var(--accent); outline-offset: 2px; }
.approve { border: 1px solid transparent; background: var(--accent); color: var(--surface); }
.approve:hover { background: color-mix(in srgb, var(--accent) 88%, var(--text)); }
.deny { border: 1px solid var(--border-strong); background: var(--surface); color: var(--text); }
.deny:hover { background: color-mix(in srgb, var(--surface) 92%, var(--text)); }
@keyframes rise { from { opacity: 0; transform: translateY(0.375rem); } }
@media (prefers-reduced-motion: reduce) { main { animation: none; } button { transition: none; } }
</style>
</head>
<body>
<main>
<p class="brand">slidev-spot</p>
{{- if .Problem}}
<h1>{{.T.ProblemTitle}}</h1>
<p class="muted">{{if eq .Problem "client"}}{{.T.ProblemClient}}{{else if eq .Problem "expired"}}{{.T.ProblemExpired}}{{else}}{{.T.ProblemServer}}{{end}}</p>
{{- else}}
<h1>{{.T.Title}}</h1>
<p><strong>{{.Client}}</strong>{{.T.ActAs2}}<strong>{{.User}}</strong>{{.T.ActAs3}}</p>
<p class="muted">{{.T.Access}}</p>
<p class="muted">{{.T.Return1}}<strong>{{.Host}}</strong>{{.T.Return2}}</p>
<div class="actions">
<form method="post" action="{{.Decision}}">
<input type="hidden" name="request" value="{{.Request}}">
<input type="hidden" name="decision" value="approve">
<button type="submit" class="approve">{{.T.Approve}}</button>
</form>
<form method="post" action="{{.Decision}}">
<input type="hidden" name="request" value="{{.Request}}">
<input type="hidden" name="decision" value="deny">
<button type="submit" class="deny">{{.T.Deny}}</button>
</form>
</div>
{{- end}}
</main>
</body>
</html>
`))
