//go:build integration

package integration

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// missingID is a deck ID in the product's format that no deck has.
const missingID = "0123456789abcdef"

// levels are the visibility levels, each with the word that only its deck
// of the matrix has: in its title, its tag, its slides and its one file.
var levels = []struct{ level, word string }{
	{"private", "kumquat"},
	{"groups", "rambutan"},
	{"signed_in", "salak"},
	{"public", "tamarind"},
}

// sees is who besides the owner may see a deck of each level, without a
// link.
var sees = map[string][]string{
	"private":   {"aiko"},
	"groups":    {"aiko", "ben"},
	"signed_in": {"aiko", "ben", "chika"},
	"public":    {"aiko", "ben", "chika", "signed out"},
}

// client is one viewer: a cookie jar shared by the app and the decks
// origin, as a browser's is (both are on 127.0.0.1), that does not follow
// redirects, so the page gate's answers are seen as they are.
type client struct {
	name string
	http *http.Client
}

func newClient(t *testing.T, name string) *client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &client{name: name, http: &http.Client{
		Jar:           jar,
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// answer is a response as a client could compare two of them: the status,
// the headers but Date, and the body, with the deck ID or token in it
// replaced by {id}, so a hidden deck's answer can be compared with a
// missing one's.
type answer struct {
	status int
	text   string
	res    *http.Response
	body   string
}

func (a answer) without(id string) string {
	if id == "" {
		return a.text
	}
	return strings.ReplaceAll(a.text, id, "{id}")
}

// do sends a request as c, checks that a decks-origin answer never sets
// the app's session cookie, and returns the answer.
func (p *product) do(t *testing.T, c *client, method, u string, body []byte, header map[string]string) answer {
	t.Helper()
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(res.Body)
	if strings.HasPrefix(u, p.decks) {
		for _, ck := range res.Cookies() {
			if strings.Contains(ck.Name, "slidev_spot_session") {
				t.Errorf("%s: %s %s set the session cookie %s", c.name, method, u, ck.Name)
			}
		}
	}
	h := res.Header.Clone()
	h.Del("Date")
	return answer{
		status: res.StatusCode,
		text:   res.Status + "\n" + strings.Join(sortedHeader(h), "\n") + "\n\n" + b.String(),
		res:    res,
		body:   b.String(),
	}
}

func (p *product) getAs(t *testing.T, c *client, u string, header map[string]string) answer {
	t.Helper()
	return p.do(t, c, "GET", u, nil, header)
}

// token makes an API token for user with the operator's command.
func (p *product) token(t *testing.T, user string) map[string]string {
	t.Helper()
	bin, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "token", "create", "--user", user, "--name", "visibility-"+randomHex(4))
	cmd.Env = append(os.Environ(), "DATA_DIR="+p.dataDir)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("token create --user %s: %v", user, err)
	}
	return map[string]string{"Authorization": "Bearer " + strings.TrimSpace(string(out))}
}

// sendJSON sends a JSON body with a bearer token and decodes a 2xx answer
// into out; it fails the test on any other status than want.
func (p *product) sendJSON(t *testing.T, bearer map[string]string, method, path, body string, want int, out any) {
	t.Helper()
	h := map[string]string{"Authorization": bearer["Authorization"]}
	if body != "" {
		h["Content-Type"] = "application/json"
	}
	a := p.do(t, newClient(t, "bearer"), method, p.app+path, []byte(body), h)
	if a.status != want {
		t.Fatalf("%s %s = %d %s, want %d", method, path, a.status, a.body, want)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(a.body), out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, a.body)
		}
	}
}

// signIn signs a local user in as a new client.
func (p *product) signIn(t *testing.T, user, password string) *client {
	t.Helper()
	c := newClient(t, user)
	a := p.do(t, c, "POST", p.app+"/api/session", []byte(`{"username":"`+user+`","password":"`+password+`"}`),
		map[string]string{"Origin": p.app, "Content-Type": "application/json"})
	if a.status != http.StatusNoContent {
		t.Fatalf("sign in %s = %d %s", user, a.status, a.body)
	}
	return c
}

