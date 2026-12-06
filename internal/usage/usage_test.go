package usage_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/usage"
)

func TestWeekKey(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*60*60)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		// 2020 has 53 ISO weeks; its last one ends on Sunday 3 January 2021.
		{time.Date(2020, 12, 31, 12, 0, 0, 0, time.UTC), "2020-W53"},
		{time.Date(2021, 1, 3, 23, 59, 59, 999_999_999, time.UTC), "2020-W53"},
		// A week starts on Monday at 00:00 UTC.
		{time.Date(2021, 1, 4, 0, 0, 0, 0, time.UTC), "2021-W01"},
		// Monday 08:30 in Tokyo is still Sunday in UTC.
		{time.Date(2021, 1, 4, 8, 30, 0, 0, tokyo), "2020-W53"},
		{time.Date(2021, 1, 4, 9, 0, 0, 0, tokyo), "2021-W01"},
		// 30 December 2024 is in the first week of 2025.
		{time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC), "2025-W01"},
		{time.Date(2024, 12, 29, 23, 59, 0, 0, time.UTC), "2024-W52"},
		// Zero-padded.
		{time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), "2026-W10"},
		{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "2026-W01"},
	} {
		if got := usage.WeekKey(tc.at); got != tc.want {
			t.Errorf("WeekKey(%v) = %q, want %q", tc.at, got, tc.want)
		}
	}
	// The keys sort as text in time order across years and weeks.
	if !(usage.WeekKey(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) < usage.WeekKey(time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC))) ||
		!(usage.WeekKey(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)) < usage.WeekKey(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))) {
		t.Error("week keys do not sort in time order")
	}
}

func monday(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestLastWeeks(t *testing.T) {
	want := []usage.Week{
		{Key: "2020-W52", Start: monday(2020, 12, 21)},
		{Key: "2020-W53", Start: monday(2020, 12, 28)},
		{Key: "2021-W01", Start: monday(2021, 1, 4)},
	}
	tokyo := time.FixedZone("JST", 9*60*60)
	for _, now := range []time.Time{
		time.Date(2021, 1, 4, 0, 0, 0, 0, time.UTC),           // Monday 00:00
		time.Date(2021, 1, 6, 15, 4, 5, 0, time.UTC),          // Wednesday
		time.Date(2021, 1, 10, 23, 59, 59, 0, time.UTC),       // Sunday night
		time.Date(2021, 1, 11, 8, 59, 0, 0, tokyo),            // Sunday night in UTC
		time.Date(2021, 1, 10, 23, 0, 0, 0, time.UTC).Local(), // any location
	} {
		if got := usage.LastWeeks(now, 3); !reflect.DeepEqual(got, want) {
			t.Errorf("LastWeeks(%v, 3) = %v, want %v", now, got, want)
		}
	}
	weeks := usage.LastWeeks(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), usage.MaxWeeks)
	if len(weeks) != usage.MaxWeeks || weeks[len(weeks)-1].Key != "2026-W18" {
		t.Fatalf("LastWeeks(52) = %d weeks ending %v", len(weeks), weeks[len(weeks)-1])
	}
	for i := 1; i < len(weeks); i++ {
		if weeks[i-1].Key >= weeks[i].Key || weeks[i].Start.Sub(weeks[i-1].Start) != 7*24*time.Hour ||
			weeks[i].Start.Weekday() != time.Monday {
			t.Errorf("weeks %v and %v are not consecutive", weeks[i-1], weeks[i])
		}
	}
}

// fakeRepo keeps the counts in memory.
type fakeRepo struct {
	mu       sync.Mutex
	counts   map[[3]string]int64
	from, to string
	err      error
	gate     chan struct{} // AddOperation waits for it when not nil
	hang     bool          // AddOperation waits for its context to end
	adds     int
}

func newFakeRepo() *fakeRepo { return &fakeRepo{counts: map[[3]string]int64{}} }

func (f *fakeRepo) AddOperation(ctx context.Context, week, kind, entry string, n int64) error {
	if f.gate != nil {
		<-f.gate
	}
	if f.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.adds++
	if f.err != nil {
		return f.err
	}
	f.counts[[3]string{week, kind, entry}] += n
	return nil
}

