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

// A link stores the version it is pinned to, or none when it follows the
// latest, and reads it back the same way everywhere.
func TestShareLinkVersion(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	d := putDeck(t, s, ctx, owner, "d", now)
	for i, version := range []int64{1, 0} {
		l, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: d.ID, Version: version, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, "h"+string(rune('a'+i)))
		if err != nil || l.Version != version {
			t.Fatalf("CreateShareLink(version %d) = %+v, %v", version, l, err)
		}
		byID, err := s.GetShareLink(ctx, l.ID, now)
		if err != nil || byID != l {
			t.Errorf("GetShareLink = %+v, %v; want %+v", byID, err, l)
		}
		byHash, err := s.GetShareLinkByHash(ctx, "h"+string(rune('a'+i)), now)
		if err != nil || byHash != l {
			t.Errorf("GetShareLinkByHash = %+v, %v; want %+v", byHash, err, l)
		}
	}
	var stored []any
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM share_links ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v any
		rows.Scan(&v)
		stored = append(stored, v)
	}
	rows.Close()
	if len(stored) != 2 || stored[0] != int64(1) || stored[1] != nil {
		t.Errorf("stored versions = %v, want [1 NULL]", stored)
	}
	if list := must(s.ListShareLinks(ctx, d.ID, now)); len(list) != 2 || list[0].Version+list[1].Version != 1 {
		t.Errorf("ListShareLinks = %+v", list)
	}
}

// Links made before links had versions are pinned to the version their deck
// has at the upgrade.
func TestShareLinksAfterUpgrade(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	old, err := open(ctx, dir, migrations[:9])
	if err != nil {
		t.Fatal(err)
	}
	alice := mustUser(t, old, ctx, "alice", identity.RoleUser)
	if _, err := old.db.ExecContext(ctx, `INSERT INTO decks (id, owner_id, name, title, content_id, created_at, updated_at, version)
		VALUES ('one', ?, 'one', 'One', 'c1', 1000, 5000, 1), ('three', ?, 'three', 'Three', 'c3', 1000, 5000, 3)`, alice.ID, alice.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.ExecContext(ctx, `INSERT INTO share_links (deck_id, token_hash, created_at, expires_at)
		VALUES ('one', 'h1', 1000, 9000000000000), ('three', 'h3', 1000, 9000000000000)`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.UnixMilli(2000)
	for hash, want := range map[string]int64{"h1": 1, "h3": 3} {
		if l, err := s.GetShareLinkByHash(ctx, hash, now); err != nil || l.Version != want {
			t.Errorf("link %s after the upgrade = %+v, %v; want pinned to %d", hash, l, err, want)
		}
	}
}