// publishAs publishes a deck of word with bearer and returns its ID. The
// deck's dist has index.html and <word>.txt.
func (p *product) publishAs(t *testing.T, bearer map[string]string, word string) string {
	t.Helper()
	slides := []byte("---\ntitle: " + strings.ToUpper(word[:1]) + word[1:] + " plan\ntags: [tag-" + word + "]\n---\n\n# Figures\n\nThe " + word + " figures are in.\n")
	body, ct := deckForm(t, "deck-"+word, slides, map[string][]byte{
		"index.html":  []byte("<p>deck " + word),
		word + ".txt": []byte("file " + word),
	})
	a := p.do(t, newClient(t, "publisher"), "POST", p.app+"/api/decks", body,
		map[string]string{"Content-Type": ct, "Authorization": bearer["Authorization"]})
	var d struct{ ID string }
	if a.status != http.StatusCreated || json.Unmarshal([]byte(a.body), &d) != nil || d.ID == "" {
		t.Fatalf("publish deck-%s = %d %s", word, a.status, a.body)
	}
	return d.ID
}

func (p *product) setVisibility(t *testing.T, bearer map[string]string, id, level string, groups ...int64) {
	t.Helper()
	ids, _ := json.Marshal(append([]int64{}, groups...))
	var got struct {
		Level  string
		Groups []struct{ ID int64 }
	}
	p.sendJSON(t, bearer, "PUT", "/api/decks/"+id+"/visibility", `{"level":"`+level+`","groups":`+string(ids)+`}`, http.StatusOK, &got)
	if got.Level != level || len(got.Groups) != len(groups) {
		t.Fatalf("PUT visibility %s of %s answered %+v", level, id, got)
	}
}

type link struct {
	ID    int64
	URL   string
	token string
}

func (p *product) createLink(t *testing.T, bearer map[string]string, id string) link {
	t.Helper()
	var l link
	p.sendJSON(t, bearer, "POST", "/api/decks/"+id+"/links", `{"expiresIn":3600}`, http.StatusCreated, &l)
	tok, ok := strings.CutPrefix(l.URL, p.app+"/s/")
	if !ok || tok == "" {
		t.Fatalf("link URL %q is not %s/s/<token>", l.URL, p.app)
	}
	l.token = tok
	return l
}

// frameOf answers the frame URL that GET /api/decks/{id} gives c, or ""
// with the answer when it gives none.
func (p *product) frameOf(t *testing.T, c *client, id string) (string, answer) {
	t.Helper()
	a := p.getAs(t, c, p.app+"/api/decks/"+id, nil)
	var d struct{ FrameURL string }
	if a.status == http.StatusOK && json.Unmarshal([]byte(a.body), &d) == nil {
		return d.FrameURL, a
	}
	return "", a
}

// sharedFrame opens a share link as c, through the API the /s/ page calls,
// and returns the frame URL.
func (p *product) sharedFrame(t *testing.T, c *client, token, title string) string {
	t.Helper()
	a := p.getAs(t, c, p.app+"/api/shared/"+token, nil)
	var d struct{ Title, FrameURL string }
	if a.status != http.StatusOK || json.Unmarshal([]byte(a.body), &d) != nil || d.Title != title || !strings.HasPrefix(d.FrameURL, p.decks+"/?spot_grant=") {
		t.Fatalf("%s: GET /api/shared/<token> = %d %s, want %q with a frame URL", c.name, a.status, a.body, title)
	}
	return d.FrameURL
}

// openFrame opens the frame URL as c and fetches the deck's own file the
// way the deck's page does, with the frame as the Referer.
func (p *product) openFrame(t *testing.T, c *client, frame, word string) {
	t.Helper()
	if a := p.getAs(t, c, frame, nil); a.status != http.StatusOK || a.body != "<p>deck "+word {
		t.Fatalf("%s: GET the frame of %s = %d %q", c.name, word, a.status, a.body)
	}
	if a := p.getAs(t, c, p.decks+"/"+word+".txt", map[string]string{"Referer": frame}); a.status != http.StatusOK || a.body != "file "+word {
		t.Fatalf("%s: GET /%s.txt from its frame = %d %q", c.name, word, a.status, a.body)
	}
}

func title(word string) string { return strings.ToUpper(word[:1]) + word[1:] + " plan" }

// leaks reports which of the deck's title, tag, words and ID body shows.
func leaks(body, id, word string) []string {
	var out []string
	for _, s := range []string{id, title(word), "tag-" + word, word} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(s)) {
			out = append(out, s)
		}
	}
	return out
}

