package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
