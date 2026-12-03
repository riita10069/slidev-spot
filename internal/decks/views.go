package decks

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// View is one opening of one version of a deck. It keeps no more than
// what the owner's statistics need: no address, user agent, session, link
// or token. FurthestPage is the furthest page the viewer reached, 1 or
// more, and only ever goes up. UserID is the signed-in viewer, 0 for an
// anonymous one (signed out, or a user deleted since).
type View struct {
	ID           int64
	DeckID       string
	Version      int64
	ViewedAt     time.Time
	FurthestPage int64
	UserID       int64
}

// ViewFilter narrows the views a statistic counts. Version 0 counts every
// version; ExcludeUserID 0 excludes no one (the owner's own views are left
// out by passing the owner's ID).
type ViewFilter struct {
	Version       int
	ExcludeUserID int64
}

// ViewCounts are a deck's view statistics for a ViewFilter.
type ViewCounts struct {
	// Total counts every view.
	Total int64
	// Days counts the views at or after the since of the query by local
	// day, the earliest first; days without views are left out.
	Days []DayCount
	// Pages counts the views by their FurthestPage, the lowest first;
	// pages no view ended on are left out.
	Pages []PageCount
	// Versions are the numbers of the versions that have views, the lowest
	// first.
	Versions []int64
}

// DayCount is the number of views on one local day, as "2006-01-02".
type DayCount struct {
	Day   string
	Count int64
}

// PageCount is the number of views whose furthest page was Page.
type PageCount struct {
	Page  int64
	Count int64
}

const (
	// ViewHandleTTL is how long the handle OpenView returns can raise the
	// view's furthest page.
	ViewHandleTTL = 12 * time.Hour
	// StatsDays is how many local days Stats counts views by, today last.
	StatsDays = 30

	// purposeView keeps a view handle from being taken for a grant or a
	// decks cookie, and back.
	purposeView = "view1"
)

// Views records the openings of decks from frame grants and gives their
// owners the statistics. It remembers in memory the nonces of the grants
// it has recorded until they expire, so each opening counts once.
type Views struct {
	svc    *Service
	grants *Grants

	mu    sync.Mutex
	used  map[string]int64 // grant nonce -> its Expires (Unix ms)
	swept int64            // when used was last swept of expired nonces (Unix ms)
}

// NewViews records views of svc's decks from the grants that grants signs.
func NewViews(svc *Service, grants *Grants) *Views {
	return &Views{svc: svc, grants: grants, used: map[string]int64{}}
}

// viewHandle is what a handle signs: the view, the page count of its
// version and when the handle expires (Unix ms). Nothing of it is stored.
type viewHandle struct {
	ViewID  int64 `json:"i"`
	Pages   int64 `json:"p"`
	Expires int64 `json:"e"`
}

// OpenView records one opening of the deck version that grant (as issued
// for a frame, still live) opens, at page clamped to the version's pages,
// and returns a handle for ReportPage. It checks again with ForGrant that
// the grant's viewer may still see the deck, so no view is recorded for
// anyone who may not. A share-link holder and a signed-out viewer are
// recorded as anonymous. A grant already recorded is refused, so each
// opening counts once. Every refusal is ErrNotFound.
func (vs *Views) OpenView(ctx context.Context, grant string, page int) (string, error) {
	g, ok := vs.grants.Parse(grant)
	if !ok || !vs.grants.Live(g) {
		return "", ErrNotFound
	}
	d, v, err := vs.svc.ForGrant(ctx, g)
	if err != nil {
		return "", err
	}
	count, err := vs.svc.pageCount(d.ID, v.ContentID)
	if err != nil {
		return "", err
	}
	if !vs.claim(g) {
		return "", ErrNotFound
	}
	userID := g.UserID
	if g.LinkID != 0 {
		userID = 0
	}
	id, err := vs.svc.repo.AddView(ctx, View{
		DeckID:       d.ID,
		Version:      int64(v.Number),
		ViewedAt:     vs.svc.now(),
		FurthestPage: clampPage(int64(page), count),
		UserID:       userID,
	})
	if err != nil {
		// Nothing was recorded, so the opening may still be.
		vs.release(g)
		return "", err
	}
	return vs.grants.sign(purposeView, viewHandle{
		ViewID:  id,
		Pages:   count,
		Expires: vs.grants.now().Add(ViewHandleTTL).UnixMilli(),
	}), nil
}

// ReportPage raises the furthest page of the handle's view to page,
// clamped to the version's pages; it never goes down. A handle that is not
// one OpenView made, or has expired, is ErrNotFound.
func (vs *Views) ReportPage(ctx context.Context, handle string, page int) error {
	var h viewHandle
	if !vs.grants.verify(purposeView, handle, &h) || h.ViewID <= 0 || h.Pages <= 0 ||
		vs.grants.now().UnixMilli() >= h.Expires {
		return ErrNotFound
	}
	return vs.svc.repo.RaiseViewPage(ctx, h.ViewID, clampPage(int64(page), h.Pages))
}

