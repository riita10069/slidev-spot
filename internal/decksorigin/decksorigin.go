// Package decksorigin is the HTTP handler of the decks origin, the separate
// origin that will serve uploaded deck SPAs apart from the app's cookies and
// API. No deck is served yet, so every path is a 404.
package decksorigin

import "net/http"

// New returns the decks origin handler.
func New() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.Error(w, "404 page not found", http.StatusNotFound)
	})
}
