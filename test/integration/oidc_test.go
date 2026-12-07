//go:build integration

package integration

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	oidcClient = "slidev-spot-integration"
	oidcSecret = "integration-oidc-secret-value"
)

// fakeIdP is an in-process OpenID Connect provider: discovery, an
// authorize endpoint that approves whoever the test chose, a token endpoint
// that checks the client and PKCE, and the keys.
type fakeIdP struct {
	srv *httptest.Server
	key *rsa.PrivateKey

	mu     sync.Mutex
	user   string              // who authorize signs in
	groups map[string][]string // each user's groups claim
	codes  map[string]idpGrant
	issued []string // every code and token handed out
}

type idpGrant struct {
	user, nonce, challenge, redirect string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	i := &fakeIdP{key: key, groups: map[string][]string{}, codes: map[string]idpGrant{}}
	b64 := base64.RawURLEncoding.EncodeToString
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                i.srv.URL,
			"authorization_endpoint":                i.srv.URL + "/authorize",
			"token_endpoint":                        i.srv.URL + "/token",
			"jwks_uri":                              i.srv.URL + "/jwks",
			"token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "fake", "alg": "RS256", "use": "sig",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != oidcClient || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
			http.Error(w, "bad authorization request", http.StatusBadRequest)
			return
		}
		back, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect_uri", http.StatusBadRequest)
			return
		}
		code := "code-" + randomHex(16)
		i.mu.Lock()
		i.codes[code] = idpGrant{user: i.user, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: back.String()}
		i.issued = append(i.issued, code)
		i.mu.Unlock()
		bq := back.Query()
		bq.Set("code", code)
		bq.Set("state", q.Get("state"))
		back.RawQuery = bq.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		id, secret, _ := r.BasicAuth()
		i.mu.Lock()
		defer i.mu.Unlock()
		g, ok := i.codes[r.PostForm.Get("code")]
		delete(i.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || id != oidcClient || secret != oidcSecret || b64(sum[:]) != g.challenge || r.PostForm.Get("redirect_uri") != g.redirect {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		now := time.Now().Unix()
		hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "fake"})
		claims, _ := json.Marshal(map[string]any{
			"iss": i.srv.URL, "aud": oidcClient, "sub": "sub-" + g.user, "iat": now, "exp": now + 300,
			"nonce": g.nonce, "preferred_username": g.user, "email": g.user + "@example.com", "groups": i.groups[g.user],
		})
		in := b64(hdr) + "." + b64(claims)
		digest := sha256.Sum256([]byte(in))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		idToken, access := in+"."+b64(sig), "access-"+randomHex(16)
		i.issued = append(i.issued, idToken, access)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id_token": idToken, "access_token": access, "token_type": "Bearer", "expires_in": 300})
	})
	i.srv = httptest.NewServer(mux)
	t.Cleanup(i.srv.Close)
	return i
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (i *fakeIdP) set(user string, groups ...string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.groups[user] = groups
}

func (i *fakeIdP) signInAs(user string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.user = user
}

// product is a running bin/slidev-spot.
type product struct {
	app, decks string
	dataDir    string
	logs       *syncBuffer
	files      *deckFiles
	issuer     string
	env        []string
	stop       func(t *testing.T)
}

// startProduct runs the binary with SSO through issuer (none when issuer is
// "") and the local admin, on free ports and a fresh DATA_DIR, until the
// test ends.
func startProduct(t *testing.T, issuer string) *product {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), "data")
	files, env := newDeckFiles(t, dataDir)
	return launch(t, dataDir, files, env, issuer)
}

// restart stops p with SIGTERM, as an operator stopping the container
// does, and starts the binary again on the same DATA_DIR, database and
// deck files, on new free ports. It returns the new product.
func (p *product) restart(t *testing.T) *product {
	t.Helper()
	p.stop(t)
	return launch(t, p.dataDir, p.files, p.env, p.issuer)
}

