package appserver

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

// pagesOfThree is a slides.md of three pages.
const pagesOfThree = "# One\n\n---\n\n# Two\n\n---\n\n# Three\n"

// viewKeyOf is the viewKey of a getDeck, getVersion or openShared answer,
// which must be the grant in its frameUrl.
func viewKeyOf(t *testing.T, r reply) string {
	t.Helper()
	want(t, r, http.StatusOK, "")
	var out struct {
		FrameURL string `json:"frameUrl"`
		ViewKey  string `json:"viewKey"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	grant, ok := strings.CutPrefix(out.FrameURL, decksURL+"/?"+decks.GrantParam+"=")
	if !ok || out.ViewKey == "" || out.ViewKey != grant {
		t.Fatalf("viewKey %q, frameUrl %q: want the frame's grant", out.ViewKey, out.FrameURL)
	}
	return out.ViewKey
}

// openView posts the key as the app's page does, signed in with session
// when it is not "", and returns the view handle.
func (f *apiFixture) openView(key string, page any, session string) string {
	f.t.Helper()
	r := f.send("POST", "/api/views", map[string]any{"key": key, "page": page}, session)
	want(f.t, r, http.StatusCreated, "")
	var out map[string]string
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || len(out) != 1 || out["view"] == "" {
		f.t.Fatalf("POST /api/views = %s", r.body)
	}
	return out["view"]
}

type storedView struct {
	userID       sql.NullInt64
	furthestPage int64
}

// storedViews reads every recorded view, the first first.
func (f *apiFixture) storedViews() []storedView {
	f.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT user_id, furthest_page FROM deck_views ORDER BY id`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []storedView
	for rows.Next() {
		var v storedView
		if err := rows.Scan(&v.userID, &v.furthestPage); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

type statsReply struct {
	Total int64 `json:"total"`
	Days  []struct {
		Date  string `json:"date"`
		Opens int64  `json:"opens"`
	} `json:"days"`
	Recent []struct {
		OpenedAt string  `json:"openedAt"`
		Version  int64   `json:"version"`
		OpenedBy *string `json:"openedBy"`
	} `json:"recent"`
}

// by is who opened each of the recent opens, "-" for no one.
func (s statsReply) by() []string {
	out := []string{}
	for _, o := range s.Recent {
		if o.OpenedBy == nil {
			out = append(out, "-")
		} else {
			out = append(out, *o.OpenedBy)
		}
	}
	return out
}

func decodeStats(t *testing.T, r reply) statsReply {
	t.Helper()
	want(t, r, http.StatusOK, "")
	var s statsReply
	if err := json.Unmarshal([]byte(r.body), &s); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return s
}

// A signed-out viewer of a public deck and a share link's holder open a
// view and raise its page without a session, and are anonymous; a
// signed-in viewer is recorded as themselves. The owner reads the stats.
func TestRecordViews(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	bob := mustUser(t, f, "bob")
	bobSession := f.signIn("bob", "bob-password")
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "public"}, alice), http.StatusOK, "")

	// Signed out, on a public deck: the key is the credential.
	key := viewKeyOf(t, f.sendWith("GET", "/api/decks/"+d.ID, nil, "", nil))
	view := f.openView(key, 1, "")
	want(t, f.send("POST", "/api/views/page", map[string]any{"view": view, "page": 3}, ""), http.StatusNoContent, "")
	// It never goes down, and a page past the end is the last one.
	want(t, f.send("POST", "/api/views/page", map[string]any{"view": view, "page": 2}, ""), http.StatusNoContent, "")
	// One opening counts once.
	want(t, f.send("POST", "/api/views", map[string]any{"key": key, "page": 1}, ""), http.StatusNotFound, errBody("not_found"))

	// A share link's holder, even with a session or a bad token, is
	// anonymous.
	token := linkToken(t, f.link(alice, d.ID, nil))
	key = viewKeyOf(t, f.sendWith("GET", "/api/shared/"+token, nil, "", nil))
	view = f.openView(key, 2, bobSession)
	r := f.sendWith("POST", "/api/views/page", map[string]any{"view": view, "page": 99}, "",
		map[string]string{"Authorization": "Bearer not-a-token"})
	want(t, r, http.StatusNoContent, "")

	// A signed-in viewer, on a version's page, is themselves.
	key = viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID+"/versions/1", nil, bobSession))
	f.openView(key, 1.0, bobSession)

	got := f.storedViews()
	if len(got) != 3 || got[0].userID.Valid || got[0].furthestPage != 3 ||
		got[1].userID.Valid || got[1].furthestPage != 3 ||
		got[2].userID.Int64 != bob.ID || got[2].furthestPage != 1 {
		t.Fatalf("views = %+v, want anonymous at 3, anonymous at 3, bob at 1", got)
	}

	s := decodeStats(t, f.send("GET", "/api/decks/"+d.ID+"/stats?version=1&tz=540", nil, aliceSession))
	// The latest first; only the signed-in viewer is named.
	if s.Total != 3 || len(s.Days) != 30 || s.Days[29].Opens != 3 || !slices.Equal(s.by(), []string{"bob", "-", "-"}) {
		t.Errorf("stats = %+v", s)
	}
	for _, o := range s.Recent {
		at, err := time.Parse(time.RFC3339, o.OpenedAt)
		if err != nil || !strings.HasSuffix(o.OpenedAt, "Z") || o.Version != 1 || at.After(time.Now()) || time.Since(at) > time.Minute {
			t.Errorf("recent open %+v (%v), want version 1 just now, in UTC", o, err)
		}
	}
	if strings.Contains(f.send("GET", "/api/decks/"+d.ID+"/stats", nil, aliceSession).body, `"pages"`) {
		t.Error("stats still answer pages")
	}
	// The owner's own views are left out with excludeOwn.
	f.openView(viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession)), 1, aliceSession)
	if s := decodeStats(t, f.bearer("GET", "/api/decks/"+d.ID+"/stats?excludeOwn=1", nil, alice)); s.Total != 3 || !slices.Equal(s.by(), []string{"bob", "-", "-"}) {
		t.Errorf("stats without the owner's = %+v, want 3", s)
	}
	if s := decodeStats(t, f.bearer("GET", "/api/decks/"+d.ID+"/stats", nil, alice)); s.Total != 4 || !slices.Equal(s.by(), []string{"alice", "bob", "-", "-"}) {
		t.Errorf("stats = %+v, want 4", s)
	}
}

