package decks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// stagingDir is where uploads are written before they become a deck's
// content. It sits inside the decks directory, so moving an upload into
// place is a rename on one filesystem.
const stagingDir = ".staging"

// Storage is the Files on the volume. It lays the deck files out under
// DATA_DIR/decks:
//
//	<deckID>/<contentID>/slides.md
//	<deckID>/<contentID>/dist/...
//	.staging/<random>/              uploads being written
type Storage struct {
	root string
}

// NewStorage returns the storage under dataDir/decks. Nothing is created
// until the first upload.
func NewStorage(dataDir string) *Storage {
	return &Storage{root: filepath.Join(dataDir, "decks")}
}

// ContentDir is the directory of one version of a deck's files.
func (s *Storage) ContentDir(deckID, contentID string) string {
	return filepath.Join(s.root, deckID, contentID)
}

var _ Files = (*Storage)(nil)

// NewStage makes a fresh, empty directory for an upload.
func (s *Storage) NewStage() (string, error) {
	dir := filepath.Join(s.root, stagingDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stage := filepath.Join(dir, newID())
	return stage, os.Mkdir(stage, 0o755)
}

// Install moves a complete stage into place as the deck's content: one
// rename, as the stage is on the same filesystem.
func (s *Storage) Install(_ context.Context, stage, deckID, contentID string) error {
	if err := os.MkdirAll(filepath.Join(s.root, deckID), 0o755); err != nil {
		return err
	}
	if err := os.Rename(stage, s.ContentDir(deckID, contentID)); err != nil {
		// Fails, as intended, when the deck has other content.
		os.Remove(filepath.Join(s.root, deckID))
		return err
	}
	return nil
}

// RemoveContent removes one version of a deck's files, and the deck's
// directory when nothing else is left in it.
func (s *Storage) RemoveContent(_ context.Context, deckID, contentID string) error {
	if err := os.RemoveAll(s.ContentDir(deckID, contentID)); err != nil {
		return err
	}
	// Fails, as intended, while the directory still holds another version.
	os.Remove(filepath.Join(s.root, deckID))
	return nil
}

// ReadSlides reads the content's slides.md.
func (s *Storage) ReadSlides(_ context.Context, deckID, contentID string) ([]byte, error) {
	return os.ReadFile(filepath.Join(s.ContentDir(deckID, contentID), "slides.md"))
}

// Open opens name through an os.Root of the content's dist, so no name
// reaches outside it.
func (s *Storage) Open(_ context.Context, deckID, contentID, name string) (io.ReadSeekCloser, error) {
	root, err := os.OpenRoot(filepath.Join(s.ContentDir(deckID, contentID), "dist"))
	if err != nil {
		return nil, err
	}
	defer root.Close() // files opened through it stay open
	f, err := root.Open(name)
	if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ENAMETOOLONG) {
		// A name through a file (index.html/x), or too long to be one.
		return nil, &fs.PathError{Op: "open", Path: name, Err: fmt.Errorf("%w: %w", fs.ErrNotExist, err)}
	}
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: fmt.Errorf("not a regular file: %w", fs.ErrNotExist)}
	}
	return f, nil
}

// Sweep removes every upload left in staging and every deck or content
// directory that keep does not name, and returns how many directories it
// removed.
func (s *Storage) Sweep(_ context.Context, keep map[string][]string) (int, error) {
	decks, err := os.ReadDir(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	var errs []error
	remove := func(path string) {
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, err)
			return
		}
		removed++
	}
	for _, d := range decks {
		dir := filepath.Join(s.root, d.Name())
		if d.Name() == stagingDir {
			stages, err := os.ReadDir(dir)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			for _, st := range stages {
				remove(filepath.Join(dir, st.Name()))
			}
			continue
		}
		contentIDs, ok := keep[d.Name()]
		if !ok {
			remove(dir)
			continue
		}
		contents, err := os.ReadDir(dir)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, c := range contents {
			if !slices.Contains(contentIDs, c.Name()) {
				remove(filepath.Join(dir, c.Name()))
			}
		}
	}
	return removed, errors.Join(errs...)
}

// Ping checks that DATA_DIR/decks, when there is one yet, can be read.
func (s *Storage) Ping(context.Context) error {
	if _, err := os.Stat(s.root); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