// launch runs the binary with env (that of newDeckFiles for dataDir) as
// startProduct says, until the test ends or the product is stopped.
func launch(t *testing.T, dataDir string, files *deckFiles, env []string, issuer string) *product {
	t.Helper()
	bin, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	appPort, decksPort := freePorts(t)
	app := "http://127.0.0.1:" + strconv.Itoa(appPort)
	decks := "http://127.0.0.1:" + strconv.Itoa(decksPort)
	logs := &syncBuffer{}
	cmd := exec.Command(bin)
	cmd.Env = append(slices.Clip(env),
		"PORT="+strconv.Itoa(appPort),
		"DECKS_PORT="+strconv.Itoa(decksPort),
		"PUBLIC_URL="+app,
		"DECKS_URL="+decks,
		"ADMIN_USERNAME=admin",
		"ADMIN_PASSWORD="+adminPassword,
	)
	if issuer != "" {
		cmd.Env = append(cmd.Env,
			"OIDC_ISSUER="+issuer,
			"OIDC_CLIENT_ID="+oidcClient,
			"OIDC_CLIENT_SECRET="+oidcSecret,
		)
	}
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		<-exited
		checkNoSecrets(t, logs.String(), dataDir)
		if t.Failed() {
			t.Logf("product output:\n%s", hideSecrets(logs.String()))
		}
	})
	waitHealthy(t, &http.Client{Timeout: 5 * time.Second}, app+"/healthz", exited, &waitErr)
	stop := func(t *testing.T) {
		t.Helper()
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatalf("SIGTERM to the product: %v", err)
		}
		select {
		case <-exited:
		case <-time.After(stopTimeout):
			t.Fatalf("the product did not stop within %s of SIGTERM", stopTimeout)
		}
		if waitErr != nil {
			t.Errorf("the product exited with %v after SIGTERM, want a clean stop", waitErr)
		}
	}
	return &product{app: app, decks: decks, dataDir: dataDir, logs: logs, files: files, issuer: issuer, env: env, stop: stop}
}

// browser is a cookie-jar client that follows redirects, as a browser
// does, across the app and the provider.
func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 10 * time.Second}
}

