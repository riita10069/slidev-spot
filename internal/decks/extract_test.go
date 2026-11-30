package decks

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const index = "<!doctype html><title>deck</title>"

// files returns every file under dir as slash path -> contents, and every
// directory with a "/" suffix and no contents.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			got[rel+"/"] = ""
			return nil
		}
		if !d.Type().IsRegular() {
			t.Errorf("%s is not a regular file", rel)
		}
		b, err := os.ReadFile(p)
		got[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestExtract(t *testing.T) {
	bin := make([]byte, 300_000)
	rand.Read(bin)
	// What `tar -czf - -C dist .` writes: "./", then "./"-prefixed paths.
	archive := tgz(t,
		entry{Name: "./", Typeflag: tar.TypeDir},
		entry{Name: "./index.html", Body: index},
		entry{Name: "./assets/", Typeflag: tar.TypeDir},
		entry{Name: "./assets/app.js", Body: "console.log(1)"},
		entry{Name: "./assets/font.woff2", Body: string(bin)},
		entry{Name: "./empty/", Typeflag: tar.TypeDir},
		entry{Name: "deep/a/b/画像.png", Body: string(bin[:1000])}, // parents not listed
		entry{Name: "./zero.txt", Body: ""},
	)
	dir := filepath.Join(t.TempDir(), "dist")
	if err := Extract(bytes.NewReader(archive), dir); err != nil {
		t.Fatalf("Extract() error = %v", err)
	}
	want := map[string]string{
		"index.html":        index,
		"assets/":           "",
		"assets/app.js":     "console.log(1)",
		"assets/font.woff2": string(bin),
		"empty/":            "",
		"deep/":             "",
		"deep/a/":           "",
		"deep/a/b/":         "",
		"deep/a/b/画像.png":   string(bin[:1000]),
		"zero.txt":          "",
	}
	got := files(t, dir)
	for name, body := range want {
		if g, ok := got[name]; !ok || g != body {
			t.Errorf("%s: present %v, %d bytes, want %d bytes identical", name, ok, len(g), len(body))
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected %s", name)
		}
	}
}

// TestExtractRefuses is SC-009: every unsafe archive is refused and nothing
// is written outside the directory.
func TestExtractRefuses(t *testing.T) {
	ok := entry{Name: "index.html", Body: index}
	for _, tt := range []struct {
		name    string
		entries []entry
		want    error
	}{
		{"dot dot", []entry{ok, {Name: "../escape.txt", Body: "x"}}, ErrInvalidArchive},
		{"dot dot inside", []entry{ok, {Name: "assets/../../escape.txt", Body: "x"}}, ErrInvalidArchive},
		{"dot dot dir", []entry{ok, {Name: "../", Typeflag: tar.TypeDir}}, ErrInvalidArchive},
		{"dot dot after dot slash", []entry{ok, {Name: "./../escape.txt", Body: "x"}}, ErrInvalidArchive},
		{"absolute after dot slash", []entry{ok, {Name: ".//escape.txt", Body: "x"}}, ErrInvalidArchive},
		{"absolute", []entry{ok, {Name: "/tmp/escape.txt", Body: "x"}}, ErrInvalidArchive},
		{"backslash", []entry{ok, {Name: `..\escape.txt`, Body: "x"}}, ErrInvalidArchive},
		{"double slash", []entry{ok, {Name: "a//b", Body: "x"}}, ErrInvalidArchive},
		{"symlink", []entry{ok, {Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}}, ErrInvalidArchive},
		{"symlink then write through it", []entry{ok, {Name: "up", Typeflag: tar.TypeSymlink, Linkname: ".."}, {Name: "up/escape.txt", Body: "x"}}, ErrInvalidArchive},
		{"hardlink", []entry{ok, {Name: "hard", Typeflag: tar.TypeLink, Linkname: "index.html"}}, ErrInvalidArchive},
		{"fifo", []entry{ok, {Name: "fifo", Typeflag: tar.TypeFifo}}, ErrInvalidArchive},
		{"char device", []entry{ok, {Name: "dev", Typeflag: tar.TypeChar}}, ErrInvalidArchive},
		{"duplicate", []entry{ok, {Name: "./index.html", Body: "again"}}, ErrInvalidArchive},
		{"duplicate dir", []entry{ok, {Name: "a/", Typeflag: tar.TypeDir}, {Name: "./a", Typeflag: tar.TypeDir}}, ErrInvalidArchive},
		{"file over implicit dir", []entry{ok, {Name: "a/b.js", Body: "x"}, {Name: "a", Body: "x"}}, ErrInvalidArchive},
		{"name too long", []entry{ok, {Name: strings.Repeat("n", 256), Body: "x"}}, ErrInvalidArchive},
		{"path too long", []entry{ok, {Name: strings.Repeat("d/", 2049) + "f", Body: "x"}}, ErrInvalidArchive},
		{"dot as a file", []entry{ok, {Name: ".", Body: "x"}}, ErrInvalidArchive},
		{"no index", []entry{{Name: "assets/app.js", Body: "x"}}, ErrMissingIndex},
		{"index not at root", []entry{{Name: "dist/index.html", Body: index}}, ErrMissingIndex},
		{"index is a dir", []entry{{Name: "index.html/", Typeflag: tar.TypeDir}}, ErrMissingIndex},
		{"empty", nil, ErrMissingIndex},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			err := Extract(bytes.NewReader(tgz(t, tt.entries...)), filepath.Join(parent, "dist"))
			if !errors.Is(err, tt.want) {
				t.Fatalf("Extract() error = %v, want %v", err, tt.want)
			}
			// Only the dist directory itself is in the parent.
			entries, _ := os.ReadDir(parent)
			if len(entries) != 1 || entries[0].Name() != "dist" {
				t.Errorf("parent holds %v", entries)
			}
			for name := range files(t, filepath.Join(parent, "dist")) {
				if name == "escape.txt" || name == "link" || name == "hard" || name == "up" {
					t.Errorf("%s was written", name)
				}
			}
		})
	}
}