func (f *fakeRepo) OperationCounts(ctx context.Context, from, to string) ([]usage.Count, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.from, f.to = from, to
	if f.err != nil {
		return nil, f.err
	}
	var list []usage.Count
	for k, n := range f.counts {
		if k[0] >= from && k[0] <= to {
			list = append(list, usage.Count{Week: k[0], Kind: k[1], Entry: k[2], N: n})
		}
	}
	return list, nil
}

func (f *fakeRepo) total() (adds int, sum int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range f.counts {
		sum += n
	}
	return f.adds, sum
}

var (
	admin = identity.User{ID: 1, Username: "admin", Role: identity.RoleAdmin}
	user  = identity.User{ID: 2, Username: "aiko", Role: identity.RoleUser}
	now   = time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC) // Wednesday of 2026-W19
)

func fixedNow() time.Time { return now }

func TestWeeklyAdminOnly(t *testing.T) {
	svc := usage.NewService(newFakeRepo(), fixedNow)
	for _, actor := range []identity.User{user, {}} {
		if _, err := svc.Weekly(t.Context(), actor, 4); !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("Weekly by %q: err = %v, want ErrForbidden", actor.Username, err)
		}
	}
	// The admin check comes first.
	if _, err := svc.Weekly(t.Context(), user, 0); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("Weekly(0) by a user: err = %v, want ErrForbidden", err)
	}
}

func TestWeeklyBounds(t *testing.T) {
	svc := usage.NewService(newFakeRepo(), fixedNow)
	for _, n := range []int{-1, 0, 53, 1000} {
		if _, err := svc.Weekly(t.Context(), admin, n); !errors.Is(err, usage.ErrInvalidWeeks) {
			t.Errorf("Weekly(%d): err = %v, want ErrInvalidWeeks", n, err)
		}
	}
	for _, n := range []int{1, 52} {
		got, err := svc.Weekly(t.Context(), admin, n)
		if err != nil || len(got) != n {
			t.Errorf("Weekly(%d) = %d weeks, %v", n, len(got), err)
		}
	}
}

func TestWeekly(t *testing.T) {
	repo := newFakeRepo()
	add := func(week, kind, entry string, n int64) {
		if err := repo.AddOperation(t.Context(), week, kind, entry, n); err != nil {
			t.Fatal(err)
		}
	}
	add("2026-W17", usage.PublishNew, usage.CLI, 2)
	add("2026-W17", usage.PublishVersion, usage.CLI, 3)
	add("2026-W17", usage.PublishVersion, usage.Screen, 1)
	add("2026-W17", usage.Open, usage.Screen, 10)
	add("2026-W17", usage.Open, usage.MCP, 4)
	add("2026-W19", usage.Search, usage.Screen, 5)
	add("2026-W19", usage.Delete, usage.Screen, 1)
	add("2026-W15", usage.Open, usage.CLI, 99) // before the range
	svc := usage.NewService(repo, fixedNow)

	got, err := svc.Weekly(t.Context(), admin, 3)
	if err != nil {
		t.Fatalf("Weekly() error = %v", err)
	}
	if repo.from != "2026-W17" || repo.to != "2026-W19" {
		t.Errorf("OperationCounts(%q, %q), want 2026-W17 to 2026-W19", repo.from, repo.to)
	}
	keys := []string{}
	for _, w := range got {
		keys = append(keys, w.Week)
	}
	if !reflect.DeepEqual(keys, []string{"2026-W17", "2026-W18", "2026-W19"}) {
		t.Fatalf("weeks = %v", keys)
	}
	if !got[0].Start.Equal(monday(2026, 4, 20)) || !got[2].Start.Equal(monday(2026, 5, 4)) {
		t.Errorf("starts = %v, %v", got[0].Start, got[2].Start)
	}

	w := got[0]
	if w.DecksPublished != 2 || w.DecksOpened != 14 || w.Operations != 20 {
		t.Errorf("W17 published %d opened %d operations %d, want 2 14 20", w.DecksPublished, w.DecksOpened, w.Operations)
	}
	if c := w.Counts[usage.Publish]; c[usage.CLI] != 5 || c[usage.Screen] != 1 || c[usage.MCP] != 0 {
		t.Errorf("W17 publish counts = %v, want cli 5 screen 1 mcp 0", c)
	}
	if _, ok := w.Counts[usage.PublishNew]; ok {
		t.Error("Counts has publish_new; it is reported as publish")
	}
	if w.Share == nil || *w.Share != float64(5+4)/20 {
		t.Errorf("W17 share = %v, want 0.45", w.Share)
	}

	// An empty week is there with every kind and entry at 0 and no share.
	empty := got[1]
	if empty.Operations != 0 || empty.Share != nil || empty.DecksPublished != 0 || empty.DecksOpened != 0 {
		t.Errorf("W18 = %+v, want an empty week with a nil share", empty)
	}
	for _, w := range got {
		if len(w.Counts) != len(usage.ReportKinds) {
			t.Errorf("%s has %d kinds, want %d", w.Week, len(w.Counts), len(usage.ReportKinds))
		}
		for _, kind := range usage.ReportKinds {
			if len(w.Counts[kind]) != len(usage.Entries) {
				t.Errorf("%s %s = %v, want every entry", w.Week, kind, w.Counts[kind])
			}
		}
	}

	// Only the screen: a share of 0, not nil.
	if s := got[2].Share; s == nil || *s != 0 || got[2].Operations != 6 {
		t.Errorf("W19 share = %v operations %d, want 0 and 6", s, got[2].Operations)
	}
}

