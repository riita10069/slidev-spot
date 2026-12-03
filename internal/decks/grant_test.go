package decks_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
)

func TestGrantRoundTrip(t *testing.T) {
	f := setup(t)
	g, err := decks.LoadGrants(f.ctx, f.store, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	v := g.Issue(decks.Grant{DeckID: "deck1", Version: 1, OwnerID: 7, UserID: 7})
	if strings.Count(v, ".") != 1 {
		t.Fatalf("grant %q is not payload.mac", v)
	}
	got, ok := g.Parse(v)
	if !ok || got.DeckID != "deck1" || got.UserID != 7 || len(got.Nonce) != 16 ||
		got.Expires != f.now.Add(decks.GrantTTL).UnixMilli() {
		t.Fatalf("Parse = %+v, %v", got, ok)
	}
	if !g.Live(got) {
		t.Error("a fresh grant is not live")
	}
	f.now = f.now.Add(decks.GrantTTL)
	if g.Live(got) {
		t.Error("a grant is still live after GrantTTL")
	}
	// Parse checks only the signature.
	if _, ok := g.Parse(v); !ok {
		t.Error("an expired grant no longer parses")
	}
	if other := g.Issue(decks.Grant{DeckID: "deck1", Version: 1, OwnerID: 7, UserID: 7}); other == v {
		t.Error("two grants are the same")
	}
}

func TestGrantKeySurvivesRestart(t *testing.T) {
	f := setup(t)
	now := func() time.Time { return f.now }
	first, err := decks.LoadGrants(f.ctx, f.store, now)
	if err != nil {
		t.Fatal(err)
	}
	v := first.Issue(decks.Grant{DeckID: "deck1", Version: 1, OwnerID: 1, UserID: 1})
	cookie := first.Cookie([]decks.Grant{first.Exchange(mustParse(t, first, v))})
	second, err := decks.LoadGrants(f.ctx, f.store, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := second.Parse(v); !ok {
		t.Error("a grant from before the restart does not parse")
	}
	if len(second.ParseCookie(cookie)) != 1 {
		t.Error("a cookie from before the restart does not parse")
	}
	other := decks.NewGrants(bytes.Repeat([]byte{1}, 32), now)
	if _, ok := other.Parse(v); ok {
		t.Error("a grant parses under another key")
	}
	if len(other.ParseCookie(cookie)) != 0 {
		t.Error("a cookie parses under another key")
	}
}

func mustParse(t *testing.T, g *decks.Grants, v string) decks.Grant {
	t.Helper()
	got, ok := g.Parse(v)
	if !ok {
		t.Fatalf("Parse(%q) failed", v)
	}
	return got
}

func TestGrantRefusesTampering(t *testing.T) {
	now := time.UnixMilli(1_780_000_000_000)
	g := decks.NewGrants(bytes.Repeat([]byte{7}, 32), func() time.Time { return now })
	v := g.Issue(decks.Grant{DeckID: "deck1", Version: 1, OwnerID: 7, UserID: 7})
	payload, mac, _ := strings.Cut(v, ".")
	body, _ := base64.RawURLEncoding.DecodeString(payload)
	forged := base64.RawURLEncoding.EncodeToString(bytes.Replace(body, []byte(`"u":7`), []byte(`"u":8`), 1))
	cookie := g.Cookie([]decks.Grant{g.Exchange(mustParse(t, g, v))})
	for name, bad := range map[string]string{
		"empty":          "",
		"no mac":         payload,
		"other payload":  forged + "." + mac,
		"cut mac":        payload + "." + mac[:len(mac)-2],
		"not base64":     payload + ".!!!",
		"a cookie value": cookie,
		"too long":       strings.Repeat("a", 5000) + "." + mac,
	} {
		if _, ok := g.Parse(bad); ok {
			t.Errorf("%s: Parse accepted %q", name, bad)
		}
	}
	// A grant is not a cookie either.
	if len(g.ParseCookie(v)) != 0 {
		t.Error("ParseCookie accepted a grant")
	}
}

func TestCookieEntries(t *testing.T) {
	now := time.UnixMilli(1_780_000_000_000)
	g := decks.NewGrants(bytes.Repeat([]byte{7}, 32), func() time.Time { return now })
	var entries []decks.Grant
	for i := range decks.MaxEntries + 1 {
		e := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deck" + string(rune('a'+i)), Version: 1, OwnerID: 1, UserID: 1})))
		if e.Expires != now.Add(decks.EntryTTL).UnixMilli() {
			t.Fatalf("entry expires %d, want an hour from now", e.Expires)
		}
		entries = decks.AddEntry(entries, e)
		now = now.Add(time.Minute)
	}
	if len(entries) != decks.MaxEntries || entries[0].DeckID != "decki" || entries[len(entries)-1].DeckID != "deckb" {
		t.Fatalf("entries = %+v, want the newest %d, newest first", entries, decks.MaxEntries)
	}
	// A new entry of a deck replaces its older one.
	again := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: entries[3].DeckID, Version: 1, OwnerID: 1, UserID: 1})))
	entries = decks.AddEntry(entries, again)
	if len(entries) != decks.MaxEntries || entries[0].DeckID != again.DeckID || entries[4].DeckID == again.DeckID {
		t.Fatalf("after re-adding: %+v", entries)
	}
	for _, e := range entries[1:] {
		if e.DeckID == again.DeckID {
			t.Errorf("deck %s is in the list twice", again.DeckID)
		}
	}
	// Another user's entry drops all of the first user's.
	other := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "decka", Version: 1, OwnerID: 1, UserID: 2})))
	if got := decks.AddEntry(entries, other); len(got) != 1 || got[0].UserID != 2 {
		t.Errorf("after another user's entry: %+v, want only it", got)
	}
	// So does the same user's entry of a deck of another owner, and a
	// signed-out viewer's or a link holder's.
	for _, e := range []decks.Grant{
		{DeckID: "deckz", Version: 1, OwnerID: 2, UserID: 1},
		{DeckID: "decka", Version: 1, OwnerID: 1},
		{DeckID: "decka", Version: 1, OwnerID: 1, LinkID: 3},
	} {
		e := g.Exchange(mustParse(t, g, g.Issue(e)))
		if got := decks.AddEntry(entries, e); len(got) != 1 || !bytes.Equal(got[0].Nonce, e.Nonce) {
			t.Errorf("after the entry %+v: %+v, want only it", e, got)
		}
	}
	// Each link holder is a viewer of their own, and so is the signed-out
	// one, even for decks of one owner; the same viewer's decks of one
	// owner stay together.
	pub := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckp", Version: 1, OwnerID: 1})))
	pub2 := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckq", Version: 1, OwnerID: 1})))
	link := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckl", Version: 1, OwnerID: 1, LinkID: 4})))
	link2 := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckm", Version: 1, OwnerID: 1, LinkID: 5})))
	sameLink := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckl", Version: 1, OwnerID: 1, LinkID: 4})))
	pubV2 := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckp", Version: 2, OwnerID: 1})))
	pubV2Again := g.Exchange(mustParse(t, g, g.Issue(decks.Grant{DeckID: "deckp", Version: 2, OwnerID: 1})))
	for _, tt := range []struct {
		name   string
		before decks.Grant
		e      decks.Grant
		want   int
	}{
		{"a link entry replaces a public one", pub, link, 1},
		{"a public entry replaces a link's", link, pub, 1},
		{"a link entry replaces another link's", link, link2, 1},
		{"two public entries of one owner stay together", pub, pub2, 2},
		{"the same link's entry of the same deck replaces it", link, sameLink, 1},
		{"another version of the same deck stays", pub, pubV2, 2},
		{"the same version of the same deck replaces it", pubV2, pubV2Again, 1},
	} {
		if got := decks.AddEntry([]decks.Grant{tt.before}, tt.e); len(got) != tt.want || !bytes.Equal(got[0].Nonce, tt.e.Nonce) {
			t.Errorf("%s: %+v, want %d entries, the new one first", tt.name, got, tt.want)
		}
	}
	// A cookie that holds entries of several viewers or owners anyway
	// gives only those of the newest one's.
	mixed := g.Cookie([]decks.Grant{link, pub, link2, pub2, {DeckID: "decko", Version: 1, OwnerID: 2, LinkID: 4, Expires: link.Expires, Nonce: link.Nonce}})
	if got := g.ParseCookie(mixed); len(got) != 1 || got[0].DeckID != "deckl" {
		t.Errorf("ParseCookie of a mixed cookie = %+v, want only the newest viewer's", got)
	}
	if got := g.ParseCookie(g.Cookie([]decks.Grant{pub2, link, pub})); len(got) != 2 || got[1].DeckID != "deckp" {
		t.Errorf("ParseCookie of public, link, public = %+v, want both public entries", got)
	}

	v := g.Cookie(entries)
	if got := g.ParseCookie(v); len(got) != decks.MaxEntries || !bytes.Equal(got[0].Nonce, again.Nonce) {
		t.Fatalf("ParseCookie = %+v", got)
	}
	// Entries expire an hour after their exchange, one a minute; expired
	// ones are pruned.
	now = now.Add(decks.EntryTTL - 6*time.Minute)
	got := g.ParseCookie(v)
	for _, e := range got {
		if e.Expires <= now.UnixMilli() {
			t.Errorf("ParseCookie kept the expired %+v", e)
		}
	}
	if len(got) == 0 || len(got) == decks.MaxEntries {
		t.Errorf("ParseCookie kept %d entries, want some pruned", len(got))
	}
	now = now.Add(decks.EntryTTL)
	if got := g.ParseCookie(v); len(got) != 0 {
		t.Errorf("ParseCookie kept %d entries after they all expired", len(got))
	}
}

