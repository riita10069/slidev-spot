package auth_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

// clock is a settable time source for the Service.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type fixture struct {
	ctx   context.Context
	store *sqlite.Store
	svc   *auth.Service
	clock *clock
	admin identity.User
	dir   string
}

const adminPassword = "admin-password-1"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// setup opens a fresh store and bootstraps the admin "root".
func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := sqlite.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	c := &clock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	svc, err := auth.New(store, identity.MinCost, c.now)
	if err != nil {
		t.Fatal(err)
	}
	admin, created, err := svc.Bootstrap(ctx, env(map[string]string{"ADMIN_USERNAME": "Root", "ADMIN_PASSWORD": adminPassword}))
	if err != nil || !created {
		t.Fatalf("Bootstrap() = %+v, %v, %v", admin, created, err)
	}
	return &fixture{ctx: ctx, store: store, svc: svc, clock: c, admin: admin, dir: dir}
}

func (f *fixture) user(t *testing.T, name, password string, role identity.Role) identity.User {
	t.Helper()
	u, err := f.svc.CreateUser(f.ctx, f.admin, name, password, role)
	if err != nil {
		t.Fatalf("CreateUser(%q) error = %v", name, err)
	}
	return u
}

func (f *fixture) signIn(t *testing.T, name, password string) auth.SignedIn {
	t.Helper()
	s, err := f.svc.SignIn(f.ctx, name, password)
	if err != nil {
		t.Fatalf("SignIn(%q) error = %v", name, err)
	}
	return s
}

func TestSignInAndAuthenticate(t *testing.T) {
	f := setup(t)
	f.user(t, "alice", "alice-password", "")

	s := f.signIn(t, "  ALICE ", "alice-password")
	if s.Token == "" || s.User.Username != "alice" || s.User.Role != identity.RoleUser || s.User.PasswordHash != "" {
		t.Fatalf("SignIn() = %+v", s)
	}
	if want := f.clock.now().Add(14 * 24 * time.Hour); !s.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", s.ExpiresAt, want)
	}
	u, err := f.svc.Authenticate(f.ctx, s.Token)
	if err != nil || u.ID != s.User.ID || u.PasswordHash != "" {
		t.Fatalf("Authenticate() = %+v, %v", u, err)
	}

	// The store keeps only the digest of the token.
	sess, err := f.store.GetSession(f.ctx, identity.HashSessionToken(s.Token), f.clock.now())
	if err != nil || sess.UserID != u.ID {
		t.Fatalf("session by digest = %+v, %v", sess, err)
	}
	if _, err := f.store.GetSession(f.ctx, s.Token, f.clock.now()); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("session stored under the raw token: err = %v", err)
	}

	// Every sign-in gets a new token, so a token planted before sign-in is
	// never the one that ends up signed in.
	s2 := f.signIn(t, "alice", "alice-password")
	if s2.Token == s.Token {
		t.Fatal("two sign-ins returned the same token")
	}

	for _, tok := range []string{"", "not-a-token", identity.HashSessionToken(s.Token)} {
		if _, err := f.svc.Authenticate(f.ctx, tok); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("Authenticate(%q) err = %v, want ErrUnauthenticated", tok, err)
		}
	}
}

func TestSessionExpires(t *testing.T) {
	f := setup(t)
	s := f.signIn(t, "root", adminPassword)
	f.clock.advance(14*24*time.Hour - time.Second)
	if _, err := f.svc.Authenticate(f.ctx, s.Token); err != nil {
		t.Fatalf("Authenticate() before expiry err = %v", err)
	}
	f.clock.advance(time.Second)
	if _, err := f.svc.Authenticate(f.ctx, s.Token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("Authenticate() at expiry err = %v, want ErrUnauthenticated", err)
	}
	n, err := f.svc.DeleteExpiredSessions(f.ctx)
	if err != nil || n != 1 {
		t.Fatalf("DeleteExpiredSessions() = %d, %v; want 1", n, err)
	}
}

func TestSignInFailuresAreGeneric(t *testing.T) {
	f := setup(t)
	f.user(t, "alice", "alice-password", "")
	cases := map[string][2]string{
		"wrong password":    {"alice", "wrong-password"},
		"unknown user":      {"nobody", "alice-password"},
		"invalid username":  {"no body!", "alice-password"},
		"empty password":    {"alice", ""},
		"overlong password": {"alice", "alice-password" + strings.Repeat("x", 80)},
	}
	for name, c := range cases {
		_, err := f.svc.SignIn(f.ctx, c[0], c[1])
		if err != auth.ErrInvalidCredentials {
			t.Errorf("%s: err = %v, want exactly ErrInvalidCredentials", name, err)
		}
	}
}

