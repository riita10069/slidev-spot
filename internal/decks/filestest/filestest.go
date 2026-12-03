// Package filestest checks that a decks.Files keeps the promises Service
// and the decks origin rely on, whichever store keeps the files.
package filestest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
)

// Contract runs the checks on fresh Files from newFiles, one per subtest.
func Contract(t *testing.T, newFiles func(t *testing.T) decks.Files) {
	ctx := context.Background()
	slides := []byte("---\ntitle: Contract\n---\n\n# Hello\n\n---\n\n# Bye 👋\r\n")
	index := []byte("<!doctype html><title>Contract</title>")
	app := bytes.Repeat([]byte("console.log(1);\n"), 4096)

	// stage writes a finished upload into a new stage.
	stage := func(t *testing.T, f decks.Files) string {
		t.Helper()
		dir, err := f.NewStage()
		if err != nil {
			t.Fatalf("NewStage() error = %v", err)
		}
		write(t, filepath.Join(dir, "slides.md"), slides)
		write(t, filepath.Join(dir, "dist", "index.html"), index)
		write(t, filepath.Join(dir, "dist", "assets", "app.js"), app)
		return dir
	}
	install := func(t *testing.T, f decks.Files, deckID, contentID string) {
		t.Helper()
		if err := f.Install(ctx, stage(t, f), deckID, contentID); err != nil {
			t.Fatalf("Install(%s, %s) error = %v", deckID, contentID, err)
		}
	}
	// present reports whether the content's slides.md can be read.
	present := func(t *testing.T, f decks.Files, deckID, contentID string) bool {
		t.Helper()
		_, err := f.ReadSlides(ctx, deckID, contentID)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("ReadSlides(%s, %s) error = %v", deckID, contentID, err)
		}
		return err == nil
	}

	t.Run("install then read is byte for byte", func(t *testing.T) {
		f := newFiles(t)
		dir := stage(t, f)
		if err := f.Install(ctx, dir, "aaaaaaaaaaaaaaaa", "c1"); err != nil {
			t.Fatalf("Install() error = %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the stage is left after Install: %v", err)
		}
		md, err := f.ReadSlides(ctx, "aaaaaaaaaaaaaaaa", "c1")
		if err != nil || !bytes.Equal(md, slides) {
			t.Errorf("ReadSlides() = %q, %v, want %q", md, err, slides)
		}
		for name, want := range map[string][]byte{"index.html": index, "assets/app.js": app} {
			r, err := f.Open(ctx, "aaaaaaaaaaaaaaaa", "c1", name)
			if err != nil {
				t.Fatalf("Open(%s) error = %v", name, err)
			}
			got, err := io.ReadAll(r)
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("Open(%s) reads %d bytes, %v; want %d bytes", name, len(got), err, len(want))
			}
			// http.ServeContent seeks for the size and for ranges.
			if n, err := r.Seek(-4, io.SeekEnd); err != nil || n != int64(len(want)-4) {
				t.Errorf("Open(%s).Seek(-4, end) = %d, %v", name, n, err)
			}
			tail, _ := io.ReadAll(r)
			if !bytes.Equal(tail, want[len(want)-4:]) {
				t.Errorf("Open(%s) after Seek reads %q", name, tail)
			}
			if err := r.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		}
	})

	t.Run("a missing name and a directory are not found", func(t *testing.T) {
		f := newFiles(t)
		install(t, f, "aaaaaaaaaaaaaaaa", "c1")
		for _, c := range []struct{ deck, content, name string }{
			{"aaaaaaaaaaaaaaaa", "c1", "missing.js"},
			{"aaaaaaaaaaaaaaaa", "c1", "assets"},
			{"aaaaaaaaaaaaaaaa", "c1", "assets/missing.js"},
			{"aaaaaaaaaaaaaaaa", "c1", "index.html/x.js"},
			{"aaaaaaaaaaaaaaaa", "c1", strings.Repeat("x", 300) + ".js"},
			{"aaaaaaaaaaaaaaaa", "c1", "assets/\xff.js"},
			{"aaaaaaaaaaaaaaaa", "c2", "index.html"},
			{"bbbbbbbbbbbbbbbb", "c1", "index.html"},
		} {
			r, err := f.Open(ctx, c.deck, c.content, c.name)
			if err == nil {
				r.Close()
			}
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Open(%s, %s, %s) error = %v, want fs.ErrNotExist", c.deck, c.content, c.name, err)
			}
		}
		if _, err := f.ReadSlides(ctx, "bbbbbbbbbbbbbbbb", "c1"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadSlides() of a missing content error = %v, want fs.ErrNotExist", err)
		}
	})

	t.Run("sweep removes unkept content and stages and counts them", func(t *testing.T) {
		f := newFiles(t)
		if n, err := f.Sweep(ctx, nil); n != 0 || err != nil {
			t.Fatalf("Sweep() of nothing = %d, %v, want 0, nil", n, err)
		}
		install(t, f, "aaaaaaaaaaaaaaaa", "c1")
		install(t, f, "aaaaaaaaaaaaaaaa", "c2")
		install(t, f, "bbbbbbbbbbbbbbbb", "c1")
		left := stage(t, f)
		n, err := f.Sweep(ctx, map[string][]string{"aaaaaaaaaaaaaaaa": {"c1"}})
		if n != 3 || err != nil {
			t.Errorf("Sweep() = %d, %v, want 3 (a/c2, b/c1 and the stage), nil", n, err)
		}
		if !present(t, f, "aaaaaaaaaaaaaaaa", "c1") {
			t.Error("the kept content went")
		}
		if present(t, f, "aaaaaaaaaaaaaaaa", "c2") || present(t, f, "bbbbbbbbbbbbbbbb", "c1") {
			t.Error("an unkept content is left")
		}
		if _, err := os.Stat(left); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the stage is left: %v", err)
		}
		if n, err := f.Sweep(ctx, map[string][]string{"aaaaaaaaaaaaaaaa": {"c1"}}); n != 0 || err != nil {
			t.Errorf("Sweep() again = %d, %v, want 0, nil", n, err)
		}
	})

	t.Run("remove content", func(t *testing.T) {
		f := newFiles(t)
		install(t, f, "aaaaaaaaaaaaaaaa", "c1")
		install(t, f, "aaaaaaaaaaaaaaaa", "c2")
		if err := f.RemoveContent(ctx, "aaaaaaaaaaaaaaaa", "c2"); err != nil {
			t.Fatalf("RemoveContent() error = %v", err)
		}
		if present(t, f, "aaaaaaaaaaaaaaaa", "c2") {
			t.Error("the removed content is left")
		}
		r, err := f.Open(ctx, "aaaaaaaaaaaaaaaa", "c2", "index.html")
		if err == nil {
			r.Close()
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open() of the removed content error = %v, want fs.ErrNotExist", err)
		}
		if !present(t, f, "aaaaaaaaaaaaaaaa", "c1") {
			t.Error("the deck's other content went")
		}
		if err := f.RemoveContent(ctx, "aaaaaaaaaaaaaaaa", "c1"); err != nil {
			t.Fatalf("RemoveContent() of the last content error = %v", err)
		}
		// The content can be installed again, as a new publish would.
		install(t, f, "aaaaaaaaaaaaaaaa", "c1")
		if !present(t, f, "aaaaaaaaaaaaaaaa", "c1") {
			t.Error("the reinstalled content is missing")
		}
	})

	t.Run("ping", func(t *testing.T) {
		if err := newFiles(t).Ping(ctx); err != nil {
			t.Errorf("Ping() error = %v", err)
		}
	})
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
