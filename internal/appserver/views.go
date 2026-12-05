package appserver

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// viewsPath records views. It is answered before any credential check
// (see viewWrite): the view key is the credential.
const viewsPath = "/api/views"

// Bounds of the tz parameter of the stats, in minutes east of UTC: every
// offset in use, from UTC-12:00 to UTC+14:00.
const (
	minTZOffset = -720
	maxTZOffset = 840
)

// viewWrite reports whether r is POST /api/views, which the API answers
// before it looks at any credential, so a signed-out viewer of a public
// deck and a share link's holder can record too.
func viewWrite(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == viewsPath
}

// serveViews records one opening from a {"key": viewKey} body, viewKey
// being what getDeck, getVersion or openShared answered with the frame
// URL, and answers 204. It still passes the write check, so only the app's
// own page (or a client outside a browser) records: a script on the decks
// origin cannot. It reads nothing of the request but its body and the
// headers of that check; no address or user agent. A key that is not one,
// has expired, was already recorded, or whose viewer may no longer see the
// deck is the one 404 not_found; a body that is not such an object is 400
// invalid_request.
func (a *api) serveViews(w http.ResponseWriter, r *http.Request) {
	if !a.writeAllowed(r) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if a.views == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var in *struct {
		Key *string `json:"key"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in == nil || in.Key == nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := a.views.OpenView(r.Context(), *in.Key); err != nil {
		a.fail(w, r, err)
		return
	}
	// The view key is the credential, so an open is counted under the
	// screen however the deck was reached (a share link, the decks
	// origin), at the same point the view is recorded.
	a.usage.Record(usage.Open, usage.Screen)
	w.WriteHeader(http.StatusNoContent)
}

// statsJSON is the answer of GET /api/decks/{id}/stats.
type statsJSON struct {
	Total  int64          `json:"total"`
	Days   []dayOpensJSON `json:"days"`
	Recent []openJSON     `json:"recent"`
}

type dayOpensJSON struct {
	Date  string `json:"date"`
	Opens int64  `json:"opens"`
}

// openJSON is one of the latest opens. OpenedBy, the viewer's username,
// is left out for an anonymous one.
type openJSON struct {
	OpenedAt string `json:"openedAt"`
	Version  int64  `json:"version"`
	OpenedBy string `json:"openedBy,omitempty"`
}

// statsQuery reads the query of the stats: version (a number, or absent
// for every version), excludeOwn ("1", or "0" or absent) and tz (minutes
// east of UTC, absent for UTC). ok is false when any of them is malformed.
func statsQuery(r *http.Request) (version int, excludeOwn bool, tz time.Duration, ok bool) {
	q := r.URL.Query()
	if s, set := q["version"]; set {
		if version, ok = parseVersion(s[0]); !ok {
			return 0, false, 0, false
		}
	}
	switch q.Get("excludeOwn") {
	case "1":
		excludeOwn = true
	case "", "0":
	default:
		return 0, false, 0, false
	}
	if s, set := q["tz"]; set {
		m, err := strconv.Atoi(s[0])
		if err != nil || m < minTZOffset || m > maxTZOffset {
			return 0, false, 0, false
		}
		tz = time.Duration(m) * time.Minute
	}
	return version, excludeOwn, tz, true
}

// getStats answers the views of the caller's deck: the total, the opens of
// each of the last decks.StatsDays local days (today last) and the latest
// decks.StatsRecent opens with who opened each, if signed in. Anyone but the owner, an admin too, gets the
// 404 a missing deck gets; signed out, the API's one 401 comes first. A
// malformed query, or a version the deck does not have, is 400
// invalid_request for the owner only.
func (a *api) getStats(w http.ResponseWriter, r *http.Request) {
	if a.views == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	version, excludeOwn, tz, ok := statsQuery(r)
	if !ok {
		// The service checks the deck is the caller's before it refuses
		// -1, so nobody else learns the deck exists.
		version, excludeOwn, tz = -1, false, 0
	}
	st, err := a.views.Stats(r.Context(), actor(r), r.PathValue("id"), version, excludeOwn, tz)
	if errors.Is(err, decks.ErrInvalidVersion) {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := statsJSON{Total: st.Total, Days: make([]dayOpensJSON, len(st.Days)), Recent: make([]openJSON, len(st.Recent))}
	for i, d := range st.Days {
		out.Days[i] = dayOpensJSON{Date: d.Day, Opens: d.Count}
	}
	for i, o := range st.Recent {
		out.Recent[i] = openJSON{OpenedAt: o.ViewedAt.UTC().Format(time.RFC3339), Version: o.Version, OpenedBy: o.Username}
	}
	writeJSON(w, http.StatusOK, out)
}
