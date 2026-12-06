package usage

import (
	"context"
	"errors"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// MaxWeeks is the most weeks Weekly reports.
const MaxWeeks = 52

// ErrInvalidWeeks means the number of weeks is not 1 to MaxWeeks.
var ErrInvalidWeeks = errors.New("usage: weeks must be 1 to 52")

// Publish is the report's kind for PublishNew and PublishVersion together.
const Publish = "publish"

// ReportKinds are the kinds of a WeekReport's Counts, in order.
var ReportKinds = []string{Publish, Open, Search, Visibility, Restore, Delete}

// reportKind is the kind of a WeekReport a stored kind counts in.
func reportKind(kind string) string {
	if kind == PublishNew || kind == PublishVersion {
		return Publish
	}
	return kind
}

// WeekReport is one week of operations.
type WeekReport struct {
	Week  string
	Start time.Time // Monday 00:00 UTC
	// DecksPublished counts the first versions of decks, DecksOpened the
	// openings of decks, Operations the operations of every kind.
	DecksPublished int64
	DecksOpened    int64
	Operations     int64
	// Counts is the number of operations by report kind (ReportKinds) and
	// entry point (Entries); every pair is there, 0 when none happened.
	Counts map[string]map[string]int64
	// Share is the part of Operations that came through the CLI or MCP,
	// nil when there were no operations.
	Share *float64
}

// Service reports the counts to admins.
type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// Weekly reports the n weeks that end with the current one, oldest first,
// every week even when nothing happened in it. Only an admin may see it.
func (s *Service) Weekly(ctx context.Context, actor identity.User, n int) ([]WeekReport, error) {
	if !actor.IsAdmin() {
		return nil, auth.ErrForbidden
	}
	if n < 1 || n > MaxWeeks {
		return nil, ErrInvalidWeeks
	}
	weeks := LastWeeks(s.now(), n)
	counts, err := s.repo.OperationCounts(ctx, weeks[0].Key, weeks[n-1].Key)
	if err != nil {
		return nil, err
	}
	reports := make([]WeekReport, n)
	byKey := make(map[string]*WeekReport, n)
	for i, w := range weeks {
		r := WeekReport{Week: w.Key, Start: w.Start, Counts: make(map[string]map[string]int64, len(ReportKinds))}
		for _, kind := range ReportKinds {
			r.Counts[kind] = make(map[string]int64, len(Entries))
			for _, entry := range Entries {
				r.Counts[kind][entry] = 0
			}
		}
		reports[i] = r
		byKey[w.Key] = &reports[i]
	}
	for _, c := range counts {
		r := byKey[c.Week]
		if r == nil || !validKind(c.Kind) || !validEntry(c.Entry) {
			continue
		}
		r.Counts[reportKind(c.Kind)][c.Entry] += c.N
		r.Operations += c.N
		switch c.Kind {
		case PublishNew:
			r.DecksPublished += c.N
		case Open:
			r.DecksOpened += c.N
		}
	}
	for i := range reports {
		r := &reports[i]
		if r.Operations == 0 {
			continue
		}
		var ai int64
		for _, kind := range ReportKinds {
			ai += r.Counts[kind][CLI] + r.Counts[kind][MCP]
		}
		share := float64(ai) / float64(r.Operations)
		r.Share = &share
	}
	return reports, nil
}
