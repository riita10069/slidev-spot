// Package storetest is the contract every deck store keeps: the same
// scenarios run on the SQLite store and on any other backend, through the
// methods of auth.Repository and decks.Repository only, so the results (and
// their order) are the same whichever database holds the rows. Only tests
// import it.
package storetest

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// Store is what a backend gives the contract: the auth, the deck and the
// usage repository.
type Store interface {
	auth.Repository
	decks.Repository
	usage.Repository
}

// Run runs every scenario of the contract as a subtest, one after the
// other. Each scenario calls open for a fresh, empty, migrated store; open
// registers its own cleanup. Times are given at millisecond precision in
// UTC, and the store must give them back the same (time.Time values equal
// with ==, so in time.UTC).
func Run(t *testing.T, open func(t *testing.T) Store) {
	for _, sc := range []struct {
		name string
		run  func(t *testing.T, s Store)
	}{
		{"DeckRows", testDeckRows},
		{"VisibilityMatrix", testVisibilityMatrix},
		{"LeavingAGroupHidesItsDecks", testLeavingAGroupHidesItsDecks},
		{"DeletedGroupNeverWidens", testDeletedGroupNeverWidens},
		{"SetVisibility", testSetVisibility},
		{"RepublishKeepsVisibility", testRepublishKeepsVisibility},
		{"Versions", testVersions},
		{"AddVersion", testAddVersion},
		{"DeleteUserRemovesDecks", testDeleteUserRemovesDecks},
		{"DeleteDeck", testDeleteDeck},
		{"ShareLinks", testShareLinks},
		{"ShareLinkVersion", testShareLinkVersion},
		{"AddView", testAddView},
		{"ViewStats", testViewStats},
		{"ViewStatsRecent", testViewStatsRecent},
		{"ViewStatsMissingDeck", testViewStatsMissingDeck},
		{"Search", testSearch},
		{"SearchBody", testSearchBody},
		{"SearchTitleFirstAfterRepublish", testSearchTitleFirstAfterRepublish},
		{"SearchAfterRepublish", testSearchAfterRepublish},
		{"IndexDeck", testIndexDeck},
		{"GetOrCreateSecret", testGetOrCreateSecret},
		{"OperationCounts", testOperationCounts},
	} {
		t.Run(sc.name, func(t *testing.T) { sc.run(t, open(t)) })
	}
}

// t0 is the base time of the scenarios, with milliseconds.
var t0 = time.Date(2026, 5, 1, 14, 30, 0, 123_000_000, time.UTC)

// must returns v, and panics, failing the test, on an error.
func must[T any](v T, err error) T {
	if err != nil {
		panic(fmt.Sprintf("storetest: unexpected error: %v", err))
	}
	return v
}

func wantNotFound(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("%s error = %v, want ErrNotFound", what, err)
	}
}

func mustUser(t *testing.T, s Store, name string, role identity.Role) identity.User {
	t.Helper()
	u, err := s.CreateUser(t.Context(), name, role, "hash-"+name)
	if err != nil {
		t.Fatalf("CreateUser(%q) error = %v", name, err)
	}
	return u
}

func mustGroup(t *testing.T, s Store, name string) identity.Group {
	t.Helper()
	g, err := s.CreateGroup(t.Context(), name)
	if err != nil {
		t.Fatalf("CreateGroup(%q) error = %v", name, err)
	}
	return g
}

func addMember(t *testing.T, s Store, g identity.Group, users ...identity.User) {
	t.Helper()
	for _, u := range users {
		if err := s.AddMember(t.Context(), g.ID, u.ID); err != nil {
			t.Fatalf("AddMember(%s, %s) error = %v", g.Name, u.Username, err)
		}
	}
}

// putDeck publishes the owner's deck of the name (and the ID, for a new
// one), titled "Title <name>" with the tag t and the body "the word is
// here", updated at at.
func putDeck(t *testing.T, s Store, owner identity.User, name string, at time.Time) decks.Deck {
	t.Helper()
	return publish(t, s, decks.Deck{ID: name, OwnerID: owner.ID, Name: name, Title: "Title " + name,
		Tags: []string{"t"}, ContentID: "c-" + name, CreatedAt: at, UpdatedAt: at}, "the word is here")
}

func publish(t *testing.T, s Store, d decks.Deck, body string) decks.Deck {
	t.Helper()
	stored, err := s.UpsertDeck(t.Context(), d, body)
	if err != nil {
		t.Fatalf("UpsertDeck(%s) error = %v", d.Name, err)
	}
	return stored
}

func setVisibility(t *testing.T, s Store, id string, v decks.Visibility, groups ...int64) {
	t.Helper()
	if err := s.SetVisibility(t.Context(), id, v, groups); err != nil {
		t.Fatalf("SetVisibility(%s, %s, %v) = %v", id, v, groups, err)
	}
}

// viewerOf is the viewer of the user as decks.Service.ViewerOf makes it,
// with the groups read now; the zero user is the signed-out viewer.
func viewerOf(t *testing.T, s Store, u identity.User) decks.Viewer {
	t.Helper()
	if u.ID == 0 {
		return decks.Viewer{}
	}
	return decks.Viewer{UserID: u.ID, GroupIDs: must(s.UserGroupIDs(t.Context(), u.ID))}
}

func deckIDs(list []decks.Deck) []string {
	ids := []string{}
	for _, d := range list {
		ids = append(ids, d.ID)
	}
	return ids
}

func hitIDs(hits []decks.SearchHit) []string {
	ids := []string{}
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return ids
}

func linkIDs(list []decks.ShareLink) []int64 {
	ids := []int64{}
	for _, l := range list {
		ids = append(ids, l.ID)
	}
	return ids
}

func search(t *testing.T, s Store, v decks.Viewer, terms []string, tag string) []decks.SearchHit {
	t.Helper()
	hits, err := s.SearchDecks(t.Context(), v, terms, tag)
	if err != nil {
		t.Fatalf("SearchDecks(%q, %q) error = %v", terms, tag, err)
	}
	if hits == nil {
		t.Errorf("SearchDecks(%q, %q) = nil, want a non-nil slice", terms, tag)
	}
	return hits
}

func list(t *testing.T, s Store, v decks.Viewer) []decks.Deck {
	t.Helper()
	l, err := s.ListVisibleDecks(t.Context(), v)
	if err != nil {
		t.Fatalf("ListVisibleDecks(%+v) error = %v", v, err)
	}
	if l == nil {
		t.Errorf("ListVisibleDecks(%+v) = nil, want a non-nil slice", v)
	}
	return l
}

// UpsertDeck stores a new deck as given (private, version 1, tags never
// nil); the same owner and name keeps the ID and the creation time; names
// are per owner and case-sensitive; a missing owner is ErrNotFound.
func testDeckRows(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)

	d := decks.Deck{ID: "aaaaaaaaaaaaaaaa", OwnerID: alice.ID, Name: "pitch", Title: "Pitch", Tags: []string{"sales", "導入"},
		ContentID: "c1", Version: 1, Visibility: decks.VisibilityPrivate, CreatedAt: t0, UpdatedAt: t0}
	if stored, err := s.UpsertDeck(ctx, d, "body"); err != nil || !reflect.DeepEqual(stored, d) {
		t.Fatalf("UpsertDeck() = %+v, %v; want %+v", stored, err, d)
	}
	again := decks.Deck{ID: "bbbbbbbbbbbbbbbb", OwnerID: alice.ID, Name: "pitch", Title: "Pitch 2", ContentID: "c2",
		CreatedAt: t0.Add(time.Hour), UpdatedAt: t0.Add(time.Hour)}
	want := decks.Deck{ID: d.ID, OwnerID: alice.ID, Name: "pitch", Title: "Pitch 2", Tags: []string{}, ContentID: "c2",
		Version: 2, Visibility: decks.VisibilityPrivate, CreatedAt: t0, UpdatedAt: t0.Add(time.Hour)}
	if stored, err := s.UpsertDeck(ctx, again, "body 2"); err != nil || !reflect.DeepEqual(stored, want) {
		t.Fatalf("second UpsertDeck() = %+v, %v; want %+v", stored, err, want)
	}
	if got, err := s.GetDeck(ctx, d.ID); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("GetDeck() = %+v, %v; want %+v", got, err, want)
	}
	_, err := s.GetDeck(ctx, "nope")
	wantNotFound(t, "GetDeck(missing)", err)

	bobs := publish(t, s, decks.Deck{ID: "cccccccccccccccc", OwnerID: bob.ID, Name: "pitch", Title: "Bob", ContentID: "c3",
		CreatedAt: t0, UpdatedAt: t0.Add(2 * time.Hour)}, "")
	if bobs.ID != "cccccccccccccccc" || bobs.Version != 1 {
		t.Errorf("bob's deck of the same name = %+v, want its own deck at version 1", bobs)
	}
	older := publish(t, s, decks.Deck{ID: "dddddddddddddddd", OwnerID: alice.ID, Name: "older", Title: "Older", ContentID: "c4",
		CreatedAt: t0, UpdatedAt: t0.Add(time.Minute)}, "")

	if got, err := s.GetDeckByName(ctx, bob.ID, "pitch"); err != nil || got.ID != bobs.ID {
		t.Errorf("GetDeckByName(bob, pitch) = %+v, %v", got, err)
	}
	_, err = s.GetDeckByName(ctx, alice.ID, "Pitch")
	wantNotFound(t, "GetDeckByName(Pitch), names are case-sensitive,", err)
	_, err = s.GetDeckByName(ctx, alice.ID, "missing")
	wantNotFound(t, "GetDeckByName(missing)", err)

	// Alice's own decks, the latest updated first; bob's private deck is not hers.
	if got := deckIDs(list(t, s, viewerOf(t, s, alice))); !slices.Equal(got, []string{d.ID, older.ID}) {
		t.Errorf("ListVisibleDecks(alice) = %v, want %v", got, []string{d.ID, older.ID})
	}
	if got := list(t, s, decks.Viewer{UserID: 999}); len(got) != 0 {
		t.Errorf("ListVisibleDecks(no such user) = %v", deckIDs(got))
	}

	_, err = s.UpsertDeck(ctx, decks.Deck{ID: "eeeeeeeeeeeeeeee", OwnerID: 999, Name: "x", Title: "x", ContentID: "c",
		CreatedAt: t0, UpdatedAt: t0}, "")
	wantNotFound(t, "UpsertDeck(missing owner)", err)
	_, err = s.GetDeck(ctx, "eeeeeeeeeeeeeeee")
	wantNotFound(t, "GetDeck of the refused deck", err)
}