// TestVisibility checks every way in (the list, search, tag listing, a
// deck's API, its app page and the decks origin) for each visibility level
// and each viewer: the owner Aiko, Ben in her group, Chika outside it, a
// signed-out visitor and a link holder; then that each change is refused
// on the very next request, the flow an AI runs with a token alone, and
// the server log (SC-001 to SC-004 and SC-006 of #6).
func TestVisibility(t *testing.T) {
	p := startProduct(t, "")
	admin := p.token(t, "admin")
	userIDs := map[string]int64{}
	for _, u := range []string{"aiko", "ben", "chika"} {
		var got apiUser
		p.sendJSON(t, admin, "POST", "/api/admin/users", `{"username":"`+u+`","password":"`+u+`-password-1","role":"user"}`, http.StatusCreated, &got)
		userIDs[u] = got.ID
	}
	var sales apiGroup
	p.sendJSON(t, admin, "POST", "/api/admin/groups", `{"name":"sales"}`, http.StatusCreated, &sales)
	for _, u := range []string{"aiko", "ben"} {
		p.sendJSON(t, admin, "PUT", "/api/admin/groups/"+strconv.FormatInt(sales.ID, 10)+"/members/"+strconv.FormatInt(userIDs[u], 10), "", http.StatusNoContent, nil)
	}
	aiko := p.token(t, "aiko")
	var mine struct{ Groups []apiGroup }
	p.sendJSON(t, aiko, "GET", "/api/me/groups", "", http.StatusOK, &mine)
	if len(mine.Groups) != 1 || mine.Groups[0].ID != sales.ID {
		t.Fatalf("aiko's groups = %+v, want sales", mine.Groups)
	}

	ids := map[string]string{} // level -> deck ID
	links := map[string]link{}
	var tokens []string // every share token handed out
	for _, l := range levels {
		id := p.publishAs(t, aiko, l.word)
		ids[l.level] = id
		if l.level == "groups" {
			p.setVisibility(t, aiko, id, l.level, sales.ID)
		} else {
			p.setVisibility(t, aiko, id, l.level)
		}
		links[l.level] = p.createLink(t, aiko, id)
		tokens = append(tokens, links[l.level].token)
	}

	viewers := []*client{
		p.signIn(t, "aiko", "aiko-password-1"),
		p.signIn(t, "ben", "ben-password-1"),
		p.signIn(t, "chika", "chika-password-1"),
		newClient(t, "signed out"),
	}

	// The answers a viewer gets for nothing: a missing deck and a search
	// that matches nothing. A hidden deck must answer the same, byte for byte.
	t.Run("matrix", func(t *testing.T) {
		for _, v := range viewers {
			missingAPI := p.getAs(t, v, p.app+"/api/decks/"+missingID, nil)
			missingPage := p.getAs(t, v, p.app+"/decks/"+missingID, nil)
			nothing := p.getAs(t, v, p.app+"/api/decks?q=zzz-nothing", nil)
			noTag := p.getAs(t, v, p.app+"/api/decks?tag=zzz-nothing", nil)
			if v.name == "signed out" {
				if missingAPI.status != http.StatusUnauthorized || nothing.status != http.StatusUnauthorized {
					t.Errorf("signed out: a missing deck = %d, a search = %d, want 401", missingAPI.status, nothing.status)
				}
				if missingPage.status != http.StatusFound || missingPage.res.Header.Get("Location") != "/signin?next=%2Fdecks%2F"+missingID {
					t.Errorf("signed out: the page of a missing deck = %d %q", missingPage.status, missingPage.res.Header.Get("Location"))
				}
			} else if missingAPI.status != http.StatusNotFound || nothing.body != `{"decks":[]}`+"\n" || noTag.body != nothing.body {
				t.Errorf("%s: a missing deck = %d, a search for nothing = %q, a tag of nothing = %q", v.name, missingAPI.status, nothing.body, noTag.body)
			}

			list := p.getAs(t, v, p.app+"/api/decks", nil)
			var listed struct{ Decks []struct{ ID string } }
			json.Unmarshal([]byte(list.body), &listed)
			var got, want []string
			for _, d := range listed.Decks {
				got = append(got, d.ID)
			}
			for _, l := range levels {
				if slices.Contains(sees[l.level], v.name) {
					want = append(want, ids[l.level])
				}
			}
			slices.Sort(got)
			slices.Sort(want)
			if v.name != "aiko" && (strings.Contains(list.body, "sales") || strings.Contains(list.body, `"visibility"`)) {
				t.Errorf("%s: GET /api/decks shows the owner's visibility: %s", v.name, list.body)
			}
			if v.name == "signed out" {
				if list.text != nothing.text {
					t.Errorf("signed out: GET /api/decks = %s, want the answer to any search", list.text)
				}
			} else if list.status != http.StatusOK || !slices.Equal(got, want) {
				t.Errorf("%s: GET /api/decks = %d %s, want the decks %v", v.name, list.status, list.body, want)
			}

			for _, l := range levels {
				id, visible := ids[l.level], slices.Contains(sees[l.level], v.name)
				what := v.name + ", " + l.level + " deck: "
				if !visible {
					if leaked := leaks(list.body, id, l.word); len(leaked) > 0 {
						t.Errorf("%sGET /api/decks shows %q", what, leaked)
					}
				}

				search := p.getAs(t, v, p.app+"/api/decks?q="+l.word, nil)
				byTag := p.getAs(t, v, p.app+"/api/decks?tag=tag-"+l.word, nil)
				for _, a := range []answer{search, byTag} {
					if v.name != "aiko" && (strings.Contains(a.body, "sales") || strings.Contains(a.body, `"visibility"`)) {
						t.Errorf("%sa search shows the owner's visibility: %s", what, a.body)
					}
				}
				if visible && v.name != "signed out" {
					var found struct {
						Decks []struct{ ID, Snippet string }
					}
					if json.Unmarshal([]byte(search.body), &found) != nil || len(found.Decks) != 1 || found.Decks[0].ID != id || !strings.Contains(found.Decks[0].Snippet, l.word) {
						t.Errorf("%s?q=%s = %d %s, want the deck with a snippet", what, l.word, search.status, search.body)
					}
					if json.Unmarshal([]byte(byTag.body), &found) != nil || len(found.Decks) != 1 || found.Decks[0].ID != id {
						t.Errorf("%s?tag=tag-%s = %d %s, want the deck", what, l.word, byTag.status, byTag.body)
					}
				} else {
					if search.text != nothing.text {
						t.Errorf("%s?q=%s =\n%s\nwant the answer to a search for nothing:\n%s", what, l.word, search.text, nothing.text)
					}
					if byTag.text != noTag.text {
						t.Errorf("%s?tag=tag-%s =\n%s\nwant the answer for a tag of nothing:\n%s", what, l.word, byTag.text, noTag.text)
					}
				}

				frame, api := p.frameOf(t, v, id)
				page := p.getAs(t, v, p.app+"/decks/"+id, nil)
				if visible {
					if api.status != http.StatusOK || !strings.Contains(api.body, title(l.word)) || !strings.HasPrefix(frame, p.decks+"/?spot_grant=") {
						t.Errorf("%sGET /api/decks/{id} = %d %s, want the deck with a frame URL", what, api.status, api.body)
						continue
					}
					if page.status != http.StatusOK || !strings.Contains(page.body, "<html") {
						t.Errorf("%sGET /decks/{id} = %d, want the app's page", what, page.status)
					}
					// Only the owner learns who else may see the deck.
					if owner := v.name == "aiko"; owner != strings.Contains(api.body, `"owner":true`) || owner != strings.Contains(api.body, `"visibility"`) {
						t.Errorf("%sGET /api/decks/{id} = %s, want the owner flag and the visibility for the owner only", what, api.body)
					}
					p.openFrame(t, v, frame, l.word)
					continue
				}
				if api.without(id) != missingAPI.without(missingID) {
					t.Errorf("%sGET /api/decks/{id} =\n%s\nwant a missing deck's answer:\n%s", what, api.text, missingAPI.text)
				}
				if page.without(id) != missingPage.without(missingID) {
					t.Errorf("%sGET /decks/{id} =\n%s\nwant a missing deck's page:\n%s", what, page.text, missingPage.text)
				}
				for _, a := range []answer{api, page} {
					if leaked := leaks(a.body, id, l.word); len(leaked) > 0 && !(a.status == http.StatusFound && slices.Equal(leaked, []string{id})) {
						t.Errorf("%sthe answer shows %q: %s", what, leaked, a.body)
					}
				}
			}

			// The decks origin, after the viewer has opened every deck they
			// may: a hidden deck's file answers as a missing file does, and
			// so does each deck's file sent with only the app's session
			// cookie.
			missingFile := p.getAs(t, v, p.decks+"/zzz-missing.txt", nil)
			if missingFile.status != http.StatusNotFound {
				t.Errorf("%s: decks GET a missing file = %d", v.name, missingFile.status)
			}
			bare := newClient(t, "no cookie")
			refusal := p.getAs(t, bare, p.decks+"/zzz-missing.txt", nil)
			for _, l := range levels {
				if !slices.Contains(sees[l.level], v.name) {
					if a := p.getAs(t, v, p.decks+"/"+l.word+".txt", nil); a.text != missingFile.text {
						t.Errorf("%s, %s deck: decks GET /%s.txt =\n%s\nwant a missing file's answer:\n%s", v.name, l.level, l.word, a.text, missingFile.text)
					}
				}
				var session []string
				for _, ck := range v.http.Jar.Cookies(&url.URL{Scheme: "http", Host: strings.TrimPrefix(p.app, "http://")}) {
					if ck.Name == "slidev_spot_session" {
						session = append(session, ck.Name+"="+ck.Value)
					}
				}
				if v.name != "signed out" && len(session) == 0 {
					t.Fatalf("%s has no session cookie", v.name)
				}
				for _, u := range []string{"/" + l.word + ".txt", "/", "/index.html"} {
					a := p.getAs(t, bare, p.decks+u, map[string]string{"Cookie": strings.Join(session, "; ")})
					if a.text != refusal.text {
						t.Errorf("%s: decks GET %s with only the session cookie =\n%s\nwant the refusal:\n%s", v.name, u, a.text, refusal.text)
					}
				}
			}
		}

		// A link holder sees the deck of their link at every level, and
		// nothing more: to the app's API they are signed out.
		for _, l := range levels {
			holder := newClient(t, "holder of the "+l.level+" link")
			frame := p.sharedFrame(t, holder, links[l.level].token, title(l.word))
			p.openFrame(t, holder, frame, l.word)
			if page := p.getAs(t, holder, links[l.level].URL, nil); page.status != http.StatusOK || !strings.Contains(page.body, "<html") || strings.Contains(page.body, l.word) {
				t.Errorf("%s: GET /s/<token> = %d, want the app's page without the deck in it", holder.name, page.status)
			}
			// The holder learns the deck, not its ID, owner or visibility.
			if a := p.getAs(t, holder, p.app+"/api/shared/"+links[l.level].token, nil); strings.Contains(a.body, ids[l.level]) ||
				strings.Contains(a.body, `"owner"`) || strings.Contains(a.body, `"visibility"`) || strings.Contains(a.body, "aiko") || strings.Contains(a.body, "sales") {
				t.Errorf("%s: GET /api/shared/<token> = %s, want no ID, owner or visibility", holder.name, a.body)
			}
			// To the app the holder is signed out: every deck but a public
			// one, their own included, answers as a missing deck does.
			missingAPI := p.getAs(t, holder, p.app+"/api/decks/"+missingID, nil)
			missingPage := p.getAs(t, holder, p.app+"/decks/"+missingID, nil)
			for _, o := range levels {
				if o.level == "public" {
					continue
				}
				id := ids[o.level]
				if a := p.getAs(t, holder, p.app+"/api/decks/"+id, nil); a.without(id) != missingAPI.without(missingID) {
					t.Errorf("%s: GET /api/decks/{%s deck} =\n%s\nwant a missing deck's answer:\n%s", holder.name, o.level, a.text, missingAPI.text)
				}
				if a := p.getAs(t, holder, p.app+"/decks/"+id, nil); a.without(id) != missingPage.without(missingID) {
					t.Errorf("%s: GET /decks/{%s deck} =\n%s\nwant a missing deck's page:\n%s", holder.name, o.level, a.text, missingPage.text)
				}
			}
			for _, u := range []string{"/api/decks", "/api/decks?q=" + l.word, "/api/decks?tag=tag-" + l.word} {
				if a := p.getAs(t, holder, p.app+u, nil); a.status != http.StatusUnauthorized || leaks(a.body, ids[l.level], l.word) != nil {
					t.Errorf("%s: GET %s = %d %s, want 401", holder.name, u, a.status, a.body)
				}
			}
			for _, o := range levels {
				if o.level != l.level {
					if a := p.getAs(t, holder, p.decks+"/"+o.word+".txt", nil); a.status != http.StatusNotFound || a.body == "file "+o.word {
						t.Errorf("%s: decks GET /%s.txt = %d %q, want 404", holder.name, o.word, a.status, a.body)
					}
				}
			}
		}
		unknown := p.getAs(t, newClient(t, "guesser"), p.app+"/api/shared/"+strings.Repeat("A", 43), nil)
		if unknown.status != http.StatusNotFound || !isAPIError(unknown.body, "not_found") {
			t.Errorf("GET /api/shared/<unknown token> = %d %s", unknown.status, unknown.body)
		}
	})

	// SC-004: each change refuses the very next API call and decks-origin
	// request of whoever it shuts out.
	t.Run("the next request is refused", func(t *testing.T) {
		ben := viewers[1]
		refusedFile := func(t *testing.T, c *client, frame, word string) {
			t.Helper()
			missing := p.getAs(t, c, p.decks+"/zzz-missing.txt", map[string]string{"Referer": frame})
			for _, a := range []answer{
				p.getAs(t, c, p.decks+"/"+word+".txt", map[string]string{"Referer": frame}),
				p.getAs(t, c, p.decks+"/"+word+".txt", nil),
				p.getAs(t, c, frame, nil),
			} {
				if a.status != http.StatusNotFound || a.text != missing.text {
					t.Errorf("%s: the decks origin still answers %s, want a missing file's:\n%s", c.name, a.text, missing.text)
				}
			}
		}
		refusedAPI := func(t *testing.T, c *client, id string) {
			t.Helper()
			_, missing := p.frameOf(t, c, missingID)
			if _, a := p.frameOf(t, c, id); a.without(id) != missing.without(missingID) {
				t.Errorf("%s: GET /api/decks/{id} =\n%s\nwant a missing deck's answer:\n%s", c.name, a.text, missing.text)
			}
		}

		t.Run("narrowing the visibility", func(t *testing.T) {
			id := p.publishAs(t, aiko, "durian")
			p.setVisibility(t, aiko, id, "public")
			visitor := newClient(t, "signed out")
			frames := map[*client]string{}
			for _, c := range []*client{ben, visitor} {
				frame, a := p.frameOf(t, c, id)
				if frame == "" {
					t.Fatalf("%s cannot open the public deck: %d %s", c.name, a.status, a.body)
				}
				p.openFrame(t, c, frame, "durian")
				frames[c] = frame
			}
			p.setVisibility(t, aiko, id, "private")
			for _, c := range []*client{ben, visitor} {
				refusedFile(t, c, frames[c], "durian")
				refusedAPI(t, c, id)
			}
		})

		t.Run("removing a member", func(t *testing.T) {
			id := p.publishAs(t, aiko, "longan")
			p.setVisibility(t, aiko, id, "groups", sales.ID)
			frame, a := p.frameOf(t, ben, id)
			if frame == "" {
				t.Fatalf("ben cannot open the group deck: %d %s", a.status, a.body)
			}
			p.openFrame(t, ben, frame, "longan")
			member := "/api/admin/groups/" + strconv.FormatInt(sales.ID, 10) + "/members/" + strconv.FormatInt(userIDs["ben"], 10)
			p.sendJSON(t, admin, "DELETE", member, "", http.StatusNoContent, nil)
			refusedFile(t, ben, frame, "longan")
			refusedAPI(t, ben, id)
			if a := p.getAs(t, ben, p.app+"/api/decks?q=longan", nil); a.body != `{"decks":[]}`+"\n" {
				t.Errorf("ben's search after leaving the group = %s", a.body)
			}
			p.sendJSON(t, admin, "PUT", member, "", http.StatusNoContent, nil)
			if frame, a := p.frameOf(t, ben, id); frame == "" {
				t.Errorf("ben back in the group cannot open the deck: %d %s", a.status, a.body)
			}
		})

		openLink := func(t *testing.T, word string) (string, link, *client, string) {
			t.Helper()
			id := p.publishAs(t, aiko, word)
			l := p.createLink(t, aiko, id)
			tokens = append(tokens, l.token)
			holder := newClient(t, "holder of the "+word+" link")
			frame := p.sharedFrame(t, holder, l.token, title(word))
			p.openFrame(t, holder, frame, word)
			return id, l, holder, frame
		}
		refusedLink := func(t *testing.T, holder *client, token string) {
			t.Helper()
			unknown := p.getAs(t, holder, p.app+"/api/shared/"+strings.Repeat("B", len(token)), nil)
			if a := p.getAs(t, holder, p.app+"/api/shared/"+token, nil); a.status != http.StatusNotFound || a.text != unknown.text {
				t.Errorf("%s: GET /api/shared/<token> =\n%s\nwant an unknown token's answer:\n%s", holder.name, a.text, unknown.text)
			}
		}

		t.Run("revoking a link", func(t *testing.T) {
			id, l, holder, frame := openLink(t, "mangosteen")
			p.sendJSON(t, aiko, "DELETE", "/api/decks/"+id+"/links/"+strconv.FormatInt(l.ID, 10), "", http.StatusNoContent, nil)
			refusedFile(t, holder, frame, "mangosteen")
			refusedLink(t, holder, l.token)
		})

		// No link lives less than an hour, so the test moves this one's
		// expiry into the past in the product's own database.
		t.Run("an expired link", func(t *testing.T) {
			_, l, holder, frame := openLink(t, "jabuticaba")
			db, err := sql.Open("sqlite", "file:"+filepath.Join(p.dataDir, "slidev-spot.db")+"?_pragma=busy_timeout(5000)")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			res, err := db.Exec(`UPDATE share_links SET expires_at = ? WHERE id = ?`, time.Now().Add(-time.Second).UnixMilli(), l.ID)
			if err != nil {
				t.Fatalf("expiring link %d: %v", l.ID, err)
			}
			if n, _ := res.RowsAffected(); n != 1 {
				t.Fatalf("expiring link %d changed %d rows, want 1", l.ID, n)
			}
			refusedFile(t, holder, frame, "jabuticaba")
			refusedLink(t, holder, l.token)
		})

		t.Run("deleting the user", func(t *testing.T) {
			chika := viewers[2]
			id := p.publishAs(t, aiko, "santol")
			p.setVisibility(t, aiko, id, "signed_in")
			frame, a := p.frameOf(t, chika, id)
			if frame == "" {
				t.Fatalf("chika cannot open the signed-in deck: %d %s", a.status, a.body)
			}
			p.openFrame(t, chika, frame, "santol")
			p.sendJSON(t, admin, "DELETE", "/api/admin/users/"+strconv.FormatInt(userIDs["chika"], 10), "", http.StatusNoContent, nil)
			refusedFile(t, chika, frame, "santol")
			refusedAPI(t, chika, id)
		})
	})

	// SC-006: with only a Bearer token, an AI publishes, sets who may see
	// the deck, makes a link and hands it to someone signed out.
	t.Run("an AI with a token alone", func(t *testing.T) {
		bot := p.token(t, "aiko")
		id := p.publishAs(t, bot, "feijoa")
		p.setVisibility(t, bot, id, "signed_in")
		var vis struct{ Level string }
		p.sendJSON(t, bot, "GET", "/api/decks/"+id+"/visibility", "", http.StatusOK, &vis)
		if vis.Level != "signed_in" {
			t.Errorf("GET visibility = %+v, want signed_in", vis)
		}
		l := p.createLink(t, bot, id)
		tokens = append(tokens, l.token)
		guest := newClient(t, "guest")
		if page := p.getAs(t, guest, l.URL, nil); page.status != http.StatusOK || !strings.Contains(page.body, "<html") {
			t.Fatalf("signed-out GET %s = %d %s", "/s/<token>", page.status, page.body)
		}
		p.openFrame(t, guest, p.sharedFrame(t, guest, l.token, title("feijoa")), "feijoa")
		var listed struct{ Links []struct{ ID int64 } }
		p.sendJSON(t, bot, "GET", "/api/decks/"+id+"/links", "", http.StatusOK, &listed)
		if len(listed.Links) != 1 || listed.Links[0].ID != l.ID {
			t.Errorf("GET links = %+v, want the one link", listed.Links)
		}
	})

	t.Run("the log holds no share token", func(t *testing.T) {
		out := p.logs.String()
		if len(tokens) < 7 {
			t.Fatalf("only %d tokens handed out", len(tokens))
		}
		for _, tok := range tokens {
			if strings.Contains(out, tok) {
				t.Errorf("the product output contains the share token %q", tok)
			}
		}
		for _, want := range []string{"path=/s/{token}", "path=/api/shared/{token}"} {
			if !strings.Contains(out, want) {
				t.Errorf("no request log line with %s:\n%s", want, out)
			}
		}
		if strings.Contains(out, "spot_grant") {
			t.Errorf("the log shows a grant")
		}
	})
}
