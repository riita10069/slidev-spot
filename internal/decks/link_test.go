package decks_test

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

// opens reports whether the raw token opens the deck, and whether the
// link's viewer (as the decks origin gets it) may still see it; both must
// agree.
func (f *fixture) opens(t *testing.T, token string, l decks.ShareLink, deckID string) bool {
	t.Helper()
	d, _, got, err := f.svc.OpenShared(f.ctx, token)
	open := err == nil
	if open && (d.ID != deckID || got.ID != l.ID) {
		t.Fatalf("OpenShared = deck %s link %d, want deck %s link %d", d.ID, got.ID, deckID, l.ID)
	}
	if !open && !errors.Is(err, decks.ErrNotFound) {
		t.Fatalf("OpenShared error = %v, want ErrNotFound", err)
	}
	v, err := f.svc.ViewerForLink(f.ctx, l.ID)
	viewer := err == nil
	if viewer && (v.LinkDeckID != deckID || v.UserID != 0 || len(v.GroupIDs) != 0) {
		t.Fatalf("ViewerForLink = %+v, want only deck %s", v, deckID)
	}
	if !viewer && !errors.Is(err, decks.ErrNotFound) {
		t.Fatalf("ViewerForLink error = %v, want ErrNotFound", err)
	}
	if open != viewer {
		t.Fatalf("OpenShared opens = %v but ViewerForLink = %v", open, viewer)
	}
	return open
}

func (f *fixture) link(t *testing.T, u identity.User, deckID string, ttl time.Duration) (decks.ShareLink, string) {
	t.Helper()
	l, token, err := f.svc.CreateLink(f.ctx, u, deckID, ttl, decks.LinkPin{})
	if err != nil {
		t.Fatalf("CreateLink(%s, %v) = %v", deckID, ttl, err)
	}
	return l, token
}

func TestCreateLink(t *testing.T) {
	f := setup(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	d, _ := f.publish(t, alice, "talk", "# Talk")

	l, token := f.link(t, alice, d.ID, decks.DefaultLinkTTL)
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 || len(token) != 43 {
		t.Errorf("token %q: %d bytes, %v", token, len(raw), err)
	}
	if l.ID == 0 || l.DeckID != d.ID || !l.CreatedAt.Equal(f.now) || !l.ExpiresAt.Equal(f.now.Add(7*24*time.Hour)) {
		t.Errorf("link = %+v", l)
	}
	if _, token2 := f.link(t, alice, d.ID, decks.DefaultLinkTTL); token2 == token {
		t.Error("two links have the same token")
	}

	// The bounds are inclusive; outside them is invalid_expiry.
	for _, ttl := range []time.Duration{decks.MinLinkTTL, decks.MaxLinkTTL} {
		if _, _, err := f.svc.CreateLink(f.ctx, alice, d.ID, ttl, decks.LinkPin{}); err != nil {
			t.Errorf("CreateLink(ttl %v) = %v", ttl, err)
		}
	}
	for _, ttl := range []time.Duration{0, -time.Hour, decks.MinLinkTTL - time.Millisecond, decks.MaxLinkTTL + time.Millisecond} {
		if _, _, err := f.svc.CreateLink(f.ctx, alice, d.ID, ttl, decks.LinkPin{}); !errors.Is(err, decks.ErrInvalidExpiry) {
			t.Errorf("CreateLink(ttl %v) = %v, want ErrInvalidExpiry", ttl, err)
		}
	}
	if decks.ErrInvalidExpiry.Code() != "invalid_expiry" {
		t.Errorf("code = %q", decks.ErrInvalidExpiry.Code())
	}

	// Only the owner: anyone else, and a missing deck, is not found, before
	// the lifetime is even looked at.
	for _, tt := range []struct {
		name  string
		actor identity.User
		id    string
	}{{"other user", bob, d.ID}, {"signed out", identity.User{}, d.ID}, {"missing deck", alice, "nope"}} {
		for _, ttl := range []time.Duration{decks.DefaultLinkTTL, 0} {
			if _, _, err := f.svc.CreateLink(f.ctx, tt.actor, tt.id, ttl, decks.LinkPin{}); !errors.Is(err, decks.ErrNotFound) {
				t.Errorf("%s: CreateLink(ttl %v) = %v, want ErrNotFound", tt.name, ttl, err)
			}
		}
		if _, err := f.svc.ListLinks(f.ctx, tt.actor, tt.id); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("%s: ListLinks = %v", tt.name, err)
		}
		if err := f.svc.RevokeLink(f.ctx, tt.actor, tt.id, l.ID); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("%s: RevokeLink = %v", tt.name, err)
		}
	}
	if !f.opens(t, token, l, d.ID) {
		t.Error("the link no longer opens after others' attempts")
	}
}

