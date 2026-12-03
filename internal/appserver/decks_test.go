package appserver

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// tgz builds a gzip-compressed tar of the files, path -> body, in the
// given order of names.
func tgz(t *testing.T, files ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for i := 0; i+1 < len(files); i += 2 {
		name, body := files[i], files[i+1]
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	return buf.Bytes()
}

// part is one multipart field; a file when filename is set.
type part struct {
	name, filename string
	body           []byte
}

func field(name, value string) part { return part{name: name, body: []byte(value)} }
func file(name, filename string, body []byte) part {
	return part{name: name, filename: filename, body: body}
}

// form encodes the parts as multipart/form-data.
func form(t *testing.T, parts ...part) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		var w io.Writer
		var err error
		if p.filename != "" {
			w, err = mw.CreateFormFile(p.name, p.filename)
		} else {
			w, err = mw.CreateFormField(p.name)
		}
		if err != nil {
			t.Fatal(err)
		}
		w.Write(p.body)
	}
	mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

// raw sends body as it is, with the headers and, when session is set, the
// session cookie.
func (f *apiFixture) raw(method, path string, body []byte, headers map[string]string, session string) reply {
	f.t.Helper()
	req := httptest.NewRequest(method, f.base+path, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: f.cookie, Value: session})
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return reply{rec.Code, rec.Result().Header, rec.Body.String()}
}

// publish posts the parts as the CLI does: with the API token and no
// Origin, Referer or cookie.
func (f *apiFixture) publish(token string, parts ...part) reply {
	f.t.Helper()
	body, ct := form(f.t, parts...)
	return f.raw("POST", "/api/decks", body, map[string]string{"Authorization": "Bearer " + token, "Content-Type": ct}, "")
}

// deckForm is a complete publish of the name.
func deckForm(t *testing.T, name, slides string) []part {
	return []part{
		field("name", name),
		file("slides", "slides.md", []byte(slides)),
		file("dist", "dist.tgz", tgz(t, "index.html", "<p>"+name, "assets/app.js", "console.log(1)")),
	}
}

type deckReply struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Title      string          `json:"title"`
	Tags       []string        `json:"tags"`
	Version    int             `json:"version"`
	Latest     int             `json:"latestVersion"`
	URL        string          `json:"url"`
	FrameURL   string          `json:"frameUrl"`
	UpdatedAt  string          `json:"updatedAt"`
	Snippet    string          `json:"snippet"`
	Owner      bool            `json:"owner"`
	Visibility *visibilityJSON `json:"visibility"`
}

func decodeDeck(t *testing.T, r reply) deckReply {
	t.Helper()
	var d deckReply
	if err := json.Unmarshal([]byte(r.body), &d); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return d
}

// usersWithTokens makes alice and bob, and API tokens for them.
func (f *apiFixture) usersWithTokens() (alice, bob string, aliceSession string) {
	f.t.Helper()
	admin := f.signIn(adminName, adminPassword)
	f.createUser(admin, "alice", "alice-password", "user")
	f.createUser(admin, "bob", "bob-password", "user")
	aliceSession = f.signIn("alice", "alice-password")
	return f.createToken(aliceSession, "cli").Token, f.createToken(f.signIn("bob", "bob-password"), "cli").Token, aliceSession
}

// noStage fails the test when an upload's staging directory is left.
func (f *apiFixture) noStage() {
	f.t.Helper()
	if stages, _ := os.ReadDir(filepath.Join(f.dir, "decks", ".staging")); len(stages) != 0 {
		f.t.Errorf("staging holds %v", stages)
	}
}

