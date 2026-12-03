package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// Scope is the only scope: the decks the user may see, and setting the
// visibility of the user's own decks.
const Scope = "decks"

// Prefixes of the raw tokens and secrets, so a leaked one is easy to
// recognise and never mistaken for another kind.
const (
	AccessTokenPrefix  = "ssa_"
	RefreshTokenPrefix = "ssr_"
	ClientSecretPrefix = "sss_"
)

// Lifetimes.
const (
	CodeTTL         = 10 * time.Minute
	AccessTokenTTL  = time.Hour
	RefreshTokenTTL = 30 * 24 * time.Hour
	// UnusedClientTTL: a client that no user has a consent of is removed
	// by DeleteExpired once it registered more than this long ago, also
	// right after its last consent is revoked. The time counts from the
	// registration only. Registration needs no sign-in, so such clients
	// must not pile up.
	UnusedClientTTL = 24 * time.Hour
)

// The kinds of a stored token.
const (
	KindAccess  = "access"
	KindRefresh = "refresh"
)

// Consent is a user's approval of a client.
type Consent struct {
	ClientID   string
	ClientName string
	ApprovedAt time.Time
}

// Code is a stored authorization code (without the code itself).
type Code struct {
	ClientID      string
	UserID        int64
	RedirectURI   string
	CodeChallenge string
	Scope         string
	Audience      []string
	ExpiresAt     time.Time
}

