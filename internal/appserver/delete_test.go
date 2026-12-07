package appserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/decksorigin"
)

// The owner deletes a deck with the session cookie from the app's page or
// with a personal token; the deck is gone for every route afterwards.
func TestDeleteDeck(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	byCookie := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	byToken := decodeDeck(t, f.publish(alice, deckForm(t, "other", "# Other")...))
	link := f.link(alice, byCookie.ID, nil)

	r := f.send("DELETE", "/api/decks/"+byCookie.ID, nil, aliceSession)
	want(t, r, http.StatusNoContent, "")
	if r.body != "" {
		t.Errorf("cookie delete body = %q, want none", r.body)
	}
	r = f.bearer("DELETE", "/api/decks/"+byToken.ID, nil, alice)
	want(t, r, http.StatusNoContent, "")
	if r.body != "" {
		t.Errorf("token delete body = %q, want none", r.body)
	}

	notFound := errBody("not_found")
	for _, id := range []string{byCookie.ID, byToken.ID} {
		for _, p := range []string{"", "/versions", "/versions/1", "/visibility", "/links", "/stats"} {
			want(t, f.bearer("GET", "/api/decks/"+id+p, nil, alice), http.StatusNotFound, notFound)
		}
		// A second delete is the same 404 as for a deck that never was.
		want(t, f.bearer("DELETE", "/api/decks/"+id, nil, alice), http.StatusNotFound, notFound)
	}
	want(t, f.sendWith("GET", "/api/shared/"+linkToken(t, link), nil, "", nil), http.StatusNotFound, "")
	if list := decodeDecks(t, f.bearer("GET", "/api/decks", nil, alice)); len(list) != 0 {
		t.Errorf("decks after delete = %v", deckIDs(list))
	}
}

// A cookie request from another page is refused before anything is
// deleted: a foreign Origin by the app's isolation, a foreign Referer by the
// API's CSRF check.
func TestDeleteDeckCrossOrigin(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))

	r := f.sendWith("DELETE", "/api/decks/"+d.ID, nil, aliceSession, map[string]string{"Origin": "https://evil.example"})
	want(t, r, http.StatusForbidden, "")
	if r.body != refusal {
		t.Errorf("foreign Origin body = %q, want the refusal", r.body)
	}
	want(t, f.sendWith("DELETE", "/api/decks/"+d.ID, nil, aliceSession, map[string]string{"Referer": "https://evil.example/page"}),
		http.StatusForbidden, errBody("forbidden"))
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice), http.StatusOK, "")
}

// Anyone but the owner, an admin included, gets the very same 404 as for a
// deck that does not exist, and the deck stays.
func TestDeleteDeckNotTheOwner(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	bobSession := f.signIn("bob", "bob-password")
	admin := f.signIn(adminName, adminPassword)
	adminToken := f.createToken(admin, "cli").Token
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "public"}, alice), http.StatusOK, "")

	missing := f.bearer("DELETE", "/api/decks/"+missingDeck, nil, alice)
	want(t, missing, http.StatusNotFound, errBody("not_found"))
	for _, tt := range []struct {
		name string
		r    reply
	}{
		{"bob's token", f.bearer("DELETE", "/api/decks/"+d.ID, nil, bob)},
		{"bob's session", f.send("DELETE", "/api/decks/"+d.ID, nil, bobSession)},
		{"an admin's session", f.send("DELETE", "/api/decks/"+d.ID, nil, admin)},
		{"an admin's token", f.bearer("DELETE", "/api/decks/"+d.ID, nil, adminToken)},
		{"a missing deck with a session", f.send("DELETE", "/api/decks/"+missingDeck, nil, bobSession)},
		{"a malformed id", f.bearer("DELETE", "/api/decks/x", nil, alice)},
	} {
		if tt.r.status != missing.status || tt.r.body != missing.body {
			t.Errorf("%s = %d %q, want %d %q", tt.name, tt.r.status, tt.r.body, missing.status, missing.body)
		}
	}
	want(t, f.send("GET", "/api/decks/"+d.ID, nil, aliceSession), http.StatusOK, "")
	want(t, f.send("GET", "/api/decks/"+d.ID+"/versions/1", nil, aliceSession), http.StatusOK, "")
}

