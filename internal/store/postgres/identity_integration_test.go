//go:build integration

package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
)

var _ auth.Repository = (*Store)(nil)

func openTest(t *testing.T) (*Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, newDatabase(t))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, ctx
}

func mustUser(t *testing.T, s *Store, ctx context.Context, name string, role identity.Role) identity.User {
	t.Helper()
	u, err := s.CreateUser(ctx, name, role, "hash-"+name)
	if err != nil {
		t.Fatalf("CreateUser(%q) error = %v", name, err)
	}
	return u
}

func mustGroup(t *testing.T, s *Store, ctx context.Context, name string) identity.Group {
	t.Helper()
	g, err := s.CreateGroup(ctx, name)
	if err != nil {
		t.Fatalf("CreateGroup(%q) error = %v", name, err)
	}
	return g
}

func count(t *testing.T, s *Store, ctx context.Context, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestUserCRUD(t *testing.T) {
	s, ctx := openTest(t)

	alice := mustUser(t, s, ctx, "alice", identity.RoleAdmin)
	if alice.ID == 0 || alice.CreatedAt.IsZero() {
		t.Fatalf("CreateUser() = %+v, want an ID and CreatedAt", alice)
	}
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)

	got, err := s.GetUserByUsername(ctx, "alice")
	if err != nil {
		t.Fatalf("GetUserByUsername() error = %v", err)
	}
	if got != alice {
		t.Errorf("GetUserByUsername() = %+v, want %+v", got, alice)
	}
	got, err = s.GetUserByID(ctx, bob.ID)
	if err != nil {
		t.Fatalf("GetUserByID() error = %v", err)
	}
	if got != bob {
		t.Errorf("GetUserByID() = %+v, want %+v", got, bob)
	}
	if _, err := s.GetUserByUsername(ctx, "carol"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetUserByUsername(missing) error = %v, want not_found", err)
	}
	if _, err := s.GetUserByID(ctx, 999); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetUserByID(missing) error = %v, want not_found", err)
	}

	mustUser(t, s, ctx, "aaron", identity.RoleAdmin)
	users, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers() error = %v", err)
	}
	var names []string
	for _, u := range users {
		names = append(names, u.Username)
		if u.PasswordHash != "" {
			t.Errorf("ListUsers() returned the password hash of %s", u.Username)
		}
	}
	if want := []string{"aaron", "alice", "bob"}; !slices.Equal(names, want) {
		t.Errorf("ListUsers() = %v, want %v", names, want)
	}

	if n, err := s.CountAdmins(ctx); err != nil || n != 2 {
		t.Errorf("CountAdmins() = %d, %v; want 2", n, err)
	}
	if err := s.DeleteUser(ctx, alice.ID); err != nil {
		t.Fatalf("DeleteUser() error = %v", err)
	}
	if n, err := s.CountAdmins(ctx); err != nil || n != 1 {
		t.Errorf("CountAdmins() after delete = %d, %v; want 1", n, err)
	}
	if _, err := s.GetUserByID(ctx, alice.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetUserByID(deleted) error = %v, want not_found", err)
	}
	if err := s.DeleteUser(ctx, alice.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("DeleteUser(deleted) error = %v, want not_found", err)
	}
}

func TestUsersEmpty(t *testing.T) {
	s, ctx := openTest(t)
	users, err := s.ListUsers(ctx)
	if err != nil || users == nil || len(users) != 0 {
		t.Errorf("ListUsers() = %#v, %v; want an empty non-nil slice", users, err)
	}
	groups, err := s.ListGroupsWithMembers(ctx)
	if err != nil || groups == nil || len(groups) != 0 {
		t.Errorf("ListGroupsWithMembers() = %#v, %v; want an empty non-nil slice", groups, err)
	}
	if n, err := s.CountAdmins(ctx); err != nil || n != 0 {
		t.Errorf("CountAdmins() = %d, %v; want 0", n, err)
	}
}

