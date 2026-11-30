package decks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// Repository keeps the deck rows and the server's secrets. The SQLite store
// (internal/store/sqlite) implements it. Lookups of a missing row return
// ErrNotFound.
type Repository interface {
	// UpsertDeck stores d. When the owner already has a deck of d.Name it
	// keeps that deck's ID and CreatedAt, takes d's Title, ContentID and
	// UpdatedAt, and returns the ContentID it replaced; for a new deck
	// prevContentID is "". A missing owner returns ErrNotFound.
	UpsertDeck(ctx context.Context, d Deck) (stored Deck, prevContentID string, err error)
	GetDeck(ctx context.Context, id string) (Deck, error)
	// GetDeckByName finds the owner's deck of the (normalized) name.
	GetDeckByName(ctx context.Context, ownerID int64, name string) (Deck, error)
	// ListDecksByOwner returns the owner's decks, the latest updated first.
	ListDecksByOwner(ctx context.Context, ownerID int64) ([]Deck, error)
	// ContentIDs returns the ContentID of every deck, by deck ID.
	ContentIDs(ctx context.Context) (map[string]string, error)
	// GetOrCreateSecret returns the secret value stored under name,
	// storing fresh first when there is none, so every start of the server
	// reads the same value.
	GetOrCreateSecret(ctx context.Context, name string, fresh []byte) ([]byte, error)
}

// maxSlidesBytes caps slides.md; a variable so tests can lower it.
var maxSlidesBytes int64 = 10 << 20

// Service publishes decks and finds them for their owner.
type Service struct {
	repo    Repository
	storage *Storage
	now     func() time.Time
	log     *slog.Logger
	// publishing makes the move of the files and the switch of the row one
	// step, so two publishes of the same name cannot interleave.
	publishing sync.Mutex
}

// New returns a Service that keeps rows in repo and files in storage, and
// reads the time from now.
func New(repo Repository, storage *Storage, now func() time.Time, log *slog.Logger) *Service {
	return &Service{repo: repo, storage: storage, now: now, log: log}
}

// Upload is one publish being received: slides.md and the dist are written
// into a staging directory as they arrive, in either order, and Commit
// makes them the deck's files. Close removes whatever Commit did not take.
type Upload struct {
	s      *Service
	stage  string
	md     []byte // slides.md, once written
	slides bool
	dist   bool
}

// NewUpload starts an upload in a fresh staging directory.
func (s *Service) NewUpload() (*Upload, error) {
	stage, err := s.storage.newStage()
	if err != nil {
		return nil, err
	}
	return &Upload{s: s, stage: stage}, nil
}

// Slides writes slides.md from r, up to its size limit (ErrTooLarge).
func (u *Upload) Slides(r io.Reader) error {
	if u.slides {
		return errors.New("decks: slides.md given twice")
	}
	md, err := writeSlides(filepath.Join(u.stage, "slides.md"), r)
	if err != nil {
		return err
	}
	u.md, u.slides = md, true
	return nil
}

// Dist unpacks the gzip tar of the built SPA from r (see Extract).
func (u *Upload) Dist(r io.Reader) error {
	if u.dist {
		return errors.New("decks: dist given twice")
	}
	if err := Extract(r, filepath.Join(u.stage, "dist")); err != nil {
		return err
	}
	u.dist = true
	return nil
}

// Commit publishes the upload as the actor's deck of the name. A first
// publish creates the deck (created is true); a later one keeps its ID and
// replaces its files, which are removed once the deck points at the new
// ones. slides.md is kept byte for byte. Without slides.md it gives
// ErrMissingSlides and without a dist ErrMissingIndex; nothing is kept on
// an error once Close runs. Call it at most once.
func (u *Upload) Commit(ctx context.Context, actor identity.User, name string) (Deck, bool, error) {
	name, err := NormalizeDeckName(name)
	if err != nil {
		return Deck{}, false, err
	}
	if !u.slides {
		return Deck{}, false, ErrMissingSlides
	}
	if !u.dist {
		return Deck{}, false, ErrMissingIndex
	}

	s := u.s
	s.publishing.Lock()
	defer s.publishing.Unlock()
	now := s.now()
	d := Deck{
		ID:        newID(),
		OwnerID:   actor.ID,
		Name:      name,
		Title:     Title(u.md, name),
		ContentID: newID(),
		CreatedAt: now,
		UpdatedAt: now,
	}
	existing, err := s.repo.GetDeckByName(ctx, actor.ID, name)
	switch {
	case err == nil:
		d.ID = existing.ID
	case !errors.Is(err, ErrNotFound):
		return Deck{}, false, err
	}
	if err := s.storage.install(u.stage, d.ID, d.ContentID); err != nil {
		return Deck{}, false, err
	}
	stored, prev, err := s.repo.UpsertDeck(ctx, d)
	if err != nil {
		return Deck{}, false, errors.Join(err, s.storage.removeContent(d.ID, d.ContentID))
	}
	if prev != "" {
		if err := s.storage.removeContent(stored.ID, prev); err != nil {
			// The deck is published; the old files go at the next sweep.
			s.log.Error("remove replaced deck files", "deck", stored.ID, "err", err)
		}
	}
	return stored, prev == "", nil
}

// Close removes the staging directory; after a Commit it is already gone
// and this does nothing.
func (u *Upload) Close() error {
	return os.RemoveAll(u.stage)
}

// writeSlides copies slides into the new file at path, up to
// maxSlidesBytes, and returns the bytes.
func writeSlides(path string, slides io.Reader) ([]byte, error) {
	md, err := io.ReadAll(io.LimitReader(slides, maxSlidesBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(md)) > maxSlidesBytes {
		return nil, fmt.Errorf("%w: slides.md is over %d bytes", ErrTooLarge, maxSlidesBytes)
	}
	return md, os.WriteFile(path, md, 0o644)
}

// List returns the actor's decks, the latest updated first.
func (s *Service) List(ctx context.Context, actor identity.User) ([]Deck, error) {
	return s.repo.ListDecksByOwner(ctx, actor.ID)
}

// Get returns the deck with the id when the actor owns it, and ErrNotFound
// both when there is no such deck and when the actor may not see it.
func (s *Service) Get(ctx context.Context, actor identity.User, id string) (Deck, error) {
	d, err := s.repo.GetDeck(ctx, id)
	if err != nil {
		return Deck{}, err
	}
	if d.OwnerID != actor.ID {
		return Deck{}, ErrNotFound
	}
	return d, nil
}

// Sweep removes the files no deck points at: uploads cut off by a crash,
// files a failed removal left, and the decks of deleted users. It returns
// how many directories it removed. Run it before serving, while no publish
// is writing.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	keep, err := s.repo.ContentIDs(ctx)
	if err != nil {
		return 0, err
	}
	return s.storage.sweep(keep)
}
