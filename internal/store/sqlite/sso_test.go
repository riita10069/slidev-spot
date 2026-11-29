package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/riita10069/slidev-spot/internal/identity"
)

const issuer = "https://idp.example"

// A v1 database keeps its users, groups, memberships, sessions and retired
// ids through migration 2, and its foreign keys still work afterwards.
func TestMigration2KeepsV1Data(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	v1, err := open(ctx, dir, migrations[:1])
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, role, password_hash, created_at) VALUES
			(1, 'root', 'admin', 'h1', 1000), (2, 'alice', 'user', 'h2', 2000), (3, 'gone', 'user', 'h3', 3000)`,
		`INSERT INTO groups (id, name, created_at) VALUES (1, 'Sales', 1000), (2, 'Design', 2000), (3, 'Gone', 3000)`,
		`DELETE FROM users WHERE id = 3`,
		`DELETE FROM groups WHERE id = 3`,
		`INSERT INTO group_members (group_id, user_id) VALUES (1, 1), (1, 2), (2, 2)`,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES ('t1', 1, 1, 9999999999999), ('t2', 2, 1, 9999999999999)`,
	} {
		if _, err := v1.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	v1.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open() of a v1 database error = %v", err)
	}
	defer s.Close()
	if v := count(t, s, ctx, `SELECT MAX(version) FROM schema_migrations`); v != len(migrations) {
		t.Fatalf("schema version = %d, want %d", v, len(migrations))
	}
	root, err := s.GetUserByUsername(ctx, "root")
	if err != nil || root.ID != 1 || root.Role != identity.RoleAdmin || root.PasswordHash != "h1" || root.IsSSO() || root.CreatedAt.UnixMilli() != 1000 {
		t.Errorf("root after migration = %+v, %v", root, err)
	}
	if alice, err := s.GetUserByUsername(ctx, "alice"); err != nil || alice.ID != 2 {
		t.Errorf("alice after migration = %+v, %v", alice, err)
	}
	g, err := s.GetGroup(ctx, 1)
	if err != nil || g != (identity.Group{ID: 1, Name: "Sales", Source: identity.GroupLocal}) {
		t.Errorf("GetGroup(1) after migration = %+v, %v", g, err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members`); n != 3 {
		t.Errorf("group_members has %d rows, want 3", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM sessions`); n != 2 {
		t.Errorf("sessions has %d rows, want 2", n)
	}
	// The ids of the removed user and group stay retired.
	if u := mustUser(t, s, ctx, "carol", identity.RoleUser); u.ID != 4 {
		t.Errorf("carol got id %d, want 4", u.ID)
	}
	if g := mustGroup(t, s, ctx, "Ops"); g.ID != 4 {
		t.Errorf("Ops got id %d, want 4", g.ID)
	}
	// The foreign keys are on and point at the rebuilt tables.
	if n := count(t, s, ctx, `PRAGMA foreign_keys`); n != 1 {
		t.Errorf("foreign_keys = %d after migration, want 1", n)
	}
	if err := s.DeleteUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members WHERE user_id = 2`) + count(t, s, ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = 2`); n != 0 {
		t.Errorf("deleting alice left %d memberships and sessions", n)
	}
	if err := s.AddMember(ctx, 1, 999); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("AddMember(missing user) error = %v, want not_found", err)
	}
	if err := s.DeleteGroup(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members WHERE group_id = 1`); n != 0 {
		t.Errorf("deleting Sales left %d memberships", n)
	}
}

// A migration that leaves a broken reference is rolled back.
func TestMigrationForeignKeyCheck(t *testing.T) {
	s, ctx := openTest(t)
	bad := append(slices.Clone(migrations), `INSERT INTO group_members (group_id, user_id) VALUES (98, 99)`)
	if err := s.migrate(ctx, bad); err == nil {
		t.Fatal("migrate() with a dangling reference succeeded")
	}
	if v := count(t, s, ctx, `SELECT MAX(version) FROM schema_migrations`); v != len(migrations) {
		t.Errorf("schema version = %d, want %d", v, len(migrations))
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM group_members`); n != 0 {
		t.Errorf("group_members has %d rows, want 0", n)
	}
}

