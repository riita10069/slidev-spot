package appserver

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// maxPublishBytes caps the whole multipart body of a publish; a variable so
// tests can lower it.
var maxPublishBytes int64 = 200_000_000

// maxNameField caps the name field; a valid name (64 characters) is far
// shorter, so anything longer is refused as invalid_name.
const maxNameField = 1024

// maxQueryBytes caps the q parameter of GET /api/decks; the service reads
// at most 200 characters of it anyway.
const maxQueryBytes = 1024

// deckJSON is a deck as the API shows it. Tags is always an array. URL is
// the deck's page in the app (/decks/<id> on PUBLIC_URL). FrameURL, only
// on GET /api/decks/{id}, opens the deck's SPA on the decks origin with a
// fresh grant; ViewKey, with it, is that grant, for POST /api/views. Snippet, only on a list with q, is the slides.md text a
// reader sees (the markup left out) around the first match. Owner says
// whether the caller owns the deck; Visibility, only for the owner, is who
// else may see it. Version is the number of the latest version, so a
// publish answers the number of the version it added; on the view of one
// version (GET /api/decks/{id}/versions/{n}) it is that version's number,
// and LatestVersion, only there, the latest one's.
type deckJSON struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Title         string          `json:"title"`
	Tags          []string        `json:"tags"`
	Version       int             `json:"version"`
	LatestVersion int             `json:"latestVersion,omitempty"`
	URL           string          `json:"url"`
	FrameURL      string          `json:"frameUrl,omitempty"`
	ViewKey       string          `json:"viewKey,omitempty"`
	UpdatedAt     string          `json:"updatedAt"`
	Snippet       string          `json:"snippet,omitempty"`
	Owner         bool            `json:"owner"`
	Visibility    *visibilityJSON `json:"visibility,omitempty"`
}

// toDeckJSON shows d to caller; the deck's groups are read only for the
// owner of a groups deck.
func (a *api) toDeckJSON(ctx context.Context, caller identity.User, d decks.Deck) (deckJSON, error) {
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	out := deckJSON{
		ID:        d.ID,
		Name:      d.Name,
		Title:     d.Title,
		Tags:      tags,
		Version:   d.Version,
		URL:       a.publicURL + "/decks/" + d.ID,
		UpdatedAt: d.UpdatedAt.UTC().Format(time.RFC3339),
		Owner:     caller.ID > 0 && caller.ID == d.OwnerID,
	}
	if out.Owner {
		var groups []identity.Group
		if d.Visibility == decks.VisibilityGroups {
			var err error
			if _, groups, err = a.decks.Visibility(ctx, caller, d.ID); err != nil {
				return deckJSON{}, err
			}
		}
		out.Visibility = toVisibilityJSON(d.Visibility, groups)
	}
	return out, nil
}

