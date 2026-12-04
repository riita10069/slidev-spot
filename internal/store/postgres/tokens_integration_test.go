//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

func TestAPITokens(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	bob := mustUser(t, s, ctx, "bob", identity.RoleUser)
	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

	var ids []int64
	for i, name := range []string{"cli", "cli", "agent"} {
		tok, err := s.CreateAPIToken(ctx, alice.ID, name, "hash-a"+string(rune('0'+i)), at.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatalf("CreateAPIToken(%q) error = %v", name, err)
		}
		if tok.ID == 0 || tok.UserID != alice.ID || tok.Name != name || !tok.CreatedAt.Equal(at.Add(time.Duration(i)*time.Minute)) {
			t.Fatalf("CreateAPIToken() = %+v", tok)
		}
		ids = append(ids, tok.ID)
	}
	bobTok, err := s.CreateAPIToken(ctx, bob.ID, "cli", "hash-b", at)
	if err != nil {
		t.Fatal(err)
	}

	// Newest first, and only the user's own.
	list, err := s.ListAPITokens(ctx, alice.ID)
	if err != nil || len(list) != 3 || list[0].ID != ids[2] || list[1].ID != ids[1] || list[2].ID != ids[0] {
		t.Fatalf("ListAPITokens(alice) = %+v, %v", list, err)
	}
	// Same created_at: the later id comes first.
	if _, err := s.CreateAPIToken(ctx, alice.ID, "same", "hash-a3", at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListAPITokens(ctx, alice.ID); list[0].Name != "same" {
		t.Errorf("tie order = %+v", list)
	}
	if list, err := s.ListAPITokens(ctx, 999); err != nil || list == nil || len(list) != 0 {
		t.Errorf("ListAPITokens(missing) = %#v, %v; want an empty list", list, err)
	}

	if id, err := s.GetAPITokenUserID(ctx, "hash-b"); err != nil || id != bob.ID {
		t.Errorf("GetAPITokenUserID(hash-b) = %d, %v", id, err)
	}
	if _, err := s.GetAPITokenUserID(ctx, "nope"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetAPITokenUserID(unknown) error = %v", err)
	}
	if _, err := s.CreateAPIToken(ctx, bob.ID, "dup", "hash-b", at); err == nil {
		t.Error("a duplicate token hash was stored")
	}
	if _, err := s.CreateAPIToken(ctx, 999, "cli", "hash-x", at); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("CreateAPIToken(missing user) error = %v, want ErrNotFound", err)
	}

	// Another user's id is not found, and nothing is removed.
	if err := s.DeleteAPIToken(ctx, alice.ID, bobTok.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("DeleteAPIToken(other user's) error = %v", err)
	}
	if err := s.DeleteAPIToken(ctx, alice.ID, ids[0]); err != nil {
		t.Fatalf("DeleteAPIToken() error = %v", err)
	}
	if err := s.DeleteAPIToken(ctx, alice.ID, ids[0]); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("second DeleteAPIToken() error = %v", err)
	}
	if _, err := s.GetAPITokenUserID(ctx, "hash-a0"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("deleted token still found: %v", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM api_tokens WHERE user_id = $1`, bob.ID); n != 1 {
		t.Errorf("bob has %d tokens, want 1", n)
	}

	// Deleting the user removes their tokens.
	if err := s.DeleteUser(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM api_tokens WHERE user_id = $1`, alice.ID); n != 0 {
		t.Errorf("deleted user still has %d tokens", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM api_tokens`); n != 1 {
		t.Errorf("api_tokens has %d rows, want bob's 1", n)
	}
}
