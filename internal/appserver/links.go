package appserver

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
)

// sharedPrefix is the API path of a share link's holder; the raw token
// follows it.
const sharedPrefix = "/api/shared/"

// linkJSON is a share link as its owner lists it; the token is only in the
// answer that creates the link, as url.
type linkJSON struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
}

func toLinkJSON(l decks.ShareLink) linkJSON {
	return linkJSON{ID: l.ID, CreatedAt: l.CreatedAt.UTC().Format(time.RFC3339), ExpiresAt: l.ExpiresAt.UTC().Format(time.RFC3339)}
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
// {"expiresIn": seconds} body (no body, or null, is decks.DefaultLinkTTL)
// and answers it with its url, the only time the token is shown. A body
// that is not a JSON object with a number (or null) expiresIn is 400
// invalid_request for every deck. Anyone else's deck is a 404, as a missing
// one, whatever the number; for the owner, a number that is not a whole
// count of seconds within the bounds is 400 invalid_expiry.
func (a *api) createLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExpiresIn *float64 `json:"expiresIn"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in)
	if err != nil && !errors.Is(err, io.EOF) {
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
	l, token, err := a.decks.CreateLink(r.Context(), actor(r), r.PathValue("id"), ttl)
	if err != nil {
		a.fail(w, r, err)
		return
	}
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
	a.noContent(w, r, a.decks.RevokeLink(r.Context(), actor(r), r.PathValue("id"), id))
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
}

// openShared answers the deck the token in the path is a live link to,
// signed in or not, the same way, with a frame URL whose grant names the
// link as the viewer. An unknown, expired, revoked or malformed token is
// the one 404 not_found.
func (a *api) openShared(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, sharedPrefix)
	if token == "" || strings.Contains(token, "/") {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	d, l, err := a.decks.OpenShared(r.Context(), token)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	// The link shows the latest version for now.
	g := decks.Grant{DeckID: d.ID, Version: int64(d.Version), OwnerID: d.OwnerID, LinkID: l.ID}
	writeJSON(w, http.StatusOK, sharedJSON{
		Title:     d.Title,
		Tags:      tags,
		UpdatedAt: d.UpdatedAt.UTC().Format(time.RFC3339),
		ExpiresAt: l.ExpiresAt.UTC().Format(time.RFC3339),
		FrameURL:  a.decksURL + "/?" + decks.GrantParam + "=" + a.grants.Issue(g),
	})
}
