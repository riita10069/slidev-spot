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

// The purposes keep a grant from being taken for a cookie and back. Their
// "2" ended the grants and cookies made before grants named the session
// (Grant.Session), which would otherwise outlive a sign-out.
const (
	purposeGrant  = "grant2"
	purposeCookie = "cookie2"
)

// Grant lets one viewer open one version of one deck on the decks origin.
// Issued, it is a short-lived key in the frame's URL (GrantTTL); exchanged,
// the same nonce, deck, version, owner and viewer become an entry of the
// decks cookie that lasts EntryTTL. The viewer is a user (UserID), the
// holder of a share link (LinkID, UserID 0), or no one, for a public deck
// seen signed out (both 0). The grant only says who asked: every request
// checks again, with Service.ForGrant, that this viewer may still see the
// deck, and, for a user who asked from a browser session, that the session
// is still live, so signing out ends the decks cookie's entries too.
type Grant struct {
	DeckID string `json:"d"`
	// Version is the number of the deck's version to serve. Entries made
	// before it existed have none and open nothing.
	Version int64 `json:"v"`
	// OwnerID is the deck's owner when the grant was issued; the deck must
	// still have that owner. Entries made before it existed have none and
	// open nothing.
	OwnerID int64 `json:"o"`
	UserID  int64 `json:"u"`
	// Session is the digest of the app session cookie (as the server
	// stores it, identity.HashSessionToken; the cookie cannot be made from
	// it) the user asked with; the grant opens only while that session is
	// live. "" for a user who asked with a token, and for any other viewer.
	Session string `json:"s,omitempty"`
	LinkID  int64  `json:"l,omitempty"`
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

// Issue returns a fresh grant of g's deck, version, owner and viewer, with
// a new nonce and valid for GrantTTL.
func (s *Grants) Issue(g Grant) string {
	g.Nonce = make([]byte, nonceSize)
	rand.Read(g.Nonce)
	g.Expires = s.now().Add(GrantTTL).UnixMilli()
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
// first; a value that is not signed by s gives none. Only entries of the
// newest one's viewer and owner are kept, as AddEntry keeps them, whatever
// the cookie holds.
func (s *Grants) ParseCookie(v string) []Grant {
	var all []Grant
	if !s.verify(purposeCookie, v, &all) {
		return nil
	}
	var live []Grant
	for _, e := range all {
		if !e.valid() || !s.Live(e) || len(live) == MaxEntries {
			continue
		}
		if len(live) > 0 && !e.SameViewer(live[0]) {
			continue
		}
		live = append(live, e)
	}
	return live
}

// AddEntry puts e first in entries and keeps at most MaxEntries versions.
// An older entry of the same deck and version goes; other versions of the
// deck stay, so frames of two versions each keep their own files. When e's
// viewer (UserID and LinkID: each link holder is a viewer of their own, as
// is the signed-out one) or deck owner (OwnerID) differs from the others',
// they all go: the cookie holds the decks of one viewer and one owner. All
// decks in it share the decks origin, so a deck's script can fetch any file
// the cookie opens; keeping one owner means it can only reach decks of the
// same person who wrote it, never another owner's deck opened in the same
// browser, nor the decks of the user who was there before (say, after
// opening someone else's link).
func AddEntry(entries []Grant, e Grant) []Grant {
	out := []Grant{e}
	for _, old := range entries {
		if len(out) == MaxEntries {
			break
		}
		if !old.SameViewer(e) {
			return []Grant{e}
		}
		if old.DeckID != e.DeckID || old.Version != e.Version {
			out = append(out, old)
		}
	}
	return out
}

// SameViewer reports whether g and o name the same viewer (UserID, its
// Session, and LinkID) and the same deck owner, and so may share the decks
// cookie.
func (g Grant) SameViewer(o Grant) bool {
	return g.UserID == o.UserID && g.Session == o.Session && g.LinkID == o.LinkID && g.OwnerID == o.OwnerID
}

func (g Grant) valid() bool {
	return len(g.Nonce) == nonceSize && g.names()
}

// names reports whether g names a deck, one of its versions, its owner and
// at most one kind of viewer, a session only for a user.
func (g Grant) names() bool {
	return g.DeckID != "" && g.Version > 0 && g.OwnerID > 0 && g.UserID >= 0 && g.LinkID >= 0 && (g.UserID == 0 || g.LinkID == 0) &&
		(g.Session == "" || g.UserID > 0)
}

// ForGrant returns g's deck and its version g.Version while g's viewer may
// still see the deck by the one rule (Deck.VisibleTo) and the deck still
// has g's owner. The viewer is the link holder for LinkID (the link must be
// live, be of g's deck and, when it is pinned, be pinned to g.Version), the
// user for UserID (who must still exist, with the groups they are in now,
// and, with a Session, still have that session live), and otherwise the
// signed-out viewer. It reads everything fresh, so the decks origin, which
// runs it on every request, follows a change of visibility, of groups or of
// owner, a sign-out, and a revoked or expired link, at once. Every refusal,
// a missing version too, is ErrNotFound.
func (s *Service) ForGrant(ctx context.Context, g Grant) (Deck, Version, error) {
	if !g.names() {
		return Deck{}, Version{}, ErrNotFound
	}
	var viewer Viewer
	switch {
	case g.LinkID > 0:
		v, l, err := s.linkViewer(ctx, g.LinkID)
		if err != nil {
			return Deck{}, Version{}, err
		}
		// A link pinned to a version never shows another one.
		if v.LinkDeckID != g.DeckID || (l.Version > 0 && l.Version != g.Version) {
			return Deck{}, Version{}, ErrNotFound
		}
		viewer = v
	case g.UserID > 0:
		if g.Session != "" {
			sess, err := s.repo.GetSession(ctx, g.Session, s.now())
			if err != nil {
				return Deck{}, Version{}, err
			}
			if sess.UserID != g.UserID {
				return Deck{}, Version{}, ErrNotFound
			}
		}
		u, err := s.repo.GetUserByID(ctx, g.UserID)
		if err != nil {
			return Deck{}, Version{}, err
		}
		if viewer, err = s.ViewerOf(ctx, u); err != nil {
			return Deck{}, Version{}, err
		}
	}
	d, err := s.Get(ctx, viewer, g.DeckID)
	if err != nil {
		return Deck{}, Version{}, err
	}
	if d.OwnerID != g.OwnerID {
		return Deck{}, Version{}, ErrNotFound
	}
	v, err := s.repo.GetVersion(ctx, d.ID, int(g.Version))
	if err != nil {
		return Deck{}, Version{}, err
	}
	return d, v, nil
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
