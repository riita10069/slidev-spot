package appserver

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// missingDeck is a deck ID no deck has.
const missingDeck = "0123456789abcdef0123456789abcdef"

// group makes a local group with the members.
func (f *apiFixture) group(name string, members ...identity.User) identity.Group {
	f.t.Helper()
	g, err := f.store.CreateGroup(f.t.Context(), name)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, u := range members {
		if err := f.store.AddMember(f.t.Context(), g.ID, u.ID); err != nil {
			f.t.Fatal(err)
		}
	}
	return g
}

// The owner reads and sets a deck's visibility, with a token or the
// session; anyone else gets the 404 of a missing deck.
func TestVisibilityAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	owner := mustUser(t, f, "alice")
	beta := f.group("beta", owner)
	alpha := f.group("alpha", owner)
	theirs := f.group("theirs", mustUser(t, f, "bob"))
	path := "/api/decks/" + d.ID + "/visibility"

	want(t, f.bearer("GET", path, nil, alice), http.StatusOK, `{"level":"private","groups":[]}`)
	// A new deck's reply tells its owner who may see it.
	if !d.Owner || d.Visibility == nil || d.Visibility.Level != decks.VisibilityPrivate || d.Visibility.Groups == nil {
		t.Errorf("published deck = %+v %+v, want owner and private", d, d.Visibility)
	}

	wantGroups := `{"level":"groups","groups":[{"id":` + itoa(alpha.ID) + `,"name":"alpha","source":"local"},{"id":` + itoa(beta.ID) + `,"name":"beta","source":"local"}]}`
	in := map[string]any{"level": "groups", "groups": []int64{beta.ID, alpha.ID, beta.ID}}
	want(t, f.bearer("PUT", path, in, alice), http.StatusOK, wantGroups)
	want(t, f.bearer("GET", path, nil, alice), http.StatusOK, wantGroups)
	// The deck's own reply has the same visibility, for the owner only.
	got := decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice))
	if b, _ := json.Marshal(got.Visibility); !got.Owner || string(b) != wantGroups {
		t.Errorf("owner's deck = owner %v visibility %s", got.Owner, b)
	}
	if list := decodeDecks(t, f.bearer("GET", "/api/decks", nil, alice)); len(list) != 1 || list[0].Visibility == nil || len(list[0].Visibility.Groups) != 2 {
		t.Errorf("owner's list = %+v", list)
	}

	// The session works the same, from the app's page with a JSON body.
	want(t, f.send("PUT", path, map[string]any{"level": "signed_in"}, aliceSession), http.StatusOK, `{"level":"signed_in","groups":[]}`)
	want(t, f.send("GET", path, nil, aliceSession), http.StatusOK, `{"level":"signed_in","groups":[]}`)
	// Write checks stay: a cookie PUT needs a JSON body from the app.
	r := f.raw("PUT", path, []byte(`{"level":"public"}`), map[string]string{"Origin": appURL, "Content-Type": "text/plain"}, aliceSession)
	want(t, r, http.StatusForbidden, errBody("forbidden"))
	want(t, f.bearer("GET", path, nil, alice), http.StatusOK, `{"level":"signed_in","groups":[]}`)

	// Refusals.
	for _, tt := range []struct {
		in   any
		code string
	}{
		{map[string]any{"level": "everyone"}, "invalid_visibility"},
		{map[string]any{}, "invalid_visibility"},
		{map[string]any{"level": "public", "groups": []int64{alpha.ID}}, "invalid_visibility"},
		{map[string]any{"level": "groups"}, "invalid_groups"},
		{map[string]any{"level": "groups", "groups": []int64{}}, "invalid_groups"},
		{map[string]any{"level": "groups", "groups": []int64{theirs.ID}}, "invalid_groups"},
		{map[string]any{"level": "groups", "groups": []int64{999}}, "invalid_groups"},
	} {
		want(t, f.bearer("PUT", path, tt.in, alice), http.StatusBadRequest, errBody(tt.code))
	}
	want(t, f.raw("PUT", path, []byte("nope"), map[string]string{"Authorization": "Bearer " + alice}, ""), http.StatusBadRequest, errBody("invalid_request"))
	want(t, f.bearer("GET", path, nil, alice), http.StatusOK, `{"level":"signed_in","groups":[]}`)

	// Bob sees the signed_in deck but does not own it: no visibility, and
	// its visibility routes are the 404 of a missing deck.
	got = decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, bob))
	if got.ID != d.ID || got.Owner || got.Visibility != nil {
		t.Errorf("bob's deck = %+v", got)
	}
	if r := f.bearer("GET", "/api/decks/"+d.ID, nil, bob); strings.Contains(r.body, "visibility") {
		t.Errorf("bob's deck shows the visibility: %s", r.body)
	}
	for _, p := range []string{path, "/api/decks/" + missingDeck + "/visibility"} {
		want(t, f.bearer("GET", p, nil, bob), http.StatusNotFound, errBody("not_found"))
		want(t, f.bearer("PUT", p, map[string]any{"level": "public"}, bob), http.StatusNotFound, errBody("not_found"))
		want(t, f.bearer("PUT", p, map[string]any{"level": "everyone"}, bob), http.StatusNotFound, errBody("not_found"))
	}
	want(t, f.bearer("GET", path, nil, alice), http.StatusOK, `{"level":"signed_in","groups":[]}`)
	// Signed out, the visibility routes are the one 401.
	want(t, f.sendWith("GET", path, nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.send("PUT", path, map[string]any{"level": "public"}, ""), http.StatusUnauthorized, errBody("unauthenticated"))
}

