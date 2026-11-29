// Package identity holds the rules for users, groups, roles, passwords and
// session tokens. It knows nothing about HTTP or the database.
package identity

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Role is what a user may do. There are exactly two.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

// ParseRole accepts only "admin" and "user".
func ParseRole(s string) (Role, error) {
	switch Role(s) {
	case RoleAdmin, RoleUser:
		return Role(s), nil
	}
	return "", ErrInvalidRole
}

// User is a person who can sign in. A local user signs in with a password;
// an SSO user is known by the Issuer and Subject of their OpenID Connect ID
// token, has no password, and is a separate account from any local user
// with the same Username.
type User struct {
	ID           int64
	Username     string
	Role         Role
	PasswordHash string
	// Issuer and Subject are empty for local users.
	Issuer    string
	Subject   string
	CreatedAt time.Time
}

// IsAdmin reports whether the user has the admin role.
func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// IsSSO reports whether the user signs in through the identity provider.
func (u User) IsSSO() bool { return u.Issuer != "" }

// GroupSource says who manages a group's members.
type GroupSource string

const (
	// GroupLocal groups are created and edited by admins.
	GroupLocal GroupSource = "local"
	// GroupIdP groups come from the identity provider's groups claim. Their
	// members change only at sign-in, so admins cannot edit them.
	GroupIdP GroupSource = "idp"
)

// Group is a named set of users. A local and an IdP group may have the same name.
type Group struct {
	ID     int64
	Name   string
	Source GroupSource
}

// IsIdP reports whether the identity provider manages the group.
func (g Group) IsIdP() bool { return g.Source == GroupIdP }

// Membership says that a user belongs to a group.
type Membership struct {
	UserID  int64
	GroupID int64
}

// Session is a signed-in browser. Only the SHA-256 digest of its cookie
// token is kept (see NewSessionToken).
type Session struct {
	TokenHash string
	UserID    int64
	CreatedAt time.Time
	ExpiresAt time.Time
}

const maxNameLen = 64

// NormalizeUsername trims s, lowercases ASCII letters, and accepts 1-64
// characters of [a-z0-9._-]. Only ASCII is lowercased, so no Unicode case
// folding can turn a different-looking name into an existing one.
func NormalizeUsername(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > maxNameLen {
		return "", ErrInvalidUsername
	}
	b := []byte(s)
	for i, c := range b {
		switch {
		case 'A' <= c && c <= 'Z':
			b[i] = c + ('a' - 'A')
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '.', c == '_', c == '-':
		default:
			return "", ErrInvalidUsername
		}
	}
	return string(b), nil
}

// maxSSOUsernameLen fits an email address (RFC 5321 allows 254 octets).
const maxSSOUsernameLen = 254

// NormalizeSSOUsername trims the username the identity provider sent and
// accepts 1-254 characters of valid UTF-8 without control characters. It
// keeps the case and allows any other character, since the provider's
// username is often an email address.
func NormalizeSSOUsername(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxSSOUsernameLen {
		return "", ErrInvalidUsername
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", ErrInvalidUsername
		}
	}
	return s, nil
}

// NormalizeGroupName trims s and accepts 1-64 characters of valid UTF-8
// without control characters.
func NormalizeGroupName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxNameLen {
		return "", ErrInvalidGroupName
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", ErrInvalidGroupName
		}
	}
	return s, nil
}

// CanRemoveUser refuses to take the target out of the admins when it is an
// admin and adminCount, which includes the target, is one or less. It only
// looks at the current role, so a caller checks it before deleting a user
// and before changing an admin's role to user.
func CanRemoveUser(target User, adminCount int) error {
	if target.IsAdmin() && adminCount <= 1 {
		return ErrLastAdmin
	}
	return nil
}
