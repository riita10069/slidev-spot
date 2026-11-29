package auth_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
)

const ssoIssuer = "https://idp.example"

func (f *fixture) signInSSO(t *testing.T, subject, username string, groups ...string) auth.SignedIn {
	t.Helper()
	s, err := f.svc.SignInExternal(f.ctx, auth.ExternalIdentity{Issuer: ssoIssuer, Subject: subject, Username: username, Groups: groups})
	if err != nil {
		t.Fatalf("SignInExternal(%q) error = %v", subject, err)
	}
	return s
}

// groupsOf lists "source:name" of the groups the user is in, ordered by
// the listing.
func (f *fixture) groupsOf(t *testing.T, userID int64) []string {
	t.Helper()
	groups, err := f.svc.ListGroups(f.ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, g := range groups {
		for _, m := range g.Members {
			if m.ID == userID {
				out = append(out, string(g.Group.Source)+":"+g.Group.Name)
			}
		}
	}
	return out
}

func (f *fixture) group(t *testing.T, source identity.GroupSource, name string) identity.Group {
	t.Helper()
	groups, err := f.svc.ListGroups(f.ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g.Group.Source == source && g.Group.Name == name {
			return g.Group
		}
	}
	t.Fatalf("no %s group %q", source, name)
	return identity.Group{}
}

func TestSSOUserIsASeparateAccount(t *testing.T) {
	f := setup(t)
	local := f.user(t, "admin", "local-password", identity.RoleAdmin)

	s := f.signInSSO(t, "sub-1", " admin ")
	if s.Token == "" || s.User.ID == local.ID || s.User.Username != "admin" || !s.User.IsSSO() ||
		s.User.Subject != "sub-1" || s.User.Role != identity.RoleUser || s.User.PasswordHash != "" {
		t.Fatalf("SignInExternal() = %+v, want a separate SSO user", s.User)
	}
	if want := f.clock.now().Add(auth.SessionTTL); !s.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", s.ExpiresAt, want)
	}
	u, err := f.svc.Authenticate(f.ctx, s.Token)
	if err != nil || u.ID != s.User.ID || !u.IsSSO() || u.IsAdmin() {
		t.Fatalf("Authenticate(SSO token) = %+v, %v", u, err)
	}

	// The password sign-in reaches only the local admin.
	p := f.signIn(t, "admin", "local-password")
	if p.User.ID != local.ID || p.User.IsSSO() || !p.User.IsAdmin() {
		t.Errorf("SignIn(admin) = %+v, want the local admin", p.User)
	}
	// An SSO user has no password: an empty one never signs in.
	if _, err := f.svc.SignIn(f.ctx, "admin", ""); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("SignIn(admin, empty) err = %v, want ErrInvalidCredentials", err)
	}

	// Signing in again keeps the account, renames it, and gives a new token.
	again := f.signInSSO(t, "sub-1", "Admin@Example.com")
	if again.User.ID != s.User.ID || again.User.Username != "Admin@Example.com" || again.Token == s.Token {
		t.Errorf("second SignInExternal() = %+v, want the same account renamed", again)
	}
	users, err := f.svc.ListUsers(f.ctx, f.admin)
	if err != nil || len(users) != 3 {
		t.Fatalf("ListUsers() = %+v, %v; want root, admin and the SSO user", users, err)
	}
}

// An SSO user named like a missing local user cannot be signed in to with
// a password, even with the username taken from the IdP.
func TestPasswordSignInNeverMatchesSSOUser(t *testing.T) {
	f := setup(t)
	f.signInSSO(t, "sub-1", "carol")
	for _, pw := range []string{"", "carol-password"} {
		if _, err := f.svc.SignIn(f.ctx, "carol", pw); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Errorf("SignIn(carol, %q) err = %v, want ErrInvalidCredentials", pw, err)
		}
	}
	// The local username stays free for a local account.
	f.user(t, "carol", "carol-password", "")
	if s := f.signIn(t, "carol", "carol-password"); s.User.IsSSO() {
		t.Errorf("SignIn(carol) = %+v, want the local carol", s.User)
	}
}

func TestSSORoleIsAlwaysUser(t *testing.T) {
	f := setup(t)
	s := f.signInSSO(t, "sub-1", "root", "admin", "admins")
	if s.User.Role != identity.RoleUser || s.User.IsAdmin() {
		t.Errorf("SignInExternal() role = %q, want user", s.User.Role)
	}
	if n, err := f.store.CountAdmins(f.ctx); err != nil || n != 1 {
		t.Errorf("CountAdmins() = %d, %v; want only the local root", n, err)
	}
	// Admin-only operations stay forbidden for the SSO user.
	if _, err := f.svc.ListUsers(f.ctx, s.User); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("ListUsers by SSO user err = %v, want ErrForbidden", err)
	}
}

