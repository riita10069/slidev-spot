package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// putDeck stores a deck of the owner with the body "word" and the tag t.
func putDeck(t *testing.T, s *Store, ctx context.Context, owner identity.User, id string, at time.Time) decks.Deck {
	t.Helper()
	d, _, err := s.UpsertDeck(ctx, decks.Deck{ID: id, OwnerID: owner.ID, Name: id, Title: "Title " + id,
		Tags: []string{"t"}, ContentID: "c", CreatedAt: at, UpdatedAt: at}, "the word is here")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func setVisibility(t *testing.T, s *Store, ctx context.Context, id string, v decks.Visibility, groups ...int64) {
	t.Helper()
	if err := s.SetVisibility(ctx, id, v, groups); err != nil {
		t.Fatalf("SetVisibility(%s, %s, %v) = %v", id, v, groups, err)
	}
}

func viewerOf(t *testing.T, s *Store, ctx context.Context, u identity.User) decks.Viewer {
	t.Helper()
	if u.ID == 0 {
		return decks.Viewer{}
	}
	return decks.Viewer{UserID: u.ID, GroupIDs: must(s.UserGroupIDs(ctx, u.ID))}
}

func deckIDsOf(list []decks.Deck) []string {
	ids := []string{}
	for _, d := range list {
		ids = append(ids, d.ID)
	}
	return ids
}

// Every way of listing returns exactly the decks Deck.VisibleTo lets the
// viewer see, for every level and viewer; signed out, lists are empty.
func TestVisibilityMatrix(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	member := mustUser(t, s, ctx, "member", identity.RoleUser)
	other := mustUser(t, s, ctx, "other", identity.RoleAdmin) // no admin override
	team := mustGroup(t, s, ctx, "team")
	solo := mustGroup(t, s, ctx, "solo")
	for _, u := range []identity.User{owner, member} {
		if err := s.AddMember(ctx, team.ID, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddMember(ctx, solo.ID, owner.ID); err != nil {
		t.Fatal(err)
	}

	t0 := time.UnixMilli(1_780_000_000_000).UTC()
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
		putDeck(t, s, ctx, owner, l.id, t0.Add(time.Duration(len(levels)-i)*time.Minute))
		setVisibility(t, s, ctx, l.id, l.v, l.groups...)
		all = append(all, must(s.GetDeck(ctx, l.id)))
	}

	for _, tt := range []struct {
		name string
		user identity.User
		want []string
	}{
		{"owner", owner, []string{"private", "groups-team", "groups-solo", "signed-in", "public"}},
		{"group member", member, []string{"groups-team", "signed-in", "public"}},
		{"other signed-in user", other, []string{"signed-in", "public"}},
		{"signed out", identity.User{}, []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := viewerOf(t, s, ctx, tt.user)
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
			if got := deckIDsOf(must(s.ListVisibleDecks(ctx, v))); !slices.Equal(got, tt.want) {
				t.Errorf("ListVisibleDecks = %v, want %v", got, tt.want)
			}
			for _, q := range []struct {
				terms []string
				tag   string
			}{{nil, ""}, {[]string{"word"}, ""}, {nil, "t"}, {[]string{"title"}, "t"}} {
				if got := hitIDs(must(s.SearchDecks(ctx, v, q.terms, q.tag))); !slices.Equal(got, tt.want) {
					t.Errorf("SearchDecks(%q, %q) = %v, want %v", q.terms, q.tag, got, tt.want)
				}
			}
		})
	}
	// Signed out, Get's rule still opens the public deck by its address.
	for _, d := range all {
		if got := d.VisibleTo(decks.Viewer{}); got != (d.ID == "public") {
			t.Errorf("%s visible signed out = %v", d.ID, got)
		}
	}
}

// Memberships are read by every query, so leaving a group hides its decks
// on the next call.
func TestLeavingAGroupHidesItsDecks(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	local := mustUser(t, s, ctx, "local", identity.RoleUser)
	sso := must(s.UpsertOIDCUser(ctx, "https://idp.example", "sub-1", "sso"))
	team := mustGroup(t, s, ctx, "team")
	for _, u := range []identity.User{owner, local} {
		if err := s.AddMember(ctx, team.ID, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ReplaceIdPGroups(ctx, sso.ID, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceIdPGroups(ctx, owner.ID, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	eng := must(s.UserGroupIDs(ctx, sso.ID))
	if len(eng) != 1 {
		t.Fatalf("sso groups = %v", eng)
	}
	t0 := time.UnixMilli(1_780_000_000_000).UTC()
	putDeck(t, s, ctx, owner, "local-deck", t0)
	setVisibility(t, s, ctx, "local-deck", decks.VisibilityGroups, team.ID)
	putDeck(t, s, ctx, owner, "idp-deck", t0)
	setVisibility(t, s, ctx, "idp-deck", decks.VisibilityGroups, eng[0])

	sees := func(u identity.User, id string) bool {
		t.Helper()
		v := viewerOf(t, s, ctx, u)
		listed := slices.Contains(deckIDsOf(must(s.ListVisibleDecks(ctx, v))), id)
		found := slices.Contains(hitIDs(must(s.SearchDecks(ctx, v, []string{"word"}, ""))), id)
		if listed != found {
			t.Errorf("%s: listed %v, found %v", id, listed, found)
		}
		return listed
	}
	if !sees(local, "local-deck") || !sees(sso, "idp-deck") {
		t.Fatal("members do not see their group's decks")
	}
	if err := s.RemoveMember(ctx, team.ID, local.ID); err != nil {
		t.Fatal(err)
	}
	if sees(local, "local-deck") {
		t.Error("removed member still sees the group's deck")
	}
	// The next SSO sign-in drops the IdP group.
	if err := s.ReplaceIdPGroups(ctx, sso.ID, []string{"other"}); err != nil {
		t.Fatal(err)
	}
	if sees(sso, "idp-deck") {
		t.Error("SSO user still sees the deck of a group the IdP dropped")
	}
	if !sees(owner, "idp-deck") || !sees(owner, "local-deck") {
		t.Error("the owner lost their decks")
	}
}

// Publishing again keeps the level and the groups; a new deck is private.
func TestRepublishKeepsVisibility(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	team := mustGroup(t, s, ctx, "team")
	t0 := time.UnixMilli(1_780_000_000_000).UTC()
	d := putDeck(t, s, ctx, owner, "deck", t0)
	if d.Visibility != decks.VisibilityPrivate || d.GroupIDs != nil {
		t.Fatalf("new deck = %s %v, want private", d.Visibility, d.GroupIDs)
	}
	// A deck given as public is stored private all the same.
	pub, _, err := s.UpsertDeck(ctx, decks.Deck{ID: "fresh", OwnerID: owner.ID, Name: "fresh", Title: "x",
		ContentID: "c", Visibility: decks.VisibilityPublic, CreatedAt: t0, UpdatedAt: t0}, "")
	if err != nil || pub.Visibility != decks.VisibilityPrivate {
		t.Fatalf("new deck given public = %s, %v", pub.Visibility, err)
	}

	setVisibility(t, s, ctx, d.ID, decks.VisibilityGroups, team.ID)
	again, _, err := s.UpsertDeck(ctx, decks.Deck{ID: "ignored", OwnerID: owner.ID, Name: "deck", Title: "v2",
		ContentID: "c2", Visibility: decks.VisibilityPrivate, CreatedAt: t0, UpdatedAt: t0.Add(time.Hour)}, "")
	if err != nil || again.Visibility != decks.VisibilityGroups {
		t.Fatalf("republish = %s, %v", again.Visibility, err)
	}
	got := must(s.GetDeck(ctx, d.ID))
	if got.Visibility != decks.VisibilityGroups || !slices.Equal(got.GroupIDs, []int64{team.ID}) || got.ContentID != "c2" {
		t.Errorf("after republish GetDeck = %+v", got)
	}
}

// A group that is deleted takes its rows in deck_groups with it: the deck
// is then seen by its owner only, never by more people.
func TestDeletedGroupNeverWidens(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	member := mustUser(t, s, ctx, "member", identity.RoleUser)
	other := mustUser(t, s, ctx, "other", identity.RoleUser)
	team := mustGroup(t, s, ctx, "team")
	if err := s.AddMember(ctx, team.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	putDeck(t, s, ctx, owner, "deck", time.UnixMilli(1_780_000_000_000).UTC())
	setVisibility(t, s, ctx, "deck", decks.VisibilityGroups, team.ID)
	if err := s.DeleteGroup(ctx, team.ID); err != nil {
		t.Fatal(err)
	}
	d := must(s.GetDeck(ctx, "deck"))
	if d.Visibility != decks.VisibilityGroups || len(d.GroupIDs) != 0 {
		t.Fatalf("GetDeck = %s %v, want groups with none", d.Visibility, d.GroupIDs)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM deck_groups`); n != 0 {
		t.Errorf("%d deck_groups rows left", n)
	}
	// A new group never gets the old ID (AUTOINCREMENT).
	if g := mustGroup(t, s, ctx, "team"); g.ID == team.ID {
		t.Fatalf("new group reused id %d", g.ID)
	}
	for _, u := range []identity.User{member, other, {}} {
		v := viewerOf(t, s, ctx, u)
		if d.VisibleTo(v) || len(must(s.ListVisibleDecks(ctx, v))) != 0 || len(must(s.SearchDecks(ctx, v, nil, ""))) != 0 {
			t.Errorf("user %d sees the deck of a deleted group", u.ID)
		}
	}
	if len(must(s.ListVisibleDecks(ctx, viewerOf(t, s, ctx, owner)))) != 1 {
		t.Error("the owner lost the deck")
	}
}

func TestSetVisibilityStore(t *testing.T) {
	s, ctx := openTest(t)
	owner := mustUser(t, s, ctx, "owner", identity.RoleUser)
	b := mustGroup(t, s, ctx, "b-team")
	a := mustGroup(t, s, ctx, "a-team")
	putDeck(t, s, ctx, owner, "deck", time.UnixMilli(1_780_000_000_000).UTC())

	setVisibility(t, s, ctx, "deck", decks.VisibilityGroups, b.ID, a.ID)
	groups := must(s.DeckGroups(ctx, "deck"))
	if len(groups) != 2 || groups[0] != a || groups[1] != b {
		t.Errorf("DeckGroups = %+v, want a-team, b-team", groups)
	}
	if got := must(s.GetDeck(ctx, "deck")).GroupIDs; !slices.Equal(got, []int64{b.ID, a.ID}) {
		t.Errorf("GroupIDs = %v", got)
	}
	// Another level clears the groups.
	setVisibility(t, s, ctx, "deck", decks.VisibilitySignedIn)
	if groups := must(s.DeckGroups(ctx, "deck")); groups == nil || len(groups) != 0 {
		t.Errorf("DeckGroups after signed_in = %#v", groups)
	}
	if got := must(s.GetDeck(ctx, "deck")); got.Visibility != decks.VisibilitySignedIn || got.GroupIDs != nil {
		t.Errorf("GetDeck = %s %v", got.Visibility, got.GroupIDs)
	}

	if err := s.SetVisibility(ctx, "missing", decks.VisibilityPublic, nil); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("missing deck: %v", err)
	}
	// A missing group changes nothing.
	if err := s.SetVisibility(ctx, "deck", decks.VisibilityGroups, []int64{a.ID, 999}); !errors.Is(err, decks.ErrInvalidGroups) {
		t.Errorf("missing group: %v", err)
	}
	if got := must(s.GetDeck(ctx, "deck")); got.Visibility != decks.VisibilitySignedIn {
		t.Errorf("after a failed SetVisibility: %s", got.Visibility)
	}
	// The CHECK refuses an unknown level.
	if err := s.SetVisibility(ctx, "deck", "everyone", nil); err == nil {
		t.Error("unknown level stored")
	}
	if got := must(s.UserGroupIDs(ctx, owner.ID)); got == nil || len(got) != 0 {
		t.Errorf("UserGroupIDs(no groups) = %#v", got)
	}
}

// UserGroups lists the user's own groups, by name, local and IdP alike.
func TestUserGroups(t *testing.T) {
	s, ctx := openTest(t)
	u := mustUser(t, s, ctx, "u", identity.RoleUser)
	other := mustUser(t, s, ctx, "other", identity.RoleUser)
	if got := must(s.UserGroups(ctx, u.ID)); got == nil || len(got) != 0 {
		t.Errorf("UserGroups(no groups) = %#v", got)
	}
	zed := mustGroup(t, s, ctx, "zed")
	alpha := mustGroup(t, s, ctx, "alpha")
	theirs := mustGroup(t, s, ctx, "theirs")
	for _, m := range []struct{ g, u int64 }{{zed.ID, u.ID}, {alpha.ID, u.ID}, {theirs.ID, other.ID}} {
		if err := s.AddMember(ctx, m.g, m.u); err != nil {
			t.Fatal(err)
		}
	}
	got := must(s.UserGroups(ctx, u.ID))
	if len(got) != 2 || got[0] != alpha || got[1] != zed {
		t.Errorf("UserGroups = %+v, want alpha, zed", got)
	}
}