// ssoSignIn walks start, authorize and callback in c as user and returns
// the page it ends on.
func (p *product) ssoSignIn(t *testing.T, c *http.Client, idp *fakeIdP, user, next string) *http.Response {
	t.Helper()
	idp.signInAs(user)
	res, err := c.Get(p.app + "/auth/oidc/start?" + url.Values{"next": {next}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

type apiUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Source   string `json:"source"`
}

type apiGroup struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	Source  string    `json:"source"`
	Members []apiUser `json:"members"`
}

// callAPI makes an /api request in c as the app's page would, decoding a
// JSON answer into out when it is not nil.
func (p *product) callAPI(t *testing.T, c *http.Client, method, path, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, p.app+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", p.app)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode == http.StatusOK {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
	return res.StatusCode
}

// groupsOf returns, per user, the sorted names of their groups, and every
// group's source.
func (p *product) groupsOf(t *testing.T, admin *http.Client) (map[string][]string, map[string]string) {
	t.Helper()
	var out struct {
		Groups []apiGroup `json:"groups"`
	}
	if s := p.callAPI(t, admin, "GET", "/api/admin/groups", "", &out); s != http.StatusOK {
		t.Fatalf("GET /api/admin/groups = %d", s)
	}
	members, sources := map[string][]string{}, map[string]string{}
	for _, g := range out.Groups {
		sources[g.Name] = g.Source
		for _, m := range g.Members {
			members[m.Username] = append(members[m.Username], g.Name)
		}
	}
	for _, v := range members {
		sort.Strings(v)
	}
	return members, sources
}

// SC-001, SC-002, SC-003 and SC-006 against the built binary.
func TestOIDC(t *testing.T) {
	idp := newFakeIdP(t)
	p := startProduct(t, idp.srv.URL+"/") // a trailing slash is dropped
	idp.set("aiko", "sales", "everyone")
	idp.set("ben", "engineering", "everyone")
	idp.set("chika", "everyone")

	t.Run("ready log names the issuer, not the secret", func(t *testing.T) {
		out := p.logs.String()
		if !strings.Contains(out, "oidc_issuer="+idp.srv.URL) {
			t.Errorf("the ready line does not name the issuer:\n%s", hideSecrets(out))
		}
	})

	t.Run("sign-in page says SSO is on", func(t *testing.T) {
		res, body := get(t, &http.Client{Timeout: 5 * time.Second}, p.app+"/signin", map[string]string{"Accept-Language": "ja"})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `<html lang="ja" data-sso="on"`) {
			t.Errorf("GET /signin = %d, body without data-sso:\n%s", res.StatusCode, body)
		}
	})

	browsers := map[string]*http.Client{}
	t.Run("three users sign in with their groups (SC-001)", func(t *testing.T) {
		for _, u := range []string{"aiko", "ben", "chika"} {
			c := browser(t)
			browsers[u] = c
			res := p.ssoSignIn(t, c, idp, u, "/admin")
			// A user is no admin, so the gate sends /admin on to home.
			if res.StatusCode != http.StatusOK || res.Request.URL.String() != p.app+"/" {
				t.Fatalf("%s ended on %d %s, want 200 %s/", u, res.StatusCode, res.Request.URL, p.app)
			}
			var me apiUser
			if s := p.callAPI(t, c, "GET", "/api/me", "", &me); s != http.StatusOK || me.Username != u || me.Source != "sso" || me.Role != "user" {
				t.Errorf("%s: GET /api/me = %d %+v", u, s, me)
			}
		}
	})

	admin := browser(t)
	t.Run("the local admin still signs in (SC-003)", func(t *testing.T) {
		if s := p.callAPI(t, admin, "POST", "/api/session", `{"username":"admin","password":"`+adminPassword+`"}`, nil); s != http.StatusNoContent {
			t.Fatalf("admin sign-in = %d", s)
		}
		var me apiUser
		if s := p.callAPI(t, admin, "GET", "/api/me", "", &me); s != http.StatusOK || me.Source != "local" || me.Role != "admin" {
			t.Fatalf("admin GET /api/me = %d %+v", s, me)
		}
	})

	t.Run("each user is in exactly their IdP groups", func(t *testing.T) {
		members, sources := p.groupsOf(t, admin)
		for u, want := range map[string][]string{
			"aiko":  {"everyone", "sales"},
			"ben":   {"engineering", "everyone"},
			"chika": {"everyone"},
		} {
			if !slices.Equal(members[u], want) {
				t.Errorf("%s is in %v, want %v", u, members[u], want)
			}
		}
		if len(sources) != 3 {
			t.Errorf("groups = %v, want everyone, sales and engineering", sources)
		}
		for name, src := range sources {
			if src != "idp" {
				t.Errorf("group %s has source %q, want idp", name, src)
			}
		}
		if s := p.callAPI(t, admin, "PUT", "/api/admin/groups/1/members/1", "", nil); s != http.StatusConflict {
			t.Errorf("adding the admin to an IdP group = %d, want 409", s)
		}
	})

	t.Run("membership follows the provider on the next sign-in (SC-002)", func(t *testing.T) {
		idp.set("ben", "sales")
		c := browsers["ben"]
		res := p.ssoSignIn(t, c, idp, "ben", "/decks/abc")
		if res.StatusCode != http.StatusOK || res.Request.URL.String() != p.app+"/decks/abc" {
			t.Fatalf("ben ended on %d %s, want %s/decks/abc", res.StatusCode, res.Request.URL, p.app)
		}
		members, _ := p.groupsOf(t, admin)
		if !slices.Equal(members["ben"], []string{"sales"}) {
			t.Errorf("ben is in %v, want [sales]", members["ben"])
		}
		if !slices.Equal(members["aiko"], []string{"everyone", "sales"}) {
			t.Errorf("aiko is in %v, want her groups unchanged", members["aiko"])
		}
	})

	t.Run("the log holds no code, token or secret (SC-006)", func(t *testing.T) {
		out := p.logs.String()
		idp.mu.Lock()
		secrets := append(slices.Clone(idp.issued), oidcSecret)
		idp.mu.Unlock()
		if len(secrets) < 13 { // 4 sign-ins: a code, an ID token and an access token each
			t.Fatalf("the provider issued only %d values", len(secrets)-1)
		}
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("the product output contains %q", s)
			}
		}
		if !strings.Contains(out, "path=/auth/oidc/callback") {
			t.Errorf("no request log line for the callback:\n%s", hideSecrets(out))
		}
	})

	t.Run("a failed sign-in leaves no session", func(t *testing.T) {
		c := browser(t)
		res, err := c.Get(p.app + "/auth/oidc/callback?code=made-up&state=made-up")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if got := res.Request.URL.String(); got != p.app+"/signin?error=sso_failed" || res.StatusCode != http.StatusOK {
			t.Errorf("forged callback ended on %d %s, want /signin?error=sso_failed", res.StatusCode, got)
		}
		if s := p.callAPI(t, c, "GET", "/api/me", "", nil); s != http.StatusUnauthorized {
			t.Errorf("GET /api/me after a forged callback = %d, want 401", s)
		}
	})
}

