package appserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// versionJSON is one version of a deck in its history. RestoredFrom is the
// number of the version a rollback brought back, left out for an upload.
// PublishedBy, the publisher's username, is left out for a signed-out
// reader: the app names no user to someone who is not signed in. URL is the
// version's page in the app; Latest marks the deck's newest one.
type versionJSON struct {
	Version      int    `json:"version"`
	Title        string `json:"title"`
	PublishedAt  string `json:"publishedAt"`
	PublishedBy  string `json:"publishedBy,omitempty"`
	RestoredFrom int    `json:"restoredFrom,omitempty"`
	URL          string `json:"url"`
	Latest       bool   `json:"latest"`
}

// versionURL is the page of version n of the deck in the app.
func (a *api) versionURL(deckID string, n int) string {
	return a.publicURL + "/decks/" + deckID + "/versions/" + strconv.Itoa(n)
}

// parseVersion reads a version number from a path: a positive decimal in
// its one canonical form (no sign, no leading zero, no space).
func parseVersion(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 || strconv.Itoa(n) != s {
		return 0, false
	}
	return n, true
}

// listVersions answers the versions of a deck the caller may see, the
// newest first, naming the publishers only to a signed-in caller. Like getDeck, a deck that is hidden or missing is 404
// signed in and the one 401 signed out.
func (a *api) listVersions(w http.ResponseWriter, r *http.Request) {
	caller := actor(r)
	viewer, err := a.decks.ViewerOf(r.Context(), caller)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	id := r.PathValue("id")
	list, err := a.decks.Versions(r.Context(), viewer, id)
	if errors.Is(err, decks.ErrNotFound) && caller.ID <= 0 {
		err = auth.ErrUnauthenticated
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]versionJSON, len(list))
	for i, v := range list {
		by := v.PublisherName
		if caller.ID <= 0 {
			by = ""
		}
		out[i] = versionJSON{
			Version:      v.Number,
			Title:        v.Title,
			PublishedAt:  v.PublishedAt.UTC().Format(time.RFC3339),
			PublishedBy:  by,
			RestoredFrom: v.RestoredFrom,
			URL:          a.versionURL(id, v.Number),
			Latest:       i == 0,
		}
	}
	writeJSON(w, http.StatusOK, map[string][]versionJSON{"versions": out})
}

// deckVersion returns the deck with the id and its version named by n (a
// path element) when the viewer may see the deck. A malformed n, a missing
// version, and a hidden or missing deck all give decks.ErrNotFound.
func (a *api) deckVersion(ctx context.Context, viewer decks.Viewer, id, n string) (decks.Deck, decks.Version, error) {
	num, ok := parseVersion(n)
	if !ok {
		return decks.Deck{}, decks.Version{}, decks.ErrNotFound
	}
	d, err := a.decks.Get(ctx, viewer, id)
	if err != nil {
		return decks.Deck{}, decks.Version{}, err
	}
	v, err := a.decks.Version(ctx, viewer, id, num)
	if err != nil {
		return decks.Deck{}, decks.Version{}, err
	}
	return d, v, nil
}

// getVersion answers one version of a deck the caller may see, as getDeck
// answers the deck: the version's title, tags and number, updatedAt when it
// was published, latestVersion the deck's newest number, url the version's
// page, and a frame URL whose grant names this version, with its view key. Anything it cannot
// answer is 404 signed in and the one 401 signed out.
func (a *api) getVersion(w http.ResponseWriter, r *http.Request) {
	caller := actor(r)
	viewer, err := a.decks.ViewerOf(r.Context(), caller)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d, v, err := a.deckVersion(r.Context(), viewer, r.PathValue("id"), r.PathValue("n"))
	if errors.Is(err, decks.ErrNotFound) && caller.ID <= 0 {
		err = auth.ErrUnauthenticated
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out, err := a.toDeckJSON(r.Context(), caller, d)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out.Title = v.Title
	out.Tags = v.Tags
	if out.Tags == nil {
		out.Tags = []string{}
	}
	out.Version = v.Number
	out.LatestVersion = d.Version
	out.URL = a.versionURL(d.ID, v.Number)
	out.UpdatedAt = v.PublishedAt.UTC().Format(time.RFC3339)
	g := decks.Grant{DeckID: d.ID, Version: int64(v.Number), OwnerID: d.OwnerID, UserID: viewer.UserID, Session: a.grantSession(r, caller)}
	out.FrameURL, out.ViewKey = a.frame(g)
	writeJSON(w, http.StatusOK, out)
}

// rollback brings back a version of the caller's deck from a
// {"version": n} body by adding a new version with its content, and
// answers 201 with the deck at that new version. A body that is not a JSON
// object (null included), or a version that is neither a number nor null,
// is 400 invalid_request for every deck; a null or missing version is no
// version, as a number the deck has no version of. Anyone else's deck is a 404, as a missing one, whatever the number;
// for the owner, a number the deck has no version of is 400 invalid_version.
func (a *api) rollback(w http.ResponseWriter, r *http.Request) {
	var in *struct {
		Version *float64 `json:"version"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in == nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	// 0 is no version: the service refuses it with invalid_version once it
	// has checked that the deck is the caller's.
	n := 0
	if s := in.Version; s != nil && *s >= 1 && *s <= float64(1<<31) && *s == float64(int(*s)) {
		n = int(*s)
	}
	d, err := a.decks.Rollback(r.Context(), actor(r), r.PathValue("id"), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out, err := a.toDeckJSON(r.Context(), actor(r), d)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.count(r, usage.Restore)
	writeJSON(w, http.StatusCreated, out)
}
