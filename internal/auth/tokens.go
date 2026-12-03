package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/riita10069/slidev-spot/internal/identity"
)

var (
	// ErrInvalidToken means the API token is malformed, unknown, revoked,
	// or belongs to a deleted user. The answer is the same for all of them.
	ErrInvalidToken = errors.New("auth: invalid API token")
	// ErrNoSuchAccount means no account has the username given to
	// CreateTokenForUsername.
	ErrNoSuchAccount = errors.New("auth: no account with that username")
	// ErrAmbiguousAccount means more than one account has the username
	// given to CreateTokenForUsername; a source narrows it down.
	ErrAmbiguousAccount = errors.New("auth: more than one account has that username")
)

// Account sources for CreateTokenForUsername.
const (
	SourceAny   = ""
	SourceLocal = "local"
	SourceSSO   = "sso"
)

// CreateToken makes a personal API token for the actor and returns it with
// the raw token, which is shown once and never stored.
func (s *Service) CreateToken(ctx context.Context, actor identity.User, name string) (identity.APIToken, string, error) {
	return s.createToken(ctx, s.repo, actor.ID, name)
}

func (s *Service) createToken(ctx context.Context, repo Repository, userID int64, name string) (identity.APIToken, string, error) {
	name, err := identity.NormalizeTokenName(name)
	if err != nil {
		return identity.APIToken{}, "", err
	}
	raw, digest := identity.NewAPIToken()
	t, err := repo.CreateAPIToken(ctx, userID, name, digest, s.now())
	if err != nil {
		return identity.APIToken{}, "", err
	}
	return t, raw, nil
}

// ListTokens returns the actor's tokens, newest first.
func (s *Service) ListTokens(ctx context.Context, actor identity.User) ([]identity.APIToken, error) {
	return s.repo.ListAPITokens(ctx, actor.ID)
}

// RevokeToken deletes one of the actor's tokens, so the next request with
// it fails. Another user's token id gives identity.ErrNotFound.
func (s *Service) RevokeToken(ctx context.Context, actor identity.User, id int64) error {
	return s.repo.DeleteAPIToken(ctx, actor.ID, id)
}

// AuthenticateToken returns the user the raw API token belongs to, or
// ErrInvalidToken. The user carries no PasswordHash.
func (s *Service) AuthenticateToken(ctx context.Context, raw string) (identity.User, error) {
	if !strings.HasPrefix(raw, identity.APITokenPrefix) {
		return identity.User{}, ErrInvalidToken
	}
	userID, err := s.repo.GetAPITokenUserID(ctx, identity.HashAPIToken(raw))
	if errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, ErrInvalidToken
	}
	if err != nil {
		return identity.User{}, err
	}
	return s.TokenUser(ctx, userID)
}

// TokenUser returns the user with the id that a token checked elsewhere (an
// OAuth access token) acts as, or ErrInvalidToken when that account is
// gone. The user carries no PasswordHash.
func (s *Service) TokenUser(ctx context.Context, id int64) (identity.User, error) {
	u, err := s.repo.GetUserByID(ctx, id)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, ErrInvalidToken
	}
	if err != nil {
		return identity.User{}, err
	}
	u.PasswordHash = ""
	return u, nil
}

// CreateTokenForUsername makes a token for the account with the username,
// for the operator's command line. A local account matches
// identity.NormalizeUsername(username) exactly; an SSO account matches the
// trimmed username exactly, case and all. source is SourceAny, SourceLocal
// or SourceSSO. It returns ErrNoSuchAccount when no account matches and
// ErrAmbiguousAccount when more than one does.
func (s *Service) CreateTokenForUsername(ctx context.Context, username, source, name string) (identity.APIToken, string, error) {
	if source != SourceAny && source != SourceLocal && source != SourceSSO {
		return identity.APIToken{}, "", fmt.Errorf("auth: unknown account source %q: use local or sso", source)
	}
	if _, err := identity.NormalizeTokenName(name); err != nil {
		return identity.APIToken{}, "", err
	}
	local, localErr := identity.NormalizeUsername(username)
	sso := strings.TrimSpace(username)
	var (
		t   identity.APIToken
		raw string
	)
	err := s.repo.InTx(ctx, func(repo Repository) error {
		users, err := repo.ListUsers(ctx)
		if err != nil {
			return err
		}
		var match []identity.User
		for _, u := range users {
			switch {
			case !u.IsSSO() && source != SourceSSO && localErr == nil && u.Username == local,
				u.IsSSO() && source != SourceLocal && sso != "" && u.Username == sso:
				match = append(match, u)
			}
		}
		switch len(match) {
		case 0:
			return ErrNoSuchAccount
		case 1:
		default:
			return ErrAmbiguousAccount
		}
		t, raw, err = s.createToken(ctx, repo, match[0].ID, name)
		return err
	})
	if err != nil {
		return identity.APIToken{}, "", err
	}
	return t, raw, nil
}