// With only OIDC_ISSUER set the product refuses to start, in one line that
// names the two missing variables and not the issuer's secret.
func TestStartWithPartialOIDC(t *testing.T) {
	bin, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	_, env := newDeckFiles(t, dataDir)
	appPort, decksPort := freePorts(t)
	cmd := exec.Command(bin)
	cmd.Env = append(env,
		"PORT="+strconv.Itoa(appPort),
		"DECKS_PORT="+strconv.Itoa(decksPort),
		"ADMIN_USERNAME=admin",
		"ADMIN_PASSWORD="+adminPassword,
		"OIDC_ISSUER=http://127.0.0.1:1",
	)
	done := make(chan struct{})
	var out []byte
	go func() { out, err = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(startTimeout):
		cmd.Process.Kill()
		<-done
		t.Fatalf("still running %s with only OIDC_ISSUER; output:\n%s", startTimeout, hideSecrets(string(out)))
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("exit = %v, want a non-zero exit code; output:\n%s", err, hideSecrets(string(out)))
	}
	checkNoSecrets(t, string(out), dataDir)
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "OIDC_CLIENT_ID") || !strings.Contains(lines[0], "OIDC_CLIENT_SECRET") {
		t.Fatalf("output is not one line naming OIDC_CLIENT_ID and OIDC_CLIENT_SECRET:\n%s", hideSecrets(string(out)))
	}
}

// SC-005 of #6: a deck shared with an IdP group follows the provider. When
// the provider drops Ben from sales, his next sign-in ends his access: the
// next API call and the next decks-origin request are refused.
func TestVisibilityFollowsIdPGroups(t *testing.T) {
	idp := newFakeIdP(t)
	p := startProduct(t, idp.srv.URL)
	idp.set("aiko", "sales")
	idp.set("ben", "sales")
	aiko, ben := browser(t), browser(t)
	for u, c := range map[string]*http.Client{"aiko": aiko, "ben": ben} {
		if res := p.ssoSignIn(t, c, idp, u, "/"); res.StatusCode != http.StatusOK || res.Request.URL.String() != p.app+"/" {
			t.Fatalf("%s ended on %d %s", u, res.StatusCode, res.Request.URL)
		}
	}
	var tok struct{ Token string }
	a := p.do(t, &client{name: "aiko", http: aiko}, "POST", p.app+"/api/tokens", []byte(`{"name":"idp-groups"}`),
		map[string]string{"Origin": p.app, "Content-Type": "application/json"})
	if a.status != http.StatusCreated || json.Unmarshal([]byte(a.body), &tok) != nil || tok.Token == "" {
		t.Fatalf("POST /api/tokens = %d %s", a.status, a.body)
	}
	bearer := map[string]string{"Authorization": "Bearer " + tok.Token}
	var mine struct{ Groups []apiGroup }
	p.sendJSON(t, bearer, "GET", "/api/me/groups", "", http.StatusOK, &mine)
	if len(mine.Groups) != 1 || mine.Groups[0].Name != "sales" || mine.Groups[0].Source != "idp" {
		t.Fatalf("aiko's groups = %+v, want the IdP's sales", mine.Groups)
	}
	id := p.publishAs(t, bearer, "pitaya")
	p.setVisibility(t, bearer, id, "groups", mine.Groups[0].ID)

	b := &client{name: "ben", http: ben}
	frame, got := p.frameOf(t, b, id)
	if frame == "" {
		t.Fatalf("ben in sales cannot open the deck: %d %s", got.status, got.body)
	}
	p.openFrame(t, b, frame, "pitaya")

	idp.set("ben", "engineering")
	if res := p.ssoSignIn(t, ben, idp, "ben", "/"); res.StatusCode != http.StatusOK || res.Request.URL.String() != p.app+"/" {
		t.Fatalf("ben's second sign-in ended on %d %s", res.StatusCode, res.Request.URL)
	}
	_, missing := p.frameOf(t, b, missingID)
	if _, got := p.frameOf(t, b, id); got.status != http.StatusNotFound || got.without(id) != missing.without(missingID) {
		t.Errorf("ben out of sales: GET /api/decks/{id} =\n%s\nwant a missing deck's answer:\n%s", got.text, missing.text)
	}
	missingFile := p.getAs(t, b, p.decks+"/zzz-missing.txt", nil)
	for _, u := range []string{p.decks + "/pitaya.txt", frame} {
		if got := p.getAs(t, b, u, map[string]string{"Referer": frame}); got.status != http.StatusNotFound || got.text != missingFile.text {
			t.Errorf("ben out of sales: decks GET %s =\n%s\nwant a missing file's answer:\n%s", u, got.text, missingFile.text)
		}
	}
}
