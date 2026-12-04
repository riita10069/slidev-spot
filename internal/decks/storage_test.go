package decks

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallFailureLeavesNoDeckDir(t *testing.T) {
	s := NewStorage(t.TempDir())
	stage, err := s.NewStage()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "slides.md"), []byte("# x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A stage cannot be renamed over a non-empty directory, and the deck
	// directory must not be removed while it holds other content.
	busy := s.ContentDir("bbbbbbbbbbbbbbbb", "c1")
	if err := os.MkdirAll(filepath.Join(busy, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Install(context.Background(), stage, "bbbbbbbbbbbbbbbb", "c1"); err == nil {
		t.Fatal("install() over a non-empty dir succeeded")
	}
	if _, err := os.Stat(busy); err != nil {
		t.Errorf("the deck's other content went: %v", err)
	}

	// For a new deck, a failed rename leaves no empty deck directory. The
	// stage is gone here, so the rename fails.
	os.RemoveAll(stage)
	if err := s.Install(context.Background(), stage, "aaaaaaaaaaaaaaaa", "c1"); err == nil {
		t.Fatal("install() of a missing stage succeeded")
	}
	if _, err := os.Stat(filepath.Join(s.root, "aaaaaaaaaaaaaaaa")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the new deck dir is left: %v", err)
	}
}