// Token is a stored access or refresh token (without the token itself).
type Token struct {
	Kind      string
	ClientID  string
	UserID    int64
	Scope     string
	Audience  []string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Repository keeps the clients, consents, codes and tokens. Codes and
// tokens are keyed by their SHA-256 hex digest. A consent that goes,
// also with its user or client, takes its codes and tokens with it.
type Repository interface {
	// CreateClient stores c with the digest of its secret ("" for a public
	// client).
	CreateClient(ctx context.Context, c Client, secretHash string) error
	// GetClient returns the client of the id and the digest of its secret;
	// identity.ErrNotFound when there is none.
	GetClient(ctx context.Context, id string) (Client, string, error)
	// UpsertConsent records that the user approved the client at at;
	// identity.ErrNotFound when the user or the client is missing.
	UpsertConsent(ctx context.Context, userID int64, clientID string, at time.Time) error
	// ListConsents returns the user's consents, the latest approved first.
	ListConsents(ctx context.Context, userID int64) ([]Consent, error)
	// DeleteConsent removes the user's consent of the client;
	// identity.ErrNotFound when there is none.
	DeleteConsent(ctx context.Context, userID int64, clientID string) error
	// CreateCode stores c by the digest of the code; identity.ErrNotFound
	// when the user has no consent of c's client.
	CreateCode(ctx context.Context, c Code, codeHash string) error
	// TakeCode deletes the code of the digest and returns it, in one step,
	// so a code is used at most once; identity.ErrNotFound when there is
	// none.
	TakeCode(ctx context.Context, codeHash string) (Code, error)
	// CreateTokens stores the tokens, keyed by the digests in hashes, in
	// one step; identity.ErrNotFound when a token's user has no consent of
	// its client.
	CreateTokens(ctx context.Context, tokens []Token, hashes []string) error
	// RotateRefreshToken, in one transaction, deletes the client's refresh
	// token of oldHash that expires after now and stores the tokens as
	// CreateTokens does. When there is no such token it is
	// identity.ErrNotFound and nothing changes, and when the tokens cannot
	// be stored the old one stays.
	RotateRefreshToken(ctx context.Context, oldHash, clientID string, now time.Time, tokens []Token, hashes []string) error
	// GetToken returns the token of the digest; identity.ErrNotFound when
	// there is none.
	GetToken(ctx context.Context, tokenHash string) (Token, error)
	// DeleteExpired removes the codes and tokens that expired at or before
	// now and the clients without a consent created at or before
	// clientsBefore, and returns how many rows it removed.
	DeleteExpired(ctx context.Context, now, clientsBefore time.Time) (int64, error)
}

// Service is the authorization server's logic.
type Service struct {
	repo      Repository
	now       func() time.Time
	resources []string
}

// New returns a Service for the server at publicURL, which keeps its rows
// in repo and reads the time from now.
func New(repo Repository, publicURL string, now func() time.Time) *Service {
	base := strings.TrimRight(publicURL, "/")
	return &Service{repo: repo, now: now, resources: []string{base + "/mcp", base + "/api"}}
}

// MCPResource is the resource of the MCP server, PUBLIC_URL + "/mcp".
func (s *Service) MCPResource() string { return s.resources[0] }

// APIResource is the resource of the deck API, PUBLIC_URL + "/api".
func (s *Service) APIResource() string { return s.resources[1] }

// Audience returns the resources a token asked for with the resource
// parameters is for: both without any, otherwise the ones given, each of
// which must be MCPResource or APIResource (one trailing slash ignored),
// or it is ErrInvalidTarget.
func (s *Service) Audience(resources []string) ([]string, error) {
	if len(resources) == 0 {
		return slices.Clone(s.resources), nil
	}
	var aud []string
	for _, want := range s.resources {
		for _, r := range resources {
			if r == want || r == want+"/" {
				aud = append(aud, want)
				break
			}
		}
	}
	for _, r := range resources {
		if !slices.Contains(aud, strings.TrimSuffix(r, "/")) {
			return nil, ErrInvalidTarget
		}
	}
	return aud, nil
}

// NormalizeScope returns the scope of a request: "decks" when it is empty
// or names only decks, and ErrInvalidScope otherwise.
func NormalizeScope(scope string) (string, error) {
	for _, s := range strings.Fields(scope) {
		if s != Scope {
			return "", ErrInvalidScope
		}
	}
	return Scope, nil
}

// random returns base64url of n random bytes.
func random(n int) string {
	b := make([]byte, n)
	rand.Read(b) // crypto/rand.Read never returns an error
	return base64.RawURLEncoding.EncodeToString(b)
}

// Hash returns the SHA-256 hex digest of a raw code, token or secret, the
// only form of it that is stored.
func Hash(raw string) string { return identity.HashAPIToken(raw) }

// RegisterClient registers the client m describes (RFC 7591) and returns
// it with its raw secret, which is not kept anywhere, for a confidential
// client, and "" for a public one.
func (s *Service) RegisterClient(ctx context.Context, m Metadata) (Client, string, error) {
	c, err := m.validate()
	if err != nil {
		return Client{}, "", err
	}
	c.ID = random(16)
	c.CreatedAt = s.now().UTC().Truncate(time.Millisecond)
	secret, digest := "", ""
	if c.AuthMethod != AuthNone {
		secret = ClientSecretPrefix + random(32)
		digest = Hash(secret)
	}
	if err := s.repo.CreateClient(ctx, c, digest); err != nil {
		return Client{}, "", err
	}
	return c, secret, nil
}

// Client returns the client of the id; ErrInvalidClient when there is
// none.
func (s *Service) Client(ctx context.Context, id string) (Client, error) {
	c, _, err := s.repo.GetClient(ctx, id)
	if errors.Is(err, identity.ErrNotFound) {
		return Client{}, ErrInvalidClient
	}
	return c, err
}

// ClientAuth is what a client presented at the token endpoint: its ID and,
// for a confidential client, its secret, from the form or the
// Authorization header.
type ClientAuth struct {
	ID     string
	Secret string
}

// authenticate returns the client a proves to be: a public client must
// send no secret, a confidential one its own. Anything else is
// ErrInvalidClient.
func (s *Service) authenticate(ctx context.Context, a ClientAuth) (Client, error) {
	c, digest, err := s.repo.GetClient(ctx, a.ID)
	if errors.Is(err, identity.ErrNotFound) {
		return Client{}, ErrInvalidClient
	}
	if err != nil {
		return Client{}, err
	}
	if c.AuthMethod == AuthNone {
		if a.Secret != "" {
			return Client{}, ErrInvalidClient
		}
		return c, nil
	}
	if a.Secret == "" || subtle.ConstantTimeCompare([]byte(Hash(a.Secret)), []byte(digest)) != 1 {
		return Client{}, ErrInvalidClient
	}
	return c, nil
}

// Approve records that the user approved the client, or renews the
// approval. A missing user or client is identity.ErrNotFound.
func (s *Service) Approve(ctx context.Context, userID int64, clientID string) error {
	return s.repo.UpsertConsent(ctx, userID, clientID, s.now())
}

// ListConsents returns the clients the user approved, the latest first.
func (s *Service) ListConsents(ctx context.Context, userID int64) ([]Consent, error) {
	return s.repo.ListConsents(ctx, userID)
}

// RevokeConsent removes the user's approval of the client, with every code
// and token it gave, which stop working at once. A consent the user does
// not have is identity.ErrNotFound.
func (s *Service) RevokeConsent(ctx context.Context, userID int64, clientID string) error {
	return s.repo.DeleteConsent(ctx, userID, clientID)
}

// CodeRequest is an approved authorization request.
type CodeRequest struct {
	ClientID            string
	UserID              int64
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	Scope               string
	// Resources are the resource parameters of the request (see Audience).
	Resources []string
}

// IssueCode returns a fresh authorization code for the request, which
// works once, within CodeTTL, for the same client, redirect URI and PKCE
// verifier. The client must exist (ErrInvalidClient) and have registered
// the redirect URI (ErrInvalidRedirectURI); the challenge must be S256
// (ErrInvalidRequest); the scope and resources are checked as by
// NormalizeScope and Audience; and the user must have approved the client
// (ErrAccessDenied).
func (s *Service) IssueCode(ctx context.Context, r CodeRequest) (string, error) {
	c, err := s.Client(ctx, r.ClientID)
	if err != nil {
		return "", err
	}
	if !c.AllowsRedirect(r.RedirectURI) {
		return "", ErrInvalidRedirectURI
	}
	if r.CodeChallengeMethod != "S256" || !ValidChallenge(r.CodeChallenge) {
		return "", ErrInvalidRequest
	}
	scope, err := NormalizeScope(r.Scope)
	if err != nil {
		return "", err
	}
	aud, err := s.Audience(r.Resources)
	if err != nil {
		return "", err
	}
	code := random(32)
	err = s.repo.CreateCode(ctx, Code{
		ClientID:      c.ID,
		UserID:        r.UserID,
		RedirectURI:   r.RedirectURI,
		CodeChallenge: r.CodeChallenge,
		Scope:         scope,
		Audience:      aud,
		ExpiresAt:     s.now().Add(CodeTTL),
	}, Hash(code))
	if errors.Is(err, identity.ErrNotFound) {
		return "", ErrAccessDenied
	}
	if err != nil {
		return "", err
	}
	return code, nil
}

// ValidChallenge accepts an S256 code challenge: the unpadded base64url
// of a SHA-256 digest, 43 characters.
func ValidChallenge(c string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(c)
	return err == nil && len(b) == sha256.Size
}

// validVerifier accepts a PKCE code verifier: 43 to 128 characters of
// A-Z a-z 0-9 - . _ ~ (RFC 7636 section 4.1).
func validVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for _, r := range v {
		switch {
		case 'A' <= r && r <= 'Z', 'a' <= r && r <= 'z', '0' <= r && r <= '9', strings.ContainsRune("-._~", r):
		default:
			return false
		}
	}
	return true
}

