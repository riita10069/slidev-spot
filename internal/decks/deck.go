// Package decks keeps the published decks: their names and titles, the
// rules for the uploaded files, and where the files live under DATA_DIR. It
// knows nothing of HTTP.
package decks

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// Deck is one published deck: the latest slides.md and built SPA its owner
// put under this name. Publishing again under the same name keeps the ID,
// adds a new Version and points the deck at its ContentID.
type Deck struct {
	// ID is opaque and random (16 lowercase hex characters), safe in a URL.
	ID      string
	OwnerID int64
	// Name is what the owner publishes under; it is unique per owner.
	Name string
	// Title is read from slides.md (see Title).
	Title string
	// Tags are read from slides.md (see Tags); never nil.
	Tags []string
	// ContentID names the directory of the latest version's files; every
	// publish gets a new one.
	ContentID string
	// Version is the number of the latest version: 1 for the first
	// publish, one more for each later one.
	Version int
	// Visibility is who besides the owner may see the deck (see VisibleTo).
	Visibility Visibility
	// GroupIDs are the deck's groups when Visibility is groups. GetDeck
	// fills them in; lists leave them nil.
	GroupIDs  []int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Version is one publish of a deck. It never changes once stored (only
// Reindex gives a deck that predates tags its tags): its files stay under
// its ContentID for as long as the deck exists.
type Version struct {
	DeckID string
	// Number counts the deck's versions from 1, in the order published.
	Number    int
	ContentID string
	// Title and Tags are what slides.md of this version said; Tags is
	// never nil.
	Title string
	Tags  []string
	// PublishedBy is the user who published it, and PublisherName that
	// user's username.
	PublishedBy   int64
	PublisherName string
	PublishedAt   time.Time
	// RestoredFrom is the number of the version whose content this one
	// brought back, or 0 when it was uploaded.
	RestoredFrom int
}

var (
	// ErrInvalidName refuses a deck name that is empty, longer than 64
	// characters, not UTF-8 or has control characters.
	ErrInvalidName = identity.NewError("invalid_name")
	// ErrMissingSlides refuses a publish without slides.md.
	ErrMissingSlides = identity.NewError("missing_slides")
	// ErrMissingIndex refuses a dist without index.html at its root.
	ErrMissingIndex = identity.NewError("missing_index")
	// ErrInvalidArchive refuses a dist that is not a gzip-compressed tar of
	// plain files and directories with safe, distinct paths.
	ErrInvalidArchive = identity.NewError("invalid_archive")
	// ErrTooLarge refuses a dist or slides.md over its size limit.
	ErrTooLarge = identity.NewError("too_large")
	// ErrInvalidVersion refuses a rollback to a version the deck does not
	// have.
	ErrInvalidVersion = identity.NewError("invalid_version")
	// ErrNotFound is a deck that does not exist or that the actor may not
	// see; the two are never told apart.
	ErrNotFound = identity.ErrNotFound
)

const maxNameLen = 64

// NormalizeDeckName trims s and accepts 1-64 characters of valid UTF-8
// without control characters. Names are case-sensitive.
func NormalizeDeckName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxNameLen {
		return "", ErrInvalidName
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	return s, nil
}

// newID returns 16 lowercase hex characters from 64 random bits, for deck
// IDs, content IDs and staging directories.
func newID() string {
	b := make([]byte, 8)
	rand.Read(b) // crypto/rand.Read never returns an error
	return hex.EncodeToString(b)
}
