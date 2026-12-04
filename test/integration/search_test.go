//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
)

// Search finds the same decks in the same order on every backend: decks
// whose title matches come first, then the rest, the latest first; ASCII
// matches ignore case and Japanese matches the characters as written. The
// expected lists are the same for SQLite and PostgreSQL, so a run on each
// compares the two.
func TestSearchAcrossBackends(t *testing.T) {
	p := startProduct(t, "")
	admin := p.token(t, "admin")

	ids := map[string]string{} // deck ID -> name
	for _, d := range []struct{ name, front, body string }{
		{"intro-guide", "title: 導入ガイド", "# 手順\n\n最初に設定します。"},
		{"results", "title: Results", "# 成果\n\n導入効果が出ました。"},
		{"cache-notes", "title: Cache notes", "# Eviction\n\nLRU first."},
		{"perf", "title: Performance", "# Speed\n\nWe put a CACHE in front of the API."},
		{"tagged", "title: Misc\ntags: [cache]", "# Misc\n\nNothing more."},
		{"cache-two", "title: Second cache", "# Two\n\nMore notes."},
		{"apart", "title: Other", "# Other\n\n導 入 apart, cach e apart."},
		{"case-study", "title: Case study", "# 事例\n\nお客様の導入事例。 We cache too."},
	} {
		slides := []byte("---\n" + d.front + "\n---\n\n" + d.body + "\n")
		body, ct := deckForm(t, d.name, slides, map[string][]byte{"index.html": []byte("<p>" + d.name)})
		a := p.do(t, newClient(t, "publisher"), "POST", p.app+"/api/decks", body,
			map[string]string{"Content-Type": ct, "Authorization": admin["Authorization"]})
		var got struct{ ID string }
		if a.status != http.StatusCreated || json.Unmarshal([]byte(a.body), &got) != nil || got.ID == "" {
			t.Fatalf("publish %s = %d %s", d.name, a.status, a.body)
		}
		ids[got.ID] = d.name
		// The order among the rest is by the time of the last change, in
		// milliseconds: keep the decks' times apart.
		time.Sleep(5 * time.Millisecond)
	}

	server := discover(t, p, new([]string))
	parity := server.registered(t, "Parity", "none")
	signed, _ := parity.signedIn(t, "admin", adminPassword)

	names := func(t *testing.T, what string, found []struct{ ID string }) []string {
		t.Helper()
		out := []string{}
		for _, d := range found {
			n, ok := ids[d.ID]
			if !ok {
				t.Fatalf("%s found the deck %s, which the test did not publish", what, d.ID)
			}
			out = append(out, n)
		}
		return out
	}
	for _, tt := range []struct {
		q    string
		want []string
	}{
		{"導入", []string{"intro-guide", "case-study", "results"}},
		{"cache", []string{"cache-two", "cache-notes", "case-study", "tagged", "perf"}},
		{"CACHE", []string{"cache-two", "cache-notes", "case-study", "tagged", "perf"}},
		{"導入 cache", []string{"case-study"}},
	} {
		t.Run(tt.q, func(t *testing.T) {
			var api struct{ Decks []struct{ ID string } }
			a := p.getAs(t, newClient(t, "searcher"), p.app+"/api/decks?q="+url.QueryEscape(tt.q), admin)
			if a.status != http.StatusOK || json.Unmarshal([]byte(a.body), &api) != nil {
				t.Fatalf("GET /api/decks?q=%s = %d %s", tt.q, a.status, a.body)
			}
			if got := names(t, "GET /api/decks", api.Decks); !slices.Equal(got, tt.want) {
				t.Errorf("GET /api/decks?q=%s = %q, want %q", tt.q, got, tt.want)
			}

			var mcp struct{ Decks []struct{ ID string } }
			if r := server.call(t, signed.Access, "search_decks", map[string]any{"query": tt.q}, &mcp); r.isError {
				t.Fatalf("search_decks %q = %s", tt.q, r.text)
			}
			if got := names(t, "search_decks", mcp.Decks); !slices.Equal(got, tt.want) {
				t.Errorf("search_decks %q = %q, want %q", tt.q, got, tt.want)
			}
		})
	}
}