// A grant must name the deck's version and owner and at most one kind of
// viewer; entries made before grants had an owner or a version open
// nothing.
func TestGrantNeedsAnOwner(t *testing.T) {
	now := time.UnixMilli(1_780_000_000_000)
	g := decks.NewGrants(bytes.Repeat([]byte{7}, 32), func() time.Time { return now })
	for name, bad := range map[string]decks.Grant{
		"no owner":           {DeckID: "deck1", Version: 1, UserID: 7},
		"no deck":            {Version: 1, OwnerID: 7, UserID: 7},
		"no version":         {DeckID: "deck1", OwnerID: 7, UserID: 7},
		"a negative version": {DeckID: "deck1", Version: -1, OwnerID: 7, UserID: 7},
		"a user and a link":  {DeckID: "deck1", Version: 1, OwnerID: 7, UserID: 7, LinkID: 1},
		"a negative user":    {DeckID: "deck1", Version: 1, OwnerID: 7, UserID: -1},
	} {
		if got, ok := g.Parse(g.Issue(bad)); ok {
			t.Errorf("%s: Parse = %+v, want refused", name, got)
		}
		e := bad
		e.Nonce, e.Expires = bytes.Repeat([]byte{1}, 16), now.Add(time.Hour).UnixMilli()
		if got := g.ParseCookie(g.Cookie([]decks.Grant{e})); len(got) != 0 {
			t.Errorf("%s: ParseCookie = %+v, want none", name, got)
		}
	}
	for _, ok := range []decks.Grant{
		{DeckID: "deck1", Version: 1, OwnerID: 7, UserID: 8},
		{DeckID: "deck1", Version: 1, OwnerID: 7},
		{DeckID: "deck1", Version: 1, OwnerID: 7, LinkID: 2},
	} {
		if got, parsed := g.Parse(g.Issue(ok)); !parsed || got.DeckID != ok.DeckID || got.OwnerID != ok.OwnerID ||
			got.UserID != ok.UserID || got.LinkID != ok.LinkID || got.Version != ok.Version {
			t.Errorf("Parse(Issue(%+v)) = %+v, %v", ok, got, parsed)
		}
	}
}

