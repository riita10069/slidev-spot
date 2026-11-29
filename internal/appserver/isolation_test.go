package appserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A deck on the decks origin (same host, port 3001) and pages on other sites
// must not reach the app; the app's own pages, typed URLs, links into the app
// and non-browser clients must. Navigations reach the page gate, which
// sends these signed-out requests to the sign-in page (302).
func TestIsolation(t *testing.T) {
	const deck = "http://127.0.0.1:3001"
	tests := []struct {
		name, method, path string
		headers            map[string]string
		status             int
	}{
		{"no fetch metadata (curl, CLI, probes)", "GET", "/healthz", nil, 200},
		{"typed URL", "GET", "/", map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, 302},
		{"app loads its own asset", "GET", "/assets/app.js", map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "script"}, 200},
		{"link from another site", "GET", "/decks/abc", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, 302},
		{"deck navigates the top window to the app", "GET", "/", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, 302},
		{"deck fetches the app", "GET", "/healthz", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty", "Origin": deck}, 403},
		{"deck fetches without cors", "GET", "/", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "empty"}, 403},
		{"deck loads an app script", "GET", "/assets/app.js", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "script"}, 403},
		{"deck frames the app", "GET", "/", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"}, 403},
		{"another site embeds the app", "GET", "/", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "object"}, 403},
		{"deck posts a form to the app", "POST", "/", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Origin": deck}, 403},
		{"old browser posts from the deck", "POST", "/", map[string]string{"Origin": deck}, 403},
		{"app posts to itself", "POST", "/", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://127.0.0.1:3000"}, 405},
		{"old browser posts from the app", "POST", "/", map[string]string{"Origin": "http://127.0.0.1:3000"}, 405},
		{"old browser fetches from the deck", "GET", "/healthz", map[string]string{"Origin": deck}, 403},
		{"old browser fetches from an opaque origin", "GET", "/", map[string]string{"Origin": "null"}, 403},
		{"old browser loads the app's module script", "GET", "/assets/app.js", map[string]string{"Origin": "http://127.0.0.1:3000"}, 200},
	}
	h := newUIFixture(t, ui).h
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://127.0.0.1:3000"+tt.path, nil)
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			if res.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.status)
			}
			if tt.status == http.StatusForbidden {
				if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
					t.Errorf("Cache-Control = %q, want no-store", cc)
				}
				if ct := res.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
					t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", ct)
				}
				if b := body(t, res); b != refusal {
					t.Errorf("body = %q, want the refusal and nothing from the app", b)
				}
			}
		})
	}
}
