package decks

import (
	"context"
	"io"
)

// Files keeps the files of every deck version: its slides.md and the dist
// of its built SPA, under <deckID>/<contentID>. Storage, on the volume, is
// one; Service and the decks origin use no other part of it.
//
// An upload is written into a stage before it becomes a version's files.
// Whichever Files keeps the versions, stages are on the local disk, under
// DATA_DIR/decks/.staging: NewStage makes one there, and Install takes it.
type Files interface {
	// NewStage makes a fresh, empty directory on the local disk for one
	// upload to be written into: slides.md and dist/.
	NewStage() (string, error)
	// Install makes the finished stage the files of the deck's content;
	// the stage is gone afterwards. It fails when the content already has
	// files.
	Install(ctx context.Context, stage, deckID, contentID string) error
	// RemoveContent removes the files of one content. A failed publish
	// removes its own new files this way, and Service.Delete the files of
	// a deleted deck; no other stored version's files are removed.
	RemoveContent(ctx context.Context, deckID, contentID string) error
	// ReadSlides returns the content's slides.md byte for byte, or an
	// fs.ErrNotExist error when there is none.
	ReadSlides(ctx context.Context, deckID, contentID string) ([]byte, error)
	// Open opens the file of the clean, slash-separated name (no leading
	// slash) in the content's dist. A name of no file, or of anything that
	// is not a regular file (a directory), gives an fs.ErrNotExist error.
	Open(ctx context.Context, deckID, contentID, name string) (io.ReadSeekCloser, error)
	// Sweep removes every stage and the files of every content that keep
	// (deck ID -> the content IDs of its versions) does not name, and
	// returns how many it removed. It must not run while an upload is
	// being written.
	Sweep(ctx context.Context, keep map[string][]string) (int, error)
	// Ping checks that the files can be reached.
	Ping(ctx context.Context) error
}
