package decks_test

import (
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/decks/filestest"
)

func TestStorageFilesContract(t *testing.T) {
	filestest.Contract(t, func(t *testing.T) decks.Files { return decks.NewStorage(t.TempDir()) })
}
