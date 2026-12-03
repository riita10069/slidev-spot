// Package appserver is the HTTP handler of the app origin: the health check,
// the JSON API under /api and the built UI, behind the cross-origin
// isolation in isolation.go and the request log in log.go.
package appserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/mcp"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/oidc"
)

// Options are what the app origin handler serves from.
type Options struct {
	UI         fs.FS                       // the built UI
	Ready      *atomic.Bool                // /healthz answers 200 only while set
	Ping       func(context.Context) error // and while this succeeds
	Users      *auth.Service               // sign-in and administration for /api
	Decks      *decks.Service              // publishing and finding decks for /api
	PublicURL  string                      // the app origin; writes to /api must come from it
	DecksURL   string                      // the decks origin, where frame URLs point
	Grants     *decks.Grants               // signs the grants in frame URLs
	OIDC       *oidc.Provider              // single sign-on; nil when it is off
	OAuth      *oauth.Service              // the OAuth endpoints under /oauth; nil leaves them out
	CLITarball []byte                      // the packed CLI at /cli/slidev-spot.tgz; nil when not built in
	Log        *slog.Logger                // nil discards
}

// New returns the app origin handler. /healthz answers 200 only while ready
// is set and ping succeeds. /api is the JSON API (see api.go). Other GET and
// HEAD requests are served from ui behind the page gate (see pages). With
// an OIDC provider, /auth/oidc/start and /auth/oidc/callback sign in
// through it (see sso.go). With an OAuth service, /oauth/register,
// /oauth/authorize and /oauth/token are its endpoints and its metadata is
// under /.well-known (see oauth.go), /api takes its access tokens, and
// /mcp is the MCP server, which takes only its own (see internal/mcp).
// /cli/slidev-spot.tgz is the packed CLI, public
// so npx can fetch it before anyone has a token (see cliTarball).
// Requests that pages on other origins make are refused (see isolate).
func New(o Options) http.Handler {
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ui, ready, ping := o.UI, o.Ready, o.Ping
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("not ready"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("store unavailable"))
			return
		}
		w.Write([]byte("ok"))
	})
	api := newAPI(o, log)
	if o.OIDC != nil {
		s := newSSO(o.OIDC, api, o.PublicURL, log)
		mux.HandleFunc("GET "+ssoStartPath, s.start)
		mux.HandleFunc("GET "+ssoCallbackPath, s.callback)
	}
	if o.OAuth != nil {
		newOAuth(o.OAuth, api, o.OIDC != nil, log).routes(mux)
	}
	mux.Handle("GET "+cliTarballPath, cliTarball(o.CLITarball))
	var (
		wellKnown map[string][]byte
		mcpServer http.Handler
	)
	if o.OAuth != nil {
		wellKnown = oauthMetadata(o.OAuth, api.publicURL)
		mcpServer = mcp.New(mcp.Options{Decks: o.Decks, Users: o.Users, OAuth: o.OAuth, PublicURL: o.PublicURL, Log: log})
	}
	mux.Handle("GET /", pages(ui, api, o.OIDC != nil, wellKnown))
	// /api goes to the API before any routing, whatever the method, so the
	// API's session check answers every path under it the same way.
	return logRequests(log, isolate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		// /mcp too, whatever the method, so it answers 405 to all but POST.
		if r.URL.Path == mcp.Path && mcpServer != nil {
			mcpServer.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})))
}

// cliTarballPath is where `npx <origin>/cli/slidev-spot.tgz` fetches the CLI.
const cliTarballPath = "/cli/slidev-spot.tgz"

// cliTarball serves the npm tarball of the CLI to anyone, signed in or not:
// it holds only the CLI's own code, and npx sends no cookie. It is the same
// for every visitor, so it may be cached, but revalidated (no-cache) so a
// new server's CLI is picked up; the ETag is the SHA-256 of its bytes and
// http.ServeContent answers If-None-Match and HEAD. Without a tarball (a
// binary built without `make build`'s pack) it is a plain 404.
func cliTarball(tgz []byte) http.HandlerFunc {
	if tgz == nil {
		return http.NotFound
	}
	sum := sha256.Sum256(tgz)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "application/gzip")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", etag)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(tgz))
	}
}

// signInPath is the one app page a signed-out visitor can open.
const signInPath = "/signin"

