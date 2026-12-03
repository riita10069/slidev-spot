package decks_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

// viewsFixture adds the grants and the views to a fixture.
type viewsFixture struct {
	*fixture
	grants *decks.Grants
	views  *decks.Views
}

func setupViews(t *testing.T) *viewsFixture {
	t.Helper()
	f := setup(t)
	g, err := decks.LoadGrants(f.ctx, f.store, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	return &viewsFixture{fixture: f, grants: g, views: decks.NewViews(f.svc, g)}
}

// slides is a slides.md of n pages.
func slides(n int) string {
	pages := make([]string, n)
	for i := range pages {
		pages[i] = "# Page " + string(rune('A'+i))
	}
	return strings.Join(pages, "\n\n---\n\n")
}

// grant issues a frame grant of the deck's current version for the viewer.
func (f *viewsFixture) grant(d decks.Deck, userID, linkID int64) string {
	return f.grants.Issue(decks.Grant{DeckID: d.ID, Version: int64(d.Version), OwnerID: d.OwnerID, UserID: userID, LinkID: linkID})
}

func (f *viewsFixture) open(t *testing.T, grant string) {
	t.Helper()
	if err := f.views.OpenView(f.ctx, grant); err != nil {
		t.Fatalf("OpenView() = %v", err)
	}
}

// storedView is a row of deck_views.
type storedView struct {
	Version  int64
	UserID   sql.NullInt64
	ViewedAt int64
}

// stored reads every view of every deck from the database, in order.
func (f *viewsFixture) stored(t *testing.T) []storedView {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT version, user_id, viewed_at FROM deck_views ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []storedView
	for rows.Next() {
		var v storedView
		if err := rows.Scan(&v.Version, &v.UserID, &v.ViewedAt); err != nil {
			t.Fatal(err)
		}
		got = append(got, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestOpenViewRecordsOnce(t *testing.T) {
	f := setupViews(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	d, _ := f.publish(t, alice, "talk", slides(3))
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilitySignedIn, nil); err != nil {
		t.Fatal(err)
	}

	g := f.grant(d, bob.ID, 0)
	f.open(t, g)
	// The same opening, replayed, does not count again.
	if err := f.views.OpenView(f.ctx, g); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("OpenView(replayed grant) = %v, want ErrNotFound", err)
	}
	// A new grant of the same viewer is a new opening.
	f.open(t, f.grant(d, bob.ID, 0))

	want := []storedView{
		{Version: 1, UserID: sql.NullInt64{Int64: bob.ID, Valid: true}, ViewedAt: f.now.UnixMilli()},
		{Version: 1, UserID: sql.NullInt64{Int64: bob.ID, Valid: true}, ViewedAt: f.now.UnixMilli()},
	}
	if got := f.stored(t); !reflect.DeepEqual(got, want) {
		t.Errorf("views = %+v, want %+v", got, want)
	}

	// A replay stays refused until the grant expires, and then it is
	// refused as expired: the nonces may be forgotten.
	f.now = f.now.Add(decks.GrantTTL + time.Second)
	f.open(t, f.grant(d, bob.ID, 0)) // sweeps the expired nonces
	if err := f.views.OpenView(f.ctx, g); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("OpenView(replayed expired grant) = %v, want ErrNotFound", err)
	}
	if got := len(f.stored(t)); got != 3 {
		t.Errorf("%d views, want 3", got)
	}
}

func TestOpenViewRefuses(t *testing.T) {
	f := setupViews(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	d, _ := f.publish(t, alice, "talk", slides(3))
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilitySignedIn, nil); err != nil {
		t.Fatal(err)
	}

	expired := f.grant(d, bob.ID, 0)
	f.now = f.now.Add(decks.GrantTTL)
	good := f.grant(d, bob.ID, 0)
	forged := good[:len(good)-2] + "AA"
	if forged == good {
		forged = good[:len(good)-2] + "BB"
	}
	other := decks.NewGrants(make([]byte, 32), func() time.Time { return f.now })
	payload, _, _ := strings.Cut(good, ".")

	for name, grant := range map[string]string{
		"expired":          expired,
		"forged signature": forged,
		"other key":        other.Issue(decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, UserID: bob.ID}),
		"no signature":     payload,
		"empty":            "",
		"cookie":           f.grants.Cookie([]decks.Grant{f.grants.Exchange(mustParse(t, f.grants, good))}),
		"missing version":  f.grants.Issue(decks.Grant{DeckID: d.ID, Version: 2, OwnerID: alice.ID, UserID: bob.ID}),
		"other owner":      f.grants.Issue(decks.Grant{DeckID: d.ID, Version: 1, OwnerID: bob.ID, UserID: bob.ID}),
		"missing deck":     f.grants.Issue(decks.Grant{DeckID: "nope", Version: 1, OwnerID: alice.ID, UserID: alice.ID}),
	} {
		if err := f.views.OpenView(f.ctx, grant); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("OpenView(%s) = %v, want ErrNotFound", name, err)
		}
	}

	// The viewer lost access after the grant was issued.
	lost := f.grant(d, bob.ID, 0)
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilityPrivate, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.views.OpenView(f.ctx, lost); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("OpenView(viewer lost access) = %v, want ErrNotFound", err)
	}
	// A signed-out viewer of a deck that is no longer public.
	if err := f.views.OpenView(f.ctx, f.grant(d, 0, 0)); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("OpenView(signed out, private deck) = %v, want ErrNotFound", err)
	}
	if got := f.stored(t); len(got) != 0 {
		t.Errorf("refused openings recorded views %+v", got)
	}
	// The owner still may.
	f.open(t, f.grant(d, alice.ID, 0))
	if got := len(f.stored(t)); got != 1 {
		t.Errorf("%d views, want 1", got)
	}
}

