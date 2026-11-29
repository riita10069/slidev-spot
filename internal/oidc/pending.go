package oidc

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"sync"
	"time"
)

// RandomString returns base64url of 32 bytes from crypto/rand: a PKCE
// verifier (43 characters, within RFC 7636's 43 to 128), or a state, nonce
// or browser-binding value.
func RandomString() string {
	b := make([]byte, 32)
	rand.Read(b) // crypto/rand.Read never returns an error
	return base64.RawURLEncoding.EncodeToString(b)
}

// Challenge returns the S256 PKCE challenge for verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// PendingTTL is how long a started sign-in may take at the provider.
const PendingTTL = 10 * time.Minute

// Pending is a sign-in that went to the provider and has not come back.
type Pending struct {
	Verifier string // PKCE code verifier
	Nonce    string
	Next     string // where to go after signing in
}

type pendingEntry struct {
	Pending
	binding [sha256.Size]byte // digest of the browser-binding value
	expires time.Time
}

// PendingStore holds in-flight sign-ins in memory, keyed by state. Each
// state can be taken once, by the browser that started it, within
// PendingTTL. It holds at most max entries; when full, the one closest to
// expiry makes room.
type PendingStore struct {
	mu  sync.Mutex
	m   map[string]pendingEntry
	max int
	now func() time.Time
}

// NewPendingStore returns a store for at most max sign-ins; now nil means
// time.Now.
func NewPendingStore(max int, now func() time.Time) *PendingStore {
	if now == nil {
		now = time.Now
	}
	if max < 1 {
		max = 1
	}
	return &PendingStore{m: make(map[string]pendingEntry), max: max, now: now}
}

// Put records p under state, bound to the browser that holds binding (a
// value from a cookie; only its digest is kept).
func (s *PendingStore) Put(state, binding string, p Pending) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if _, ok := s.m[state]; !ok && len(s.m) >= s.max {
		s.makeRoom(now)
	}
	s.m[state] = pendingEntry{Pending: p, binding: sha256.Sum256([]byte(binding)), expires: now.Add(PendingTTL)}
}

// makeRoom drops the expired entries, or else the oldest one.
func (s *PendingStore) makeRoom(now time.Time) {
	var oldest string
	var oldestExp time.Time
	found := false
	for k, e := range s.m {
		if !now.Before(e.expires) {
			delete(s.m, k)
			continue
		}
		if !found || e.expires.Before(oldestExp) {
			oldest, oldestExp, found = k, e.expires, true
		}
	}
	if len(s.m) >= s.max {
		delete(s.m, oldest)
	}
}

// Take removes and returns the sign-in started under state. It fails with
// ErrInvalidState when the state is unknown, already taken, expired or
// bound to another browser.
func (s *PendingStore) Take(state, binding string) (Pending, error) {
	s.mu.Lock()
	e, ok := s.m[state]
	delete(s.m, state)
	s.mu.Unlock()
	switch {
	case !ok:
		return Pending{}, fmt.Errorf("%w: unknown or used", ErrInvalidState)
	case !s.now().Before(e.expires):
		return Pending{}, fmt.Errorf("%w: expired", ErrInvalidState)
	}
	sum := sha256.Sum256([]byte(binding))
	if subtle.ConstantTimeCompare(sum[:], e.binding[:]) != 1 {
		return Pending{}, fmt.Errorf("%w: started in another browser", ErrInvalidState)
	}
	return e.Pending, nil
}
