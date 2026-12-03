package decksorigin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/appserver"
	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

const appURL = "http://127.0.0.1:3000"

type fixture struct {
	t       *testing.T
	ctx     context.Context
	store   *sqlite.Store
	storage *decks.Storage
	svc     *decks.Service
	grants  *decks.Grants
	now     time.Time
	url     string // the decks origin, DECKS_URL
	logs    bytes.Buffer
}

// newFixture serves the decks origin on an httptest server over a fresh
// store, with a clock the test moves.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureFiles(t, nil)
}

// newFixtureFiles is newFixture whose decks origin reads the files through
// wrap(storage) when wrap is not nil.
func newFixtureFiles(t *testing.T, wrap func(decks.Files) decks.Files) *fixture {
	t.Helper()
	f := &fixture{t: t, ctx: context.Background(), now: time.UnixMilli(1_780_000_000_000)}
	dir := t.TempDir()
	store, err := sqlite.Open(f.ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f.store = store
	clock := func() time.Time { return f.now }
	storage := decks.NewStorage(dir)
	f.storage = storage
	f.svc = decks.New(store, storage, clock, slog.New(slog.DiscardHandler))
	if f.grants, err = decks.LoadGrants(f.ctx, store, clock); err != nil {
		t.Fatal(err)
	}
	var files decks.Files = storage
	if wrap != nil {
		files = wrap(storage)
	}
	var h http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	h = New(Options{
		Decks:     f.svc,
		Files:     files,
		Grants:    f.grants,
		DecksURL:  f.url,
		PublicURL: appURL,
		Log:       slog.New(slog.NewTextHandler(&f.logs, nil)),
	})
	return f
}

func (f *fixture) user(name string) identity.User {
	f.t.Helper()
	u, err := f.store.CreateUser(f.ctx, name, identity.RoleUser, "x")
	if err != nil {
		f.t.Fatal(err)
	}
	return u
}

// publish publishes the files (path, body, ...) as the user's deck.
func (f *fixture) publish(u identity.User, name string, files ...string) decks.Deck {
	f.t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for i := 0; i+1 < len(files); i += 2 {
		tw.WriteHeader(&tar.Header{Name: files[i], Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(files[i+1]))})
		tw.Write([]byte(files[i+1]))
	}
	tw.Close()
	zw.Close()
	up, err := f.svc.NewUpload()
	if err != nil {
		f.t.Fatal(err)
	}
	defer up.Close()
	if err := up.Slides(strings.NewReader("# " + name)); err != nil {
		f.t.Fatal(err)
	}
	if err := up.Dist(&buf); err != nil {
		f.t.Fatal(err)
	}
	d, _, err := up.Commit(f.ctx, u, name)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

// frame is the frame URL the app gives the user for the deck's version
// d.Version.
func (f *fixture) frame(d decks.Deck, u identity.User) string {
	return f.grant(decks.Grant{DeckID: d.ID, Version: int64(d.Version), OwnerID: d.OwnerID, UserID: u.ID})
}

// grant is the frame URL of a fresh grant of g.
func (f *fixture) grant(g decks.Grant) string {
	return f.url + "/?" + decks.GrantParam + "=" + f.grants.Issue(g)
}

// browser is one cookie jar, like a browser's.
func browser(t *testing.T) *http.Client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type answer struct {
	status int
	header http.Header
	body   string
}

// get requests the URL (a path on the decks origin or a whole URL) with
// the Referer when it is not empty.
func (f *fixture) get(c *http.Client, target, referer string) answer {
	f.t.Helper()
	return f.do(c, "GET", target, map[string]string{"Referer": referer})
}

func (f *fixture) do(c *http.Client, method, target string, headers map[string]string) answer {
	f.t.Helper()
	if strings.HasPrefix(target, "/") {
		target = f.url + target
	}
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	res, err := c.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, string(b)}
}

func (f *fixture) want(a answer, what, body string) {
	f.t.Helper()
	if a.status != http.StatusOK || a.body != body {
		f.t.Errorf("%s = %d %q, want 200 %q", what, a.status, a.body, body)
	}
}

// notFoundHeader is the header of the one 404, without Date.
var notFoundHeader = http.Header{
	"X-Content-Type-Options":  {"nosniff"},
	"Cache-Control":           {"private, no-cache"},
	"Referrer-Policy":         {"same-origin"},
	"Content-Security-Policy": {"frame-ancestors " + appURL},
	"Content-Type":            {"text/plain; charset=utf-8"},
	"Content-Length":          {"19"},
}

// wantEnding fails unless a is the one 404 that also ends the decks
// cookie.
func (f *fixture) wantEnding(a answer, what string) {
	f.t.Helper()
	h := a.header.Clone()
	h.Del("Date")
	want := notFoundHeader.Clone()
	want.Set("Set-Cookie", CookieName+"=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax")
	if a.status != http.StatusNotFound || a.body != "404 page not found\n" || !equalHeader(h, want) {
		f.t.Errorf("%s = %d %q %v, want the 404 that ends the cookie", what, a.status, a.body, a.header)
	}
}

// wantNotFound fails unless a is exactly the one 404.
func (f *fixture) wantNotFound(a answer, what string) {
	f.t.Helper()
	h := a.header.Clone()
	h.Del("Date")
	if a.status != http.StatusNotFound || a.body != "404 page not found\n" || !equalHeader(h, notFoundHeader) {
		f.t.Errorf("%s = %d %q %v, want the 404", what, a.status, a.body, a.header)
	}
}

func equalHeader(a, b http.Header) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if strings.Join(v, "\n") != strings.Join(b.Values(k), "\n") {
			return false
		}
	}
	return true
}

