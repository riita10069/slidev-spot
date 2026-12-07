package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

// The cascades of DeleteDeck need foreign keys on whichever pooled
// connection runs the delete (FR-004): the DSN turns them on for every
// connection, not only the first one.
func TestDeleteDeckOnPooledConnections(t *testing.T) {
	s, ctx := openTest(t)
	alice := mustUser(t, s, ctx, "alice", identity.RoleUser)
	g := mustGroup(t, s, ctx, "team")
	t0 := time.UnixMilli(1_780_000_000_000).UTC()

	const pinned = 4
	ids := make([]string, pinned+1)
	for i := range ids {
		id := fmt.Sprintf("%016x", i+1)
		ids[i] = id
		if _, err := s.UpsertDeck(ctx, decks.Deck{ID: id, OwnerID: alice.ID, Name: id, Title: "T", ContentID: "c1",
			CreatedAt: t0, UpdatedAt: t0}, "body"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddVersion(ctx, id, decks.Version{ContentID: "c2", Title: "T", PublishedBy: alice.ID,
			PublishedAt: t0.Add(time.Hour)}, "body"); err != nil {
			t.Fatal(err)
		}
		if err := s.SetVisibility(ctx, id, decks.VisibilityGroups, []int64{g.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateShareLink(ctx, decks.ShareLink{DeckID: id, Version: 1, CreatedAt: t0,
			ExpiresAt: t0.Add(time.Hour)}, "h-"+id); err != nil {
			t.Fatal(err)
		}
		for _, v := range []int64{1, 2} {
			if _, err := s.AddView(ctx, decks.View{DeckID: id, Version: v, ViewedAt: t0, UserID: alice.ID}); err != nil {
				t.Fatal(err)
			}
		}
	}

	for table, n := range deckRows(t, s, ctx, ids[0]) {
		if n == 0 {
			t.Fatalf("no rows of deck %s in %s before the delete", ids[0], table)
		}
	}

	// Hold connections so the pool has to open more of them, and check
	// each one has foreign keys on.
	foreignKeys := func(c *sql.Conn) {
		t.Helper()
		var on int
		if err := c.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&on); err != nil {
			t.Fatal(err)
		}
		if on != 1 {
			t.Errorf("PRAGMA foreign_keys = %d on a pooled connection, want 1", on)
		}
	}
	var held []*sql.Conn
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()
	for i := range pinned {
		c, err := s.conn.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		foreignKeys(c)
		// While i connections are held, the delete runs on another one.
		deleteAndCount(t, s, ctx, ids[i])
	}
	if n := s.conn.Stats().OpenConnections; n <= pinned {
		t.Errorf("%d open connections, want more than the %d held", n, pinned)
	}
	for _, c := range held {
		c.Close()
	}
	held = nil

	// Concurrent deletes on the grown pool.
	errs := make(chan error, 2)
	for _, id := range []string{ids[pinned], "0123456789abcdef"} {
		go func() { errs <- s.DeleteDeck(context.WithoutCancel(ctx), id) }()
	}
	var notFound int
	for range 2 {
		if err := <-errs; errors.Is(err, decks.ErrNotFound) {
			notFound++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if notFound != 1 {
		t.Errorf("%d ErrNotFound from the concurrent deletes, want 1 (the missing deck)", notFound)
	}
	checkGone(t, s, ctx, ids[pinned])
}

func deleteAndCount(t *testing.T, s *Store, ctx context.Context, id string) {
	t.Helper()
	if err := s.DeleteDeck(ctx, id); err != nil {
		t.Fatalf("DeleteDeck(%s) = %v", id, err)
	}
	checkGone(t, s, ctx, id)
}

// checkGone checks the deck has no rows left in any table that refers to it.
func checkGone(t *testing.T, s *Store, ctx context.Context, id string) {
	t.Helper()
	for table, n := range deckRows(t, s, ctx, id) {
		if n != 0 {
			t.Errorf("%d rows of deck %s left in %s", n, id, table)
		}
	}
}

// deckRows counts the deck's rows by table, in every table that refers to it.
func deckRows(t *testing.T, s *Store, ctx context.Context, id string) map[string]int {
	t.Helper()
	rows := map[string]int{}
	for _, table := range []string{"decks", "deck_versions", "share_links", "deck_views", "deck_groups", "deck_search"} {
		col := "deck_id"
		if table == "decks" {
			col = "id"
		}
		rows[table] = count(t, s, ctx, `SELECT count(*) FROM `+table+` WHERE `+col+` = ?`, id)
	}
	return rows
}
