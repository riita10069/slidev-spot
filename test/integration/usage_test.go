//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// kpiWeek is one week of GET /api/admin/kpis.
type kpiWeek struct {
	Week           string                      `json:"week"`
	Start          string                      `json:"start"`
	DecksPublished int64                       `json:"decksPublished"`
	DecksOpened    int64                       `json:"decksOpened"`
	Operations     int64                       `json:"operations"`
	Share          *float64                    `json:"aiClientOperationShare"`
	Counts         map[string]map[string]int64 `json:"counts"`
}

// kpiWeekKeys is every key of a week of GET /api/admin/kpis, sorted.
var kpiWeekKeys = []string{"aiClientOperationShare", "counts", "decksOpened", "decksPublished", "operations", "start", "week"}

// currentWeek is the current week of the KPIs, as the admin reads them.
// It also checks the key names of the raw reply, which decoding into
// kpiWeek cannot (encoding/json ignores the case of keys): only "weeks" at
// the top, exactly kpiWeekKeys in the week, and no '_' in any key.
func (p *product) currentWeek(t *testing.T, admin map[string]string) kpiWeek {
	t.Helper()
	var raw json.RawMessage
	p.sendJSON(t, admin, "GET", "/api/admin/kpis?weeks=1", "", http.StatusOK, &raw)
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("GET /api/admin/kpis?weeks=1 = %s: %v", raw, err)
	}
	if keys := slices.Sorted(maps.Keys(top)); !slices.Equal(keys, []string{"weeks"}) {
		t.Errorf("GET /api/admin/kpis?weeks=1: top-level keys %v, want [weeks]", keys)
	}
	if weeks, ok := top["weeks"].([]any); ok && len(weeks) == 1 {
		if week, ok := weeks[0].(map[string]any); !ok {
			t.Errorf("GET /api/admin/kpis?weeks=1: week %v, want an object", weeks[0])
		} else if keys := slices.Sorted(maps.Keys(week)); !slices.Equal(keys, kpiWeekKeys) {
			t.Errorf("GET /api/admin/kpis?weeks=1: week keys %v, want %v", keys, kpiWeekKeys)
		}
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				if strings.Contains(k, "_") {
					t.Errorf("GET /api/admin/kpis?weeks=1: key %q at %s has '_', want camelCase", k, path)
				}
				walk(path+"."+k, child)
			}
		case []any:
			for i, child := range v {
				walk(fmt.Sprintf("%s[%d]", path, i), child)
			}
		}
	}
	walk("$", top)

	var got struct {
		Weeks []kpiWeek `json:"weeks"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("GET /api/admin/kpis?weeks=1 = %s: %v", raw, err)
	}
	if len(got.Weeks) != 1 {
		t.Fatalf("GET /api/admin/kpis?weeks=1 = %+v, want one week", got)
	}
	return got.Weeks[0]
}

// TestUsageCounts counts the operations of one deck through each entry
// point on a fresh product, on either database: the CLI's token publishes
// it, an MCP client finds and reads it, a browser opens it, the CLI's token
// deletes it. The admin's KPIs show each where it came from, and the
// stored counts hold nothing but the week, the kind, the entry point and
// the number.
// (The test assumes it does not run across Monday 00:00 UTC.)
func TestUsageCounts(t *testing.T) {
	p := startProduct(t, "")
	admin := p.token(t, "admin")
	const word = "durian"

	// The CLI: an API token publishes a new deck.
	id := p.publishAs(t, admin, word)

	// MCP: a client with a token for /mcp only searches and reads.
	server := discover(t, p, new([]string))
	agent := server.registered(t, "Counter", "none")
	mcpOnly, _ := agent.signedIn(t, "admin", adminPassword, server.resource)
	var found struct{ Decks []struct{ ID string } }
	if r := server.call(t, mcpOnly.Access, "search_decks", map[string]any{"query": word}, &found); r.isError || len(found.Decks) != 1 || found.Decks[0].ID != id {
		t.Fatalf("search_decks %s = %s, want the deck", word, r.text)
	}
	if r := server.call(t, mcpOnly.Access, "read_deck", map[string]any{"deck_id": id}, nil); r.isError {
		t.Fatalf("read_deck = %s", r.text)
	}

	// The screen: a browser session opens the deck and records the view.
	browser := p.signIn(t, "admin", adminPassword)
	key := viewKey(t, "GET /api/decks/{id}", p.getAs(t, browser, p.app+"/api/decks/"+id, nil))
	if a := p.openView(t, browser, key); a.status != http.StatusNoContent {
		t.Fatalf("POST /api/views = %d %s, want 204", a.status, a.body)
	}

	// SC-001: 1 published, 2 opened (MCP and the screen), 4 operations,
	// 3 of them by an AI client.
	zero := map[string]int64{"screen": 0, "cli": 0, "mcp": 0}
	wantCounts := map[string]map[string]int64{
		"publish":    {"screen": 0, "cli": 1, "mcp": 0},
		"open":       {"screen": 1, "cli": 0, "mcp": 1},
		"search":     {"screen": 0, "cli": 0, "mcp": 1},
		"visibility": zero, "restore": zero, "delete": zero,
	}
	checkCounts := func(t *testing.T, step string, w kpiWeek, operations int64, share float64) {
		t.Helper()
		if w.DecksPublished != 1 || w.DecksOpened != 2 || w.Operations != operations || w.Share == nil || *w.Share != share {
			t.Errorf("%s: week %s = %d published, %d opened, %d operations, share %v; want 1, 2, %d, %v",
				step, w.Week, w.DecksPublished, w.DecksOpened, w.Operations, fmtShare(w.Share), operations, share)
		}
		if len(w.Counts) != len(wantCounts) {
			t.Errorf("%s: counts %v, want %v", step, w.Counts, wantCounts)
		}
		for kind, entries := range wantCounts {
			for entry, n := range entries {
				if got, ok := w.Counts[kind][entry]; !ok || got != n || len(w.Counts[kind]) != len(entries) {
					t.Errorf("%s: counts[%s][%s] = %d (of %v), want %d", step, kind, entry, got, w.Counts[kind], n)
				}
			}
		}
	}
	checkCounts(t, "after one deck", p.currentWeek(t, admin), 4, 0.75)

	// SC-002: an OAuth token for the API is MCP too, through /api.
	apiOnly, _ := agent.signedIn(t, "admin", adminPassword, p.app+"/api")
	if a := p.getAs(t, newClient(t, "agent"), p.app+"/api/decks?q="+url.QueryEscape(word), map[string]string{"Authorization": "Bearer " + apiOnly.Access}); a.status != http.StatusOK || !strings.Contains(a.body, id) {
		t.Fatalf("GET /api/decks?q= with the API token = %d %s", a.status, a.body)
	}
	wantCounts["search"]["mcp"] = 2
	checkCounts(t, "after a search through /api", p.currentWeek(t, admin), 5, 0.8)

	// A delete counts once, from its credential: the owner's token is the
	// CLI; another user's refused delete is not counted. The deck's earlier
	// operations stay counted, as the KPIs come from the counts alone.
	p.sendJSON(t, admin, "POST", "/api/admin/users", `{"username":"ben","password":"ben-password-1","role":"user"}`, http.StatusCreated, nil)
	if a := p.do(t, newClient(t, "ben"), "DELETE", p.app+"/api/decks/"+id, nil, p.token(t, "ben")); a.status != http.StatusNotFound {
		t.Fatalf("ben: DELETE /api/decks/{admin's deck} = %d %s, want 404", a.status, a.body)
	}
	if a := p.do(t, newClient(t, "admin"), "DELETE", p.app+"/api/decks/"+id, nil, admin); a.status != http.StatusNoContent {
		t.Fatalf("DELETE /api/decks/{id} = %d %s, want 204", a.status, a.body)
	}
	wantCounts["delete"] = map[string]int64{"screen": 0, "cli": 1, "mcp": 0}
	checkCounts(t, "after a delete", p.currentWeek(t, admin), 6, 5.0/6)

	// SC-004: the counts hold nothing about the deck, the query or who.
	db := openProductDB(t, p.dataDir)
	rows, err := db.Query(`SELECT * FROM operation_counts`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"week", "kind", "entry", "count"}; !slices.Equal(cols, want) {
		t.Errorf("operation_counts columns = %v, want %v", cols, want)
	}
	n := 0
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		n++
		for i, v := range values {
			s := fmt.Sprint(v)
			if b, ok := v.([]byte); ok {
				s = string(b)
			}
			for _, secret := range []string{id, title(word), word, "admin"} {
				if strings.Contains(strings.ToLower(s), strings.ToLower(secret)) {
					t.Errorf("operation_counts.%s = %q holds %q", cols[i], s, secret)
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// publish_new/cli, search/mcp, open/mcp, open/screen, delete/cli.
	if n != 5 {
		t.Errorf("operation_counts has %d rows, want 5", n)
	}
}

func fmtShare(s *float64) string {
	if s == nil {
		return "null"
	}
	return fmt.Sprint(*s)
}
