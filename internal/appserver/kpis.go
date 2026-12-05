package appserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/riita10069/slidev-spot/internal/usage"
)

// defaultKPIWeeks is how many weeks GET /api/admin/kpis reports without
// ?weeks.
const defaultKPIWeeks = 12

// kpiFlushTimeout bounds the wait for the counts queued before a read, so
// a slow database delays the report by this much at most; after it the
// report shows what is written.
const kpiFlushTimeout = 2 * time.Second

// kpiWeekJSON is one week of usage.WeekReport as the API shows it.
type kpiWeekJSON struct {
	Week           string                      `json:"week"`
	Start          string                      `json:"start"` // the Monday, YYYY-MM-DD in UTC
	DecksPublished int64                       `json:"decks_published"`
	DecksOpened    int64                       `json:"decks_opened"`
	Operations     int64                       `json:"operations"`
	Share          *float64                    `json:"ai_client_operation_share"` // null when no operations
	Counts         map[string]map[string]int64 `json:"counts"`
}

// getKPIs answers the weekly operation counts, ?weeks (1 to 52, default
// 12) of them, oldest first and the current week last. Only admins get
// here (ServeHTTP's /api/admin gate; the service checks again). Reading
// is not counted.
func (a *api) getKPIs(w http.ResponseWriter, r *http.Request) {
	if a.kpis == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	n, ok := kpiWeeks(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	// So the operations made just before are in the report. A flush that
	// times out still reports what is written.
	ctx, cancel := context.WithTimeout(r.Context(), kpiFlushTimeout)
	a.usage.Flush(ctx)
	cancel()
	reports, err := a.kpis.Weekly(r.Context(), actor(r), n)
	if errors.Is(err, usage.ErrInvalidWeeks) {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]kpiWeekJSON, len(reports))
	for i, rep := range reports {
		out[i] = kpiWeekJSON{
			Week:           rep.Week,
			Start:          rep.Start.UTC().Format(time.DateOnly),
			DecksPublished: rep.DecksPublished,
			DecksOpened:    rep.DecksOpened,
			Operations:     rep.Operations,
			Share:          rep.Share,
			Counts:         rep.Counts,
		}
	}
	writeJSON(w, http.StatusOK, map[string][]kpiWeekJSON{"weeks": out})
}

// kpiWeeks is the ?weeks of r: defaultKPIWeeks without it, otherwise one
// value of 1 to usage.MaxWeeks written in decimal digits only.
func kpiWeeks(r *http.Request) (int, bool) {
	values, ok := r.URL.Query()["weeks"]
	if !ok {
		return defaultKPIWeeks, true
	}
	if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > 2 {
		return 0, false
	}
	for _, c := range values[0] {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, _ := strconv.Atoi(values[0])
	return n, n >= 1 && n <= usage.MaxWeeks
}