// Keys and handles that are not, or no longer, valid are the one 404, and
// a malformed body is 400, signed in or not.
func TestViewRefusals(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	bobSession := f.signIn("bob", "bob-password")
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	key := viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession))
	view := f.openView(key, 1, aliceSession)

	for _, session := range []string{"", bobSession} {
		for _, r := range []reply{
			f.send("POST", "/api/views", map[string]any{"key": "", "page": 1}, session),
			f.send("POST", "/api/views", map[string]any{"key": "not-a-key", "page": 1}, session),
			f.send("POST", "/api/views", map[string]any{"key": view, "page": 1}, session),
			f.send("POST", "/api/views/page", map[string]any{"view": "not-a-view", "page": 1}, session),
			f.send("POST", "/api/views/page", map[string]any{"view": key, "page": 1}, session),
		} {
			want(t, r, http.StatusNotFound, errBody("not_found"))
		}
		// nil sends no body at all.
		for _, in := range []any{
			nil, json.RawMessage("null"), []int{1}, "key", map[string]any{"page": 1}, map[string]any{"key": key},
			map[string]any{"key": key, "page": "1"}, map[string]any{"key": key, "page": 1.5},
			map[string]any{"key": 1, "page": 1},
		} {
			want(t, f.send("POST", "/api/views", in, session), http.StatusBadRequest, errBody("invalid_request"))
		}
		for _, in := range []any{
			nil, json.RawMessage("null"), map[string]any{"page": 1}, map[string]any{"view": view},
			map[string]any{"view": view, "page": 2.5},
		} {
			want(t, f.send("POST", "/api/views/page", in, session), http.StatusBadRequest, errBody("invalid_request"))
		}
	}
	// A key whose viewer may no longer see the deck records nothing: bob's
	// grant of a deck made private again.
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "signed_in"}, alice), http.StatusOK, "")
	bobKey := viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, bobSession))
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "private"}, alice), http.StatusOK, "")
	want(t, f.send("POST", "/api/views", map[string]any{"key": bobKey, "page": 1}, bobSession), http.StatusNotFound, errBody("not_found"))
	if got := f.storedViews(); len(got) != 1 {
		t.Errorf("views = %+v, want alice's one", got)
	}
}

