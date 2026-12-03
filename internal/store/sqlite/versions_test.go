package sqlite

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// Every publish of a name adds the next version; the earlier ones stay as
// they were published.
func TestVersions(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	t0 := time.UnixMilli(1_780_000_000_000).UTC()

	var id string
	for i, p := range []struct {
		title, content string
		tags           []string
	}{
		{"One", "c1", []string{"sales"}},
		{"Two", "c2", nil},
		{"Three", "c3", []string{"plan", "導入"}},
	} {
		at := t0.Add(time.Duration(i) * time.Hour)
		d, err := s.UpsertDeck(ctx, decks.Deck{ID: "new" + p.content, OwnerID: alice.ID, Name: "pitch", Title: p.title,
			Tags: p.tags, ContentID: p.content, CreatedAt: at, UpdatedAt: at}, p.title)
		if err != nil || d.Version != i+1 {
			t.Fatalf("publish %d: UpsertDeck() = %+v, %v; want version %d", i+1, d, err, i+1)
		}
		if i == 0 {
			id = d.ID
		} else if d.ID != id {
			t.Fatalf("publish %d got id %s, want %s", i+1, d.ID, id)
		}
	}
	// Bob's deck of the same name counts its own versions.
	if d, err := s.UpsertDeck(ctx, decks.Deck{ID: "bobs", OwnerID: bob.ID, Name: "pitch", Title: "Bob", ContentID: "b1",
		CreatedAt: t0, UpdatedAt: t0}, ""); err != nil || d.Version != 1 {
		t.Fatalf("bob's UpsertDeck() = %+v, %v", d, err)
	}

	if got, err := s.GetDeck(ctx, id); err != nil || got.Version != 3 || got.ContentID != "c3" {
		t.Errorf("GetDeck() = %+v, %v; want version 3 of c3", got, err)
	}
	version := func(n int, title, content string, tags []string) decks.Version {
		return decks.Version{DeckID: id, Number: n, ContentID: content, Title: title, Tags: tags,
			PublishedBy: alice.ID, PublisherName: "alice", PublishedAt: t0.Add(time.Duration(n-1) * time.Hour)}
	}
	want := []decks.Version{
		version(3, "Three", "c3", []string{"plan", "導入"}),
		version(2, "Two", "c2", []string{}),
		version(1, "One", "c1", []string{"sales"}),
	}
	if got, err := s.ListVersions(ctx, id); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ListVersions() = %+v, %v\nwant %+v", got, err, want)
	}
	if got, err := s.GetVersion(ctx, id, 1); err != nil || !reflect.DeepEqual(got, want[2]) {
		t.Errorf("GetVersion(1) = %+v, %v; want %+v", got, err, want[2])
	}
	for _, tt := range []struct {
		deck string
		n    int
	}{{id, 4}, {id, 0}, {id, -1}, {"bobs", 2}, {"missing", 1}} {
		if _, err := s.GetVersion(ctx, tt.deck, tt.n); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("GetVersion(%s, %d) error = %v, want ErrNotFound", tt.deck, tt.n, err)
		}
	}
	if got, err := s.ListVersions(ctx, "missing"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("ListVersions(missing) = %#v, %v; want an empty list", got, err)
	}

	ids, err := s.ContentIDs(ctx)
	if err != nil || !reflect.DeepEqual(ids, map[string][]string{id: {"c1", "c2", "c3"}, "bobs": {"b1"}}) {
		t.Errorf("ContentIDs() = %v, %v", ids, err)
	}

	// The versions go with the deck's owner.
	if err := s.DeleteUser(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_versions WHERE deck_id = ?`, id); n != 0 {
		t.Errorf("%d versions left after the owner went", n)
	}
}

// AddVersion adds the next version over an existing content and points the
// deck and its search row at it.
func TestAddVersion(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	t0 := time.UnixMilli(1_780_000_000_000).UTC()
	for i, c := range []string{"c1", "c2"} {
		at := t0.Add(time.Duration(i) * time.Hour)
		if _, err := s.UpsertDeck(ctx, decks.Deck{ID: "d", OwnerID: alice.ID, Name: "pitch", Title: "T" + c,
			Tags: []string{c}, ContentID: c, CreatedAt: at, UpdatedAt: at}, "body of "+c); err != nil {
			t.Fatal(err)
		}
	}
	at := t0.Add(5 * time.Hour)
	d, err := s.AddVersion(ctx, "d", decks.Version{DeckID: "ignored", Number: 9, ContentID: "c1", Title: "Tc1",
		Tags: []string{"c1"}, PublishedBy: alice.ID, PublishedAt: at, RestoredFrom: 1}, "body of c1")
	if err != nil || d.ID != "d" || d.Version != 3 || d.ContentID != "c1" || d.Title != "Tc1" ||
		!reflect.DeepEqual(d.Tags, []string{"c1"}) || !d.UpdatedAt.Equal(at) || !d.CreatedAt.Equal(t0) {
		t.Fatalf("AddVersion() = %+v, %v", d, err)
	}
	want := decks.Version{DeckID: "d", Number: 3, ContentID: "c1", Title: "Tc1", Tags: []string{"c1"},
		PublishedBy: alice.ID, PublisherName: "alice", PublishedAt: at, RestoredFrom: 1}
	if v, err := s.GetVersion(ctx, "d", 3); err != nil || !reflect.DeepEqual(v, want) {
		t.Errorf("GetVersion(3) = %+v, %v; want %+v", v, err, want)
	}
	if v, err := s.GetVersion(ctx, "d", 2); err != nil || v.ContentID != "c2" || v.RestoredFrom != 0 {
		t.Errorf("GetVersion(2) = %+v, %v", v, err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search WHERE deck_id = 'd' AND body = 'body of c1' AND tags = 'c1'`); n != 1 {
		t.Errorf("deck_search has %d rows of c1's text", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search WHERE deck_id = 'd'`); n != 1 {
		t.Errorf("deck_search has %d rows for the deck", n)
	}

	if _, err := s.AddVersion(ctx, "missing", decks.Version{ContentID: "c1", Title: "x", PublishedBy: alice.ID, PublishedAt: at}, ""); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("AddVersion(missing) error = %v, want ErrNotFound", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_versions`); n != 3 {
		t.Errorf("%d versions after the refused AddVersion, want 3", n)
	}
}

