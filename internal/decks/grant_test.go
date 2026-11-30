package decks_test

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
)

func TestGrantRoundTrip(t *testing.T) {
	f := setup(t)
	g, err := decks.LoadGrants(f.ctx, f.store, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	v := g.Issue("deck1", 7)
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
	if other := g.Issue("deck1", 7); other == v {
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
	v := first.Issue("deck1", 1)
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
	v := g.Issue("deck1", 7)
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
		e := g.Exchange(mustParse(t, g, g.Issue("deck"+string(rune('a'+i)), 1)))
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
	again := g.Exchange(mustParse(t, g, g.Issue(entries[3].DeckID, 1)))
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
	other := g.Exchange(mustParse(t, g, g.Issue("decka", 2)))
	if got := decks.AddEntry(entries, other); len(got) != 1 || got[0].UserID != 2 {
		t.Errorf("after another user's entry: %+v, want only it", got)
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
