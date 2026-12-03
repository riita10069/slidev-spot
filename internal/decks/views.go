package decks

import "time"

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
