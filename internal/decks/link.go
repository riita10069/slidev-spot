package decks

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// ShareLink lets whoever holds its token see one deck, signed in or not,
// until it expires or its owner revokes it. Only the SHA-256 hex of the
// token is stored; the raw token is shown once, when the link is made.
// Version is the number of the one version the link shows, or 0 when it
// follows the deck's latest version.
type ShareLink struct {
	ID        int64
	DeckID    string
	Version   int64
	CreatedAt time.Time
	ExpiresAt time.Time
}

// LinkPin chooses the version a new link shows. The zero LinkPin pins the
// deck's latest version at the time the link is made; Latest makes the link
// follow the latest version, whatever it is when the link is opened; and a
// Version pins that version.
type LinkPin struct {
	Latest  bool
	Version int64
}

const (
	// MinLinkTTL and MaxLinkTTL bound how long a new link lives.
	MinLinkTTL = time.Hour
	MaxLinkTTL = 90 * 24 * time.Hour
	// DefaultLinkTTL is for a link made without a lifetime.
	DefaultLinkTTL = 7 * 24 * time.Hour
)

// ErrInvalidExpiry refuses a link lifetime outside [MinLinkTTL, MaxLinkTTL].
var ErrInvalidExpiry = identity.NewError("invalid_expiry")

// HashLinkToken returns the SHA-256 hex digest of a raw link token, the
// only form of it that is stored.
func HashLinkToken(token string) string { return identity.HashSessionToken(token) }

// CreateLink makes a link to the actor's deck that lives for ttl and shows
// the version pin chooses, and returns it with its raw token (base64url of
// 32 random bytes), which is not kept anywhere. Only the owner may; anyone
// else gets ErrNotFound. Then a ttl outside [MinLinkTTL, MaxLinkTTL] is
// ErrInvalidExpiry, and a pinned version the deck does not have is
// ErrInvalidVersion.
func (s *Service) CreateLink(ctx context.Context, actor identity.User, deckID string, ttl time.Duration, pin LinkPin) (ShareLink, string, error) {
	d, err := s.owned(ctx, actor, deckID)
	if err != nil {
		return ShareLink{}, "", err
	}
	if ttl < MinLinkTTL || ttl > MaxLinkTTL {
		return ShareLink{}, "", ErrInvalidExpiry
	}
	var version int64
	switch {
	case pin.Latest:
	case pin.Version == 0:
		version = int64(d.Version)
	default:
		if pin.Version < 0 || pin.Version > math.MaxInt32 {
			return ShareLink{}, "", ErrInvalidVersion
		}
		v, err := s.repo.GetVersion(ctx, d.ID, int(pin.Version))
		if errors.Is(err, ErrNotFound) {
			return ShareLink{}, "", ErrInvalidVersion
		}
		if err != nil {
			return ShareLink{}, "", err
		}
		version = int64(v.Number)
	}
	token, digest := identity.NewSessionToken()
	now := s.now()
	l, err := s.repo.CreateShareLink(ctx, ShareLink{DeckID: d.ID, Version: version, CreatedAt: now, ExpiresAt: now.Add(ttl)}, digest)
	if err != nil {
		return ShareLink{}, "", err
	}
	return l, token, nil
}

// ListLinks returns the live links to the actor's deck, newest first. Only
// the owner may; anyone else gets ErrNotFound.
func (s *Service) ListLinks(ctx context.Context, actor identity.User, deckID string) ([]ShareLink, error) {
	d, err := s.owned(ctx, actor, deckID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListShareLinks(ctx, d.ID, s.now())
}

// RevokeLink deletes the link of the actor's deck; it stops working at
// once. Only the owner may, and an unknown link or one of another deck is
// ErrNotFound, as is someone else's deck.
func (s *Service) RevokeLink(ctx context.Context, actor identity.User, deckID string, linkID int64) error {
	d, err := s.owned(ctx, actor, deckID)
	if err != nil {
		return err
	}
	return s.repo.DeleteShareLink(ctx, d.ID, linkID)
}

// OpenShared returns the deck the raw token is a live link to, the version
// the link shows (the one it is pinned to, or else the deck's latest) and
// the link. The deck is checked with Deck.VisibleTo for a viewer that holds
// only the link, so the one rule decides. A missing, expired or revoked
// token is ErrNotFound.
func (s *Service) OpenShared(ctx context.Context, token string) (Deck, Version, ShareLink, error) {
	if token == "" {
		return Deck{}, Version{}, ShareLink{}, ErrNotFound
	}
	l, err := s.repo.GetShareLinkByHash(ctx, HashLinkToken(token), s.now())
	if err != nil {
		return Deck{}, Version{}, ShareLink{}, err
	}
	d, err := s.Get(ctx, Viewer{LinkDeckID: l.DeckID}, l.DeckID)
	if err != nil {
		return Deck{}, Version{}, ShareLink{}, err
	}
	n := int64(d.Version)
	if l.Version > 0 {
		n = l.Version
	}
	v, err := s.repo.GetVersion(ctx, d.ID, int(n))
	if err != nil {
		return Deck{}, Version{}, ShareLink{}, err
	}
	return d, v, l, nil
}

// linkViewer returns the live link of the id and the viewer that holds it:
// one who may see that one deck and nothing else (lists and searches show
// it nothing). It reads the link on every call, so a link that has expired
// or been revoked is ErrNotFound at once.
func (s *Service) linkViewer(ctx context.Context, linkID int64) (Viewer, ShareLink, error) {
	l, err := s.repo.GetShareLink(ctx, linkID, s.now())
	if err != nil {
		return Viewer{}, ShareLink{}, err
	}
	return Viewer{LinkDeckID: l.DeckID}, l, nil
}

// DeleteExpiredLinks removes the links that have expired and returns how
// many it removed. Expired links already open nothing; this keeps the
// table small.
func (s *Service) DeleteExpiredLinks(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredShareLinks(ctx, s.now())
}