// Every way of listing returns exactly the decks Deck.VisibleTo lets the
// viewer see, for every level and viewer; signed out, lists are empty.
func testVisibilityMatrix(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	member := mustUser(t, s, "member", identity.RoleUser)
	other := mustUser(t, s, "other", identity.RoleAdmin) // no admin override
	team := mustGroup(t, s, "team")
	solo := mustGroup(t, s, "solo")
	addMember(t, s, team, owner, member)
	addMember(t, s, solo, owner)

	levels := []struct {
		id     string
		v      decks.Visibility
		groups []int64
	}{
		{"private", decks.VisibilityPrivate, nil},
		{"groups-team", decks.VisibilityGroups, []int64{team.ID}},
		{"groups-solo", decks.VisibilityGroups, []int64{solo.ID}},
		{"signed-in", decks.VisibilitySignedIn, nil},
		{"public", decks.VisibilityPublic, nil},
	}
	var all []decks.Deck
	for i, l := range levels {
		putDeck(t, s, owner, l.id, t0.Add(time.Duration(len(levels)-i)*time.Minute))
		setVisibility(t, s, l.id, l.v, l.groups...)
		d := must(s.GetDeck(ctx, l.id))
		if d.Visibility != l.v {
			t.Errorf("GetDeck(%s).Visibility = %s, want %s", l.id, d.Visibility, l.v)
		}
		if l.v == decks.VisibilityGroups {
			if !slices.Equal(d.GroupIDs, l.groups) {
				t.Errorf("GetDeck(%s).GroupIDs = %v, want %v", l.id, d.GroupIDs, l.groups)
			}
		} else if len(d.GroupIDs) != 0 {
			t.Errorf("GetDeck(%s).GroupIDs = %v, want none", l.id, d.GroupIDs)
		}
		all = append(all, d)
	}

	for _, tt := range []struct {
		name string
		user identity.User
		want []string
	}{
		{"owner", owner, []string{"private", "groups-team", "groups-solo", "signed-in", "public"}},
		{"group member", member, []string{"groups-team", "signed-in", "public"}},
		{"admin who is no member", other, []string{"signed-in", "public"}},
		{"signed out", identity.User{}, []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := viewerOf(t, s, tt.user)
			// The rule in Go, with lists empty when signed out.
			rule := []string{}
			for _, d := range all {
				if d.VisibleTo(v) && v.UserID > 0 {
					rule = append(rule, d.ID)
				}
			}
			if !slices.Equal(rule, tt.want) {
				t.Fatalf("VisibleTo gives %v, want %v", rule, tt.want)
			}
			if got := deckIDs(list(t, s, v)); !slices.Equal(got, tt.want) {
				t.Errorf("ListVisibleDecks = %v, want %v", got, tt.want)
			}
			for _, q := range []struct {
				terms []string
				tag   string
			}{{nil, ""}, {[]string{"word"}, ""}, {[]string{"title"}, ""}, {nil, "t"}, {[]string{"word"}, "t"}} {
				if got := hitIDs(search(t, s, v, q.terms, q.tag)); !slices.Equal(got, tt.want) {
					t.Errorf("SearchDecks(%q, %q) = %v, want %v", q.terms, q.tag, got, tt.want)
				}
			}
		})
	}
}

