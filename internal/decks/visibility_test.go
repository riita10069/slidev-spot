package decks_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

func TestParseVisibility(t *testing.T) {
	for _, s := range []string{"private", "groups", "signed_in", "public"} {
		if v, err := decks.ParseVisibility(s); err != nil || string(v) != s {
			t.Errorf("ParseVisibility(%q) = %q, %v", s, v, err)
		}
	}
	for _, s := range []string{"", "Public", "signed-in", "everyone", " private"} {
		if _, err := decks.ParseVisibility(s); !errors.Is(err, decks.ErrInvalidVisibility) {
			t.Errorf("ParseVisibility(%q) error = %v", s, err)
		}
	}
}

func TestVisibleTo(t *testing.T) {
	const owner, member, other = 1, 2, 3
	deck := func(v decks.Visibility, groups ...int64) decks.Deck {
		return decks.Deck{ID: "d1", OwnerID: owner, Visibility: v, GroupIDs: groups}
	}
	ownerV := decks.Viewer{UserID: owner, GroupIDs: []int64{10}}
	memberV := decks.Viewer{UserID: member, GroupIDs: []int64{5, 10}}
	otherV := decks.Viewer{UserID: other, GroupIDs: []int64{7}}
	out := decks.Viewer{}
	for _, tt := range []struct {
		name string
		d    decks.Deck
		v    decks.Viewer
		want bool
	}{
		{"owner private", deck(decks.VisibilityPrivate), ownerV, true},
		{"member private", deck(decks.VisibilityPrivate), memberV, false},
		{"other private", deck(decks.VisibilityPrivate), otherV, false},
		{"signed out private", deck(decks.VisibilityPrivate), out, false},
		{"owner groups", deck(decks.VisibilityGroups, 99), ownerV, true},
		{"member groups", deck(decks.VisibilityGroups, 10), memberV, true},
		{"other groups", deck(decks.VisibilityGroups, 10), otherV, false},
		{"signed out groups", deck(decks.VisibilityGroups, 10), out, false},
		{"groups without groups", deck(decks.VisibilityGroups), memberV, false},
		{"group IDs signed out", deck(decks.VisibilityGroups, 10), decks.Viewer{GroupIDs: []int64{10}}, false},
		{"member signed_in", deck(decks.VisibilitySignedIn), memberV, true},
		{"other signed_in", deck(decks.VisibilitySignedIn), otherV, true},
		{"signed out signed_in", deck(decks.VisibilitySignedIn), out, false},
		{"other public", deck(decks.VisibilityPublic), otherV, true},
		{"signed out public", deck(decks.VisibilityPublic), out, true},
		{"groups of another level", deck(decks.VisibilityPrivate, 10), memberV, false},
		{"unknown level", deck("everyone"), otherV, false},
		{"link holder", deck(decks.VisibilityPrivate), decks.Viewer{LinkDeckID: "d1"}, true},
		{"link to another deck", deck(decks.VisibilityPrivate), decks.Viewer{LinkDeckID: "d2"}, false},
		{"owner ID 0 is no one", decks.Deck{ID: "d1", Visibility: decks.VisibilityPrivate}, out, false},
	} {
		if got := tt.d.VisibleTo(tt.v); got != tt.want {
			t.Errorf("%s: VisibleTo = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestViewerOf(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	g := f.group(t, "team", alice)
	v, err := f.svc.ViewerOf(f.ctx, alice)
	if err != nil || v.UserID != alice.ID || !slices.Equal(v.GroupIDs, []int64{g.ID}) {
		t.Errorf("ViewerOf(alice) = %+v, %v", v, err)
	}
	if err := f.store.RemoveMember(f.ctx, g.ID, alice.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.svc.ViewerOf(f.ctx, alice); len(v.GroupIDs) != 0 {
		t.Errorf("after leaving, ViewerOf(alice) = %+v", v)
	}
	if v, err := f.svc.ViewerOf(f.ctx, identity.User{}); err != nil || v.UserID != 0 || v.GroupIDs != nil {
		t.Errorf("ViewerOf(signed out) = %+v, %v", v, err)
	}
}

// Groups lists the actor's own groups, the ones a deck may be shared with.
func TestGroups(t *testing.T) {
	f := setup(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	team := f.group(t, "team", alice, bob)
	f.group(t, "theirs", bob)
	got, err := f.svc.Groups(f.ctx, alice)
	if err != nil || len(got) != 1 || got[0] != team {
		t.Errorf("Groups(alice) = %+v, %v", got, err)
	}
	if got, err := f.svc.Groups(f.ctx, identity.User{}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("Groups(signed out) = %#v, %v", got, err)
	}
}

// group creates a local group with the members.
func (f *fixture) group(t *testing.T, name string, members ...identity.User) identity.Group {
	t.Helper()
	g, err := f.store.CreateGroup(f.ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range members {
		if err := f.store.AddMember(f.ctx, g.ID, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (f *fixture) viewer(t *testing.T, u identity.User) decks.Viewer {
	t.Helper()
	v, err := f.svc.ViewerOf(f.ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestGetFollowsVisibility(t *testing.T) {
	f := setup(t)
	alice, bob, carol := f.user(t, "alice"), f.user(t, "bob"), f.user(t, "carol")
	team := f.group(t, "team", alice, bob)
	d, _ := f.publish(t, alice, "deck", "# Deck")
	sees := func(v decks.Viewer) bool {
		t.Helper()
		_, getErr := f.svc.Get(f.ctx, v, d.ID)
		if getErr != nil && !errors.Is(getErr, decks.ErrNotFound) {
			t.Fatal(getErr)
		}
		listed := false
		list, err := f.svc.List(f.ctx, v)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range list {
			listed = listed || l.ID == d.ID
		}
		if v.UserID > 0 && listed != (getErr == nil) {
			t.Errorf("viewer %d: Get and List disagree", v.UserID)
		}
		return getErr == nil
	}
	for _, tt := range []struct {
		level  decks.Visibility
		groups []int64
		// bob (in the group), carol (not), signed out
		bob, carol, out bool
	}{
		{decks.VisibilityPrivate, nil, false, false, false},
		{decks.VisibilityGroups, []int64{team.ID}, true, false, false},
		{decks.VisibilitySignedIn, nil, true, true, false},
		{decks.VisibilityPublic, nil, true, true, true},
	} {
		if err := f.svc.SetVisibility(f.ctx, alice, d.ID, tt.level, tt.groups); err != nil {
			t.Fatal(err)
		}
		_, getErr := f.svc.Get(f.ctx, decks.Viewer{}, d.ID)
		if got := [4]bool{sees(f.viewer(t, alice)), sees(f.viewer(t, bob)), sees(f.viewer(t, carol)), getErr == nil}; got != [4]bool{true, tt.bob, tt.carol, tt.out} {
			t.Errorf("%s: alice, bob, carol, signed out see it = %v", tt.level, got)
		}
	}
	// Hidden and missing are the same error.
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilityPrivate, nil); err != nil {
		t.Fatal(err)
	}
	_, hidden := f.svc.Get(f.ctx, f.viewer(t, bob), d.ID)
	_, missing := f.svc.Get(f.ctx, f.viewer(t, bob), "0123456789abcdef")
	if hidden != missing || !errors.Is(hidden, decks.ErrNotFound) {
		t.Errorf("hidden %v, missing %v", hidden, missing)
	}
}

func TestSetVisibility(t *testing.T) {
	f := setup(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	mine := f.group(t, "mine", alice)
	other := f.group(t, "other", bob)
	d, _ := f.publish(t, alice, "deck", "# Deck")

	level, groups, err := f.svc.Visibility(f.ctx, alice, d.ID)
	if err != nil || level != decks.VisibilityPrivate || groups == nil || len(groups) != 0 {
		t.Fatalf("Visibility(new) = %s %#v, %v", level, groups, err)
	}
	for _, tt := range []struct {
		name   string
		actor  identity.User
		id     string
		level  decks.Visibility
		groups []int64
		want   error
	}{
		{"not the owner", bob, d.ID, decks.VisibilityPublic, nil, decks.ErrNotFound},
		{"not the owner, bad level", bob, d.ID, "everyone", nil, decks.ErrNotFound},
		{"signed out", identity.User{}, d.ID, decks.VisibilityPublic, nil, decks.ErrNotFound},
		{"missing deck", alice, "0123456789abcdef", decks.VisibilityPublic, nil, decks.ErrNotFound},
		{"unknown level", alice, d.ID, "everyone", nil, decks.ErrInvalidVisibility},
		{"empty level", alice, d.ID, "", nil, decks.ErrInvalidVisibility},
		{"public with groups", alice, d.ID, decks.VisibilityPublic, []int64{mine.ID}, decks.ErrInvalidVisibility},
		{"private with groups", alice, d.ID, decks.VisibilityPrivate, []int64{mine.ID}, decks.ErrInvalidVisibility},
		{"groups without groups", alice, d.ID, decks.VisibilityGroups, nil, decks.ErrInvalidGroups},
		{"a group the owner is not in", alice, d.ID, decks.VisibilityGroups, []int64{mine.ID, other.ID}, decks.ErrInvalidGroups},
		{"a missing group", alice, d.ID, decks.VisibilityGroups, []int64{999}, decks.ErrInvalidGroups},
	} {
		if err := f.svc.SetVisibility(f.ctx, tt.actor, tt.id, tt.level, tt.groups); !errors.Is(err, tt.want) {
			t.Errorf("%s: SetVisibility error = %v, want %v", tt.name, err, tt.want)
		}
	}
	if level, _, _ := f.svc.Visibility(f.ctx, alice, d.ID); level != decks.VisibilityPrivate {
		t.Fatalf("a refused SetVisibility changed the level to %s", level)
	}

	// Groups are deduplicated; another level clears them.
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilityGroups, []int64{mine.ID, mine.ID}); err != nil {
		t.Fatal(err)
	}
	level, groups, err = f.svc.Visibility(f.ctx, alice, d.ID)
	if err != nil || level != decks.VisibilityGroups || len(groups) != 1 || groups[0] != mine {
		t.Errorf("Visibility(groups) = %s %+v, %v", level, groups, err)
	}
	if _, _, err := f.svc.Visibility(f.ctx, bob, d.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Visibility by bob error = %v", err)
	}
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilitySignedIn, []int64{}); err != nil {
		t.Fatal(err)
	}
	if level, groups, _ := f.svc.Visibility(f.ctx, alice, d.ID); level != decks.VisibilitySignedIn || len(groups) != 0 {
		t.Errorf("Visibility(signed_in) = %s %+v", level, groups)
	}
	// Publishing again keeps the level.
	f.publish(t, alice, "deck", "# Deck v2")
	if level, _, _ := f.svc.Visibility(f.ctx, alice, d.ID); level != decks.VisibilitySignedIn {
		t.Errorf("after republish: %s", level)
	}
}
