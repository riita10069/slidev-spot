package appserver

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/usage"
)

type kpiWeek struct {
	Week           string                      `json:"week"`
	Start          string                      `json:"start"`
	DecksPublished int64                       `json:"decksPublished"`
	DecksOpened    int64                       `json:"decksOpened"`
	Operations     int64                       `json:"operations"`
	Share          *float64                    `json:"aiClientOperationShare"`
	Counts         map[string]map[string]int64 `json:"counts"`
}

// kpis decodes a 200 answer of GET /api/admin/kpis.
func kpis(t *testing.T, r reply) []kpiWeek {
	t.Helper()
	want(t, r, http.StatusOK, "")
	var out struct {
		Weeks []kpiWeek `json:"weeks"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return out.Weeks
}

// kpiWeekKeys is every key of a week of GET /api/admin/kpis, sorted.
var kpiWeekKeys = []string{"aiClientOperationShare", "counts", "decksOpened", "decksPublished", "operations", "start", "week"}

// checkKPIKeys checks the key names of a GET /api/admin/kpis body, which
// decoding into kpiWeek cannot (encoding/json ignores the case of keys):
// only "weeks" at the top, exactly kpiWeekKeys in each week, and camelCase
// (no '_') everywhere, the counts included.
func checkKPIKeys(t *testing.T, body string) {
	t.Helper()
	var top map[string]any
	if err := json.Unmarshal([]byte(body), &top); err != nil {
		t.Fatalf("body %s: %v", body, err)
	}
	if keys := slices.Sorted(maps.Keys(top)); !slices.Equal(keys, []string{"weeks"}) {
		t.Errorf("top-level keys %v, want [weeks]", keys)
	}
	weeks, ok := top["weeks"].([]any)
	if !ok || len(weeks) == 0 {
		t.Fatalf("weeks = %v, want a list of weeks", top["weeks"])
	}
	for i, w := range weeks {
		week, ok := w.(map[string]any)
		if !ok {
			t.Fatalf("week %d = %v, want an object", i, w)
		}
		if keys := slices.Sorted(maps.Keys(week)); !slices.Equal(keys, kpiWeekKeys) {
			t.Errorf("week %d keys %v, want %v", i, keys, kpiWeekKeys)
		}
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				if strings.Contains(k, "_") {
					t.Errorf("key %q at %s has '_', want camelCase", k, path)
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
}

// countIntoStore makes f count into its own store, as the server does.
func (f *apiFixture) countIntoStore() {
	f.t.Helper()
	rec := usage.NewRecorder(f.store, time.Now, slog.New(slog.DiscardHandler))
	f.t.Cleanup(rec.Close)
	f.opts.Usage = rec
	f.h = New(f.opts)
}

// zeroCounts is every report kind and entry at 0.
func zeroCounts() map[string]map[string]int64 {
	out := map[string]map[string]int64{}
	for _, kind := range usage.ReportKinds {
		out[kind] = map[string]int64{}
		for _, entry := range usage.Entries {
			out[kind][entry] = 0
		}
	}
	return out
}

func equalCounts(a, b map[string]map[string]int64) bool {
	return maps.EqualFunc(a, b, func(x, y map[string]int64) bool { return maps.Equal(x, y) })
}

// SC-005: the KPIs are refused to anybody but an admin exactly as the
// users list is: a signed-in user, a user's API token, an OAuth token for
// the API (even an admin's, which acts as a user), one for /mcp only, and
// a signed-out client.
func TestKPIsRefuseNonAdmins(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	admin := f.signIn(adminName, adminPassword)
	adminToken := f.createToken(admin, "cli").Token
	adminAPI, _ := f.oauthToken(admin, f.oauth.APIResource())
	adminMCP, _ := f.oauthToken(admin, f.oauth.MCPResource())
	aliceMCP, _ := f.oauthToken(aliceSession, f.oauth.MCPResource())

	for _, tt := range []struct {
		name string
		get  func(path string) reply
		code int
	}{
		{"a signed-in user", func(p string) reply { return f.send("GET", p, nil, aliceSession) }, http.StatusForbidden},
		{"a user's API token", func(p string) reply { return f.bearer("GET", p, nil, alice) }, http.StatusForbidden},
		{"an admin's OAuth token for the API", func(p string) reply { return f.bearer("GET", p, nil, adminAPI) }, http.StatusForbidden},
		{"an admin's OAuth token for /mcp", func(p string) reply { return f.bearer("GET", p, nil, adminMCP) }, http.StatusUnauthorized},
		{"a user's OAuth token for /mcp", func(p string) reply { return f.bearer("GET", p, nil, aliceMCP) }, http.StatusUnauthorized},
		{"signed out", func(p string) reply { return f.send("GET", p, nil, "") }, http.StatusUnauthorized},
	} {
		users := tt.get("/api/admin/users")
		for _, q := range []string{"", "?weeks=4", "?weeks=0", "?weeks=x"} {
			got := tt.get("/api/admin/kpis" + q)
			if got.status != tt.code || got.status != users.status || got.body != users.body ||
				!maps.EqualFunc(got.header, users.header, slices.Equal) {
				t.Errorf("%s: GET /api/admin/kpis%s = %d %v %s, want what GET /api/admin/users answers: %d %v %s",
					tt.name, q, got.status, got.header, got.body, users.status, users.header, users.body)
			}
		}
	}
	// The admin's session and API token are let in.
	if got := kpis(t, f.send("GET", "/api/admin/kpis", nil, admin)); len(got) != 12 {
		t.Errorf("admin session: %d weeks, want 12", len(got))
	}
	if got := kpis(t, f.bearer("GET", "/api/admin/kpis", nil, adminToken)); len(got) != 12 {
		t.Errorf("admin API token: %d weeks, want 12", len(got))
	}
}

func TestKPIsWeeks(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	admin := f.signIn(adminName, adminPassword)

	for _, tt := range []struct {
		query string
		n     int
	}{{"", 12}, {"?weeks=1", 1}, {"?weeks=12", 12}, {"?weeks=52", 52}, {"?weeks=07", 7}, {"?other=3", 12}} {
		// Asked again if the week changed during the request.
		var got []kpiWeek
		var weeks []usage.Week
		for {
			before := time.Now()
			got = kpis(t, f.send("GET", "/api/admin/kpis"+tt.query, nil, admin))
			after := time.Now()
			weeks = usage.LastWeeks(after, tt.n)
			if usage.WeekKey(before) == usage.WeekKey(after) {
				break
			}
		}
		if len(got) != tt.n {
			t.Fatalf("GET /api/admin/kpis%s: %d weeks, want %d", tt.query, len(got), tt.n)
		}
		// Oldest first and the current week last, each with its Monday.
		for i, w := range got {
			if start := weeks[i].Start.Format(time.DateOnly); w.Week != weeks[i].Key || w.Start != start {
				t.Errorf("%s: week %d = %s %s, want %s %s", tt.query, i, w.Week, w.Start, weeks[i].Key, start)
			}
			if s, err := time.Parse(time.DateOnly, w.Start); err != nil || s.Weekday() != time.Monday {
				t.Errorf("%s: start %s is not a Monday", tt.query, w.Start)
			}
			// Nothing was counted: every kind and entry is 0 and the share
			// is null.
			if w.DecksPublished != 0 || w.DecksOpened != 0 || w.Operations != 0 || w.Share != nil || !equalCounts(w.Counts, zeroCounts()) {
				t.Errorf("%s: empty week %+v, want zeros and no share", tt.query, w)
			}
		}
	}
	r := f.send("GET", "/api/admin/kpis?weeks=1", nil, admin)
	checkKPIKeys(t, r.body)
	if !strings.Contains(r.body, `"aiClientOperationShare":null`) {
		t.Errorf("empty week = %s, want the share null", r.body)
	}

	for _, q := range []string{"0", "53", "100", "-1", "%2B5", "%205", "5%20", "x", "", "1.5", "1e1", "0x1", "999999999999999999999"} {
		r := f.send("GET", "/api/admin/kpis?weeks="+q, nil, admin)
		if r.status != http.StatusBadRequest || strings.TrimSpace(r.body) != errBody("invalid_request") {
			t.Errorf("weeks=%s = %d %s, want 400 invalid_request", q, r.status, r.body)
		}
	}
	want(t, f.send("GET", "/api/admin/kpis?weeks=1&weeks=2", nil, admin), http.StatusBadRequest, errBody("invalid_request"))
}

// The counts made just before are in the report, the share is what came
// through the CLI and MCP, and reading counts nothing.
func TestKPIsCounts(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	f.countIntoStore()
	alice, _, aliceSession := f.usersWithTokens()
	apiToken, _ := f.oauthToken(aliceSession, f.oauth.APIResource())
	admin := f.signIn(adminName, adminPassword)
	adminToken := f.createToken(admin, "cli").Token

	// publish_new/cli, publish_version/cli, search/mcp, search/screen and
	// open/screen: 3 of 5 through the CLI or MCP.
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	want(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...), http.StatusOK, "")
	want(t, f.bearer("GET", "/api/decks?q=One", nil, apiToken), http.StatusOK, "")
	want(t, f.send("GET", "/api/decks?q=One", nil, aliceSession), http.StatusOK, "")
	f.openView(viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession)), aliceSession)

	r := f.send("GET", "/api/admin/kpis?weeks=2", nil, admin)
	checkKPIKeys(t, r.body)
	weeks := kpis(t, r)
	if len(weeks) != 2 {
		t.Fatalf("%d weeks, want 2", len(weeks))
	}
	now := weeks[1]
	wantCounts := zeroCounts()
	wantCounts["publish"]["cli"] = 2
	wantCounts["search"]["mcp"] = 1
	wantCounts["search"]["screen"] = 1
	wantCounts["open"]["screen"] = 1
	if now.Week != usage.WeekKey(time.Now()) || now.DecksPublished != 1 || now.DecksOpened != 1 || now.Operations != 5 ||
		now.Share == nil || *now.Share != 0.6 || !equalCounts(now.Counts, wantCounts) {
		t.Errorf("current week = %+v, want 1 published, 1 opened, 5 operations, share 0.6, counts %v", now, wantCounts)
	}
	if last := weeks[0]; last.Operations != 0 || last.Share != nil {
		t.Errorf("last week = %+v, want nothing", last)
	}

	// Reading, by session or API token, any number of times, counts
	// nothing.
	stored := func() []usage.Count {
		t.Helper()
		if err := f.opts.Usage.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		c, err := f.store.OperationCounts(context.Background(), "0000-W01", "9999-W53")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := stored()
	for range 3 {
		again := kpis(t, f.send("GET", "/api/admin/kpis?weeks=2", nil, admin))
		if !equalCounts(again[1].Counts, now.Counts) || again[1].Operations != now.Operations {
			t.Errorf("read again = %+v, want %+v", again[1], now)
		}
		kpis(t, f.bearer("GET", "/api/admin/kpis", nil, adminToken))
	}
	if after := stored(); !slices.Equal(after, before) {
		t.Errorf("stored counts %v after reading, want %v", after, before)
	}
}
