// Package usage counts what people and AI do with slidev-spot, per ISO
// week, per kind of operation and per entry point, for the admin's KPIs.
// A count is the only thing kept: no user, deck, title, query or address.
// It knows nothing about HTTP or the database.
package usage

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// The kinds of operation, as they are stored.
const (
	PublishNew     = "publish_new"     // a deck's first version
	PublishVersion = "publish_version" // a later version of a deck
	Open           = "open"
	Search         = "search"
	Visibility     = "visibility"
	Restore        = "restore"
	Delete         = "delete"
)

// The entry points an operation came through, as they are stored.
const (
	Screen = "screen"
	CLI    = "cli"
	MCP    = "mcp"
)

// Kinds are every kind of operation, Entries every entry point.
var (
	Kinds   = []string{PublishNew, PublishVersion, Open, Search, Visibility, Restore, Delete}
	Entries = []string{Screen, CLI, MCP}
)

func validKind(kind string) bool   { return slices.Contains(Kinds, kind) }
func validEntry(entry string) bool { return slices.Contains(Entries, entry) }

// Count is the number of operations of one kind through one entry point in
// one week.
type Count struct {
	Week  string
	Kind  string
	Entry string
	N     int64
}

// Repository keeps the counts. The SQLite and the PostgreSQL store
// implement it.
type Repository interface {
	// AddOperation adds n to the count of the week, kind and entry,
	// starting it at n when there is none.
	AddOperation(ctx context.Context, week, kind, entry string, n int64) error
	// OperationCounts returns the counts of the weeks from fromWeek to
	// toWeek, both included, ordered by week, kind and entry.
	OperationCounts(ctx context.Context, fromWeek, toWeek string) ([]Count, error)
}

// WeekKey is the ISO week of t in UTC, as "2006-W01". The year and the week
// are zero-padded, so the keys sort as text in time order.
func WeekKey(t time.Time) string {
	year, week := t.UTC().ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

// Week is one ISO week: its key and its Monday at 00:00 UTC.
type Week struct {
	Key   string
	Start time.Time
}

// LastWeeks returns the n weeks that end with the week of now, oldest first.
func LastWeeks(now time.Time, n int) []Week {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	weeks := make([]Week, n)
	for i := range weeks {
		start := monday.AddDate(0, 0, -7*(n-1-i))
		weeks[i] = Week{Key: WeekKey(start), Start: start}
	}
	return weeks
}