// Only the SHA-256 of the token is stored: the raw token is in no row and
// nowhere in the database files.
func TestLinkTokenStoredOnlyAsHash(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	d, _ := f.publish(t, alice, "talk", "# Talk")
	_, token := f.link(t, alice, d.ID, decks.DefaultLinkTTL)

	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var id, deckID, hash string
	var created, expires int64
	if err := db.QueryRowContext(f.ctx, `SELECT id, deck_id, token_hash, created_at, expires_at FROM share_links`).
		Scan(&id, &deckID, &hash, &created, &expires); err != nil {
		t.Fatal(err)
	}
	if hash != identity.HashSessionToken(token) || hash != decks.HashLinkToken(token) {
		t.Errorf("token_hash = %q, want the SHA-256 hex of the token", hash)
	}
	for _, v := range []string{id, deckID, hash} {
		if bytes.Contains([]byte(v), []byte(token)) {
			t.Errorf("the row holds the raw token: %q", v)
		}
	}
	db.Close()
	f.store.Close()
	files, err := filepath.Glob(filepath.Join(f.dir, sqlite.FileName+"*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("database files %v, %v", files, err)
	}
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(token)) {
			t.Errorf("%s holds the raw token", filepath.Base(name))
		}
	}
}

func TestListAndRevokeLinks(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	d, _ := f.publish(t, alice, "talk", "# Talk")
	other, _ := f.publish(t, alice, "other", "# Other")

	first, firstToken := f.link(t, alice, d.ID, decks.MinLinkTTL)
	f.now = f.now.Add(time.Minute)
	second, secondToken := f.link(t, alice, d.ID, decks.DefaultLinkTTL)
	elsewhere, _ := f.link(t, alice, other.ID, decks.DefaultLinkTTL)

	list, err := f.svc.ListLinks(f.ctx, alice, d.ID)
	if err != nil || len(list) != 2 || list[0] != second || list[1] != first {
		t.Fatalf("ListLinks = %+v, %v; want newest first", list, err)
	}

	// A link of another deck is not found under this one, and stays.
	if err := f.svc.RevokeLink(f.ctx, alice, d.ID, elsewhere.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("RevokeLink of another deck's link = %v", err)
	}
	if err := f.svc.RevokeLink(f.ctx, alice, d.ID, 9999); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("RevokeLink of an unknown link = %v", err)
	}
	if _, err := f.svc.ViewerForLink(f.ctx, elsewhere.ID); err != nil {
		t.Errorf("the other deck's link went: %v", err)
	}

	// Revoked: refused at once, by token and by ID.
	if err := f.svc.RevokeLink(f.ctx, alice, d.ID, second.ID); err != nil {
		t.Fatalf("RevokeLink = %v", err)
	}
	if f.opens(t, secondToken, second, d.ID) {
		t.Error("a revoked link still opens")
	}
	if err := f.svc.RevokeLink(f.ctx, alice, d.ID, second.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("second RevokeLink = %v", err)
	}
	if !f.opens(t, firstToken, first, d.ID) {
		t.Error("revoking one link closed another")
	}

	// Expired: refused the moment the clock reaches the expiry, and gone
	// from the list.
	f.now = first.ExpiresAt.Add(-time.Millisecond)
	if !f.opens(t, firstToken, first, d.ID) {
		t.Error("a link closed before its expiry")
	}
	f.now = first.ExpiresAt
	if f.opens(t, firstToken, first, d.ID) {
		t.Error("an expired link still opens")
	}
	if list, err := f.svc.ListLinks(f.ctx, alice, d.ID); err != nil || len(list) != 0 {
		t.Errorf("ListLinks after expiry = %+v, %v", list, err)
	}

	if n, err := f.svc.DeleteExpiredLinks(f.ctx); err != nil || n != 1 {
		t.Errorf("DeleteExpiredLinks = %d, %v; want 1", n, err)
	}
	if list, err := f.svc.ListLinks(f.ctx, alice, other.ID); err != nil || len(list) != 1 || list[0] != elsewhere {
		t.Errorf("live links of the other deck = %+v, %v", list, err)
	}
}

