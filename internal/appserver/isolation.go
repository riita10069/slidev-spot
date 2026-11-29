package appserver

import (
	"net/http"
	"net/url"
)

// refusal is the whole body of a refused request, the same for every path so
// it tells nothing about what exists. It is plain text that a person may see
// in a frame or a tab, so it is in English and Japanese.
const refusal = "cross-origin request refused\n別の origin からの要求は受け付けません\n"

// isolate refuses the requests that a page on another origin makes to the
// app, so a deck's JavaScript on the decks origin cannot use the app as the
// viewer, even when both origins are on one hostname and the browser attaches
// the app's cookies (cookies are scoped by host, not by port).
//
// Unsafe methods (POST, PUT, DELETE, ...) go through the standard library's
// CrossOriginProtection: Sec-Fetch-Site must be same-origin or none, or, when
// a browser sends no Sec-Fetch-Site, the Origin must match the Host. Safe
// methods from another origin, or another origin of the same site such as
// the decks port, are refused too unless they are a top-level navigation,
// so links into the app keep working while fetches, scripts, images and
// frames cannot reach it or probe what exists. Requests without fetch
// metadata (curl, the CLI, health probes) are not browser page requests and
// pass.
func isolate(next http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cop.Check(r) != nil || !sameOriginOrNavigation(r) {
			h := w.Header()
			h.Set("Content-Type", "text/plain; charset=utf-8")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(refusal))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func sameOriginOrNavigation(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		return err == nil && u.Host == r.Host
	}
	return r.Header.Get("Sec-Fetch-Mode") == "navigate" &&
		r.Header.Get("Sec-Fetch-Dest") == "document"
}
