package decks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// stagingDir is where uploads are written before they become a deck's
// content. It sits inside the decks directory, so moving an upload into
// place is a rename on one filesystem.
const stagingDir = ".staging"

// Storage lays the deck files out under DATA_DIR/decks:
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

// newStage makes a fresh, empty directory for an upload.
func (s *Storage) newStage() (string, error) {
	dir := filepath.Join(s.root, stagingDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stage := filepath.Join(dir, newID())
	return stage, os.Mkdir(stage, 0o755)
}

// install moves a complete stage into place as the deck's content.
func (s *Storage) install(stage, deckID, contentID string) error {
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

// removeContent removes one version of a deck's files, and the deck's
// directory when nothing else is left in it. Only a failed publish removes
// its own new files this way; a stored version's files are never removed.
func (s *Storage) removeContent(deckID, contentID string) error {
	if err := os.RemoveAll(s.ContentDir(deckID, contentID)); err != nil {
		return err
	}
	// Fails, as intended, while the directory still holds another version.
	os.Remove(filepath.Join(s.root, deckID))
	return nil
}

// sweep removes every upload left in staging and every deck or content
// directory that keep (deck ID -> the content IDs of its versions) does not
// name, and returns how many directories it removed. It must not run while
// an upload is being written.
func (s *Storage) sweep(keep map[string][]string) (int, error) {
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
