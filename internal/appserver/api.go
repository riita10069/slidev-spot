package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// SessionCookie holds the raw session token. It is host-only (no Domain),
// so the decks origin on another hostname never receives it, and HttpOnly,
// so no script reads it. When PUBLIC_URL is https the name gets the
// __Host- prefix, so browsers also refuse a cookie of that name that a
// script elsewhere on the site sets with a Domain or on a narrower Path.
const SessionCookie = "slidev_spot_session"

const secureSessionCookie = "__Host-" + SessionCookie

// maxBody bounds a JSON request body; the largest is a sign-in or a new user.
const maxBody = 64 << 10

// api serves /api/*. A request with an Authorization header is checked as a
// personal API token (ssp_) or, any other token, as an OAuth access token
// for PUBLIC_URL/api (see oauthUser), which reaches only the deck routes and
// the caller's own profile (see oauthPath); any other request passes the
// write check and, except for the sign-in, the session check before
// routing, so a signed-out client gets the same 401 for every path and
// cannot learn which ones exist. The exceptions are GET /api/decks/{id} and
// its version reads (see deckRead), which a signed-out client may call to
// open a public deck; for any other deck, hidden or missing, they answer
// that same 401. GET /api/shared/<token> (see openShared) and the POST
// that records views (see viewWrite) are answered before the credential
// check: the share link or the view key is the credential.
type api struct {
	users     *auth.Service
	decks     *decks.Service
	origin    string // PUBLIC_URL as scheme://host:port; "" refuses every write
	publicURL string // PUBLIC_URL without a trailing slash, for deck URLs
	decksURL  string // DECKS_URL without a trailing slash, for frame URLs
	grants    *decks.Grants
	views     *decks.Views    // nil records no views and has no stats
	oauth     *oauth.Service  // nil takes no OAuth access tokens
	usage     *usage.Recorder // nil counts nothing
	kpis      *usage.Service  // nil answers GET /api/admin/kpis 404
	secure    bool            // PUBLIC_URL is https, so the cookie is Secure
	cookie    string          // SessionCookie, or secureSessionCookie when secure
	log       *slog.Logger
	mux       *http.ServeMux
}

func newAPI(o Options, log *slog.Logger) *api {
	origin, _ := config.Origin("PUBLIC_URL", o.PublicURL) // config.Load validated it
	a := &api{
		users:     o.Users,
		decks:     o.Decks,
		origin:    origin,
		publicURL: strings.TrimRight(o.PublicURL, "/"),
		decksURL:  strings.TrimRight(o.DecksURL, "/"),
		grants:    o.Grants,
		views:     o.Views,
		oauth:     o.OAuth,
		usage:     o.Usage,
		kpis:      o.KPIs,
		secure:    strings.HasPrefix(origin, "https://"),
		cookie:    SessionCookie,
		log:       log,
	}
	if a.secure {
		a.cookie = secureSessionCookie
	}
	m := http.NewServeMux()
	m.HandleFunc("POST /api/session", a.signIn)
	m.HandleFunc("DELETE /api/session", a.signOut)
	m.HandleFunc("GET /api/me", a.me)
	m.HandleFunc("GET /api/me/groups", a.myGroups)
	m.HandleFunc("GET /api/tokens", a.listTokens)
	m.HandleFunc("POST /api/tokens", a.createToken)
	m.HandleFunc("DELETE /api/tokens/{id}", a.revokeToken)
	m.HandleFunc("GET /api/oauth/clients", a.listOAuthClients)
	m.HandleFunc("DELETE /api/oauth/clients/{id}", a.revokeOAuthClient)
	m.HandleFunc("GET /api/decks", a.listDecks)
	m.HandleFunc("POST /api/decks", a.publishDeck)
	m.HandleFunc("GET /api/decks/{id}", a.getDeck)
	m.HandleFunc("DELETE /api/decks/{id}", a.deleteDeck)
	m.HandleFunc("GET /api/decks/{id}/versions", a.listVersions)
	m.HandleFunc("GET /api/decks/{id}/versions/{n}", a.getVersion)
	m.HandleFunc("POST /api/decks/{id}/rollback", a.rollback)
	m.HandleFunc("GET /api/decks/{id}/stats", a.getStats)
	m.HandleFunc("GET /api/decks/{id}/visibility", a.getVisibility)
	m.HandleFunc("PUT /api/decks/{id}/visibility", a.putVisibility)
	m.HandleFunc("GET /api/decks/{id}/links", a.listLinks)
	m.HandleFunc("POST /api/decks/{id}/links", a.createLink)
	m.HandleFunc("DELETE /api/decks/{id}/links/{linkId}", a.revokeLink)
	m.HandleFunc("GET /api/admin/users", a.listUsers)
	m.HandleFunc("POST /api/admin/users", a.createUser)
	m.HandleFunc("DELETE /api/admin/users/{id}", a.deleteUser)
	m.HandleFunc("GET /api/admin/groups", a.listGroups)
	m.HandleFunc("POST /api/admin/groups", a.createGroup)
	m.HandleFunc("DELETE /api/admin/groups/{id}", a.deleteGroup)
	m.HandleFunc("PUT /api/admin/groups/{id}/members/{userId}", a.addMember)
	m.HandleFunc("GET /api/admin/kpis", a.getKPIs)
	m.HandleFunc("DELETE /api/admin/groups/{id}/members/{userId}", a.removeMember)
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	a.mux = m
	return a
}