func TestExtractTooLarge(t *testing.T) {
	old := maxDistBytes
	maxDistBytes = 1000
	t.Cleanup(func() { maxDistBytes = old })

	exact := tgz(t, entry{Name: "index.html", Body: string(make([]byte, 600))}, entry{Name: "b", Body: string(make([]byte, 400))})
	if err := Extract(bytes.NewReader(exact), filepath.Join(t.TempDir(), "dist")); err != nil {
		t.Errorf("Extract() at the limit error = %v", err)
	}
	over := tgz(t, entry{Name: "index.html", Body: string(make([]byte, 600))}, entry{Name: "b", Body: string(make([]byte, 401))})
	dir := filepath.Join(t.TempDir(), "dist")
	if err := Extract(bytes.NewReader(over), dir); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Extract() over the limit error = %v, want ErrTooLarge", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file over the limit was written: %v", err)
	}
	if ErrTooLarge.Code() != "too_large" {
		t.Errorf("code %q", ErrTooLarge.Code())
	}
}

func TestExtractTooManyEntries(t *testing.T) {
	old := maxDistEntries
	maxDistEntries = 3
	t.Cleanup(func() { maxDistEntries = old })
	archive := tgz(t, entry{Name: "index.html", Body: index}, entry{Name: "a"}, entry{Name: "b"}, entry{Name: "c"})
	if err := Extract(bytes.NewReader(archive), filepath.Join(t.TempDir(), "dist")); !errors.Is(err, ErrTooLarge) {
		t.Errorf("Extract() error = %v, want ErrTooLarge", err)
	}

	// Parent directories count too, listed or not.
	maxDistEntries = 4
	for _, tt := range []struct {
		name    string
		entries []entry
		ok      bool
	}{
		{"deep dir", []entry{{Name: "index.html", Body: index}, {Name: "a/b/c/d/", Typeflag: tar.TypeDir}}, false},
		{"deep file", []entry{{Name: "a/b/c/d.js"}, {Name: "index.html", Body: index}}, false},
		{"listed and implied dirs counted once", []entry{{Name: "a/", Typeflag: tar.TypeDir}, {Name: "a/b/x.js"}, {Name: "./a/b/", Typeflag: tar.TypeDir}, {Name: "index.html", Body: index}}, true},
	} {
		err := Extract(bytes.NewReader(tgz(t, tt.entries...)), filepath.Join(t.TempDir(), "dist"))
		if tt.ok && err != nil {
			t.Errorf("%s: Extract() error = %v", tt.name, err)
		}
		if !tt.ok && !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: Extract() error = %v, want ErrTooLarge", tt.name, err)
		}
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestExtractBadData(t *testing.T) {
	body := make([]byte, 100_000)
	rand.Read(body) // so the archive stays large
	good := tgz(t, entry{Name: "index.html", Body: string(body)})
	// A plain tar, not gzip.
	var plain bytes.Buffer
	zr, _ := gzip.NewReader(bytes.NewReader(good))
	io.Copy(&plain, zr)

	readErr := errors.New("connection reset")
	for _, tt := range []struct {
		name string
		r    io.Reader
	}{
		{"not gzip", bytes.NewReader([]byte("hello, not an archive"))},
		{"plain tar", bytes.NewReader(plain.Bytes())},
		{"cut off", bytes.NewReader(good[:len(good)/2])},
		{"reader fails", io.MultiReader(bytes.NewReader(good[:len(good)/2]), failingReader{readErr})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := Extract(tt.r, filepath.Join(t.TempDir(), "dist"))
			if !errors.Is(err, ErrInvalidArchive) {
				t.Fatalf("Extract() error = %v, want ErrInvalidArchive", err)
			}
			if tt.name == "reader fails" && !errors.Is(err, readErr) {
				t.Errorf("the reader's error is lost: %v", err)
			}
		})
	}
}

func TestExtractNeedsNewDir(t *testing.T) {
	dir := t.TempDir() // exists already
	if err := Extract(bytes.NewReader(tgz(t, entry{Name: "index.html", Body: index})), dir); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Extract() into an existing dir error = %v", err)
	}
}

func TestEntryPath(t *testing.T) {
	for _, tt := range []struct {
		in, want string
		ok       bool
	}{
		{strings.Repeat("n", 255), strings.Repeat("n", 255), true},
		{"a/" + strings.Repeat("n", 255) + "/b", "a/" + strings.Repeat("n", 255) + "/b", true},
		{"a/" + strings.Repeat("n", 256) + "/b", "", false},
		{strings.Repeat("d/", 2047) + "ab", strings.Repeat("d/", 2047) + "ab", true}, // 4096 bytes
		{strings.Repeat("d/", 2047) + "abc", "", false},                              // 4097 bytes
		{".//a", "", false}, {"//a", "", false},
		{"./", "", true}, {".", "", true}, {"././a", "a", true}, {"a/b/", "a/b", true},
		{"..", "", false}, {"a/..", "", false}, {"a/./b", "", false}, {"/a", "", false},
		// archive/tar cannot write these, so they are checked here.
		{"a\x00b", "", false}, {`a\b`, "", false},
	} {
		got, ok := entryPath(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("entryPath(%q) = %q, %v", tt.in, got, ok)
		}
	}
}