// pages serves ui. Its files (assets/, favicon.svg) are public: the sign-in
// page needs them. Every other path is an app page, answered with index.html
// so the SPA can route, with <html lang> set from Accept-Language ("en" or
// "ja"). The gate: a signed-out visitor of any page, missing or not, is
// redirected to /signin, with next= that page's own path for app pages
// other than home (never its query; files and dotfiles get a plain
// /signin; see signInFor), so the answer tells nothing about which pages
<<<<<<< HEAD
// exist; the one exception is the page of a public deck and the page of
// each of its versions (see publicDeckPage), served to them as to anyone, while a hidden or missing deck's pages
// get the same redirect as any other; and /s/<token>, the page
=======
// exist; the one exception is the page of a public deck, or of the deck at
// one of its pages (see publicDeckPage), served to them as to anyone, while a hidden or missing
// deck's page gets the same redirect as any other; and /s/<token>, the page
>>>>>>> origin/main
// of a share link, served to everyone without looking at the token (see
// sharedPage);
// /signin itself is served to them, and redirects a signed-in visitor to /.
// Under /.well-known, the OAuth metadata documents in wellKnown (by path;
// see oauthMetadata) are served to everyone, and every other path is a
// plain 404 to everyone.
// With sso set, <html> also gets data-sso="on", so the UI knows to offer
// single sign-on without asking.
func pages(ui fs.FS, a *api, sso bool, wellKnown map[string][]byte) http.HandlerFunc {
	marks := ""
	if sso {
		marks = ` data-sso="on"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		// Only the OAuth metadata is published under /.well-known, at its
		// exact paths. A client probing for anything else there gets a
		// plain 404, not the sign-in page it would read as a 200.
		if name == ".well-known" || strings.HasPrefix(name, ".well-known/") {
			if doc, ok := wellKnown[r.URL.Path]; ok {
				serveMetadata(w, doc)
				return
			}
			http.NotFound(w, r)
			return
		}
		if name != "" && name != "index.html" && !hidden(name) {
			if fi, err := fs.Stat(ui, name); err == nil && !fi.IsDir() {
				// Vite puts content hashes in the names under assets/.
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFileFS(w, r, ui, name)
				return
			}
		}
		user, err := a.users.Authenticate(r.Context(), a.sessionToken(r))
		if err != nil && !errors.Is(err, auth.ErrUnauthenticated) {
			a.log.Error("page request failed", "method", r.Method, "path", logPath(r.URL.Path), "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		signedIn := err == nil
		// The router in the UI matches paths without regard to case, so
		// /SignIn is the sign-in page too.
		isSignIn := strings.EqualFold("/"+name, signInPath)
		if !signedIn && !isSignIn && !sharedPage(name) {
			public, err := a.publicDeckPage(r.Context(), name)
			if err != nil {
				a.log.Error("page request failed", "method", r.Method, "path", logPath(r.URL.Path), "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			if !public {
				redirect(w, signInFor(name))
				return
			}
		}
		if signedIn && isSignIn {
			redirect(w, "/")
			return
		}
		// The admin screen is for admins; the router in the UI matches paths
		// without regard to case, so the gate does too.
		if signedIn && !user.IsAdmin() && adminPage(name) {
			redirect(w, "/")
			return
		}
		// A missing file (a path with an extension) is a 404, not the SPA.
		if name != "index.html" && (hidden(name) || path.Ext(name) != "") {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// The server picks the language; the UI reads it back from <html lang>.
		lang := pickLang(strings.Join(r.Header.Values("Accept-Language"), ","))
		index = bytes.Replace(index, []byte(`<html lang="en"`), []byte(`<html lang="`+lang+`"`+marks), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept-Language")
		w.Write(index)
	}
}

// signInFor is where the gate sends a signed-out visitor of the page name
// (cleaned, without the leading slash): /signin, with next= the page's path
// when it is an app page other than home, so the sign-in page can go on to
// it. The query is not carried over. Files (with an extension) and dotfiles
// get plain /signin: there is no page to go back to.
func signInFor(name string) string {
	if name == "" || name == "index.html" || hidden(name) || path.Ext(name) != "" {
		return signInPath
	}
	return signInPath + "?" + url.Values{"next": {"/" + name}}.Encode()
}

// publicDeckPage reports whether the page name (cleaned, without the leading
<<<<<<< HEAD
// slash) is decks/<id> or decks/<id>/versions/<n> (the fixed elements in any
// case, as the UI's router matches paths) of a deck the signed-out viewer may
// see, a public one, and for a version page of a version it has.
=======
// slash) is decks/<id> or decks/<id>/<page>, the deck at one of its pages
// (digits only; the prefix in any case, as the UI's router matches it), of
// a deck the signed-out viewer may see: a public one.
>>>>>>> origin/main
func (a *api) publicDeckPage(ctx context.Context, name string) (bool, error) {
	rest, ok := cutPrefixFold(name, "decks/")
	if !ok {
		return false, nil
	}
<<<<<<< HEAD
	var err error
	switch parts := strings.Split(rest, "/"); {
	case len(parts) == 1 && parts[0] != "":
		_, err = a.decks.Get(ctx, decks.Viewer{}, parts[0])
	case len(parts) == 3 && parts[0] != "" && strings.EqualFold(parts[1], "versions"):
		_, _, err = a.deckVersion(ctx, decks.Viewer{}, parts[0], parts[2])
	default:
=======
	id, page, atPage := strings.Cut(rest, "/")
	if id == "" || (atPage && !digits(page)) {
>>>>>>> origin/main
		return false, nil
	}
	if errors.Is(err, decks.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// digits reports whether s is one or more ASCII digits.
func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// sharedPage reports whether the page name (cleaned, without the leading
// slash) is s/<token> (the prefix in any case, as the UI's router matches
// it): one path element without a dot, so a file name such as s/a.js stays
// behind the gate. The token is not looked at: the page asks the API.
func sharedPage(name string) bool {
	token, ok := cutPrefixFold(name, "s/")
	return ok && token != "" && !strings.ContainsAny(token, "/.")
}

// adminPath is the admin screen's page; everything under it is the admin's too.
const adminPath = "/admin"

func adminPage(name string) bool {
	p := strings.ToLower("/" + name)
	return p == adminPath || strings.HasPrefix(p, adminPath+"/")
}

// redirect answers 302 to the app path to, with no body; it depends on the
// session, so nothing may store it.
func redirect(w http.ResponseWriter, to string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusFound)
}

// hidden reports whether any element of name starts with a dot, such as the
// dist/.gitkeep that keeps the embed directory in git.
func hidden(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}