// claim marks g's nonce used until g expires, and reports whether it was
// unused. Expired nonces are dropped at most once a GrantTTL.
func (vs *Views) claim(g Grant) bool {
	now := vs.grants.now().UnixMilli()
	vs.mu.Lock()
	defer vs.mu.Unlock()
	if now-vs.swept >= GrantTTL.Milliseconds() {
		for n, exp := range vs.used {
			if exp <= now {
				delete(vs.used, n)
			}
		}
		vs.swept = now
	}
	key := string(g.Nonce)
	if _, ok := vs.used[key]; ok {
		return false
	}
	vs.used[key] = g.Expires
	return true
}

// release forgets that g's nonce was used.
func (vs *Views) release(g Grant) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	delete(vs.used, string(g.Nonce))
}

// clampPage keeps page within 1..count.
func clampPage(page, count int64) int64 {
	return max(1, min(page, count))
}

// pageCount is the number of pages (see Pages) of the stored slides.md of
// the deck's content, at least 1. It never reads the built SPA.
func (s *Service) pageCount(deckID, contentID string) (int64, error) {
	md, err := os.ReadFile(filepath.Join(s.storage.ContentDir(deckID, contentID), "slides.md"))
	if err != nil {
		return 0, err
	}
	return max(1, int64(len(Pages(md)))), nil
}

// Stats are the views of a deck for its owner.
type Stats struct {
	Total int64
	// Days are the StatsDays local days up to today, the oldest first,
	// with a Count (0 for a day without views) each.
	Days []DayCount
	// Pages are pages 1 to N, each with the views that reached it.
	Pages []PageViews
}

// PageViews is how many views reached Page: their furthest page is Page
// or later.
type PageViews struct {
	Page  int64
	Views int64
}

// Stats counts the views of the actor's deck: of version (0 for every
// version), leaving out the actor's own when excludeOwn, with days in the
// actor's tzOffset from UTC. Pages run to the version's page count; for
// every version, to the most pages of the versions that have views, or the
// furthest page a view reached when that is more. Only the owner may read
// them; anyone else, an admin too, gets ErrNotFound, as for a missing deck.
// A version the deck does not have gives ErrInvalidVersion.
func (vs *Views) Stats(ctx context.Context, actor identity.User, deckID string, version int, excludeOwn bool, tzOffset time.Duration) (Stats, error) {
	s := vs.svc
	d, err := s.owned(ctx, actor, deckID)
	if err != nil {
		return Stats{}, err
	}
	if version < 0 {
		return Stats{}, ErrInvalidVersion
	}
	versions, err := s.repo.ListVersions(ctx, d.ID)
	if err != nil {
		return Stats{}, err
	}
	content := map[int64]string{}
	for _, v := range versions {
		content[int64(v.Number)] = v.ContentID
	}
	if _, ok := content[int64(version)]; version > 0 && !ok {
		return Stats{}, ErrInvalidVersion
	}

	y, m, day := s.now().UTC().Add(tzOffset).Date()
	first := time.Date(y, m, day-(StatsDays-1), 0, 0, 0, 0, time.UTC)
	filter := ViewFilter{Version: version}
	if excludeOwn {
		filter.ExcludeUserID = actor.ID
	}
	c, err := s.repo.ViewStats(ctx, d.ID, filter, first.Add(-tzOffset), tzOffset)
	if err != nil {
		return Stats{}, err
	}

	var n int64
	measured := c.Versions
	if version > 0 {
		measured = []int64{int64(version)}
	}
	for _, number := range measured {
		contentID, ok := content[number]
		if !ok {
			continue
		}
		count, err := s.pageCount(d.ID, contentID)
		if err != nil {
			return Stats{}, err
		}
		n = max(n, count)
	}
	if version == 0 && len(c.Pages) > 0 {
		n = max(n, c.Pages[len(c.Pages)-1].Page)
	}

	st := Stats{Total: c.Total, Days: make([]DayCount, StatsDays), Pages: make([]PageViews, n)}
	byDay := map[string]int64{}
	for _, dc := range c.Days {
		byDay[dc.Day] = dc.Count
	}
	for i := range st.Days {
		key := first.AddDate(0, 0, i).Format(time.DateOnly)
		st.Days[i] = DayCount{Day: key, Count: byDay[key]}
	}
	// A view counts on every page up to its furthest one.
	for i := range st.Pages {
		st.Pages[i].Page = int64(i + 1)
	}
	for _, pc := range c.Pages {
		for p := int64(1); p <= min(pc.Page, n); p++ {
			st.Pages[p-1].Views += pc.Count
		}
	}
	return st, nil
}
