package appserver

import (
	"net/http"
	"strconv"
	"testing"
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
