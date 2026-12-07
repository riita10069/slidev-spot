package decks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/riita10069/slidev-spot/internal/identity"
)

// Repository keeps the deck rows and the server's secrets. The SQLite store
// (internal/store/sqlite) and the PostgreSQL store (internal/store/postgres)
// implement it and keep the same contract (internal/store/storetest).
// Lookups of a missing row return ErrNotFound.
type Repository interface {
	// UpsertDeck stores d and, in the same transaction, adds its next
	// version (one more than the deck's highest, 1 for a new deck, published
	// by d.OwnerID at d.UpdatedAt) and makes body (see IndexBody), d.Title
	// and d.Tags the deck's searchable text. When the owner already has a
	// deck of d.Name it keeps that deck's ID and CreatedAt, takes d's Title,
	// Tags, ContentID and UpdatedAt, and replaces the old searchable text;
	// the earlier versions stay. stored.Version is the new version's number.
	// A missing owner returns ErrNotFound.
	UpsertDeck(ctx context.Context, d Deck, body string) (stored Deck, err error)
	GetDeck(ctx context.Context, id string) (Deck, error)
	// ListVersions returns the deck's versions, the newest first; none for
	// a missing deck.
	ListVersions(ctx context.Context, deckID string) ([]Version, error)
	// DeleteDeck removes the deck row in one transaction. Its versions,
	// share links, groups, views and searchable text go with it through
	// the foreign-key cascades. A missing deck returns ErrNotFound.
	DeleteDeck(ctx context.Context, id string) error
	// GetVersion returns version n of the deck.
	GetVersion(ctx context.Context, deckID string, n int) (Version, error)
	// AddVersion adds v (its DeckID and Number are ignored) as the deck's
	// next version and, in the same transaction, points the deck at it:
	// its title, tags, content and number, with v.PublishedAt as its
	// UpdatedAt, and body (see IndexBody), v.Title and v.Tags as its
	// searchable text. It returns the deck as stored; a missing deck
	// returns ErrNotFound.
	AddVersion(ctx context.Context, deckID string, v Version, body string) (Deck, error)
	// GetDeckByName finds the owner's deck of the (normalized) name.
	GetDeckByName(ctx context.Context, ownerID int64, name string) (Deck, error)
	// ListVisibleDecks returns the decks the viewer may see (Deck.VisibleTo;
	// none for a signed-out viewer), the latest updated first.
	ListVisibleDecks(ctx context.Context, viewer Viewer) ([]Deck, error)
	// SearchDecks returns the decks the viewer may see in which every term
	// occurs, ASCII case ignored, in the title, the body or the tags, and
	// that have the tag when tag is not "". Decks whose title has a term
	// come first, then the latest updated. Without terms Body is "".
	SearchDecks(ctx context.Context, viewer Viewer, terms []string, tag string) ([]SearchHit, error)
	// GetUserByID returns the user of the id.
	GetUserByID(ctx context.Context, id int64) (identity.User, error)
	// GetSession returns the session of the cookie token digest while now
	// is before its ExpiresAt; ErrNotFound otherwise, a signed-out one too.
	GetSession(ctx context.Context, tokenHash string, now time.Time) (identity.Session, error)
	// UserGroupIDs returns the IDs of the groups the user is a member of.
	UserGroupIDs(ctx context.Context, userID int64) ([]int64, error)
	// SetVisibility sets the deck's level and replaces its groups with
	// groupIDs, in one transaction. A missing deck returns ErrNotFound and
	// a missing group ErrInvalidGroups.
	SetVisibility(ctx context.Context, deckID string, v Visibility, groupIDs []int64) error
	// DeckGroups returns the deck's groups, by name.
	DeckGroups(ctx context.Context, deckID string) ([]identity.Group, error)
	// UserGroups returns the groups the user is a member of, by name.
	UserGroups(ctx context.Context, userID int64) ([]identity.Group, error)
	// CreateShareLink stores l (its ID is ignored) by the digest of its
	// token and returns it with its ID. A missing deck returns ErrNotFound.
	CreateShareLink(ctx context.Context, l ShareLink, tokenHash string) (ShareLink, error)
	// ListShareLinks returns the deck's links that expire after now,
	// newest first.
	ListShareLinks(ctx context.Context, deckID string, now time.Time) ([]ShareLink, error)
	// DeleteShareLink removes the deck's link of the id; ErrNotFound when
	// the deck has no link of that id.
	DeleteShareLink(ctx context.Context, deckID string, id int64) error
	// GetShareLinkByHash returns the link of the token digest; ErrNotFound
	// when there is none or it expired at or before now.
	GetShareLinkByHash(ctx context.Context, tokenHash string, now time.Time) (ShareLink, error)
	// GetShareLink returns the link of the id; ErrNotFound when there is
	// none or it expired at or before now.
	GetShareLink(ctx context.Context, id int64, now time.Time) (ShareLink, error)
	// DeleteExpiredShareLinks removes the links that expired at or before
	// now and returns how many it removed.
	DeleteExpiredShareLinks(ctx context.Context, now time.Time) (int64, error)
	// UnindexedDecks returns the decks that have no searchable text, which
	// are the decks published before the search index existed.
	UnindexedDecks(ctx context.Context) ([]Deck, error)
	// IndexDeck makes tags and body (with the stored title) the searchable
	// text of the deck while it still points at contentID, and stores the
	// tags on the deck and on its version of that content. Otherwise it
	// returns ErrNotFound and writes nothing.
	IndexDeck(ctx context.Context, id, contentID string, tags []string, body string) error
	// ContentIDs returns the ContentID of every version of every deck, by
	// deck ID.
	ContentIDs(ctx context.Context) (map[string][]string, error)
	// GetOrCreateSecret returns the secret value stored under name,
	// storing fresh first when there is none, so every start of the server
	// reads the same value.
	GetOrCreateSecret(ctx context.Context, name string, fresh []byte) ([]byte, error)
	// AddView stores v (its ID is ignored) and returns its ID. A missing
	// deck, a version the deck does not have, or a UserID of no user
	// returns ErrNotFound.
	AddView(ctx context.Context, v View) (id int64, err error)
	// ViewStats counts the deck's views that pass filter: all of them, and
	// by local day (ViewedAt plus offset, as a date) those viewed at or
	// after since; and lists the latest StatsRecent of them with their
	// viewers' usernames. A missing deck has no views.
	ViewStats(ctx context.Context, deckID string, filter ViewFilter, since time.Time, offset time.Duration) (ViewCounts, error)
}

