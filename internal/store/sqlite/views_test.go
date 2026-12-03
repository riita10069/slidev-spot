package sqlite

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// SC-004: a view keeps nothing about the viewer but who it was, if signed
// in: no address, user agent, session, link or token.
func TestDeckViewsColumns(t *testing.T) {
	s, ctx := openTest(t)
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM pragma_table_info('deck_views') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"id", "deck_id", "version", "viewed_at", "furthest_page", "user_id"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deck_views columns = %v, want exactly %v", got, want)
	}
}

func mustView(t *testing.T, s *Store, v decks.View) int64 {
	t.Helper()
	id, err := s.AddView(t.Context(), v)
	if err != nil {
		t.Fatalf("AddView(%+v) error = %v", v, err)
	}
	return id
}

// getView reads a view's row back as stored.
func getView(t *testing.T, s *Store, id int64) decks.View {
	t.Helper()
	v, err := scanView(t, s, id)
	if err != nil {
		t.Fatalf("view %d: %v", id, err)
	}
	return v
}

func scanView(t *testing.T, s *Store, id int64) (decks.View, error) {
	var (
		v      decks.View
		at     int64
		userID *int64
	)
	err := s.db.QueryRowContext(t.Context(), `SELECT id, deck_id, version, viewed_at, furthest_page, user_id FROM deck_views WHERE id = ?`, id).
		Scan(&v.ID, &v.DeckID, &v.Version, &at, &v.FurthestPage, &userID)
	v.ViewedAt = fromMillis(at)
	if userID != nil {
		v.UserID = *userID
	}
	return v, err
}

func TestAddView(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	at := time.UnixMilli(1_780_000_000_123).UTC()
	putDeck(t, s, ctx, alice, "pitch", at)

	signedIn := mustView(t, s, decks.View{ID: 99, DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 1, UserID: bob.ID})
	anonymous := mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 3})
	if signedIn == 99 || anonymous == signedIn {
		t.Errorf("AddView ids = %d, %d; want fresh distinct ids", signedIn, anonymous)
	}
	want := decks.View{ID: signedIn, DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 1, UserID: bob.ID}
	if got := getView(t, s, signedIn); got != want {
		t.Errorf("signed-in view = %+v, want %+v", got, want)
	}
	// A NULL user_id reads back as 0.
	want = decks.View{ID: anonymous, DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 3}
	if got := getView(t, s, anonymous); got != want {
		t.Errorf("anonymous view = %+v, want %+v", got, want)
	}

	for _, v := range []decks.View{
		{DeckID: "pitch", Version: 2, ViewedAt: at, FurthestPage: 1},
		{DeckID: "pitch", Version: 0, ViewedAt: at, FurthestPage: 1},
		{DeckID: "missing", Version: 1, ViewedAt: at, FurthestPage: 1},
		{DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 1, UserID: bob.ID + 100},
	} {
		if _, err := s.AddView(ctx, v); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("AddView(%+v) error = %v, want ErrNotFound", v, err)
		}
	}
	if _, err := s.AddView(ctx, decks.View{DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 0}); err == nil {
		t.Error("AddView() with furthest page 0 succeeded")
	}
}

// The furthest page only goes up.
func TestRaiseViewPage(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	at := time.UnixMilli(1_780_000_000_000).UTC()
	putDeck(t, s, ctx, alice, "pitch", at)
	id := mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 1})
	other := mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 1})

	for _, step := range []struct{ page, want int64 }{{4, 4}, {2, 4}, {4, 4}, {7, 7}, {0, 7}, {-3, 7}} {
		if err := s.RaiseViewPage(ctx, id, step.page); err != nil {
			t.Fatalf("RaiseViewPage(%d) error = %v", step.page, err)
		}
		if got := getView(t, s, id).FurthestPage; got != step.want {
			t.Errorf("after RaiseViewPage(%d) furthest page = %d, want %d", step.page, got, step.want)
		}
	}
	if got := getView(t, s, other).FurthestPage; got != 1 {
		t.Errorf("the other view's furthest page = %d, want 1", got)
	}
	if err := s.RaiseViewPage(ctx, other+100, 2); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("RaiseViewPage(missing) error = %v, want ErrNotFound", err)
	}
}

