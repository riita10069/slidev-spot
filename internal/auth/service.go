package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// SessionTTL is how long a session lasts after sign-in.
const SessionTTL = 14 * 24 * time.Hour

var (
	// ErrInvalidCredentials is the one answer to every failed sign-in, so
	// it never tells whether the username exists.
	ErrInvalidCredentials = errors.New("auth: invalid username or password")
	// ErrTooManyAttempts refuses a sign-in while the username is throttled.
	ErrTooManyAttempts = errors.New("auth: too many sign-in attempts")
	// ErrUnauthenticated means the token names no live session.
	ErrUnauthenticated = errors.New("auth: not signed in")
	// ErrForbidden means the acting user is not an admin.
	ErrForbidden = errors.New("auth: admin only")
)

// Service holds the sign-in and administration rules on top of a
// Repository.
type Service struct {
	repo     Repository
	hasher   *identity.Hasher
	now      func() time.Time
	throttle *throttle
}

// New returns a Service that hashes passwords at the given bcrypt cost
// (identity.DefaultCost in production) and reads the time from now.
func New(repo Repository, cost int, now func() time.Time) (*Service, error) {
	h, err := identity.NewHasher(cost)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, hasher: h, now: now, throttle: newThrottle()}, nil
}

// SignedIn is the result of a sign-in. Token is the raw session token for
// the cookie; it is returned only here and only its digest is stored.
type SignedIn struct {
	Token     string
	User      identity.User
	ExpiresAt time.Time
}

// SignIn checks the username and password and starts a new session, with a
// new token every time. Every failure is ErrInvalidCredentials, and an
// unknown username costs the same bcrypt check as a known one. While the
// username is throttled it returns ErrTooManyAttempts without checking the
// password.
func (s *Service) SignIn(ctx context.Context, username, password string) (SignedIn, error) {
	name, err := identity.NormalizeUsername(username)
	if err != nil {
		// No such user can exist, so there is nothing to throttle.
		s.hasher.Verify("", password)
		return SignedIn{}, ErrInvalidCredentials
	}
	if !s.throttle.begin(name, s.now()) {
		return SignedIn{}, ErrTooManyAttempts
	}
	u, err := s.repo.GetUserByUsername(ctx, name)
	if errors.Is(err, identity.ErrNotFound) {
		s.hasher.Verify("", password)
		return SignedIn{}, ErrInvalidCredentials
	}
	if err != nil {
		return SignedIn{}, err
	}
	if !s.hasher.Verify(u.PasswordHash, password) {
		return SignedIn{}, ErrInvalidCredentials
	}
	s.throttle.succeeded(name)

	token, digest := identity.NewSessionToken()
	now := s.now()
	sess := identity.Session{TokenHash: digest, UserID: u.ID, CreatedAt: now, ExpiresAt: now.Add(SessionTTL)}
	err = s.repo.CreateSession(ctx, sess)
	if errors.Is(err, identity.ErrNotFound) {
		// The user was deleted after the password check.
		return SignedIn{}, ErrInvalidCredentials
	}
	if err != nil {
		return SignedIn{}, err
	}
	u.PasswordHash = ""
	return SignedIn{Token: token, User: u, ExpiresAt: sess.ExpiresAt}, nil
}

// ExternalIdentity is a user the identity provider vouched for: the issuer
// and subject of a verified ID token, the username it gave, and the names
// in its groups claim.
type ExternalIdentity struct {
	Issuer   string
	Subject  string
	Username string
	Groups   []string
}

// errNoSubject means the caller passed an identity without its issuer or
// subject; the protocol layer always sets both.
var errNoSubject = errors.New("auth: external identity without issuer or subject")