// Memberships are read fresh, so leaving a group hides its decks on the
// next query, for local and IdP groups alike.
func testLeavingAGroupHidesItsDecks(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	local := mustUser(t, s, "local", identity.RoleUser)
	sso := must(s.UpsertOIDCUser(ctx, "https://idp.example", "sub-1", "sso"))
	team := mustGroup(t, s, "team")
	addMember(t, s, team, owner, local)
	if err := s.ReplaceIdPGroups(ctx, sso.ID, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceIdPGroups(ctx, owner.ID, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	eng := must(s.UserGroupIDs(ctx, sso.ID))
	if len(eng) != 1 {
		t.Fatalf("UserGroupIDs(sso) = %v, want the one IdP group", eng)
	}
	putDeck(t, s, owner, "local-deck", t0)
	setVisibility(t, s, "local-deck", decks.VisibilityGroups, team.ID)
	putDeck(t, s, owner, "idp-deck", t0.Add(time.Minute))
	setVisibility(t, s, "idp-deck", decks.VisibilityGroups, eng[0])

	sees := func(u identity.User, id string) bool {
		t.Helper()
		v := viewerOf(t, s, u)
		listed := slices.Contains(deckIDs(list(t, s, v)), id)
		for _, terms := range [][]string{nil, {"word"}} {
			if found := slices.Contains(hitIDs(search(t, s, v, terms, "")), id); found != listed {
				t.Errorf("%s for %s: listed %v, found by %q %v", id, u.Username, listed, terms, found)
			}
		}
		return listed
	}
	if !sees(local, "local-deck") || !sees(sso, "idp-deck") {
		t.Fatal("members do not see their group's decks")
	}
	if sees(local, "idp-deck") || sees(sso, "local-deck") {
		t.Error("a user sees the deck of a group they are not in")
	}
	if err := s.RemoveMember(ctx, team.ID, local.ID); err != nil {
		t.Fatal(err)
	}
	if sees(local, "local-deck") {
		t.Error("a removed member still sees the group's deck")
	}
	// The next SSO sign-in drops the IdP group.
	if err := s.ReplaceIdPGroups(ctx, sso.ID, []string{"other"}); err != nil {
		t.Fatal(err)
	}
	if sees(sso, "idp-deck") {
		t.Error("the SSO user still sees the deck of a group the IdP dropped")
	}
	if !sees(owner, "idp-deck") || !sees(owner, "local-deck") {
		t.Error("the owner lost their decks")
	}
}

// A deleted group never widens a deck: its groups deck is then its owner's
// only.
func testDeletedGroupNeverWidens(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	member := mustUser(t, s, "member", identity.RoleUser)
	other := mustUser(t, s, "other", identity.RoleAdmin)
	team := mustGroup(t, s, "team")
	addMember(t, s, team, owner, member)
	putDeck(t, s, owner, "deck", t0)
	setVisibility(t, s, "deck", decks.VisibilityGroups, team.ID)
	if err := s.DeleteGroup(ctx, team.ID); err != nil {
		t.Fatal(err)
	}
	d := must(s.GetDeck(ctx, "deck"))
	if d.Visibility != decks.VisibilityGroups || len(d.GroupIDs) != 0 {
		t.Fatalf("GetDeck() = %s %v, want groups with none", d.Visibility, d.GroupIDs)
	}
	if groups := must(s.DeckGroups(ctx, "deck")); len(groups) != 0 {
		t.Errorf("DeckGroups() = %+v, want none", groups)
	}
	// A new group of the same name gets another ID and nothing of the old.
	again := mustGroup(t, s, "team")
	if again.ID == team.ID {
		t.Errorf("the new group reused ID %d", team.ID)
	}
	addMember(t, s, again, member)
	for _, u := range []identity.User{member, other, {}} {
		v := viewerOf(t, s, u)
		if d.VisibleTo(v) || len(list(t, s, v)) != 0 || len(search(t, s, v, nil, "")) != 0 || len(search(t, s, v, []string{"word"}, "")) != 0 {
			t.Errorf("user %d sees the deck of a deleted group", u.ID)
		}
	}
	if got := deckIDs(list(t, s, viewerOf(t, s, owner))); !slices.Equal(got, []string{"deck"}) {
		t.Errorf("the owner's list = %v, want the deck", got)
	}
}

// SetVisibility replaces the groups; DeckGroups and UserGroups are by name;
// a missing deck is ErrNotFound and a missing group ErrInvalidGroups,
// changing nothing.
func testSetVisibility(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	b := mustGroup(t, s, "b-team")
	a := mustGroup(t, s, "a-team")
	putDeck(t, s, owner, "deck", t0)
	if got := must(s.UserGroupIDs(ctx, owner.ID)); got == nil || len(got) != 0 {
		t.Errorf("UserGroupIDs(no groups) = %#v, want empty", got)
	}
	if got := must(s.UserGroups(ctx, owner.ID)); got == nil || len(got) != 0 {
		t.Errorf("UserGroups(no groups) = %#v, want empty", got)
	}
	addMember(t, s, b, owner)
	addMember(t, s, a, owner)
	if got := must(s.UserGroups(ctx, owner.ID)); !reflect.DeepEqual(got, []identity.Group{a, b}) {
		t.Errorf("UserGroups() = %+v, want a-team, b-team", got)
	}
	if got := must(s.UserGroupIDs(ctx, owner.ID)); !slices.Equal(got, []int64{b.ID, a.ID}) {
		t.Errorf("UserGroupIDs() = %v, want by ID %v", got, []int64{b.ID, a.ID})
	}

	setVisibility(t, s, "deck", decks.VisibilityGroups, b.ID, a.ID)
	if got := must(s.DeckGroups(ctx, "deck")); !reflect.DeepEqual(got, []identity.Group{a, b}) {
		t.Errorf("DeckGroups() = %+v, want a-team, b-team", got)
	}
	if got := must(s.GetDeck(ctx, "deck")).GroupIDs; !slices.Equal(got, []int64{b.ID, a.ID}) {
		t.Errorf("GroupIDs = %v, want by ID %v", got, []int64{b.ID, a.ID})
	}
	setVisibility(t, s, "deck", decks.VisibilityGroups, a.ID)
	if got := must(s.GetDeck(ctx, "deck")).GroupIDs; !slices.Equal(got, []int64{a.ID}) {
		t.Errorf("GroupIDs after replacing = %v, want %v", got, []int64{a.ID})
	}
	// Another level clears the groups.
	setVisibility(t, s, "deck", decks.VisibilitySignedIn)
	if got := must(s.DeckGroups(ctx, "deck")); got == nil || len(got) != 0 {
		t.Errorf("DeckGroups() after signed_in = %#v, want empty", got)
	}
	if got := must(s.GetDeck(ctx, "deck")); got.Visibility != decks.VisibilitySignedIn || got.GroupIDs != nil {
		t.Errorf("GetDeck() = %s %v, want signed_in without groups", got.Visibility, got.GroupIDs)
	}

	wantNotFound(t, "SetVisibility(missing deck)", s.SetVisibility(ctx, "missing", decks.VisibilityPublic, nil))
	if err := s.SetVisibility(ctx, "deck", decks.VisibilityGroups, []int64{a.ID, 999}); !errors.Is(err, decks.ErrInvalidGroups) {
		t.Errorf("SetVisibility(missing group) = %v, want ErrInvalidGroups", err)
	}
	if got := must(s.GetDeck(ctx, "deck")); got.Visibility != decks.VisibilitySignedIn || len(got.GroupIDs) != 0 {
		t.Errorf("after a refused SetVisibility: %s %v", got.Visibility, got.GroupIDs)
	}
	if got := must(s.DeckGroups(ctx, "deck")); len(got) != 0 {
		t.Errorf("DeckGroups() after a refused SetVisibility = %+v", got)
	}
}

// Publishing again keeps the ID, the creation time, the level and the
// groups; a new deck is private whatever it is given.
func testRepublishKeepsVisibility(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	team := mustGroup(t, s, "team")
	addMember(t, s, team, owner)
	d := putDeck(t, s, owner, "deck", t0)
	if d.Visibility != decks.VisibilityPrivate || d.GroupIDs != nil || d.Version != 1 {
		t.Fatalf("new deck = %s %v version %d, want private at version 1", d.Visibility, d.GroupIDs, d.Version)
	}
	pub := publish(t, s, decks.Deck{ID: "fresh", OwnerID: owner.ID, Name: "fresh", Title: "x", ContentID: "c",
		Visibility: decks.VisibilityPublic, CreatedAt: t0, UpdatedAt: t0}, "")
	if pub.Visibility != decks.VisibilityPrivate {
		t.Errorf("a new deck given public is stored %s, want private", pub.Visibility)
	}

	setVisibility(t, s, d.ID, decks.VisibilityGroups, team.ID)
	at := t0.Add(time.Hour)
	again := publish(t, s, decks.Deck{ID: "ignored", OwnerID: owner.ID, Name: "deck", Title: "v2", ContentID: "c2",
		Visibility: decks.VisibilityPrivate, CreatedAt: at, UpdatedAt: at}, "")
	if again.ID != d.ID || again.CreatedAt != t0 || again.UpdatedAt != at || again.Version != 2 || again.Visibility != decks.VisibilityGroups {
		t.Errorf("republish = %+v; want ID %s, created %v, updated %v, version 2, groups", again, d.ID, t0, at)
	}
	got := must(s.GetDeck(ctx, d.ID))
	if got.Visibility != decks.VisibilityGroups || !slices.Equal(got.GroupIDs, []int64{team.ID}) || got.ContentID != "c2" ||
		got.Version != 2 || got.CreatedAt != t0 || got.Title != "v2" {
		t.Errorf("GetDeck() after republish = %+v", got)
	}
	if _, err := s.GetDeck(ctx, "ignored"); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("the republish made a deck of its own ID: %v", err)
	}
}

// Every publish of a name adds the next version; the earlier ones stay as
// they were published.
func testVersions(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)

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
			t.Fatalf("publish %d got ID %s, want %s", i+1, d.ID, id)
		}
	}
	// Bob's deck of the same name counts its own versions.
	if d, err := s.UpsertDeck(ctx, decks.Deck{ID: "bobs", OwnerID: bob.ID, Name: "pitch", Title: "Bob", ContentID: "b1",
		CreatedAt: t0, UpdatedAt: t0}, ""); err != nil || d.Version != 1 {
		t.Fatalf("bob's UpsertDeck() = %+v, %v; want version 1", d, err)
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
	for _, w := range want {
		if got, err := s.GetVersion(ctx, id, w.Number); err != nil || !reflect.DeepEqual(got, w) {
			t.Errorf("GetVersion(%d) = %+v, %v; want %+v", w.Number, got, err, w)
		}
	}
	for _, tt := range []struct {
		deck string
		n    int
	}{{id, 4}, {id, 0}, {id, -1}, {"bobs", 2}, {"missing", 1}} {
		_, err := s.GetVersion(ctx, tt.deck, tt.n)
		wantNotFound(t, fmt.Sprintf("GetVersion(%s, %d)", tt.deck, tt.n), err)
	}
	if got, err := s.ListVersions(ctx, "missing"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("ListVersions(missing) = %#v, %v; want an empty list", got, err)
	}
	if ids, err := s.ContentIDs(ctx); err != nil || !reflect.DeepEqual(ids, map[string][]string{id: {"c1", "c2", "c3"}, "bobs": {"b1"}}) {
		t.Errorf("ContentIDs() = %v, %v", ids, err)
	}
}

// AddVersion adds the next version over an existing content and points the
// deck and its searchable text at it; a missing deck writes nothing.
func testAddVersion(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	for i, c := range []string{"c1", "c2"} {
		at := t0.Add(time.Duration(i) * time.Hour)
		publish(t, s, decks.Deck{ID: "d", OwnerID: alice.ID, Name: "pitch", Title: "T" + c,
			Tags: []string{"tag" + c}, ContentID: c, CreatedAt: at, UpdatedAt: at}, "body of "+c)
	}
	at := t0.Add(5 * time.Hour)
	d, err := s.AddVersion(ctx, "d", decks.Version{DeckID: "ignored", Number: 9, ContentID: "c1", Title: "Tc1",
		Tags: []string{"tagc1"}, PublishedBy: bob.ID, PublishedAt: at, RestoredFrom: 1}, "body of c1")
	want := decks.Deck{ID: "d", OwnerID: alice.ID, Name: "pitch", Title: "Tc1", Tags: []string{"tagc1"}, ContentID: "c1",
		Version: 3, Visibility: decks.VisibilityPrivate, CreatedAt: t0, UpdatedAt: at}
	if err != nil || !reflect.DeepEqual(d, want) {
		t.Fatalf("AddVersion() = %+v, %v; want %+v", d, err, want)
	}
	if got, err := s.GetDeck(ctx, "d"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("GetDeck() after AddVersion = %+v, %v; want %+v", got, err, want)
	}
	wantV := decks.Version{DeckID: "d", Number: 3, ContentID: "c1", Title: "Tc1", Tags: []string{"tagc1"},
		PublishedBy: bob.ID, PublisherName: "bob", PublishedAt: at, RestoredFrom: 1}
	if v, err := s.GetVersion(ctx, "d", 3); err != nil || !reflect.DeepEqual(v, wantV) {
		t.Errorf("GetVersion(3) = %+v, %v; want %+v", v, err, wantV)
	}
	if v, err := s.GetVersion(ctx, "d", 2); err != nil || v.ContentID != "c2" || v.RestoredFrom != 0 {
		t.Errorf("GetVersion(2) = %+v, %v; want c2, not restored", v, err)
	}
	if got := must(s.ListVersions(ctx, "d")); len(got) != 3 || got[0].Number != 3 || got[0].RestoredFrom != 1 {
		t.Errorf("ListVersions() = %+v", got)
	}
	// The searchable text is the restored one's.
	v := viewerOf(t, s, alice)
	if got := hitIDs(search(t, s, v, []string{"body of c1"}, "")); !slices.Equal(got, []string{"d"}) {
		t.Errorf("search of the restored body = %v", got)
	}
	if got := hitIDs(search(t, s, v, []string{"body of c2"}, "")); len(got) != 0 {
		t.Errorf("search of the replaced body = %v", got)
	}
	if got := hitIDs(search(t, s, v, nil, "tagc1")); !slices.Equal(got, []string{"d"}) {
		t.Errorf("search by the restored tag = %v", got)
	}
	if ids := must(s.ContentIDs(ctx)); !reflect.DeepEqual(ids, map[string][]string{"d": {"c1", "c2", "c1"}}) {
		t.Errorf("ContentIDs() = %v", ids)
	}

	// A later upload counts on from the highest version.
	if d := publish(t, s, decks.Deck{ID: "d", OwnerID: alice.ID, Name: "pitch", Title: "T4", ContentID: "c4",
		CreatedAt: at.Add(time.Hour), UpdatedAt: at.Add(time.Hour)}, ""); d.Version != 4 {
		t.Errorf("UpsertDeck() after AddVersion = version %d, want 4", d.Version)
	}

	_, err = s.AddVersion(ctx, "missing", decks.Version{ContentID: "c1", Title: "x", PublishedBy: alice.ID, PublishedAt: at}, "")
	wantNotFound(t, "AddVersion(missing)", err)
	if got := must(s.ListVersions(ctx, "missing")); len(got) != 0 {
		t.Errorf("the refused AddVersion stored %+v", got)
	}
	if got := must(s.ListVersions(ctx, "d")); len(got) != 4 {
		t.Errorf("%d versions of d, want 4", len(got))
	}
}