// A deleted user's views stay, as anonymous ones; a deck that goes takes
// its views with it.
func TestViewsOutliveTheirViewer(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	at := time.UnixMilli(1_780_000_000_000).UTC()
	putDeck(t, s, ctx, alice, "pitch", at)
	putDeck(t, s, ctx, alice, "other", at)
	byBob := mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 2, UserID: bob.ID})
	onOther := mustView(t, s, decks.View{DeckID: "other", Version: 1, ViewedAt: at, FurthestPage: 1, UserID: bob.ID})

	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	want := decks.View{ID: byBob, DeckID: "pitch", Version: 1, ViewedAt: at, FurthestPage: 2}
	if got := getView(t, s, byBob); got != want {
		t.Errorf("view after its viewer was deleted = %+v, want %+v", got, want)
	}

	if _, err := s.db.ExecContext(ctx, `DELETE FROM decks WHERE id = 'pitch'`); err != nil {
		t.Fatal(err)
	}
	if _, err := scanView(t, s, byBob); err == nil {
		t.Error("the view of a deleted deck is still there")
	}
	if got := getView(t, s, onOther); got.DeckID != "other" {
		t.Errorf("view of another deck = %+v", got)
	}
	if c, err := s.ViewStats(ctx, "pitch", decks.ViewFilter{}, time.Time{}, 0); err != nil || c.Total != 0 {
		t.Errorf("ViewStats(deleted deck) = %+v, %v; want none", c, err)
	}
}

func day(d string, n int64) decks.DayCount { return decks.DayCount{Day: d, Count: n} }
func recent(at time.Time, version int64, username string) decks.RecentView {
	return decks.RecentView{ViewedAt: at, Version: version, Username: username}
}