// Tokens is the answer of the token endpoint. RefreshToken is "" for a
// client that did not register the refresh_token grant.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
	Scope        string
	Audience     []string
}

// ExchangeCode turns an authorization code into tokens. The client must
// authenticate (ErrInvalidClient). The code is used up by the attempt;
// it must be the client's, unexpired, with the same redirect URI, and
// verifier must hash to its S256 challenge, otherwise it is
// ErrInvalidGrant. resources are the token request's resource parameters
// (RFC 8707): without any the tokens are for every resource the code is;
// with some, each must be one of Resources (checked before the code is
// used) and of the code's resources, or it is ErrInvalidTarget, and the
// tokens are for those only.
func (s *Service) ExchangeCode(ctx context.Context, a ClientAuth, code, redirectURI, verifier string, resources []string) (Tokens, error) {
	c, err := s.authenticate(ctx, a)
	if err != nil {
		return Tokens{}, err
	}
	var narrowed []string
	if len(resources) > 0 {
		if narrowed, err = s.Audience(resources); err != nil {
			return Tokens{}, err
		}
	}
	if code == "" {
		return Tokens{}, ErrInvalidGrant
	}
	stored, err := s.repo.TakeCode(ctx, Hash(code))
	if errors.Is(err, identity.ErrNotFound) {
		return Tokens{}, ErrInvalidGrant
	}
	if err != nil {
		return Tokens{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if stored.ClientID != c.ID || !s.now().Before(stored.ExpiresAt) ||
		stored.RedirectURI != redirectURI || !validVerifier(verifier) ||
		subtle.ConstantTimeCompare([]byte(challenge), []byte(stored.CodeChallenge)) != 1 {
		return Tokens{}, ErrInvalidGrant
	}
	aud := stored.Audience
	if narrowed != nil {
		for _, r := range narrowed {
			if !slices.Contains(stored.Audience, r) {
				return Tokens{}, ErrInvalidTarget
			}
		}
		aud = narrowed
	}
	return s.issue(ctx, c, stored.UserID, stored.Scope, aud, s.now(),
		func(tokens []Token, hashes []string) error { return s.repo.CreateTokens(ctx, tokens, hashes) })
}

// Refresh turns a refresh token into new tokens with the same scope and
// audience, and the old refresh token stops working (rotation). The
// client must authenticate (ErrInvalidClient) and have registered the
// refresh_token grant (ErrUnauthorizedClient); a refresh token that is
// unknown, used, expired or of another client is ErrInvalidGrant.
func (s *Service) Refresh(ctx context.Context, a ClientAuth, refreshToken string) (Tokens, error) {
	c, err := s.authenticate(ctx, a)
	if err != nil {
		return Tokens{}, err
	}
	if !c.Refreshes() {
		return Tokens{}, ErrUnauthorizedClient
	}
	if !strings.HasPrefix(refreshToken, RefreshTokenPrefix) {
		return Tokens{}, ErrInvalidGrant
	}
	now := s.now()
	digest := Hash(refreshToken)
	old, err := s.repo.GetToken(ctx, digest)
	if errors.Is(err, identity.ErrNotFound) {
		return Tokens{}, ErrInvalidGrant
	}
	if err != nil {
		return Tokens{}, err
	}
	if old.Kind != KindRefresh || old.ClientID != c.ID || !now.Before(old.ExpiresAt) {
		return Tokens{}, ErrInvalidGrant
	}
	// The repository checks the old token again as it deletes it, so of
	// two refreshes with it only one gets new tokens.
	return s.issue(ctx, c, old.UserID, old.Scope, old.Audience, now,
		func(tokens []Token, hashes []string) error {
			return s.repo.RotateRefreshToken(ctx, digest, c.ID, now, tokens, hashes)
		})
}

// issue makes a fresh access token and, when the client refreshes, a
// refresh token, has store store them, and returns them. A consent revoked
// meanwhile, or a refresh token used meanwhile, is ErrInvalidGrant.
func (s *Service) issue(ctx context.Context, c Client, userID int64, scope string, aud []string, now time.Time, store func([]Token, []string) error) (Tokens, error) {
	t := Tokens{AccessToken: AccessTokenPrefix + random(32), ExpiresIn: AccessTokenTTL, Scope: scope, Audience: aud}
	tokens := []Token{{Kind: KindAccess, ClientID: c.ID, UserID: userID, Scope: scope, Audience: aud, ExpiresAt: now.Add(AccessTokenTTL), CreatedAt: now}}
	hashes := []string{Hash(t.AccessToken)}
	if c.Refreshes() {
		t.RefreshToken = RefreshTokenPrefix + random(32)
		tokens = append(tokens, Token{Kind: KindRefresh, ClientID: c.ID, UserID: userID, Scope: scope, Audience: aud, ExpiresAt: now.Add(RefreshTokenTTL), CreatedAt: now})
		hashes = append(hashes, Hash(t.RefreshToken))
	}
	err := store(tokens, hashes)
	if errors.Is(err, identity.ErrNotFound) {
		return Tokens{}, ErrInvalidGrant
	}
	if err != nil {
		return Tokens{}, err
	}
	return t, nil
}

// AuthenticateAccess returns the user and the client of a raw access
// token that lets its bearer into resource (MCPResource or APIResource):
// an access token, not expired, whose audience has resource and whose
// consent still exists. Every other token is ErrInvalidToken.
func (s *Service) AuthenticateAccess(ctx context.Context, raw, resource string) (userID int64, clientID string, err error) {
	if !strings.HasPrefix(raw, AccessTokenPrefix) {
		return 0, "", ErrInvalidToken
	}
	t, err := s.repo.GetToken(ctx, Hash(raw))
	if errors.Is(err, identity.ErrNotFound) {
		return 0, "", ErrInvalidToken
	}
	if err != nil {
		return 0, "", err
	}
	if t.Kind != KindAccess || !s.now().Before(t.ExpiresAt) || !slices.Contains(t.Audience, resource) {
		return 0, "", ErrInvalidToken
	}
	return t.UserID, t.ClientID, nil
}

// DeleteExpired removes the codes and tokens that have expired and the
// clients that no user has a consent of and that registered more than
// UnusedClientTTL ago, and returns how many rows it removed. Expired ones already work for nothing;
// this keeps the tables small.
func (s *Service) DeleteExpired(ctx context.Context) (int64, error) {
	now := s.now()
	return s.repo.DeleteExpired(ctx, now, now.Add(-UnusedClientTTL))
}