// A user who goes takes their decks, with the versions and the links.
func testDeleteUserRemovesDecks(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	putDeck(t, s, alice, "alices", t0)
	putDeck(t, s, bob, "bobs", t0)
	putDeck(t, s, bob, "bobs", t0.Add(time.Hour))
	l := must(s.CreateShareLink(ctx, decks.ShareLink{DeckID: "bobs", CreatedAt: t0, ExpiresAt: t0.Add(time.Hour)}, "h-bob"))
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.GetDeck(ctx, "bobs")
	wantNotFound(t, "GetDeck(bob's deck after DeleteUser)", err)
	if got := must(s.ListVersions(ctx, "bobs")); len(got) != 0 {
		t.Errorf("bob's deck still has versions %+v", got)
	}
	_, err = s.GetShareLink(ctx, l.ID, t0)
	wantNotFound(t, "GetShareLink(bob's deck's link)", err)
	if ids := must(s.ContentIDs(ctx)); !reflect.DeepEqual(ids, map[string][]string{"alices": {"c-alices"}}) {
		t.Errorf("ContentIDs() = %v, want alice's only", ids)
	}
	if got := hitIDs(search(t, s, viewerOf(t, s, alice), []string{"word"}, "")); !slices.Equal(got, []string{"alices"}) {
		t.Errorf("search after DeleteUser = %v", got)
	}
}

// DeleteDeck takes the deck with its versions, links, groups, views and
// searchable text, and nothing of the owner's other decks; the name is free
// for a fresh deck afterwards.
func testDeleteDeck(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	g := mustGroup(t, s, "team")
	addMember(t, s, g, alice, bob)
	now := t0.Add(2 * time.Hour)

	putDeck(t, s, alice, "a", t0)
	if _, err := s.AddVersion(ctx, "a", decks.Version{ContentID: "c-a2", Title: "Title a", Tags: []string{"t"},
		PublishedBy: alice.ID, PublishedAt: t0.Add(time.Hour)}, "the word is here"); err != nil {
		t.Fatalf("AddVersion(a) = %v", err)
	}
	setVisibility(t, s, "a", decks.VisibilityGroups, g.ID)
	link := func(deckID string, version int64, hash string) decks.ShareLink {
		t.Helper()
		l, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: deckID, Version: version, CreatedAt: t0,
			ExpiresAt: t0.Add(24 * time.Hour)}, hash)
		if err != nil {
			t.Fatalf("CreateShareLink(%s, %s) = %v", deckID, hash, err)
		}
		return l
	}
	pinned := link("a", 1, "h-a-pinned")
	latest := link("a", 0, "h-a-latest")
	mustView(t, s, decks.View{DeckID: "a", Version: 1, ViewedAt: t0, UserID: bob.ID})
	mustView(t, s, decks.View{DeckID: "a", Version: 2, ViewedAt: t0.Add(time.Hour)})

	putDeck(t, s, alice, "b", t0)
	setVisibility(t, s, "b", decks.VisibilityGroups, g.ID)
	bLink := link("b", 0, "h-b")
	mustView(t, s, decks.View{DeckID: "b", Version: 1, ViewedAt: t0, UserID: bob.ID})
	bDeck := must(s.GetDeck(ctx, "b"))
	bVersions := must(s.ListVersions(ctx, "b"))
	bStats := must(s.ViewStats(ctx, "b", decks.ViewFilter{}, t0, 0))
	if bStats.Total != 1 {
		t.Fatalf("ViewStats(b) before DeleteDeck = %+v, want 1 view", bStats)
	}
	if got := hitIDs(search(t, s, viewerOf(t, s, alice), []string{"word"}, "")); len(got) != 2 {
		t.Fatalf("search before DeleteDeck = %v, want a and b", got)
	}

	if err := s.DeleteDeck(ctx, "a"); err != nil {
		t.Fatalf("DeleteDeck(a) = %v", err)
	}

	// Nothing of a is left.
	_, err := s.GetDeck(ctx, "a")
	wantNotFound(t, "GetDeck(a)", err)
	for _, n := range []int{1, 2} {
		_, err := s.GetVersion(ctx, "a", n)
		wantNotFound(t, fmt.Sprintf("GetVersion(a, %d)", n), err)
	}
	if got, err := s.ListVersions(ctx, "a"); err != nil || len(got) != 0 {
		t.Errorf("ListVersions(a) = %+v, %v; want none", got, err)
	}
	for _, l := range []struct {
		hash string
		id   int64
	}{{"h-a-pinned", pinned.ID}, {"h-a-latest", latest.ID}} {
		_, err := s.GetShareLinkByHash(ctx, l.hash, now)
		wantNotFound(t, "GetShareLinkByHash("+l.hash+")", err)
		_, err = s.GetShareLink(ctx, l.id, now)
		wantNotFound(t, "GetShareLink("+l.hash+")", err)
	}
	if got, err := s.ListShareLinks(ctx, "a", now); err != nil || len(got) != 0 {
		t.Errorf("ListShareLinks(a) = %+v, %v; want none", got, err)
	}
	if got, err := s.DeckGroups(ctx, "a"); err != nil || len(got) != 0 {
		t.Errorf("DeckGroups(a) = %+v, %v; want none", got, err)
	}
	noViews := decks.ViewCounts{Days: []decks.DayCount{}, Recent: []decks.RecentView{}}
	if got, err := s.ViewStats(ctx, "a", decks.ViewFilter{}, time.Time{}, 0); err != nil || !reflect.DeepEqual(got, noViews) {
		t.Errorf("ViewStats(a) = %+v, %v; want no views", got, err)
	}
	if ids := must(s.ContentIDs(ctx)); !reflect.DeepEqual(ids, map[string][]string{"b": {"c-b"}}) {
		t.Errorf("ContentIDs() = %v, want b's only", ids)
	}
	for _, u := range []identity.User{alice, bob} {
		v := viewerOf(t, s, u)
		if got := hitIDs(search(t, s, v, []string{"word"}, "")); !slices.Equal(got, []string{"b"}) {
			t.Errorf("search(word) as %s = %v, want b only", u.Username, got)
		}
		if got := hitIDs(search(t, s, v, nil, "t")); !slices.Equal(got, []string{"b"}) {
			t.Errorf("search(tag t) as %s = %v, want b only", u.Username, got)
		}
		if got := deckIDs(list(t, s, v)); !slices.Equal(got, []string{"b"}) {
			t.Errorf("ListVisibleDecks() as %s = %v, want b only", u.Username, got)
		}
	}

	wantNotFound(t, "second DeleteDeck(a)", s.DeleteDeck(ctx, "a"))
	wantNotFound(t, "DeleteDeck(missing)", s.DeleteDeck(ctx, "0123456789abcdef"))

	// b is untouched.
	if got, err := s.GetDeck(ctx, "b"); err != nil || !reflect.DeepEqual(got, bDeck) {
		t.Errorf("GetDeck(b) = %+v, %v; want %+v", got, err, bDeck)
	}
	if got, err := s.ListVersions(ctx, "b"); err != nil || !reflect.DeepEqual(got, bVersions) {
		t.Errorf("ListVersions(b) = %+v, %v; want %+v", got, err, bVersions)
	}
	if l, err := s.GetShareLinkByHash(ctx, "h-b", now); err != nil || l != bLink {
		t.Errorf("GetShareLinkByHash(h-b) = %+v, %v; want %+v", l, err, bLink)
	}
	if got := must(s.ListShareLinks(ctx, "b", now)); !reflect.DeepEqual(got, []decks.ShareLink{bLink}) {
		t.Errorf("ListShareLinks(b) = %+v, want %+v", got, bLink)
	}
	if got := must(s.DeckGroups(ctx, "b")); len(got) != 1 || got[0].ID != g.ID {
		t.Errorf("DeckGroups(b) = %+v, want team", got)
	}
	if got := must(s.ViewStats(ctx, "b", decks.ViewFilter{}, t0, 0)); !reflect.DeepEqual(got, bStats) {
		t.Errorf("ViewStats(b) = %+v, want %+v", got, bStats)
	}

	// The name is free again: a fresh deck starts at version 1. It even
	// takes the old ID, to show no row of the deleted deck was left behind.
	fresh := publish(t, s, decks.Deck{ID: "a", OwnerID: alice.ID, Name: "a", Title: "Title a",
		ContentID: "c-a3", CreatedAt: now, UpdatedAt: now}, "the word is here")
	if fresh.Version != 1 || fresh.CreatedAt != now || fresh.Visibility != decks.VisibilityPrivate {
		t.Errorf("UpsertDeck(a) after DeleteDeck = %+v; want a fresh private deck at version 1", fresh)
	}
	if got := must(s.ListVersions(ctx, "a")); len(got) != 1 || got[0].Number != 1 || got[0].ContentID != "c-a3" {
		t.Errorf("ListVersions() of the fresh deck = %+v, want its version 1 only", got)
	}
	_, err = s.GetVersion(ctx, "a", 2)
	wantNotFound(t, "GetVersion(2) of the fresh deck", err)
	if got := must(s.ListShareLinks(ctx, "a", now)); len(got) != 0 {
		t.Errorf("the fresh deck has links %+v", got)
	}
	_, err = s.GetShareLinkByHash(ctx, "h-a-pinned", now)
	wantNotFound(t, "GetShareLinkByHash(h-a-pinned) after the fresh upload", err)
	if got := must(s.DeckGroups(ctx, "a")); len(got) != 0 {
		t.Errorf("the fresh deck has groups %+v", got)
	}
	if got := must(s.ViewStats(ctx, "a", decks.ViewFilter{}, time.Time{}, 0)); !reflect.DeepEqual(got, noViews) {
		t.Errorf("ViewStats() of the fresh deck = %+v, want no views", got)
	}
}

