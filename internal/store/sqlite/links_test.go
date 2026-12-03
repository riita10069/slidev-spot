package sqlite

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

func linkIDs(list []decks.ShareLink) []int64 {
	ids := []int64{}
	for _, l := range list {
		ids = append(ids, l.ID)
	}
	return ids
}

func TestShareLinks(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	d1 := putDeck(t, s, ctx, owner, "d1", now)
	d2 := putDeck(t, s, ctx, owner, "d2", now)
	create := func(deckID, hash string, created time.Time, ttl time.Duration) decks.ShareLink {
		t.Helper()
		l, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: deckID, CreatedAt: created, ExpiresAt: created.Add(ttl)}, hash)
		if err != nil {
			t.Fatalf("CreateShareLink(%s, %s) = %v", deckID, hash, err)
		}
		return l
	}
	old := create(d1.ID, "h-old", now.Add(-2*time.Hour), 3*time.Hour)
	newer := create(d1.ID, "h-new", now.Add(-time.Hour), 3*time.Hour)
	expired := create(d1.ID, "h-expired", now.Add(-3*time.Hour), time.Hour)
	other := create(d2.ID, "h-other", now, time.Hour)
	if old.ID == 0 || old.ID == newer.ID || !old.CreatedAt.Equal(now.Add(-2*time.Hour)) || !old.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("created %+v, %+v", old, newer)
	}

	if _, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: "nope", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, "h-x"); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("link to a missing deck: %v", err)
	}
	if _, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: d1.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, "h-old"); err == nil {
		t.Error("a second link with the same token hash was stored")
	}

	if got := linkIDs(must(s.ListShareLinks(ctx, d1.ID, now))); !slices.Equal(got, []int64{newer.ID, old.ID}) {
		t.Errorf("ListShareLinks(d1) = %v, want newest live first %v", got, []int64{newer.ID, old.ID})
	}
	if got := linkIDs(must(s.ListShareLinks(ctx, "nope", now))); len(got) != 0 {
		t.Errorf("ListShareLinks(missing) = %v", got)
	}

	if l, err := s.GetShareLinkByHash(ctx, "h-new", now); err != nil || l != newer {
		t.Errorf("GetShareLinkByHash(h-new) = %+v, %v; want %+v", l, err, newer)
	}
	if l, err := s.GetShareLink(ctx, other.ID, now); err != nil || l != other {
		t.Errorf("GetShareLink(other) = %+v, %v", l, err)
	}
	// A link is dead from its expiry on, to the millisecond.
	for _, at := range []time.Time{expired.ExpiresAt, expired.ExpiresAt.Add(time.Millisecond)} {
		if _, err := s.GetShareLinkByHash(ctx, "h-expired", at); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("GetShareLinkByHash(expired) at %v = %v", at, err)
		}
		if _, err := s.GetShareLink(ctx, expired.ID, at); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("GetShareLink(expired) at %v = %v", at, err)
		}
	}
	if _, err := s.GetShareLink(ctx, expired.ID, expired.ExpiresAt.Add(-time.Millisecond)); err != nil {
		t.Errorf("GetShareLink just before expiry = %v", err)
	}
	if _, err := s.GetShareLinkByHash(ctx, "h-unknown", now); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("unknown hash = %v", err)
	}

	// Deleting needs the link's own deck.
	if err := s.DeleteShareLink(ctx, d2.ID, old.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("DeleteShareLink with another deck = %v", err)
	}
	if err := s.DeleteShareLink(ctx, d1.ID, old.ID); err != nil {
		t.Fatalf("DeleteShareLink = %v", err)
	}
	if err := s.DeleteShareLink(ctx, d1.ID, old.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("second DeleteShareLink = %v", err)
	}
	if _, err := s.GetShareLinkByHash(ctx, "h-old", now); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("deleted link found: %v", err)
	}

	if n, err := s.DeleteExpiredShareLinks(ctx, now); err != nil || n != 1 {
		t.Errorf("DeleteExpiredShareLinks = %d, %v; want 1", n, err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM share_links`); n != 2 {
		t.Errorf("%d links left, want 2", n)
	}

	// A deck that goes, here with its owner, takes its links with it.
	if err := s.DeleteUser(ctx, owner.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM share_links`); n != 0 {
		t.Errorf("%d links left after the owner went", n)
	}
}
