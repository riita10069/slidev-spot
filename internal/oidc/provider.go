// Package oidc is the OpenID Connect client side of single sign-on: the
// authorization code flow with PKCE, and RS256 ID token verification against
// the provider's published keys. It uses only the standard library.
package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// The error categories. Every error the package returns wraps one of them,
// and none carries a token, code or secret.
var (
	// ErrUnavailable means the provider could not be reached, answered
	// with an error, or published a configuration this client can't use.
	ErrUnavailable = errors.New("oidc: identity provider unavailable")
	// ErrExchange means the provider refused the authorization code.
	ErrExchange = errors.New("oidc: code exchange refused")
	// ErrInvalidToken means the ID token failed verification.
	ErrInvalidToken = errors.New("oidc: invalid ID token")
	// ErrInvalidState means the sign-in state is unknown, used, expired or
	// bound to another browser.
	ErrInvalidState = errors.New("oidc: invalid sign-in state")
)

// Scope is what the app asks the provider for.
const Scope = "openid profile email groups"

const (
	httpTimeout   = 10 * time.Second
	maxBody       = 1 << 20
	keyRefetchGap = 30 * time.Second
)

// Config names the provider and this app's client at it.
type Config struct {
	Issuer       string // without a trailing slash
	ClientID     string
	ClientSecret string
	// Client and Now are for tests; nil means a client with a 10s timeout
	// and time.Now.
	Client *http.Client
	Now    func() time.Time
}

// Provider talks to one OpenID Connect provider. It fetches the discovery
// document and the keys lazily, so a provider that is down never stops the
// server; a failed fetch is retried on the next use.
type Provider struct {
	cfg    Config
	client *http.Client
	now    func() time.Time

	discovery flight[discovery]
	jwks      flight[[]key]

	mu        sync.Mutex
	doc       *discovery // nil until the first successful fetch
	keys      []key
	haveKeys  bool
	keysTried time.Time // last JWKS fetch attempt
}

type discovery struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	JWKSURI               string   `json:"jwks_uri"`
	TokenAuthMethods      []string `json:"token_endpoint_auth_methods_supported"`
}

// New returns a Provider for cfg. It makes no request.
func New(cfg Config) *Provider {
	cfg.Issuer = strings.TrimRight(cfg.Issuer, "/")
	p := &Provider{cfg: cfg, client: cfg.Client, now: cfg.Now}
	if p.client == nil {
		p.client = &http.Client{Timeout: httpTimeout}
	}
	if p.now == nil {
		p.now = time.Now
	}
	return p
}

// Issuer returns the issuer that ID tokens must name.
func (p *Provider) Issuer() string { return p.cfg.Issuer }

// AuthCodeURL returns the provider's authorization URL for a code flow with
// PKCE (S256) that comes back to redirectURI.
func (p *Provider) AuthCodeURL(ctx context.Context, state, nonce, codeChallenge, redirectURI string) (string, error) {
	d, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(d.AuthorizationEndpoint) // checked in fetchDiscovery
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", Scope)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Exchange trades an authorization code and its PKCE verifier for the raw
// ID token.
func (p *Provider) Exchange(ctx context.Context, code, verifier, redirectURI string) (string, error) {
	d, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	post := !slices.Contains(d.TokenAuthMethods, "client_secret_basic") &&
		slices.Contains(d.TokenAuthMethods, "client_secret_post")
	if post {
		form.Set("client_id", p.cfg.ClientID)
		form.Set("client_secret", p.cfg.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: token request: %v", ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if !post {
		// RFC 6749 2.3.1: both parts are form-encoded before Basic.
		req.SetBasicAuth(url.QueryEscape(p.cfg.ClientID), url.QueryEscape(p.cfg.ClientSecret))
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: token endpoint unreachable", ErrUnavailable)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", fmt.Errorf("%w: token response unreadable", ErrUnavailable)
	}
	switch {
	case resp.StatusCode >= 500:
		return "", fmt.Errorf("%w: token endpoint answered %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("%w: token endpoint answered %d", ErrExchange, resp.StatusCode)
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.IDToken == "" {
		return "", fmt.Errorf("%w: token response has no id_token", ErrExchange)
	}
	return tok.IDToken, nil
}

// discover returns the discovery document, fetching it on first use and
// again after a failure.
func (p *Provider) discover(ctx context.Context) (*discovery, error) {
	p.mu.Lock()
	d := p.doc
	p.mu.Unlock()
	if d != nil {
		return d, nil
	}
	// The one in-flight fetch fills the cache itself, before its waiters wake. A
	// caller racing its end may still start one extra fetch, which is
	// harmless.
	got, err := p.discovery.do(ctx, func(ctx context.Context) (discovery, error) {
		d, err := p.fetchDiscovery(ctx)
		if err == nil {
			p.mu.Lock()
			p.doc = &d
			p.mu.Unlock()
		}
		return d, err
	})
	if err != nil {
		return nil, err
	}
	return &got, nil
}

func (p *Provider) fetchDiscovery(ctx context.Context) (discovery, error) {
	var d discovery
	if err := p.getJSON(ctx, p.cfg.Issuer+"/.well-known/openid-configuration", &d); err != nil {
		return discovery{}, fmt.Errorf("%w: discovery: %v", ErrUnavailable, err)
	}
	// The issuer must be the configured one; some providers end it with a
	// slash, which the configuration drops.
	if strings.TrimRight(d.Issuer, "/") != p.cfg.Issuer {
		return discovery{}, fmt.Errorf("%w: discovery names another issuer", ErrUnavailable)
	}
	// An https issuer keeps the secret and the code off plain http.
	iu, err := url.Parse(p.cfg.Issuer)
	secure := err == nil && iu.Scheme == "https" // Parse lowercases the scheme
	for _, e := range []string{d.AuthorizationEndpoint, d.TokenEndpoint, d.JWKSURI} {
		u, err := url.Parse(e)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return discovery{}, fmt.Errorf("%w: discovery lacks an absolute endpoint", ErrUnavailable)
		}
		if secure && u.Scheme != "https" {
			return discovery{}, fmt.Errorf("%w: discovery names an http endpoint for an https issuer", ErrUnavailable)
		}
	}
	return d, nil
}

// getJSON GETs u and decodes a 200 JSON answer into v. Its errors name the
// status or the failure, not the body.
func (p *Provider) getJSON(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return errors.New("malformed JSON")
	}
	return nil
}

// flight lets concurrent callers wait on one in-progress fetch, so a slow
// provider costs one timeout rather than one per waiting request.
type flight[T any] struct {
	mu   sync.Mutex
	call *call[T]
}

type call[T any] struct {
	done chan struct{}
	v    T
	err  error
}

func (f *flight[T]) do(ctx context.Context, fn func(context.Context) (T, error)) (T, error) {
	f.mu.Lock()
	c := f.call
	if c == nil {
		c = &call[T]{done: make(chan struct{})}
		f.call = c
		// The fetch outlives the first caller's cancellation, since others
		// may wait on it; the client timeout bounds it.
		go func() {
			c.v, c.err = fn(context.WithoutCancel(ctx))
			f.mu.Lock()
			f.call = nil
			f.mu.Unlock()
			close(c.done)
		}()
	}
	f.mu.Unlock()
	select {
	case <-c.done:
		return c.v, c.err
	case <-ctx.Done():
		var zero T
		return zero, fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
	}
}