// maxSlidesBytes caps slides.md; a variable so tests can lower it.
var maxSlidesBytes int64 = 10 << 20

// Service publishes decks and finds them for their owner.
type Service struct {
	repo  Repository
	files Files
	now   func() time.Time
	log   *slog.Logger
	// publishing makes the move of the files and the switch of the row one
	// step, so two publishes of the same name cannot interleave.
	publishing sync.Mutex
}

// New returns a Service that keeps rows in repo and deck files in files,
// and reads the time from now.
func New(repo Repository, files Files, now func() time.Time, log *slog.Logger) *Service {
	return &Service{repo: repo, files: files, now: now, log: log}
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

// NewUpload starts an upload in a fresh stage on the local disk (see
// Files).
func (s *Service) NewUpload() (*Upload, error) {
	stage, err := s.files.NewStage()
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
// adds a new version, whose files sit beside those of the earlier ones,
// which stay. slides.md is kept byte for byte. Without slides.md it gives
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
		Tags:      Tags(u.md),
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
	if err := s.files.Install(ctx, u.stage, d.ID, d.ContentID); err != nil {
		return Deck{}, false, err
	}
	stored, err := s.repo.UpsertDeck(ctx, d, IndexBody(u.md))
	if err != nil {
		// Even when ctx has ended, which may be why the row failed.
		return Deck{}, false, errors.Join(err, s.files.RemoveContent(context.WithoutCancel(ctx), d.ID, d.ContentID))
	}
	return stored, stored.Version == 1, nil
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

// List returns the decks the viewer may see (see ViewerOf), the latest
// updated first.
func (s *Service) List(ctx context.Context, viewer Viewer) ([]Deck, error) {
	return s.repo.ListVisibleDecks(ctx, viewer)
}

// SearchHit is a deck found by Repository.SearchDecks, with the text of its
// slides.md that was searched.
type SearchHit struct {
	Deck
	Body string
}

// Result is a deck found by Search, with the text around the first match
// in its slides.md ("" when the match is only in the title or the tags, or
// there are no terms).
type Result struct {
	Deck
	Snippet string
}

// Search returns the decks the viewer may see in which every word of q occurs (see
// ParseQuery), ASCII case ignored, in the title, slides.md or the tags, and
// that have the tag when tag is not blank. Decks whose title matches come
// first, then the latest updated. With no words and no tag it is the List.
func (s *Service) Search(ctx context.Context, viewer Viewer, q, tag string) ([]Result, error) {
	terms := ParseQuery(q)
	hits, err := s.repo.SearchDecks(ctx, viewer, terms, normalizeTag(tag))
	if err != nil {
		return nil, err
	}
	results := make([]Result, len(hits))
	for i, h := range hits {
		results[i] = Result{Deck: h.Deck, Snippet: Snippet(h.Body, terms)}
	}
	return results, nil
}

// Get returns the deck with the id when the viewer may see it
// (Deck.VisibleTo), and ErrNotFound both when there is no such deck and
// when the viewer may not see it.
func (s *Service) Get(ctx context.Context, viewer Viewer, id string) (Deck, error) {
	d, err := s.repo.GetDeck(ctx, id)
	if err != nil {
		return Deck{}, err
	}
	if !d.VisibleTo(viewer) {
		return Deck{}, ErrNotFound
	}
	return d, nil
}

// Versions returns the versions of the deck with the id, the newest first,
// when the viewer may see the deck (see Get), and ErrNotFound otherwise.
func (s *Service) Versions(ctx context.Context, viewer Viewer, deckID string) ([]Version, error) {
	if _, err := s.Get(ctx, viewer, deckID); err != nil {
		return nil, err
	}
	return s.repo.ListVersions(ctx, deckID)
}

// Version returns version n of the deck with the id when the viewer may
// see the deck (see Get). A hidden deck, a missing deck and a missing
// version all give ErrNotFound.
func (s *Service) Version(ctx context.Context, viewer Viewer, deckID string, n int) (Version, error) {
	if _, err := s.Get(ctx, viewer, deckID); err != nil {
		return Version{}, err
	}
	return s.repo.GetVersion(ctx, deckID, n)
}

// Rollback brings back version n of the actor's deck by adding a new
// version, published by the actor now, that points at n's files and has its
// title; its tags and searchable text are read from n's slides.md. No file
// is copied, changed or removed. Only the owner may roll back; anyone else
// gets ErrNotFound, as for a missing deck. A version the deck does not have
// gives ErrInvalidVersion. It returns the deck pointing at the new version.
func (s *Service) Rollback(ctx context.Context, actor identity.User, deckID string, n int) (Deck, error) {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	d, err := s.owned(ctx, actor, deckID)
	if err != nil {
		return Deck{}, err
	}
	v, err := s.repo.GetVersion(ctx, d.ID, n)
	if errors.Is(err, ErrNotFound) {
		return Deck{}, ErrInvalidVersion
	}
	if err != nil {
		return Deck{}, err
	}
	md, err := s.files.ReadSlides(ctx, d.ID, v.ContentID)
	if err != nil {
		return Deck{}, err
	}
	return s.repo.AddVersion(ctx, d.ID, Version{
		ContentID:    v.ContentID,
		Title:        v.Title,
		Tags:         Tags(md),
		PublishedBy:  actor.ID,
		PublishedAt:  s.now(),
		RestoredFrom: v.Number,
	}, IndexBody(md))
}

// Reindex gives the decks published before the search index existed
// their tags and searchable text, read from their slides.md. A deck whose
// slides.md cannot be read is logged and left out. It returns how many decks
// it indexed. Run it before serving, like Sweep.
func (s *Service) Reindex(ctx context.Context) (int, error) {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	list, err := s.repo.UnindexedDecks(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		md, err := s.files.ReadSlides(ctx, d.ID, d.ContentID)
		if err != nil {
			s.log.Error("read slides.md to index", "deck", d.ID, "err", err)
			continue
		}
		if err := s.repo.IndexDeck(ctx, d.ID, d.ContentID, Tags(md), IndexBody(md)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Sweep removes the files no version of a deck points at: uploads cut off
// by a crash, files a failed removal left (a deleted deck's too), and the
// decks of deleted users.
// It returns how many it removed (see Files.Sweep). Run it before
// serving, while no publish is writing.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	keep, err := s.repo.ContentIDs(ctx)
	if err != nil {
		return 0, err
	}
	return s.files.Sweep(ctx, keep)
}

// Delete removes the actor's deck: its rows (versions, share links, views,
// groups and search text go with it), then its files. Only the owner may
// delete; anyone else, an admin too, gets ErrNotFound, as for a missing
// deck. The deck is unreachable once its rows are gone, so a failure to
// remove its files is only logged, and the startup Sweep removes what it
// left. It cannot be undone.
func (s *Service) Delete(ctx context.Context, actor identity.User, id string) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	d, err := s.owned(ctx, actor, id)
	if err != nil {
		return err
	}
	versions, err := s.repo.ListVersions(ctx, d.ID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteDeck(ctx, d.ID); err != nil {
		return err
	}
	// The rows are gone, every version under the id with them, and the
	// files of a deck sit under its id, so no version names them now. From
	// here on nothing fails the delete. Versions brought back by a rollback
	// share their content, which is removed once.
	ctx = context.WithoutCancel(ctx)
	var done []string
	var errs []error
	for _, v := range versions {
		if slices.Contains(done, v.ContentID) {
			continue
		}
		done = append(done, v.ContentID)
		errs = append(errs, s.files.RemoveContent(ctx, d.ID, v.ContentID))
	}
	if err := errors.Join(errs...); err != nil {
		s.log.Error("remove deleted deck's files", "deck", d.ID, "err", err)
	}
	return nil
}