type (
	userKey  struct{}
	entryKey struct{}
)

func (a *api) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if sharedRead(r) {
		// A link's holder needs no session; signed in or not, with a
		// token or not, the answer is the same.
		a.openShared(w, r)
		return
	}
	if viewWrite(r) {
		// The view key is the credential, so a signed-out
		// viewer records too; any session or token is ignored.
		a.serveViews(w, r)
		return
	}
	var (
		user identity.User
		err  error
		// The entry point the operations are counted under, from the
		// credential that was checked; nothing else the client sends
		// chooses it.
		entry = usage.Screen
	)
	if _, ok := r.Header["Authorization"]; ok && r.URL.Path != "/api/session" {
		// A browser never attaches a token by itself, so a token request
		// needs no CSRF check, and the cookie is ignored. The session's
		// sign-in and sign-out stay cookie-only.
		raw := bearerToken(r)
		if a.oauth == nil || strings.HasPrefix(raw, identity.APITokenPrefix) {
			user, err = a.users.AuthenticateToken(r.Context(), raw)
			entry = usage.CLI
		} else {
			user, err = a.oauthUser(r.Context(), raw)
			entry = usage.MCP
			if err == nil && !oauthPath(r) {
				// The same answer for every other path, so an OAuth client
				// learns nothing about tokens, administration or clients.
				writeError(w, http.StatusForbidden, "forbidden")
				return
			}
		}
	} else {
		if !safeMethod(r.Method) && !a.writeAllowed(r) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/session" {
			a.mux.ServeHTTP(w, r)
			return
		}
		user, err = a.users.Authenticate(r.Context(), a.sessionToken(r))
		if errors.Is(err, auth.ErrUnauthenticated) && deckRead(r) {
			// Signed out: getDeck and the version reads show a public
			// deck, and answer the same 401 as here for any other.
			user, err = identity.User{}, nil
		}
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// The services check the role again; this keeps a non-admin from
	// learning which admin paths exist.
	if (r.URL.Path == "/api/admin" || strings.HasPrefix(r.URL.Path, "/api/admin/")) && !user.IsAdmin() {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	ctx := context.WithValue(context.WithValue(r.Context(), userKey{}, user), entryKey{}, entry)
	a.mux.ServeHTTP(w, r.WithContext(ctx))
}

// oauthUser returns the user an OAuth access token acts as, when the token
// lets its bearer into the deck API (PUBLIC_URL/api): the token's user with
// the role of a user, whatever theirs is, since the consent page promises
// the client that user's access to decks and never admin rights. Any other
// token, one only for /mcp included, is auth.ErrInvalidToken.
func (a *api) oauthUser(ctx context.Context, raw string) (identity.User, error) {
	userID, _, err := a.oauth.AuthenticateAccess(ctx, raw, a.oauth.APIResource())
	if errors.Is(err, oauth.ErrInvalidToken) {
		return identity.User{}, auth.ErrInvalidToken
	}
	if err != nil {
		return identity.User{}, err
	}
	u, err := a.users.TokenUser(ctx, userID)
	if err != nil {
		return identity.User{}, err
	}
	u.Role = identity.RoleUser
	return u, nil
}

// oauthPath reports whether r is one an OAuth access token may make: GET or
// POST /api/decks, anything under /api/decks/ (the routes of one deck)
// except DELETE of the deck itself, and GET /api/me and /api/me/groups.
// Deleting a whole deck is left to its owner's session and personal token,
// so a client the owner approved cannot destroy what it was given to work
// on. The path must be clean, so a dot segment cannot lead elsewhere.
func oauthPath(r *http.Request) bool {
	p := r.URL.Path
	if path.Clean(p) != p {
		return false
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case p == "/api/decks":
		return get || r.Method == http.MethodPost
	case strings.HasPrefix(p, "/api/decks/"):
		// The mux splits the escaped path, so an id with an escaped slash
		// (%2F) still reaches DELETE /api/decks/{id}: count the escaped
		// path's elements, not the decoded one's.
		return r.Method != http.MethodDelete || strings.Count(r.URL.EscapedPath(), "/") > 3
	case p == "/api/me", p == "/api/me/groups":
		return get
	}
	return false
}

