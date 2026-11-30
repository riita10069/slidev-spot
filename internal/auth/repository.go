// Package auth is the application layer for signing in and for managing
// users and groups. It uses the rules in internal/identity and keeps them
// in a Repository.
package auth

import (
	"context"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// GroupWithMembers is a group and its members, ordered by username. The
// members carry no PasswordHash.
type GroupWithMembers struct {
	Group   identity.Group
	Members []identity.User
}

// Repository keeps users, groups, memberships and sessions. The SQLite store
// (internal/store/sqlite) implements it. Lookups of a missing row return
// identity.ErrNotFound; the methods that remove rows or memberships succeed
// when there is nothing to remove, except DeleteUser and DeleteGroup.
type Repository interface {
	// InTx runs fn on a Repository bound to one transaction, which commits
	// when fn returns nil and rolls back otherwise. No other write can come
	// between the reads and the writes in fn, so a check stays with the
	// write it guards.
	InTx(ctx context.Context, fn func(Repository) error) error

	// CreateUser stores a user whose username is already normalized. A
	// taken username returns identity.ErrUsernameTaken.
	CreateUser(ctx context.Context, username string, role identity.Role, passwordHash string) (identity.User, error)
	// GetUserByUsername finds a local user; SSO users are never returned.
	GetUserByUsername(ctx context.Context, username string) (identity.User, error)
	GetUserByID(ctx context.Context, id int64) (identity.User, error)
	// UpsertOIDCUser returns the SSO user with this issuer and subject,
	// creating it with RoleUser and no password, or updating its username.
	// Its role is set to RoleUser either way.
	UpsertOIDCUser(ctx context.Context, issuer, subject, username string) (identity.User, error)
	// ListUsers returns every user ordered by username, without PasswordHash.
	ListUsers(ctx context.Context) ([]identity.User, error)
	// DeleteUser removes the user with its memberships and sessions.
	DeleteUser(ctx context.Context, id int64) error
	CountAdmins(ctx context.Context) (int, error)

	// CreateGroup stores a local group whose name is already normalized. A
	// taken name returns identity.ErrGroupNameTaken.
	CreateGroup(ctx context.Context, name string) (identity.Group, error)
	GetGroup(ctx context.Context, id int64) (identity.Group, error)
	// ListGroupsWithMembers returns every group ordered by name.
	ListGroupsWithMembers(ctx context.Context) ([]GroupWithMembers, error)
	// DeleteGroup removes the group with its memberships.
	DeleteGroup(ctx context.Context, id int64) error
	// AddMember is a no-op when the user is already a member, and returns
	// identity.ErrNotFound when the group or the user does not exist.
	AddMember(ctx context.Context, groupID, userID int64) error
	RemoveMember(ctx context.Context, groupID, userID int64) error
	// ReplaceIdPGroups makes the user a member of exactly the IdP groups
	// named, which are already normalized and distinct, creating the
	// missing ones. Local-group memberships stay as they are.
	ReplaceIdPGroups(ctx context.Context, userID int64, names []string) error

	// CreateSession stores s; a missing user returns identity.ErrNotFound.
	CreateSession(ctx context.Context, s identity.Session) error
	// GetSession returns the session only while now is before its ExpiresAt.
	GetSession(ctx context.Context, tokenHash string, now time.Time) (identity.Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteSessionsForUser(ctx context.Context, userID int64) error
	// DeleteExpiredSessions removes the sessions that expired at or before
	// now and returns how many it removed.
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)

	// CreateAPIToken stores a token by the digest of its raw value; a
	// missing user returns identity.ErrNotFound.
	CreateAPIToken(ctx context.Context, userID int64, name, tokenHash string, createdAt time.Time) (identity.APIToken, error)
	// ListAPITokens returns the user's tokens, newest first.
	ListAPITokens(ctx context.Context, userID int64) ([]identity.APIToken, error)
	// DeleteAPIToken removes the user's token with the id, and returns
	// identity.ErrNotFound when the user has no token with that id.
	DeleteAPIToken(ctx context.Context, userID, id int64) error
	// GetAPITokenUserID returns the user the token with the digest belongs
	// to, or identity.ErrNotFound.
	GetAPITokenUserID(ctx context.Context, tokenHash string) (int64, error)
}
