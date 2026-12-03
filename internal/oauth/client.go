// Package oauth is slidev-spot's own OAuth 2.1 authorization server, for
// the MCP clients and other AI agents that act for a user: dynamic client
// registration (RFC 7591), the user's consent, authorization codes bound
// to PKCE S256 (RFC 7636), and access and refresh tokens bound to the
// resource they are for (RFC 8707). It has no HTTP; the endpoints call it.
// Only SHA-256 hex digests of codes, tokens and secrets are stored.
package oauth

import (
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// AuthMethod is how a client authenticates at the token endpoint
// (token_endpoint_auth_method).
type AuthMethod string

const (
	// AuthNone is a public client, such as a CLI or a desktop app, that
	// has no secret and proves itself with PKCE alone.
	AuthNone AuthMethod = "none"
	// AuthSecretPost and AuthSecretBasic are confidential clients that
	// send their secret in the form or in the Authorization header. Either
	// way is accepted for both.
	AuthSecretPost  AuthMethod = "client_secret_post"
	AuthSecretBasic AuthMethod = "client_secret_basic"
)

// The grant types a client may register.
const (
	GrantAuthorizationCode = "authorization_code"
	GrantRefreshToken      = "refresh_token"
)

// Client is a registered OAuth client.
type Client struct {
	ID           string
	Name         string
	RedirectURIs []string
	GrantTypes   []string
	AuthMethod   AuthMethod
	CreatedAt    time.Time
}

// AllowsRedirect reports whether uri is one of the client's registered
// redirect URIs, compared exactly.
func (c Client) AllowsRedirect(uri string) bool { return slices.Contains(c.RedirectURIs, uri) }

// Refreshes reports whether the client may use refresh tokens.
func (c Client) Refreshes() bool { return slices.Contains(c.GrantTypes, GrantRefreshToken) }

// Metadata is the client metadata of an RFC 7591 registration request.
// Fields slidev-spot does not use are not read.
type Metadata struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

const (
	maxClientName   = 100
	maxRedirectURIs = 10
	maxRedirectURI  = 2000
)

// validate returns the client m describes (without ID and CreatedAt): an
// unacceptable redirect URI is ErrInvalidRedirectURI, any other bad field
// ErrInvalidClientMetadata.
func (m Metadata) validate() (Client, error) {
	c := Client{}
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > maxRedirectURIs {
		return Client{}, ErrInvalidRedirectURI
	}
	for _, u := range m.RedirectURIs {
		if !validRedirectURI(u) {
			return Client{}, ErrInvalidRedirectURI
		}
		if !slices.Contains(c.RedirectURIs, u) {
			c.RedirectURIs = append(c.RedirectURIs, u)
		}
	}

	name := strings.TrimSpace(m.ClientName)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxClientName {
		return Client{}, ErrInvalidClientMetadata
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return Client{}, ErrInvalidClientMetadata
		}
	}
	c.Name = name

	grants := m.GrantTypes
	if len(grants) == 0 {
		grants = []string{GrantAuthorizationCode, GrantRefreshToken}
	}
	for _, g := range grants {
		if g != GrantAuthorizationCode && g != GrantRefreshToken {
			return Client{}, ErrInvalidClientMetadata
		}
		if !slices.Contains(c.GrantTypes, g) {
			c.GrantTypes = append(c.GrantTypes, g)
		}
	}
	// The only response type is code, which needs the authorization_code
	// grant (RFC 7591 section 2.1).
	if !slices.Contains(c.GrantTypes, GrantAuthorizationCode) {
		return Client{}, ErrInvalidClientMetadata
	}
	slices.Sort(c.GrantTypes) // authorization_code before refresh_token
	for _, t := range m.ResponseTypes {
		if t != "code" {
			return Client{}, ErrInvalidClientMetadata
		}
	}

	switch method := AuthMethod(m.TokenEndpointAuthMethod); method {
	case "":
		c.AuthMethod = AuthSecretBasic // the default of RFC 7591
	case AuthNone, AuthSecretPost, AuthSecretBasic:
		c.AuthMethod = method
	default:
		return Client{}, ErrInvalidClientMetadata
	}
	return c, nil
}

// validRedirectURI accepts an absolute URI without a fragment, user info or
// spaces that is https, http on a loopback host (RFC 8252 section 7.3), or
// a private-use scheme with a dot in it, such as com.example.app:/cb (RFC
// 8252 section 7.1). javascript:, data:, file: and every other scheme are
// refused.
func validRedirectURI(raw string) bool {
	if raw == "" || len(raw) > maxRedirectURI || strings.ContainsAny(raw, "# \t\r\n\\") {
		return false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.User != nil {
		return false
	}
	switch scheme := strings.ToLower(u.Scheme); {
	case scheme == "https":
		return u.Host != "" && u.Hostname() != ""
	case scheme == "http":
		switch u.Hostname() {
		case "127.0.0.1", "::1", "localhost":
			return true
		}
		return false
	case scheme == "javascript", scheme == "data", scheme == "file":
		return false
	default:
		return strings.Contains(scheme, ".")
	}
}

// Errors, with the codes of RFC 6749, RFC 7591, RFC 6750 and RFC 8707 that
// the endpoints answer with.
var (
	// ErrInvalidRedirectURI refuses a registration whose redirect URIs are
	// missing or not acceptable, and an authorization request with a
	// redirect URI the client did not register.
	ErrInvalidRedirectURI = identity.NewError("invalid_redirect_uri")
	// ErrInvalidClientMetadata refuses any other bad registration field,
	// also a missing client_name: RFC 7591 makes it optional, but the
	// consent screen and the user's list of clients show it.
	ErrInvalidClientMetadata = identity.NewError("invalid_client_metadata")
	// ErrInvalidClient is an unknown client or a wrong secret.
	ErrInvalidClient = identity.NewError("invalid_client")
	// ErrInvalidRequest is an authorization request without a valid S256
	// code challenge.
	ErrInvalidRequest = identity.NewError("invalid_request")
	// ErrAccessDenied is a code asked for a user who has not approved
	// the client.
	ErrAccessDenied = identity.NewError("access_denied")
	// ErrInvalidGrant is a code or refresh token that is unknown, used,
	// expired, of another client or redirect URI, or whose PKCE verifier
	// does not match.
	ErrInvalidGrant = identity.NewError("invalid_grant")
	// ErrUnauthorizedClient is a refresh by a client that did not register
	// the refresh_token grant.
	ErrUnauthorizedClient = identity.NewError("unauthorized_client")
	// ErrInvalidScope is a scope other than "decks".
	ErrInvalidScope = identity.NewError("invalid_scope")
	// ErrInvalidTarget is a resource that is not one of Resources.
	ErrInvalidTarget = identity.NewError("invalid_target")
	// ErrInvalidToken is every access token that does not let its bearer
	// in: unknown, a refresh token, expired, for another resource, or of a
	// consent that was revoked.
	ErrInvalidToken = identity.NewError("invalid_token")
)
