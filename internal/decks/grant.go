package decks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	// GrantParam is the query parameter of a frame URL on the decks
	// origin that carries the grant (base64url and a dot, so it needs no
	// escaping).
	GrantParam = "spot_grant"
	// GrantTTL is how long a grant can be exchanged after it is issued.
	GrantTTL = time.Minute
	// EntryTTL is how long an exchanged grant lasts in the decks cookie.
	EntryTTL = time.Hour
	// MaxEntries is how many exchanged grants the decks cookie keeps; a
	// newer one pushes out the oldest.
	MaxEntries = 8

	grantKeyName = "deck_grant_key"
	grantKeySize = 32
	nonceSize    = 16
	// maxSigned caps a signed value before any decoding; a full cookie of
	// MaxEntries is about 1.4 KB.
	maxSigned = 4096
)

// The purposes keep a grant from being taken for a cookie and back.
const (
	purposeGrant  = "grant"
	purposeCookie = "cookie"
)

// Grant lets one user open one deck on the decks origin. Issued, it is a
// short-lived key in the frame's URL (GrantTTL); exchanged, the same nonce,
// deck and user become an entry of the decks cookie that lasts EntryTTL.
type Grant struct {
	DeckID string `json:"d"`
	UserID int64  `json:"u"`
	// Expires is in Unix milliseconds.
	Expires int64  `json:"e"`
	Nonce   []byte `json:"n"`
}

// Grants signs grants and the decks cookie with HMAC-SHA256 and reads the
// time from its clock.
type Grants struct {
	key []byte
	now func() time.Time
}

// LoadGrants signs with the key kept in repo, made on the first start, so
// open decks keep working across restarts.
func LoadGrants(ctx context.Context, repo Repository, now func() time.Time) (*Grants, error) {
	fresh := make([]byte, grantKeySize)
	rand.Read(fresh) // crypto/rand.Read never returns an error
	key, err := repo.GetOrCreateSecret(ctx, grantKeyName, fresh)
	if err != nil {
		return nil, err
	}
	if len(key) != grantKeySize {
		return nil, errors.New("decks: the stored deck grant key has the wrong size")
	}
	return NewGrants(key, now), nil
}

// NewGrants signs with key and reads the time from now.
func NewGrants(key []byte, now func() time.Time) *Grants {
	return &Grants{key: bytes.Clone(key), now: now}
}

// Issue returns a fresh grant for the user to open the deck, valid for
// GrantTTL.
func (s *Grants) Issue(deckID string, userID int64) string {
	nonce := make([]byte, nonceSize)
	rand.Read(nonce)
	g := Grant{DeckID: deckID, UserID: userID, Expires: s.now().Add(GrantTTL).UnixMilli(), Nonce: nonce}
	return s.sign(purposeGrant, g)
}

// Parse checks the signature of an issued grant. It does not look at the
// expiry: a grant whose entry is still in the cookie keeps working (see
// Live).
func (s *Grants) Parse(v string) (Grant, bool) {
	var g Grant
	if !s.verify(purposeGrant, v, &g) || !g.valid() {
		return Grant{}, false
	}
	return g, true
}

// Live reports whether g has not expired.
func (s *Grants) Live(g Grant) bool {
	return s.now().UnixMilli() < g.Expires
}

// Exchange turns a grant into a cookie entry that lasts EntryTTL from now.
func (s *Grants) Exchange(g Grant) Grant {
	g.Expires = s.now().Add(EntryTTL).UnixMilli()
	return g
}

// Cookie signs the entries as the decks cookie's value.
func (s *Grants) Cookie(entries []Grant) string {
	return s.sign(purposeCookie, entries)
}

// ParseCookie returns the live entries of a decks cookie value, newest
// first; a value that is not signed by s gives none.
func (s *Grants) ParseCookie(v string) []Grant {
	var all []Grant
	if !s.verify(purposeCookie, v, &all) {
		return nil
	}
	var live []Grant
	for _, e := range all {
		if e.valid() && s.Live(e) && len(live) < MaxEntries {
			live = append(live, e)
		}
	}
	return live
}

// AddEntry puts e first in entries and keeps at most MaxEntries decks. An
// older entry of the same deck goes. Entries of another user all go: one
// browser holds one user's decks, so a deck opened from someone else's
// link cannot reach the files of the decks opened before it.
func AddEntry(entries []Grant, e Grant) []Grant {
	out := []Grant{e}
	for _, old := range entries {
		if len(out) == MaxEntries {
			break
		}
		if old.UserID != e.UserID {
			return []Grant{e}
		}
		if old.DeckID != e.DeckID {
			out = append(out, old)
		}
	}
	return out
}

func (g Grant) valid() bool {
	return g.DeckID != "" && len(g.Nonce) == nonceSize
}

var b64 = base64.RawURLEncoding

// sign returns base64url(JSON of v) + "." + base64url(MAC).
func (s *Grants) sign(purpose string, v any) string {
	body, err := json.Marshal(v)
	if err != nil {
		panic(err) // Grant always marshals
	}
	payload := b64.EncodeToString(body)
	return payload + "." + b64.EncodeToString(s.mac(purpose, payload))
}

// verify checks a value made by sign for the purpose and decodes it into v.
func (s *Grants) verify(purpose, value string, v any) bool {
	if len(value) > maxSigned {
		return false
	}
	payload, sig, ok := strings.Cut(value, ".")
	if !ok {
		return false
	}
	mac, err := b64.DecodeString(sig)
	if err != nil || !hmac.Equal(mac, s.mac(purpose, payload)) {
		return false
	}
	body, err := b64.DecodeString(payload)
	return err == nil && json.Unmarshal(body, v) == nil
}

func (s *Grants) mac(purpose, payload string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(payload))
	return m.Sum(nil)
}