func TestForGrant(t *testing.T) {
	f := setup(t)
	alice, bob, carol := f.user(t, "alice"), f.user(t, "bob"), f.user(t, "carol")
	team := f.group(t, "team", alice, bob)
	d, _ := f.publish(t, alice, "plans", "# Plans")
	other, _ := f.publish(t, alice, "other", "# Other")
	set := func(v decks.Visibility, groups ...int64) {
		t.Helper()
		if err := f.svc.SetVisibility(f.ctx, alice, d.ID, v, groups); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := f.link(t, alice, d.ID, decks.MinLinkTTL)
	of := func(u identity.User) decks.Grant {
		return decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, UserID: u.ID}
	}
	signedOut := decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID}
	linked := decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, LinkID: l.ID}
	// Each version's grant gives that version, not the latest.
	v2, _ := f.publish(t, alice, "plans", "# Plans again")
	for n, contentID := range map[int64]string{1: d.ContentID, 2: v2.ContentID} {
		g := decks.Grant{DeckID: d.ID, Version: n, OwnerID: alice.ID, UserID: alice.ID}
		if got, v, err := f.svc.ForGrant(f.ctx, g); err != nil || got.Version != 2 || int64(v.Number) != n || v.ContentID != contentID {
			t.Errorf("ForGrant(v%d) = deck v%d, version %+v, %v; want version %d of content %s", n, got.Version, v, err, n, contentID)
		}
	}
	check := func(when string, g decks.Grant, want bool) {
		t.Helper()
		got, v, err := f.svc.ForGrant(f.ctx, g)
		if want && (err != nil || got.ID != d.ID || v.DeckID != d.ID || int64(v.Number) != g.Version) {
			t.Errorf("%s: ForGrant(%+v) = %s, %v; want the deck", when, g, got.ID, err)
		}
		if !want && !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("%s: ForGrant(%+v) = %s, %v; want ErrNotFound", when, g, got.ID, err)
		}
	}

	set(decks.VisibilityGroups, team.ID)
	check("groups: owner", of(alice), true)
	check("groups: member", of(bob), true)
	check("groups: non-member", of(carol), false)
	check("groups: signed out", signedOut, false)
	check("groups: link holder", linked, true)
	check("a link pinned to v1, for v2", decks.Grant{DeckID: d.ID, Version: 2, OwnerID: alice.ID, LinkID: l.ID}, false)
	check("a link to another deck", decks.Grant{DeckID: other.ID, Version: 1, OwnerID: alice.ID, LinkID: l.ID}, false)
	check("another owner", decks.Grant{DeckID: d.ID, Version: 1, OwnerID: bob.ID, UserID: bob.ID}, false)
	check("no owner", decks.Grant{DeckID: d.ID, Version: 1, UserID: alice.ID}, false)
	check("no version", decks.Grant{DeckID: d.ID, OwnerID: alice.ID, UserID: alice.ID}, false)
	check("a missing version", decks.Grant{DeckID: d.ID, Version: 3, OwnerID: alice.ID, UserID: alice.ID}, false)
	check("a user and a link", decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, UserID: bob.ID, LinkID: l.ID}, false)
	check("a missing user", decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, UserID: 999}, false)
	check("a missing deck", decks.Grant{DeckID: "missing", Version: 1, OwnerID: alice.ID, UserID: alice.ID}, false)

	set(decks.VisibilitySignedIn)
	check("signed_in: non-member", of(carol), true)
	check("signed_in: signed out", signedOut, false)
	set(decks.VisibilityPublic)
	check("public: signed out", signedOut, true)
	set(decks.VisibilityPrivate)
	check("private: owner", of(alice), true)
	for name, g := range map[string]decks.Grant{"member": of(bob), "non-member": of(carol), "signed out": signedOut} {
		check("private: "+name, g, false)
	}
	check("private: link holder", linked, true)

	// A revoked or expired link opens nothing.
	if err := f.svc.RevokeLink(f.ctx, alice, d.ID, l.ID); err != nil {
		t.Fatal(err)
	}
	check("a revoked link", linked, false)
	// Made at version 2, the link is pinned to it.
	l2, _ := f.link(t, alice, d.ID, decks.MinLinkTTL)
	expiring := decks.Grant{DeckID: d.ID, Version: 2, OwnerID: alice.ID, LinkID: l2.ID}
	check("a link pinned to another version", decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, LinkID: l2.ID}, false)
	check("a live link", expiring, true)
	f.now = f.now.Add(decks.MinLinkTTL)
	check("an expired link", expiring, false)

	// A grant asked for from a browser session opens only while that
	// session is live, and only for the session's own user.
	session := func(u identity.User, ttl time.Duration) string {
		t.Helper()
		_, digest := identity.NewSessionToken()
		if err := f.store.CreateSession(f.ctx, identity.Session{TokenHash: digest, UserID: u.ID, CreatedAt: f.now, ExpiresAt: f.now.Add(ttl)}); err != nil {
			t.Fatal(err)
		}
		return digest
	}
	inSession := func(u identity.User, s string) decks.Grant {
		g := of(u)
		g.Session = s
		return g
	}
	alices, bobs, short := session(alice, time.Hour), session(bob, time.Hour), session(alice, time.Minute)
	check("alice's live session", inSession(alice, alices), true)
	check("bob's session in alice's grant", inSession(alice, bobs), false)
	check("a missing session", inSession(alice, strings.Repeat("0", 64)), false)
	check("a session without a user", decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, Session: alices}, false)
	check("a session of a link holder", decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, LinkID: l2.ID, Session: alices}, false)
	check("a short session", inSession(alice, short), true)
	f.now = f.now.Add(time.Minute)
	check("an expired session", inSession(alice, short), false)
	if err := f.store.DeleteSession(f.ctx, alices); err != nil {
		t.Fatal(err)
	}
	check("a signed-out session", inSession(alice, alices), false)
	check("the same user without a session", of(alice), true)
}

// Two sessions of one user are two viewers: an entry of the new one drops
// the other's, so a browser signed in again keeps nothing of before.
func TestAddEntryOtherSession(t *testing.T) {
	old := decks.Grant{DeckID: "a", Version: 1, OwnerID: 1, UserID: 1, Session: "s1"}
	e := decks.Grant{DeckID: "b", Version: 1, OwnerID: 1, UserID: 1, Session: "s2"}
	if got := decks.AddEntry([]decks.Grant{old}, e); len(got) != 1 || got[0].DeckID != "b" {
		t.Errorf("AddEntry(other session) = %+v, want only the new entry", got)
	}
	same := decks.Grant{DeckID: "b", Version: 1, OwnerID: 1, UserID: 1, Session: "s1"}
	if got := decks.AddEntry([]decks.Grant{old}, same); len(got) != 2 {
		t.Errorf("AddEntry(same session) = %+v, want both entries", got)
	}
}