// GET /api/me/groups lists the caller's own groups, by name.
func TestMyGroups(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	want(t, f.bearer("GET", "/api/me/groups", nil, alice), http.StatusOK, `{"groups":[]}`)
	zed := f.group("zed", mustUser(t, f, "alice"))
	alpha := f.group("alpha", mustUser(t, f, "alice"), mustUser(t, f, "bob"))
	f.group("theirs", mustUser(t, f, "bob"))
	mine := `{"groups":[{"id":` + itoa(alpha.ID) + `,"name":"alpha","source":"local"},{"id":` + itoa(zed.ID) + `,"name":"zed","source":"local"}]}`
	want(t, f.bearer("GET", "/api/me/groups", nil, alice), http.StatusOK, mine)
	want(t, f.send("GET", "/api/me/groups", nil, aliceSession), http.StatusOK, mine)
	if r := f.bearer("GET", "/api/me/groups", nil, bob); !strings.Contains(r.body, "theirs") || strings.Contains(r.body, "zed") {
		t.Errorf("bob's groups = %s", r.body)
	}
	want(t, f.sendWith("GET", "/api/me/groups", nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))
}

// A visibility change takes effect on the very next read, list and search.
func TestVisibilityChangeIsImmediate(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, _ := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Team plans")...))
	path := "/api/decks/" + d.ID + "/visibility"
	team := f.group("team", mustUser(t, f, "alice"), mustUser(t, f, "bob"))
	sees := func() [3]bool {
		t.Helper()
		got := f.bearer("GET", "/api/decks/"+d.ID, nil, bob).status == http.StatusOK
		listed := slices.Equal(deckIDs(decodeDecks(t, f.bearer("GET", "/api/decks", nil, bob))), []string{d.ID})
		found := slices.Equal(deckIDs(decodeDecks(t, f.bearer("GET", searchPath("q", "plans"), nil, bob))), []string{d.ID})
		return [3]bool{got, listed, found}
	}
	if got := sees(); got != [3]bool{} {
		t.Fatalf("private: bob sees %v", got)
	}
	for _, in := range []map[string]any{
		{"level": "groups", "groups": []int64{team.ID}},
		{"level": "signed_in"},
		{"level": "public"},
	} {
		want(t, f.bearer("PUT", path, in, alice), http.StatusOK, "")
		if got := sees(); got != [3]bool{true, true, true} {
			t.Errorf("%v: bob sees %v", in, got)
		}
	}
	want(t, f.bearer("PUT", path, map[string]any{"level": "private"}, alice), http.StatusOK, "")
	if got := sees(); got != [3]bool{} {
		t.Errorf("private again: bob sees %v", got)
	}
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, bob), http.StatusNotFound, errBody("not_found"))
}