func TestThrottle(t *testing.T) {
	f := setup(t)
	f.user(t, "alice", "alice-password", "")

	for _, name := range []string{"alice", "nobody"} {
		t.Run(name, func(t *testing.T) {
			for i := range 5 {
				if _, err := f.svc.SignIn(f.ctx, name, "wrong-password"); err != auth.ErrInvalidCredentials {
					t.Fatalf("failure %d: err = %v, want ErrInvalidCredentials", i+1, err)
				}
			}
			// Locked for 30s: even the right password is refused unchecked.
			if _, err := f.svc.SignIn(f.ctx, strings.ToUpper(name), "alice-password"); err != auth.ErrTooManyAttempts {
				t.Fatalf("while locked: err = %v, want ErrTooManyAttempts", err)
			}
			f.clock.advance(29 * time.Second)
			if _, err := f.svc.SignIn(f.ctx, name, "alice-password"); err != auth.ErrTooManyAttempts {
				t.Fatalf("after 29s: err = %v, want ErrTooManyAttempts", err)
			}
			f.clock.advance(time.Second)
			// Unlocked; one more failure locks it for 60s.
			if _, err := f.svc.SignIn(f.ctx, name, "wrong-password"); err != auth.ErrInvalidCredentials {
				t.Fatalf("after 30s: err = %v, want ErrInvalidCredentials", err)
			}
			f.clock.advance(59 * time.Second)
			if _, err := f.svc.SignIn(f.ctx, name, "wrong-password"); err != auth.ErrTooManyAttempts {
				t.Fatalf("59s into the doubled lock: err = %v, want ErrTooManyAttempts", err)
			}
			f.clock.advance(time.Second)
		})
	}

	// A locked username does not lock another one.
	f.user(t, "bob", "bob-password", "")
	f.signIn(t, "bob", "bob-password")

	// Success resets the count: four failures after it do not lock.
	f.signIn(t, "alice", "alice-password")
	for range 4 {
		f.svc.SignIn(f.ctx, "alice", "wrong-password")
	}
	f.signIn(t, "alice", "alice-password")
}

func TestThrottleCapsAtFifteenMinutes(t *testing.T) {
	f := setup(t)
	for range 5 {
		f.svc.SignIn(f.ctx, "nobody", "wrong-password")
	}
	// Fail at each unlock: the lock doubles from 30s and stops at 15min.
	lock := 30 * time.Second
	for range 8 {
		f.clock.advance(lock)
		if _, err := f.svc.SignIn(f.ctx, "nobody", "wrong-password"); err != auth.ErrInvalidCredentials {
			t.Fatalf("after %v: err = %v, want ErrInvalidCredentials", lock, err)
		}
		lock = min(2*lock, 15*time.Minute)
	}
	f.clock.advance(15*time.Minute - time.Second)
	if _, err := f.svc.SignIn(f.ctx, "nobody", "wrong-password"); err != auth.ErrTooManyAttempts {
		t.Fatalf("before 15min: err = %v, want ErrTooManyAttempts", err)
	}
	f.clock.advance(time.Second)
	if _, err := f.svc.SignIn(f.ctx, "nobody", "wrong-password"); err != auth.ErrInvalidCredentials {
		t.Fatalf("at 15min: err = %v, want ErrInvalidCredentials", err)
	}
}

func TestSignOut(t *testing.T) {
	f := setup(t)
	s := f.signIn(t, "root", adminPassword)
	other := f.signIn(t, "root", adminPassword)
	if err := f.svc.SignOut(f.ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(f.ctx, s.Token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("after sign-out err = %v, want ErrUnauthenticated", err)
	}
	if _, err := f.svc.Authenticate(f.ctx, other.Token); err != nil {
		t.Fatalf("another session ended too: %v", err)
	}
	if err := f.svc.SignOut(f.ctx, s.Token); err != nil {
		t.Fatalf("second sign-out err = %v", err)
	}
}

func TestDeleteUserEndsSessions(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice", "alice-password", "")
	s1 := f.signIn(t, "alice", "alice-password")
	s2 := f.signIn(t, "alice", "alice-password")
	if err := f.svc.DeleteUser(f.ctx, f.admin, alice.ID); err != nil {
		t.Fatal(err)
	}
	for _, s := range []auth.SignedIn{s1, s2} {
		if _, err := f.svc.Authenticate(f.ctx, s.Token); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Fatalf("deleted user's session err = %v, want ErrUnauthenticated", err)
		}
	}
	if err := f.svc.DeleteUser(f.ctx, f.admin, alice.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("delete twice err = %v, want not_found", err)
	}
}