func testShareLinks(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	now := t0
	d1 := putDeck(t, s, owner, "d1", now)
	d2 := putDeck(t, s, owner, "d2", now)
	create := func(deckID, hash string, created time.Time, ttl time.Duration) decks.ShareLink {
		t.Helper()
		l, err := s.CreateShareLink(ctx, decks.ShareLink{ID: 999, DeckID: deckID, CreatedAt: created, ExpiresAt: created.Add(ttl)}, hash)
		if err != nil {
			t.Fatalf("CreateShareLink(%s, %s) = %v", deckID, hash, err)
		}
		return l
	}
	old := create(d1.ID, "h-old", now.Add(-2*time.Hour), 3*time.Hour)
	newer := create(d1.ID, "h-new", now.Add(-time.Hour), 3*time.Hour)
	expired := create(d1.ID, "h-expired", now.Add(-3*time.Hour), time.Hour)
	other := create(d2.ID, "h-other", now, time.Hour)
	want := decks.ShareLink{ID: old.ID, DeckID: d1.ID, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(time.Hour)}
	if old.ID == 0 || old.ID == 999 || old.ID == newer.ID || old != want {
		t.Fatalf("CreateShareLink() = %+v, %+v; want a fresh ID and %+v", old, newer, want)
	}

	_, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: "nope", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, "h-x")
	wantNotFound(t, "CreateShareLink(missing deck)", err)
	if _, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: d1.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, "h-old"); err == nil {
		t.Error("a second link with the same token hash was stored")
	}

	if got := must(s.ListShareLinks(ctx, d1.ID, now)); !reflect.DeepEqual(got, []decks.ShareLink{newer, old}) {
		t.Errorf("ListShareLinks(d1) = %+v, want the live ones newest first %+v", got, []decks.ShareLink{newer, old})
	}
	if got := must(s.ListShareLinks(ctx, "nope", now)); got == nil || len(got) != 0 {
		t.Errorf("ListShareLinks(missing) = %#v, want empty", got)
	}
	// At its expiry a link is no longer listed.
	if got := linkIDs(must(s.ListShareLinks(ctx, d1.ID, old.ExpiresAt))); !slices.Equal(got, []int64{newer.ID}) {
		t.Errorf("ListShareLinks(d1) at old's expiry = %v, want %v", got, []int64{newer.ID})
	}

	if l, err := s.GetShareLinkByHash(ctx, "h-new", now); err != nil || l != newer {
		t.Errorf("GetShareLinkByHash(h-new) = %+v, %v; want %+v", l, err, newer)
	}
	if l, err := s.GetShareLink(ctx, other.ID, now); err != nil || l != other {
		t.Errorf("GetShareLink(other) = %+v, %v; want %+v", l, err, other)
	}
	// A link is dead from its expiry on, to the millisecond.
	for _, at := range []time.Time{expired.ExpiresAt, expired.ExpiresAt.Add(time.Millisecond)} {
		_, err := s.GetShareLinkByHash(ctx, "h-expired", at)
		wantNotFound(t, "GetShareLinkByHash(expired) at "+at.String(), err)
		_, err = s.GetShareLink(ctx, expired.ID, at)
		wantNotFound(t, "GetShareLink(expired) at "+at.String(), err)
	}
	before := expired.ExpiresAt.Add(-time.Millisecond)
	if l, err := s.GetShareLink(ctx, expired.ID, before); err != nil || l != expired {
		t.Errorf("GetShareLink just before expiry = %+v, %v", l, err)
	}
	if l, err := s.GetShareLinkByHash(ctx, "h-expired", before); err != nil || l != expired {
		t.Errorf("GetShareLinkByHash just before expiry = %+v, %v", l, err)
	}
	_, err = s.GetShareLinkByHash(ctx, "h-unknown", now)
	wantNotFound(t, "GetShareLinkByHash(unknown)", err)
	_, err = s.GetShareLink(ctx, other.ID+1000, now)
	wantNotFound(t, "GetShareLink(unknown)", err)

	// Deleting needs the link's own deck.
	wantNotFound(t, "DeleteShareLink(another deck)", s.DeleteShareLink(ctx, d2.ID, old.ID))
	wantNotFound(t, "DeleteShareLink(unknown id)", s.DeleteShareLink(ctx, d1.ID, other.ID+1000))
	if err := s.DeleteShareLink(ctx, d1.ID, old.ID); err != nil {
		t.Fatalf("DeleteShareLink() = %v", err)
	}
	wantNotFound(t, "second DeleteShareLink", s.DeleteShareLink(ctx, d1.ID, old.ID))
	_, err = s.GetShareLinkByHash(ctx, "h-old", now)
	wantNotFound(t, "GetShareLinkByHash(deleted)", err)

	if n, err := s.DeleteExpiredShareLinks(ctx, now); err != nil || n != 1 {
		t.Errorf("DeleteExpiredShareLinks(now) = %d, %v; want 1", n, err)
	}
	if n, err := s.DeleteExpiredShareLinks(ctx, now); err != nil || n != 0 {
		t.Errorf("DeleteExpiredShareLinks(now) again = %d, %v; want 0", n, err)
	}
	_, err = s.GetShareLink(ctx, expired.ID, before)
	wantNotFound(t, "GetShareLink(removed expired link)", err)
	// Links that expire exactly at now go too.
	if n, err := s.DeleteExpiredShareLinks(ctx, other.ExpiresAt); err != nil || n != 1 {
		t.Errorf("DeleteExpiredShareLinks(other's expiry) = %d, %v; want 1", n, err)
	}
	if got := linkIDs(must(s.ListShareLinks(ctx, d1.ID, now))); !slices.Equal(got, []int64{newer.ID}) {
		t.Errorf("ListShareLinks(d1) at the end = %v, want %v", got, []int64{newer.ID})
	}
}

// A link stores the version it is pinned to, or 0 when it follows the
// latest, and reads it back the same way everywhere.
func testShareLinkVersion(t *testing.T, s Store) {
	ctx := t.Context()
	owner := mustUser(t, s, "owner", identity.RoleUser)
	now := t0
	d := putDeck(t, s, owner, "d", now)
	putDeck(t, s, owner, "d", now.Add(time.Minute))
	var made []decks.ShareLink
	for i, version := range []int64{1, 0, 2} {
		hash := "h" + string(rune('a'+i))
		created := now.Add(time.Duration(i) * time.Minute)
		l, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: d.ID, Version: version, CreatedAt: created, ExpiresAt: created.Add(time.Hour)}, hash)
		if err != nil || l.Version != version {
			t.Fatalf("CreateShareLink(version %d) = %+v, %v", version, l, err)
		}
		if byID, err := s.GetShareLink(ctx, l.ID, now); err != nil || byID != l {
			t.Errorf("GetShareLink() = %+v, %v; want %+v", byID, err, l)
		}
		if byHash, err := s.GetShareLinkByHash(ctx, hash, now); err != nil || byHash != l {
			t.Errorf("GetShareLinkByHash() = %+v, %v; want %+v", byHash, err, l)
		}
		made = append(made, l)
	}
	want := []decks.ShareLink{made[2], made[1], made[0]}
	if got := must(s.ListShareLinks(ctx, d.ID, now)); !reflect.DeepEqual(got, want) {
		t.Errorf("ListShareLinks() = %+v, want %+v", got, want)
	}
}

func mustView(t *testing.T, s Store, v decks.View) int64 {
	t.Helper()
	id, err := s.AddView(t.Context(), v)
	if err != nil {
		t.Fatalf("AddView(%+v) error = %v", v, err)
	}
	return id
}

func day(d string, n int64) decks.DayCount { return decks.DayCount{Day: d, Count: n} }

func recent(at time.Time, version int64, username string) decks.RecentView {
	return decks.RecentView{ViewedAt: at, Version: version, Username: username}
}