func TestPublishWithToken(t *testing.T) {
	f := newAPIFixture(t, appURL+"/", nil)
	f.base = appURL
	alice, _, _ := f.usersWithTokens()

	r := f.publish(alice, deckForm(t, " sales-pitch ", "---\ntitle: Sales pitch\n---\n# One")...)
	want(t, r, http.StatusCreated, "")
	first := decodeDeck(t, r)
	if len(first.ID) != 16 || first.Name != "sales-pitch" || first.Title != "Sales pitch" ||
		first.URL != appURL+"/decks/"+first.ID || first.UpdatedAt == "" || first.Version != 1 {
		t.Fatalf("POST /api/decks = %s", r.body)
	}

	// Parts in another order; the same name adds version 2 with new files.
	r = f.publish(alice,
		file("dist", "dist.tgz", tgz(t, "index.html", "<p>v2")),
		file("slides", "slides.md", []byte("# Sales pitch v2")),
		field("other", "ignored"),
		field("name", "sales-pitch"),
	)
	want(t, r, http.StatusOK, "")
	second := decodeDeck(t, r)
	if second.ID != first.ID || second.Title != "Sales pitch v2" || second.Version != 2 {
		t.Fatalf("republish = %s, want version 2 of the same id %s", r.body, first.ID)
	}
	d, err := f.decks.Get(t.Context(), decks.Viewer{UserID: mustUser(t, f, "alice").ID}, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	dir := decks.NewStorage(f.dir).ContentDir(d.ID, d.ContentID)
	if b, _ := os.ReadFile(filepath.Join(dir, "dist", "index.html")); string(b) != "<p>v2" {
		t.Errorf("index.html = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist", "assets")); !os.IsNotExist(err) {
		t.Errorf("version 1's files were carried over: %v", err)
	}
	v1, err := f.decks.Version(t.Context(), decks.Viewer{UserID: mustUser(t, f, "alice").ID}, first.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(decks.NewStorage(f.dir).ContentDir(d.ID, v1.ContentID), "dist", "assets", "app.js")); string(b) != "console.log(1)" {
		t.Errorf("version 1's app.js = %q", b)
	}
	f.noStage()

	// The fixture's clock moves on with each publish: team-theme comes first.
	want(t, f.publish(alice, deckForm(t, "team-theme", "# Team")...), http.StatusCreated, "")
	r = f.bearer("GET", "/api/decks", nil, alice)
	want(t, r, http.StatusOK, "")
	var list struct{ Decks []deckReply }
	if err := json.Unmarshal([]byte(r.body), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Decks) != 2 || list.Decks[0].Name != "team-theme" || list.Decks[1].ID != first.ID || list.Decks[1].URL != first.URL {
		t.Errorf("GET /api/decks = %s, want team-theme then sales-pitch", r.body)
	}
	r = f.bearer("GET", "/api/decks/"+first.ID, nil, alice)
	want(t, r, http.StatusOK, "")
	got := decodeDeck(t, r)
	if got.FrameURL == "" {
		t.Errorf("GET /api/decks/%s has no frameUrl: %s", first.ID, r.body)
	}
	got.FrameURL = ""
	if !reflect.DeepEqual(got, second) {
		t.Errorf("GET /api/decks/%s = %+v, want %+v", first.ID, got, second)
	}
}

// The deck's own GET gives a frame URL on the decks origin with a fresh
// grant of the deck and its owner for the caller; the list and the publish
// give none.
func TestFrameURL(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	r := f.publish(alice, deckForm(t, "talk", "# Talk")...)
	if strings.Contains(r.body, "frameUrl") {
		t.Errorf("POST /api/decks = %s, want no frameUrl", r.body)
	}
	d := decodeDeck(t, r)
	if r := f.bearer("GET", "/api/decks", nil, alice); strings.Contains(r.body, "frameUrl") {
		t.Errorf("GET /api/decks = %s, want no frameUrl", r.body)
	}
	owner := mustUser(t, f, "alice")
	seen := map[string]bool{}
	for _, r := range []reply{
		f.bearer("GET", "/api/decks/"+d.ID, nil, alice),
		f.bearer("GET", "/api/decks/"+d.ID, nil, alice),
		f.send("GET", "/api/decks/"+d.ID, nil, aliceSession),
	} {
		want(t, r, http.StatusOK, "")
		frame := decodeDeck(t, r).FrameURL
		key, ok := strings.CutPrefix(frame, decksURL+"/?"+decks.GrantParam+"=")
		if !ok {
			t.Fatalf("frameUrl = %q, want %s/?%s=<grant>", frame, decksURL, decks.GrantParam)
		}
		g, ok := f.grants.Parse(key)
		if !ok || g.DeckID != d.ID || g.Version != 1 || g.OwnerID != owner.ID || g.UserID != owner.ID || g.LinkID != 0 || !f.grants.Live(g) {
			t.Errorf("grant of %q = %+v, %v; want a live grant of the deck's version 1 for alice", frame, g, ok)
		}
		if seen[key] {
			t.Errorf("the grant %q was issued twice", key)
		}
		seen[key] = true
	}
	// Published again, the deck's grant names its latest version.
	want(t, f.publish(alice, deckForm(t, "talk", "# Talk again")...), http.StatusOK, "")
	frame := decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice)).FrameURL
	key, _ := strings.CutPrefix(frame, decksURL+"/?"+decks.GrantParam+"=")
	if g, ok := f.grants.Parse(key); !ok || g.DeckID != d.ID || g.Version != 2 {
		t.Errorf("grant after a second publish = %+v, %v; want version 2", g, ok)
	}
	// Another user gets no grant, only the 404.
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, bob), http.StatusNotFound, errBody("not_found"))
}

