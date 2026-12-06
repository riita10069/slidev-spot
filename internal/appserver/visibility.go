package appserver

import (
	"net/http"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// visibilityJSON is who besides the owner may see a deck: the level and,
// for the groups level, the deck's groups ([] for the other levels).
type visibilityJSON struct {
	Level  decks.Visibility `json:"level"`
	Groups []deckGroupJSON  `json:"groups"`
}

// deckGroupJSON is a group without its members, as a deck's visibility and
// the group picker show it. Source is "local" or "idp".
type deckGroupJSON struct {
	ID     int64                `json:"id"`
	Name   string               `json:"name"`
	Source identity.GroupSource `json:"source"`
}

func toVisibilityJSON(level decks.Visibility, groups []identity.Group) *visibilityJSON {
	return &visibilityJSON{Level: level, Groups: toDeckGroupJSONs(groups)}
}

func toDeckGroupJSONs(groups []identity.Group) []deckGroupJSON {
	out := make([]deckGroupJSON, len(groups))
	for i, g := range groups {
		out[i] = deckGroupJSON{ID: g.ID, Name: g.Name, Source: g.Source}
	}
	return out
}

// getVisibility answers the visibility of the caller's deck; anyone else's
// deck is a 404, as a missing one.
func (a *api) getVisibility(w http.ResponseWriter, r *http.Request) {
	a.writeVisibility(w, r, "")
}

// putVisibility sets the visibility of the caller's deck from
// {"level","groups":[ids]} and answers it as GET does. Only the owner may;
// anyone else's deck is a 404, as a missing one.
func (a *api) putVisibility(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Level  string  `json:"level"`
		Groups []int64 `json:"groups"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := a.decks.SetVisibility(r.Context(), actor(r), r.PathValue("id"), decks.Visibility(in.Level), in.Groups); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeVisibility(w, r, usage.Visibility)
}

// writeVisibility answers the visibility of the caller's deck, counting
// the operation of the kind first unless it is "".
func (a *api) writeVisibility(w http.ResponseWriter, r *http.Request, kind string) {
	level, groups, err := a.decks.Visibility(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if kind != "" {
		a.count(r, kind)
	}
	writeJSON(w, http.StatusOK, toVisibilityJSON(level, groups))
}

// myGroups answers the caller's own groups, the ones a deck may be shared
// with.
func (a *api) myGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := a.decks.Groups(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]deckGroupJSON{"groups": toDeckGroupJSONs(groups)})
}
