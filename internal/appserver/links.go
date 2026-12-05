package appserver

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// sharedPrefix is the API path of a share link's holder; the raw token
// follows it.
const sharedPrefix = "/api/shared/"

// linkJSON is a share link as its owner lists it; the token is only in the
// answer that creates the link, as url.
type linkJSON struct {
	ID        int64       `json:"id"`
	Version   linkVersion `json:"version"`
	CreatedAt string      `json:"createdAt"`
	ExpiresAt string      `json:"expiresAt"`
}

// linkVersion is the version a link shows: its number, or "latest" (0) for
// a link that follows the deck's latest version.
type linkVersion int64

func (v linkVersion) MarshalJSON() ([]byte, error) {
	if v == 0 {
		return []byte(`"latest"`), nil
	}
	return strconv.AppendInt(nil, int64(v), 10), nil
}

func toLinkJSON(l decks.ShareLink) linkJSON {
	return linkJSON{ID: l.ID, Version: linkVersion(l.Version), CreatedAt: l.CreatedAt.UTC().Format(time.RFC3339), ExpiresAt: l.ExpiresAt.UTC().Format(time.RFC3339)}
}

// parseLinkPin reads the "version" of a new link: missing or null pins the
// deck's latest version now, "latest" follows the latest, and a number pins
// that version. A number that is not a whole count from 1 is -1, which the
// service refuses with invalid_version once it has checked the deck is the
// caller's. Anything else is not ok.
func parseLinkPin(raw json.RawMessage) (decks.LinkPin, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return decks.LinkPin{}, true
	}
	if raw[0] == '"' {
		var s string
		return decks.LinkPin{Latest: true}, json.Unmarshal(raw, &s) == nil && s == "latest"
	}
	var n float64
	if json.Unmarshal(raw, &n) != nil {
		return decks.LinkPin{}, false
	}
	if n < 1 || n > math.MaxInt32 || n != math.Trunc(n) {
		return decks.LinkPin{Version: -1}, true
	}
	return decks.LinkPin{Version: int64(n)}, true
}

// listLinks answers the live links to the caller's deck, newest first.
// Anyone else's deck is a 404, as a missing one.
func (a *api) listLinks(w http.ResponseWriter, r *http.Request) {
	links, err := a.decks.ListLinks(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]linkJSON, len(links))
	for i, l := range links {
		out[i] = toLinkJSON(l)
	}
	writeJSON(w, http.StatusOK, map[string][]linkJSON{"links": out})
}

// createLink makes a link to the caller's deck from an optional
// {"expiresIn": seconds, "version": n | "latest"} body (no body, or null,
// is decks.DefaultLinkTTL and the deck's latest version now, pinned) and
// answers it with its url, the only time the token is shown. A body that
// is not a JSON object with a number (or null) expiresIn and a number,
// "latest" (or null) version is 400 invalid_request for every deck. Anyone
// else's deck is a 404, as a missing one, whatever the numbers; for the
// owner, a number that is not a whole count of seconds within the bounds is
// 400 invalid_expiry, and a version the deck does not have 400
// invalid_version.
func (a *api) createLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExpiresIn *float64        `json:"expiresIn"`
		Version   json.RawMessage `json:"version"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in)
	if err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	pin, ok := parseLinkPin(in.Version)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	ttl := decks.DefaultLinkTTL
	if s := in.ExpiresIn; s != nil {
		// The service refuses -1 with invalid_expiry, after it has checked
		// that the deck is the caller's.
		ttl = -1
		if *s == math.Trunc(*s) && *s >= decks.MinLinkTTL.Seconds() && *s <= decks.MaxLinkTTL.Seconds() {
			ttl = time.Duration(*s) * time.Second
		}
	}
	l, token, err := a.decks.CreateLink(r.Context(), actor(r), r.PathValue("id"), ttl, pin)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.count(r, usage.Visibility)
	writeJSON(w, http.StatusCreated, struct {
		linkJSON
		URL string `json:"url"`
	}{toLinkJSON(l), a.publicURL + "/s/" + token})
}

// revokeLink deletes a link of the caller's deck; the next request with it
// is refused. An unknown link, a link of another deck and anyone else's
// deck are a 404.
func (a *api) revokeLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "linkId")
	if !ok {
		return
	}
	if err := a.decks.RevokeLink(r.Context(), actor(r), r.PathValue("id"), id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.count(r, usage.Visibility)
	w.WriteHeader(http.StatusNoContent)
}

// sharedRead reports whether r is GET /api/shared/<token>, which the API
// answers before it looks at any credential: the link is the credential.
func sharedRead(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, sharedPrefix)
}

// sharedJSON is a deck as the holder of a link to it sees it: no ID, name
// or app URL, nothing about its owner or its visibility.
type sharedJSON struct {
	Title     string   `json:"title"`
	Tags      []string `json:"tags"`
	UpdatedAt string   `json:"updatedAt"`
	ExpiresAt string   `json:"expiresAt"`
	FrameURL  string   `json:"frameUrl"`
	ViewKey   string   `json:"viewKey"`
}

// openShared answers the version of the deck the token in the path is a
// live link to that the link shows (the one it is pinned to, or the
// latest), signed in or not, the same way: that version's title, tags and
// publish time, with a frame URL whose grant names that version and the
// link as the viewer, and that grant as the view key. An unknown, expired, revoked or malformed token is
// the one 404 not_found.
func (a *api) openShared(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, sharedPrefix)
	if token == "" || strings.Contains(token, "/") {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	d, v, l, err := a.decks.OpenShared(r.Context(), token)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tags := v.Tags
	if tags == nil {
		tags = []string{}
	}
	g := decks.Grant{DeckID: d.ID, Version: int64(v.Number), OwnerID: d.OwnerID, LinkID: l.ID}
	frame, key := a.frame(g)
	writeJSON(w, http.StatusOK, sharedJSON{
		Title:     v.Title,
		Tags:      tags,
		UpdatedAt: v.PublishedAt.UTC().Format(time.RFC3339),
		ExpiresAt: l.ExpiresAt.UTC().Format(time.RFC3339),
		FrameURL:  frame,
		ViewKey:   key,
	})
}