func TestDuplicateNames(t *testing.T) {
	s, ctx := openTest(t)
	mustUser(t, s, ctx, "alice", identity.RoleUser)
	if _, err := s.CreateUser(ctx, "alice", identity.RoleAdmin, "x"); !errors.Is(err, identity.ErrUsernameTaken) {
		t.Errorf("CreateUser(duplicate) error = %v, want username_taken", err)
	}
	mustGroup(t, s, ctx, "Design")
	if _, err := s.CreateGroup(ctx, "Design"); !errors.Is(err, identity.ErrGroupNameTaken) {
		t.Errorf("CreateGroup(duplicate) error = %v, want group_name_taken", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Errorf("users has %d rows, want 1", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM groups`); n != 1 {
		t.Errorf("groups has %d rows, want 1", n)
	}
}

func TestRoleConstraint(t *testing.T) {
	s, ctx := openTest(t)
	_, err := s.CreateUser(ctx, "eve", identity.Role("root"), "x")
	if err == nil {
		t.Fatal("CreateUser(role root) succeeded")
	}
	if errors.Is(err, identity.ErrUsernameTaken) {
		t.Errorf("CreateUser(role root) error = %v, want a check failure", err)
	}
}

func TestGroupsAndMembers(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleAdmin)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	sales := mustGroup(t, s, ctx, "Sales")
	design := mustGroup(t, s, ctx, "Design")
	mustGroup(t, s, ctx, "Empty")

	for _, m := range []struct{ g, u int64 }{{sales.ID, bob.ID}, {sales.ID, alice.ID}, {design.ID, bob.ID}} {
		if err := s.AddMember(ctx, m.g, m.u); err != nil {
			t.Fatalf("AddMember(%d, %d) error = %v", m.g, m.u, err)
		}
	}
	// Adding again is a no-op.
	if err := s.AddMember(ctx, sales.ID, bob.ID); err != nil {
		t.Errorf("AddMember(existing) error = %v", err)
	}
	if err := s.AddMember(ctx, sales.ID, 999); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("AddMember(missing user) error = %v, want not_found", err)
	}
	if err := s.AddMember(ctx, 999, bob.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("AddMember(missing group) error = %v, want not_found", err)
	}

	type row struct {
		name    string
		members []string
	}
	list := func() []row {
		t.Helper()
		groups, err := s.ListGroupsWithMembers(ctx)
		if err != nil {
			t.Fatalf("ListGroupsWithMembers() error = %v", err)
		}
		var out []row
		for _, g := range groups {
			r := row{name: g.Group.Name, members: []string{}}
			for _, m := range g.Members {
				r.members = append(r.members, m.Username)
				if m.PasswordHash != "" {
					t.Errorf("member %s carries a password hash", m.Username)
				}
			}
			out = append(out, r)
		}
		return out
	}
	equal := func(a, b []row) bool {
		return slices.EqualFunc(a, b, func(x, y row) bool {
			return x.name == y.name && slices.Equal(x.members, y.members)
		})
	}

	want := []row{
		{"Design", []string{"bob"}},
		{"Empty", []string{}},
		{"Sales", []string{"alice", "bob"}},
	}
	if got := list(); !equal(got, want) {
		t.Errorf("ListGroupsWithMembers() = %v, want %v", got, want)
	}
	groups, _ := s.ListGroupsWithMembers(ctx)
	if got := groups[2].Members[0]; got.ID != alice.ID || got.Role != identity.RoleAdmin || !got.CreatedAt.Equal(alice.CreatedAt) {
		t.Errorf("member = %+v, want alice", got)
	}

	if err := s.RemoveMember(ctx, sales.ID, bob.ID); err != nil {
		t.Fatalf("RemoveMember() error = %v", err)
	}
	if err := s.RemoveMember(ctx, sales.ID, bob.ID); err != nil {
		t.Errorf("RemoveMember(not a member) error = %v", err)
	}
	want[2].members = []string{"alice"}
	if got := list(); !equal(got, want) {
		t.Errorf("after RemoveMember = %v, want %v", got, want)
	}

	// Deleting a group removes its memberships.
	if err := s.DeleteGroup(ctx, design.ID); err != nil {
		t.Fatalf("DeleteGroup() error = %v", err)
	}
	if err := s.DeleteGroup(ctx, design.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("DeleteGroup(deleted) error = %v, want not_found", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members WHERE group_id = $1`, design.ID); n != 0 {
		t.Errorf("deleted group still has %d memberships", n)
	}
	if got := list(); !equal(got, []row{{"Empty", []string{}}, {"Sales", []string{"alice"}}}) {
		t.Errorf("after DeleteGroup = %v", got)
	}
}

func TestDeleteUserCascades(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleAdmin)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	g := mustGroup(t, s, ctx, "Team")
	now := time.Now()
	for _, u := range []identity.User{alice, bob} {
		if err := s.AddMember(ctx, g.ID, u.ID); err != nil {
			t.Fatal(err)
		}
		for i := range 2 {
			_, digest := identity.NewSessionToken()
			if err := s.CreateSession(ctx, identity.Session{
				TokenHash: digest, UserID: u.ID, CreatedAt: now, ExpiresAt: now.Add(time.Duration(i+1) * time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
		}
	}

	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatalf("DeleteUser() error = %v", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members WHERE user_id = $1`, bob.ID); n != 0 {
		t.Errorf("deleted user still has %d memberships", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = $1`, bob.ID); n != 0 {
		t.Errorf("deleted user still has %d sessions", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = $1`, alice.ID); n != 2 {
		t.Errorf("other user has %d sessions, want 2", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members WHERE user_id = $1`, alice.ID); n != 1 {
		t.Errorf("other user has %d memberships, want 1", n)
	}
}

func TestSessions(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleAdmin)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

	live := identity.Session{TokenHash: identity.HashSessionToken("live"), UserID: alice.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	expired := identity.Session{TokenHash: identity.HashSessionToken("expired"), UserID: alice.ID, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}
	edge := identity.Session{TokenHash: identity.HashSessionToken("edge"), UserID: alice.ID, CreatedAt: now.Add(-time.Hour), ExpiresAt: now}
	other := identity.Session{TokenHash: identity.HashSessionToken("other"), UserID: bob.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	for _, sess := range []identity.Session{live, expired, edge, other} {
		if err := s.CreateSession(ctx, sess); err != nil {
			t.Fatalf("CreateSession() error = %v", err)
		}
	}
	if err := s.CreateSession(ctx, identity.Session{TokenHash: "x", UserID: 999, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("CreateSession(missing user) error = %v, want not_found", err)
	}

	got, err := s.GetSession(ctx, live.TokenHash, now)
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	if got != live {
		t.Errorf("GetSession() = %+v, want %+v", got, live)
	}
	// Expired, expiring exactly now, and unknown sessions are not returned.
	for _, hash := range []string{expired.TokenHash, edge.TokenHash, identity.HashSessionToken("unknown")} {
		if _, err := s.GetSession(ctx, hash, now); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("GetSession(%s) error = %v, want not_found", hash[:8], err)
		}
	}
	if _, err := s.GetSession(ctx, live.TokenHash, live.ExpiresAt); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetSession() at its expiry error = %v, want not_found", err)
	}

	n, err := s.DeleteExpiredSessions(ctx, now)
	if err != nil || n != 2 {
		t.Errorf("DeleteExpiredSessions() = %d, %v; want 2", n, err)
	}
	if c := count(t, s, ctx, `SELECT COUNT(*) FROM sessions`); c != 2 {
		t.Errorf("sessions has %d rows after cleanup, want 2", c)
	}

	if err := s.DeleteSession(ctx, live.TokenHash); err != nil {
		t.Fatalf("DeleteSession() error = %v", err)
	}
	if err := s.DeleteSession(ctx, live.TokenHash); err != nil {
		t.Errorf("DeleteSession(deleted) error = %v", err)
	}
	if _, err := s.GetSession(ctx, live.TokenHash, now); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetSession(deleted) error = %v, want not_found", err)
	}

	second := identity.Session{TokenHash: identity.HashSessionToken("second"), UserID: bob.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := s.CreateSession(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSessionsForUser(ctx, bob.ID); err != nil {
		t.Fatalf("DeleteSessionsForUser() error = %v", err)
	}
	if c := count(t, s, ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = $1`, bob.ID); c != 0 {
		t.Errorf("bob still has %d sessions", c)
	}
	if _, err := s.GetUserByID(ctx, bob.ID); err != nil {
		t.Errorf("DeleteSessionsForUser removed the user: %v", err)
	}
}

// The data and the foreign keys survive a reconnect.
func TestReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	dir := newDatabase(t)
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	u := mustUser(t, s, ctx, "alice", identity.RoleAdmin)
	g := mustGroup(t, s, ctx, "Team")
	if err := s.AddMember(ctx, g.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.GetUserByUsername(ctx, "alice"); err != nil || got.ID != u.ID {
		t.Fatalf("after reopen GetUserByUsername() = %+v, %v", got, err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members`); n != 0 {
		t.Errorf("after reopen, deleting a user left %d memberships", n)
	}
}

// A removed user's or group's id is never reused, so a stale request for the
// old id (an admin's second tab, a retried DELETE) cannot hit a newer row.
func TestIDsAreNotReused(t *testing.T) {
	s, ctx := openTest(t)
	mustUser(t, s, ctx, "alice", identity.RoleAdmin)
	ben := mustUser(t, s, ctx, "ben", identity.RoleUser)
	if err := s.DeleteUser(ctx, ben.ID); err != nil {
		t.Fatal(err)
	}
	if carol := mustUser(t, s, ctx, "carol", identity.RoleUser); carol.ID == ben.ID {
		t.Errorf("carol got the removed ben's id %d", ben.ID)
	}
	if err := s.DeleteUser(ctx, ben.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("DeleteUser(removed id) error = %v, want not_found", err)
	}

	sales := mustGroup(t, s, ctx, "sales")
	if err := s.DeleteGroup(ctx, sales.ID); err != nil {
		t.Fatal(err)
	}
	if design := mustGroup(t, s, ctx, "design"); design.ID == sales.ID {
		t.Errorf("design got the removed sales' id %d", sales.ID)
	}
}

func TestInTx(t *testing.T) {
	s, ctx := openTest(t)
	boom := errors.New("boom")
	err := s.InTx(ctx, func(r auth.Repository) error {
		if _, err := r.CreateUser(ctx, "rolled", identity.RoleUser, "h"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("InTx() err = %v, want boom", err)
	}
	if _, err := s.GetUserByUsername(ctx, "rolled"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("a rolled-back user exists: err = %v", err)
	}

	err = s.InTx(ctx, func(r auth.Repository) error {
		if _, err := r.CreateUser(ctx, "kept", identity.RoleUser, "h"); err != nil {
			return err
		}
		// A nested InTx joins the same transaction.
		return r.InTx(ctx, func(r auth.Repository) error {
			_, err := r.CreateGroup(ctx, "g")
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUserByUsername(ctx, "kept"); err != nil {
		t.Fatalf("committed user missing: %v", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM groups`); n != 1 {
		t.Fatalf("groups = %d, want 1", n)
	}
}