func TestFrameServesTheDeck(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	d := f.publish(alice, "talk",
		"index.html", "<p>talk",
		"assets/app.js", "console.log(1)",
		"fonts/a.woff2", "wOF2",
		"media/clip.webm", "webm",
		"favicon.ico", "ico",
		"notes.txt", "hello")
	c := browser(t)
	frame := f.frame(d, alice)

	a := f.get(c, frame, "")
	f.want(a, "GET the frame URL", "<p>talk")
	for k, v := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "private, no-cache",
		"Referrer-Policy":         "same-origin",
		"Content-Security-Policy": "frame-ancestors " + appURL,
		"Content-Type":            "text/html; charset=utf-8",
	} {
		if got := a.header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if a.header.Get("Last-Modified") != "" || !strings.HasPrefix(a.header.Get("ETag"), `"`+d.ContentID+"-") {
		t.Errorf("Last-Modified %q, ETag %q; want only an ETag of the content", a.header.Get("Last-Modified"), a.header.Get("ETag"))
	}
	cookies := (&http.Response{Header: a.header}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Set-Cookie = %v, want one", a.header.Values("Set-Cookie"))
	}
	if ck := cookies[0]; ck.Name != CookieName || ck.Path != "/" || !ck.HttpOnly || ck.MaxAge != 3600 ||
		ck.SameSite != http.SameSiteLaxMode || ck.Secure || ck.Partitioned || ck.Domain != "" {
		t.Errorf("cookie = %+v, want %s Path=/ HttpOnly Max-Age=3600 SameSite=Lax", ck, CookieName)
	}

	// The deck's own requests carry the frame URL as their Referer.
	for p, want := range map[string]string{
		"/assets/app.js":   "text/javascript; charset=utf-8",
		"/fonts/a.woff2":   "font/woff2",
		"/media/clip.webm": "video/webm",
		"/favicon.ico":     "image/x-icon",
		"/notes.txt":       "text/plain; charset=utf-8",
	} {
		a := f.get(c, p, frame)
		if a.status != http.StatusOK || a.header.Get("Content-Type") != want {
			t.Errorf("GET %s = %d %q, want 200 %s", p, a.status, a.header.Get("Content-Type"), want)
		}
		if a.header.Get("Set-Cookie") != "" {
			t.Errorf("GET %s set the cookie again", p)
		}
	}
	// History routes are the SPA's index.html; a missing file is not.
	f.want(f.get(c, "/3", frame), "GET /3", "<p>talk")
	f.want(f.get(c, "/presenter/3", ""), "GET /presenter/3 without a Referer", "<p>talk")
	// The app frames the deck at a page with the grant on that page's path
	// (/decks/<id>/3 frames /3?spot_grant=…): a fresh browser gets the SPA
	// and the cookie from it.
	at := browser(t)
	page := strings.Replace(f.frame(d, alice), "/?", "/3?", 1)
	a = f.get(at, page, "")
	f.want(a, "GET /3 with a grant", "<p>talk")
	if a.header.Get("Content-Type") != "text/html; charset=utf-8" || len((&http.Response{Header: a.header}).Cookies()) != 1 {
		t.Errorf("GET /3 with a grant: Content-Type %q, Set-Cookie %v", a.header.Get("Content-Type"), a.header.Values("Set-Cookie"))
	}
	f.want(f.get(at, "/assets/app.js", page), "GET an asset of the deck framed at a page", "console.log(1)")
	f.wantNotFound(f.get(c, "/assets/missing.js", frame), "GET a missing asset")
	f.wantNotFound(f.do(c, "POST", "/", nil), "POST /")

	// HEAD and a conditional GET work.
	if a := f.do(c, "HEAD", "/notes.txt", nil); a.status != http.StatusOK || a.body != "" {
		t.Errorf("HEAD /notes.txt = %d %q", a.status, a.body)
	}
	tag := f.get(c, "/notes.txt", "").header.Get("ETag")
	if a := f.do(c, "GET", "/notes.txt", map[string]string{"If-None-Match": tag}); a.status != http.StatusNotModified {
		t.Errorf("GET /notes.txt If-None-Match = %d, want 304", a.status)
	}

	// The entry lasts after the grant expires; the grant alone does not.
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	f.want(f.get(c, frame, ""), "GET the frame URL after the grant expired, with the cookie", "<p>talk")
	f.wantNotFound(f.get(browser(t), frame, ""), "GET an expired frame URL without the cookie")
	f.now = f.now.Add(decks.EntryTTL)
	f.wantNotFound(f.get(c, frame, ""), "GET the frame URL after the entry expired")
	f.wantNotFound(f.get(c, "/", ""), "GET / after the entry expired")
	if strings.Contains(f.logs.String(), decks.GrantParam) {
		t.Errorf("the log shows a grant:\n%s", f.logs.String())
	}
}

// SC-006: two decks in one browser each get their own copy of a path both
// have, also after their grants expired.
func TestTwoDecksInOneBrowser(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	a := f.publish(alice, "a", "index.html", "<p>a", "shared.txt", "from a", "only-a.txt", "a")
	b := f.publish(alice, "b", "index.html", "<p>b", "shared.txt", "from b")
	c := browser(t)
	frameA, frameB := f.frame(a, alice), f.frame(b, alice)
	f.want(f.get(c, frameA, ""), "frame a", "<p>a")
	f.want(f.get(c, frameB, ""), "frame b", "<p>b")

	check := func(when string) {
		t.Helper()
		f.want(f.get(c, "/shared.txt", frameA), when+": shared.txt from a's frame", "from a")
		f.want(f.get(c, "/shared.txt", frameB), when+": shared.txt from b's frame", "from b")
		f.want(f.get(c, frameA, ""), when+": frame a again", "<p>a")
		f.want(f.get(c, "/2", frameA), when+": /2 from a's frame", "<p>a")
		f.want(f.get(c, "/2", frameB), when+": /2 from b's frame", "<p>b")
		// Without a key: the newest deck with the file.
		f.want(f.get(c, "/shared.txt", ""), when+": shared.txt without a Referer", "from b")
		f.want(f.get(c, "/only-a.txt", ""), when+": only-a.txt without a Referer", "a")
		f.want(f.get(c, "/", ""), when+": / without a Referer", "<p>b")
	}
	check("fresh")
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	check("after the grant TTL")

	if ta, tb := f.get(c, "/shared.txt", frameA).header.Get("ETag"), f.get(c, "/shared.txt", frameB).header.Get("ETag"); ta == tb {
		t.Errorf("both decks' shared.txt have the ETag %s", ta)
	}
	// A Referer from another origin carries no key.
	other := strings.Replace(frameA, f.url, appURL, 1)
	f.want(f.get(c, "/shared.txt", other), "shared.txt with the app's Referer", "from b")
}