func TestLastAdmin(t *testing.T) {
	f := setup(t)
	if err := f.svc.DeleteUser(f.ctx, f.admin, f.admin.ID); !errors.Is(err, identity.ErrLastAdmin) {
		t.Fatalf("delete last admin err = %v, want last_admin", err)
	}
	if _, err := f.svc.Authenticate(f.ctx, f.signIn(t, "root", adminPassword).Token); err != nil {
		t.Fatalf("last admin was touched: %v", err)
	}
	second := f.user(t, "second", "second-password", identity.RoleAdmin)
	if err := f.svc.DeleteUser(f.ctx, f.admin, f.admin.ID); err != nil {
		t.Fatalf("delete one of two admins err = %v", err)
	}
	if err := f.svc.DeleteUser(f.ctx, second, second.ID); !errors.Is(err, identity.ErrLastAdmin) {
		t.Fatalf("delete the remaining admin err = %v, want last_admin", err)
	}
}

func TestLastAdminUnderConcurrentDeletes(t *testing.T) {
	f := setup(t)
	second := f.user(t, "second", "second-password", identity.RoleAdmin)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, id := range []int64{f.admin.ID, second.ID} {
		wg.Go(func() { errs[i] = f.svc.DeleteUser(f.ctx, f.admin, id) })
	}
	wg.Wait()
	if n, err := f.store.CountAdmins(f.ctx); err != nil || n != 1 {
		t.Fatalf("admins left = %d, %v (delete errors %v); want 1", n, err, errs)
	}
	// One delete went through; the other saw the result and was refused by
	// the rule, not by a lock timeout.
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), identity.ErrLastAdmin) {
		t.Fatalf("delete errors = %v, want one nil and one last_admin", errs)
	}
}

