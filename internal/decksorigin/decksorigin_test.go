package decksorigin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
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
	var h http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	h = New(Options{
		Decks:     store,
		Files:     storage,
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

// frame is the frame URL the app gives the user for the deck.
func (f *fixture) frame(d decks.Deck, u identity.User) string {
	return f.url + "/?" + decks.GrantParam + "=" + f.grants.Issue(d.ID, u.ID)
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
			"a grant naming bob":               f.get(c, misissued, ""),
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
	h := New(Options{Decks: f.store, Files: f.storage, Grants: f.grants, DecksURL: "https://decks.example.com", PublicURL: "https://spot.example.com"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "https://decks.example.com/?"+decks.GrantParam+"="+f.grants.Issue(d.ID, alice.ID), nil))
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
