package decks

import (
	"context"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// ShareLink lets whoever holds its token see one deck, signed in or not,
// until it expires or its owner revokes it. Only the SHA-256 hex of the
// token is stored; the raw token is shown once, when the link is made.
type ShareLink struct {
	ID        int64
	DeckID    string
	CreatedAt time.Time
	ExpiresAt time.Time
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

// CreateLink makes a link to the actor's deck that lives for ttl, and
// returns it with its raw token (base64url of 32 random bytes), which is
// not kept anywhere. Only the owner may; anyone else gets ErrNotFound. A
// ttl outside [MinLinkTTL, MaxLinkTTL] is ErrInvalidExpiry.
func (s *Service) CreateLink(ctx context.Context, actor identity.User, deckID string, ttl time.Duration) (ShareLink, string, error) {
	d, err := s.owned(ctx, actor, deckID)
	if err != nil {
		return ShareLink{}, "", err
	}
	if ttl < MinLinkTTL || ttl > MaxLinkTTL {
		return ShareLink{}, "", ErrInvalidExpiry
	}
	token, digest := identity.NewSessionToken()
	now := s.now()
	l, err := s.repo.CreateShareLink(ctx, ShareLink{DeckID: d.ID, CreatedAt: now, ExpiresAt: now.Add(ttl)}, digest)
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

// OpenShared returns the deck the raw token is a live link to, with the
// link. The deck is checked with Deck.VisibleTo for a viewer that holds
// only the link, so the one rule decides. A missing, expired or revoked
// token is ErrNotFound.
func (s *Service) OpenShared(ctx context.Context, token string) (Deck, ShareLink, error) {
	if token == "" {
		return Deck{}, ShareLink{}, ErrNotFound
	}
	l, err := s.repo.GetShareLinkByHash(ctx, HashLinkToken(token), s.now())
	if err != nil {
		return Deck{}, ShareLink{}, err
	}
	d, err := s.Get(ctx, Viewer{LinkDeckID: l.DeckID}, l.DeckID)
	if err != nil {
		return Deck{}, ShareLink{}, err
	}
	return d, l, nil
}

// ViewerForLink returns the viewer that holds the link of the id: one who
// may see that one deck and nothing else (lists and searches show it
// nothing). It reads the link on every call, so a link that has expired or
// been revoked is ErrNotFound at once.
func (s *Service) ViewerForLink(ctx context.Context, linkID int64) (Viewer, error) {
	l, err := s.repo.GetShareLink(ctx, linkID, s.now())
	if err != nil {
		return Viewer{}, err
	}
	return Viewer{LinkDeckID: l.DeckID}, nil
}

// DeleteExpiredLinks removes the links that have expired and returns how
// many it removed. Expired links already open nothing; this keeps the
// table small.
func (s *Service) DeleteExpiredLinks(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredShareLinks(ctx, s.now())
}
