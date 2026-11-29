package identity

import (
	"crypto/rand"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	// DefaultCost is the bcrypt cost used in production.
	DefaultCost = 12
	// MinCost is the lowest cost accepted; tests use it to stay fast.
	MinCost = bcrypt.MinCost

	minPasswordBytes = 8
	maxPasswordBytes = 72 // bcrypt ignores anything past 72 bytes
)

// CheckPassword enforces the policy: 8 to 72 bytes, so bcrypt never
// truncates a password silently.
func CheckPassword(pw string) error {
	if len(pw) < minPasswordBytes || len(pw) > maxPasswordBytes {
		return ErrInvalidPassword
	}
	return nil
}

// Hasher hashes and checks passwords with bcrypt at a fixed cost.
type Hasher struct {
	cost  int
	dummy []byte
}

// NewHasher returns a Hasher for cost, which must be between MinCost and
// bcrypt.MaxCost. It precomputes a dummy hash at the same cost so that a
// check for an unknown user takes as long as one for a known user.
func NewHasher(cost int) (*Hasher, error) {
	if cost < MinCost || cost > bcrypt.MaxCost {
		return nil, fmt.Errorf("identity: bcrypt cost %d out of range %d-%d", cost, MinCost, bcrypt.MaxCost)
	}
	pw := make([]byte, 32)
	rand.Read(pw)
	dummy, err := bcrypt.GenerateFromPassword(pw, cost)
	if err != nil {
		return nil, err
	}
	return &Hasher{cost: cost, dummy: dummy}, nil
}

// Hash checks pw against the policy and returns its bcrypt hash.
func (h *Hasher) Hash(pw string) (string, error) {
	if err := CheckPassword(pw); err != nil {
		return "", err
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), h.cost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Verify reports whether pw matches hash. Pass an empty hash for an unknown
// user: it then compares against the dummy hash and returns false, taking
// the same time.
func (h *Hasher) Verify(hash, pw string) bool {
	if len(pw) > maxPasswordBytes {
		return false
	}
	if hash == "" {
		_ = bcrypt.CompareHashAndPassword(h.dummy, []byte(pw))
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw))
	if err != nil && !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		// A malformed stored hash: still spend the time, never match.
		_ = bcrypt.CompareHashAndPassword(h.dummy, []byte(pw))
	}
	return err == nil
}