// deckRead reports whether r is one of the routes a signed-out client may
// call: GET /api/decks/{id}, /api/decks/{id}/versions or
// /api/decks/{id}/versions/{n}, each path element clean and not empty.
// Anything else, a trailing slash or a dot segment included, stays behind
// the session check.
func deckRead(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/decks/")
	// The mux matches the escaped path, so an escaped slash (%2F) inside an
	// element must not make the path look like a version read.
	if !ok || r.Method != http.MethodGet || path.Clean(r.URL.Path) != r.URL.Path ||
		strings.Count(r.URL.EscapedPath(), "/") != strings.Count(r.URL.Path, "/") {
		return false
	}
	parts := strings.Split(rest, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	switch len(parts) {
	case 1:
		return true
	case 2, 3:
		return parts[1] == "versions"
	}
	return false
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// writeAllowed is the CSRF check for state-changing requests. The decks
// origin is same-site with the app when both are on one host, so SameSite
// alone does not stop a deck from sending the viewer's cookie: a request
// from a browser page must come from PUBLIC_URL's origin (Origin, or
// Referer when a browser sends no Origin), and a body must be JSON, which a
// plain HTML form cannot send. A request with no Origin, no Referer and no
// Sec-Fetch-Site does not come from a page in a browser (curl, scripts, the
// CLI; every current browser sends Origin on these methods), the same rule
// as http.CrossOriginProtection in isolate, so only its body is checked.
// The one exception is a multipart publish (POST /api/decks), which a
// plain HTML form can send: with the cookie it passes only when its Origin
// or Referer is PUBLIC_URL's origin.
func (a *api) writeAllowed(r *http.Request) bool {
	if a.origin == "" {
		return false
	}
	src := r.Header.Get("Origin")
	if src == "" {
		src = r.Header.Get("Referer")
	}
	publish := multipartPublish(r)
	if src != "" || r.Header.Get("Sec-Fetch-Site") != "" || publish {
		got, err := config.Origin("Origin", src)
		if err != nil || got != a.origin {
			return false
		}
	}
	if r.ContentLength != 0 && !publish {
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" {
			return false
		}
	}
	return true
}

// bearerToken returns the token of the one "Bearer <token>" Authorization
// header (the scheme in any case), or "" when the header is malformed, has
// another scheme or is sent more than once; "" is never a valid token.
func bearerToken(r *http.Request) string {
	vs := r.Header.Values("Authorization")
	if len(vs) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(vs[0], " ")
	token = strings.TrimLeft(token, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return ""
	}
	return token
}

// sessionToken returns the session cookie's value, or "" (signed out) when
// there is none or more than one. The server only ever sets one, on Path=/;
// a second can only be planted by a script on the same host (the decks port)
// or site, on another Path or Domain, and the browser would send it first.
func (a *api) sessionToken(r *http.Request) string {
	cs := r.CookiesNamed(a.cookie)
	if len(cs) != 1 {
		return ""
	}
	return cs[0].Value
}

// grantSession is the digest of the session cookie a signed-in caller's
// request came with, for the grants it gets (decks.Grant.Session), so the
// frames end when that session does; "" for a request with a token (the
// cookie is ignored then) and for a signed-out one.
func (a *api) grantSession(r *http.Request, caller identity.User) string {
	if _, ok := r.Header["Authorization"]; ok || caller.ID <= 0 {
		return ""
	}
	return identity.HashSessionToken(a.sessionToken(r))
}

func actor(r *http.Request) identity.User {
	u, _ := r.Context().Value(userKey{}).(identity.User)
	return u
}

// count counts one operation of the kind, through the entry point of the
// request's credential (see ServeHTTP). The handlers call it once the
// operation succeeded, right before the 2xx reply; nothing of the user,
// the deck or the query is counted.
func (a *api) count(r *http.Request, kind string) {
	entry, _ := r.Context().Value(entryKey{}).(string)
	if entry == "" {
		entry = usage.Screen
	}
	a.usage.Record(kind, entry)
}

func (a *api) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	s, err := a.users.SignIn(r.Context(), in.Username, in.Password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// As single sign-on does, signing in again ends the browser's previous
	// session, and with it the decks it opened (decks.Grant.Session).
	if old := a.sessionToken(r); old != "" {
		if err := a.users.SignOut(r.Context(), old); err != nil {
			a.log.Error("end the previous session", "err", err)
		}
	}
	a.setSession(w, s)
	w.WriteHeader(http.StatusNoContent)
}

// setSession sets the cookie of the session s, for the password sign-in
// and single sign-on alike.
func (a *api) setSession(w http.ResponseWriter, s auth.SignedIn) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookie,
		Value:    s.Token,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) signOut(w http.ResponseWriter, r *http.Request) {
	if err := a.users.SignOut(r.Context(), a.sessionToken(r)); err != nil {
		a.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

// userJSON is a user as the API shows it; there is no password hash field
// to fill by mistake. Source is "local" for a password user and "sso" for
// one the identity provider signs in.
type userJSON struct {
	ID       int64         `json:"id"`
	Username string        `json:"username"`
	Role     identity.Role `json:"role"`
	Source   string        `json:"source"`
}

func toUserJSON(u identity.User) userJSON {
	source := "local"
	if u.IsSSO() {
		source = "sso"
	}
	return userJSON{ID: u.ID, Username: u.Username, Role: u.Role, Source: source}
}

// groupJSON is a group with its members. Source is "local" for a group the
// admins edit and "idp" for one the identity provider's groups claim fills.
type groupJSON struct {
	ID      int64                `json:"id"`
	Name    string               `json:"name"`
	Source  identity.GroupSource `json:"source"`
	Members []userJSON           `json:"members"`
}

func (a *api) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, toUserJSON(actor(r)))
}

