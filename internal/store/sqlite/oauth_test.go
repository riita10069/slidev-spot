package sqlite

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
)

var _ oauth.Repository = (*Store)(nil)

func TestOAuthClients(t *testing.T) {
	s, ctx := openTest(t)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	pub := oauth.Client{ID: "pub", Name: "Claude", RedirectURIs: []string{"http://127.0.0.1:1/cb", "com.example.app:/cb"},
		GrantTypes: []string{"authorization_code", "refresh_token"}, AuthMethod: oauth.AuthNone, CreatedAt: now}
	conf := oauth.Client{ID: "conf", Name: "Agent", RedirectURIs: []string{"https://agent.example.com/cb"},
		GrantTypes: []string{"authorization_code"}, AuthMethod: oauth.AuthSecretBasic, CreatedAt: now}
	if err := s.CreateClient(ctx, pub, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateClient(ctx, conf, "secret-hash"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		c      oauth.Client
		secret string
	}{{pub, ""}, {conf, "secret-hash"}} {
		got, secret, err := s.GetClient(ctx, want.c.ID)
		if err != nil || secret != want.secret || got.ID != want.c.ID || got.Name != want.c.Name ||
			!slices.Equal(got.RedirectURIs, want.c.RedirectURIs) || !slices.Equal(got.GrantTypes, want.c.GrantTypes) ||
			got.AuthMethod != want.c.AuthMethod || !got.CreatedAt.Equal(now) {
			t.Errorf("GetClient(%s) = %+v, %q, %v", want.c.ID, got, secret, err)
		}
	}
	if _, _, err := s.GetClient(ctx, "nope"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("GetClient(missing) = %v", err)
	}
	if err := s.CreateClient(ctx, pub, ""); err == nil {
		t.Error("a second client of the same ID was stored")
	}
	// A confidential client needs a secret and a public one has none.
	bad := conf
	bad.ID = "bad"
	if err := s.CreateClient(ctx, bad, ""); err == nil {
		t.Error("a confidential client without a secret was stored")
	}
	bad.AuthMethod = oauth.AuthNone
	if err := s.CreateClient(ctx, bad, "h"); err == nil {
		t.Error("a public client with a secret was stored")
	}
}

// oauthWorld is a user with a consent of a client, a code and an access
// and a refresh token of it.
func oauthWorld(t *testing.T, s *Store, name string, now time.Time) (identity.User, oauth.Client) {
	t.Helper()
	ctx := t.Context()
	u := mustUser(t, s, ctx, name, identity.RoleUser)
	c := oauth.Client{ID: "client-" + name, Name: "Client of " + name, RedirectURIs: []string{"http://localhost/cb"},
		GrantTypes: []string{"authorization_code", "refresh_token"}, AuthMethod: oauth.AuthNone, CreatedAt: now}
	if err := s.CreateClient(ctx, c, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertConsent(ctx, u.ID, c.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateCode(ctx, oauth.Code{ClientID: c.ID, UserID: u.ID, RedirectURI: "http://localhost/cb", CodeChallenge: "ch",
		Scope: "decks", Audience: []string{"https://x/mcp"}, ExpiresAt: now.Add(10 * time.Minute)}, "code-"+name); err != nil {
		t.Fatal(err)
	}
	tok := oauth.Token{ClientID: c.ID, UserID: u.ID, Scope: "decks", Audience: []string{"https://x/mcp", "https://x/api"}, CreatedAt: now}
	access, refresh := tok, tok
	access.Kind, access.ExpiresAt = oauth.KindAccess, now.Add(time.Hour)
	refresh.Kind, refresh.ExpiresAt = oauth.KindRefresh, now.Add(30*24*time.Hour)
	if err := s.CreateTokens(ctx, []oauth.Token{access, refresh}, []string{"access-" + name, "refresh-" + name}); err != nil {
		t.Fatal(err)
	}
	return u, c
}

func TestOAuthCodesAndTokens(t *testing.T) {
	s, ctx := openTest(t)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	u, c := oauthWorld(t, s, "aiko", now)
	_, other := oauthWorld(t, s, "ben", now)

	// A code or a token needs the user's consent of the client.
	if err := s.CreateCode(ctx, oauth.Code{ClientID: other.ID, UserID: u.ID, Audience: []string{}, ExpiresAt: now}, "h"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("CreateCode without a consent = %v", err)
	}
	if err := s.CreateTokens(ctx, []oauth.Token{{Kind: oauth.KindAccess, ClientID: other.ID, UserID: u.ID}}, []string{"h"}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("CreateTokens without a consent = %v", err)
	}
	// All the tokens of one call, or none.
	ok := oauth.Token{Kind: oauth.KindAccess, ClientID: c.ID, UserID: u.ID, ExpiresAt: now.Add(time.Hour)}
	if err := s.CreateTokens(ctx, []oauth.Token{ok, ok}, []string{"fresh", "access-aiko"}); err == nil {
		t.Error("a token with a taken hash was stored")
	}
	if _, err := s.GetToken(ctx, "fresh"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("half of a failed CreateTokens was stored: %v", err)
	}

	code, err := s.TakeCode(ctx, "code-aiko")
	if err != nil || code.ClientID != c.ID || code.UserID != u.ID || code.RedirectURI != "http://localhost/cb" || code.CodeChallenge != "ch" ||
		code.Scope != "decks" || !slices.Equal(code.Audience, []string{"https://x/mcp"}) || !code.ExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Errorf("TakeCode = %+v, %v", code, err)
	}
	if _, err := s.TakeCode(ctx, "code-aiko"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("second TakeCode = %v", err)
	}

	access, err := s.GetToken(ctx, "access-aiko")
	if err != nil || access.Kind != oauth.KindAccess || access.ClientID != c.ID || access.UserID != u.ID || access.Scope != "decks" ||
		!slices.Equal(access.Audience, []string{"https://x/mcp", "https://x/api"}) || !access.ExpiresAt.Equal(now.Add(time.Hour)) || !access.CreatedAt.Equal(now) {
		t.Errorf("GetToken = %+v, %v", access, err)
	}

	// RotateRefreshToken wants a live refresh token of the client, and
	// changes nothing otherwise.
	next := []oauth.Token{{Kind: oauth.KindRefresh, ClientID: c.ID, UserID: u.ID, Scope: "decks", Audience: access.Audience, ExpiresAt: now.Add(time.Hour)}}
	for _, tc := range []struct {
		name, hash, client string
		at                 time.Time
	}{
		{"an access token", "access-aiko", c.ID, now},
		{"another client", "refresh-aiko", other.ID, now},
		{"expired", "refresh-aiko", c.ID, now.Add(30 * 24 * time.Hour)},
		{"unknown", "nope", c.ID, now},
	} {
		if err := s.RotateRefreshToken(ctx, tc.hash, tc.client, tc.at, next, []string{"next"}); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("RotateRefreshToken of %s = %v", tc.name, err)
		}
		if _, err := s.GetToken(ctx, "next"); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("RotateRefreshToken of %s stored the new token: %v", tc.name, err)
		}
	}
	// When the new tokens cannot be stored, the old one stays.
	if err := s.RotateRefreshToken(ctx, "refresh-aiko", c.ID, now, next, []string{"access-aiko"}); err == nil {
		t.Error("a new token with a taken hash was stored")
	}
	if _, err := s.GetToken(ctx, "refresh-aiko"); err != nil {
		t.Errorf("the old refresh token went with a failed rotation: %v", err)
	}
	if err := s.RotateRefreshToken(ctx, "refresh-aiko", c.ID, now.Add(30*24*time.Hour-time.Millisecond), next, []string{"next"}); err != nil {
		t.Fatalf("RotateRefreshToken = %v", err)
	}
	if _, err := s.GetToken(ctx, "refresh-aiko"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the old refresh token is still there: %v", err)
	}
	if got, err := s.GetToken(ctx, "next"); err != nil || got.Kind != oauth.KindRefresh || got.UserID != u.ID {
		t.Errorf("the new refresh token = %+v, %v", got, err)
	}
	if err := s.RotateRefreshToken(ctx, "refresh-aiko", c.ID, now, next, []string{"next2"}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("second RotateRefreshToken = %v", err)
	}
}