// SC-007: another user and a signed-out visitor get the same 404, without a
// cookie, whatever they try.
func TestOthersGetTheSameNotFound(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	d := f.publish(alice, "secret", "index.html", "<p>secret", "shared.txt", "alice's")
	mine := f.publish(bob, "mine", "index.html", "<p>bob", "shared.txt", "bob's")
	expired := f.frame(d, alice)
	f.now = f.now.Add(decks.GrantTTL + time.Second)

	bobBrowser := browser(t)
	f.want(f.get(bobBrowser, f.frame(mine, bob), ""), "bob's own deck", "<p>bob")
	visitor := browser(t)
	misissued := f.frame(d, bob) // a grant for alice's deck that names bob
	for who, c := range map[string]*http.Client{"bob": bobBrowser, "a visitor": visitor} {
		for what, a := range map[string]answer{
			"the expired frame URL":            f.get(c, expired, ""),
			"shared.txt with its Referer":      f.get(c, "/shared.txt", expired),
			"a forged grant":                   f.get(c, f.url+"/?"+decks.GrantParam+"=e30.AAAA", ""),
			"the deck's files without a key":   f.get(c, "/"+d.ID+"/"+d.ContentID+"/dist/index.html", ""),
			"slides.md with the expired grant": f.get(c, "/slides.md", expired),
		} {
			f.wantNotFound(a, who+": "+what)
		}
	}
	if visitorDefault := f.get(visitor, "/", ""); visitorDefault.status != http.StatusNotFound {
		t.Errorf("a visitor's GET / = %d", visitorDefault.status)
	}
	// bob still sees only his own deck.
	f.want(f.get(bobBrowser, "/shared.txt", ""), "bob's shared.txt", "bob's")
	// A live grant naming bob is refused too; for a visitor it is the one
	// 404, and in bob's browser, where it names another owner than bob's
	// entries, it also ends them (see TestRefusedGrantOfAnotherViewer).
	f.wantNotFound(f.get(visitor, misissued, ""), "a visitor: a grant naming bob")
	f.wantEnding(f.get(bobBrowser, misissued, ""), "bob: a grant naming bob")
	f.wantNotFound(f.get(bobBrowser, "/shared.txt", ""), "bob's shared.txt after it")
}

func TestOwnerCheckOnEveryRequest(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	d := f.publish(alice, "talk", "index.html", "<p>talk")
	c := browser(t)
	frame := f.frame(d, alice)
	f.want(f.get(c, frame, ""), "frame", "<p>talk")
	if err := f.store.DeleteUser(f.ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	f.wantNotFound(f.get(c, frame, ""), "frame after the owner was deleted")
	f.wantNotFound(f.get(c, "/", ""), "/ after the owner was deleted")
}

func TestSlidesAreNeverServed(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	d := f.publish(alice, "talk",
		"index.html", "<p>talk",
		"slides.md", "# secret",
		"sub/slidev.md", "# secret",
		"slides.md.txt", "fine")
	c := browser(t)
	frame := f.frame(d, alice)
	f.want(f.get(c, frame, ""), "frame", "<p>talk")
	for _, p := range []string{"/slides.md", "/SLIDES.MD", "/Slides.MD", "/sub/slidev.md", "/sub/SLIDEV.md", "/x/../slides.md", "/slides.md/", "/slides.md/x"} {
		f.wantNotFound(f.get(c, p, frame), p)
		f.wantNotFound(f.get(c, p+"?"+decks.GrantParam+"="+strings.TrimPrefix(frame, f.url+"/?"+decks.GrantParam+"="), ""), p+" with the key in the query")
	}
	f.want(f.get(c, "/slides.md.txt", frame), "slides.md.txt", "fine")
}

func TestNinthDeckEvictsTheOldest(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	c := browser(t)
	var frames []string
	for i := range decks.MaxEntries + 1 {
		name := string(rune('a' + i))
		d := f.publish(alice, name, "index.html", "<p>"+name, "shared.txt", name)
		frames = append(frames, f.frame(d, alice))
		f.want(f.get(c, frames[i], ""), "frame "+name, "<p>"+name)
	}
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	f.wantNotFound(f.get(c, "/shared.txt", frames[0]), "the oldest deck after the ninth")
	for i := 1; i < len(frames); i++ {
		name := string(rune('a' + i))
		f.want(f.get(c, "/shared.txt", frames[i]), "deck "+name, name)
	}
}

func TestHTTPSCookie(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	d := f.publish(alice, "talk", "index.html", "<p>talk")
	h := New(Options{Decks: f.svc, Files: f.storage, Grants: f.grants, DecksURL: "https://decks.example.com", PublicURL: "https://spot.example.com"})
	rec := httptest.NewRecorder()
	g := decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, UserID: alice.ID}
	h.ServeHTTP(rec, httptest.NewRequest("GET", "https://decks.example.com/?"+decks.GrantParam+"="+f.grants.Issue(g), nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") != "frame-ancestors https://spot.example.com" {
		t.Fatalf("GET = %d %v", rec.Code, rec.Header())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Set-Cookie = %v", rec.Header().Values("Set-Cookie"))
	}
	if ck := cookies[0]; ck.Name != "__Host-"+CookieName || ck.Path != "/" || !ck.HttpOnly || !ck.Secure ||
		ck.SameSite != http.SameSiteNoneMode || !ck.Partitioned || ck.MaxAge != 3600 || ck.Domain != "" {
		t.Errorf("cookie = %+v, want __Host- Secure SameSite=None Partitioned", ck)
	}
	// Only the __Host- name is read on https.
	for name, want := range map[string]int{CookieName: http.StatusNotFound, "__Host-" + CookieName: http.StatusOK} {
		req := httptest.NewRequest("GET", "https://decks.example.com/", nil)
		req.AddCookie(&http.Cookie{Name: name, Value: cookies[0].Value})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("GET / with the cookie %s = %d, want %d", name, rec.Code, want)
		}
	}
}