func testAddView(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	putDeck(t, s, alice, "pitch", t0)

	signedIn := mustView(t, s, decks.View{ID: 99, DeckID: "pitch", Version: 1, ViewedAt: t0, UserID: bob.ID})
	anonymous := mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: t0.Add(time.Millisecond)})
	if signedIn == 0 || signedIn == 99 || anonymous == 0 || anonymous == signedIn {
		t.Errorf("AddView() IDs = %d, %d; want fresh distinct IDs", signedIn, anonymous)
	}
	want := decks.ViewCounts{Total: 2, Days: []decks.DayCount{day("2026-05-01", 2)},
		Recent: []decks.RecentView{recent(t0.Add(time.Millisecond), 1, ""), recent(t0, 1, "bob")}}
	if got, err := s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, 0); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ViewStats() = %+v, %v; want %+v", got, err, want)
	}

	for _, v := range []decks.View{
		{DeckID: "pitch", Version: 2, ViewedAt: t0},
		{DeckID: "pitch", Version: 0, ViewedAt: t0},
		{DeckID: "missing", Version: 1, ViewedAt: t0},
		{DeckID: "pitch", Version: 1, ViewedAt: t0, UserID: bob.ID + 100},
	} {
		_, err := s.AddView(ctx, v)
		if !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("AddView(%+v) error = %v, want ErrNotFound", v, err)
		}
	}
	if got := must(s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, 0)); got.Total != 2 {
		t.Errorf("refused views were stored: total %d", got.Total)
	}
}

func testViewStats(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	// 2026-05-01T14:30:00Z, 23:30 on May 1 in UTC+9, 04:30 in UTC-10.
	t0 := time.Date(2026, 5, 1, 14, 30, 0, 0, time.UTC)
	putDeck(t, s, alice, "pitch", t0)
	putDeck(t, s, alice, "pitch", t0) // version 2
	putDeck(t, s, bob, "elsewhere", t0)

	for _, v := range []decks.View{
		{Version: 1, ViewedAt: t0.Add(-48 * time.Hour)},                 // Apr 29 local, before since
		{Version: 1, ViewedAt: t0, UserID: bob.ID},                      // May 1 local
		{Version: 2, ViewedAt: t0.Add(time.Hour)},                       // May 2 local
		{Version: 2, ViewedAt: t0.Add(2 * time.Hour), UserID: alice.ID}, // May 2 local, the owner
		{Version: 2, ViewedAt: t0.Add(25 * time.Hour), UserID: bob.ID},  // May 3 local
	} {
		v.DeckID = "pitch"
		mustView(t, s, v)
	}
	mustView(t, s, decks.View{DeckID: "elsewhere", Version: 1, ViewedAt: t0})

	var (
		byBobOnMay3 = recent(t0.Add(25*time.Hour), 2, "bob")
		byAlice     = recent(t0.Add(2*time.Hour), 2, "alice")
		anonymous2  = recent(t0.Add(time.Hour), 2, "")
		byBob1      = recent(t0, 1, "bob")
		anonymous1  = recent(t0.Add(-48*time.Hour), 1, "")
		everyone    = []decks.RecentView{byBobOnMay3, byAlice, anonymous2, byBob1, anonymous1}
	)
	since := t0.Add(-24 * time.Hour)
	jst := 9 * time.Hour
	for _, tt := range []struct {
		name   string
		filter decks.ViewFilter
		offset time.Duration
		want   decks.ViewCounts
	}{
		{"UTC+9", decks.ViewFilter{}, jst, decks.ViewCounts{
			Total: 5, Days: []decks.DayCount{day("2026-05-01", 1), day("2026-05-02", 2), day("2026-05-03", 1)}, Recent: everyone,
		}},
		{"UTC", decks.ViewFilter{}, 0, decks.ViewCounts{
			Total: 5, Days: []decks.DayCount{day("2026-05-01", 3), day("2026-05-02", 1)}, Recent: everyone,
		}},
		{"UTC-10", decks.ViewFilter{}, -10 * time.Hour, decks.ViewCounts{
			Total: 5, Days: []decks.DayCount{day("2026-05-01", 3), day("2026-05-02", 1)}, Recent: everyone,
		}},
		{"UTC-15", decks.ViewFilter{}, -15 * time.Hour, decks.ViewCounts{
			Total: 5, Days: []decks.DayCount{day("2026-04-30", 1), day("2026-05-01", 2), day("2026-05-02", 1)}, Recent: everyone,
		}},
		{"version 1", decks.ViewFilter{Version: 1}, jst, decks.ViewCounts{
			Total: 2, Days: []decks.DayCount{day("2026-05-01", 1)}, Recent: []decks.RecentView{byBob1, anonymous1},
		}},
		{"without the owner", decks.ViewFilter{ExcludeUserID: alice.ID}, jst, decks.ViewCounts{
			Total:  4,
			Days:   []decks.DayCount{day("2026-05-01", 1), day("2026-05-02", 1), day("2026-05-03", 1)},
			Recent: []decks.RecentView{byBobOnMay3, anonymous2, byBob1, anonymous1},
		}},
		{"version 2 without bob", decks.ViewFilter{Version: 2, ExcludeUserID: bob.ID}, jst, decks.ViewCounts{
			Total: 2, Days: []decks.DayCount{day("2026-05-02", 2)}, Recent: []decks.RecentView{byAlice, anonymous2},
		}},
		{"a version without views", decks.ViewFilter{Version: 3}, jst, decks.ViewCounts{
			Days: []decks.DayCount{}, Recent: []decks.RecentView{},
		}},
	} {
		got, err := s.ViewStats(ctx, "pitch", tt.filter, since, tt.offset)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: ViewStats() = %+v, %v\nwant %+v", tt.name, got, err, tt.want)
		}
	}

	// since is an instant: a view exactly at since counts, one just before
	// does not; Total counts them all the same.
	got, err := s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, jst)
	if want := []decks.DayCount{day("2026-05-01", 1), day("2026-05-02", 2), day("2026-05-03", 1)}; err != nil || !reflect.DeepEqual(got.Days, want) {
		t.Errorf("ViewStats(since the second view) days = %+v, %v; want %+v", got.Days, err, want)
	}
	got, err = s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0.Add(time.Millisecond), jst)
	if want := []decks.DayCount{day("2026-05-02", 2), day("2026-05-03", 1)}; err != nil || !reflect.DeepEqual(got.Days, want) || got.Total != 5 {
		t.Errorf("ViewStats(just after the second view) = %+v, %v; want days %+v and total 5", got, err, want)
	}
	// Excluding a user never excludes the anonymous views.
	got, err = s.ViewStats(ctx, "pitch", decks.ViewFilter{ExcludeUserID: bob.ID}, since, 0)
	if want := []decks.RecentView{byAlice, anonymous2, anonymous1}; err != nil || got.Total != 3 || !reflect.DeepEqual(got.Recent, want) {
		t.Errorf("ViewStats(without bob) = %+v, %v; want total 3 and %+v", got, err, want)
	}
	// The other deck's views are its own.
	if got, err := s.ViewStats(ctx, "elsewhere", decks.ViewFilter{}, since, 0); err != nil || got.Total != 1 ||
		!reflect.DeepEqual(got.Recent, []decks.RecentView{recent(t0, 1, "")}) {
		t.Errorf("ViewStats(elsewhere) = %+v, %v", got, err)
	}
}

// Only the latest decks.StatsRecent views are listed, ties by the later
// stored first, and a deleted user's views are anonymous.
func testViewStatsRecent(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	putDeck(t, s, alice, "pitch", t0)
	for i := range decks.StatsRecent + 5 {
		mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: t0.Add(time.Duration(i) * time.Minute), UserID: bob.ID})
	}
	// Two views at the same instant: the later stored comes first.
	last := t0.Add(time.Hour)
	mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: last, UserID: alice.ID})
	mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: last, UserID: bob.ID})

	c := must(s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, 0))
	if want := []decks.RecentView{recent(last, 1, "bob"), recent(last, 1, "alice")}; len(c.Recent) < 2 || !reflect.DeepEqual(c.Recent[:2], want) {
		t.Errorf("ViewStats() recent starts %+v, want %+v", c.Recent, want)
	}

	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	c = must(s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, 0))
	if c.Total != decks.StatsRecent+7 || len(c.Recent) != decks.StatsRecent {
		t.Fatalf("ViewStats() total %d with %d recent, want %d with %d", c.Total, len(c.Recent), decks.StatsRecent+7, decks.StatsRecent)
	}
	if want := []decks.RecentView{recent(last, 1, ""), recent(last, 1, "alice")}; !reflect.DeepEqual(c.Recent[:2], want) {
		t.Errorf("ViewStats() recent starts %+v, want %+v", c.Recent[:2], want)
	}
	for i, r := range c.Recent[2:] {
		if want := recent(t0.Add(time.Duration(decks.StatsRecent+4-i)*time.Minute), 1, ""); r != want {
			t.Errorf("recent[%d] = %+v, want %+v", i+2, r, want)
		}
	}
	if want := []decks.DayCount{day("2026-05-01", decks.StatsRecent+7)}; !reflect.DeepEqual(c.Days, want) {
		t.Errorf("ViewStats() days = %+v, want %+v", c.Days, want)
	}
}

// A missing deck has no views: zero counts with empty, non-nil lists.
func testViewStatsMissingDeck(t *testing.T, s Store) {
	want := decks.ViewCounts{Days: []decks.DayCount{}, Recent: []decks.RecentView{}}
	got, err := s.ViewStats(t.Context(), "missing", decks.ViewFilter{}, time.Time{}, 0)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ViewStats(missing) = %#v, %v; want %#v", got, err, want)
	}
}