// listDecks answers the decks the actor can see. With q (words that must
// all occur) or tag it lists only the decks found, in the service's order,
// each with its snippet. There is no count: decks the actor cannot see
// leave no trace in the reply.
func (a *api) listDecks(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q, tag := query.Get("q"), query.Get("tag")
	if len(q) > maxQueryBytes || !utf8.ValidString(q) {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	viewer, err := a.decks.ViewerOf(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var out []deckJSON
	if q == "" && tag == "" {
		list, err := a.decks.List(r.Context(), viewer)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = make([]deckJSON, len(list))
		for i, d := range list {
			if out[i], err = a.toDeckJSON(r.Context(), actor(r), d); err != nil {
				a.fail(w, r, err)
				return
			}
		}
	} else {
		results, err := a.decks.Search(r.Context(), viewer, q, tag)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = make([]deckJSON, len(results))
		for i, res := range results {
			if out[i], err = a.toDeckJSON(r.Context(), actor(r), res.Deck); err != nil {
				a.fail(w, r, err)
				return
			}
			out[i].Snippet = res.Snippet
		}
		a.count(r, usage.Search)
	}
	writeJSON(w, http.StatusOK, map[string][]deckJSON{"decks": out})
}

// getDeck answers the deck to anyone the rule lets see it (decks.Service.Get),
// signed out too for a public deck. Signed out, a deck that is hidden or
// missing answers the 401 every other signed-out path gets, so neither
// tells anything; signed in, both are 404.
func (a *api) getDeck(w http.ResponseWriter, r *http.Request) {
	caller := actor(r)
	viewer, err := a.decks.ViewerOf(r.Context(), caller)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d, err := a.decks.Get(r.Context(), viewer, r.PathValue("id"))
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
	// Whoever may see the deck gets a grant for the decks origin, which
	// checks the same rule again on every request (decks.Service.ForGrant);
	// each call issues a new one, valid for decks.GrantTTL, of the latest
	// version.
	g := decks.Grant{DeckID: d.ID, Version: int64(d.Version), OwnerID: d.OwnerID, UserID: viewer.UserID, Session: a.grantSession(r, caller)}
	out.FrameURL, out.ViewKey = a.frame(g)
	writeJSON(w, http.StatusOK, out)
}

// publishDeck takes a multipart/form-data body with the fields name, slides
// (slides.md) and dist (the gzip tar of the built SPA), in any order. The
// dist streams into the upload's staging directory under DATA_DIR, and
// slides.md (at most 10 MiB) is read for its title and written there; the
// body is never buffered as a whole nor written to /tmp. Other fields are
// ignored. It answers 201 for a new deck and 200 when it added a version
// to the actor's deck of that name.
func (a *api) publishDeck(w http.ResponseWriter, r *http.Request) {
	body := &limitHit{r: http.MaxBytesReader(w, r.Body, maxPublishBytes)}
	r.Body = body
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	up, err := a.decks.NewUpload()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer up.Close()

	// readErr is set when reading the body itself failed (a cut-off or
	// malformed form), which the services would otherwise report as a bad
	// file.
	var readErr error
	failed := func(err error) {
		switch {
		case body.hit:
			writeError(w, http.StatusRequestEntityTooLarge, "too_large")
		case readErr != nil:
			writeError(w, http.StatusBadRequest, "invalid_request")
		default:
			a.fail(w, r, err)
		}
	}
	var name string
	seen := map[string]bool{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			readErr = err
			failed(err)
			return
		}
		field := part.FormName()
		if field != "name" && field != "slides" && field != "dist" {
			if _, err := io.Copy(io.Discard, part); err != nil {
				readErr = err
				failed(err)
				return
			}
			continue
		}
		if seen[field] {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		seen[field] = true
		pr := &partReader{p: part, err: &readErr}
		switch field {
		case "name":
			b, rerr := io.ReadAll(io.LimitReader(pr, maxNameField+1))
			switch {
			case rerr != nil:
				err = rerr
			case len(b) > maxNameField:
				err = decks.ErrInvalidName
			default:
				name = string(b)
			}
		case "slides":
			err = up.Slides(pr)
		case "dist":
			err = up.Dist(pr)
		}
		if err == nil && readErr == nil {
			// The service may stop before the end of a part (a tar
			// has trailing padding); the rest must still be well formed.
			_, err = io.Copy(io.Discard, pr)
		}
		if err != nil || readErr != nil {
			failed(err)
			return
		}
	}
	if !seen["name"] {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	d, created, err := up.Commit(r.Context(), actor(r), name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status, kind := http.StatusOK, usage.PublishVersion
	if created {
		status, kind = http.StatusCreated, usage.PublishNew
	}
	out, err := a.toDeckJSON(r.Context(), actor(r), d)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.count(r, kind)
	writeJSON(w, status, out)
}

// deleteDeck deletes the deck with every version, share link and view, and
// its files. Only the owner may: a missing deck and anyone else's, an
// admin's included, are the same 404, so the reply never tells that a deck
// exists. It cannot be undone. It answers 204 with no body.
func (a *api) deleteDeck(w http.ResponseWriter, r *http.Request) {
	if err := a.decks.Delete(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	a.count(r, usage.Delete)
	w.WriteHeader(http.StatusNoContent)
}

// multipartPublish reports whether r is a publish with a multipart body,
// the one write a cookie request may send without a JSON body.
func multipartPublish(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/decks" &&
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "multipart/form-data")
}

// limitHit notes when the body went over its http.MaxBytesReader limit,
// whatever error the multipart reader then makes of it.
type limitHit struct {
	r   io.ReadCloser
	hit bool
}

func (l *limitHit) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		l.hit = true
	}
	return n, err
}

func (l *limitHit) Close() error { return l.r.Close() }

// partReader reads a part and keeps the first read error other than EOF
// in err.
type partReader struct {
	p   *multipart.Part
	err *error
}

func (pr *partReader) Read(b []byte) (int, error) {
	n, err := pr.p.Read(b)
	if err != nil && !errors.Is(err, io.EOF) && *pr.err == nil {
		*pr.err = err
	}
	return n, err
}

// frame issues a grant of g and returns the frame URL that opens it on the
// decks origin and the view key, the grant itself, that records the
// opening (POST /api/views).
func (a *api) frame(g decks.Grant) (url, viewKey string) {
	grant := a.grants.Issue(g)
	return a.decksURL + "/?" + decks.GrantParam + "=" + grant, grant
}