// Of concurrent uses of one code or one refresh token, exactly one wins.
func TestOAuthConcurrentUse(t *testing.T) {
	s, ctx := openTest(t)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	u, c := oauthWorld(t, s, "aiko", now)
	const n = 8
	wins := func(use func(i int) error) int {
		t.Helper()
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { errs[i] = use(i) })
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, identity.ErrNotFound):
				t.Errorf("a losing use = %v, want ErrNotFound", err)
			}
		}
		return won
	}
	if won := wins(func(int) error { _, err := s.TakeCode(ctx, "code-aiko"); return err }); won != 1 {
		t.Errorf("%d of %d TakeCode calls got the code", won, n)
	}
	if won := wins(func(i int) error {
		tok := oauth.Token{Kind: oauth.KindRefresh, ClientID: c.ID, UserID: u.ID, Audience: []string{}, ExpiresAt: now.Add(time.Hour)}
		return s.RotateRefreshToken(ctx, "refresh-aiko", c.ID, now, []oauth.Token{tok}, []string{fmt.Sprint("rotated-", i)})
	}); won != 1 {
		t.Errorf("%d of %d RotateRefreshToken calls won", won, n)
	}
	if got := count(t, s, ctx, `SELECT COUNT(*) FROM oauth_tokens WHERE kind = 'refresh'`); got != 1 {
		t.Errorf("%d refresh tokens after the race, want 1", got)
	}
}

