// Package decksorigin is the HTTP handler of the decks origin, the separate
// origin that serves the published deck SPAs apart from the app's cookies
// and API. It never reads the app's session cookie: a deck is opened with a
// grant the app issues to whoever may see the deck (see decks.Grants), which
// the decks origin exchanges for an entry of its own cookie, and every
// request checks that the entry's viewer may still see the deck by the one
// rule of the decks service (decks.Service.ForGrant).
package decksorigin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// CookieName is the decks cookie; it is __Host-CookieName when DECKS_URL is
// https.
const CookieName = "slidev_spot_decks"

// Options are what the decks origin serves from.
type Options struct {
	Decks     *decks.Service // decides, on every request, who may see a deck
	Files     *decks.Storage
	Grants    *decks.Grants // also the clock of every expiry
	DecksURL  string        // the decks origin; Referers from it carry grants
	PublicURL string        // the app origin, the only one that may frame a deck
	Log       *slog.Logger  // nil discards
}

type handler struct {
	o              Options
	decksOrigin    string // DECKS_URL as config.Origin gives it
	cookie         string
	secure         bool
	frameAncestors string
	log            *slog.Logger
}

// New returns the decks origin handler. Each GET or HEAD finds the deck
// whose file to serve:
//
//   - The key is the spot_grant query parameter or, without one, the
//     spot_grant of a Referer from the decks origin itself, so a deck's
//     own assets find their deck.
//   - A key whose signature holds picks the live cookie entry of its
//     nonce. Otherwise a grant that has not expired is exchanged for a new
//     entry, set in the cookie with the response (see decks.AddEntry), and
//     an expired one picks the live entry of its deck, version and viewer,
//     made by a newer grant of that version.
//   - Without a key, the newest live entry whose version has the file
//     serves it; a path without an extension is a page of the newest
//     entry's version.
//
// The files are those of the version the entry names, not the deck's
// latest: a frame opened on one version keeps it after a newer publish.
//
// The entry's viewer must still be allowed to see the deck, which must
// still have the entry's owner (decks.Service.ForGrant): a narrowed
// visibility, a member removed from a group, a deleted user and a revoked
// or expired share link all refuse the next request. A missing path
// without an extension is the index.html of the version the entry names,
// for the SPA's history routes. slides.md and slidev.md are never served.
// Every refusal is the same 404 without a cookie, so nothing tells whether
// a deck exists; only a
// live grant of another viewer or owner than the cookie's also ends the
// cookie, whether its deck exists or not.
func New(o Options) http.Handler {
	h := &handler{o: o, cookie: CookieName, log: o.Log, frameAncestors: "'none'"}
	if h.log == nil {
		h.log = slog.New(slog.DiscardHandler)
	}
	h.decksOrigin, _ = config.Origin("DECKS_URL", o.DecksURL) // config.Load validated both
	if strings.HasPrefix(h.decksOrigin, "https://") {
		h.secure = true
		h.cookie = "__Host-" + CookieName
	}
	if u, err := url.Parse(o.PublicURL); err == nil && u.Scheme != "" && u.Host != "" {
		h.frameAncestors = u.Scheme + "://" + u.Host
	}
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.notFound(w)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	for _, el := range strings.Split(p, "/") {
		if strings.EqualFold(el, "slides.md") || strings.EqualFold(el, "slidev.md") {
			h.notFound(w)
			return
		}
	}

	var entries []decks.Grant
	if c, err := r.Cookie(h.cookie); err == nil {
		entries = h.o.Grants.ParseCookie(c.Value)
	}
	candidates := entries
	var exchanged []decks.Grant // the cookie to set; nil keeps it
	// ends is set when a live grant of another viewer or owner drops the
	// cookie's entries: they go even when its deck is refused, as when it
	// opens (see decks.AddEntry), so the browser never keeps the decks of
	// the viewer who was there before. It is decided from the signed grant
	// and the cookie alone, before any lookup, so it tells nothing about
	// the deck.
	ends := false
	if key := h.key(r); key != "" {
		g, ok := h.o.Grants.Parse(key)
		if !ok {
			h.notFound(w)
			return
		}
		// The cookie keeps one entry per deck version (see decks.AddEntry).
		var entry *decks.Grant
		for i, e := range entries {
			if e.DeckID == g.DeckID && e.Version == g.Version && e.OwnerID == g.OwnerID && e.UserID == g.UserID && e.LinkID == g.LinkID {
				entry = &entries[i]
				break
			}
		}
		switch {
		case entry != nil && bytes.Equal(entry.Nonce, g.Nonce):
			candidates = []decks.Grant{*entry}
		case h.o.Grants.Live(g):
			// A new grant of the deck renews its entry.
			e := h.o.Grants.Exchange(g)
			candidates = []decks.Grant{e}
			exchanged = decks.AddEntry(entries, e)
			ends = len(entries) > 0 && !entries[0].SameViewer(g)
		case entry != nil:
			// An expired grant of a deck opened again since, as by a
			// frame opened before the newer one.
			candidates = []decks.Grant{*entry}
		default:
			h.notFound(w)
			return
		}
	}

	for _, e := range candidates {
		d, v, ok := h.deck(r, e)
		if !ok {
			continue
		}
		f, name, ok := h.open(r, d.ID, v.ContentID, p)
		if !ok {
			continue
		}
		defer f.Close()
		hd := w.Header()
		h.common(hd)
		hd.Set("ETag", etag(v.ContentID, name))
		if ct, ok := mimeTypes[strings.ToLower(path.Ext(name))]; ok {
			hd.Set("Content-Type", ct)
		}
		if exchanged != nil {
			http.SetCookie(w, h.cookieOf(exchanged))
		}
		// No modification time: the ETag alone decides, since the same
		// path in another deck, or in a republish, is another file.
		http.ServeContent(w, r, name, time.Time{}, f)
		return
	}
	if ends {
		h.notFoundEnding(w)
		return
	}
	h.notFound(w)
}

