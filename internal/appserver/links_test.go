package appserver

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
)

type createdLink struct {
	ID        int64  `json:"id"`
	Version   any    `json:"version"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
	URL       string `json:"url"`
}

// link makes a link to the deck id with the API token, with the body in.
func (f *apiFixture) link(token, id string, in any) createdLink {
	f.t.Helper()
	r := f.bearer("POST", "/api/decks/"+id+"/links", in, token)
	want(f.t, r, http.StatusCreated, "")
	var l createdLink
	if err := json.Unmarshal([]byte(r.body), &l); err != nil {
		f.t.Fatalf("body %s: %v", r.body, err)
	}
	return l
}

// linkToken is the raw token of a link's url.
func linkToken(t *testing.T, l createdLink) string {
	t.Helper()
	token, ok := strings.CutPrefix(l.URL, appURL+"/s/")
	if !ok || token == "" || strings.Contains(token, "/") {
		t.Fatalf("url = %q, want %s/s/<token>", l.URL, appURL)
	}
	return token
}

// The owner makes, lists and revokes the links of a deck, with a token or
// the session; anyone else gets the 404 of a missing deck.
func TestLinksAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	path := "/api/decks/" + d.ID + "/links"

	want(t, f.bearer("GET", path, nil, alice), http.StatusOK, `{"links":[]}`)

	before := time.Now().Truncate(time.Second)
	def := f.link(alice, d.ID, nil)
	created, err := time.Parse(time.RFC3339, def.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	expires, err := time.Parse(time.RFC3339, def.ExpiresAt)
	if err != nil {
		t.Fatal(err)
	}
	if created.Before(before) || expires.Sub(created) != decks.DefaultLinkTTL {
		t.Errorf("default link = %+v, want 7 days from now", def)
	}
	linkToken(t, def)
	hour := f.link(alice, d.ID, map[string]any{"expiresIn": 3600})
	if e, _ := time.Parse(time.RFC3339, hour.ExpiresAt); e.Sub(created) < time.Hour || e.Sub(created) > time.Hour+2*time.Second {
		t.Errorf("1 hour link = %+v", hour)
	}
	// With the session from the app, and an explicit null, is the default.
	r := f.send("POST", path, map[string]any{"expiresIn": nil}, aliceSession)
	want(t, r, http.StatusCreated, "")
	var viaSession createdLink
	if err := json.Unmarshal([]byte(r.body), &viaSession); err != nil {
		t.Fatal(err)
	}
	f.link(alice, d.ID, map[string]any{"expiresIn": 7776000})
	f.link(alice, d.ID, json.RawMessage("null"))

	// The list never has a token or url.
	list := f.bearer("GET", path, nil, alice)
	want(t, list, http.StatusOK, "")
	var got struct {
		Links []map[string]any `json:"links"`
	}
	if err := json.Unmarshal([]byte(list.body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Links) != 5 {
		t.Fatalf("links = %s, want 5", list.body)
	}
	for _, l := range got.Links {
		if len(l) != 4 || l["id"] == nil || l["version"] != 1.0 || l["createdAt"] == nil || l["expiresAt"] == nil {
			t.Errorf("listed link = %v, want only id, version 1, createdAt and expiresAt", l)
		}
	}
	for _, l := range []createdLink{def, hour, viaSession} {
		if strings.Contains(list.body, linkToken(t, l)) || strings.Contains(list.body, "/s/") {
			t.Errorf("list shows a token: %s", list.body)
		}
	}
	want(t, f.send("GET", path, nil, aliceSession), http.StatusOK, strings.TrimSpace(list.body))

	// Refusals of the owner.
	for _, in := range []any{
		map[string]any{"expiresIn": 3599}, map[string]any{"expiresIn": 7776001}, map[string]any{"expiresIn": 0},
		map[string]any{"expiresIn": -3600}, map[string]any{"expiresIn": 3600.5}, map[string]any{"expiresIn": 1e300},
	} {
		want(t, f.bearer("POST", path, in, alice), http.StatusBadRequest, errBody("invalid_expiry"))
	}
	for _, in := range []any{map[string]any{"expiresIn": "3600"}, json.RawMessage(`[]`), json.RawMessage(`"x"`)} {
		want(t, f.bearer("POST", path, in, alice), http.StatusBadRequest, errBody("invalid_request"))
	}
	want(t, f.raw("POST", path, []byte("nope"), map[string]string{"Authorization": "Bearer " + alice}, ""), http.StatusBadRequest, errBody("invalid_request"))
	// A cookie POST still needs a JSON body from the app.
	r = f.raw("POST", path, []byte(`{}`), map[string]string{"Origin": appURL, "Content-Type": "text/plain"}, aliceSession)
	want(t, r, http.StatusForbidden, errBody("forbidden"))

	// Bob, who may even see the deck, gets the 404 of a missing deck on
	// every link route, whatever the body; so does a missing deck.
	want(t, f.bearer("PUT", "/api/decks/"+d.ID+"/visibility", map[string]any{"level": "signed_in"}, alice), http.StatusOK, "")
	for _, id := range []string{d.ID, missingDeck} {
		p := "/api/decks/" + id + "/links"
		want(t, f.bearer("GET", p, nil, bob), http.StatusNotFound, errBody("not_found"))
		want(t, f.bearer("POST", p, nil, bob), http.StatusNotFound, errBody("not_found"))
		want(t, f.bearer("POST", p, map[string]any{"expiresIn": 1}, bob), http.StatusNotFound, errBody("not_found"))
		want(t, f.bearer("DELETE", p+"/"+itoa(def.ID), nil, bob), http.StatusNotFound, errBody("not_found"))
	}
	want(t, f.bearer("GET", "/api/decks/"+missingDeck+"/links", nil, alice), http.StatusNotFound, errBody("not_found"))

	// Revoke: 204 once, then the 404 of an unknown link.
	want(t, f.bearer("DELETE", path+"/"+itoa(def.ID), nil, alice), http.StatusNoContent, "")
	for _, p := range []string{path + "/" + itoa(def.ID), path + "/999", path + "/x", path + "/0"} {
		want(t, f.bearer("DELETE", p, nil, alice), http.StatusNotFound, errBody("not_found"))
	}
	// A link of another deck of the owner is unknown under this one.
	other := decodeDeck(t, f.publish(alice, deckForm(t, "other", "# Other")...))
	want(t, f.bearer("DELETE", "/api/decks/"+other.ID+"/links/"+itoa(hour.ID), nil, alice), http.StatusNotFound, errBody("not_found"))
	want(t, f.send("DELETE", path+"/"+itoa(viaSession.ID), nil, aliceSession), http.StatusNoContent, "")
	if r := f.bearer("GET", path, nil, alice); strings.Contains(r.body, `"id":`+itoa(def.ID)+`,`) || strings.Contains(r.body, `"id":`+itoa(viaSession.ID)+`,`) {
		t.Errorf("revoked links still listed: %s", r.body)
	}

	// Signed out, the link routes are the one 401.
	want(t, f.sendWith("GET", path, nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.send("POST", path, nil, ""), http.StatusUnauthorized, errBody("unauthenticated"))
	want(t, f.send("DELETE", path+"/"+itoa(hour.ID), nil, ""), http.StatusUnauthorized, errBody("unauthenticated"))
}

// A link opens its deck through /api/shared/<token>, signed in or not, the
// same way, until it is revoked: the next request is the 404.
func TestSharedLinkLifecycle(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, tagged(t, "plans", "# Plans", "q3", "sales")...))
	l := f.link(alice, d.ID, nil)
	token := linkToken(t, l)
	owner := mustUser(t, f, "alice")

	open := f.sendWith("GET", "/api/shared/"+token, nil, "", nil)
	want(t, open, http.StatusOK, "")
	var got map[string]any
	if err := json.Unmarshal([]byte(open.body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 || got["title"] != "Plans" || got["updatedAt"] != d.UpdatedAt || got["expiresAt"] != l.ExpiresAt {
		t.Errorf("shared = %s", open.body)
	}
	if tags, _ := json.Marshal(got["tags"]); string(tags) != `["q3","sales"]` {
		t.Errorf("tags = %s", tags)
	}
	for _, s := range []string{d.ID, `"plans"`, "/decks/", token, "owner", "visibility"} {
		if strings.Contains(open.body, s) {
			t.Errorf("shared reply has %q: %s", s, open.body)
		}
	}
	if open.header.Get("Cache-Control") != "no-store" || len(open.header.Values("Set-Cookie")) != 0 {
		t.Errorf("shared headers = %v", open.header)
	}
	frame, _ := got["frameUrl"].(string)
	key, ok := strings.CutPrefix(frame, decksURL+"/?"+decks.GrantParam+"=")
	if got["viewKey"] != key {
		t.Errorf("viewKey = %v, want the frame's grant %q", got["viewKey"], key)
	}
	g, live := f.grants.Parse(key)
	if !ok || !live || g.DeckID != d.ID || g.Version != 1 || g.OwnerID != owner.ID || g.UserID != 0 || g.LinkID != l.ID {
		t.Fatalf("frameUrl %q: grant %+v %v", frame, g, live)
	}
	if _, _, err := f.decks.ForGrant(t.Context(), g); err != nil {
		t.Errorf("decks origin refuses the link's grant: %v", err)
	}

	// Signed in (anyone, owner or not), with a session, a token or a bad
	// one, the answer is the same.
	for _, r := range []reply{
		f.sendWith("GET", "/api/shared/"+token, nil, aliceSession, nil),
		f.bearer("GET", "/api/shared/"+token, nil, bob),
		f.bearer("GET", "/api/shared/"+token, nil, "not-a-token"),
		f.sendWith("GET", "/api/shared/"+token, nil, "not-a-session", nil),
	} {
		want(t, r, http.StatusOK, "")
		var again map[string]any
		json.Unmarshal([]byte(r.body), &again)
		for _, k := range []string{"frameUrl", "viewKey"} {
			delete(again, k)
			delete(got, k)
		}
		if a, b := mustJSON(t, again), mustJSON(t, got); a != b {
			t.Errorf("signed-in shared = %s, want %s", a, b)
		}
	}
	// The link opens only its deck: not the deck's routes.
	want(t, f.sendWith("GET", "/api/decks/"+d.ID, nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))

	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/"+itoa(l.ID), nil, alice), http.StatusNoContent, "")
	gone := f.sendWith("GET", "/api/shared/"+token, nil, "", nil)
	want(t, gone, http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("GET", "/api/shared/"+token, nil, alice), http.StatusNotFound, errBody("not_found"))
	if _, _, err := f.decks.ForGrant(t.Context(), g); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("decks origin after revoke: %v, want not found", err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tagged is a deck form whose slides.md headmatter has the tags.
func tagged(t *testing.T, name, body string, tags ...string) []part {
	t.Helper()
	return deckForm(t, name, "---\ntags: ["+strings.Join(tags, ", ")+"]\n---\n\n"+body)
}

// Unknown, expired, revoked and malformed tokens get the same bytes.
func TestSharedFailuresLookAlike(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, _ := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	owner := mustUser(t, f, "alice")

	// A link made two hours ago for an hour has expired.
	past := decks.New(f.store, decks.NewStorage(f.dir), func() time.Time { return time.Now().Add(-2 * time.Hour) }, slog.New(slog.DiscardHandler))
	_, expired, err := past.CreateLink(t.Context(), owner, d.ID, time.Hour, decks.LinkPin{})
	if err != nil {
		t.Fatal(err)
	}
	revoked := f.link(alice, d.ID, nil)
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/"+itoa(revoked.ID), nil, alice), http.StatusNoContent, "")
	live := linkToken(t, f.link(alice, d.ID, nil))
	want(t, f.sendWith("GET", "/api/shared/"+live, nil, "", nil), http.StatusOK, "")
	// An expired link not yet swept can still be revoked, once.
	unswept, _, err := past.CreateLink(t.Context(), owner, d.ID, time.Hour, decks.LinkPin{})
	if err != nil {
		t.Fatal(err)
	}
	want(t, f.sendWith("GET", "/api/shared/"+expired, nil, "", nil), http.StatusNotFound, errBody("not_found"))
	if got := f.bearer("GET", "/api/decks/"+d.ID+"/links", nil, alice); strings.Contains(got.body, `"id":`+itoa(unswept.ID)+`,`) {
		t.Errorf("expired link listed: %s", got.body)
	}
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/"+itoa(unswept.ID), nil, alice), http.StatusNoContent, "")
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/"+itoa(unswept.ID), nil, alice), http.StatusNotFound, errBody("not_found"))
	// The private deck itself, and private it stays: the link is the key.
	priv := decodeDeck(t, f.publish(alice, deckForm(t, "other", "# Other")...))

	unknown := f.sendWith("GET", "/api/shared/"+strings.Repeat("A", len(live)), nil, "", nil)
	want(t, unknown, http.StatusNotFound, errBody("not_found"))
	for name, p := range map[string]string{
		"expired": expired, "revoked": linkToken(t, revoked), "short": "x", "deck id": priv.ID,
		"empty": "", "slash": live + "/", "nested": live + "/x", "percent": "%2F" + live,
		"case": strings.ToUpper(live), "space": "a%20b",
	} {
		r := f.sendWith("GET", "/api/shared/"+p, nil, "", nil)
		if r.status != unknown.status || r.body != unknown.body || r.header.Get("Content-Type") != unknown.header.Get("Content-Type") ||
			len(r.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s token = %d %q, want the bytes of an unknown one", name, r.status, r.body)
		}
	}
}

// The page gate serves /s/<anything> to everyone without looking at the
// token; a file name under /s stays behind the gate.
func TestPageGateSharedLink(t *testing.T) {
	const index = `<!doctype html><html lang="en"><title>slidev-spot</title></html>`
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	live := linkToken(t, f.link(alice, d.ID, nil))
	for _, p := range []string{"/s/" + live, "/s/unknown", "/S/" + live, "/s/" + live + "/"} {
		for _, session := range []string{"", "not-a-session", aliceSession} {
			for _, m := range []string{"GET", "HEAD"} {
				r := f.sendWith(m, p, nil, session, nil)
				if r.status != http.StatusOK || r.header.Get("Location") != "" || (m == "GET" && r.body != index) {
					t.Errorf("%s %s (%q) = %d %q %q, want the index", m, p, session, r.status, r.header.Get("Location"), r.body)
				}
			}
		}
	}
	for _, p := range []string{"/s", "/s/", "/s/a.js", "/s/" + live + "/x", "/s/.x"} {
		if r := f.sendWith("GET", p, nil, "", nil); r.status != http.StatusFound {
			t.Errorf("GET %s signed out = %d, want the sign-in redirect", p, r.status)
		}
	}
}

func TestLogPath(t *testing.T) {
	for in, want := range map[string]string{
		"/s/abc":                 "/s/{token}",
		"/S/abc":                 "/s/{token}",
		"/s/abc/def":             "/s/{token}",
		"//s/abc":                "/s/{token}",
		"/x/../s/abc":            "/s/{token}",
		"/api/shared/abc":        "/api/shared/{token}",
		"/API/Shared/abc":        "/api/shared/{token}",
		"/api/decks/../shared/a": "/api/shared/{token}",
		"/s/":                    "/s/",
		"/s":                     "/s",
		"/api/shared/":           "/api/shared/",
		"/sx/abc":                "/sx/abc",
		"/decks/abc":             "/decks/abc",
		"/api/decks/abc/links":   "/api/decks/abc/links",
	} {
		if got := logPath(in); got != want {
			t.Errorf("logPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// No share token reaches the log: not from the request lines, and not
// from the lines of failed requests.
func TestLogHasNoLinkToken(t *testing.T) {
	var buf syncBuffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f := newAPIFixture(t, appURL, log)
	alice, _, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Plans")...))
	l := f.link(alice, d.ID, nil)
	token := linkToken(t, l)

	want(t, f.sendWith("GET", "/api/shared/"+token, nil, "", nil), http.StatusOK, "")
	want(t, f.sendWith("GET", "/s/"+token, nil, "", nil), http.StatusOK, "")
	f.sendWith("GET", "/S/"+token, nil, "", nil)
	f.sendWith("GET", "/x/../s/"+token, nil, "", nil)
	f.sendWith("GET", "/api/Shared/"+token, nil, "", nil)
	want(t, f.bearer("DELETE", "/api/decks/"+d.ID+"/links/"+itoa(l.ID), nil, alice), http.StatusNoContent, "")
	want(t, f.sendWith("GET", "/api/shared/"+token, nil, "", nil), http.StatusNotFound, "")
	// With the store closed, the requests fail and log their paths.
	f.store.Close()
	want(t, f.sendWith("GET", "/api/shared/"+token, nil, "", nil), http.StatusInternalServerError, "")
	want(t, f.sendWith("GET", "/s/"+token, nil, aliceSession, nil), http.StatusInternalServerError, "")

	out := buf.String()
	for _, w := range []string{"path=/api/shared/{token}", "path=/s/{token}", "api request failed", "page request failed", "status=404"} {
		if !strings.Contains(out, w) {
			t.Fatalf("log has no %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, token) || strings.Contains(out, decks.HashLinkToken(token)) {
		t.Errorf("log contains the link token:\n%s", out)
	}
}

// A link pinned to a version keeps showing it after the deck is published
// again, through the API and with the grant it gives; a link that follows
// the latest shows the new version.
func TestSharedLinkVersions(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, _ := f.usersWithTokens()
	v1 := decodeDeck(t, f.publish(alice, tagged(t, "plans", "# Plans one", "q3")...))
	path := "/api/decks/" + v1.ID + "/links"

	pinned := f.link(alice, v1.ID, nil)
	byNumber := f.link(alice, v1.ID, map[string]any{"version": 1, "expiresIn": 3600})
	latest := f.link(alice, v1.ID, map[string]any{"version": "latest"})
	explicitNull := f.link(alice, v1.ID, map[string]any{"version": nil})
	for name, got := range map[string]any{"default": pinned.Version, "1": byNumber.Version, "latest": latest.Version, "null": explicitNull.Version} {
		w := any(1.0)
		if name == "latest" {
			w = "latest"
		}
		if got != w {
			t.Errorf("created link (version %s) has version %v, want %v", name, got, w)
		}
	}
	// A version the deck does not have, for the owner; any other value is
	// a bad request for anyone; someone else gets the 404 of a missing deck.
	for _, v := range []any{2, 0, -1, 1.5, 1e300} {
		want(t, f.bearer("POST", path, map[string]any{"version": v}, alice), http.StatusBadRequest, errBody("invalid_version"))
		want(t, f.bearer("POST", path, map[string]any{"version": v}, bob), http.StatusNotFound, errBody("not_found"))
	}
	for _, v := range []any{"1", "Latest", "", true, map[string]any{}, []any{1}} {
		want(t, f.bearer("POST", path, map[string]any{"version": v}, alice), http.StatusBadRequest, errBody("invalid_request"))
		want(t, f.bearer("POST", path, map[string]any{"version": v}, bob), http.StatusBadRequest, errBody("invalid_request"))
	}

	v2 := decodeDeck(t, f.publish(alice, tagged(t, "plans", "# Plans two", "q4")...))
	if v2.ID != v1.ID || v2.Version != 2 {
		t.Fatalf("republished = %+v", v2)
	}
	byTwo := f.link(alice, v1.ID, map[string]any{"version": 2})
	if byTwo.Version != 2.0 {
		t.Errorf("link to v2 has version %v", byTwo.Version)
	}
	owner := mustUser(t, f, "alice")
	for _, tt := range []struct {
		name    string
		link    createdLink
		version int64
		title   string
		tags    string
		updated string
	}{
		{"pinned by default", pinned, 1, "Plans one", `["q3"]`, v1.UpdatedAt},
		{"pinned to 1", byNumber, 1, "Plans one", `["q3"]`, v1.UpdatedAt},
		{"latest", latest, 2, "Plans two", `["q4"]`, v2.UpdatedAt},
		{"pinned to 2", byTwo, 2, "Plans two", `["q4"]`, v2.UpdatedAt},
	} {
		r := f.sendWith("GET", "/api/shared/"+linkToken(t, tt.link), nil, "", nil)
		want(t, r, http.StatusOK, "")
		var got map[string]any
		if err := json.Unmarshal([]byte(r.body), &got); err != nil {
			t.Fatal(err)
		}
		if got["title"] != tt.title || mustJSON(t, got["tags"]) != tt.tags || got["updatedAt"] != tt.updated {
			t.Errorf("%s: shared = %s, want %q %s %s", tt.name, r.body, tt.title, tt.tags, tt.updated)
		}
		frame, _ := got["frameUrl"].(string)
		key, _ := strings.CutPrefix(frame, decksURL+"/?"+decks.GrantParam+"=")
		g, live := f.grants.Parse(key)
		if !live || g.DeckID != v1.ID || g.Version != tt.version || g.OwnerID != owner.ID || g.LinkID != tt.link.ID || g.UserID != 0 {
			t.Fatalf("%s: grant %+v %v, want version %d of link %d", tt.name, g, live, tt.version, tt.link.ID)
		}
		if _, v, err := f.decks.ForGrant(t.Context(), g); err != nil || int64(v.Number) != tt.version {
			t.Errorf("%s: decks origin gives %+v, %v; want version %d", tt.name, v, err, tt.version)
		}
	}

	// The owner's list says which version each link shows.
	list := f.bearer("GET", path, nil, alice)
	want(t, list, http.StatusOK, "")
	var listed struct {
		Links []createdLink `json:"links"`
	}
	if err := json.Unmarshal([]byte(list.body), &listed); err != nil {
		t.Fatal(err)
	}
	got := map[int64]any{}
	for _, l := range listed.Links {
		got[l.ID] = l.Version
	}
	if got[pinned.ID] != 1.0 || got[latest.ID] != "latest" || got[byTwo.ID] != 2.0 || len(got) != 5 {
		t.Errorf("listed versions = %v (%s)", got, list.body)
	}
}