// Signed out, GET /api/decks/{id} opens a public deck with a grant for no
// one; a hidden or missing deck, and anything near the route, answers the
// same 401 as every signed-out path.
func TestSignedOutPublicDeck(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, _ := f.usersWithTokens()
	pub := decodeDeck(t, f.publish(alice, deckForm(t, "talk", "# Public talk")...))
	priv := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	signedIn := decodeDeck(t, f.publish(alice, deckForm(t, "notes", "# Notes")...))
	want(t, f.bearer("PUT", "/api/decks/"+pub.ID+"/visibility", map[string]any{"level": "public"}, alice), http.StatusOK, "")
	want(t, f.bearer("PUT", "/api/decks/"+signedIn.ID+"/visibility", map[string]any{"level": "signed_in"}, alice), http.StatusOK, "")

	for _, session := range []string{"", "not-a-session"} {
		r := f.sendWith("GET", "/api/decks/"+pub.ID, nil, session, nil)
		want(t, r, http.StatusOK, "")
		got := decodeDeck(t, r)
		key, _ := strings.CutPrefix(got.FrameURL, decksURL+"/?"+decks.GrantParam+"=")
		g, ok := f.grants.Parse(key)
		if got.ID != pub.ID || got.Title != "Public talk" || got.Owner || got.Visibility != nil ||
			!ok || g.DeckID != pub.ID || g.OwnerID != mustUser(t, f, "alice").ID || g.UserID != 0 || g.LinkID != 0 {
			t.Errorf("signed-out public deck = %+v, grant %+v %v", got, g, ok)
		}
		if strings.Contains(r.body, "visibility") || strings.Contains(r.body, `"owner":true`) {
			t.Errorf("signed-out reply shows the owner's view: %s", r.body)
		}
	}

	first := f.sendWith("GET", "/api/me", nil, "", nil)
	want(t, first, http.StatusUnauthorized, errBody("unauthenticated"))
	for _, p := range []string{
		"/api/decks/" + priv.ID, "/api/decks/" + signedIn.ID, "/api/decks/" + missingDeck, "/api/decks/x",
		"/api/decks/" + pub.ID + "/", "/api/decks/" + pub.ID + "/visibility", "/api/decks/", "/api/decks",
		"/api/decks/" + pub.ID + "/links",
	} {
		for _, session := range []string{"", "not-a-session"} {
			r := f.sendWith("GET", p, nil, session, nil)
			if r.status != first.status || r.body != first.body || r.header.Get("Content-Type") != first.header.Get("Content-Type") ||
				len(r.header.Values("Set-Cookie")) != 0 {
				t.Errorf("GET %s (%q) = %d %q, want the one 401", p, session, r.status, r.body)
			}
		}
	}
	// Only GET passes: other methods on a public deck stay behind the session.
	for _, m := range []string{"HEAD", "DELETE", "PUT", "POST"} {
		if r := f.send(m, "/api/decks/"+pub.ID, nil, ""); r.status != http.StatusUnauthorized {
			t.Errorf("%s public deck signed out = %d", m, r.status)
		}
	}
	// A bad token is still a bad token, public deck or not.
	wantInvalidToken(t, f.bearer("GET", "/api/decks/"+pub.ID, nil, "not-a-token"))
}