func TestOpenViewAnonymous(t *testing.T) {
	f := setupViews(t)
	alice := f.user(t, "alice")
	d, _ := f.publish(t, alice, "talk", slides(3))

	l, _ := f.link(t, alice, d.ID, decks.DefaultLinkTTL)
	f.open(t, f.grant(d, 0, l.ID))
	// A revoked link opens nothing, so records nothing.
	revoked := f.grant(d, 0, l.ID)
	if err := f.svc.RevokeLink(f.ctx, alice, d.ID, l.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.views.OpenView(f.ctx, revoked); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("OpenView(revoked link) = %v, want ErrNotFound", err)
	}
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilityPublic, nil); err != nil {
		t.Fatal(err)
	}
	f.open(t, f.grant(d, 0, 0))

	got := f.stored(t)
	if len(got) != 2 || got[0].UserID.Valid || got[1].UserID.Valid {
		t.Errorf("views = %+v, want two anonymous ones", got)
	}
	// The owner's statistics name neither.
	st, err := f.views.Stats(f.ctx, alice, d.ID, 0, false, 0)
	if err != nil || len(st.Recent) != 2 || st.Recent[0].Username != "" || st.Recent[1].Username != "" {
		t.Errorf("Stats() recent = %+v, %v; want two views by no one", st.Recent, err)
	}
}

func TestStatsOwnerOnly(t *testing.T) {
	f := setupViews(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	admin, err := f.store.CreateUser(f.ctx, "root", identity.RoleAdmin, "x")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := f.publish(t, alice, "talk", slides(2))
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilityPublic, nil); err != nil {
		t.Fatal(err)
	}
	f.open(t, f.grant(d, bob.ID, 0))

	for name, u := range map[string]identity.User{"viewer": bob, "admin": admin, "signed out": {}} {
		if _, err := f.views.Stats(f.ctx, u, d.ID, 0, false, 0); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("Stats(%s) = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := f.views.Stats(f.ctx, alice, "nope", 0, false, 0); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Stats(missing deck) = %v, want ErrNotFound", err)
	}
	// A version the deck does not have, for its owner only.
	for _, v := range []int{2, -1} {
		if _, err := f.views.Stats(f.ctx, alice, d.ID, v, false, 0); !errors.Is(err, decks.ErrInvalidVersion) {
			t.Errorf("Stats(version %d) = %v, want ErrInvalidVersion", v, err)
		}
		if _, err := f.views.Stats(f.ctx, bob, d.ID, v, false, 0); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("Stats(bob, version %d) = %v, want ErrNotFound", v, err)
		}
	}
	st, err := f.views.Stats(f.ctx, alice, d.ID, 1, false, 0)
	if err != nil || st.Total != 1 {
		t.Errorf("Stats(owner) = %+v, %v; want one view", st, err)
	}
}