func TestStoreFailureIsNotFoundAndLogsNoGrant(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	d := f.publish(alice, "talk", "index.html", "<p>talk")
	c := browser(t)
	frame := f.frame(d, alice)
	f.want(f.get(c, frame, ""), "frame", "<p>talk")
	f.store.Close()
	f.wantNotFound(f.get(c, frame+"&x=1", frame), "frame with the store closed")
	logs := f.logs.String()
	if !strings.Contains(logs, "decks origin: find deck") || !strings.Contains(logs, "path=/") {
		t.Errorf("no log of the failure:\n%s", logs)
	}
	if strings.Contains(logs, decks.GrantParam) || strings.Contains(logs, "x=1") {
		t.Errorf("the log shows the query or Referer:\n%s", logs)
	}
}

// SC-005: the app's session cookie gives nothing on the decks origin, and
// the app refuses requests from the decks origin even with the cookie.
func TestSessionCookieGivesNoAccess(t *testing.T) {
	f := newFixture(t)
	users, err := auth.New(f.store, identity.MinCost, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ADMIN_USERNAME": "root", "ADMIN_PASSWORD": "admin-password-1"}
	root, _, err := users.Bootstrap(f.ctx, func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	d := f.publish(root, "talk", "index.html", "<p>root's talk")
	app := appserver.New(appserver.Options{Users: users, Decks: f.svc, PublicURL: appURL, DecksURL: f.url, Grants: f.grants})

	// Sign in on the app as its page does; the cookie is HttpOnly.
	req := httptest.NewRequest("POST", appURL+"/api/session", strings.NewReader(`{"username":"root","password":"admin-password-1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", appURL)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == appserver.SessionCookie {
			cookie = c
		}
	}
	if rec.Code != http.StatusNoContent || cookie == nil || !cookie.HttpOnly {
		t.Fatalf("sign-in = %d %v, want an HttpOnly session cookie", rec.Code, rec.Header().Values("Set-Cookie"))
	}
	session := &http.Cookie{Name: cookie.Name, Value: cookie.Value}

	appGet := func(path string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", appURL+path, nil)
		req.AddCookie(session)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	// The cookie works on the app origin...
	if rec := appGet("/api/me", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"root"`) {
		t.Fatalf("app GET /api/me = %d %s, want the signed-in admin", rec.Code, rec.Body)
	}
	// ...but not from the decks origin's pages.
	for _, headers := range []map[string]string{
		{"Origin": f.url},
		{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"},
		{"Origin": f.url, "Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"},
	} {
		for _, p := range []string{"/api/me", "/api/decks", "/api/decks/" + d.ID} {
			if rec := appGet(p, headers); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "root") {
				t.Errorf("app GET %s with the cookie and %v = %d %s, want 403", p, headers, rec.Code, rec.Body)
			}
		}
	}

	// On the decks origin the session cookie opens nothing, and nothing
	// the app serves is reachable through it.
	c := &http.Client{}
	for _, tt := range []struct{ method, path string }{
		{"GET", "/"},
		{"GET", "/index.html"},
		{"GET", "/api/me"},
		{"GET", "/api/decks/" + d.ID},
		{"POST", "/api/admin/users"},
		{"DELETE", "/api/session"},
		{"GET", "/healthz"},
	} {
		req, _ := http.NewRequest(tt.method, f.url+tt.path, nil)
		req.AddCookie(session)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		f.wantNotFound(answer{res.StatusCode, res.Header, string(b)}, tt.method+" "+tt.path+" with the session cookie")
	}
	// The session is still live: the decks origin did not touch it.
	if _, err := users.Authenticate(f.ctx, cookie.Value); err != nil {
		t.Errorf("session after the decks origin requests: %v", err)
	}
}

// Signing out of the app ends the decks the browser opened while signed in:
// the next request of their frames, and one without a key, is the 404, so
// whoever uses the browser next sees none of them.
func TestSignOutEndsTheFrames(t *testing.T) {
	f := newFixture(t)
	users, err := auth.New(f.store, identity.MinCost, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	alice, err := users.CreateUser(f.ctx, identity.User{Role: identity.RoleAdmin}, "alice", "alice-password-1", identity.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	d := f.publish(alice, "secret", "index.html", "<p>alice's secret", "notes.txt", "notes")
	app := appserver.New(appserver.Options{Users: users, Decks: f.svc, PublicURL: appURL, DecksURL: f.url, Grants: f.grants})
	call := func(method, path, body string, session *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, appURL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", appURL)
		if session != nil {
			req.AddCookie(session)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	signIn := func(previous *http.Cookie) *http.Cookie {
		t.Helper()
		rec := call("POST", "/api/session", `{"username":"alice","password":"alice-password-1"}`, previous)
		for _, c := range rec.Result().Cookies() {
			if c.Name == appserver.SessionCookie {
				return &http.Cookie{Name: c.Name, Value: c.Value}
			}
		}
		t.Fatalf("sign-in = %d, want a session cookie", rec.Code)
		return nil
	}
	frame := func(session *http.Cookie) string {
		t.Helper()
		var deck struct{ FrameURL string }
		if rec := call("GET", "/api/decks/"+d.ID, "", session); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &deck) != nil {
			t.Fatalf("GET deck = %d %s", rec.Code, rec.Body)
		}
		return deck.FrameURL
	}
	c := browser(t)
	first := signIn(nil)
	firstFrame := frame(first)
	f.want(f.get(c, firstFrame, ""), "the frame signed in", "<p>alice's secret")
	f.want(f.get(c, "/notes.txt", ""), "a file without a key signed in", "notes")
	// Signing in again in the same browser ends the first session.
	second := signIn(first)
	f.wantNotFound(f.get(c, firstFrame, ""), "the first session's frame after signing in again")
	secondFrame := frame(second)
	f.want(f.get(c, secondFrame, ""), "the second session's frame", "<p>alice's secret")
	if rec := call("DELETE", "/api/session", "", second); rec.Code != http.StatusNoContent {
		t.Fatalf("sign-out = %d %s", rec.Code, rec.Body)
	}
	f.wantNotFound(f.get(c, secondFrame, ""), "the frame after sign-out")
	f.wantNotFound(f.get(c, "/", ""), "/ after sign-out")
	f.wantNotFound(f.get(c, "/notes.txt", secondFrame), "a file of the frame after sign-out")
	// The first session's grant, still live, names another viewer than the
	// cookie: refused, it ends the cookie, as any such grant does.
	f.wantEnding(f.get(c, firstFrame, ""), "the first frame after sign-out")
}

// A deck opened from another user's link in the same browser drops the
// decks opened before it, so its script cannot fetch their files.
func TestOneUserPerBrowser(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	secret := f.publish(alice, "secret", "index.html", "<p>secret", "secret.txt", "alice's")
	lure := f.publish(bob, "lure", "index.html", "<p>lure")
	c := browser(t)
	aliceFrame := f.frame(secret, alice)
	f.want(f.get(c, aliceFrame, ""), "alice's frame", "<p>secret")
	f.want(f.get(c, f.frame(lure, bob), ""), "bob's link in alice's browser", "<p>lure")
	f.wantNotFound(f.get(c, "/secret.txt", ""), "alice's file without a key after bob's deck")
	f.want(f.get(c, "/", ""), "/ after bob's deck", "<p>lure")
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	f.wantNotFound(f.get(c, "/secret.txt", aliceFrame), "alice's file from her expired frame after bob's deck")
}

// A deck opened again gets a new grant; the frame opened first keeps
// working on the new entry after its own grant expired.
func TestDeckOpenedTwice(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	d := f.publish(alice, "talk", "index.html", "<p>talk", "notes.txt", "notes")
	c := browser(t)
	first := f.frame(d, alice)
	f.want(f.get(c, first, ""), "first frame", "<p>talk")
	// Reopened just before the first entry expires, the deck's entry is
	// renewed, and the first frame keeps working on it.
	f.now = f.now.Add(decks.EntryTTL - 30*time.Second)
	second := f.frame(d, alice)
	a := f.get(c, second, "")
	f.want(a, "second frame", "<p>talk")
	if a.header.Get("Set-Cookie") == "" {
		t.Error("the second frame did not renew the entry")
	}
	if a := f.get(c, "/notes.txt", second); a.header.Get("Set-Cookie") != "" {
		t.Error("an asset of the second frame set the cookie again")
	}
	f.now = f.now.Add(decks.GrantTTL)
	f.want(f.get(c, "/notes.txt", first), "notes.txt from the first frame", "notes")
	f.want(f.get(c, "/notes.txt", second), "notes.txt from the second frame", "notes")
}

// group creates a group with the members.
func (f *fixture) group(name string, members ...identity.User) identity.Group {
	f.t.Helper()
	g, err := f.store.CreateGroup(f.ctx, name)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, u := range members {
		if err := f.store.AddMember(f.ctx, g.ID, u.ID); err != nil {
			f.t.Fatal(err)
		}
	}
	return g
}

func (f *fixture) visibility(owner identity.User, d decks.Deck, v decks.Visibility, groups ...int64) {
	f.t.Helper()
	if err := f.svc.SetVisibility(f.ctx, owner, d.ID, v, groups); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) link(owner identity.User, d decks.Deck, ttl time.Duration) decks.ShareLink {
	f.t.Helper()
	l, _, err := f.svc.CreateLink(f.ctx, owner, d.ID, ttl, decks.LinkPin{})
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

// Every viewer the one rule lets in opens the deck on the decks origin, and
// no one else; a refusal is the same 404 as a deck that does not exist.
func TestViewersBySeeingRule(t *testing.T) {
	f := newFixture(t)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	team := f.group("team", alice, bob)
	d := f.publish(alice, "plans", "index.html", "<p>plans", "notes.txt", "notes")
	l := f.link(alice, d, decks.MinLinkTTL)
	owner := func(g decks.Grant) decks.Grant { g.DeckID, g.Version, g.OwnerID = d.ID, 1, alice.ID; return g }
	viewers := map[string]decks.Grant{
		"owner":       owner(decks.Grant{UserID: alice.ID}),
		"member":      owner(decks.Grant{UserID: bob.ID}),
		"non-member":  owner(decks.Grant{UserID: carol.ID}),
		"signed out":  owner(decks.Grant{}),
		"link holder": owner(decks.Grant{LinkID: l.ID}),
	}
	missing := f.get(browser(t), f.grant(decks.Grant{DeckID: "missing", Version: 1, OwnerID: alice.ID, UserID: alice.ID}), "")
	f.wantNotFound(missing, "a missing deck")
	for _, tt := range []struct {
		v    decks.Visibility
		in   []string
		args []int64
	}{
		{decks.VisibilityPrivate, []string{"owner", "link holder"}, nil},
		{decks.VisibilityGroups, []string{"owner", "member", "link holder"}, []int64{team.ID}},
		{decks.VisibilitySignedIn, []string{"owner", "member", "non-member", "link holder"}, nil},
		{decks.VisibilityPublic, []string{"owner", "member", "non-member", "signed out", "link holder"}, nil},
	} {
		f.visibility(alice, d, tt.v, tt.args...)
		for who, g := range viewers {
			c := browser(t)
			a := f.get(c, f.grant(g), "")
			if slices.Contains(tt.in, who) {
				f.want(a, string(tt.v)+": "+who, "<p>plans")
				f.want(f.get(c, "/notes.txt", ""), string(tt.v)+": "+who+" notes.txt", "notes")
				continue
			}
			f.wantNotFound(a, string(tt.v)+": "+who)
			if a.body != missing.body || a.status != missing.status {
				t.Errorf("%s: %s gets %d %q, a missing deck %d %q", tt.v, who, a.status, a.body, missing.status, missing.body)
			}
		}
	}
}

// What the one rule takes away refuses the very next request, with the 404
// of a missing deck, also for an entry already in the cookie.
func TestRefusedOnTheNextRequest(t *testing.T) {
	for _, tt := range []struct {
		name string
		// open returns the grant of the viewer; take then takes the deck
		// away from it.
		open func(f *fixture, owner, member identity.User, d decks.Deck, team identity.Group) (decks.Grant, func())
	}{
		{"revoked link", func(f *fixture, owner, _ identity.User, d decks.Deck, _ identity.Group) (decks.Grant, func()) {
			l := f.link(owner, d, decks.MinLinkTTL)
			return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID, LinkID: l.ID}, func() {
				if err := f.svc.RevokeLink(f.ctx, owner, d.ID, l.ID); err != nil {
					f.t.Fatal(err)
				}
			}
		}},
		{"expired link", func(f *fixture, owner, _ identity.User, d decks.Deck, _ identity.Group) (decks.Grant, func()) {
			// The link outlives the grant's exchange by 10 minutes; its
			// entry lasts EntryTTL from then.
			l := f.link(owner, d, decks.MinLinkTTL)
			f.now = f.now.Add(decks.MinLinkTTL - 10*time.Minute)
			return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID, LinkID: l.ID}, func() { f.now = f.now.Add(10 * time.Minute) }
		}},
		{"visibility narrowed", func(f *fixture, owner, member identity.User, d decks.Deck, _ identity.Group) (decks.Grant, func()) {
			f.visibility(owner, d, decks.VisibilitySignedIn)
			return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID, UserID: member.ID}, func() { f.visibility(owner, d, decks.VisibilityPrivate) }
		}},
		{"public to signed_in", func(f *fixture, owner, _ identity.User, d decks.Deck, _ identity.Group) (decks.Grant, func()) {
			f.visibility(owner, d, decks.VisibilityPublic)
			return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID}, func() { f.visibility(owner, d, decks.VisibilitySignedIn) }
		}},
		{"member removed", func(f *fixture, owner, member identity.User, d decks.Deck, team identity.Group) (decks.Grant, func()) {
			f.visibility(owner, d, decks.VisibilityGroups, team.ID)
			return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID, UserID: member.ID}, func() {
				if err := f.store.RemoveMember(f.ctx, team.ID, member.ID); err != nil {
					f.t.Fatal(err)
				}
			}
		}},
		{"viewer deleted", func(f *fixture, owner, member identity.User, d decks.Deck, _ identity.Group) (decks.Grant, func()) {
			f.visibility(owner, d, decks.VisibilitySignedIn)
			return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID, UserID: member.ID}, func() {
				if err := f.store.DeleteUser(f.ctx, member.ID); err != nil {
					f.t.Fatal(err)
				}
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			alice, bob := f.user("alice"), f.user("bob")
			team := f.group("team", alice, bob)
			d := f.publish(alice, "plans", "index.html", "<p>plans", "notes.txt", "notes")
			g, take := tt.open(f, alice, bob, d, team)
			c := browser(t)
			frame := f.grant(g)
			f.want(f.get(c, frame, ""), "the frame", "<p>plans")
			f.want(f.get(c, "/notes.txt", frame), "notes.txt from the frame", "notes")
			take()
			f.wantNotFound(f.get(c, frame, ""), "the frame on the next request")
			f.wantNotFound(f.get(c, "/notes.txt", frame), "notes.txt from the frame")
			f.wantNotFound(f.get(c, "/notes.txt", ""), "notes.txt without a key")
			f.wantNotFound(f.get(browser(t), f.grant(g), ""), "a fresh grant of the viewer")
		})
	}
}

// Cookie entries and grants without the deck's owner, as made before grants
// named one, open nothing; nor does a grant naming another owner.
func TestGrantWithoutOwnerIsRefused(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	d := f.publish(alice, "talk", "index.html", "<p>talk")
	f.visibility(alice, d, decks.VisibilityPublic)
	old := decks.Grant{DeckID: d.ID, Version: 1, UserID: alice.ID, Expires: f.now.Add(decks.EntryTTL).UnixMilli(), Nonce: bytes.Repeat([]byte{1}, 16)}
	req, _ := http.NewRequest("GET", f.url+"/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: f.grants.Cookie([]decks.Grant{old})})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	f.wantNotFound(answer{res.StatusCode, res.Header, string(b)}, "a cookie entry without an owner")
	f.wantNotFound(f.get(browser(t), f.grant(decks.Grant{DeckID: d.ID, Version: 1, UserID: alice.ID}), ""), "a grant without an owner")
	f.wantNotFound(f.get(browser(t), f.grant(decks.Grant{DeckID: d.ID, Version: 1, OwnerID: bob.ID, UserID: alice.ID}), ""), "a grant naming another owner")
	f.want(f.get(browser(t), f.frame(d, alice), ""), "the owner's frame", "<p>talk")
}

// A live grant of another viewer or owner ends the cookie's entries even
// when its deck is refused, as it would when its deck opens, so the decks
// of the viewer who was there before do not stay open. The answer is the
// same for a missing deck: it is decided from the grant and the cookie
// alone. A refused grant of the same viewer, and an expired one (a stale
// frame), leave the cookie as it was.
func TestRefusedGrantOfAnotherViewer(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	secret := f.publish(alice, "secret", "index.html", "<p>secret", "secret.txt", "alice's")
	lure := f.publish(bob, "lure", "index.html", "<p>lure", "lure.txt", "bob's")
	l := f.link(bob, lure, decks.MinLinkTTL)
	revokedKey := f.grants.Issue(decks.Grant{DeckID: lure.ID, Version: 1, OwnerID: bob.ID, LinkID: l.ID})
	revoked := f.url + "/?" + decks.GrantParam + "=" + revokedKey
	if err := f.svc.RevokeLink(f.ctx, bob, lure.ID, l.ID); err != nil {
		t.Fatal(err)
	}
	opened := func() *http.Client {
		c := browser(t)
		f.want(f.get(c, f.frame(secret, alice), ""), "alice's frame", "<p>secret")
		return c
	}

	c := opened()
	ending := f.get(c, revoked, "")
	f.wantEnding(ending, "a revoked link's grant")
	f.wantNotFound(f.get(c, "/secret.txt", ""), "alice's file without a key after it")
	f.wantNotFound(f.get(c, "/lure.txt", revoked), "the revoked deck's file")

	// The same answer for a missing deck, and from an asset's Referer.
	missing := f.grant(decks.Grant{DeckID: "missing", Version: 1, OwnerID: bob.ID, LinkID: l.ID})
	if a := f.get(opened(), missing, ""); a.status != ending.status || a.body != ending.body ||
		strings.Join(a.header.Values("Set-Cookie"), "\n") != strings.Join(ending.header.Values("Set-Cookie"), "\n") {
		t.Errorf("a missing deck's grant = %d %v, the revoked link's %d %v", a.status, a.header, ending.status, ending.header)
	}
	c = opened()
	f.wantEnding(f.get(c, "/lure.txt", revoked), "the revoked deck's file from its frame")
	f.wantNotFound(f.get(c, "/secret.txt", ""), "alice's file after the revoked frame's asset")

	// A refused grant of the same viewer and owner keeps the cookie.
	c = opened()
	f.wantNotFound(f.get(c, f.grant(decks.Grant{DeckID: "missing", Version: 1, OwnerID: alice.ID, UserID: alice.ID}), ""), "alice's grant of a missing deck")
	f.want(f.get(c, "/secret.txt", ""), "alice's file after it", "alice's")
	// So does an expired grant of another viewer, as from a stale frame.
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	f.wantNotFound(f.get(c, revoked, ""), "the expired revoked link's grant")
	f.want(f.get(c, "/secret.txt", ""), "alice's file after the expired grant", "alice's")
}

// One browser holds the decks of one owner: a deck of another owner, even
// one the same user may see, drops the decks opened before it, so its
// script cannot fetch their files.
func TestOneOwnerPerBrowser(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	secret := f.publish(alice, "secret", "index.html", "<p>secret", "secret.txt", "alice's")
	lure := f.publish(bob, "lure", "index.html", "<p>lure")
	f.visibility(bob, lure, decks.VisibilitySignedIn)
	c := browser(t)
	aliceFrame := f.frame(secret, alice)
	f.want(f.get(c, aliceFrame, ""), "alice's frame", "<p>secret")
	f.want(f.get(c, f.frame(lure, alice), ""), "bob's deck as alice", "<p>lure")
	f.wantNotFound(f.get(c, "/secret.txt", ""), "alice's file without a key after bob's deck")
	f.wantNotFound(f.get(c, "/secret.txt", f.url+"/"), "alice's file with a Referer without a key")
	f.want(f.get(c, "/", ""), "/ after bob's deck", "<p>lure")
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	f.wantNotFound(f.get(c, "/secret.txt", aliceFrame), "alice's file from her expired frame after bob's deck")

	// Another deck of the same owner opened through a link is another
	// viewer: it replaces alice's entry of bob's deck.
	more := f.publish(bob, "more", "index.html", "<p>more", "more.txt", "more")
	l := f.link(bob, more, decks.MinLinkTTL)
	f.want(f.get(c, f.grant(decks.Grant{DeckID: more.ID, Version: 1, OwnerID: bob.ID, LinkID: l.ID}), ""), "bob's linked deck", "<p>more")
	f.want(f.get(c, "/more.txt", ""), "more.txt", "more")
	f.want(f.get(c, "/", ""), "/ after the linked deck", "<p>more")
	// One viewer's two decks of one owner stay together, until a link
	// holder's deck of that owner replaces them.
	lure2 := f.publish(bob, "lure2", "index.html", "<p>lure2", "lure2.txt", "2")
	f.visibility(bob, lure2, decks.VisibilitySignedIn)
	d := browser(t)
	f.want(f.get(d, f.frame(lure, alice), ""), "lure as alice", "<p>lure")
	f.want(f.get(d, f.frame(lure2, alice), ""), "lure2 as alice", "<p>lure2")
	f.want(f.get(d, "/", ""), "/ with both of bob's decks", "<p>lure2")
	f.want(f.get(d, "/lure2.txt", ""), "lure2.txt", "2")
	l2 := f.link(bob, more, decks.MinLinkTTL)
	f.want(f.get(d, f.grant(decks.Grant{DeckID: more.ID, Version: 1, OwnerID: bob.ID, LinkID: l2.ID}), ""), "the second link", "<p>more")
	f.wantNotFound(f.get(d, "/lure2.txt", ""), "lure2.txt after a link holder's deck")
}

// A frame of version 1 keeps serving version 1's files after version 2 is
// published, also from a grant of version 1 issued after it and after its
// own grant expired.
func TestVersionFrameKeepsItsFiles(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	v1 := f.publish(alice, "talk", "index.html", "<p>v1", "assets/app.js", "v1 js", "only-v1.txt", "old")
	c := browser(t)
	frame1 := f.frame(v1, alice)
	f.want(f.get(c, frame1, ""), "v1's frame", "<p>v1")
	v2 := f.publish(alice, "talk", "index.html", "<p>v2", "assets/app.js", "v2 js")
	if v2.ID != v1.ID || v1.Version != 1 || v2.Version != 2 {
		t.Fatalf("published twice: %s v%d, %s v%d; want one deck at v1 then v2", v1.ID, v1.Version, v2.ID, v2.Version)
	}
	check := func(when string) {
		t.Helper()
		f.want(f.get(c, frame1, ""), when+": v1's frame", "<p>v1")
		f.want(f.get(c, "/assets/app.js", frame1), when+": v1's asset", "v1 js")
		f.want(f.get(c, "/only-v1.txt", frame1), when+": v1's own file", "old")
		f.want(f.get(c, "/3", frame1), when+": a page of v1", "<p>v1")
		if tag := f.get(c, "/assets/app.js", frame1).header.Get("ETag"); !strings.HasPrefix(tag, `"`+v1.ContentID+"-") {
			t.Errorf("%s: v1's asset has the ETag %s, want one of v1's content %s", when, tag, v1.ContentID)
		}
	}
	check("after v2 was published")
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	check("after v1's grant expired")
	// A new grant of version 1 still opens version 1, in a new browser too.
	fresh := browser(t)
	again := f.frame(v1, alice)
	f.want(f.get(fresh, again, ""), "a new grant of v1", "<p>v1")
	f.want(f.get(fresh, "/assets/app.js", again), "v1's asset from the new grant", "v1 js")
	// The latest version's grant opens v2.
	f.want(f.get(fresh, f.frame(v2, alice), ""), "v2's frame", "<p>v2")
}

// Versions 1 and 2 of one deck open in one browser, each frame served from
// its own version's files by its Referer.
func TestTwoVersionsInOneBrowser(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	v1 := f.publish(alice, "talk", "index.html", "<p>v1", "assets/app.js", "v1 js")
	v2 := f.publish(alice, "talk", "index.html", "<p>v2", "assets/app.js", "v2 js")
	c := browser(t)
	frame1, frame2 := f.frame(v1, alice), f.frame(v2, alice)
	f.want(f.get(c, frame1, ""), "v1's frame", "<p>v1")
	f.want(f.get(c, frame2, ""), "v2's frame", "<p>v2")
	check := func(when string) {
		t.Helper()
		f.want(f.get(c, "/assets/app.js", frame1), when+": app.js from v1's frame", "v1 js")
		f.want(f.get(c, "/assets/app.js", frame2), when+": app.js from v2's frame", "v2 js")
		f.want(f.get(c, "/2", frame1), when+": /2 from v1's frame", "<p>v1")
		f.want(f.get(c, "/2", frame2), when+": /2 from v2's frame", "<p>v2")
		// Without a key: the newest entry, v2's.
		f.want(f.get(c, "/assets/app.js", ""), when+": app.js without a Referer", "v2 js")
	}
	check("fresh")
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	check("after the grants expired")
	if t1, t2 := f.get(c, "/assets/app.js", frame1).header.Get("ETag"), f.get(c, "/assets/app.js", frame2).header.Get("ETag"); t1 == t2 {
		t.Errorf("both versions' app.js have the ETag %s", t1)
	}
}

// A grant of a version of a deck the viewer may not see gets the same 404
// as a missing deck and a missing version, and a grant or cookie entry
// without a version, as made before grants named one, opens nothing.
func TestVersionGrantsRefused(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	f.publish(alice, "talk", "index.html", "<p>v1")
	d := f.publish(alice, "talk", "index.html", "<p>v2")
	of := func(u identity.User, v int64) decks.Grant {
		return decks.Grant{DeckID: d.ID, Version: v, OwnerID: alice.ID, UserID: u.ID}
	}
	missing := f.get(browser(t), f.grant(decks.Grant{DeckID: "missing", Version: 1, OwnerID: alice.ID, UserID: bob.ID}), "")
	f.wantNotFound(missing, "a missing deck")
	for what, g := range map[string]decks.Grant{
		"bob: hidden v1":       of(bob, 1),
		"bob: hidden v2":       of(bob, 2),
		"bob: hidden v3":       of(bob, 3),
		"alice: a missing v3":  of(alice, 3),
		"alice: no version":    of(alice, 0),
		"alice: v-1":           of(alice, -1),
		"signed out: hidden":   {DeckID: d.ID, Version: 1, OwnerID: alice.ID},
		"a link of no version": {DeckID: d.ID, OwnerID: alice.ID, LinkID: 1},
	} {
		a := f.get(browser(t), f.grant(g), "")
		f.wantNotFound(a, what)
		if a.body != missing.body {
			t.Errorf("%s = %q, a missing deck %q", what, a.body, missing.body)
		}
	}
	old := decks.Grant{DeckID: d.ID, OwnerID: alice.ID, UserID: alice.ID, Expires: f.now.Add(decks.EntryTTL).UnixMilli(), Nonce: bytes.Repeat([]byte{1}, 16)}
	req, _ := http.NewRequest("GET", f.url+"/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: f.grants.Cookie([]decks.Grant{old})})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	f.wantNotFound(answer{res.StatusCode, res.Header, string(b)}, "a cookie entry without a version")
	// Seen by the rule, both versions open.
	f.visibility(alice, d, decks.VisibilitySignedIn)
	f.want(f.get(browser(t), f.grant(of(bob, 1)), ""), "bob: v1 once signed_in", "<p>v1")
	f.want(f.get(browser(t), f.grant(of(bob, 2)), ""), "bob: v2 once signed_in", "<p>v2")
}

// A rollback's version serves the files of the version it brought back,
// with the same ETags.
func TestRolledBackVersionServesItsFiles(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	v1 := f.publish(alice, "talk", "index.html", "<p>v1", "assets/app.js", "v1 js")
	f.publish(alice, "talk", "index.html", "<p>v2", "assets/app.js", "v2 js")
	v3, err := f.svc.Rollback(f.ctx, alice, v1.ID, 1)
	if err != nil || v3.Version != 3 {
		t.Fatalf("Rollback = v%d, %v; want version 3", v3.Version, err)
	}
	c := browser(t)
	frame1, frame3 := f.frame(v1, alice), f.frame(v3, alice)
	f.want(f.get(c, frame3, ""), "the rollback's frame", "<p>v1")
	f.want(f.get(c, "/assets/app.js", frame3), "the rollback's asset", "v1 js")
	f.want(f.get(c, frame1, ""), "v1's frame", "<p>v1")
	if t1, t3 := f.get(c, "/assets/app.js", frame1).header.Get("ETag"), f.get(c, "/assets/app.js", frame3).header.Get("ETag"); t1 == "" || t1 != t3 {
		t.Errorf("app.js of v1 has the ETag %q and of its rollback %q, want the same", t1, t3)
	}
}

// A link pinned to version 1 keeps serving version 1's files after version
// 2 is published, and its grant cannot open version 2; a link that follows
// the latest opens version 2.
func TestSharedLinkVersions(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	v1 := f.publish(alice, "talk", "index.html", "<p>v1", "assets/app.js", "v1 js")
	pinned := f.link(alice, v1, decks.MinLinkTTL)
	latest, _, err := f.svc.CreateLink(f.ctx, alice, v1.ID, decks.MinLinkTTL, decks.LinkPin{Latest: true})
	if err != nil {
		t.Fatal(err)
	}
	v2 := f.publish(alice, "talk", "index.html", "<p>v2", "assets/app.js", "v2 js")
	of := func(l decks.ShareLink, n int64) string {
		return f.grant(decks.Grant{DeckID: v1.ID, Version: n, OwnerID: alice.ID, LinkID: l.ID})
	}
	c := browser(t)
	frame := of(pinned, 1)
	f.want(f.get(c, frame, ""), "the pinned link's frame", "<p>v1")
	f.want(f.get(c, "/assets/app.js", frame), "the pinned link's asset", "v1 js")
	// Not with version 2's number, in the same browser or a new one.
	f.wantNotFound(f.get(c, of(pinned, 2), ""), "the pinned link's grant for v2")
	f.wantNotFound(f.get(browser(t), of(pinned, 2), ""), "the pinned link's grant for v2, new browser")
	f.want(f.get(c, "/assets/app.js", frame), "the pinned link's asset afterwards", "v1 js")

	f.want(f.get(browser(t), of(latest, int64(v2.Version)), ""), "the latest link's frame", "<p>v2")
	f.wantNotFound(f.get(browser(t), of(latest, 3), ""), "the latest link's grant for a missing v3")
}
