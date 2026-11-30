package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const sessionTokenBytes = 32

// NewSessionToken returns a fresh token for the cookie (base64url of 32
// random bytes) and the SHA-256 hex digest to store. Only the digest is
// ever stored.
func NewSessionToken() (token, digest string) {
	b := make([]byte, sessionTokenBytes)
	rand.Read(b) // crypto/rand.Read never returns an error
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashSessionToken(token)
}

// HashSessionToken returns the SHA-256 hex digest of a cookie token.
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// APITokenPrefix starts every personal API token, so a token is easy to
// recognise in a config file or a leaked log and is never mistaken for a
// session cookie.
const APITokenPrefix = "ssp_"

const apiTokenBytes = 32

// APIToken is a personal token a user made for the CLI or an AI agent. It
// acts as that user until it is revoked or the user is deleted. Only the
// SHA-256 digest of the raw token is kept (see NewAPIToken).
type APIToken struct {
	ID        int64
	UserID    int64
	Name      string
	CreatedAt time.Time
}

// NewAPIToken returns a fresh raw token, "ssp_" and the base64url of 32
// random bytes (47 characters), and the SHA-256 hex digest to store. Only
// the digest is ever stored.
func NewAPIToken() (token, digest string) {
	b := make([]byte, apiTokenBytes)
	rand.Read(b) // crypto/rand.Read never returns an error
	token = APITokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	return token, HashAPIToken(token)
}

// HashAPIToken returns the SHA-256 hex digest of the whole raw token,
// prefix included.
func HashAPIToken(token string) string {
	return HashSessionToken(token)
}

// NormalizeTokenName trims s and accepts 1-64 characters of valid UTF-8
// without control characters. Names need not be unique.
func NormalizeTokenName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxNameLen {
		return "", ErrInvalidTokenName
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", ErrInvalidTokenName
		}
	}
	return s, nil
}
