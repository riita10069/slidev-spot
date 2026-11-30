package auth_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

func TestTokenLifecycle(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice", "alice-password", identity.RoleUser)
	bob := f.user(t, "bob", "bob-password", identity.RoleUser)

	tok, raw, err := f.svc.CreateToken(f.ctx, alice, "  laptop cli ")
	if err != nil {
		t.Fatalf("CreateToken() error = %v", err)
	}
	if tok.ID == 0 || tok.UserID != alice.ID || tok.Name != "laptop cli" || !tok.CreatedAt.Equal(f.clock.now()) {
		t.Errorf("CreateToken() = %+v", tok)
	}
	if !strings.HasPrefix(raw, "ssp_") || len(raw) != 47 {
		t.Errorf("raw token %q", raw)
	}
	if _, _, err := f.svc.CreateToken(f.ctx, alice, "\t"); !errors.Is(err, identity.ErrInvalidTokenName) {
		t.Errorf("CreateToken(blank) error = %v", err)
	}

	u, err := f.svc.AuthenticateToken(f.ctx, raw)
	if err != nil || u.ID != alice.ID || u.Username != "alice" || u.PasswordHash != "" {
		t.Fatalf("AuthenticateToken() = %+v, %v", u, err)
	}
	// A token is not a session, and a session token is not an API token.
	if _, err := f.svc.Authenticate(f.ctx, raw); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("Authenticate(api token) error = %v", err)
	}
	s := f.signIn(t, "alice", "alice-password")
	last := "A"
	if raw[len(raw)-1] == 'A' {
		last = "E"
	}
	for _, bad := range []string{"", s.Token, raw[4:], raw[:len(raw)-1] + last, "SSP_" + raw[4:], raw + " "} {
		if _, err := f.svc.AuthenticateToken(f.ctx, bad); err != auth.ErrInvalidToken {
			t.Errorf("AuthenticateToken(%q) error = %v, want exactly ErrInvalidToken", bad, err)
		}
	}

	// Only the digest is stored.
	stored := countRows(t, f, `SELECT COUNT(*) FROM api_tokens WHERE token_hash = ?`, identity.HashAPIToken(raw))
	if stored != 1 {
		t.Errorf("%d rows hold the digest, want 1", stored)
	}
	if n := countRows(t, f, `SELECT COUNT(*) FROM api_tokens WHERE token_hash = ? OR name = ? OR instr(token_hash, ?) > 0`, raw, raw, raw[4:]); n != 0 {
		t.Errorf("%d rows hold the raw token", n)
	}

	f.clock.advance(1)
	second, _, err := f.svc.CreateToken(f.ctx, alice, "laptop cli")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateToken(f.ctx, bob, "bob"); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.ListTokens(f.ctx, alice)
	if err != nil || len(list) != 2 || list[0].ID != second.ID || list[1].ID != tok.ID {
		t.Fatalf("ListTokens() = %+v, %v; want newest first, alice's only", list, err)
	}

	// Bob cannot revoke Alice's token.
	if err := f.svc.RevokeToken(f.ctx, bob, tok.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("RevokeToken(other's) error = %v", err)
	}
	if err := f.svc.RevokeToken(f.ctx, alice, tok.ID); err != nil {
		t.Fatalf("RevokeToken() error = %v", err)
	}
	if _, err := f.svc.AuthenticateToken(f.ctx, raw); err != auth.ErrInvalidToken {
		t.Errorf("revoked token: error = %v", err)
	}
	if err := f.svc.RevokeToken(f.ctx, alice, tok.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("second RevokeToken() error = %v", err)
	}
}

func TestTokenOfDeletedUser(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice", "alice-password", identity.RoleUser)
	_, raw, err := f.svc.CreateToken(f.ctx, alice, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteUser(f.ctx, f.admin, alice.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AuthenticateToken(f.ctx, raw); err != auth.ErrInvalidToken {
		t.Errorf("deleted user's token: error = %v", err)
	}
	if n := countRows(t, f, `SELECT COUNT(*) FROM api_tokens`); n != 0 {
		t.Errorf("%d tokens left after the user was deleted", n)
	}
	// A deleted actor cannot make a token.
	if _, _, err := f.svc.CreateToken(f.ctx, alice, "cli"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("CreateToken(deleted actor) error = %v", err)
	}
}

func TestCreateTokenForUsername(t *testing.T) {
	f := setup(t)
	aiko := f.user(t, "aiko", "aiko-password", identity.RoleUser)
	ssoAiko := f.signInSSO(t, "u-aiko", "aiko").User
	mail := f.signInSSO(t, "u-mail", "Aiko@Example.com").User
	f.signInSSO(t, "u-t1", "twin")
	f.signInSSO(t, "u-t2", "twin")

	for _, c := range []struct {
		username, source string
		want             int64
		err              error
	}{
		{"root", "", f.admin.ID, nil},
		{"  ROOT ", "local", f.admin.ID, nil},
		{"root", "sso", 0, auth.ErrNoSuchAccount},
		{"aiko", "", 0, auth.ErrAmbiguousAccount},
		{"aiko", "local", aiko.ID, nil},
		{"AIKO", "local", aiko.ID, nil},
		{"aiko", "sso", ssoAiko.ID, nil},
		{"AIKO", "sso", 0, auth.ErrNoSuchAccount},
		{" Aiko@Example.com\t", "", mail.ID, nil},
		{"aiko@example.com", "", 0, auth.ErrNoSuchAccount},
		{"Aiko@Example.com", "local", 0, auth.ErrNoSuchAccount},
		{"twin", "sso", 0, auth.ErrAmbiguousAccount},
		{"twin", "", 0, auth.ErrAmbiguousAccount},
		{"nobody", "", 0, auth.ErrNoSuchAccount},
		{"", "", 0, auth.ErrNoSuchAccount},
		{"   ", "sso", 0, auth.ErrNoSuchAccount},
	} {
		tok, raw, err := f.svc.CreateTokenForUsername(f.ctx, c.username, c.source, "formica-playbook")
		if c.err != nil {
			if !errors.Is(err, c.err) || raw != "" {
				t.Errorf("(%q, %q): %q, %v; want %v", c.username, c.source, raw, err, c.err)
			}
			continue
		}
		if err != nil || tok.UserID != c.want || tok.Name != "formica-playbook" {
			t.Errorf("(%q, %q) = %+v, %v; want user %d", c.username, c.source, tok, err, c.want)
			continue
		}
		if u, err := f.svc.AuthenticateToken(f.ctx, raw); err != nil || u.ID != c.want {
			t.Errorf("(%q, %q): token signs in as %+v, %v", c.username, c.source, u, err)
		}
	}

	// The same name again and again is fine.
	if n := countRows(t, f, `SELECT COUNT(*) FROM api_tokens WHERE name = 'formica-playbook'`); n != 6 {
		t.Errorf("%d formica-playbook tokens, want 6", n)
	}
	if _, _, err := f.svc.CreateTokenForUsername(f.ctx, "root", "", ""); !errors.Is(err, identity.ErrInvalidTokenName) {
		t.Errorf("blank name: error = %v", err)
	}
	if _, _, err := f.svc.CreateTokenForUsername(f.ctx, "root", "ldap", "cli"); err == nil {
		t.Error("an unknown source was accepted")
	}
}

// countRows runs a COUNT query on the store's database file.
func countRows(t *testing.T, f *fixture, query string, args ...any) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRowContext(f.ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}