func rv(at time.Time, version int64, username string) decks.RecentView {
	return decks.RecentView{ViewedAt: at, Version: version, Username: username}
}

func TestStats(t *testing.T) {
	f := setupViews(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	// 2026-05-01T14:30:00Z: 23:30 on May 1 in UTC+9.
	t0 := time.Date(2026, 5, 1, 14, 30, 0, 0, time.UTC)
	f.now = t0.Add(-40 * 24 * time.Hour)
	v1, _ := f.publish(t, alice, "talk", slides(3))
	v2, _ := f.publish(t, alice, "talk", slides(5))
	v3, _ := f.publish(t, alice, "talk", slides(8)) // never viewed
	if err := f.svc.SetVisibility(f.ctx, alice, v1.ID, decks.VisibilitySignedIn, nil); err != nil {
		t.Fatal(err)
	}
	// A view of the deck at version d, at time at, by u.
	view := func(d decks.Deck, at time.Time, u identity.User) {
		t.Helper()
		f.now = at
		f.open(t, f.grant(d, u.ID, 0))
	}
	view(v1, t0.Add(-35*24*time.Hour), bob) // before the 30 days
	view(v1, t0.Add(-29*24*time.Hour), bob) // Apr 2 local, a day before the window
	view(v2, t0.Add(-time.Hour), bob)       // May 1 local
	view(v2, t0, alice)                     // May 1 local, the owner
	view(v2, t0.Add(time.Hour), bob)        // May 2 local
	f.now = t0.Add(time.Hour)               // 00:30 on May 2 in UTC+9
	_ = v3

	jst := 9 * time.Hour
	st, err := f.views.Stats(f.ctx, alice, v1.ID, 0, false, jst)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 5 {
		t.Errorf("Total = %d, want 5", st.Total)
	}
	if len(st.Days) != decks.StatsDays || st.Days[0].Day != "2026-04-03" || st.Days[29].Day != "2026-05-02" {
		t.Fatalf("Days = %+v, want the 30 days Apr 3 to May 2", st.Days)
	}
	counts := map[string]int64{}
	for i, d := range st.Days {
		if d.Count != 0 {
			counts[d.Day] = d.Count
		}
		if i > 0 && d.Day <= st.Days[i-1].Day {
			t.Errorf("Days are not in order: %+v", st.Days)
		}
	}
	// Apr 2 23:30 local is the view 29 days before t0: one day too old for
	// a window that ends on May 2.
	if want := map[string]int64{"2026-05-01": 2, "2026-05-02": 1}; !reflect.DeepEqual(counts, want) {
		t.Errorf("days with views = %v, want %v", counts, want)
	}
	// The latest views, the newest first, naming who opened each.
	recent := []decks.RecentView{
		rv(t0.Add(time.Hour), 2, "bob"),
		rv(t0, 2, "alice"),
		rv(t0.Add(-time.Hour), 2, "bob"),
		rv(t0.Add(-29*24*time.Hour), 1, "bob"),
		rv(t0.Add(-35*24*time.Hour), 1, "bob"),
	}
	if !reflect.DeepEqual(st.Recent, recent) {
		t.Errorf("Recent = %+v, want %+v", st.Recent, recent)
	}

	// In UTC the same instant is still May 1, and the window starts Apr 2.
	utc, err := f.views.Stats(f.ctx, alice, v1.ID, 0, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	counts = map[string]int64{}
	for _, d := range utc.Days {
		if d.Count != 0 {
			counts[d.Day] = d.Count
		}
	}
	if want := map[string]int64{"2026-04-02": 1, "2026-05-01": 3}; utc.Days[29].Day != "2026-05-01" || !reflect.DeepEqual(counts, want) {
		t.Errorf("UTC days = %+v, want %v ending May 1", utc.Days, want)
	}

	// Version 1 only.
	st, err = f.views.Stats(f.ctx, alice, v1.ID, 1, false, jst)
	if want := recent[3:]; err != nil || st.Total != 2 || !reflect.DeepEqual(st.Recent, want) {
		t.Errorf("Stats(version 1) = %+v, %v; want 2 views, recent %+v", st, err, want)
	}
	// Version 2 without the owner's own view.
	st, err = f.views.Stats(f.ctx, alice, v1.ID, 2, true, jst)
	if want := []decks.RecentView{recent[0], recent[2]}; err != nil || st.Total != 2 || !reflect.DeepEqual(st.Recent, want) {
		t.Errorf("Stats(version 2, without own) = %+v, %v; want 2 views, recent %+v", st, err, want)
	}
	// Version 3 has no views: no recent ones and 30 zero days.
	st, err = f.views.Stats(f.ctx, alice, v1.ID, 3, false, jst)
	if err != nil || st.Total != 0 || st.Recent == nil || len(st.Recent) != 0 || len(st.Days) != decks.StatsDays {
		t.Fatalf("Stats(version 3) = %+v, %v", st, err)
	}
	for _, d := range st.Days {
		if d.Count != 0 {
			t.Errorf("Stats(version 3) days = %+v, want zeros", st.Days)
		}
	}
}

func TestStatsWithoutViews(t *testing.T) {
	f := setupViews(t)
	alice := f.user(t, "alice")
	d, _ := f.publish(t, alice, "talk", slides(4))
	f.open(t, f.grant(d, alice.ID, 0))

	// Only the owner's own view, left out: nothing.
	st, err := f.views.Stats(f.ctx, alice, d.ID, 0, true, 0)
	if err != nil || st.Total != 0 || len(st.Recent) != 0 || len(st.Days) != decks.StatsDays {
		t.Errorf("Stats(without own) = %+v, %v; want no views", st, err)
	}
	st, err = f.views.Stats(f.ctx, alice, d.ID, 0, false, 0)
	if want := []decks.RecentView{rv(f.now, 1, "alice")}; err != nil || st.Total != 1 || !reflect.DeepEqual(st.Recent, want) ||
		st.Days[29].Day != f.now.Format(time.DateOnly) || st.Days[29].Count != 1 {
		t.Errorf("Stats = %+v, %v; want recent %+v and today 1", st, err, want)
	}
}

// failingViews is the store with an AddView that fails while fail is set.
type failingViews struct {
	*sqlite.Store
	fail bool
}

func (r *failingViews) AddView(ctx context.Context, v decks.View) (int64, error) {
	if r.fail {
		return 0, errors.New("disk on fire")
	}
	return r.Store.AddView(ctx, v)
}

// TestOpenViewRetriesAfterFailure: when the view could not be stored, the
// same grant may still record it, once.
func TestOpenViewRetriesAfterFailure(t *testing.T) {
	f := setupViews(t)
	repo := &failingViews{Store: f.store, fail: true}
	f.svc = decks.New(repo, f.storage, func() time.Time { return f.now }, slog.New(slog.DiscardHandler))
	f.views = decks.NewViews(f.svc, f.grants)
	alice := f.user(t, "alice")
	d, _ := f.publish(t, alice, "talk", slides(2))

	g := f.grant(d, alice.ID, 0)
	if err := f.views.OpenView(f.ctx, g); err == nil || errors.Is(err, decks.ErrNotFound) {
		t.Fatalf("OpenView(failing store) = %v, want the store's error", err)
	}
	if got := f.stored(t); len(got) != 0 {
		t.Fatalf("views = %+v, want none", got)
	}
	repo.fail = false
	f.open(t, g)
	if err := f.views.OpenView(f.ctx, g); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("OpenView(replayed grant) = %v, want ErrNotFound", err)
	}
	if got := f.stored(t); len(got) != 1 {
		t.Errorf("views = %+v, want one", got)
	}
}