func TestUpsertOIDCUser(t *testing.T) {
	s, ctx := openTest(t)
	local := mustUser(t, s, ctx, "admin", identity.RoleAdmin)

	sso, err := s.UpsertOIDCUser(ctx, issuer, "sub-1", "admin")
	if err != nil {
		t.Fatalf("UpsertOIDCUser() error = %v", err)
	}
	if sso.ID == local.ID || sso.Username != "admin" || sso.Role != identity.RoleUser || sso.PasswordHash != "" ||
		sso.Issuer != issuer || sso.Subject != "sub-1" || !sso.IsSSO() || sso.CreatedAt.IsZero() {
		t.Fatalf("UpsertOIDCUser() = %+v, want a separate SSO user", sso)
	}
	// Only the local user is found by username.
	if got, err := s.GetUserByUsername(ctx, "admin"); err != nil || got != local {
		t.Errorf("GetUserByUsername(admin) = %+v, %v; want the local admin", got, err)
	}
	if got, err := s.GetUserByID(ctx, sso.ID); err != nil || got != sso {
		t.Errorf("GetUserByID(sso) = %+v, %v; want %+v", got, err, sso)
	}
	// A local user still cannot take a local username.
	if _, err := s.CreateUser(ctx, "admin", identity.RoleUser, "x"); !errors.Is(err, identity.ErrUsernameTaken) {
		t.Errorf("CreateUser(admin) error = %v, want username_taken", err)
	}

	// The same subject updates the row, and forces the role back to user.
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET role = 'admin' WHERE id = ?`, sso.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.UpsertOIDCUser(ctx, issuer, "sub-1", "renamed@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != sso.ID || again.Username != "renamed@example.com" || again.Role != identity.RoleUser || !again.CreatedAt.Equal(sso.CreatedAt) {
		t.Errorf("second UpsertOIDCUser() = %+v, want id %d renamed with role user", again, sso.ID)
	}
	// Another subject, or the same subject at another issuer, is another user.
	other, err := s.UpsertOIDCUser(ctx, issuer, "sub-2", "renamed@example.com")
	if err != nil || other.ID == sso.ID {
		t.Errorf("UpsertOIDCUser(sub-2) = %+v, %v; want a new user", other, err)
	}
	elsewhere, err := s.UpsertOIDCUser(ctx, "https://other.example", "sub-1", "x")
	if err != nil || elsewhere.ID == sso.ID || elsewhere.ID == other.ID {
		t.Errorf("UpsertOIDCUser(other issuer) = %+v, %v; want a new user", elsewhere, err)
	}

	users, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sso2 int
	for _, u := range users {
		if u.IsSSO() {
			sso2++
		}
	}
	if len(users) != 4 || sso2 != 3 {
		t.Errorf("ListUsers() = %+v, want 4 users of which 3 are SSO", users)
	}
}

func memberGroups(t *testing.T, s *Store, ctx context.Context, userID int64) []string {
	t.Helper()
	rows, err := s.db.QueryContext(ctx,
		`SELECT g.source || ':' || g.name FROM group_members m JOIN groups g ON g.id = m.group_id
		WHERE m.user_id = ? ORDER BY g.source, g.name`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestReplaceIdPGroups(t *testing.T) {
	s, ctx := openTest(t)
	u, err := s.UpsertOIDCUser(ctx, issuer, "sub-1", "alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	peer, err := s.UpsertOIDCUser(ctx, issuer, "sub-2", "bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// A local group with the same name as an IdP group.
	sales := mustGroup(t, s, ctx, "sales")
	if err := s.AddMember(ctx, sales.ID, u.ID); err != nil {
		t.Fatal(err)
	}

	if err := s.ReplaceIdPGroups(ctx, u.ID, []string{"sales", "eng"}); err != nil {
		t.Fatalf("ReplaceIdPGroups() error = %v", err)
	}
	if err := s.ReplaceIdPGroups(ctx, peer.ID, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	if got, want := memberGroups(t, s, ctx, u.ID), []string{"idp:eng", "idp:sales", "local:sales"}; !slices.Equal(got, want) {
		t.Errorf("groups after first sign-in = %v, want %v", got, want)
	}

	if err := s.ReplaceIdPGroups(ctx, u.ID, []string{"eng", "ops"}); err != nil {
		t.Fatal(err)
	}
	if got, want := memberGroups(t, s, ctx, u.ID), []string{"idp:eng", "idp:ops", "local:sales"}; !slices.Equal(got, want) {
		t.Errorf("groups after second sign-in = %v, want %v", got, want)
	}
	if err := s.ReplaceIdPGroups(ctx, u.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := memberGroups(t, s, ctx, u.ID), []string{"local:sales"}; !slices.Equal(got, want) {
		t.Errorf("groups after an empty list = %v, want %v", got, want)
	}
	// The peer's memberships are untouched, and the IdP groups stay.
	if got, want := memberGroups(t, s, ctx, peer.ID), []string{"idp:eng"}; !slices.Equal(got, want) {
		t.Errorf("peer groups = %v, want %v", got, want)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM groups WHERE source = 'idp'`); n != 3 {
		t.Errorf("idp groups = %d, want 3", n)
	}

	groups, err := s.ListGroupsWithMembers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, g := range groups {
		listed = append(listed, string(g.Group.Source)+":"+g.Group.Name)
		if g.Group.Name == "eng" && (len(g.Members) != 1 || !g.Members[0].IsSSO() || g.Members[0].Subject != "sub-2") {
			t.Errorf("eng members = %+v, want the SSO user bob", g.Members)
		}
	}
	// Same names keep their creation order.
	if want := []string{"idp:eng", "idp:ops", "local:sales", "idp:sales"}; !slices.Equal(listed, want) {
		t.Errorf("ListGroupsWithMembers() = %v, want %v", listed, want)
	}
	if err := s.ReplaceIdPGroups(ctx, 999, []string{"eng"}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("ReplaceIdPGroups(missing user) error = %v, want not_found", err)
	}
}

func TestGetGroup(t *testing.T) {
	s, ctx := openTest(t)
	local := mustGroup(t, s, ctx, "eng")
	if local.Source != identity.GroupLocal {
		t.Errorf("CreateGroup() source = %q, want local", local.Source)
	}
	if got, err := s.GetGroup(ctx, local.ID); err != nil || got != local {
		t.Errorf("GetGroup() = %+v, %v; want %+v", got, err, local)
	}
	if _, err := s.GetGroup(ctx, 999); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetGroup(missing) error = %v, want not_found", err)
	}
	u, err := s.UpsertOIDCUser(ctx, issuer, "sub-1", "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceIdPGroups(ctx, u.ID, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM groups WHERE source = 'idp'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetGroup(ctx, id); err != nil || got != (identity.Group{ID: id, Name: "eng", Source: identity.GroupIdP}) {
		t.Errorf("GetGroup(idp) = %+v, %v", got, err)
	}
	// A second local group of the name is still refused.
	if _, err := s.CreateGroup(ctx, "eng"); !errors.Is(err, identity.ErrGroupNameTaken) {
		t.Errorf("CreateGroup(eng) error = %v, want group_name_taken", err)
	}
}