func TestAdminOperations(t *testing.T) {
	f := setup(t)
	bob := f.user(t, "Bob", "bob-password", "")
	if bob.Username != "bob" || bob.Role != identity.RoleUser || bob.PasswordHash != "" {
		t.Fatalf("CreateUser() = %+v", bob)
	}
	if _, err := f.svc.CreateUser(f.ctx, f.admin, "bob", "bob-password", ""); !errors.Is(err, identity.ErrUsernameTaken) {
		t.Errorf("duplicate user err = %v", err)
	}
	if _, err := f.svc.CreateUser(f.ctx, f.admin, "carol", "short", ""); !errors.Is(err, identity.ErrInvalidPassword) {
		t.Errorf("short password err = %v", err)
	}
	if _, err := f.svc.CreateUser(f.ctx, f.admin, "carol", "carol-password", "owner"); !errors.Is(err, identity.ErrInvalidRole) {
		t.Errorf("bad role err = %v", err)
	}
	if _, err := f.svc.CreateUser(f.ctx, f.admin, "c a", "carol-password", ""); !errors.Is(err, identity.ErrInvalidUsername) {
		t.Errorf("bad username err = %v", err)
	}

	g, err := f.svc.CreateGroup(f.ctx, f.admin, " Design ")
	if err != nil || g.Name != "Design" {
		t.Fatalf("CreateGroup() = %+v, %v", g, err)
	}
	if _, err := f.svc.CreateGroup(f.ctx, f.admin, "\n"); !errors.Is(err, identity.ErrInvalidGroupName) {
		t.Errorf("bad group name err = %v", err)
	}
	if err := f.svc.AddMember(f.ctx, f.admin, g.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	groups, err := f.svc.ListGroups(f.ctx, f.admin)
	if err != nil || len(groups) != 1 || len(groups[0].Members) != 1 || groups[0].Members[0].ID != bob.ID {
		t.Fatalf("ListGroups() = %+v, %v", groups, err)
	}
	if err := f.svc.RemoveMember(f.ctx, f.admin, g.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteGroup(f.ctx, f.admin, g.ID); err != nil {
		t.Fatal(err)
	}
	users, err := f.svc.ListUsers(f.ctx, f.admin)
	if err != nil || len(users) != 2 {
		t.Fatalf("ListUsers() = %+v, %v", users, err)
	}
	for _, u := range users {
		if u.PasswordHash != "" {
			t.Errorf("ListUsers() exposes the hash of %s", u.Username)
		}
	}
}

func TestNonAdminIsForbidden(t *testing.T) {
	f := setup(t)
	bob := f.user(t, "bob", "bob-password", "")
	g, err := f.svc.CreateGroup(f.ctx, f.admin, "Design")
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []identity.User{bob, {}} {
		ops := map[string]func() error{
			"CreateUser": func() error {
				_, err := f.svc.CreateUser(f.ctx, actor, "eve", "eve-password", identity.RoleAdmin)
				return err
			},
			"DeleteUser": func() error { return f.svc.DeleteUser(f.ctx, actor, f.admin.ID) },
			"ListUsers": func() error {
				_, err := f.svc.ListUsers(f.ctx, actor)
				return err
			},
			"CreateGroup": func() error {
				_, err := f.svc.CreateGroup(f.ctx, actor, "Other")
				return err
			},
			"DeleteGroup": func() error { return f.svc.DeleteGroup(f.ctx, actor, g.ID) },
			"ListGroups": func() error {
				_, err := f.svc.ListGroups(f.ctx, actor)
				return err
			},
			"AddMember":    func() error { return f.svc.AddMember(f.ctx, actor, g.ID, bob.ID) },
			"RemoveMember": func() error { return f.svc.RemoveMember(f.ctx, actor, g.ID, bob.ID) },
		}
		for name, op := range ops {
			if err := op(); !errors.Is(err, auth.ErrForbidden) {
				t.Errorf("%s by %q: err = %v, want ErrForbidden", name, actor.Username, err)
			}
		}
	}
	// Nothing changed.
	users, _ := f.store.ListUsers(f.ctx)
	groups, _ := f.store.ListGroupsWithMembers(f.ctx)
	if len(users) != 2 || len(groups) != 1 || len(groups[0].Members) != 0 {
		t.Fatalf("a forbidden operation changed data: users %+v, groups %+v", users, groups)
	}
}

func TestBootstrap(t *testing.T) {
	f := setup(t)
	if f.admin.Username != "root" || f.admin.Role != identity.RoleAdmin || f.admin.PasswordHash != "" {
		t.Fatalf("bootstrapped admin = %+v", f.admin)
	}
	f.signIn(t, "root", adminPassword)

	// Idempotent: changed, empty or invalid values do not touch the admin.
	for _, e := range []map[string]string{
		{"ADMIN_USERNAME": "root", "ADMIN_PASSWORD": "another-password"},
		{"ADMIN_USERNAME": "other", "ADMIN_PASSWORD": "another-password"},
		{},
		{"ADMIN_USERNAME": "bad name", "ADMIN_PASSWORD": "x"},
	} {
		u, created, err := f.svc.Bootstrap(f.ctx, env(e))
		if err != nil || created || u.ID != 0 {
			t.Fatalf("Bootstrap(%v) = %+v, %v, %v; want nothing done", e, u, created, err)
		}
	}
	users, _ := f.store.ListUsers(f.ctx)
	if len(users) != 1 {
		t.Fatalf("users = %+v, want only root", users)
	}
	f.signIn(t, "root", adminPassword)
	if _, err := f.svc.SignIn(f.ctx, "root", "another-password"); err != auth.ErrInvalidCredentials {
		t.Fatalf("the new ADMIN_PASSWORD signed in: %v", err)
	}
}

func TestBootstrapErrors(t *testing.T) {
	const secret = "s3cret-password!"
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"ADMIN_USERNAME": "admin"}, "ADMIN_PASSWORD is not set; it is required to create the first admin"},
		{map[string]string{"ADMIN_PASSWORD": secret}, "ADMIN_USERNAME is not set; it is required to create the first admin"},
		{map[string]string{}, "ADMIN_USERNAME and ADMIN_PASSWORD are not set; they are required to create the first admin"},
		{map[string]string{"ADMIN_USERNAME": "bad name", "ADMIN_PASSWORD": secret}, "ADMIN_USERNAME is not a valid username"},
		{map[string]string{"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "short"}, "ADMIN_PASSWORD is not a valid password"},
	}
	for _, c := range cases {
		ctx := context.Background()
		dir := t.TempDir()
		store, err := sqlite.Open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		svc, err := auth.New(store, identity.MinCost, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		_, created, err := svc.Bootstrap(ctx, env(c.env))
		if err == nil || created || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("Bootstrap(%v) = %v, %v; want %q", c.env, created, err, c.want)
		} else if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "short") {
			t.Errorf("Bootstrap error %q contains the password", err)
		}
		if n, _ := store.CountAdmins(ctx); n != 0 {
			t.Errorf("Bootstrap(%v) left %d admins", c.env, n)
		}
		store.Close()
	}
}

// deletingRepo deletes the user right after looking them up, as if an admin
// deleted them during the sign-in.
type deletingRepo struct{ auth.Repository }

func (r deletingRepo) GetUserByUsername(ctx context.Context, name string) (identity.User, error) {
	u, err := r.Repository.GetUserByUsername(ctx, name)
	if err == nil {
		err = r.Repository.DeleteUser(ctx, u.ID)
	}
	return u, err
}

func TestSignInUserDeletedMeanwhile(t *testing.T) {
	f := setup(t)
	f.user(t, "alice", "alice-password", "")
	svc, err := auth.New(deletingRepo{f.store}, identity.MinCost, f.clock.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SignIn(f.ctx, "alice", "alice-password"); err != auth.ErrInvalidCredentials {
		t.Fatalf("err = %v, want exactly ErrInvalidCredentials", err)
	}
}