// searchFixture stores alice's decks one minute apart in the order given,
// two at the same instant last, and bob's private deck that matches
// everything; it returns alice.
func searchFixture(t *testing.T, s Store) (alice identity.User) {
	t.Helper()
	alice = mustUser(t, s, "alice", identity.RoleUser)
	bob := mustUser(t, s, "bob", identity.RoleUser)
	for i, d := range []struct {
		owner           identity.User
		id, title, body string
		tags            []string
	}{
		{alice, "s-intro-body", "Case studies", "うちの導入事例を紹介します", []string{"sales", "導入"}},
		{alice, "s-intro-title", "導入ガイド", "nothing here", []string{}},
		{alice, "s-cache", "Redis", "A talk about the cache layer", []string{"tech"}},
		{alice, "s-cache-upper", "Notes", "THE CACHE IS WARM", []string{}},
		{alice, "s-cache-title", "Cache tips", "nothing else", []string{}},
		{alice, "s-pct", "Growth", "We grew 50% last year, a_b", []string{"sales-ops"}},
		{alice, "s-500", "Sale", "500 off, axb", []string{}},
		{alice, "s-umlaut", "Über", "ärger", []string{}},
		{bob, "b-secret", "導入 and cache Tie", "bob's 導入事例 cache 50% a_b ärger tie", []string{"sales", "tech", "導入"}},
		{alice, "s-tie-b", "Tie", "tie breaker", []string{}},
		{alice, "s-tie-a", "Tie", "tie breaker", []string{}},
	} {
		at := t0.Add(time.Duration(min(i, 9)) * time.Minute)
		publish(t, s, decks.Deck{ID: d.id, OwnerID: d.owner.ID, Name: d.id, Title: d.title, Tags: d.tags,
			ContentID: "c-" + d.id, CreatedAt: at, UpdatedAt: at}, d.body)
	}
	return alice
}

// Results and their order are the same on every backend: ASCII case is
// ignored in terms and text alike, other letters are not folded, % and _
// are plain characters, every term must match somewhere, the title matches
// come first, then the latest updated, then by ID.
func testSearch(t *testing.T, s Store) {
	alice := searchFixture(t, s)
	v := viewerOf(t, s, alice)
	everything := []string{"s-tie-a", "s-tie-b", "s-umlaut", "s-500", "s-pct", "s-cache-title", "s-cache-upper", "s-cache", "s-intro-title", "s-intro-body"}
	for _, tt := range []struct {
		name  string
		terms []string
		tag   string
		want  []string
	}{
		{"everything, newest first, ties by ID", nil, "", everything},
		{"Japanese, title first", []string{"導入"}, "", []string{"s-intro-title", "s-intro-body"}},
		{"Japanese, two characters in the body", []string{"事例"}, "", []string{"s-intro-body"}},
		{"lower case", []string{"cache"}, "", []string{"s-cache-title", "s-cache-upper", "s-cache"}},
		{"title case", []string{"Cache"}, "", []string{"s-cache-title", "s-cache-upper", "s-cache"}},
		{"upper case", []string{"CACHE"}, "", []string{"s-cache-title", "s-cache-upper", "s-cache"}},
		{"mixed case", []string{"cAcHe"}, "", []string{"s-cache-title", "s-cache-upper", "s-cache"}},
		{"both terms", []string{"cache", "layer"}, "", []string{"s-cache"}},
		{"both terms, in title and body", []string{"cache", "nothing"}, "", []string{"s-cache-title"}},
		{"both terms, no title match", []string{"the", "cache"}, "", []string{"s-cache-upper", "s-cache"}},
		{"both terms, one missing", []string{"cache", "導入"}, "", []string{}},
		{"in the tags", []string{"tech"}, "", []string{"s-cache"}},
		{"part of a tag", []string{"ops"}, "", []string{"s-pct"}},
		{"literal percent", []string{"50%"}, "", []string{"s-pct"}},
		{"percent is not a wildcard", []string{"%"}, "", []string{"s-pct"}},
		{"underscore is not a wildcard", []string{"a_b"}, "", []string{"s-pct"}},
		{"lone underscore", []string{"_"}, "", []string{"s-pct"}},
		{"underscore, no match", []string{"t_lk"}, "", []string{}},
		{"non-ASCII as stored", []string{"ä"}, "", []string{"s-umlaut"}},
		{"non-ASCII upper is not folded", []string{"Ä"}, "", []string{}},
		{"non-ASCII lower is not folded", []string{"über"}, "", []string{}},
		{"non-ASCII title as stored", []string{"Über"}, "", []string{"s-umlaut"}},
		{"ASCII folded around non-ASCII", []string{"ÜBER"}, "", []string{"s-umlaut"}},
		{"ties by ID", []string{"tie"}, "", []string{"s-tie-a", "s-tie-b"}},
		{"no match", []string{"zzz"}, "", []string{}},
		{"tag", nil, "sales", []string{"s-intro-body"}},
		{"tag is exact", nil, "sale", []string{}},
		{"tag is exact, not a prefix", nil, "sales-op", []string{}},
		{"tag with a hyphen", nil, "sales-ops", []string{"s-pct"}},
		{"tag in Japanese", nil, "導入", []string{"s-intro-body"}},
		{"tag and term", []string{"cache"}, "tech", []string{"s-cache"}},
		{"tag and a term it lacks", []string{"導入"}, "tech", []string{}},
		{"tag and Japanese term", []string{"導入"}, "sales", []string{"s-intro-body"}},
		{"unknown tag", nil, "nope", []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := hitIDs(search(t, s, v, tt.terms, tt.tag)); !slices.Equal(got, tt.want) {
				t.Errorf("SearchDecks(%q, %q) = %v, want %v", tt.terms, tt.tag, got, tt.want)
			}
		})
	}
	// Bob's private deck is found by bob, never by alice nor anyone signed out.
	if got := hitIDs(search(t, s, viewerOf(t, s, must(s.GetUserByUsername(t.Context(), "bob"))), []string{"cache"}, "sales")); !slices.Equal(got, []string{"b-secret"}) {
		t.Errorf("bob's search = %v, want b-secret", got)
	}
	for _, viewer := range []decks.Viewer{{}, {UserID: 999}, {LinkDeckID: "s-cache"}} {
		if got := search(t, s, viewer, []string{"cache"}, ""); len(got) != 0 {
			t.Errorf("SearchDecks(%+v) = %v, want none", viewer, hitIDs(got))
		}
	}
}

// With terms a hit carries the searched body; without terms Body is "".
func testSearchBody(t *testing.T, s Store) {
	alice := searchFixture(t, s)
	v := viewerOf(t, s, alice)
	hits := search(t, s, v, []string{"導入"}, "")
	if len(hits) != 2 {
		t.Fatalf("SearchDecks(導入) = %v", hitIDs(hits))
	}
	intro := hits[1]
	if intro.ID != "s-intro-body" || intro.Body != "うちの導入事例を紹介します" || intro.Title != "Case studies" ||
		!reflect.DeepEqual(intro.Tags, []string{"sales", "導入"}) || intro.OwnerID != alice.ID || intro.Version != 1 ||
		intro.Visibility != decks.VisibilityPrivate || intro.CreatedAt != t0 || intro.UpdatedAt != t0 || intro.ContentID != "c-s-intro-body" {
		t.Errorf("hit = %+v", intro)
	}
	if hits[0].Body != "nothing here" {
		t.Errorf("title hit Body = %q, want the deck's body", hits[0].Body)
	}
	for _, q := range []struct {
		terms []string
		tag   string
	}{{nil, ""}, {nil, "sales"}} {
		for _, h := range search(t, s, v, q.terms, q.tag) {
			if h.Body != "" {
				t.Errorf("SearchDecks(%q, %q): %s has Body %q, want none without terms", q.terms, q.tag, h.ID, h.Body)
			}
			if h.Tags == nil {
				t.Errorf("SearchDecks(%q, %q): %s has nil Tags", q.terms, q.tag, h.ID)
			}
		}
	}
	if got, err := s.UnindexedDecks(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("UnindexedDecks() after UpsertDeck = %v, %v; want none", deckIDs(got), err)
	}
}

// A title match stays first even when another deck is the latest updated.
func testSearchTitleFirstAfterRepublish(t *testing.T, s Store) {
	alice := searchFixture(t, s)
	v := viewerOf(t, s, alice)
	at := t0.Add(time.Hour)
	publish(t, s, decks.Deck{ID: "x", OwnerID: alice.ID, Name: "s-cache", Title: "Redis", ContentID: "c2",
		CreatedAt: at, UpdatedAt: at}, "the cache again")
	if got := hitIDs(search(t, s, v, []string{"cache"}, "")); !slices.Equal(got, []string{"s-cache-title", "s-cache", "s-cache-upper"}) {
		t.Errorf("order = %v, want the title match first, then the latest updated", got)
	}
	if got := hitIDs(search(t, s, v, nil, "")); len(got) == 0 || got[0] != "s-cache" {
		t.Errorf("without terms the newest is %v, want s-cache", got)
	}
	if got := deckIDs(list(t, s, v)); len(got) == 0 || got[0] != "s-cache" {
		t.Errorf("ListVisibleDecks() starts %v, want s-cache", got)
	}
}

// Publishing again replaces the searched title, body and tags.
func testSearchAfterRepublish(t *testing.T, s Store) {
	alice := searchFixture(t, s)
	v := viewerOf(t, s, alice)
	at := t0.Add(time.Hour)
	publish(t, s, decks.Deck{ID: "x", OwnerID: alice.ID, Name: "s-intro-body", Title: "Roadmap", Tags: []string{"plan"},
		ContentID: "c2", CreatedAt: at, UpdatedAt: at}, "新しい計画")
	for _, tt := range []struct {
		terms []string
		tag   string
		want  []string
	}{
		{[]string{"導入"}, "", []string{"s-intro-title"}},
		{[]string{"事例"}, "", []string{}},
		{[]string{"Case studies"}, "", []string{}},
		{nil, "sales", []string{}},
		{[]string{"計画"}, "", []string{"s-intro-body"}},
		{[]string{"roadmap"}, "", []string{"s-intro-body"}},
		{[]string{"plan"}, "", []string{"s-intro-body"}},
		{nil, "plan", []string{"s-intro-body"}},
	} {
		if got := hitIDs(search(t, s, v, tt.terms, tt.tag)); !slices.Equal(got, tt.want) {
			t.Errorf("SearchDecks(%q, %q) = %v, want %v", tt.terms, tt.tag, got, tt.want)
		}
	}
	if hits := search(t, s, v, []string{"計画"}, ""); len(hits) != 1 || hits[0].Body != "新しい計画" {
		t.Errorf("hit after republish = %+v", hits)
	}
}

