package identity

// Error is a domain error with a stable code that the API and the UI map to
// a message. Compare with errors.Is against the Err values below.
type Error struct{ code string }

func (e *Error) Error() string { return e.code }

// Code is the stable machine-readable code, for example "last_admin".
func (e *Error) Code() string { return e.code }

// NewError returns a domain error with the code, for the rules of other
// packages (internal/decks) that the API maps the same way. Make each one
// once, as a package variable, and compare with errors.Is.
func NewError(code string) *Error { return &Error{code} }

var (
	ErrInvalidUsername  = &Error{"invalid_username"}
	ErrInvalidPassword  = &Error{"invalid_password"}
	ErrInvalidRole      = &Error{"invalid_role"}
	ErrUsernameTaken    = &Error{"username_taken"}
	ErrGroupNameTaken   = &Error{"group_name_taken"}
	ErrInvalidGroupName = &Error{"invalid_group_name"}
	ErrLastAdmin        = &Error{"last_admin"}
	ErrNotFound         = &Error{"not_found"}
	// ErrIdPGroup refuses an admin's edit of a group the identity provider
	// manages.
	ErrIdPGroup = &Error{"idp_group"}
	// ErrInvalidTokenName refuses an API token name that is empty, longer
	// than 64 characters or has control characters.
	ErrInvalidTokenName = &Error{"invalid_token_name"}
	// ErrInvalidGroups refuses a deck's groups: none for the groups level,
	// or a group the owner is not a member of.
	ErrInvalidGroups = &Error{"invalid_groups"}
)