// tokenJSON is a personal API token as the API lists it; the raw token is
// only in the answer that creates it.
type tokenJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

func toTokenJSON(t identity.APIToken) tokenJSON {
	return tokenJSON{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt.UTC().Format(time.RFC3339)}
}

func (a *api) listTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := a.users.ListTokens(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]tokenJSON, len(tokens))
	for i, t := range tokens {
		out[i] = toTokenJSON(t)
	}
	writeJSON(w, http.StatusOK, map[string][]tokenJSON{"tokens": out})
}

func (a *api) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	t, raw, err := a.users.CreateToken(r.Context(), actor(r), in.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		tokenJSON
		Token string `json:"token"`
	}{toTokenJSON(t), raw})
}

func (a *api) revokeToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	a.noContent(w, r, a.users.RevokeToken(r.Context(), actor(r), id))
}

// oauthClientJSON is an OAuth client (an MCP client such as Claude) that
// the caller approved, as Settings lists it. ApprovedAt is RFC 3339 in UTC.
type oauthClientJSON struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ApprovedAt string `json:"approvedAt"`
}

// listOAuthClients lists the clients the caller approved, the latest first.
// An OAuth access token never gets here (see oauthPath), so a client
// cannot see or revoke the others.
func (a *api) listOAuthClients(w http.ResponseWriter, r *http.Request) {
	out := []oauthClientJSON{}
	if a.oauth != nil {
		consents, err := a.oauth.ListConsents(r.Context(), actor(r).ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for _, c := range consents {
			out = append(out, oauthClientJSON{ID: c.ClientID, Name: c.ClientName, ApprovedAt: c.ApprovedAt.UTC().Format(time.RFC3339)})
		}
	}
	writeJSON(w, http.StatusOK, map[string][]oauthClientJSON{"clients": out})
}

// revokeOAuthClient takes the caller's consent of the client away, with its
// codes and tokens, so the client's next request is refused. A client the
// caller did not approve, another user's included, is 404 not_found.
func (a *api) revokeOAuthClient(w http.ResponseWriter, r *http.Request) {
	if a.oauth == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	a.noContent(w, r, a.oauth.RevokeConsent(r.Context(), actor(r).ID, r.PathValue("id")))
}

func (a *api) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := a.users.ListUsers(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]userJSON, len(users))
	for i, u := range users {
		out[i] = toUserJSON(u)
	}
	writeJSON(w, http.StatusOK, map[string][]userJSON{"users": out})
}

func (a *api) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := a.users.CreateUser(r.Context(), actor(r), in.Username, in.Password, identity.Role(in.Role))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserJSON(u))
}

func (a *api) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	a.noContent(w, r, a.users.DeleteUser(r.Context(), actor(r), id))
}

func (a *api) listGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := a.users.ListGroups(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]groupJSON, len(groups))
	for i, g := range groups {
		members := make([]userJSON, len(g.Members))
		for j, m := range g.Members {
			members[j] = toUserJSON(m)
		}
		out[i] = groupJSON{ID: g.Group.ID, Name: g.Group.Name, Source: g.Group.Source, Members: members}
	}
	writeJSON(w, http.StatusOK, map[string][]groupJSON{"groups": out})
}

