package sqlite

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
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

	d := decks.Deck{ID: "aaaaaaaaaaaaaaaa", OwnerID: alice.ID, Name: "pitch", Title: "Pitch", Tags: []string{"sales", "導入"}, ContentID: "c1", Version: 1, Visibility: decks.VisibilityPrivate, CreatedAt: t0, UpdatedAt: t0}
	stored, err := s.UpsertDeck(ctx, d, "body")
	if err != nil || !reflect.DeepEqual(stored, d) {
		t.Fatalf("UpsertDeck() = %+v, %v", stored, err)
	}

	// The same owner and name keeps the id and the creation time.
	again := decks.Deck{ID: "bbbbbbbbbbbbbbbb", OwnerID: alice.ID, Name: "pitch", Title: "Pitch 2", ContentID: "c2", CreatedAt: t0.Add(time.Hour), UpdatedAt: t0.Add(time.Hour)}
	stored, err = s.UpsertDeck(ctx, again, "body 2")
	want := decks.Deck{ID: d.ID, OwnerID: alice.ID, Name: "pitch", Title: "Pitch 2", Tags: []string{}, ContentID: "c2", Version: 2, Visibility: decks.VisibilityPrivate, CreatedAt: t0, UpdatedAt: t0.Add(time.Hour)}
	if err != nil || !reflect.DeepEqual(stored, want) {
		t.Fatalf("second UpsertDeck() = %+v, %v; want %+v", stored, err, want)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM decks`); n != 1 {
		t.Errorf("%d rows", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search WHERE deck_id = ?`, d.ID); n != 1 {
		t.Errorf("%d search rows", n)
	}

	// Another owner's deck of the same name is another deck.
	bobs := decks.Deck{ID: "cccccccccccccccc", OwnerID: bob.ID, Name: "pitch", Title: "Bob", ContentID: "c3", CreatedAt: t0, UpdatedAt: t0.Add(2 * time.Hour)}
	if got, err := s.UpsertDeck(ctx, bobs, ""); err != nil || got.Version != 1 {
		t.Fatalf("bob's UpsertDeck() = %+v, %v; want version 1", got, err)
	}
	older := decks.Deck{ID: "dddddddddddddddd", OwnerID: alice.ID, Name: "older", Title: "Older", ContentID: "c4", CreatedAt: t0, UpdatedAt: t0.Add(time.Minute)}
	if _, err := s.UpsertDeck(ctx, older, ""); err != nil {
		t.Fatal(err)
	}

	if got, err := s.GetDeck(ctx, d.ID); err != nil || !reflect.DeepEqual(got, want) {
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

	list, err := s.ListVisibleDecks(ctx, decks.Viewer{UserID: alice.ID})
	if err != nil || len(list) != 2 || list[0].ID != d.ID || list[1].ID != older.ID {
		t.Errorf("ListVisibleDecks() = %+v, %v", list, err)
	}
	if list, err := s.ListVisibleDecks(ctx, decks.Viewer{UserID: 999}); err != nil || list == nil || len(list) != 0 {
		t.Errorf("ListVisibleDecks(nobody) = %#v, %v", list, err)
	}

	ids, err := s.ContentIDs(ctx)
	if err != nil || len(ids) != 3 || !reflect.DeepEqual(ids[d.ID], []string{"c1", "c2"}) ||
		!reflect.DeepEqual(ids[bobs.ID], []string{"c3"}) || !reflect.DeepEqual(ids[older.ID], []string{"c4"}) {
		t.Errorf("ContentIDs() = %v, %v", ids, err)
	}

	// A missing owner, and the cascade when a user goes.
	if _, err := s.UpsertDeck(ctx, decks.Deck{ID: "eeeeeeeeeeeeeeee", OwnerID: 999, Name: "x", Title: "x", ContentID: "c"}, ""); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("UpsertDeck(missing owner) error = %v", err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDeck(ctx, bobs.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("bob's deck after DeleteUser: %v", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_versions WHERE deck_id = ?`, bobs.ID); n != 0 {
		t.Errorf("bob's deck still has %d versions", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search WHERE deck_id = ?`, bobs.ID); n != 0 {
		t.Errorf("bob's deck is still in deck_search")
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search`); n != 2 {
		t.Errorf("deck_search has %d rows, want alice's 2", n)
	}
}

// searchFixture stores decks for alice and bob, one minute apart in the
// order given, and returns the store.
func searchFixture(t *testing.T) (*Store, context.Context, identity.User, identity.User) {
	t.Helper()
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	t0 := time.UnixMilli(1_780_000_000_000).UTC()
	for i, d := range []struct {
		owner           identity.User
		id, title, body string
		tags            []string
	}{
		{alice, "a-case", "Case studies", "うちの導入事例を紹介します", []string{"sales", "導入"}},
		{alice, "a-cache", "Redis", "A talk about the cache layer", []string{"tech"}},
		{alice, "a-pct", "Growth", "We grew 50% last year, a_b", []string{"sales-ops"}},
		{alice, "a-title", "Cache tips", "nothing else here", []string{}},
		{bob, "b-secret", "導入 and cache", "bob's 導入事例 cache 50%", []string{"sales"}},
	} {
		at := t0.Add(time.Duration(i) * time.Minute)
		deck := decks.Deck{ID: d.id, OwnerID: d.owner.ID, Name: d.id, Title: d.title, Tags: d.tags, ContentID: "c", CreatedAt: at, UpdatedAt: at}
		if _, err := s.UpsertDeck(ctx, deck, d.body); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, alice, bob
}

func hitIDs(hits []decks.SearchHit) []string {
	ids := []string{}
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return ids
}

func TestSearchDecks(t *testing.T) {
	s, ctx, alice, _ := searchFixture(t)
	for _, tt := range []struct {
		name  string
		terms []string
		tag   string
		want  []string
	}{
		{"everything, newest first", nil, "", []string{"a-title", "a-pct", "a-cache", "a-case"}},
		{"Japanese substring", []string{"導入"}, "", []string{"a-case"}},
		{"two characters", []string{"事例"}, "", []string{"a-case"}},
		{"ASCII case", []string{"CACHE"}, "", []string{"a-title", "a-cache"}},
		{"both words", []string{"cache", "layer"}, "", []string{"a-cache"}},
		{"both words, one missing", []string{"cache", "導入"}, "", []string{}},
		{"in the tags", []string{"tech"}, "", []string{"a-cache"}},
		{"literal percent", []string{"50%"}, "", []string{"a-pct"}},
		{"percent is not a wildcard", []string{"%"}, "", []string{"a-pct"}},
		{"underscore is not a wildcard", []string{"a_b"}, "", []string{"a-pct"}},
		{"underscore, no match", []string{"t_lk"}, "", []string{}},
		{"tag", nil, "sales", []string{"a-case"}},
		{"tag is exact", nil, "sale", []string{}},
		{"tag in Japanese", nil, "導入", []string{"a-case"}},
		{"tag and term", []string{"cache"}, "tech", []string{"a-cache"}},
		{"tag and a term it lacks", []string{"導入"}, "tech", []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			hits, err := s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, tt.terms, tt.tag)
			if err != nil {
				t.Fatal(err)
			}
			if got := hitIDs(hits); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("SearchDecks(%q, %q) = %v, want %v", tt.terms, tt.tag, got, tt.want)
			}
		})
	}

	hits, err := s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, []string{"導入"}, "")
	if err != nil || len(hits) != 1 || hits[0].Body != "うちの導入事例を紹介します" ||
		!reflect.DeepEqual(hits[0].Tags, []string{"sales", "導入"}) || hits[0].Title != "Case studies" {
		t.Errorf("hit = %+v, %v", hits, err)
	}
	if hits, _ := s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, nil, ""); hits[0].Body != "" {
		t.Errorf("without terms Body = %q", hits[0].Body)
	}
	if hits, err := s.SearchDecks(ctx, decks.Viewer{UserID: 999}, []string{"cache"}, ""); err != nil || hits == nil || len(hits) != 0 {
		t.Errorf("SearchDecks(nobody) = %#v, %v", hits, err)
	}
}

// Another owner's deck never comes back, whatever matches it.
func TestSearchDecksOwnDecksOnly(t *testing.T) {
	s, ctx, alice, bob := searchFixture(t)
	for _, q := range [][]string{{"導入"}, {"cache"}, {"bob"}, {"50%"}, nil} {
		for _, tag := range []string{"", "sales"} {
			hits, err := s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, q, tag)
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range hits {
				if h.OwnerID != alice.ID {
					t.Errorf("alice's search %q tag %q got %s", q, tag, h.ID)
				}
			}
		}
	}
	if got := hitIDs(must(s.SearchDecks(ctx, decks.Viewer{UserID: bob.ID}, []string{"bob"}, "sales"))); !reflect.DeepEqual(got, []string{"b-secret"}) {
		t.Errorf("bob's search = %v", got)
	}
}

func TestSearchDecksTitleFirst(t *testing.T) {
	s, ctx, alice, _ := searchFixture(t)
	// a-cache is older than a-title but only a-title has cache in its title.
	// Publishing a-cache again makes it the newest; the title still wins.
	at := time.UnixMilli(1_790_000_000_000).UTC()
	if _, err := s.UpsertDeck(ctx, decks.Deck{ID: "x", OwnerID: alice.ID, Name: "a-cache", Title: "Redis", ContentID: "c2", CreatedAt: at, UpdatedAt: at}, "the cache again"); err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(must(s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, []string{"cache"}, ""))); !reflect.DeepEqual(got, []string{"a-title", "a-cache"}) {
		t.Errorf("order = %v, want the title match first", got)
	}
	if got := hitIDs(must(s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, nil, ""))); got[0] != "a-cache" {
		t.Errorf("without terms the newest is %v", got)
	}
}

// Publishing again replaces the searched text and the tags.
func TestSearchDecksAfterReplace(t *testing.T) {
	s, ctx, alice, _ := searchFixture(t)
	at := time.UnixMilli(1_790_000_000_000).UTC()
	if _, err := s.UpsertDeck(ctx, decks.Deck{ID: "x", OwnerID: alice.ID, Name: "a-case", Title: "Roadmap", Tags: []string{"plan"}, ContentID: "c2", CreatedAt: at, UpdatedAt: at}, "新しい計画"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		terms []string
		tag   string
		want  []string
	}{
		{[]string{"導入"}, "", []string{}},
		{[]string{"Case studies"}, "", []string{}},
		{nil, "sales", []string{}},
		{[]string{"計画"}, "", []string{"a-case"}},
		{[]string{"roadmap"}, "", []string{"a-case"}},
		{nil, "plan", []string{"a-case"}},
	} {
		if got := hitIDs(must(s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, tt.terms, tt.tag))); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("SearchDecks(%q, %q) = %v, want %v", tt.terms, tt.tag, got, tt.want)
		}
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search WHERE deck_id = 'a-case'`); n != 1 {
		t.Errorf("%d search rows for a-case", n)
	}
}

// The terms are looked up in the trigram index, not by reading every row.
func TestSearchDecksUsesIndex(t *testing.T) {
	s, ctx := openTest(t)
	query, args := searchQuery(decks.Viewer{UserID: 1}, []string{"cache", "導入事例"}, "sales")
	rows, err := s.db.QueryContext(ctx, `EXPLAIN QUERY PLAN `+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	got := strings.Join(plan, "\n")
	for _, want := range []string{"VIRTUAL TABLE INDEX 0:L", "SEARCH d USING INDEX"} {
		if !strings.Contains(got, want) {
			t.Errorf("query plan lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "VIRTUAL TABLE INDEX 0:\n") || strings.HasSuffix(got, "VIRTUAL TABLE INDEX 0:") {
		t.Errorf("query plan scans deck_search:\n%s", got)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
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

// A deck stored before migration 5 has no search row until IndexDeck.
func TestIndexDeckAfterUpgrade(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	old, err := open(ctx, dir, migrations[:4])
	if err != nil {
		t.Fatal(err)
	}
	alice := mustUser(t, old, ctx, "alice", identity.RoleUser)
	if _, err := old.db.ExecContext(ctx, `INSERT INTO decks (id, owner_id, name, title, content_id, created_at, updated_at)
		VALUES ('old', ?, 'old', 'Old deck', 'c1', 1, 1)`, alice.ID); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fresh := decks.Deck{ID: "new", OwnerID: alice.ID, Name: "new", Title: "New", ContentID: "c", CreatedAt: time.UnixMilli(2), UpdatedAt: time.UnixMilli(2)}
	if _, err := s.UpsertDeck(ctx, fresh, "new body"); err != nil {
		t.Fatal(err)
	}
	list, err := s.UnindexedDecks(ctx)
	if err != nil || len(list) != 1 || list[0].ID != "old" || list[0].Tags == nil || len(list[0].Tags) != 0 {
		t.Fatalf("UnindexedDecks() = %#v, %v", list, err)
	}
	if hits := must(s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, []string{"deck"}, "")); len(hits) != 0 {
		t.Errorf("before IndexDeck the old deck is found: %v", hitIDs(hits))
	}

	// A content ID the deck no longer has writes nothing.
	if err := s.IndexDeck(ctx, "old", "c0", []string{"x"}, "stale"); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("IndexDeck(stale content) = %v, want ErrNotFound", err)
	}
	if err := s.IndexDeck(ctx, "missing", "c1", nil, ""); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("IndexDeck(missing deck) = %v, want ErrNotFound", err)
	}
	if err := s.IndexDeck(ctx, "old", "c1", []string{"sales", "導入"}, "うちの導入事例"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		terms []string
		tag   string
	}{{[]string{"old deck"}, ""}, {[]string{"導入事例"}, ""}, {[]string{"sales"}, ""}, {nil, "導入"}} {
		if got := hitIDs(must(s.SearchDecks(ctx, decks.Viewer{UserID: alice.ID}, tt.terms, tt.tag))); !reflect.DeepEqual(got, []string{"old"}) {
			t.Errorf("SearchDecks(%q, %q) = %v, want old", tt.terms, tt.tag, got)
		}
	}
	if got, _ := s.GetDeck(ctx, "old"); !reflect.DeepEqual(got.Tags, []string{"sales", "導入"}) {
		t.Errorf("tags = %q", got.Tags)
	}
	if list, err := s.UnindexedDecks(ctx); err != nil || len(list) != 0 {
		t.Errorf("UnindexedDecks() after = %v, %v", list, err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_search`); n != 2 {
		t.Errorf("deck_search has %d rows", n)
	}
}