func TestDeleteDeckSignedOut(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, _ := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", pagesOfThree)...))
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "public"}, alice), http.StatusOK, "")

	for _, id := range []string{d.ID, missingDeck} {
		want(t, f.send("DELETE", "/api/decks/"+id, nil, ""), http.StatusUnauthorized, errBody("unauthenticated"))
	}
	want(t, f.send("GET", "/api/decks/"+d.ID, nil, ""), http.StatusOK, "")
}

// FR-003: an OAuth access token for the API may work on a deck but never
// delete it. Every id, existing, missing or with an escaped slash, gets
// the same 403 as any path the token cannot reach, so the answer tells
// nothing about the deck; the rest of the deck's routes stay open.
func TestDeleteDeckOAuthRefused(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	tok, _ := f.oauthToken(aliceSession, f.oauth.APIResource())
	d := decodeDeck(t, f.publish(tok, deckForm(t, "talk", pagesOfThree)...))

	forbidden := f.bearer("DELETE", "/api/decks/"+d.ID, nil, tok)
	want(t, forbidden, http.StatusForbidden, errBody("forbidden"))
	for _, p := range []string{"/api/decks/" + missingDeck, "/api/decks/x", "/api/decks/" + d.ID + "%2Fx", "/api/decks/%2F"} {
		if r := f.bearer("DELETE", p, nil, tok); r.status != forbidden.status || r.body != forbidden.body {
			t.Errorf("DELETE %s = %d %q, want %d %q", p, r.status, r.body, forbidden.status, forbidden.body)
		}
	}
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, tok), http.StatusOK, "")
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice), http.StatusOK, "")

	// A share link of the deck is still the token's to revoke.
	l := f.link(tok, d.ID, nil)
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/"+strconv.FormatInt(l.ID, 10), nil, tok), http.StatusNoContent, "")
}

