//go:build integration

package integration

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// pomeloSlides is a deck of three pages.
const pomeloSlides = "---\ntitle: Pomelo plan\n---\n\n# One\n\n---\n\n# Two\n\n---\n\n# Three\n"

type deckStats struct {
	Total int64
	Days  []struct {
		Date  string
		Opens int64
	}
	Recent []struct {
		OpenedAt string
		Version  int64
		OpenedBy *string
	}
}

// openView records one opening with the view key, as the deck's page does
// with the app's Origin, and answers the view handle.
func (p *product) openView(t *testing.T, c *client, key string, page int) (string, answer) {
	t.Helper()
	a := p.do(t, c, "POST", p.app+"/api/views", []byte(`{"key":`+strconv.Quote(key)+`,"page":`+strconv.Itoa(page)+`}`),
		map[string]string{"Origin": p.app, "Content-Type": "application/json"})
	var v struct{ View string }
	if a.status == http.StatusCreated && json.Unmarshal([]byte(a.body), &v) == nil && v.View != "" {
		return v.View, a
	}
	return "", a
}

func viewKey(t *testing.T, what string, a answer) string {
	t.Helper()
	var d struct{ ViewKey string }
	if a.status != http.StatusOK || json.Unmarshal([]byte(a.body), &d) != nil || d.ViewKey == "" {
		t.Fatalf("%s = %d %s, want a viewKey", what, a.status, a.body)
	}
	return d.ViewKey
}

// TestViews records views of a deck through a share link (signed out) and
// by a signed-in viewer, checks what is stored and what its owner's stats
// say, and that the stats API answers everybody else exactly as it answers
// for a deck that does not exist.
func TestViews(t *testing.T) {
	p := startProduct(t, "")
	admin := p.token(t, "admin")
	ids := map[string]int64{}
	for _, u := range []string{"aiko", "ben"} {
		var got apiUser
		p.sendJSON(t, admin, "POST", "/api/admin/users", `{"username":"`+u+`","password":"`+u+`-password-1","role":"user"}`, http.StatusCreated, &got)
		ids[u] = got.ID
	}
	aiko, ben := p.token(t, "aiko"), p.token(t, "ben")

	body, ct := deckForm(t, "deck-pomelo", []byte(pomeloSlides), map[string][]byte{"index.html": []byte("<p>deck pomelo")})
	pub := p.do(t, newClient(t, "publisher"), "POST", p.app+"/api/decks", body, map[string]string{"Content-Type": ct, "Authorization": aiko["Authorization"]})
	var deck struct{ ID string }
	if pub.status != http.StatusCreated || json.Unmarshal([]byte(pub.body), &deck) != nil || deck.ID == "" {
		t.Fatalf("publish deck-pomelo = %d %s", pub.status, pub.body)
	}
	id := deck.ID
	p.setVisibility(t, aiko, id, "signed_in")
	l := p.createLink(t, aiko, id)

	// Signed out, through the share link: the key opens one view, which
	// the handle raises to page 3; the same key a second time is refused.
	visitor := newClient(t, "signed out")
	key := viewKey(t, "GET /api/shared/<token>", p.getAs(t, visitor, p.app+"/api/shared/"+l.token, nil))
	handle, a := p.openView(t, visitor, key, 1)
	if handle == "" {
		t.Fatalf("POST /api/views with the share link's key = %d %s, want 201 with a view", a.status, a.body)
	}
	if _, again := p.openView(t, visitor, key, 1); again.status != http.StatusNotFound {
		t.Errorf("POST /api/views with a used key = %d %s, want 404", again.status, again.body)
	}
	raised := p.do(t, visitor, "POST", p.app+"/api/views/page", []byte(`{"view":`+strconv.Quote(handle)+`,"page":3}`),
		map[string]string{"Origin": p.app, "Content-Type": "application/json"})
	if raised.status != http.StatusNoContent {
		t.Fatalf("POST /api/views/page = %d %s, want 204", raised.status, raised.body)
	}

	// Ben, signed in, who may see the deck, opens it at page 2.
	benBrowser := p.signIn(t, "ben", "ben-password-1")
	benKey := viewKey(t, "ben: GET /api/decks/{id}", p.getAs(t, benBrowser, p.app+"/api/decks/"+id, nil))
	if h, a := p.openView(t, benBrowser, benKey, 2); h == "" {
		t.Fatalf("ben: POST /api/views = %d %s, want 201", a.status, a.body)
	}

	db, err := sql.Open("sqlite", "file:"+filepath.Join(p.dataDir, "slidev-spot.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT user_id, furthest_page FROM deck_views WHERE deck_id = ? ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	type stored struct {
		user sql.NullInt64
		page int64
	}
	var views []stored
	for rows.Next() {
		var v stored
		if err := rows.Scan(&v.user, &v.page); err != nil {
			t.Fatal(err)
		}
		views = append(views, v)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	want := []stored{{page: 3}, {user: sql.NullInt64{Int64: ids["ben"], Valid: true}, page: 2}}
	if !slices.Equal(views, want) {
		t.Errorf("stored views = %+v, want the share link's without a user at page 3 and ben's at page 2", views)
	}

	var st deckStats
	p.sendJSON(t, aiko, "GET", "/api/decks/"+id+"/stats", "", http.StatusOK, &st)
	if st.Total != 2 || len(st.Days) != 30 || st.Days[29].Opens != 2 {
		t.Errorf("aiko's stats = %+v, want 2 opens, today", st)
	}
	// Ben's open, the latest, names him; the share link's names no one.
	if got := st.Recent; len(got) != 2 || got[0].OpenedBy == nil || *got[0].OpenedBy != "ben" || got[1].OpenedBy != nil ||
		got[0].Version != 1 || got[1].Version != 1 {
		t.Errorf("aiko's recent opens = %+v, want ben's and then one by no one", got)
	}

	// Anybody but the owner, whatever the query: the answer about the deck
	// is the answer about a missing deck, with the ID swapped.
	callers := []struct {
		name string
		c    *client
		h    map[string]string
	}{
		{"ben by token", newClient(t, "ben by token"), ben},
		{"ben by cookie", benBrowser, nil},
		{"the admin", newClient(t, "admin"), admin},
		{"signed out", newClient(t, "signed out"), nil},
	}
	for _, caller := range callers {
		for _, q := range []string{"", "?version=1", "?version=7", "?version=x", "?excludeOwn=1", "?tz=9999"} {
			theirs := p.getAs(t, caller.c, p.app+"/api/decks/"+id+"/stats"+q, caller.h)
			missing := p.getAs(t, caller.c, p.app+"/api/decks/"+missingID+"/stats"+q, caller.h)
			wantStatus := http.StatusNotFound
			if caller.name == "signed out" {
				wantStatus = http.StatusUnauthorized
			}
			if theirs.status != wantStatus {
				t.Errorf("%s: GET stats%s = %d %s, want %d", caller.name, q, theirs.status, theirs.body, wantStatus)
			}
			if theirs.without(id) != missing.without(missingID) {
				t.Errorf("%s: GET stats%s of the deck\n%s\ndiffers from a missing deck's\n%s", caller.name, q, theirs.without(id), missing.without(missingID))
			}
		}
	}
	// Ben may see the deck itself.
	if a := p.getAs(t, newClient(t, "ben by token"), p.app+"/api/decks/"+id, ben); a.status != http.StatusOK {
		t.Errorf("ben: GET /api/decks/{id} = %d, want 200", a.status)
	}
}
