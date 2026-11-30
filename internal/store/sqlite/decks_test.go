package sqlite

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

var _ decks.Repository = (*Store)(nil)

func TestDecks(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	t0 := time.UnixMilli(1_780_000_000_000).UTC()

	d := decks.Deck{ID: "aaaaaaaaaaaaaaaa", OwnerID: alice.ID, Name: "pitch", Title: "Pitch", ContentID: "c1", CreatedAt: t0, UpdatedAt: t0}
	stored, prev, err := s.UpsertDeck(ctx, d)
	if err != nil || prev != "" || stored != d {
		t.Fatalf("UpsertDeck() = %+v, %q, %v", stored, prev, err)
	}

	// The same owner and name keeps the id and the creation time.
	again := decks.Deck{ID: "bbbbbbbbbbbbbbbb", OwnerID: alice.ID, Name: "pitch", Title: "Pitch 2", ContentID: "c2", CreatedAt: t0.Add(time.Hour), UpdatedAt: t0.Add(time.Hour)}
	stored, prev, err = s.UpsertDeck(ctx, again)
	want := decks.Deck{ID: d.ID, OwnerID: alice.ID, Name: "pitch", Title: "Pitch 2", ContentID: "c2", CreatedAt: t0, UpdatedAt: t0.Add(time.Hour)}
	if err != nil || prev != "c1" || stored != want {
		t.Fatalf("second UpsertDeck() = %+v, %q, %v; want %+v, c1", stored, prev, err, want)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM decks`); n != 1 {
		t.Errorf("%d rows", n)
	}

	// Another owner's deck of the same name is another deck.
	bobs := decks.Deck{ID: "cccccccccccccccc", OwnerID: bob.ID, Name: "pitch", Title: "Bob", ContentID: "c3", CreatedAt: t0, UpdatedAt: t0.Add(2 * time.Hour)}
	if _, prev, err := s.UpsertDeck(ctx, bobs); err != nil || prev != "" {
		t.Fatalf("bob's UpsertDeck() prev %q, %v", prev, err)
	}
	older := decks.Deck{ID: "dddddddddddddddd", OwnerID: alice.ID, Name: "older", Title: "Older", ContentID: "c4", CreatedAt: t0, UpdatedAt: t0.Add(time.Minute)}
	if _, _, err := s.UpsertDeck(ctx, older); err != nil {
		t.Fatal(err)
	}

	if got, err := s.GetDeck(ctx, d.ID); err != nil || got != want {
		t.Errorf("GetDeck() = %+v, %v", got, err)
	}
	if _, err := s.GetDeck(ctx, "nope"); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("GetDeck(missing) error = %v", err)
	}
	if got, err := s.GetDeckByName(ctx, bob.ID, "pitch"); err != nil || got.ID != bobs.ID {
		t.Errorf("GetDeckByName() = %+v, %v", got, err)
	}
	if _, err := s.GetDeckByName(ctx, alice.ID, "Pitch"); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("GetDeckByName() is not case-sensitive: %v", err)
	}

	list, err := s.ListDecksByOwner(ctx, alice.ID)
	if err != nil || len(list) != 2 || list[0].ID != d.ID || list[1].ID != older.ID {
		t.Errorf("ListDecksByOwner() = %+v, %v", list, err)
	}
	if list, err := s.ListDecksByOwner(ctx, 999); err != nil || list == nil || len(list) != 0 {
		t.Errorf("ListDecksByOwner(nobody) = %#v, %v", list, err)
	}

	ids, err := s.ContentIDs(ctx)
	if err != nil || len(ids) != 3 || ids[d.ID] != "c2" || ids[bobs.ID] != "c3" || ids[older.ID] != "c4" {
		t.Errorf("ContentIDs() = %v, %v", ids, err)
	}

	// A missing owner, and the cascade when a user goes.
	if _, _, err := s.UpsertDeck(ctx, decks.Deck{ID: "eeeeeeeeeeeeeeee", OwnerID: 999, Name: "x", Title: "x", ContentID: "c"}); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("UpsertDeck(missing owner) error = %v", err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDeck(ctx, bobs.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("bob's deck after DeleteUser: %v", err)
	}
}

func TestGetOrCreateSecret(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.GetOrCreateSecret(t.Context(), "grant_key", []byte{1, 2, 3})
	if err != nil || !bytes.Equal(first, []byte{1, 2, 3}) {
		t.Fatalf("GetOrCreateSecret() = %v, %v", first, err)
	}
	if got, err := s.GetOrCreateSecret(t.Context(), "other", []byte{9}); err != nil || !bytes.Equal(got, []byte{9}) {
		t.Errorf("other secret = %v, %v", got, err)
	}
	s.Close()

	// After a restart the stored value wins over a fresh one.
	s, err = Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.GetOrCreateSecret(t.Context(), "grant_key", []byte{7, 7}); err != nil || !bytes.Equal(got, first) {
		t.Errorf("after reopening = %v, %v; want %v", got, err, first)
	}
}