// originGet asks the decks origin h for target with the cookies, as the
// browser's frame does, and returns the answer and the cookies it sets.
func originGet(t *testing.T, h http.Handler, target string, cookies []*http.Cookie) (reply, []*http.Cookie) {
	t.Helper()
	req := httptest.NewRequest("GET", target, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	return reply{rec.Code, res.Header, rec.Body.String()}, res.Cookies()
}

// sameAnswer fails unless got has the status, body and headers (but Date)
// of the never-existing counterpart.
func sameAnswer(t *testing.T, what string, got, never reply) {
	t.Helper()
	g, n := got.header.Clone(), never.header.Clone()
	g.Del("Date")
	n.Del("Date")
	if got.status != never.status || got.body != never.body || !reflect.DeepEqual(g, n) {
		t.Errorf("%s = %d %q %v, want what a deck that never was gets: %d %q %v", what, got.status, got.body, g, never.status, never.body, n)
	}
}

// keepFiles makes f's decks service fail to remove any deck files, as a
// volume that refuses does: a delete then leaves them on disk.
func (f *apiFixture) keepFiles() {
	f.t.Helper()
	f.decks = decks.New(f.store, keptFiles{decks.NewStorage(f.dir)}, laterEachCall(), slog.New(slog.DiscardHandler))
	f.opts.Decks = f.decks
	f.opts.Views = decks.NewViews(f.decks, f.grants)
	f.h = New(f.opts)
}

// keptFiles is the volume, except that no content can be removed.
type keptFiles struct{ *decks.Storage }

func (keptFiles) RemoveContent(context.Context, string, string) error {
	return errors.New("volume refuses")
}

// FR-007: once its owner deletes a public deck, every door answers as for a
// deck that never existed, even if its files remain: the API's deck routes
// for anyone, reads and writes, its share links, search, MCP, the view
// count, and the decks origin with the grants issued before the delete,
// also those already opened in a browser.
func TestDeletedDeckIsNeverExisting(t *testing.T) {
	for _, filesLeft := range []bool{false, true} {
		t.Run(map[bool]string{false: "files removed", true: "files left"}[filesLeft], func(t *testing.T) {
			testDeletedDeckIsNeverExisting(t, filesLeft)
		})
	}
}

func testDeletedDeckIsNeverExisting(t *testing.T, filesLeft bool) {
	f := newAPIFixture(t, appURL, nil)
	if filesLeft {
		f.keepFiles()
	}
	u := f.mcpUsers()
	aliceSession := f.signIn("alice", "alice-password")
	bobSession := f.signIn("bob", "bob-password")
	origin := decksorigin.New(decksorigin.Options{Decks: f.decks, Files: decks.NewStorage(f.dir), Grants: f.grants, DecksURL: decksURL, PublicURL: appURL})
	sessions := map[string]string{"owner": aliceSession, "bob": bobSession, "signed out": ""}
	searches := []string{searchPath("q", "zebra"), searchPath("tag", "zebra"), searchPath("q", "zebra", "tag", "zebra")}
	mcpSearch := func(tok string) toolReply {
		return f.tool(tok, "search_decks", map[string]any{"query": "zebra"})
	}
	// What each door says before the deck exists.
	searchedBefore := map[string]reply{}
	for who, s := range sessions {
		for _, p := range searches {
			searchedBefore[who+" "+p] = f.send("GET", p, nil, s)
		}
	}
	mcpBefore := map[string]toolReply{"owner": mcpSearch(u.alice), "bob": mcpSearch(u.bob)}

	slides := "---\ntitle: Zebra crossings\ntags: [zebra]\n---\n# Zebra crossings\n\nStripes everywhere"
	id := f.deckOf(u.alice, "zebra", slides, decks.VisibilityPublic)
	want(t, f.publish(u.alice, deckForm(t, "zebra", slides+"\n\nagain")...), http.StatusOK, "")
	pinned := linkToken(t, f.link(u.alice, id, map[string]any{"version": 1}))
	latest := linkToken(t, f.link(u.alice, id, map[string]any{"version": "latest"}))

	// Every door shows the deck now, and hands out its frames.
	frames := map[string]string{}
	for who, s := range sessions {
		frames[who] = decodeDeck(t, f.send("GET", "/api/decks/"+id, nil, s)).FrameURL
		if s == "" {
			continue // the search is for those signed in
		}
		if hits := decodeDecks(t, f.send("GET", searchPath("q", "zebra"), nil, s)); !slices.Contains(deckIDs(hits), id) {
			t.Fatalf("%s's search before the delete = %v, want %s", who, deckIDs(hits), id)
		}
	}
	frames["version 1"] = decodeDeck(t, f.send("GET", "/api/decks/"+id+"/versions/1", nil, aliceSession)).FrameURL
	for name, tok := range map[string]string{"pinned link": pinned, "latest link": latest} {
		r := f.sendWith("GET", "/api/shared/"+tok, nil, "", nil)
		want(t, r, http.StatusOK, "")
		frames[name] = decodeDeck(t, r).FrameURL
	}
	grants := map[string]decks.Grant{}
	for name, frame := range frames {
		g, ok := f.grantOf(frame)
		if !ok || g.DeckID != id {
			t.Fatalf("%s frame %q: grant %+v %v", name, frame, g, ok)
		}
		grants[name] = g
	}
	if hits, _ := searchHits(t, mcpSearch(u.bob)); !slices.Contains(hitIDs(hits), id) {
		t.Fatalf("bob's search_decks before the delete = %v", hitIDs(hits))
	}
	readOf(t, f.tool(u.bob, "read_deck", map[string]any{"deck_id": id}))
	// Half the frames are opened in a browser before the delete; their
	// cookie entries must not outlive the deck either.
	opened := map[string][]*http.Cookie{}
	for _, name := range []string{"owner", "bob", "pinned link"} {
		r, cookies := originGet(t, origin, frames[name], nil)
		want(t, r, http.StatusOK, "")
		if r.body != "<p>zebra" || len(cookies) != 1 {
			t.Fatalf("%s frame before the delete = %q, cookies %v", name, r.body, cookies)
		}
		if r, _ := originGet(t, origin, decksURL+"/assets/app.js", cookies); r.status != http.StatusOK || r.body != "console.log(1)" {
			t.Fatalf("%s's asset before the delete = %d %q", name, r.status, r.body)
		}
		opened[name] = cookies
	}

	// The API's answers for a deck that never was, asked before the delete.
	paths := []string{"", "/versions", "/versions/1", "/visibility", "/links", "/stats"}
	writes := []struct {
		method, path string
		in           any
	}{
		{"PUT", "/visibility", map[string]any{"level": "private", "groups": []int64{}}},
		{"POST", "/links", nil},
		{"POST", "/rollback", map[string]any{"version": 1}},
		{"DELETE", "/links/1", nil},
		{"DELETE", "", nil},
	}
	never := map[string]reply{}
	for who, s := range sessions {
		for _, p := range paths {
			never[who+" "+p] = f.send("GET", "/api/decks/"+missingDeck+p, nil, s)
		}
		for _, w := range writes {
			never[who+" "+w.method+" "+w.path] = f.send(w.method, "/api/decks/"+missingDeck+w.path, w.in, s)
		}
	}
	unknownLink := f.sendWith("GET", "/api/shared/"+strings.Repeat("A", len(pinned)), nil, "", nil)
	mcpCalls := map[string]map[string]any{
		"read_deck":      {},
		"set_visibility": {"level": "private"},
	}
	mcpCall := func(tok, tool, deck string) toolReply {
		args := map[string]any{"deck_id": deck}
		for k, v := range mcpCalls[tool] {
			args[k] = v
		}
		return f.tool(tok, tool, args)
	}
	mcpMissing := map[string]toolReply{}
	for who, tok := range map[string]string{"owner": u.alice, "bob": u.bob} {
		for tool := range mcpCalls {
			mcpMissing[who+" "+tool] = mcpCall(tok, tool, missingDeck)
		}
	}

	// The view count takes a fresh grant of each frame now; the frames'
	// own keys are kept unused for after the delete.
	for name, g := range grants {
		if r := f.send("POST", "/api/views", map[string]any{"key": f.grants.Issue(g)}, ""); r.status != http.StatusNoContent {
			t.Fatalf("%s's view before the delete = %d %s", name, r.status, r.body)
		}
	}

	want(t, f.send("DELETE", "/api/decks/"+id, nil, aliceSession), http.StatusNoContent, "")
	if _, err := os.Stat(filepath.Join(f.dir, "decks", id)); filesLeft != (err == nil) {
		t.Fatalf("deck files after the delete: %v, want them left %v", err, filesLeft)
	}

	for who, s := range sessions {
		for _, p := range paths {
			sameAnswer(t, who+" GET /api/decks/<deleted>"+p, f.send("GET", "/api/decks/"+id+p, nil, s), never[who+" "+p])
		}
		for _, w := range writes {
			sameAnswer(t, who+" "+w.method+" /api/decks/<deleted>"+w.path, f.send(w.method, "/api/decks/"+id+w.path, w.in, s), never[who+" "+w.method+" "+w.path])
		}
		for _, p := range searches {
			sameAnswer(t, who+" GET "+p, f.send("GET", p, nil, s), searchedBefore[who+" "+p])
		}
	}
	if never["signed out /versions"].status != http.StatusUnauthorized {
		t.Errorf("signed out /versions of a missing deck = %d, want 401", never["signed out /versions"].status)
	}
	for name, tok := range map[string]string{"pinned link": pinned, "latest link": latest} {
		sameAnswer(t, "GET /api/shared/<"+name+">", f.sendWith("GET", "/api/shared/"+tok, nil, "", nil), unknownLink)
	}
	for who, tok := range map[string]string{"owner": u.alice, "bob": u.bob} {
		if got := mcpSearch(tok); got.raw != mcpBefore[who].raw {
			t.Errorf("%s's search_decks after the delete = %s, want %s", who, got.raw, mcpBefore[who].raw)
		}
		for tool := range mcpCalls {
			if got := mcpCall(tok, tool, id); got.raw != mcpMissing[who+" "+tool].raw {
				t.Errorf("%s's %s of the deleted deck = %s, want %s", who, tool, got.raw, mcpMissing[who+" "+tool].raw)
			}
		}
	}

	// The decks origin refuses each grant as one naming a deck that never
	// was: fresh, and from the browser that opened it before; so does the
	// view count, which takes the same grant as its key.
	for name, g := range grants {
		g.DeckID = missingDeck
		missingKey := f.grants.Issue(g)
		refused, _ := originGet(t, origin, decksURL+"/?"+decks.GrantParam+"="+missingKey, nil)
		if refused.status != http.StatusNotFound {
			t.Fatalf("a grant of a missing deck = %d %q", refused.status, refused.body)
		}
		key, _ := strings.CutPrefix(frames[name], decksURL+"/?"+decks.GrantParam+"=")
		sameAnswer(t, name+" POST /api/views after the delete", f.send("POST", "/api/views", map[string]any{"key": key}, ""),
			f.send("POST", "/api/views", map[string]any{"key": missingKey}, ""))
		r, _ := originGet(t, origin, frames[name], nil)
		sameAnswer(t, name+" frame after the delete", r, refused)
		if cookies, ok := opened[name]; ok {
			for _, target := range []string{frames[name], decksURL + "/assets/app.js", decksURL + "/"} {
				r, _ := originGet(t, origin, target, cookies)
				sameAnswer(t, name+" browser "+target+" after the delete", r, refused)
			}
		}
	}
}