func TestSSOGroupsFollowTheIdP(t *testing.T) {
	f := setup(t)
	s := f.signInSSO(t, "sub-1", "alice@example.com", "eng", " eng ", "sales", "", "bad\nname", "eng")
	if got, want := f.groupsOf(t, s.User.ID), []string{"idp:eng", "idp:sales"}; !slices.Equal(got, want) {
		t.Fatalf("groups after first sign-in = %v, want %v", got, want)
	}
	// A local group membership given by an admin is kept across sign-ins.
	team, err := f.svc.CreateGroup(f.ctx, f.admin, "team")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AddMember(f.ctx, f.admin, team.ID, s.User.ID); err != nil {
		t.Fatal(err)
	}

	f.signInSSO(t, "sub-1", "alice@example.com", "eng", "ops")
	if got, want := f.groupsOf(t, s.User.ID), []string{"idp:eng", "idp:ops", "local:team"}; !slices.Equal(got, want) {
		t.Errorf("groups after second sign-in = %v, want %v", got, want)
	}
	f.signInSSO(t, "sub-1", "alice@example.com")
	if got, want := f.groupsOf(t, s.User.ID), []string{"local:team"}; !slices.Equal(got, want) {
		t.Errorf("groups after an empty list = %v, want %v", got, want)
	}
}

func TestIdPGroupsAreReadOnly(t *testing.T) {
	f := setup(t)
	bob := f.user(t, "bob", "bob-password", "")
	// A local and an IdP group with the same name coexist.
	local, err := f.svc.CreateGroup(f.ctx, f.admin, "eng")
	if err != nil {
		t.Fatal(err)
	}
	s := f.signInSSO(t, "sub-1", "alice@example.com", "eng")
	idp := f.group(t, identity.GroupIdP, "eng")
	if idp.ID == local.ID || local.Source != identity.GroupLocal {
		t.Fatalf("local %+v and idp %+v groups", local, idp)
	}

	if err := f.svc.AddMember(f.ctx, f.admin, idp.ID, bob.ID); !errors.Is(err, identity.ErrIdPGroup) {
		t.Errorf("AddMember(idp) err = %v, want idp_group", err)
	}
	if err := f.svc.RemoveMember(f.ctx, f.admin, idp.ID, s.User.ID); !errors.Is(err, identity.ErrIdPGroup) {
		t.Errorf("RemoveMember(idp) err = %v, want idp_group", err)
	}
	if err := f.svc.DeleteGroup(f.ctx, f.admin, idp.ID); !errors.Is(err, identity.ErrIdPGroup) {
		t.Errorf("DeleteGroup(idp) err = %v, want idp_group", err)
	}
	if got, want := f.groupsOf(t, s.User.ID), []string{"idp:eng"}; !slices.Equal(got, want) {
		t.Errorf("groups after refused edits = %v, want %v", got, want)
	}
	if got := f.groupsOf(t, bob.ID); len(got) != 0 {
		t.Errorf("bob's groups = %v, want none", got)
	}

	// The local group of the same name is still editable.
	if err := f.svc.AddMember(f.ctx, f.admin, local.ID, bob.ID); err != nil {
		t.Errorf("AddMember(local) err = %v", err)
	}
	if err := f.svc.AddMember(f.ctx, f.admin, local.ID, s.User.ID); err != nil {
		t.Errorf("AddMember(local, SSO user) err = %v", err)
	}
	if err := f.svc.RemoveMember(f.ctx, f.admin, local.ID, bob.ID); err != nil {
		t.Errorf("RemoveMember(local) err = %v", err)
	}
	if err := f.svc.DeleteGroup(f.ctx, f.admin, local.ID); err != nil {
		t.Errorf("DeleteGroup(local) err = %v", err)
	}
	// Missing groups: add and delete say not_found, remove succeeds.
	if err := f.svc.AddMember(f.ctx, f.admin, 999, bob.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("AddMember(missing) err = %v, want not_found", err)
	}
	if err := f.svc.DeleteGroup(f.ctx, f.admin, 999); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("DeleteGroup(missing) err = %v, want not_found", err)
	}
	if err := f.svc.RemoveMember(f.ctx, f.admin, 999, bob.ID); err != nil {
		t.Errorf("RemoveMember(missing) err = %v, want nil", err)
	}
}

func TestSignInExternalRejectsBadIdentities(t *testing.T) {
	f := setup(t)
	for name, id := range map[string]auth.ExternalIdentity{
		"no issuer":      {Subject: "s", Username: "a"},
		"no subject":     {Issuer: ssoIssuer, Username: "a"},
		"empty username": {Issuer: ssoIssuer, Subject: "s", Username: "  "},
		"control char":   {Issuer: ssoIssuer, Subject: "s", Username: "a\x00b"},
	} {
		if _, err := f.svc.SignInExternal(f.ctx, id); err == nil {
			t.Errorf("%s: SignInExternal() succeeded", name)
		}
	}
	if _, err := f.svc.SignInExternal(f.ctx, auth.ExternalIdentity{Issuer: ssoIssuer, Subject: "s", Username: ""}); !errors.Is(err, identity.ErrInvalidUsername) {
		t.Errorf("empty username err = %v, want invalid_username", err)
	}
	if users, _ := f.store.ListUsers(f.ctx); len(users) != 1 {
		t.Errorf("a refused identity created a user: %+v", users)
	}
}