// SignInExternal signs in the SSO user that id names, creating the account
// on the first sign-in, and starts a new session. The account is separate
// from any local user with the same username and always has RoleUser. Its
// IdP groups become exactly id.Groups, with duplicates and invalid names
// dropped; its local groups stay as they are.
func (s *Service) SignInExternal(ctx context.Context, id ExternalIdentity) (SignedIn, error) {
	if id.Issuer == "" || id.Subject == "" {
		return SignedIn{}, errNoSubject
	}
	name, err := identity.NormalizeSSOUsername(id.Username)
	if err != nil {
		return SignedIn{}, err
	}
	groups := make([]string, 0, len(id.Groups))
	for _, g := range id.Groups {
		if g, err := identity.NormalizeGroupName(g); err == nil && !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	token, digest := identity.NewSessionToken()
	now := s.now()
	sess := identity.Session{TokenHash: digest, CreatedAt: now, ExpiresAt: now.Add(SessionTTL)}
	var u identity.User
	err = s.repo.InTx(ctx, func(repo Repository) error {
		var err error
		if u, err = repo.UpsertOIDCUser(ctx, id.Issuer, id.Subject, name); err != nil {
			return err
		}
		if err := repo.ReplaceIdPGroups(ctx, u.ID, groups); err != nil {
			return err
		}
		sess.UserID = u.ID
		return repo.CreateSession(ctx, sess)
	})
	if err != nil {
		return SignedIn{}, err
	}
	u.PasswordHash = ""
	return SignedIn{Token: token, User: u, ExpiresAt: sess.ExpiresAt}, nil
}

// Authenticate returns the user of the live session that token names, or
// ErrUnauthenticated. The user carries no PasswordHash.
func (s *Service) Authenticate(ctx context.Context, token string) (identity.User, error) {
	if token == "" {
		return identity.User{}, ErrUnauthenticated
	}
	sess, err := s.repo.GetSession(ctx, identity.HashSessionToken(token), s.now())
	if errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, ErrUnauthenticated
	}
	if err != nil {
		return identity.User{}, err
	}
	u, err := s.repo.GetUserByID(ctx, sess.UserID)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, ErrUnauthenticated
	}
	if err != nil {
		return identity.User{}, err
	}
	u.PasswordHash = ""
	return u, nil
}

// SignOut ends the session that token names. Ending a missing session
// succeeds.
func (s *Service) SignOut(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, identity.HashSessionToken(token))
}

// DeleteExpiredSessions removes the sessions that have expired and returns
// how many it removed.
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredSessions(ctx, s.now())
}

func requireAdmin(actor identity.User) error {
	if !actor.IsAdmin() {
		return ErrForbidden
	}
	return nil
}

// CreateUser creates a user with an initial password. An empty role means
// identity.RoleUser.
func (s *Service) CreateUser(ctx context.Context, actor identity.User, username, password string, role identity.Role) (identity.User, error) {
	if err := requireAdmin(actor); err != nil {
		return identity.User{}, err
	}
	return s.createUser(ctx, s.repo, username, password, role)
}

func (s *Service) createUser(ctx context.Context, repo Repository, username, password string, role identity.Role) (identity.User, error) {
	if role == "" {
		role = identity.RoleUser
	}
	role, err := identity.ParseRole(string(role))
	if err != nil {
		return identity.User{}, err
	}
	name, err := identity.NormalizeUsername(username)
	if err != nil {
		return identity.User{}, err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return identity.User{}, err
	}
	u, err := repo.CreateUser(ctx, name, role, hash)
	u.PasswordHash = ""
	return u, err
}

// DeleteUser deletes a user and ends their sessions (FR-010). The last
// admin cannot be deleted (identity.ErrLastAdmin).
func (s *Service) DeleteUser(ctx context.Context, actor identity.User, id int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.InTx(ctx, func(repo Repository) error {
		target, err := repo.GetUserByID(ctx, id)
		if err != nil {
			return err
		}
		admins, err := repo.CountAdmins(ctx)
		if err != nil {
			return err
		}
		if err := identity.CanRemoveUser(target, admins); err != nil {
			return err
		}
		if err := repo.DeleteSessionsForUser(ctx, id); err != nil {
			return err
		}
		return repo.DeleteUser(ctx, id)
	})
}