func (a *api) createGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	g, err := a.users.CreateGroup(r.Context(), actor(r), in.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, groupJSON{ID: g.ID, Name: g.Name, Source: g.Source, Members: []userJSON{}})
}

func (a *api) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	a.noContent(w, r, a.users.DeleteGroup(r.Context(), actor(r), id))
}

func (a *api) addMember(w http.ResponseWriter, r *http.Request) {
	groupID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := pathID(w, r, "userId")
	if !ok {
		return
	}
	a.noContent(w, r, a.users.AddMember(r.Context(), actor(r), groupID, userID))
}

func (a *api) removeMember(w http.ResponseWriter, r *http.Request) {
	groupID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := pathID(w, r, "userId")
	if !ok {
		return
	}
	a.noContent(w, r, a.users.RemoveMember(r.Context(), actor(r), groupID, userID))
}

// pathID reads a positive integer path value. Anything else names nothing,
// so it is a 404 like a missing row.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not_found")
		return 0, false
	}
	return id, true
}

func (a *api) noContent(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decode reads a JSON body into v, answering 400 invalid_request when it
// cannot.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

// fail maps an error to its status and stable code. Only unexpected errors
// are logged, with the request's method and path and never its body.
func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	var de *identity.Error
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "unauthenticated")
	case errors.Is(err, auth.ErrInvalidToken):
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeError(w, http.StatusUnauthorized, "invalid_token")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials")
	case errors.Is(err, auth.ErrTooManyAttempts):
		writeError(w, http.StatusTooManyRequests, "too_many_attempts")
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.As(err, &de):
		writeError(w, domainStatus(de), de.Code())
	default:
		a.log.Error("api request failed", "method", r.Method, "path", logPath(r.URL.Path), "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
	}
}

func domainStatus(e *identity.Error) int {
	switch e {
	case identity.ErrNotFound:
		return http.StatusNotFound
	case decks.ErrTooLarge:
		return http.StatusRequestEntityTooLarge
	case identity.ErrUsernameTaken, identity.ErrGroupNameTaken, identity.ErrLastAdmin, identity.ErrIdPGroup:
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

// errorMessages holds the short English sentence sent with each error code.
// Clients act on the code; the message is for people reading the response.
var errorMessages = map[string]string{
	"unauthenticated":     "Sign in to continue.",
	"invalid_credentials": "The username or password is wrong.",
	"too_many_attempts":   "Too many sign-in attempts. Try again later.",
	"forbidden":           "You are not allowed to do this.",
	"not_found":           "Not found.",
	"invalid_request":     "The request is not valid.",
	"internal":            "Something went wrong on the server.",
	"invalid_username":    "Use 1 to 64 characters of a-z, 0-9, '.', '_' and '-' for the username.",
	"invalid_password":    "The password must be 8 to 72 bytes long.",
	"invalid_role":        "The role must be admin or user.",
	"username_taken":      "That username is already taken.",
	"group_name_taken":    "A group with that name already exists.",
	"invalid_group_name":  "Use 1 to 64 characters without control characters for the group name.",
	"last_admin":          "The last admin cannot be removed.",
	"idp_group":           "Groups from single sign-on are managed by the identity provider.",
	"invalid_token":       "The API token is not valid.",
	"invalid_token_name":  "Use 1 to 64 characters without control characters for the token name.",
	"invalid_name":        "Use 1 to 64 characters without control characters for the deck name.",
	"missing_slides":      "Send slides.md in the slides field.",
	"missing_index":       "The dist archive needs index.html at its root.",
	"invalid_archive":     "The dist must be a gzip-compressed tar of plain files and directories with safe paths.",
	"too_large":           "The upload is too large.",
	"invalid_visibility":  "The visibility must be private, groups, signed_in or public, with groups only for groups.",
	"invalid_groups":      "Choose at least one group you are a member of.",
	"invalid_expiry":      "A share link lasts from 1 hour to 90 days.",
	"invalid_version":     "The deck has no version of that number.",
}

// genericErrorMessage is sent with a code that has no sentence of its own.
const genericErrorMessage = "The request failed."

type errorJSON struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError answers with the one error shape of /api:
// {"error":{"code":"<code>","message":"<sentence>"}}.
func writeError(w http.ResponseWriter, status int, code string) {
	msg, ok := errorMessages[code]
	if !ok {
		msg = genericErrorMessage
	}
	writeJSON(w, status, errorJSON{errorDetail{code, msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