func TestWeeklyRepoError(t *testing.T) {
	repo := newFakeRepo()
	repo.err = errors.New("disk on fire")
	if _, err := usage.NewService(repo, fixedNow).Weekly(t.Context(), admin, 4); !errors.Is(err, repo.err) {
		t.Errorf("Weekly() error = %v, want the repository's", err)
	}
}

// syncBuffer is a log destination the writer goroutine and the test share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newRecorder(t *testing.T, repo usage.Repository) (*usage.Recorder, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	r := usage.NewRecorder(repo, fixedNow, slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(r.Close)
	return r, logs
}

func TestRecorderWrites(t *testing.T) {
	repo := newFakeRepo()
	r, _ := newRecorder(t, repo)
	r.Record(usage.Open, usage.Screen)
	r.Record(usage.Open, usage.Screen)
	r.Record(usage.PublishNew, usage.CLI)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatalf("Flush() error = %v", err)
	}
	want := map[[3]string]int64{
		{"2026-W19", usage.Open, usage.Screen}:    2,
		{"2026-W19", usage.PublishNew, usage.CLI}: 1,
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if !reflect.DeepEqual(repo.counts, want) {
		t.Errorf("counts = %v, want %v", repo.counts, want)
	}
}

// returnsSoon fails the test when f does not return within a second.
func returnsSoon(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("%s blocked", what)
	}
}

func TestRecordNeverBlocks(t *testing.T) {
	repo := newFakeRepo()
	repo.gate = make(chan struct{})
	r, logs := newRecorder(t, repo)
	// The writer takes one count and blocks on the repository; the queue
	// fills with QueueSize more, and the rest are dropped.
	returnsSoon(t, "Record with a blocked repository and a full queue", func() {
		for range usage.QueueSize + 10 {
			r.Record(usage.Search, usage.MCP)
		}
	})
	close(repo.gate)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatalf("Flush() error = %v", err)
	}
	// The writer, not Record, logs how many were dropped.
	if out := logs.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "operation counts dropped") {
		t.Errorf("no warning about the dropped counts in %q", out)
	}
	// What was queued is written; at most the 10 extra were dropped.
	if _, sum := repo.total(); sum < usage.QueueSize || sum > usage.QueueSize+9 {
		t.Errorf("wrote %d counts, want %d to %d", sum, usage.QueueSize, usage.QueueSize+9)
	}
}