// ListUsers returns every user ordered by username, without PasswordHash.
func (s *Service) ListUsers(ctx context.Context, actor identity.User) ([]identity.User, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.ListUsers(ctx)
}

// CreateGroup creates a group.
func (s *Service) CreateGroup(ctx context.Context, actor identity.User, name string) (identity.Group, error) {
	if err := requireAdmin(actor); err != nil {
		return identity.Group{}, err
	}
	name, err := identity.NormalizeGroupName(name)
	if err != nil {
		return identity.Group{}, err
	}
	return s.repo.CreateGroup(ctx, name)
}

// localGroup returns identity.ErrIdPGroup when the group is an IdP group,
// whose members only the identity provider changes.
func localGroup(ctx context.Context, repo Repository, id int64) error {
	g, err := repo.GetGroup(ctx, id)
	if err != nil {
		return err
	}
	if g.IsIdP() {
		return identity.ErrIdPGroup
	}
	return nil
}

// DeleteGroup deletes a local group and its memberships.
func (s *Service) DeleteGroup(ctx context.Context, actor identity.User, id int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.InTx(ctx, func(repo Repository) error {
		if err := localGroup(ctx, repo, id); err != nil {
			return err
		}
		return repo.DeleteGroup(ctx, id)
	})
}

// ListGroups returns every group with its members, ordered by name.
func (s *Service) ListGroups(ctx context.Context, actor identity.User) ([]GroupWithMembers, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.ListGroupsWithMembers(ctx)
}

// AddMember puts a user in a local group; it is a no-op when they already
// are.
func (s *Service) AddMember(ctx context.Context, actor identity.User, groupID, userID int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.InTx(ctx, func(repo Repository) error {
		if err := localGroup(ctx, repo, groupID); err != nil {
			return err
		}
		return repo.AddMember(ctx, groupID, userID)
	})
}

// RemoveMember takes a user out of a local group. Removing from a missing
// group succeeds, as removing a non-member does.
func (s *Service) RemoveMember(ctx context.Context, actor identity.User, groupID, userID int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.InTx(ctx, func(repo Repository) error {
		err := localGroup(ctx, repo, groupID)
		if errors.Is(err, identity.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return repo.RemoveMember(ctx, groupID, userID)
	})
}

// Bootstrap creates the first admin from ADMIN_USERNAME and ADMIN_PASSWORD
// when there is no admin yet, and reports whether it created one. Once an
// admin exists it does nothing, whatever the variables say. Its errors name
// the variable at fault and never contain the password.
func (s *Service) Bootstrap(ctx context.Context, getenv func(string) string) (identity.User, bool, error) {
	var created identity.User
	err := s.repo.InTx(ctx, func(repo Repository) error {
		admins, err := repo.CountAdmins(ctx)
		if err != nil || admins > 0 {
			return err
		}
		username, password := getenv("ADMIN_USERNAME"), getenv("ADMIN_PASSWORD")
		var missing []string
		if username == "" {
			missing = append(missing, "ADMIN_USERNAME")
		}
		if password == "" {
			missing = append(missing, "ADMIN_PASSWORD")
		}
		switch len(missing) {
		case 1:
			return fmt.Errorf("%s is not set; it is required to create the first admin", missing[0])
		case 2:
			return fmt.Errorf("%s are not set; they are required to create the first admin", strings.Join(missing, " and "))
		}
		created, err = s.createUser(ctx, repo, username, password, identity.RoleAdmin)
		switch {
		case errors.Is(err, identity.ErrInvalidUsername):
			return errors.New("ADMIN_USERNAME is not a valid username: use 1 to 64 characters of a-z, 0-9, '.', '_' and '-'")
		case errors.Is(err, identity.ErrInvalidPassword):
			return errors.New("ADMIN_PASSWORD is not a valid password: it must be 8 to 72 bytes long")
		case errors.Is(err, identity.ErrUsernameTaken):
			return errors.New("ADMIN_USERNAME names an existing user who is not an admin")
		}
		return err
	})
	if err != nil {
		return identity.User{}, false, err
	}
	return created, created.ID != 0, nil
}