func TestOpenShared(t *testing.T) {
	f := setup(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	d, _ := f.publish(t, alice, "talk", "# Talk words")
	other, _ := f.publish(t, alice, "other", "# Other words")
	l, token := f.link(t, alice, d.ID, decks.DefaultLinkTTL)

	// A private deck opens to the link holder, and only that deck.
	got, _, gotLink, err := f.svc.OpenShared(f.ctx, token)
	if err != nil || got.ID != d.ID || got.Title != "Talk words" || gotLink != l {
		t.Fatalf("OpenShared = %+v, %+v, %v", got, gotLink, err)
	}
	v, err := f.svc.ViewerForLink(f.ctx, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(f.ctx, v, other.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("the link's viewer gets another deck: %v", err)
	}
	// A link never adds to lists or searches.
	if list, err := f.svc.List(f.ctx, v); err != nil || len(list) != 0 {
		t.Errorf("List for the link's viewer = %+v, %v", list, err)
	}
	if hits, err := f.svc.Search(f.ctx, v, "words", ""); err != nil || len(hits) != 0 {
		t.Errorf("Search for the link's viewer = %+v, %v", hits, err)
	}
	if list, err := f.svc.List(f.ctx, f.viewer(t, bob)); err != nil || len(list) != 0 {
		t.Errorf("a link to alice's deck shows it to bob: %+v, %v", list, err)
	}

	for _, bad := range []string{"", "nope", token[:42], token + "x", identity.HashSessionToken(token)} {
		if _, _, _, err := f.svc.OpenShared(f.ctx, bad); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("OpenShared(%q) = %v", bad, err)
		}
	}
	if _, err := f.svc.ViewerForLink(f.ctx, 9999); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("ViewerForLink(unknown) = %v", err)
	}

	// The deck going takes the link with it.
	if err := f.store.DeleteUser(f.ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	if f.opens(t, token, l, d.ID) {
		t.Error("a link opens after its deck went")
	}
}

// A link shows the version it is pinned to, by default the latest when it
// was made, even after newer ones; a link made to follow the latest shows
// the newest. The grant of a pinned link opens no other version.
func TestLinkVersions(t *testing.T) {
	f := setup(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	d, _ := f.publish(t, alice, "talk", "---\ntags: [old]\n---\n# First")
	create := func(pin decks.LinkPin) (decks.ShareLink, string) {
		t.Helper()
		l, token, err := f.svc.CreateLink(f.ctx, alice, d.ID, decks.DefaultLinkTTL, pin)
		if err != nil {
			t.Fatalf("CreateLink(%+v) = %v", pin, err)
		}
		return l, token
	}
	pinned, pinnedToken := create(decks.LinkPin{})
	latest, latestToken := create(decks.LinkPin{Latest: true})
	one, oneToken := create(decks.LinkPin{Version: 1})
	if pinned.Version != 1 || latest.Version != 0 || one.Version != 1 {
		t.Fatalf("versions: default %d, latest %d, v1 %d; want 1, 0, 1", pinned.Version, latest.Version, one.Version)
	}
	for _, n := range []int64{2, -1, 1 << 40} {
		if _, _, err := f.svc.CreateLink(f.ctx, alice, d.ID, decks.DefaultLinkTTL, decks.LinkPin{Version: n}); !errors.Is(err, decks.ErrInvalidVersion) {
			t.Errorf("CreateLink(v%d) = %v, want ErrInvalidVersion", n, err)
		}
	}
	// Someone else learns nothing about the versions.
	for _, n := range []int64{1, 2, -1} {
		if _, _, err := f.svc.CreateLink(f.ctx, bob, d.ID, decks.DefaultLinkTTL, decks.LinkPin{Version: n}); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("bob: CreateLink(v%d) = %v, want ErrNotFound", n, err)
		}
	}

	v2, _ := f.publish(t, alice, "talk", "---\ntags: [new]\n---\n# Second")
	if v2.Version != 2 {
		t.Fatalf("republished = v%d", v2.Version)
	}
	two, twoToken := create(decks.LinkPin{Version: 2})
	afterwards, afterwardsToken := create(decks.LinkPin{})
	if two.Version != 2 || afterwards.Version != 2 {
		t.Fatalf("versions: v2 %d, default after v2 %d", two.Version, afterwards.Version)
	}
	for _, tt := range []struct {
		name    string
		token   string
		link    decks.ShareLink
		version int
		title   string
		tag     string
	}{
		{"default before v2", pinnedToken, pinned, 1, "First", "old"},
		{"v1", oneToken, one, 1, "First", "old"},
		{"latest", latestToken, latest, 2, "Second", "new"},
		{"v2", twoToken, two, 2, "Second", "new"},
		{"default after v2", afterwardsToken, afterwards, 2, "Second", "new"},
	} {
		got, v, l, err := f.svc.OpenShared(f.ctx, tt.token)
		if err != nil || got.ID != d.ID || l != tt.link || v.Number != tt.version || v.Title != tt.title || len(v.Tags) != 1 || v.Tags[0] != tt.tag {
			t.Errorf("%s: OpenShared = %+v, %+v, %+v, %v; want version %d %q", tt.name, got, v, l, err, tt.version, tt.title)
		}
		for n := int64(1); n <= 3; n++ {
			g := decks.Grant{DeckID: d.ID, Version: n, OwnerID: alice.ID, LinkID: tt.link.ID}
			_, fv, err := f.svc.ForGrant(f.ctx, g)
			// A pinned link opens only its version; a latest one any
			// version the deck has (its holder was given the one that
			// was the latest then).
			open := n <= 2 && (tt.link.Version == 0 || tt.link.Version == n)
			if open && (err != nil || int64(fv.Number) != n) {
				t.Errorf("%s: ForGrant(v%d) = %+v, %v; want version %d", tt.name, n, fv, err, n)
			}
			if !open && !errors.Is(err, decks.ErrNotFound) {
				t.Errorf("%s: ForGrant(v%d) = %+v, %v; want ErrNotFound", tt.name, n, fv, err)
			}
		}
	}
	list, err := f.svc.ListLinks(f.ctx, alice, d.ID)
	if err != nil || len(list) != 5 {
		t.Fatalf("ListLinks = %+v, %v", list, err)
	}
	versions := map[int64]int64{}
	for _, l := range list {
		versions[l.ID] = l.Version
	}
	if versions[pinned.ID] != 1 || versions[latest.ID] != 0 || versions[two.ID] != 2 {
		t.Errorf("listed versions = %v", versions)
	}
}