// Migration 8 makes every deck stored before it its version 1.
func TestVersionsAfterUpgrade(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	old, err := open(ctx, dir, migrations[:7])
	if err != nil {
		t.Fatal(err)
	}
	alice := mustUser(t, old, ctx, "alice", identity.RoleUser)
	if _, err := old.db.ExecContext(ctx, `INSERT INTO decks (id, owner_id, name, title, tags, content_id, created_at, updated_at, visibility)
		VALUES ('old', ?, 'old', 'Old deck', '["sales"]', 'c1', 1000, 5000, 'public'),
		       ('raw', ?, 'raw', 'Raw', '[]', 'r1', 1000, 2000, 'private')`, alice.ID, alice.ID); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.GetDeck(ctx, "old")
	if err != nil || got.Version != 1 || got.ContentID != "c1" || got.Visibility != decks.VisibilityPublic {
		t.Fatalf("GetDeck(old) = %+v, %v", got, err)
	}
	want := decks.Version{DeckID: "old", Number: 1, ContentID: "c1", Title: "Old deck", Tags: []string{"sales"},
		PublishedBy: alice.ID, PublisherName: "alice", PublishedAt: time.UnixMilli(5000).UTC()}
	if list, err := s.ListVersions(ctx, "old"); err != nil || !reflect.DeepEqual(list, []decks.Version{want}) {
		t.Errorf("ListVersions(old) = %+v, %v; want %+v", list, err, want)
	}

	// Indexing a deck that predates the tags gives its version the tags too.
	if err := s.IndexDeck(ctx, "raw", "r1", []string{"plan"}, "body"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GetVersion(ctx, "raw", 1); err != nil || !reflect.DeepEqual(v.Tags, []string{"plan"}) {
		t.Errorf("GetVersion(raw, 1) = %+v, %v; want tags [plan]", v, err)
	}

	// The next publish is version 2, and version 1 stays.
	again, err := s.UpsertDeck(ctx, decks.Deck{ID: "x", OwnerID: alice.ID, Name: "old", Title: "New",
		ContentID: "c2", CreatedAt: time.UnixMilli(9000), UpdatedAt: time.UnixMilli(9000)}, "")
	if err != nil || again.ID != "old" || again.Version != 2 || again.Visibility != decks.VisibilityPublic {
		t.Fatalf("UpsertDeck() after upgrade = %+v, %v", again, err)
	}
	if v, err := s.GetVersion(ctx, "old", 1); err != nil || !reflect.DeepEqual(v, want) {
		t.Errorf("GetVersion(old, 1) after republish = %+v, %v", v, err)
	}
	if ids, err := s.ContentIDs(ctx); err != nil || !reflect.DeepEqual(ids, map[string][]string{"old": {"c1", "c2"}, "raw": {"r1"}}) {
		t.Errorf("ContentIDs() = %v, %v", ids, err)
	}
}