func TestViewStats(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	// 2026-05-01T14:30:00Z, 23:30 on May 1 in UTC+9.
	t0 := time.Date(2026, 5, 1, 14, 30, 0, 0, time.UTC)
	putDeck(t, s, ctx, alice, "pitch", t0)
	putDeck(t, s, ctx, alice, "pitch", t0) // version 2
	putDeck(t, s, ctx, bob, "elsewhere", t0)

	for _, v := range []decks.View{
		{Version: 1, ViewedAt: t0.Add(-48 * time.Hour), FurthestPage: 5},                 // Apr 29 local, before since
		{Version: 1, ViewedAt: t0, FurthestPage: 2, UserID: bob.ID},                      // May 1 local
		{Version: 2, ViewedAt: t0.Add(time.Hour), FurthestPage: 2},                       // May 2 local
		{Version: 2, ViewedAt: t0.Add(2 * time.Hour), FurthestPage: 5, UserID: alice.ID}, // May 2 local, the owner
		{Version: 2, ViewedAt: t0.Add(25 * time.Hour), FurthestPage: 1, UserID: bob.ID},  // May 3 local
	} {
		v.DeckID = "pitch"
		mustView(t, s, v)
	}
	mustView(t, s, decks.View{DeckID: "elsewhere", Version: 1, ViewedAt: t0, FurthestPage: 9})

	// The latest views, the newest first.
	var (
		byBobOnMay3 = recent(t0.Add(25*time.Hour), 2, "bob")
		byAlice     = recent(t0.Add(2*time.Hour), 2, "alice")
		anonymous2  = recent(t0.Add(time.Hour), 2, "")
		byBob1      = recent(t0, 1, "bob")
		anonymous1  = recent(t0.Add(-48*time.Hour), 1, "")
	)
	since := t0.Add(-24 * time.Hour)
	jst := 9 * time.Hour
	for _, tt := range []struct {
		name   string
		filter decks.ViewFilter
		offset time.Duration
		want   decks.ViewCounts
	}{
		{"all", decks.ViewFilter{}, jst, decks.ViewCounts{
			Total:  5,
			Days:   []decks.DayCount{day("2026-05-01", 1), day("2026-05-02", 2), day("2026-05-03", 1)},
			Recent: []decks.RecentView{byBobOnMay3, byAlice, anonymous2, byBob1, anonymous1},
		}},
		{"UTC", decks.ViewFilter{}, 0, decks.ViewCounts{
			Total:  5,
			Days:   []decks.DayCount{day("2026-05-01", 3), day("2026-05-02", 1)},
			Recent: []decks.RecentView{byBobOnMay3, byAlice, anonymous2, byBob1, anonymous1},
		}},
		{"UTC-10", decks.ViewFilter{}, -10 * time.Hour, decks.ViewCounts{
			Total:  5,
			Days:   []decks.DayCount{day("2026-05-01", 3), day("2026-05-02", 1)},
			Recent: []decks.RecentView{byBobOnMay3, byAlice, anonymous2, byBob1, anonymous1},
		}},
		{"version 1", decks.ViewFilter{Version: 1}, jst, decks.ViewCounts{
			Total:  2,
			Days:   []decks.DayCount{day("2026-05-01", 1)},
			Recent: []decks.RecentView{byBob1, anonymous1},
		}},
		{"without the owner", decks.ViewFilter{ExcludeUserID: alice.ID}, jst, decks.ViewCounts{
			Total:  4,
			Days:   []decks.DayCount{day("2026-05-01", 1), day("2026-05-02", 1), day("2026-05-03", 1)},
			Recent: []decks.RecentView{byBobOnMay3, anonymous2, byBob1, anonymous1},
		}},
		{"version 2 without bob", decks.ViewFilter{Version: 2, ExcludeUserID: bob.ID}, jst, decks.ViewCounts{
			Total:  2,
			Days:   []decks.DayCount{day("2026-05-02", 2)},
			Recent: []decks.RecentView{byAlice, anonymous2},
		}},
		{"a version without views", decks.ViewFilter{Version: 3}, jst, decks.ViewCounts{
			Days: []decks.DayCount{}, Recent: []decks.RecentView{},
		}},
	} {
		got, err := s.ViewStats(ctx, "pitch", tt.filter, since, tt.offset)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: ViewStats() = %+v, %v\nwant %+v", tt.name, got, err, tt.want)
		}
	}

	// since is an instant: a view exactly at since counts, one just before
	// does not.
	got, err := s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, jst)
	if want := []decks.DayCount{day("2026-05-01", 1), day("2026-05-02", 2), day("2026-05-03", 1)}; err != nil || !reflect.DeepEqual(got.Days, want) {
		t.Errorf("ViewStats(since the second view) days = %+v, %v; want %+v", got.Days, err, want)
	}
	got, err = s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0.Add(time.Millisecond), jst)
	if want := []decks.DayCount{day("2026-05-02", 2), day("2026-05-03", 1)}; err != nil || !reflect.DeepEqual(got.Days, want) || got.Total != 5 {
		t.Errorf("ViewStats(just after the second view) = %+v, %v; want days %+v and total 5", got, err, want)
	}
}

// Only the latest decks.StatsRecent views are listed, and a deleted user's
// are no one's.
func TestViewStatsRecent(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	t0 := time.UnixMilli(1_780_000_000_000).UTC()
	putDeck(t, s, ctx, alice, "pitch", t0)
	for i := range decks.StatsRecent + 5 {
		mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: t0.Add(time.Duration(i) * time.Minute), FurthestPage: 1, UserID: bob.ID})
	}
	// Two views at the same instant: the later stored comes first.
	last := t0.Add(time.Hour)
	mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: last, FurthestPage: 1, UserID: alice.ID})
	mustView(t, s, decks.View{DeckID: "pitch", Version: 1, ViewedAt: last, FurthestPage: 1, UserID: bob.ID})
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}

	c, err := s.ViewStats(ctx, "pitch", decks.ViewFilter{}, t0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != decks.StatsRecent+7 || len(c.Recent) != decks.StatsRecent {
		t.Fatalf("ViewStats() total %d with %d recent, want %d with %d", c.Total, len(c.Recent), decks.StatsRecent+7, decks.StatsRecent)
	}
	if want := []decks.RecentView{recent(last, 1, ""), recent(last, 1, "alice")}; !reflect.DeepEqual(c.Recent[:2], want) {
		t.Errorf("ViewStats() recent starts %+v, want %+v", c.Recent[:2], want)
	}
	for i, r := range c.Recent[2:] {
		if want := recent(t0.Add(time.Duration(decks.StatsRecent+4-i)*time.Minute), 1, ""); r != want {
			t.Errorf("recent[%d] = %+v, want %+v", i+2, r, want)
		}
	}
}
