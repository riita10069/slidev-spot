package appserver

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oidc"
)

// The single sign-on routes. They exist only when OIDC is configured;
// otherwise these paths are unknown pages like any other.
const (
	ssoStartPath    = "/auth/oidc/start"
	ssoCallbackPath = "/auth/oidc/callback"
)

// bindingCookie ties a started sign-in to the browser that started it, so
// a callback URL that someone else's sign-in produced cannot sign this
// browser in (login CSRF). Like the session cookie it is host-only and
// HttpOnly, with the __Host- prefix when PUBLIC_URL is https.
const bindingCookie = "slidev_spot_oidc"

// maxPending bounds the sign-ins waiting at the provider; each is a few
// hundred bytes.
const maxPending = 10_000

// sso is the authorization code flow against the OIDC provider.
type sso struct {
	provider    *oidc.Provider
	pending     *oidc.PendingStore
	api         *api   // the session cookie and the sign-in service
	redirectURI string // PUBLIC_URL + ssoCallbackPath
	cookie      string // bindingCookie, with __Host- when secure
	log         *slog.Logger
}

func newSSO(p *oidc.Provider, a *api, publicURL string, log *slog.Logger) *sso {
	s := &sso{
		provider:    p,
		pending:     oidc.NewPendingStore(maxPending, nil),
		api:         a,
		redirectURI: strings.TrimRight(publicURL, "/") + ssoCallbackPath,
		cookie:      bindingCookie,
		log:         log,
	}
	if a.secure {
		s.cookie = "__Host-" + bindingCookie
	}
	return s
}

// start sends the browser to the provider with a fresh state, nonce and
// PKCE verifier, kept in the pending store under a binding value that only
// this browser's cookie holds. ?next= is the app page to open afterwards.
func (s *sso) start(w http.ResponseWriter, r *http.Request) {
	state, nonce, verifier, binding := oidc.RandomString(), oidc.RandomString(), oidc.RandomString(), oidc.RandomString()
	to, err := s.provider.AuthCodeURL(r.Context(), state, nonce, oidc.Challenge(verifier), s.redirectURI)
	if err != nil {
		s.fail(w, "start", err)
		return
	}
	s.pending.Put(state, binding, oidc.Pending{Verifier: verifier, Nonce: nonce, Next: safeNext(r.URL.Query().Get("next"))})
	s.setBinding(w, binding, int(oidc.PendingTTL.Seconds()))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusFound)
}

// errIdP and errNoCode are callbacks the provider sent without a code.
var (
	errIdP    = errors.New("sso: the provider answered with an error")
	errNoCode = errors.New("sso: the callback has no code")
)

// callback finishes a sign-in that start began: the state is taken (once)
// with this browser's binding, the code is exchanged with the verifier,
// the ID token is verified with the nonce, and the user gets a new session,
// ending the one the browser had. Any failure goes back to the sign-in page
// with no session.
func (s *sso) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	binding := ""
	if cs := r.CookiesNamed(s.cookie); len(cs) == 1 {
		binding = cs[0].Value
	}
	s.setBinding(w, "", -1)
	if binding == "" {
		s.fail(w, "callback", oidc.ErrInvalidState)
		return
	}
	p, err := s.pending.Take(q.Get("state"), binding)
	if err != nil {
		s.fail(w, "callback", err)
		return
	}
	if e := q.Get("error"); e != "" {
		// RFC 6749 4.1.2.1: these two mean the provider cannot serve now.
		if e == "temporarily_unavailable" || e == "server_error" {
			s.fail(w, "callback", oidc.ErrUnavailable)
		} else {
			s.fail(w, "callback", errIdP)
		}
		return
	}
	code := q.Get("code")
	if code == "" {
		s.fail(w, "callback", errNoCode)
		return
	}
	ctx := r.Context()
	raw, err := s.provider.Exchange(ctx, code, p.Verifier, s.redirectURI)
	if err != nil {
		s.fail(w, "exchange", err)
		return
	}
	claims, err := s.provider.Verify(ctx, raw, p.Nonce)
	if err != nil {
		s.fail(w, "verify", err)
		return
	}
	signed, err := s.api.users.SignInExternal(ctx, auth.ExternalIdentity{
		Issuer:   s.provider.Issuer(),
		Subject:  claims.Subject,
		Username: claims.Username,
		Groups:   claims.Groups,
	})
	if err != nil {
		s.fail(w, "account", err)
		return
	}
	if old := s.api.sessionToken(r); old != "" {
		if err := s.api.users.SignOut(ctx, old); err != nil {
			// The browser's cookie is replaced below; the old session
			// only lives on in the table until it expires.
			s.log.Error("sso: end the previous session", "err", err)
		}
	}
	s.api.setSession(w, signed)
	redirect(w, p.Next)
}

// fail sends the browser back to the sign-in page with sso_unavailable when
// the provider could not be reached and sso_failed otherwise. The log line
// has the stage and the failure's category, never the error's text (which
// for an unexpected store error is logged on its own line).
func (s *sso) fail(w http.ResponseWriter, stage string, err error) {
	reason := "sso_failed"
	if errors.Is(err, oidc.ErrUnavailable) {
		reason = "sso_unavailable"
	}
	category := failureCategory(err)
	if category == "internal" {
		s.log.Error("sso: unexpected failure", "stage", stage, "err", err)
	}
	s.log.Warn("sso sign-in failed", "stage", stage, "category", category)
	redirect(w, signInPath+"?error="+reason)
}

func failureCategory(err error) string {
	var de *identity.Error
	switch {
	case errors.Is(err, oidc.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, oidc.ErrInvalidState):
		return "invalid_state"
	case errors.Is(err, oidc.ErrExchange):
		return "exchange_refused"
	case errors.Is(err, oidc.ErrInvalidToken):
		return "invalid_token"
	case errors.Is(err, errIdP):
		return "idp_error"
	case errors.Is(err, errNoCode):
		return "no_code"
	case errors.As(err, &de):
		return de.Code()
	}
	return "internal"
}

func (s *sso) setBinding(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.api.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// safeNext is next when it is a path on this app other than the sign-in
// page, and home otherwise, the same rule as afterSignIn in the UI. A
// value like //host or /\host would leave the app, and so would one with a
// tab or newline, which browsers drop from URLs (/\t/host is //host).
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, `/\`) ||
		strings.ContainsFunc(next, unicode.IsControl) ||
		strings.HasPrefix(strings.ToLower(next), signInPath) {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" {
		return "/"
	}
	return u.String()
}