// Only the app's own page records: a request from the decks origin, or
// with a body that is not JSON, is refused, and records nothing.
func TestViewsRefuseCrossOrigin(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	key := viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession))
	view := f.openView(viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession)), 1, aliceSession)
	views := `{"key":"` + key + `","page":1}`
	pages := `{"view":"` + view + `","page":3}`

	for _, h := range []map[string]string{
		{"Origin": decksURL, "Content-Type": "application/json"},
		{"Origin": "https://evil.example", "Content-Type": "application/json"},
		{"Referer": decksURL + "/", "Content-Type": "application/json"},
		{"Origin": "null", "Content-Type": "application/json"},
		{"Origin": appURL, "Content-Type": "text/plain"},
		{"Content-Type": "application/x-www-form-urlencoded"},
		{"Sec-Fetch-Site": "same-site", "Content-Type": "application/json"},
	} {
		for _, session := range []string{"", aliceSession} {
			if r := f.raw("POST", "/api/views", []byte(views), h, session); r.status != http.StatusForbidden {
				t.Errorf("POST /api/views with %v: status %d %s, want 403", h, r.status, r.body)
			}
			if r := f.raw("POST", "/api/views/page", []byte(pages), h, session); r.status != http.StatusForbidden {
				t.Errorf("POST /api/views/page with %v: status %d %s, want 403", h, r.status, r.body)
			}
		}
	}
	if got := f.storedViews(); len(got) != 1 || got[0].furthestPage != 1 {
		t.Fatalf("views = %+v, want the one at page 1", got)
	}
	// A client outside a browser (no Origin, Referer or fetch metadata)
	// records with a JSON body.
	want(t, f.raw("POST", "/api/views", []byte(views), map[string]string{"Content-Type": "application/json"}, ""), http.StatusCreated, "")
}

// The stats of a deck are its owner's only: a missing deck, another user's
// deck, a deck the caller may view and an admin's request all get the same
// bytes, whatever the query; signed out, the one 401.
func TestStatsOnlyForTheOwner(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	admin := f.signIn(adminName, adminPassword)
	mine := decodeDeck(t, f.publish(alice, deckForm(t, "mine", pagesOfThree)...))
	viewable := decodeDeck(t, f.publish(bob, deckForm(t, "viewable", pagesOfThree)...))
	hidden := decodeDeck(t, f.publish(bob, deckForm(t, "hidden", pagesOfThree)...))
	want(t, f.bearer("PUT", "/api/decks/"+viewable.ID+"/visibility", map[string]any{"level": "public"}, bob), http.StatusOK, "")

	queries := []string{"", "?version=1", "?version=2", "?version=x", "?version=01", "?tz=900", "?tz=-721", "?tz=x", "?excludeOwn=yes"}
	missing := f.send("GET", "/api/decks/"+missingDeck+"/stats", nil, aliceSession)
	want(t, missing, http.StatusNotFound, errBody("not_found"))
	for _, q := range queries {
		for _, r := range []reply{
			f.send("GET", "/api/decks/"+missingDeck+"/stats"+q, nil, aliceSession),
			f.send("GET", "/api/decks/"+viewable.ID+"/stats"+q, nil, aliceSession),
			f.send("GET", "/api/decks/"+hidden.ID+"/stats"+q, nil, aliceSession),
			f.bearer("GET", "/api/decks/"+viewable.ID+"/stats"+q, nil, alice),
			f.send("GET", "/api/decks/"+mine.ID+"/stats"+q, nil, admin),
			f.bearer("GET", "/api/decks/"+mine.ID+"/stats"+q, nil, bob),
		} {
			if r.status != missing.status || r.body != missing.body {
				t.Errorf("stats%s = %d %s, want the missing deck's %d %s", q, r.status, r.body, missing.status, missing.body)
			}
		}
		for _, id := range []string{missingDeck, mine.ID, viewable.ID} {
			want(t, f.sendWith("GET", "/api/decks/"+id+"/stats"+q, nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))
		}
	}

	// For the owner, a bad query is 400.
	for _, q := range queries[2:] {
		want(t, f.send("GET", "/api/decks/"+mine.ID+"/stats"+q, nil, aliceSession), http.StatusBadRequest, errBody("invalid_request"))
	}
	// Without views: 30 zero days and an empty list of opens.
	for _, q := range []string{"?version=1&excludeOwn=1&tz=-720", "?tz=840", "?excludeOwn=0", "?tz=0"} {
		s := decodeStats(t, f.send("GET", "/api/decks/"+mine.ID+"/stats"+q, nil, aliceSession))
		if s.Total != 0 || len(s.Days) != 30 || s.Recent == nil || len(s.Recent) != 0 {
			t.Errorf("stats%s = %+v", q, s)
		}
	}
}

// A deck opens, by link too, when its views cannot be recorded; only the
// recording fails.
func TestDecksOpenWhenViewsFail(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	token := linkToken(t, f.link(alice, d.ID, nil))

	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TABLE deck_views`); err != nil {
		t.Fatal(err)
	}

	key := viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession))
	viewKeyOf(t, f.send("GET", "/api/decks/"+d.ID+"/versions/1", nil, aliceSession))
	shared := viewKeyOf(t, f.sendWith("GET", "/api/shared/"+token, nil, "", nil))
	for _, k := range []string{key, shared} {
		want(t, f.send("POST", "/api/views", map[string]any{"key": k, "page": 1}, ""), http.StatusInternalServerError, errBody("internal"))
	}
}
