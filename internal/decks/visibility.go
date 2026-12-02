package decks

import (
	"context"
	"slices"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// Visibility is who besides the owner may see a deck.
type Visibility string

const (
	// VisibilityPrivate: only the owner. New decks start here.
	VisibilityPrivate Visibility = "private"
	// VisibilityGroups: the members of the deck's groups.
	VisibilityGroups Visibility = "groups"
	// VisibilitySignedIn: every signed-in user.
	VisibilitySignedIn Visibility = "signed_in"
	// VisibilityPublic: everyone, signed out too.
	VisibilityPublic Visibility = "public"
)

var (
	// ErrInvalidVisibility refuses an unknown level, or groups sent with a
	// level other than groups.
	ErrInvalidVisibility = identity.NewError("invalid_visibility")
	// ErrInvalidGroups refuses the groups level without a group, or with a
	// group the owner is not a member of.
	ErrInvalidGroups = identity.ErrInvalidGroups
)

// ParseVisibility returns the level named s, or ErrInvalidVisibility.
func ParseVisibility(s string) (Visibility, error) {
	switch v := Visibility(s); v {
	case VisibilityPrivate, VisibilityGroups, VisibilitySignedIn, VisibilityPublic:
		return v, nil
	}
	return "", ErrInvalidVisibility
}

// Viewer is who is looking at decks: a user with the groups they are in
// now, or no one (UserID 0, signed out).
type Viewer struct {
	// UserID is the signed-in user, or 0 when signed out.
	UserID int64
	// GroupIDs are the groups the user is a member of, read fresh for each
	// request.
	GroupIDs []int64
	// LinkDeckID is the one deck a link holder may see; "" otherwise. Only
	// Get honours it; lists and searches never show a linked deck.
	LinkDeckID string
}

// VisibleTo is the one rule of who may see a deck: its owner; anyone when
// it is public; any signed-in user when it is signed_in; a signed-in member
// of one of its groups when it is groups; and the holder of a link to it.
// There is no admin override. The store applies the same rule in SQL to
// lists and searches for signed-in users, where a signed-out viewer (and so
// a link holder, who is not signed in) matches nothing: a public deck or a
// linked one is opened by its address (Get), never listed.
func (d Deck) VisibleTo(v Viewer) bool {
	switch {
	case v.LinkDeckID != "" && v.LinkDeckID == d.ID:
		return true
	case d.Visibility == VisibilityPublic:
		return true
	case v.UserID <= 0:
		return false
	case v.UserID == d.OwnerID:
		return true
	case d.Visibility == VisibilitySignedIn:
		return true
	case d.Visibility == VisibilityGroups:
		for _, g := range v.GroupIDs {
			if slices.Contains(d.GroupIDs, g) {
				return true
			}
		}
	}
	return false
}

// ViewerOf returns the viewer for the user, with the groups the user is a
// member of now. The zero user (signed out) is the zero Viewer.
func (s *Service) ViewerOf(ctx context.Context, user identity.User) (Viewer, error) {
	if user.ID <= 0 {
		return Viewer{}, nil
	}
	groups, err := s.repo.UserGroupIDs(ctx, user.ID)
	if err != nil {
		return Viewer{}, err
	}
	return Viewer{UserID: user.ID, GroupIDs: groups}, nil
}

// owned returns the actor's deck of the id, and ErrNotFound when it is
// missing or someone else's.
func (s *Service) owned(ctx context.Context, actor identity.User, id string) (Deck, error) {
	d, err := s.repo.GetDeck(ctx, id)
	if err != nil {
		return Deck{}, err
	}
	if actor.ID <= 0 || d.OwnerID != actor.ID {
		return Deck{}, ErrNotFound
	}
	return d, nil
}

// Visibility returns the level of the actor's deck and, for the groups
// level, its groups (others get none). Only the owner may read it; anyone
// else gets ErrNotFound, as for a missing deck.
func (s *Service) Visibility(ctx context.Context, actor identity.User, id string) (Visibility, []identity.Group, error) {
	d, err := s.owned(ctx, actor, id)
	if err != nil {
		return "", nil, err
	}
	groups, err := s.repo.DeckGroups(ctx, d.ID)
	if err != nil {
		return "", nil, err
	}
	return d.Visibility, groups, nil
}

// Groups returns the groups the actor is a member of, by name: the ones
// SetVisibility accepts for the actor's decks. A signed-out actor has none.
func (s *Service) Groups(ctx context.Context, actor identity.User) ([]identity.Group, error) {
	if actor.ID <= 0 {
		return []identity.Group{}, nil
	}
	return s.repo.UserGroups(ctx, actor.ID)
}

// SetVisibility sets who may see the actor's deck. Only the owner may;
// anyone else gets ErrNotFound. The groups level needs at least one group,
// each one the actor is a member of (ErrInvalidGroups); other levels take
// no groups, and an unknown level is refused (ErrInvalidVisibility). The
// deck's previous groups are replaced, or cleared for the other levels.
func (s *Service) SetVisibility(ctx context.Context, actor identity.User, id string, level Visibility, groupIDs []int64) error {
	d, err := s.owned(ctx, actor, id)
	if err != nil {
		return err
	}
	if _, err := ParseVisibility(string(level)); err != nil {
		return err
	}
	var groups []int64
	if level == VisibilityGroups {
		if len(groupIDs) == 0 {
			return ErrInvalidGroups
		}
		mine, err := s.repo.UserGroupIDs(ctx, actor.ID)
		if err != nil {
			return err
		}
		for _, g := range groupIDs {
			if !slices.Contains(mine, g) {
				return ErrInvalidGroups
			}
			if !slices.Contains(groups, g) {
				groups = append(groups, g)
			}
		}
	} else if len(groupIDs) > 0 {
		return ErrInvalidVisibility
	}
	return s.repo.SetVisibility(ctx, d.ID, level, groups)
}