// IndexDeck replaces the searchable text and the tags of the deck while it
// points at the content; otherwise it writes nothing.
func testIndexDeck(t *testing.T, s Store) {
	ctx := t.Context()
	alice := mustUser(t, s, "alice", identity.RoleUser)
	v := viewerOf(t, s, alice)
	publish(t, s, decks.Deck{ID: "d", OwnerID: alice.ID, Name: "d", Title: "Old deck", Tags: []string{"first"},
		ContentID: "c1", CreatedAt: t0, UpdatedAt: t0}, "first body")
	publish(t, s, decks.Deck{ID: "d", OwnerID: alice.ID, Name: "d", Title: "Old deck", Tags: []string{"second"},
		ContentID: "c2", CreatedAt: t0, UpdatedAt: t0.Add(time.Minute)}, "second body")

	// A content ID the deck no longer points at, or a missing deck, writes nothing.
	wantNotFound(t, "IndexDeck(stale content)", s.IndexDeck(ctx, "d", "c1", []string{"x"}, "stale"))
	wantNotFound(t, "IndexDeck(unknown content)", s.IndexDeck(ctx, "d", "c9", []string{"x"}, "stale"))
	wantNotFound(t, "IndexDeck(missing deck)", s.IndexDeck(ctx, "missing", "c2", nil, ""))
	if got := must(s.GetDeck(ctx, "d")); !reflect.DeepEqual(got.Tags, []string{"second"}) {
		t.Errorf("tags after the refused IndexDeck = %q", got.Tags)
	}
	if got := hitIDs(search(t, s, v, []string{"stale"}, "")); len(got) != 0 {
		t.Errorf("the refused body is found: %v", got)
	}
	if got := hitIDs(search(t, s, v, []string{"second body"}, "")); !slices.Equal(got, []string{"d"}) {
		t.Errorf("the body after the refused IndexDeck = %v", got)
	}

	if err := s.IndexDeck(ctx, "d", "c2", []string{"sales", "導入"}, "うちの導入事例"); err != nil {
		t.Fatalf("IndexDeck() = %v", err)
	}
	if got := must(s.GetDeck(ctx, "d")); !reflect.DeepEqual(got.Tags, []string{"sales", "導入"}) || got.Title != "Old deck" ||
		got.ContentID != "c2" || got.Version != 2 || got.UpdatedAt != t0.Add(time.Minute) {
		t.Errorf("GetDeck() after IndexDeck = %+v", got)
	}
	if got := must(s.GetVersion(ctx, "d", 2)); !reflect.DeepEqual(got.Tags, []string{"sales", "導入"}) {
		t.Errorf("version 2 tags = %q, want the indexed ones", got.Tags)
	}
	if got := must(s.GetVersion(ctx, "d", 1)); !reflect.DeepEqual(got.Tags, []string{"first"}) {
		t.Errorf("version 1 tags = %q, want them as published", got.Tags)
	}
	for _, tt := range []struct {
		terms []string
		tag   string
		want  []string
	}{
		{[]string{"old deck"}, "", []string{"d"}},
		{[]string{"導入事例"}, "", []string{"d"}},
		{[]string{"sales"}, "", []string{"d"}},
		{nil, "導入", []string{"d"}},
		{[]string{"second body"}, "", []string{}},
		{nil, "second", []string{}},
		{[]string{"second"}, "", []string{}},
	} {
		if got := hitIDs(search(t, s, v, tt.terms, tt.tag)); !slices.Equal(got, tt.want) {
			t.Errorf("SearchDecks(%q, %q) after IndexDeck = %v, want %v", tt.terms, tt.tag, got, tt.want)
		}
	}
	if hits := search(t, s, v, []string{"事例"}, ""); len(hits) != 1 || hits[0].Body != "うちの導入事例" {
		t.Errorf("hit after IndexDeck = %+v", hits)
	}
	// Nil tags are stored as none.
	if err := s.IndexDeck(ctx, "d", "c2", nil, "plain"); err != nil {
		t.Fatalf("IndexDeck(nil tags) = %v", err)
	}
	if got := must(s.GetDeck(ctx, "d")); got.Tags == nil || len(got.Tags) != 0 {
		t.Errorf("tags after IndexDeck(nil) = %#v, want empty", got.Tags)
	}
	if got, err := s.UnindexedDecks(ctx); err != nil || len(got) != 0 {
		t.Errorf("UnindexedDecks() = %v, %v; want none", deckIDs(got), err)
	}
}

func testGetOrCreateSecret(t *testing.T, s Store) {
	ctx := t.Context()
	first, err := s.GetOrCreateSecret(ctx, "grant_key", []byte{1, 2, 3})
	if err != nil || !bytes.Equal(first, []byte{1, 2, 3}) {
		t.Fatalf("GetOrCreateSecret() = %v, %v; want the fresh value", first, err)
	}
	if got, err := s.GetOrCreateSecret(ctx, "grant_key", []byte{7, 7}); err != nil || !bytes.Equal(got, first) {
		t.Errorf("second GetOrCreateSecret() = %v, %v; want the first %v", got, err, first)
	}
	if got, err := s.GetOrCreateSecret(ctx, "other", []byte{9}); err != nil || !bytes.Equal(got, []byte{9}) {
		t.Errorf("another name = %v, %v; want its own fresh value", got, err)
	}
	if got, err := s.GetOrCreateSecret(ctx, "grant_key", []byte{8}); err != nil || !bytes.Equal(got, first) {
		t.Errorf("third GetOrCreateSecret() = %v, %v; want the first %v", got, err, first)
	}
}

// Counts add up per week, kind and entry; a range includes both ends and
// comes back ordered by week, kind and entry as bytes.
func testOperationCounts(t *testing.T, s Store) {
	ctx := t.Context()
	counts := func(from, to string) []usage.Count {
		t.Helper()
		got, err := s.OperationCounts(ctx, from, to)
		if err != nil {
			t.Fatalf("OperationCounts(%q, %q) error = %v", from, to, err)
		}
		return got
	}
	if got := counts("2000-W01", "2999-W53"); len(got) != 0 {
		t.Fatalf("empty store has counts %v", got)
	}
	for _, a := range []usage.Count{
		{Week: "2026-W10", Kind: usage.Search, Entry: usage.Screen, N: 1},
		{Week: "2026-W01", Kind: usage.PublishVersion, Entry: usage.MCP, N: 1},
		{Week: "2026-W01", Kind: usage.Open, Entry: usage.Screen, N: 1},
		{Week: "2026-W01", Kind: usage.PublishNew, Entry: usage.CLI, N: 1},
		{Week: "2026-W01", Kind: usage.Open, Entry: usage.CLI, N: 1},
		{Week: "2026-W01", Kind: usage.Open, Entry: usage.Screen, N: 1},
		{Week: "2026-W01", Kind: usage.Open, Entry: usage.Screen, N: 5},
		{Week: "2025-W52", Kind: usage.Delete, Entry: usage.Screen, N: 1},
		{Week: "2026-W02", Kind: usage.Restore, Entry: usage.MCP, N: 1},
		{Week: "2026-W10", Kind: usage.Search, Entry: usage.Screen, N: 1 << 40},
	} {
		if err := s.AddOperation(ctx, a.Week, a.Kind, a.Entry, a.N); err != nil {
			t.Fatalf("AddOperation(%+v) error = %v", a, err)
		}
	}
	all := []usage.Count{
		{Week: "2025-W52", Kind: usage.Delete, Entry: usage.Screen, N: 1},
		{Week: "2026-W01", Kind: usage.Open, Entry: usage.CLI, N: 1},
		{Week: "2026-W01", Kind: usage.Open, Entry: usage.Screen, N: 7},
		{Week: "2026-W01", Kind: usage.PublishNew, Entry: usage.CLI, N: 1},
		{Week: "2026-W01", Kind: usage.PublishVersion, Entry: usage.MCP, N: 1},
		{Week: "2026-W02", Kind: usage.Restore, Entry: usage.MCP, N: 1},
		{Week: "2026-W10", Kind: usage.Search, Entry: usage.Screen, N: 1<<40 + 1},
	}
	if got := counts("2025-W01", "2026-W53"); !reflect.DeepEqual(got, all) {
		t.Errorf("all counts = %+v, want %+v", got, all)
	}
	// Both ends are included.
	if got := counts("2026-W01", "2026-W02"); !reflect.DeepEqual(got, all[1:6]) {
		t.Errorf("2026-W01 to 2026-W02 = %+v, want %+v", got, all[1:6])
	}
	if got := counts("2026-W10", "2026-W10"); !reflect.DeepEqual(got, all[6:]) {
		t.Errorf("2026-W10 alone = %+v, want %+v", got, all[6:])
	}
	if got := counts("2026-W03", "2026-W09"); len(got) != 0 {
		t.Errorf("weeks without counts = %+v, want none", got)
	}
}
