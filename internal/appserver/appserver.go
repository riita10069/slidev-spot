// Package appserver is the HTTP handler of the app origin: the health check,
// the JSON API under /api and the built UI, behind the cross-origin
// isolation in isolation.go and the request log in log.go.
package appserver

import (
	"bytes"
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
)

// Options are what the app origin handler serves from.
type Options struct {
	UI        fs.FS                       // the built UI
	Ready     *atomic.Bool                // /healthz answers 200 only while set
	Ping      func(context.Context) error // and while this succeeds
	Users     *auth.Service               // sign-in and administration for /api
	PublicURL string                      // the app origin; writes to /api must come from it
	Log       *slog.Logger                // nil discards
}

// New returns the app origin handler. /healthz answers 200 only while ready
// is set and ping succeeds. /api is the JSON API (see api.go). Other GET and
// HEAD requests are served from ui; paths that are not files fall back to
// ui's index.html so the SPA can route. index.html gets <html lang> set from
// Accept-Language ("en" or "ja"). Requests that pages on other origins make
// are refused (see isolate).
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
	mux.Handle("GET /", static(ui))
	api := newAPI(o.Users, o.PublicURL, log)
	// /api goes to the API before any routing, whatever the method, so the
	// API's session check answers every path under it the same way.
	return logRequests(log, isolate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})))
}

func static(ui fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if hidden(name) {
			http.NotFound(w, r)
			return
		}
		if name != "" && name != "index.html" {
			if fi, err := fs.Stat(ui, name); err == nil && !fi.IsDir() {
				// Vite puts content hashes in the names under assets/.
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFileFS(w, r, ui, name)
				return
			}
			// A missing asset (a path with an extension) is a 404, not the SPA.
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		index, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// The server picks the language; the UI reads it back from <html lang>.
		lang := pickLang(strings.Join(r.Header.Values("Accept-Language"), ","))
		index = bytes.Replace(index, []byte(`<html lang="en"`), []byte(`<html lang="`+lang+`"`), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept-Language")
		w.Write(index)
	}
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
