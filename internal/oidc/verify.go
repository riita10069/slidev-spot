package oidc

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

const (
	clockSkew      = 60 * time.Second
	maxTokenLength = 64 << 10
	minKeyBits     = 2048
)

// Claims is what a verified ID token says about the user.
type Claims struct {
	Issuer  string
	Subject string
	// Username is preferred_username, else email, else sub.
	Username string
	// Groups is the groups claim: a string array, or a single string.
	// Any other type means no groups.
	Groups []string
}

type key struct {
	kid string
	pub *rsa.PublicKey
}

type header struct {
	Alg  string   `json:"alg"`
	Kid  string   `json:"kid"`
	Crit []string `json:"crit"`
}

type payload struct {
	Iss               string          `json:"iss"`
	Sub               string          `json:"sub"`
	Aud               json.RawMessage `json:"aud"`
	Azp               string          `json:"azp"`
	Exp               *float64        `json:"exp"`
	Nbf               *float64        `json:"nbf"`
	Nonce             string          `json:"nonce"`
	PreferredUsername string          `json:"preferred_username"`
	Email             string          `json:"email"`
	Groups            json.RawMessage `json:"groups"`
}

func invalid(reason string) error { return fmt.Errorf("%w: %s", ErrInvalidToken, reason) }

// Verify checks a raw ID token: an RS256 signature by one of the provider's
// keys, this issuer, this client in the audience, not expired (60s of
// skew), the expected nonce and a subject. It returns the token's claims.
//
// When no cached key verifies the signature, the keys are fetched again
// once (at most every 30s) to pick up a key rotation.
func (p *Provider) Verify(ctx context.Context, rawIDToken, nonce string) (Claims, error) {
	if _, err := p.discover(ctx); err != nil {
		return Claims{}, err
	}
	if len(rawIDToken) > maxTokenLength {
		return Claims{}, invalid("token too long")
	}
	parts := strings.Split(rawIDToken, ".")
	if len(parts) != 3 {
		return Claims{}, invalid("not a signed JWT")
	}
	var h header
	if err := decodeSegment(parts[0], &h); err != nil {
		return Claims{}, invalid("malformed header")
	}
	if h.Alg != "RS256" {
		return Claims{}, invalid("algorithm is not RS256")
	}
	if len(h.Crit) > 0 {
		return Claims{}, invalid("unsupported critical header")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, invalid("malformed signature")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))

	keys, err := p.cachedKeys(ctx)
	if err != nil {
		return Claims{}, err
	}
	if !verifies(keys, h.Kid, digest[:], sig) {
		keys, refetched, err := p.fetchKeys(ctx, false)
		if err != nil {
			return Claims{}, err
		}
		if !refetched || !verifies(keys, h.Kid, digest[:], sig) {
			return Claims{}, invalid("signature does not match a provider key")
		}
	}

	var c payload
	if err := decodeSegment(parts[1], &c); err != nil {
		return Claims{}, invalid("malformed claims")
	}
	return p.check(c, nonce)
}

func (p *Provider) check(c payload, nonce string) (Claims, error) {
	if c.Iss != p.issuerClaim() {
		return Claims{}, invalid("wrong issuer")
	}
	aud, ok := audiences(c.Aud)
	if !ok || !slices.Contains(aud, p.cfg.ClientID) {
		return Claims{}, invalid("audience does not include the client")
	}
	if (len(aud) > 1 || c.Azp != "") && c.Azp != p.cfg.ClientID {
		return Claims{}, invalid("authorized party is not the client")
	}
	now := p.now()
	if c.Exp == nil || !now.Before(unix(*c.Exp).Add(clockSkew)) {
		return Claims{}, invalid("expired")
	}
	if c.Nbf != nil && now.Add(clockSkew).Before(unix(*c.Nbf)) {
		return Claims{}, invalid("not yet valid")
	}
	if nonce == "" || c.Nonce != nonce {
		return Claims{}, invalid("wrong nonce")
	}
	if c.Sub == "" {
		return Claims{}, invalid("no subject")
	}
	name := c.PreferredUsername
	if name == "" {
		name = c.Email
	}
	if name == "" {
		name = c.Sub
	}
	return Claims{Issuer: c.Iss, Subject: c.Sub, Username: name, Groups: groups(c.Groups)}, nil
}

// issuerClaim is the issuer exactly as discovery spelled it, which is what
// the provider puts in iss.
func (p *Provider) issuerClaim() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.doc.Issuer
}

// unix converts a NumericDate, clamped so absurd values can't overflow.
func unix(sec float64) time.Time {
	const limit = 1e12 // about 31,000 years
	return time.Unix(int64(max(-limit, min(sec, limit))), 0)
}

func audiences(raw json.RawMessage) ([]string, bool) {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}, true
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return many, true
	}
	return nil, false
}

func groups(raw json.RawMessage) []string {
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return many
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}
	}
	return nil
}

func decodeSegment(seg string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// verifies reports whether a key with the token's kid (any key, when the
// token names none) made sig over digest.
func verifies(keys []key, kid string, digest, sig []byte) bool {
	for _, k := range keys {
		if (kid == "" || k.kid == kid) && rsa.VerifyPKCS1v15(k.pub, crypto.SHA256, digest, sig) == nil {
			return true
		}
	}
	return false
}

// cachedKeys returns the cached keys, fetching them when there are none yet.
func (p *Provider) cachedKeys(ctx context.Context) ([]key, error) {
	p.mu.Lock()
	keys, have := p.keys, p.haveKeys
	p.mu.Unlock()
	if have {
		return keys, nil
	}
	keys, _, err := p.fetchKeys(ctx, true)
	return keys, err
}

// fetchKeys fetches the provider's keys. Unless force is set, it skips the
// fetch when one was tried in the last 30s and reports false.
func (p *Provider) fetchKeys(ctx context.Context, force bool) ([]key, bool, error) {
	p.mu.Lock()
	if !force && p.haveKeys && p.now().Sub(p.keysTried) < keyRefetchGap {
		keys := p.keys
		p.mu.Unlock()
		return keys, false, nil
	}
	p.keysTried = p.now()
	jwksURI := p.doc.JWKSURI
	p.mu.Unlock()

	// Cached inside the one in-flight fetch, as in discover.
	keys, err := p.jwks.do(ctx, func(ctx context.Context) ([]key, error) {
		keys, err := p.fetchJWKS(ctx, jwksURI)
		if err == nil {
			p.mu.Lock()
			p.keys, p.haveKeys = keys, true
			p.mu.Unlock()
		}
		return keys, err
	})
	if err != nil {
		return nil, false, err
	}
	return keys, true, nil
}

func (p *Provider) fetchJWKS(ctx context.Context, uri string) ([]key, error) {
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := p.getJSON(ctx, uri, &set); err != nil {
		return nil, fmt.Errorf("%w: keys: %v", ErrUnavailable, err)
	}
	var keys []key
	for _, k := range set.Keys {
		if k.Kty != "RSA" || (k.Use != "" && k.Use != "sig") || (k.Alg != "" && k.Alg != "RS256") {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if pub.N.BitLen() < minKeyBits || pub.E < 3 || pub.E%2 == 0 {
			continue
		}
		keys = append(keys, key{kid: k.Kid, pub: pub})
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no usable RS256 key", ErrUnavailable)
	}
	return keys, nil
}