// The page gate serves a public deck's page to a signed-out visitor and
// sends them to sign in for any other deck, hidden or missing alike.
func TestPageGatePublicDeck(t *testing.T) {
	const index = `<!doctype html><html lang="en"><title>slidev-spot</title></html>`
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	pub := decodeDeck(t, f.publish(alice, deckForm(t, "talk", "# Talk")...))
	priv := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	want(t, f.bearer("PUT", "/api/decks/"+pub.ID+"/visibility", map[string]any{"level": "public"}, alice), http.StatusOK, "")

	for _, p := range []string{
		"/decks/" + pub.ID, "/Decks/" + pub.ID, "/decks/" + pub.ID + "/",
		// The deck at one of its pages.
		"/decks/" + pub.ID + "/3", "/DECKS/" + pub.ID + "/12/", "/decks/" + pub.ID + "/007",
	} {
		for _, m := range []string{"GET", "HEAD"} {
			r := f.sendWith(m, p, nil, "", nil)
			if r.status != http.StatusOK || r.header.Get("Location") != "" || (m == "GET" && r.body != index) {
				t.Errorf("%s %s signed out = %d %q %q, want the index", m, p, r.status, r.header.Get("Location"), r.body)
			}
		}
	}
	for _, id := range []string{priv.ID, missingDeck} {
		r := f.sendWith("GET", "/decks/"+id, nil, "", nil)
		if r.status != http.StatusFound || r.header.Get("Location") != "/signin?next=%2Fdecks%2F"+id || r.body != "" ||
			r.header.Get("Cache-Control") != "no-store" {
			t.Errorf("GET /decks/%s signed out = %d %q %q", id, r.status, r.header.Get("Location"), r.body)
		}
	}
<<<<<<< HEAD
	// A public deck's version pages are served too, for versions it has.
	want(t, f.publish(alice, deckForm(t, "talk", "# Talk again")...), http.StatusOK, "")
	for _, p := range []string{"/decks/" + pub.ID + "/versions/1", "/decks/" + pub.ID + "/versions/2", "/DECKS/" + pub.ID + "/Versions/2/"} {
		if r := f.sendWith("GET", p, nil, "", nil); r.status != http.StatusOK || r.body != index {
			t.Errorf("GET %s signed out = %d %q, want the index", p, r.status, r.header.Get("Location"))
		}
	}
	// A version it does not have, and any version page of a hidden or
	// missing deck, get the same redirect as any other page.
	for _, p := range []string{
		"/decks/" + pub.ID + "/versions/3", "/decks/" + pub.ID + "/versions/0", "/decks/" + pub.ID + "/versions/01",
		"/decks/" + pub.ID + "/versions/x", "/decks/" + priv.ID + "/versions/1", "/decks/" + missingDeck + "/versions/1",
	} {
		r := f.sendWith("GET", p, nil, "", nil)
		if r.status != http.StatusFound || r.header.Get("Location") != signInFor(p[1:]) || r.body != "" {
			t.Errorf("GET %s signed out = %d %q, want the redirect", p, r.status, r.header.Get("Location"))
		}
	}
	for _, p := range []string{"/decks/" + pub.ID + "/x", "/decks/" + pub.ID + ".js", "/decks", "/decks/" + pub.ID + "/versions",
		"/decks/" + pub.ID + "/versions/1/x", "/decks/" + pub.ID + "/versions/1.js"} {
=======
	// At a page, a hidden deck and a missing one get the same answer, and
	// next= keeps the page, so the visitor lands on it once signed in.
	atPage := func(id string) reply {
		r := f.sendWith("GET", "/decks/"+id+"/3", nil, "", nil)
		r.header.Del("Date")
		return r
	}
	hiddenAt, missingAt := atPage(priv.ID), atPage(missingDeck)
	if hiddenAt.status != http.StatusFound || hiddenAt.header.Get("Location") != "/signin?next=%2Fdecks%2F"+priv.ID+"%2F3" ||
		hiddenAt.body != "" || hiddenAt.header.Get("Cache-Control") != "no-store" {
		t.Errorf("GET /decks/<hidden>/3 signed out = %d %q %q", hiddenAt.status, hiddenAt.header.Get("Location"), hiddenAt.body)
	}
	missingAt.header.Set("Location", strings.ReplaceAll(missingAt.header.Get("Location"), missingDeck, priv.ID))
	if !reflect.DeepEqual(hiddenAt, missingAt) {
		t.Errorf("a hidden deck at a page = %+v, a missing one = %+v; want the same", hiddenAt, missingAt)
	}
	for _, p := range []string{
		"/decks/" + pub.ID + "/x", "/decks/" + pub.ID + ".js", "/decks",
		"/decks/" + pub.ID + "/3x", "/decks/" + pub.ID + "/-1", "/decks/" + pub.ID + "/3/4", "/decks/" + pub.ID + "/3.js",
	} {
>>>>>>> origin/main
		if r := f.sendWith("GET", p, nil, "", nil); r.status != http.StatusFound {
			t.Errorf("GET %s signed out = %d, want the redirect", p, r.status)
		}
	}
	// Signed in, every deck page is the index, as before.
	for _, id := range []string{pub.ID, priv.ID, missingDeck} {
		if r := f.sendWith("GET", "/decks/"+id, nil, aliceSession, nil); r.status != http.StatusOK || r.body != index {
			t.Errorf("GET /decks/%s signed in = %d", id, r.status)
		}
	}
	// Back to private: the next visit is the redirect again.
	want(t, f.bearer("PUT", "/api/decks/"+pub.ID+"/visibility", map[string]any{"level": "private"}, alice), http.StatusOK, "")
	if r := f.sendWith("GET", "/decks/"+pub.ID, nil, "", nil); r.status != http.StatusFound {
		t.Errorf("GET a deck made private signed out = %d, want the redirect", r.status)
	}
}

// The version routes follow the deck's visibility as GET /api/decks/{id}
// does: a group member and a signed-out viewer of a public deck read them,
// and for anyone else every version URL of a hidden deck answers as the same
// URL of a deck that does not exist (SC-004).
func TestVersionsFollowVisibility(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, _ := f.usersWithTokens()
	f.createUser(f.signIn(adminName, adminPassword), "carol", "carol-password", "user")
	carolSession := f.signIn("carol", "carol-password")
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans one")...))
	want(t, f.publish(alice, deckForm(t, "plans", "# Plans two")...), http.StatusOK, "")
	owner := mustUser(t, f, "alice")
	team := f.group("team", owner, mustUser(t, f, "bob"))
	base := "/api/decks/" + d.ID
	suffixes := []string{"/versions", "/versions/1", "/versions/2", "/versions/3", "/versions/0", "/versions/01", "/versions/x"}

	// sameAsMissing checks that every version URL of the deck answers the
	// caller as the same URL of a missing deck.
	sameAsMissing := func(who string, get func(string) reply) {
		t.Helper()
		for _, s := range suffixes {
			hidden, missing := get(base+s), get("/api/decks/"+missingDeck+s)
			if hidden.status != missing.status || hidden.body != missing.body ||
				hidden.header.Get("Content-Type") != missing.header.Get("Content-Type") || len(hidden.header.Values("Set-Cookie")) != 0 {
				t.Errorf("%s GET %s = %d %s, a missing deck %d %s", who, s, hidden.status, hidden.body, missing.status, missing.body)
			}
			if hidden.status != http.StatusNotFound && hidden.status != http.StatusUnauthorized {
				t.Errorf("%s GET %s = %d, want 404 or 401", who, s, hidden.status)
			}
		}
	}
	asBob := func(p string) reply { return f.bearer("GET", p, nil, bob) }
	asCarol := func(p string) reply { return f.send("GET", p, nil, carolSession) }
	signedOut := func(p string) reply { return f.sendWith("GET", p, nil, "", nil) }

	// Private: only alice.
	sameAsMissing("bob", asBob)
	sameAsMissing("signed out", signedOut)
	want(t, asBob(base+"/versions/1"), http.StatusNotFound, errBody("not_found"))
	want(t, signedOut(base+"/versions/1"), http.StatusUnauthorized, errBody("unauthenticated"))

	// Groups: bob, a member, reads them; carol and the signed-out do not.
	if err := f.decks.SetVisibility(t.Context(), owner, d.ID, decks.VisibilityGroups, []int64{team.ID}); err != nil {
		t.Fatal(err)
	}
	list := decodeVersions(t, asBob(base+"/versions")).Versions
	if len(list) != 2 || list[0].Version != 2 || !list[0].Latest || list[1].Title != "Plans one" || list[1].PublishedBy != "alice" {
		t.Errorf("bob's versions = %+v", list)
	}
	r := asBob(base + "/versions/1")
	want(t, r, http.StatusOK, "")
	v := decodeDeck(t, r)
	if g, ok := f.grantOf(v.FrameURL); v.Title != "Plans one" || v.Version != 1 || v.Latest != 2 || v.Owner || v.Visibility != nil ||
		!ok || g.Version != 1 || g.OwnerID != owner.ID || g.UserID != mustUser(t, f, "bob").ID {
		t.Errorf("bob's version 1 = %s, grant %+v %v", r.body, g, ok)
	}
	if strings.Contains(r.body, "visibility") {
		t.Errorf("bob's version shows the visibility: %s", r.body)
	}
	sameAsMissing("carol", asCarol)
	sameAsMissing("signed out", signedOut)
	// Seeing a deck is not owning it.
	want(t, f.bearer("POST", base+"/rollback", map[string]any{"version": 1}, bob), http.StatusNotFound, errBody("not_found"))

	// Public: signed out reads them too, with a grant for no one.
	if err := f.decks.SetVisibility(t.Context(), owner, d.ID, decks.VisibilityPublic, nil); err != nil {
		t.Fatal(err)
	}
	for _, session := range []string{"", "not-a-session"} {
		list := decodeVersions(t, f.sendWith("GET", base+"/versions", nil, session, nil)).Versions
		if len(list) != 2 || list[1].URL != appURL+"/decks/"+d.ID+"/versions/1" || list[0].PublishedAt == "" {
			t.Errorf("signed-out versions = %+v", list)
		}
		// No username reaches a signed-out reader.
		if r := f.sendWith("GET", base+"/versions", nil, session, nil); strings.Contains(r.body, "publishedBy") || strings.Contains(r.body, "alice") {
			t.Errorf("signed-out versions name the publisher: %s", r.body)
		}
		r := f.sendWith("GET", base+"/versions/1", nil, session, nil)
		want(t, r, http.StatusOK, "")
		v := decodeDeck(t, r)
		if g, ok := f.grantOf(v.FrameURL); v.Title != "Plans one" || v.Version != 1 || v.Owner || !ok || g.Version != 1 || g.UserID != 0 || g.LinkID != 0 {
			t.Errorf("signed-out version 1 = %s, grant %+v %v", r.body, g, ok)
		}
		if strings.Contains(r.body, "visibility") || strings.Contains(r.body, `"owner":true`) {
			t.Errorf("signed-out version shows the owner's view: %s", r.body)
		}
		// A version it does not have, or a malformed number, is the one 401.
		for _, n := range []string{"3", "0", "x"} {
			want(t, f.sendWith("GET", base+"/versions/"+n, nil, session, nil), http.StatusUnauthorized, errBody("unauthenticated"))
		}
	}
	// Near misses stay behind the session check, and only GET passes.
	for _, p := range []string{base + "/versions/", base + "/versions/1/", base + "/Versions", base + "/versions/1/x", base + "/x/1", base + "/rollback",
		"/api/decks/x%2Fversions/1", "/api/decks/" + d.ID + "%2Fversions", "/api/decks/" + d.ID + "/versions%2F1"} {
		want(t, signedOut(p), http.StatusUnauthorized, errBody("unauthenticated"))
	}
	for _, m := range []string{"HEAD", "POST", "PUT", "DELETE"} {
		if r := f.send(m, base+"/versions/1", nil, ""); r.status != http.StatusUnauthorized {
			t.Errorf("%s version signed out = %d", m, r.status)
		}
	}
	want(t, f.send("POST", base+"/rollback", map[string]any{"version": 1}, carolSession), http.StatusNotFound, errBody("not_found"))
	if got := decodeDeck(t, f.bearer("GET", base, nil, alice)); got.Version != 2 {
		t.Errorf("refused rollbacks changed the deck: %+v", got)
	}
}