// key returns the grant of the request's query or, without one, of a
// Referer from the decks origin.
func (h *handler) key(r *http.Request) string {
	if k := r.URL.Query().Get(decks.GrantParam); k != "" {
		return k
	}
	ref := r.Header.Get("Referer")
	if ref == "" || h.decksOrigin == "" {
		return ""
	}
	if o, err := config.Origin("Referer", ref); err != nil || o != h.decksOrigin {
		return ""
	}
	u, _ := url.Parse(ref) // config.Origin parsed it
	return u.Query().Get(decks.GrantParam)
}

// deck returns the entry's deck and the version of it the entry names,
// while the entry's viewer may still see the deck and it still has the
// entry's owner.
func (h *handler) deck(r *http.Request, e decks.Grant) (decks.Deck, decks.Version, bool) {
	d, v, err := h.o.Decks.ForGrant(r.Context(), e)
	if err != nil {
		h.logError(r, "find deck", err)
		return decks.Deck{}, decks.Version{}, false
	}
	return d, v, true
}

// open opens the file of the clean path p in the dist of the deck's
// content (one version's files), or its index.html when p has no extension
// and names no file, and returns the name it opened.
func (h *handler) open(r *http.Request, deckID, contentID, p string) (*os.File, string, bool) {
	root, err := os.OpenRoot(filepath.Join(h.o.Files.ContentDir(deckID, contentID), "dist"))
	if err != nil {
		h.logError(r, "open deck files", err)
		return nil, "", false
	}
	defer root.Close() // files opened through it stay open
	name := strings.TrimPrefix(p, "/")
	if name == "" {
		name = "index.html"
	}
	if f, ok := openFile(root, name); ok {
		return f, name, true
	}
	if path.Ext(name) != "" {
		return nil, "", false
	}
	if f, ok := openFile(root, "index.html"); ok {
		return f, "index.html", true
	}
	return nil, "", false
}

// openFile opens name in root when it is a regular file.
func openFile(root *os.Root, name string) (*os.File, bool) {
	f, err := root.Open(name)
	if err != nil {
		return nil, false
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, false
	}
	return f, true
}

func (h *handler) cookieOf(entries []decks.Grant) *http.Cookie {
	c := &http.Cookie{
		Name:     h.cookie,
		Value:    h.o.Grants.Cookie(entries),
		Path:     "/",
		MaxAge:   int(decks.EntryTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	if h.secure {
		// The deck is framed by the app, another site when the two
		// origins are on different hosts.
		c.Secure, c.SameSite, c.Partitioned = true, http.SameSiteNoneMode, true
	}
	return c
}

// common sets the headers of every answer, found or not.
func (h *handler) common(hd http.Header) {
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "private, no-cache")
	hd.Set("Referrer-Policy", "same-origin")
	hd.Set("Content-Security-Policy", "frame-ancestors "+h.frameAncestors)
}

// notFound is the one answer to every refusal: the same status, headers and
// body, and never a cookie (but see notFoundEnding).
func (h *handler) notFound(w http.ResponseWriter) { h.refuse(w, false) }

// notFoundEnding is notFound that also ends the decks cookie, for a live
// grant of another viewer or owner whose deck is refused.
func (h *handler) notFoundEnding(w http.ResponseWriter) { h.refuse(w, true) }

func (h *handler) refuse(w http.ResponseWriter, end bool) {
	hd := w.Header()
	for k := range hd {
		delete(hd, k)
	}
	h.common(hd)
	hd.Set("Content-Type", "text/plain; charset=utf-8")
	if end {
		c := h.cookieOf(nil)
		c.Value, c.MaxAge = "", -1
		http.SetCookie(w, c)
	}
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte("404 page not found\n"))
}

// logError logs a failure other than a missing row or file, with the path
// only: the query and the Referer carry grants.
func (h *handler) logError(r *http.Request, what string, err error) {
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return
	}
	h.log.Error("decks origin: "+what, "path", r.URL.Path, "err", err)
}

// etag names one file of one content: the same path in another deck or in
// another version has another content ID (a rollback's version shares the
// files, and so the ETags, of the version it brought back).
func etag(contentID, name string) string {
	sum := sha256.Sum256([]byte(name))
	return `"` + contentID + "-" + hex.EncodeToString(sum[:8]) + `"`
}

// mimeTypes adds what the standard library's built-in table lacks; the
// distroless image has no mime.types to fill the gap.
var mimeTypes = map[string]string{
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".ico":   "image/x-icon",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".txt":   "text/plain; charset=utf-8",
}
