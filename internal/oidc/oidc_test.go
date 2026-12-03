package oidc

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testClient = "slidev-spot"
	testSecret = "client-secret-value"
	testNonce  = "nonce-123"
)

var (
	keyOnce  sync.Once
	testKeys [2]*rsa.PrivateKey
)

// rsaKeys returns two RSA keys, generated once for the whole test binary.
func rsaKeys(t *testing.T) (*rsa.PrivateKey, *rsa.PrivateKey) {
	t.Helper()
	keyOnce.Do(func() {
		for i := range testKeys {
			k, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				panic(err)
			}
			testKeys[i] = k
		}
	})
	return testKeys[0], testKeys[1]
}

// idp is an httptest identity provider.
type idp struct {
	srv        *httptest.Server
	issuer     string
	mu         sync.Mutex
	key        *rsa.PrivateKey
	kid        string
	authMethod []string // token_endpoint_auth_methods_supported
	discovery  atomic.Int32
	jwks       atomic.Int32
	tokenReq   *http.Request
	tokenForm  url.Values
	tokenCode  int
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	k, _ := rsaKeys(t)
	i := &idp{key: k, kid: "twin", tokenCode: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		i.discovery.Add(1)
		i.mu.Lock()
		defer i.mu.Unlock()
		writeJSON(w, map[string]any{
			"issuer":                                i.issuer,
			"authorization_endpoint":                i.srv.URL + "/authorize?tenant=a",
			"token_endpoint":                        i.srv.URL + "/token",
			"jwks_uri":                              i.srv.URL + "/jwks",
			"token_endpoint_auth_methods_supported": i.authMethod,
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		i.jwks.Add(1)
		i.mu.Lock()
		defer i.mu.Unlock()
		pub := i.key.PublicKey
		writeJSON(w, map[string]any{"keys": []map[string]string{
			{"kty": "EC", "kid": "other", "crv": "P-256"},
			{
				"kty": "RSA", "kid": i.kid, "alg": "RS256", "use": "sig",
				"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes()),
			},
		}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		i.mu.Lock()
		i.tokenReq, i.tokenForm = r, r.PostForm
		code := i.tokenCode
		i.mu.Unlock()
		if code != http.StatusOK {
			w.WriteHeader(code)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"code ` + r.PostForm.Get("code") + `"}`))
			return
		}
		writeJSON(w, map[string]string{"id_token": "raw." + r.PostForm.Get("code")})
	})
	i.srv = httptest.NewServer(mux)
	i.issuer = i.srv.URL
	t.Cleanup(i.srv.Close)
	return i
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func b64JSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b64(b)
}

// clock is a settable time source.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func (i *idp) provider(clk *clock) *Provider {
	return New(Config{Issuer: i.issuer, ClientID: testClient, ClientSecret: testSecret, Now: clk.now})
}

func (i *idp) claims(clk *clock) map[string]any {
	return map[string]any{
		"iss": i.issuer, "sub": "user-1", "aud": testClient,
		"exp": clk.now().Add(5 * time.Minute).Unix(), "iat": clk.now().Unix(),
		"nonce": testNonce, "email": "ann@example.com", "groups": []string{"sales", "everyone"},
	}
}

func signRS256(t *testing.T, k *rsa.PrivateKey, hdr, claims any) string {
	t.Helper()
	signed := b64JSON(t, hdr) + "." + b64JSON(t, claims)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signed + "." + b64(sig)
}

func (i *idp) sign(t *testing.T, claims any) string {
	t.Helper()
	i.mu.Lock()
	defer i.mu.Unlock()
	return signRS256(t, i.key, map[string]string{"alg": "RS256", "typ": "JWT", "kid": i.kid}, claims)
}

func newClock() *clock { return &clock{t: time.Unix(1_800_000_000, 0)} }

func TestVerifyGoodToken(t *testing.T) {
	i := newIDP(t)
	clk := newClock()
	p := i.provider(clk)
	got, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	want := Claims{Issuer: i.issuer, Subject: "user-1", Username: "ann@example.com", Groups: []string{"sales", "everyone"}}
	if got.Issuer != want.Issuer || got.Subject != want.Subject || got.Username != want.Username ||
		strings.Join(got.Groups, ",") != strings.Join(want.Groups, ",") {
		t.Fatalf("Verify() = %+v, want %+v", got, want)
	}
	// The keys are cached: a second token needs no fetch.
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); err != nil {
		t.Fatal(err)
	}
	if n := i.jwks.Load(); n != 1 {
		t.Fatalf("JWKS fetched %d times, want 1", n)
	}
	if n := i.discovery.Load(); n != 1 {
		t.Fatalf("discovery fetched %d times, want 1", n)
	}
}

func TestVerifyRejects(t *testing.T) {
	i := newIDP(t)
	_, other := rsaKeys(t)
	clk := newClock()
	good := i.sign(t, i.claims(clk))
	parts := strings.Split(good, ".")
	with := func(k string, v any) string {
		c := i.claims(clk)
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
		return i.sign(t, c)
	}
	hmacToken := func() string {
		signed := b64JSON(t, map[string]string{"alg": "HS256", "kid": "twin"}) + "." + parts[1]
		// The classic confusion: HMAC keyed with the public key.
		m := hmac.New(sha256.New, i.key.PublicKey.N.Bytes())
		m.Write([]byte(signed))
		return signed + "." + b64(m.Sum(nil))
	}
	tampered := i.claims(clk)
	tampered["sub"] = "admin"
	sig := []byte(parts[2])
	sig[10] ^= 1

	tests := []struct {
		name, token, nonce string
	}{
		{"tampered payload", parts[0] + "." + b64JSON(t, tampered) + "." + parts[2], testNonce},
		{"tampered signature", parts[0] + "." + parts[1] + "." + string(sig), testNonce},
		{"alg none", b64JSON(t, map[string]string{"alg": "none"}) + "." + parts[1] + ".", testNonce},
		{"alg none with the real signature", b64JSON(t, map[string]string{"alg": "none", "kid": "twin"}) + "." + parts[1] + "." + parts[2], testNonce},
		{"HS256", hmacToken(), testNonce},
		{"RS384 header", signRS256(t, i.key, map[string]string{"alg": "RS384", "kid": "twin"}, i.claims(clk)), testNonce},
		{"crit header", signRS256(t, i.key, map[string]any{"alg": "RS256", "kid": "twin", "crit": []string{"x"}}, i.claims(clk)), testNonce},
		{"signed by another key", signRS256(t, other, map[string]string{"alg": "RS256", "kid": "twin"}, i.claims(clk)), testNonce},
		{"unknown kid", signRS256(t, i.key, map[string]string{"alg": "RS256", "kid": "gone"}, i.claims(clk)), testNonce},
		{"wrong aud", with("aud", "someone-else"), testNonce},
		{"aud array without the client", with("aud", []string{"a", "b"}), testNonce},
		{"aud array with others and no azp", with("aud", []string{testClient, "b"}), testNonce},
		{"aud of a wrong type", with("aud", 7), testNonce},
		{"no aud", with("aud", nil), testNonce},
		{"azp of another client", with("azp", "b"), testNonce},
		{"wrong iss", with("iss", "https://evil.example.com"), testNonce},
		{"no iss", with("iss", nil), testNonce},
		{"expired", with("exp", clk.now().Add(-61*time.Second).Unix()), testNonce},
		{"no exp", with("exp", nil), testNonce},
		{"not yet valid", with("nbf", clk.now().Add(2*time.Minute).Unix()), testNonce},
		{"wrong nonce", good, "other-nonce"},
		{"no nonce in the token", with("nonce", nil), testNonce},
		{"empty expected nonce", with("nonce", ""), ""},
		{"empty sub", with("sub", ""), testNonce},
		{"two segments", parts[0] + "." + parts[1], testNonce},
		{"garbage", "a.b.c", testNonce},
		{"empty", "", testNonce},
	}
	p := i.provider(clk)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := p.Verify(context.Background(), tt.token, tt.nonce)
			if !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("Verify() error = %v, want ErrInvalidToken", err)
			}
			if tt.token != "" && strings.Contains(err.Error(), tt.token) {
				t.Fatalf("error %q contains the token", err)
			}
		})
	}
	// The clock stood still, so the first fetch also covers the refetches.
	if n := i.jwks.Load(); n != 1 {
		t.Fatalf("JWKS fetched %d times, want 1 (refetches are rate-limited)", n)
	}
}

func TestVerifyAccepts(t *testing.T) {
	i := newIDP(t)
	clk := newClock()
	p := i.provider(clk)
	with := func(kv ...any) map[string]any {
		c := i.claims(clk)
		for j := 0; j < len(kv); j += 2 {
			if kv[j+1] == nil {
				delete(c, kv[j].(string))
			} else {
				c[kv[j].(string)] = kv[j+1]
			}
		}
		return c
	}
	tests := []struct {
		name     string
		claims   map[string]any
		username string
		groups   []string
	}{
		{"aud array with azp", with("aud", []string{testClient, "api"}, "azp", testClient), "ann@example.com", []string{"sales", "everyone"}},
		{"aud array of one", with("aud", []string{testClient}), "ann@example.com", []string{"sales", "everyone"}},
		{"expired within the skew", with("exp", clk.now().Add(-59*time.Second).Unix()), "ann@example.com", []string{"sales", "everyone"}},
		{"preferred_username first", with("preferred_username", "ann"), "ann", []string{"sales", "everyone"}},
		{"sub when no name", with("email", nil), "user-1", []string{"sales", "everyone"}},
		{"groups as one string", with("groups", "sales"), "ann@example.com", []string{"sales"}},
		{"groups of another type", with("groups", map[string]any{"a": 1}), "ann@example.com", nil},
		{"groups with a non-string", with("groups", []any{"sales", 3}), "ann@example.com", nil},
		{"no groups", with("groups", nil), "ann@example.com", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := p.Verify(context.Background(), i.sign(t, tt.claims), testNonce)
			if err != nil {
				t.Fatalf("Verify() error = %v", err)
			}
			if got.Username != tt.username || strings.Join(got.Groups, ",") != strings.Join(tt.groups, ",") || (tt.groups == nil) != (got.Groups == nil) {
				t.Fatalf("Verify() = %+v, want username %q groups %q", got, tt.username, tt.groups)
			}
		})
	}
}

func TestVerifyIssuerWithTrailingSlash(t *testing.T) {
	i := newIDP(t)
	i.issuer = i.srv.URL + "/"
	clk := newClock()
	p := New(Config{Issuer: i.srv.URL, ClientID: testClient, ClientSecret: testSecret, Now: clk.now})
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
}

func TestKeyRotationUnderTheSameKid(t *testing.T) {
	i := newIDP(t)
	_, rotated := rsaKeys(t)
	clk := newClock()
	p := i.provider(clk)
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); err != nil {
		t.Fatal(err)
	}
	// The twin IdP keeps kid "twin" but makes a new key on each start.
	i.mu.Lock()
	i.key = rotated
	i.mu.Unlock()
	clk.add(31 * time.Second)
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); err != nil {
		t.Fatalf("Verify() after rotation error = %v", err)
	}
	if n := i.jwks.Load(); n != 2 {
		t.Fatalf("JWKS fetched %d times, want 2", n)
	}
}

func TestKeyRefetchIsRateLimited(t *testing.T) {
	i := newIDP(t)
	_, rotated := rsaKeys(t)
	clk := newClock()
	p := i.provider(clk)
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); err != nil {
		t.Fatal(err)
	}
	i.mu.Lock()
	i.key = rotated
	i.mu.Unlock()
	clk.add(10 * time.Second)
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verify() within 30s of the last fetch error = %v, want ErrInvalidToken", err)
	}
	if n := i.jwks.Load(); n != 1 {
		t.Fatalf("JWKS fetched %d times, want 1", n)
	}
	clk.add(25 * time.Second)
	if _, err := p.Verify(context.Background(), i.sign(t, i.claims(clk)), testNonce); err != nil {
		t.Fatalf("Verify() after 30s error = %v", err)
	}
}

// closedURL is an http URL nothing listens on.
func closedURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	u := "http://" + ln.Addr().String()
	ln.Close()
	return u
}

func TestUnreachableIDP(t *testing.T) {
	p := New(Config{Issuer: closedURL(t), ClientID: testClient, ClientSecret: testSecret})
	ctx := context.Background()
	if _, err := p.AuthCodeURL(ctx, "s", "n", "c", "http://app/cb"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("AuthCodeURL() error = %v, want ErrUnavailable", err)
	}
	if _, err := p.Exchange(ctx, "code", "v", "http://app/cb"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Exchange() error = %v, want ErrUnavailable", err)
	}
	if _, err := p.Verify(ctx, "a.b.c", "n"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Verify() error = %v, want ErrUnavailable", err)
	}
}

func TestDiscoveryIsLazyAndRetried(t *testing.T) {
	var up atomic.Bool
	i := newIDP(t)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		i.srv.Config.Handler.ServeHTTP(w, r)
	}))
	defer front.Close()
	i.issuer = front.URL
	p := New(Config{Issuer: front.URL, ClientID: testClient, ClientSecret: testSecret})
	if n := i.discovery.Load(); n != 0 {
		t.Fatalf("New() fetched discovery %d times, want 0", n)
	}
	ctx := context.Background()
	if _, err := p.AuthCodeURL(ctx, "s", "n", "c", "http://app/cb"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("AuthCodeURL() while down error = %v, want ErrUnavailable", err)
	}
	up.Store(true)
	if _, err := p.AuthCodeURL(ctx, "s", "n", "c", "http://app/cb"); err != nil {
		t.Fatalf("AuthCodeURL() after recovery error = %v", err)
	}
	if _, err := p.AuthCodeURL(ctx, "s", "n", "c", "http://app/cb"); err != nil {
		t.Fatal(err)
	}
	if n := i.discovery.Load(); n != 1 {
		t.Fatalf("discovery fetched %d times after success, want 1 (cached)", n)
	}
}

func TestDiscoveryOfAnotherIssuer(t *testing.T) {
	i := newIDP(t)
	i.issuer = "https://evil.example.com"
	p := New(Config{Issuer: i.srv.URL, ClientID: testClient, ClientSecret: testSecret})
	if _, err := p.AuthCodeURL(context.Background(), "s", "n", "c", "http://app/cb"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("AuthCodeURL() error = %v, want ErrUnavailable", err)
	}
}

func TestDiscoveryOfHTTPEndpointsForAnHTTPSIssuer(t *testing.T) {
	var issuer string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimPrefix(issuer, issuer[:len("https://")])
		writeJSON(w, map[string]any{
			"issuer": issuer, "authorization_endpoint": "https://" + host + "/authorize",
			"token_endpoint": "http://" + host + "/token", "jwks_uri": "https://" + host + "/jwks",
		})
	}))
	defer srv.Close()
	for _, iss := range []string{srv.URL, strings.Replace(srv.URL, "https:", "HTTPS:", 1)} {
		issuer = iss
		p := New(Config{Issuer: iss, ClientID: testClient, ClientSecret: testSecret, Client: srv.Client()})
		_, err := p.Exchange(context.Background(), "code", "v", "https://app/cb")
		if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "http endpoint for an https issuer") {
			t.Fatalf("issuer %s: Exchange() error = %v, want ErrUnavailable from discovery", iss, err)
		}
	}
}

// waitForFlightWaiters returns once n goroutines are parked in flight.do,
// waiting on a fetch in progress. It yields between looks at the goroutine
// stacks instead of sleeping.
func waitForFlightWaiters(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	buf := make([]byte, 1<<20)
	for {
		size := runtime.Stack(buf, true)
		if size == len(buf) {
			buf = make([]byte, 2*len(buf))
			continue
		}
		got := 0
		for _, g := range strings.Split(string(buf[:size]), "\n\n") {
			// "goroutine 7 [select]:" ... "oidc.(*flight[...]).do(", not the
			// fetch itself, which runs in do.func1.
			if strings.Contains(g, " [select") && strings.Contains(g, ".(*flight[...]).do(") {
				got++
			}
		}
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines wait in flight.do, want %d", got, n)
		}
		runtime.Gosched()
	}
}

func TestConcurrentUseSharesFetches(t *testing.T) {
	i := newIDP(t)
	release := make(chan struct{})
	arrived := make(chan struct{}, 1)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-release
		i.srv.Config.Handler.ServeHTTP(w, r)
	}))
	defer slow.Close()
	// Runs before slow.Close, which would wait for blocked handlers.
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	i.issuer = slow.URL
	clk := newClock()
	p := New(Config{Issuer: slow.URL, ClientID: testClient, ClientSecret: testSecret, Now: clk.now})

	// A waiter that gives up gets ErrUnavailable; the shared fetch goes on.
	ctx, cancel := context.WithCancel(context.Background())
	cancelled := make(chan error, 1)
	go func() {
		_, err := p.AuthCodeURL(ctx, "s", "n", "c", "http://app/cb")
		cancelled <- err
	}()
	<-arrived // the discovery fetch is in flight
	cancel()
	if err := <-cancelled; !errors.Is(err, ErrUnavailable) {
		t.Fatalf("cancelled AuthCodeURL() error = %v, want ErrUnavailable", err)
	}

	good := i.sign(t, i.claims(clk))
	unknown := signRS256(t, i.key, map[string]string{"alg": "RS256", "kid": "gone"}, i.claims(clk))
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for n := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok := good
			if n%2 == 1 {
				tok = unknown
			}
			_, err := p.Verify(context.Background(), tok, testNonce)
			if (n%2 == 0) != (err == nil) {
				errs <- err
			}
		}()
	}
	// All 40 wait on the one discovery fetch before it may end.
	waitForFlightWaiters(t, 40)
	unblock()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("Verify() error = %v", err)
	}
	if n := i.discovery.Load(); n != 1 {
		t.Errorf("discovery fetched %d times, want 1", n)
	}
	if n := i.jwks.Load(); n != 1 {
		t.Errorf("JWKS fetched %d times, want 1 (shared, then rate-limited)", n)
	}
}

func TestAuthCodeURL(t *testing.T) {
	i := newIDP(t)
	p := i.provider(newClock())
	raw, err := p.AuthCodeURL(context.Background(), "st", "no", Challenge("ver"), "http://app.example/auth/oidc/callback")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != i.srv.URL+"/authorize" {
		t.Fatalf("endpoint = %s", got)
	}
	want := map[string]string{
		"tenant": "a", "response_type": "code", "client_id": testClient,
		"redirect_uri": "http://app.example/auth/oidc/callback", "scope": "openid profile email groups",
		"state": "st", "nonce": "no", "code_challenge": Challenge("ver"), "code_challenge_method": "S256",
	}
	q := u.Query()
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if q.Has("client_secret") {
		t.Error("the authorization URL carries the client secret")
	}
}

func TestExchange(t *testing.T) {
	for _, tt := range []struct {
		name    string
		methods []string
		post    bool
	}{
		{"default is basic", nil, false},
		{"basic listed", []string{"client_secret_post", "client_secret_basic"}, false},
		{"only post", []string{"client_secret_post"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			i := newIDP(t)
			i.authMethod = tt.methods
			p := i.provider(newClock())
			tok, err := p.Exchange(context.Background(), "the-code", "the-verifier", "http://app/cb")
			if err != nil {
				t.Fatal(err)
			}
			if tok != "raw.the-code" {
				t.Fatalf("Exchange() = %q", tok)
			}
			f := i.tokenForm
			if f.Get("grant_type") != "authorization_code" || f.Get("code") != "the-code" ||
				f.Get("code_verifier") != "the-verifier" || f.Get("redirect_uri") != "http://app/cb" {
				t.Fatalf("token form = %v", f)
			}
			user, pass, basic := i.tokenReq.BasicAuth()
			if tt.post {
				if basic || f.Get("client_id") != testClient || f.Get("client_secret") != testSecret {
					t.Fatalf("want client_secret_post, got basic=%v form=%v", basic, f)
				}
			} else if !basic || user != testClient || pass != testSecret || f.Has("client_secret") {
				t.Fatalf("want client_secret_basic, got basic=%v user=%q form=%v", basic, user, f)
			}
		})
	}
}

func TestExchangeRefused(t *testing.T) {
	for _, tt := range []struct {
		status int
		want   error
	}{
		{http.StatusBadRequest, ErrExchange},
		{http.StatusUnauthorized, ErrExchange},
		{http.StatusServiceUnavailable, ErrUnavailable},
	} {
		i := newIDP(t)
		i.tokenCode = tt.status
		p := i.provider(newClock())
		_, err := p.Exchange(context.Background(), "secret-code", "the-verifier", "http://app/cb")
		if !errors.Is(err, tt.want) {
			t.Fatalf("status %d: Exchange() error = %v, want %v", tt.status, err, tt.want)
		}
		for _, s := range []string{"secret-code", "the-verifier", testSecret} {
			if strings.Contains(err.Error(), s) {
				t.Fatalf("error %q contains %q", err, s)
			}
		}
	}
}

func TestPKCE(t *testing.T) {
	v := RandomString()
	if len(v) != 43 || v == RandomString() {
		t.Fatalf("RandomString() = %q", v)
	}
	// Computed independently: base64url(sha256) without padding, with
	// Python's hashlib and with openssl.
	if got := Challenge("dBjftJeZ4CVP-mA92tKwhgDrWqqwjxu8-bnqtSkRsDE"); got != "bkNHmcBudyiAtJFdh1YiMxCWTs-8dYGMuaZzk5jytg0" {
		t.Fatalf("Challenge() = %q", got)
	}
}

func TestPendingStore(t *testing.T) {
	clk := newClock()
	s := NewPendingStore(10, clk.now)
	want := Pending{Verifier: "v", Nonce: "n", Next: "/decks"}
	s.Put("state-1", "browser-1", want)

	if _, err := s.Take("unknown", "browser-1"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("Take(unknown) error = %v", err)
	}
	got, err := s.Take("state-1", "browser-1")
	if err != nil || got != want {
		t.Fatalf("Take() = %+v, %v", got, err)
	}
	if _, err := s.Take("state-1", "browser-1"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("reused state: Take() error = %v, want ErrInvalidState", err)
	}

	s.Put("state-2", "browser-1", want)
	if _, err := s.Take("state-2", "browser-2"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("other browser: Take() error = %v, want ErrInvalidState", err)
	}
	if _, err := s.Take("state-2", "browser-1"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("after a failed take: Take() error = %v, want ErrInvalidState", err)
	}

	s.Put("state-3", "browser-1", want)
	clk.add(PendingTTL)
	if _, err := s.Take("state-3", "browser-1"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("expired state: Take() error = %v, want ErrInvalidState", err)
	}
}

func TestPendingStoreIsBounded(t *testing.T) {
	clk := newClock()
	s := NewPendingStore(3, clk.now)
	// The oldest is "", a key like any other.
	for _, st := range []string{"", "b", "c"} {
		s.Put(st, "x", Pending{Next: st})
		clk.add(time.Second)
	}
	s.Put("d", "x", Pending{Next: "d"})
	if len(s.m) != 3 {
		t.Fatalf("store holds %d entries, want 3", len(s.m))
	}
	if _, err := s.Take("", "x"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("the oldest entry survived: %v", err)
	}
	for _, st := range []string{"b", "c", "d"} {
		if _, err := s.Take(st, "x"); err != nil {
			t.Fatalf("Take(%s) error = %v", st, err)
		}
	}

	// Expired entries make room before live ones are evicted.
	s.Put("e", "x", Pending{})
	s.Put("f", "x", Pending{})
	clk.add(PendingTTL)
	s.Put("g", "x", Pending{})
	s.Put("h", "x", Pending{})
	s.Put("i", "x", Pending{})
	if len(s.m) != 3 {
		t.Fatalf("store holds %d entries, want 3", len(s.m))
	}
	for _, st := range []string{"g", "h", "i"} {
		if _, err := s.Take(st, "x"); err != nil {
			t.Fatalf("Take(%s) error = %v", st, err)
		}
	}
}