func TestOAuthConsents(t *testing.T) {
	s, ctx := openTest(t)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	u, c := oauthWorld(t, s, "aiko", now)
	ben, benClient := oauthWorld(t, s, "ben", now)

	if err := s.UpsertConsent(ctx, u.ID, "nope", now); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("consent of a missing client = %v", err)
	}
	if err := s.UpsertConsent(ctx, 999, c.ID, now); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("consent of a missing user = %v", err)
	}
	// aiko approves ben's client later; it comes first.
	if err := s.UpsertConsent(ctx, u.ID, benClient.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	want := []oauth.Consent{
		{ClientID: benClient.ID, ClientName: benClient.Name, ApprovedAt: now.Add(time.Minute)},
		{ClientID: c.ID, ClientName: c.Name, ApprovedAt: now},
	}
	if got, err := s.ListConsents(ctx, u.ID); err != nil || !slices.Equal(got, want) {
		t.Errorf("ListConsents = %+v, %v; want %+v", got, err, want)
	}
	// Upserting keeps one row and moves approved_at.
	if err := s.UpsertConsent(ctx, u.ID, c.ID, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListConsents(ctx, u.ID); len(got) != 2 || got[0].ClientID != c.ID {
		t.Errorf("after the upsert: %+v", got)
	}

	// Deleting a consent takes its code and tokens, and nothing else.
	if err := s.DeleteConsent(ctx, ben.ID, c.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("DeleteConsent of another user's = %v", err)
	}
	if err := s.DeleteConsent(ctx, u.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConsent(ctx, u.ID, c.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("second DeleteConsent = %v", err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM oauth_codes WHERE user_id = ?`, u.ID); n != 0 {
		t.Errorf("%d codes left of the revoked consent", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM oauth_tokens WHERE user_id = ?`, u.ID); n != 0 {
		t.Errorf("%d tokens left of the revoked consent", n)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM oauth_tokens WHERE user_id = ?`, ben.ID); n != 2 {
		t.Errorf("ben has %d tokens, want 2", n)
	}

	// A user who goes takes the consents, codes and tokens along; the
	// client stays.
	if err := s.DeleteUser(ctx, ben.ID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM oauth_consents WHERE user_id = ?`,
		`SELECT COUNT(*) FROM oauth_codes WHERE user_id = ?`,
		`SELECT COUNT(*) FROM oauth_tokens WHERE user_id = ?`,
	} {
		if n := count(t, s, ctx, q, ben.ID); n != 0 {
			t.Errorf("%s = %d after the user went", q, n)
		}
	}
	if _, _, err := s.GetClient(ctx, benClient.ID); err != nil {
		t.Errorf("the client went with the user: %v", err)
	}
	// So does a client, with its consents and their codes and tokens.
	if err := s.CreateCode(ctx, oauth.Code{ClientID: benClient.ID, UserID: u.ID, Audience: []string{}, ExpiresAt: now.Add(time.Hour)}, "code-x"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateTokens(ctx, []oauth.Token{{Kind: oauth.KindAccess, ClientID: benClient.ID, UserID: u.ID, ExpiresAt: now.Add(time.Hour)}}, []string{"access-x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_clients WHERE client_id = ?`, benClient.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListConsents(ctx, u.ID); len(got) != 0 {
		t.Errorf("consents left of a deleted client: %+v", got)
	}
	for _, table := range []string{"oauth_codes", "oauth_tokens"} {
		if n := count(t, s, ctx, `SELECT COUNT(*) FROM `+table+` WHERE client_id = ?`, benClient.ID); n != 0 {
			t.Errorf("%d rows of %s left of a deleted client", n, table)
		}
	}
}

func TestOAuthDeleteExpired(t *testing.T) {
	s, ctx := openTest(t)
	now := time.UnixMilli(1_780_000_000_000).UTC()
	u, c := oauthWorld(t, s, "aiko", now)
	for _, id := range []string{"old-unused", "new-unused"} {
		created := now
		if id == "new-unused" {
			created = now.Add(time.Millisecond)
		}
		if err := s.CreateClient(ctx, oauth.Client{ID: id, Name: id, RedirectURIs: []string{"http://localhost/cb"},
			GrantTypes: []string{"authorization_code"}, AuthMethod: oauth.AuthNone, CreatedAt: created}, ""); err != nil {
			t.Fatal(err)
		}
	}

	// Nothing expired just before the code's expiry, and the clients
	// registered after clientsBefore stay.
	if n, err := s.DeleteExpired(ctx, now.Add(10*time.Minute-time.Millisecond), now.Add(-time.Millisecond)); err != nil || n != 0 {
		t.Errorf("DeleteExpired early = %d, %v", n, err)
	}
	// At its expiry the code goes; the unused client created at
	// clientsBefore goes, the approved one stays.
	if n, err := s.DeleteExpired(ctx, now.Add(10*time.Minute), now); err != nil || n != 2 {
		t.Errorf("DeleteExpired at the code's expiry = %d, %v; want 2", n, err)
	}
	if _, _, err := s.GetClient(ctx, "old-unused"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("old unused client: %v", err)
	}
	for _, id := range []string{"new-unused", c.ID} {
		if _, _, err := s.GetClient(ctx, id); err != nil {
			t.Errorf("client %s: %v", id, err)
		}
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM oauth_codes`); n != 0 {
		t.Errorf("%d codes left", n)
	}
	// The access token goes at its expiry, the refresh token at its own.
	if n, err := s.DeleteExpired(ctx, now.Add(time.Hour), now); err != nil || n != 1 {
		t.Errorf("DeleteExpired at the access token's expiry = %d, %v; want 1", n, err)
	}
	if _, err := s.GetToken(ctx, "refresh-aiko"); err != nil {
		t.Errorf("the refresh token went early: %v", err)
	}
	if n, err := s.DeleteExpired(ctx, now.Add(30*24*time.Hour), now); err != nil || n != 1 {
		t.Errorf("DeleteExpired at the refresh token's expiry = %d, %v; want 1", n, err)
	}
	if got, _ := s.ListConsents(ctx, u.ID); len(got) != 1 {
		t.Errorf("the consent went: %+v", got)
	}
}

// Migration 8 adds the OAuth tables to a database that has users, and a
// user deleted after the upgrade takes the OAuth rows along.
func TestMigration8KeepsData(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	old, err := open(ctx, dir, migrations[:7])
	if err != nil {
		t.Fatal(err)
	}
	u, err := old.CreateUser(ctx, "aiko", identity.RoleUser, "h")
	if err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.GetUserByID(ctx, u.ID); err != nil || got.Username != "aiko" {
		t.Fatalf("user after the upgrade = %+v, %v", got, err)
	}
	now := time.UnixMilli(1_780_000_000_000).UTC()
	if err := s.CreateClient(ctx, oauth.Client{ID: "c", Name: "c", RedirectURIs: []string{"http://localhost/cb"},
		GrantTypes: []string{"authorization_code"}, AuthMethod: oauth.AuthNone, CreatedAt: now}, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertConsent(ctx, u.ID, "c", now); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, ctx, `SELECT COUNT(*) FROM oauth_consents`); n != 0 {
		t.Errorf("%d consents left after the user went", n)
	}
}