func TestRecordLogsRepoErrors(t *testing.T) {
	repo := newFakeRepo()
	repo.err = errors.New("database is locked")
	r, logs := newRecorder(t, repo)
	returnsSoon(t, "Record with a failing repository", func() { r.Record(usage.Delete, usage.Screen) })
	if err := r.Flush(t.Context()); err != nil {
		t.Fatalf("Flush() error = %v, want nil: a write error is only logged", err)
	}
	if out := logs.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "database is locked") {
		t.Errorf("logs = %q, want the write error", out)
	}
	// The writer carries on after an error.
	repo.mu.Lock()
	repo.err = nil
	repo.mu.Unlock()
	r.Record(usage.Delete, usage.Screen)
	r.Flush(t.Context())
	if adds, sum := repo.total(); adds != 2 || sum != 1 {
		t.Errorf("adds %d sum %d, want 2 and 1", adds, sum)
	}
}

func TestFlushWaits(t *testing.T) {
	repo := newFakeRepo()
	repo.gate = make(chan struct{})
	r, _ := newRecorder(t, repo)
	for range 3 {
		r.Record(usage.Visibility, usage.CLI)
	}
	flushed := make(chan error, 1)
	go func() { flushed <- r.Flush(context.Background()) }()
	select {
	case err := <-flushed:
		t.Fatalf("Flush() = %v before the counts were written", err)
	case <-time.After(50 * time.Millisecond):
	}
	// Flush gives up with its context.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := r.Flush(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Flush(expiring ctx) = %v, want DeadlineExceeded", err)
	}
	close(repo.gate)
	if err := <-flushed; err != nil {
		t.Fatalf("Flush() error = %v", err)
	}
	if _, sum := repo.total(); sum != 3 {
		t.Errorf("Flush returned with %d of 3 counts written", sum)
	}
}

func TestCloseDrains(t *testing.T) {
	repo := newFakeRepo()
	r, logs := newRecorder(t, repo)
	for range 100 {
		r.Record(usage.Restore, usage.Screen)
	}
	r.Close()
	if _, sum := repo.total(); sum != 100 {
		t.Errorf("Close wrote %d of 100 counts", sum)
	}
	// After Close: Record drops with a warning, Flush and Close return.
	r.Record(usage.Restore, usage.Screen)
	r.Close()
	if err := r.Flush(t.Context()); err != nil {
		t.Errorf("Flush() after Close = %v", err)
	}
	if _, sum := repo.total(); sum != 100 {
		t.Errorf("a count recorded after Close was written")
	}
	if !strings.Contains(logs.String(), "dropped") {
		t.Errorf("no warning for the count after Close in %q", logs.String())
	}
}

func TestCloseGivesUp(t *testing.T) {
	defer usage.SetDrainTimeout(50 * time.Millisecond)()
	repo := newFakeRepo()
	repo.hang = true
	r, logs := newRecorder(t, repo)
	for range 100 {
		r.Record(usage.Open, usage.MCP)
	}
	returnsSoon(t, "Close with a hung repository", r.Close)
	out := logs.String()
	if !strings.Contains(out, "context canceled") || !strings.Contains(out, "operation counts dropped") {
		t.Errorf("logs = %q, want the cancelled write and the dropped counts", out)
	}
}

func TestRecordDropsUnknownNames(t *testing.T) {
	repo := newFakeRepo()
	r, logs := newRecorder(t, repo)
	r.Record("aiko searched for salaries", usage.Screen)
	r.Record(usage.Open, "10.0.0.7")
	r.Flush(t.Context())
	if adds, _ := repo.total(); adds != 0 {
		t.Errorf("unknown names reached the repository %d times", adds)
	}
	out := logs.String()
	if n := strings.Count(out, "unknown operation"); n != 2 {
		t.Errorf("logged %d unknown operations, want 2: %q", n, out)
	}
	if strings.Contains(out, "salaries") || strings.Contains(out, "10.0.0.7") {
		t.Errorf("the unknown values were logged: %q", out)
	}
}

func TestNilRecorder(t *testing.T) {
	var r *usage.Recorder
	r.Record(usage.Open, usage.Screen)
	if err := r.Flush(t.Context()); err != nil {
		t.Errorf("nil Flush() = %v", err)
	}
	r.Close()
}