func TestPublishWithCookie(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	_, _, session := f.usersWithTokens()
	body, ct := form(t, deckForm(t, "a", "# A")...)
	for _, tt := range []struct {
		name    string
		headers map[string]string
	}{
		{"another site", map[string]string{"Origin": "https://evil.example"}},
		{"the decks origin", map[string]string{"Origin": "http://127.0.0.1:3001"}},
		{"Referer from the deck", map[string]string{"Referer": "http://127.0.0.1:3001/deck/"}},
		{"opaque origin", map[string]string{"Origin": "null"}},
		{"no Origin or Referer", map[string]string{}},
		{"browser without Origin or Referer", map[string]string{"Sec-Fetch-Site": "same-origin"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.headers["Content-Type"] = ct
			r := f.raw("POST", "/api/decks", body, tt.headers, session)
			want(t, r, http.StatusForbidden, "")
		})
	}
	if list, _ := f.decks.List(t.Context(), decks.Viewer{UserID: mustUser(t, f, "alice").ID}); len(list) != 0 {
		t.Fatalf("decks = %v, want none", list)
	}
	// Multipart elsewhere is still refused.
	want(t, f.raw("POST", "/api/tokens", body, map[string]string{"Origin": appURL, "Content-Type": ct}, session), http.StatusForbidden, errBody("forbidden"))

	want(t, f.raw("POST", "/api/decks", body, map[string]string{"Origin": appURL, "Content-Type": ct}, session), http.StatusCreated, "")
	want(t, f.raw("POST", "/api/decks", body, map[string]string{"Referer": appURL + "/settings", "Content-Type": ct}, session), http.StatusOK, "")
}

func TestDecksAreTheOwners(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, _ := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "secret", "# Secret plans")...))

	missing := f.bearer("GET", "/api/decks/0123456789abcdef", nil, bob)
	want(t, missing, http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, bob), http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("GET", "/api/decks", nil, bob), http.StatusOK, `{"decks":[]}`)
	// Bob's deck of the same name is his own.
	other := decodeDeck(t, f.publish(bob, deckForm(t, "secret", "# Bob")...))
	if other.ID == d.ID {
		t.Fatal("bob's publish replaced alice's deck")
	}
	if got := decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice)); got.Title != "Secret plans" {
		t.Errorf("alice's deck = %+v", got)
	}

	body, ct := form(t, deckForm(t, "x", "# X")...)
	for _, r := range []reply{
		f.sendWith("GET", "/api/decks", nil, "", nil),
		f.sendWith("GET", "/api/decks/"+d.ID, nil, "", nil),
		f.raw("POST", "/api/decks", body, map[string]string{"Content-Type": ct, "Origin": appURL}, ""),
	} {
		want(t, r, http.StatusUnauthorized, errBody("unauthenticated"))
	}
	// Without a token a multipart publish must come from the app.
	want(t, f.raw("POST", "/api/decks", body, map[string]string{"Content-Type": ct}, ""), http.StatusForbidden, errBody("forbidden"))
	wantInvalidToken(t, f.publish("ssp_not-a-token", deckForm(t, "x", "# X")...))
	wantInvalidToken(t, f.bearer("GET", "/api/decks", nil, "ssp_not-a-token"))
}

// searchPath is GET /api/decks with the query parameters, name, value, ...
func searchPath(params ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		v.Add(params[i], params[i+1])
	}
	return "/api/decks?" + v.Encode()
}

func decodeDecks(t *testing.T, r reply) []deckReply {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("status = %d (body %s)", r.status, r.body)
	}
	var out struct {
		Decks []deckReply `json:"decks"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return out.Decks
}

func deckIDs(list []deckReply) []string {
	ids := make([]string, len(list))
	for i, d := range list {
		ids[i] = d.ID
	}
	return ids
}

const (
	caseStudySlides  = "---\ntitle: Acme quarterly review\ntags: [sales]\n---\n\n# Intro\n\nCustomer story: 導入事例 at Acme.\n\n---\n\n# Speed\n\nWe cache the decks.\n"
	cacheNotesSlides = "---\ntags:\n  - eng\n---\n# Cache notes\n\nHow the cache is warmed.\n"
)

func TestSearchDecks(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, _ := f.usersWithTokens()
	notes := decodeDeck(t, f.publish(alice, deckForm(t, "notes", cacheNotesSlides)...))
	study := decodeDeck(t, f.publish(alice, deckForm(t, "study", caseStudySlides)...))
	if !slices.Equal(study.Tags, []string{"sales"}) || !slices.Equal(notes.Tags, []string{"eng"}) {
		t.Fatalf("publish tags = %q, %q", study.Tags, notes.Tags)
	}

	t.Run("list without a query", func(t *testing.T) {
		r := f.bearer("GET", "/api/decks", nil, alice)
		got := decodeDecks(t, r)
		if ids := deckIDs(got); !slices.Equal(ids, []string{study.ID, notes.ID}) {
			t.Fatalf("list = %v", ids)
		}
		if !slices.Equal(got[0].Tags, []string{"sales"}) || strings.Contains(r.body, `"snippet"`) {
			t.Errorf("list body %s", r.body)
		}
	})
	t.Run("deck has tags", func(t *testing.T) {
		got := decodeDeck(t, f.bearer("GET", "/api/decks/"+study.ID, nil, alice))
		if !slices.Equal(got.Tags, []string{"sales"}) {
			t.Errorf("tags = %q", got.Tags)
		}
	})
	t.Run("a deck without tags has an empty array", func(t *testing.T) {
		r := f.publish(alice, deckForm(t, "plain", "# Plain")...)
		if !strings.Contains(r.body, `"tags":[]`) {
			t.Errorf("publish body %s", r.body)
		}
		r = f.bearer("GET", searchPath("q", "plain"), nil, alice)
		if !strings.Contains(r.body, `"tags":[]`) {
			t.Errorf("search body %s", r.body)
		}
	})

	for _, tt := range []struct {
		name    string
		path    string
		want    []string
		snippet []string // a part of each result's snippet, "" for none
	}{
		{"word in the body", searchPath("q", "導入"), []string{study.ID}, []string{"Customer story: 導入事例 at Acme."}},
		{"title matches first", searchPath("q", "cache"), []string{notes.ID, study.ID}, []string{"Cache notes", "We cache the decks."}},
		{"case ignored", searchPath("q", "CACHE"), []string{notes.ID, study.ID}, []string{"Cache notes", "We cache the decks."}},
		{"every word must occur", searchPath("q", "cache 導入"), []string{study.ID}, []string{"導入事例"}},
		{"words over title and body", searchPath("q", "acme  quarterly\tspeed"), []string{study.ID}, []string{"Acme"}},
		{"tag", searchPath("tag", "sales"), []string{study.ID}, []string{""}},
		{"tag case ignored", searchPath("tag", " SALES "), []string{study.ID}, []string{""}},
		{"query and tag", searchPath("q", "cache", "tag", "eng"), []string{notes.ID}, []string{"Cache notes"}},
		{"query and another tag", searchPath("q", "導入", "tag", "eng"), []string{}, nil},
		{"nothing found", searchPath("q", "zzz-nothing"), []string{}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := f.bearer("GET", tt.path, nil, alice)
			got := decodeDecks(t, r)
			if ids := deckIDs(got); !slices.Equal(ids, tt.want) {
				t.Fatalf("%s = %v, want %v (body %s)", tt.path, ids, tt.want, r.body)
			}
			for i, d := range got {
				if tt.snippet[i] == "" {
					if strings.Contains(r.body, `"snippet"`) {
						t.Errorf("body has a snippet: %s", r.body)
					}
				} else if !strings.Contains(d.Snippet, tt.snippet[i]) {
					t.Errorf("snippet %d = %q, want it to hold %q", i, d.Snippet, tt.snippet[i])
				}
			}
			if len(got) == 0 {
				want(t, r, http.StatusOK, `{"decks":[]}`)
			}
		})
	}

	t.Run("bad query", func(t *testing.T) {
		long := strings.Repeat("a", maxQueryBytes)
		decodeDecks(t, f.bearer("GET", searchPath("q", long), nil, alice))
		want(t, f.bearer("GET", searchPath("q", long+"a"), nil, alice), http.StatusBadRequest, errBody("invalid_request"))
		want(t, f.bearer("GET", "/api/decks?q=%FF", nil, alice), http.StatusBadRequest, errBody("invalid_request"))
		want(t, f.bearer("GET", "/api/decks?q=ok%E5%B0", nil, alice), http.StatusBadRequest, errBody("invalid_request"))
	})
}

// TestSearchShowsNothingOfOthers: a search that matches only decks bob may
// not see answers exactly as one that matches nothing.
func TestSearchShowsNothingOfOthers(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	study := decodeDeck(t, f.publish(alice, deckForm(t, "study", caseStudySlides)...))
	own := decodeDeck(t, f.publish(bob, deckForm(t, "own", "# Bob's own deck")...))
	bobSession := f.signIn("bob", "bob-password")

	empty := f.bearer("GET", searchPath("q", "zzz-nothing"), nil, bob)
	want(t, empty, http.StatusOK, `{"decks":[]}`)
	for _, tt := range []struct {
		path       string
		aliceFinds bool
	}{
		{searchPath("q", "導入"), true},
		{searchPath("tag", "sales"), true},
		{searchPath("q", study.Title), true},
		{searchPath("q", "acme", "tag", "sales"), true},
		// The id and the name are not searched; nothing of them leaks either.
		{searchPath("q", study.ID), false},
		{searchPath("q", "study"), false},
	} {
		for _, r := range []reply{
			f.bearer("GET", tt.path, nil, bob),
			f.sendWith("GET", tt.path, nil, bobSession, nil),
		} {
			if r.status != empty.status || r.body != empty.body {
				t.Errorf("%s = %d %s, want %d %s", tt.path, r.status, r.body, empty.status, empty.body)
			}
			if strings.Contains(r.body, study.Title) || strings.Contains(r.body, study.ID) {
				t.Errorf("%s shows alice's deck: %s", tt.path, r.body)
			}
		}
		if tt.aliceFinds {
			// Alice finds her deck with the same query.
			got := decodeDecks(t, f.sendWith("GET", tt.path, nil, aliceSession, nil))
			if ids := deckIDs(got); !slices.Equal(ids, []string{study.ID}) {
				t.Errorf("alice's %s = %v", tt.path, ids)
			}
		}
	}
	// Bob's own deck is found by his search.
	if ids := deckIDs(decodeDecks(t, f.bearer("GET", searchPath("q", "own"), nil, bob))); !slices.Equal(ids, []string{own.ID}) {
		t.Errorf("bob's search for his deck = %v", ids)
	}
}

func TestPublishRefuses(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, _ := f.usersWithTokens()
	slides := file("slides", "slides.md", []byte("# A"))
	dist := file("dist", "dist.tgz", tgz(t, "index.html", "<p>"))
	name := field("name", "a")
	for _, tt := range []struct {
		name   string
		parts  []part
		status int
		code   string
	}{
		{"no name", []part{slides, dist}, 400, "invalid_request"},
		{"two names", []part{name, slides, dist, field("name", "b")}, 400, "invalid_request"},
		{"two dists", []part{name, dist, slides, dist}, 400, "invalid_request"},
		{"bad name", []part{field("name", " \t"), slides, dist}, 400, "invalid_name"},
		{"long name", []part{field("name", strings.Repeat("x", 2000)), slides, dist}, 400, "invalid_name"},
		{"no slides", []part{name, dist}, 400, "missing_slides"},
		{"no dist", []part{name, slides}, 400, "missing_index"},
		{"no index.html", []part{name, slides, file("dist", "d.tgz", tgz(t, "other.html", "<p>"))}, 400, "missing_index"},
		{"not gzip", []part{name, slides, file("dist", "d.tgz", []byte("PK\x03\x04 a zip"))}, 400, "invalid_archive"},
		{"unsafe path", []part{name, slides, file("dist", "d.tgz", tgz(t, "index.html", "<p>", "../evil", "x"))}, 400, "invalid_archive"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want(t, f.publish(alice, tt.parts...), tt.status, errBody(tt.code))
			f.noStage()
		})
	}

	auth := map[string]string{"Authorization": "Bearer " + alice}
	t.Run("not multipart", func(t *testing.T) {
		want(t, f.bearer("POST", "/api/decks", map[string]string{"name": "a"}, alice), 400, errBody("invalid_request"))
		auth["Content-Type"] = "multipart/form-data"
		want(t, f.raw("POST", "/api/decks", []byte("x"), auth, ""), 400, errBody("invalid_request"))
	})
	body, ct := form(t, name, slides, dist)
	auth["Content-Type"] = ct
	t.Run("cut off", func(t *testing.T) {
		for _, n := range []int{len(body) - 10, len(body) / 2, 100} {
			want(t, f.raw("POST", "/api/decks", body[:n], auth, ""), 400, errBody("invalid_request"))
			f.noStage()
		}
	})
	t.Run("too large", func(t *testing.T) {
		old := maxPublishBytes
		// Cut inside the closing boundary; the reader stops right after it.
		maxPublishBytes = int64(len(body) - 10)
		t.Cleanup(func() { maxPublishBytes = old })
		big := tgz(t, "index.html", strings.Repeat("x", 1000))
		for _, parts := range [][]part{
			{name, slides, dist},
			{name, slides, file("dist", "d.tgz", big)},
			{file("slides", "slides.md", bytes.Repeat([]byte("x"), len(body))), name, dist},
		} {
			want(t, f.publish(alice, parts...), http.StatusRequestEntityTooLarge, errBody("too_large"))
			f.noStage()
		}
		maxPublishBytes = int64(len(body))
		want(t, f.raw("POST", "/api/decks", body, auth, ""), http.StatusCreated, "")
	})
	if list, _ := f.decks.List(t.Context(), decks.Viewer{UserID: mustUser(t, f, "alice").ID}); len(list) != 1 {
		t.Errorf("decks = %v, want only the one at the limit", list)
	}
}

func mustUser(t *testing.T, f *apiFixture, username string) identity.User {
	t.Helper()
	u, err := f.store.GetUserByUsername(t.Context(), username)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Listing, searching and opening a deck follow its visibility, and whoever
// may see it gets a grant of it that names them.
func TestDecksFollowVisibility(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, _ := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "plans", "# Team plans")...))
	owner := mustUser(t, f, "alice")
	g, err := f.store.CreateGroup(t.Context(), "team")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.AddMember(t.Context(), g.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.decks.SetVisibility(t.Context(), owner, d.ID, decks.VisibilityGroups, []int64{g.ID}); err != nil {
		t.Fatal(err)
	}
	want(t, f.bearer("GET", "/api/decks/"+d.ID, nil, bob), http.StatusNotFound, errBody("not_found"))
	want(t, f.bearer("GET", searchPath("q", "plans"), nil, bob), http.StatusOK, `{"decks":[]}`)

	// Bob joins the group: the next request sees the deck.
	if err := f.store.AddMember(t.Context(), g.ID, mustUser(t, f, "bob").ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/api/decks", searchPath("q", "plans"), searchPath("q", "team plans")} {
		if got := deckIDs(decodeDecks(t, f.bearer("GET", p, nil, bob))); !slices.Equal(got, []string{d.ID}) {
			t.Errorf("GET %s as bob = %v", p, got)
		}
	}
	// Bob gets a grant of alice's deck that names him, for the decks
	// origin to check again.
	got := decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, bob))
	key, _ := strings.CutPrefix(got.FrameURL, decksURL+"/?"+decks.GrantParam+"=")
	if g, ok := f.grants.Parse(key); got.ID != d.ID || got.Title != "Team plans" || !ok ||
		g.DeckID != d.ID || g.OwnerID != owner.ID || g.UserID != mustUser(t, f, "bob").ID || g.LinkID != 0 {
		t.Errorf("GET deck as bob = %+v, grant %+v %v; want a grant of alice's deck for bob", got, g, ok)
	}
	if got := decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice)); got.FrameURL == "" {
		t.Error("the owner got no frame URL")
	}
	// Signed out, only a public deck opens; see TestSignedOutPublicDeck.
	want(t, f.sendWith("GET", "/api/decks/"+d.ID, nil, "", nil), http.StatusUnauthorized, errBody("unauthenticated"))
	if err := f.decks.SetVisibility(t.Context(), owner, d.ID, decks.VisibilityPublic, nil); err != nil {
		t.Fatal(err)
	}
	want(t, f.sendWith("GET", "/api/decks/"+d.ID, nil, "", nil), http.StatusOK, "")
}

// versionsReply is the body of GET /api/decks/{id}/versions.
type versionsReply struct {
	Versions []struct {
		Version      int    `json:"version"`
		Title        string `json:"title"`
		PublishedAt  string `json:"publishedAt"`
		PublishedBy  string `json:"publishedBy"`
		RestoredFrom int    `json:"restoredFrom"`
		URL          string `json:"url"`
		Latest       bool   `json:"latest"`
	} `json:"versions"`
}

func decodeVersions(t *testing.T, r reply) versionsReply {
	t.Helper()
	want(t, r, http.StatusOK, "")
	var v versionsReply
	if err := json.Unmarshal([]byte(r.body), &v); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	return v
}

// grantOf parses the grant in a frame URL.
func (f *apiFixture) grantOf(frame string) (decks.Grant, bool) {
	key, ok := strings.CutPrefix(frame, decksURL+"/?"+decks.GrantParam+"=")
	if !ok {
		return decks.Grant{}, false
	}
	return f.grants.Parse(key)
}

// A grant asked for with the session cookie names that session, so the
// decks origin stops serving it once the session ends; one asked for with a
// token names none.
func TestGrantNamesTheSession(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, _, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", "# Talk")...))
	for _, p := range []string{"/api/decks/" + d.ID, "/api/decks/" + d.ID + "/versions/1"} {
		bySession := decodeDeck(t, f.send("GET", p, nil, aliceSession))
		if g, ok := f.grantOf(bySession.FrameURL); !ok || g.UserID == 0 || g.Session != identity.HashSessionToken(aliceSession) {
			t.Errorf("GET %s with the session: grant %+v, want the session's digest", p, g)
		}
		byToken := decodeDeck(t, f.bearer("GET", p, nil, alice))
		if g, ok := f.grantOf(byToken.FrameURL); !ok || g.UserID == 0 || g.Session != "" {
			t.Errorf("GET %s with a token: grant %+v, want no session", p, g)
		}
	}
	want(t, f.send("DELETE", "/api/session", nil, aliceSession), http.StatusNoContent, "")
	g, _ := f.grantOf(decodeDeck(t, f.bearer("GET", "/api/decks/"+d.ID, nil, alice)).FrameURL)
	if _, _, err := f.decks.ForGrant(t.Context(), g); err != nil {
		t.Errorf("a token's grant after the session ended: %v", err)
	}
	g.Session = identity.HashSessionToken(aliceSession)
	if _, _, err := f.decks.ForGrant(t.Context(), g); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("the ended session's grant: %v, want ErrNotFound", err)
	}
}

// The owner lists a deck's versions, opens one of them with a grant of that
// version, and rolls back to it, which adds a new latest version.
func TestVersionsAPI(t *testing.T) {
	f := newAPIFixture(t, appURL, nil)
	alice, bob, aliceSession := f.usersWithTokens()
	d := decodeDeck(t, f.publish(alice, deckForm(t, "talk", "---\ntitle: First talk\ntags: [sales]\n---\n# One")...))
	want(t, f.publish(alice, deckForm(t, "talk", "# Second talk")...), http.StatusOK, "")
	owner := mustUser(t, f, "alice")
	base := "/api/decks/" + d.ID

	r := f.bearer("GET", base+"/versions", nil, alice)
	if strings.Contains(r.body, "restoredFrom") {
		t.Errorf("uploads show restoredFrom: %s", r.body)
	}
	list := decodeVersions(t, r).Versions
	if len(list) != 2 {
		t.Fatalf("versions = %s", r.body)
	}
	for i, wantV := range []struct {
		n      int
		title  string
		latest bool
	}{{2, "Second talk", true}, {1, "First talk", false}} {
		v := list[i]
		if v.Version != wantV.n || v.Title != wantV.title || v.Latest != wantV.latest || v.PublishedBy != "alice" ||
			v.URL != appURL+"/decks/"+d.ID+"/versions/"+itoa(int64(wantV.n)) || v.PublishedAt == "" || v.RestoredFrom != 0 {
			t.Errorf("versions[%d] = %+v", i, v)
		}
	}
	// The session reads the same list.
	if got := f.send("GET", base+"/versions", nil, aliceSession); got.body != r.body {
		t.Errorf("with the session = %s, want %s", got.body, r.body)
	}

	// Version 1 as it was, with a grant of version 1 for alice.
	r = f.bearer("GET", base+"/versions/1", nil, alice)
	want(t, r, http.StatusOK, "")
	v1 := decodeDeck(t, r)
	g, ok := f.grantOf(v1.FrameURL)
	if v1.ID != d.ID || v1.Name != "talk" || v1.Title != "First talk" || !slices.Equal(v1.Tags, []string{"sales"}) ||
		v1.Version != 1 || v1.Latest != 2 || v1.URL != appURL+"/decks/"+d.ID+"/versions/1" || v1.UpdatedAt != list[1].PublishedAt ||
		!v1.Owner || v1.Visibility == nil {
		t.Errorf("version 1 = %s", r.body)
	}
	if !ok || g.DeckID != d.ID || g.Version != 1 || g.OwnerID != owner.ID || g.UserID != owner.ID || g.LinkID != 0 || !f.grants.Live(g) {
		t.Errorf("grant of version 1 = %+v %v", g, ok)
	}
	v2 := decodeDeck(t, f.bearer("GET", base+"/versions/2", nil, alice))
	if g, _ := f.grantOf(v2.FrameURL); v2.Title != "Second talk" || !slices.Equal(v2.Tags, []string{}) || v2.Version != 2 || v2.Latest != 2 || g.Version != 2 {
		t.Errorf("version 2 = %+v, grant %+v", v2, g)
	}
	// The deck itself has no latestVersion.
	if r := f.bearer("GET", base, nil, alice); strings.Contains(r.body, "latestVersion") {
		t.Errorf("GET deck = %s, want no latestVersion", r.body)
	}

	// Anything but a version the deck has is the 404 of a missing deck.
	for _, n := range []string{"0", "3", "01", "+1", "-1", "1.0", "x", "1e0", "99999999999999999999999"} {
		want(t, f.bearer("GET", base+"/versions/"+n, nil, alice), http.StatusNotFound, errBody("not_found"))
	}

	// Rolling back to 1 adds version 3 with 1's content.
	r = f.bearer("POST", base+"/rollback", map[string]any{"version": 1}, alice)
	want(t, r, http.StatusCreated, "")
	v3 := decodeDeck(t, r)
	if v3.ID != d.ID || v3.Version != 3 || v3.Title != "First talk" || !slices.Equal(v3.Tags, []string{"sales"}) ||
		v3.URL != appURL+"/decks/"+d.ID || !v3.Owner || v3.FrameURL != "" || strings.Contains(r.body, "latestVersion") {
		t.Errorf("rollback = %s", r.body)
	}
	list = decodeVersions(t, f.bearer("GET", base+"/versions", nil, alice)).Versions
	if len(list) != 3 || list[0].Version != 3 || !list[0].Latest || list[0].RestoredFrom != 1 || list[0].Title != "First talk" || list[1].Latest {
		t.Errorf("versions after the rollback = %+v", list)
	}
	if got := decodeDeck(t, f.bearer("GET", base, nil, alice)); got.Version != 3 || got.Title != "First talk" {
		t.Errorf("deck after the rollback = %+v", got)
	}
	// From the app's page, with the session and a JSON body.
	r = f.send("POST", base+"/rollback", map[string]any{"version": 2}, aliceSession)
	want(t, r, http.StatusCreated, "")
	if got := decodeDeck(t, r); got.Version != 4 || got.Title != "Second talk" {
		t.Errorf("rollback with the session = %s", r.body)
	}
	// A cookie rollback still needs the JSON body.
	r = f.raw("POST", base+"/rollback", []byte(`{"version":1}`), map[string]string{"Origin": appURL, "Content-Type": "text/plain"}, aliceSession)
	want(t, r, http.StatusForbidden, errBody("forbidden"))

	// Refusals: a number the deck has no version of, and a body that is
	// not an object with a number.
	for _, in := range []any{
		map[string]any{"version": 9}, map[string]any{"version": 0}, map[string]any{"version": -1},
		map[string]any{"version": 1.5}, map[string]any{"version": 1e300}, map[string]any{"version": nil}, map[string]any{},
	} {
		want(t, f.bearer("POST", base+"/rollback", in, alice), http.StatusBadRequest, errBody("invalid_version"))
	}
	for _, body := range []string{"", "nope", "null", `{"version":"1"}`, `[1]`} {
		r := f.raw("POST", base+"/rollback", []byte(body), map[string]string{"Authorization": "Bearer " + alice, "Content-Type": "application/json"}, "")
		want(t, r, http.StatusBadRequest, errBody("invalid_request"))
	}
	// Nobody else rolls back: the 404 of a missing deck, whatever the number.
	for _, p := range []string{base, "/api/decks/" + missingDeck} {
		for _, n := range []int{1, 9, 0} {
			want(t, f.bearer("POST", p+"/rollback", map[string]any{"version": n}, bob), http.StatusNotFound, errBody("not_found"))
		}
		want(t, f.bearer("POST", p+"/rollback", map[string]any{"version": 1}, alice+"x"), http.StatusUnauthorized, "")
	}
	want(t, f.bearer("POST", "/api/decks/"+missingDeck+"/rollback", map[string]any{"version": 1}, alice), http.StatusNotFound, errBody("not_found"))
	if got := decodeDeck(t, f.bearer("GET", base, nil, alice)); got.Version != 4 {
		t.Errorf("refused rollbacks changed the deck: %+v", got)
	}
	// Signed out, a rollback is the one 401.
	want(t, f.send("POST", base+"/rollback", map[string]any{"version": 1}, ""), http.StatusUnauthorized, errBody("unauthenticated"))
}
