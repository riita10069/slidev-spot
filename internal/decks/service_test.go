package decks_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

type fixture struct {
	ctx     context.Context
	dir     string
	store   *sqlite.Store
	storage *decks.Storage
	svc     *decks.Service
	now     time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{ctx: context.Background(), dir: t.TempDir(), now: time.UnixMilli(1_780_000_000_000).UTC()}
	s, err := sqlite.Open(f.ctx, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.store = s
	f.storage = decks.NewStorage(f.dir)
	f.svc = decks.New(s, f.storage, func() time.Time { return f.now }, slog.New(slog.DiscardHandler))
	return f
}

func (f *fixture) user(t *testing.T, name string) identity.User {
	t.Helper()
	u, err := f.store.CreateUser(f.ctx, name, identity.RoleUser, "x")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// publish runs one whole upload, skipping a nil slides or dist.
func publish(ctx context.Context, svc *decks.Service, actor identity.User, name string, slides, dist io.Reader) (decks.Deck, bool, error) {
	u, err := svc.NewUpload()
	if err != nil {
		return decks.Deck{}, false, err
	}
	defer u.Close()
	if slides != nil {
		if err := u.Slides(slides); err != nil {
			return decks.Deck{}, false, err
		}
	}
	if dist != nil {
		if err := u.Dist(dist); err != nil {
			return decks.Deck{}, false, err
		}
	}
	return u.Commit(ctx, actor, name)
}

func dist(t *testing.T, files ...decks.Entry) io.Reader {
	return bytes.NewReader(decks.TGZ(t, files...))
}

func (f *fixture) publish(t *testing.T, u identity.User, name, slides string, files ...decks.Entry) (decks.Deck, bool) {
	t.Helper()
	if len(files) == 0 {
		files = []decks.Entry{{Name: "index.html", Body: "<p>" + name}}
	}
	d, created, err := publish(f.ctx, f.svc, u, name, strings.NewReader(slides), dist(t, files...))
	if err != nil {
		t.Fatalf("Publish(%q) error = %v", name, err)
	}
	return d, created
}

// tree lists the paths under DATA_DIR/decks, relative and slash-separated.
func (f *fixture) tree(t *testing.T) []string {
	t.Helper()
	var got []string
	root := filepath.Join(f.dir, "decks")
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != root {
			rel, _ := filepath.Rel(root, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	return got
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestPublishKeepsBytes is SC-004: slides.md and random binary files come
// back byte for byte.
func TestPublishKeepsBytes(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bin := make([]byte, 1<<20)
	rand.Read(bin)
	small := make([]byte, 777)
	rand.Read(small)
	slides := "\uFEFF---\r\ntitle: 営業資料\r\n---\r\n\r\n# 一枚目\r\n\x00\xff trailing bytes kept"

	d, created := f.publish(t, alice, " 営業 ", slides,
		decks.Entry{Name: "./index.html", Body: "<html>"},
		decks.Entry{Name: "./assets/big.bin", Body: string(bin)},
		decks.Entry{Name: "./assets/small.bin", Body: string(small)},
	)
	if !created || d.Name != "営業" || d.Title != "営業資料" || d.OwnerID != alice.ID ||
		len(d.ID) != 16 || len(d.ContentID) != 16 || !d.CreatedAt.Equal(f.now) || !d.UpdatedAt.Equal(f.now) {
		t.Fatalf("Publish() = %+v, created %v", d, created)
	}
	content := f.storage.ContentDir(d.ID, d.ContentID)
	if got := read(t, filepath.Join(content, "slides.md")); string(got) != slides {
		t.Errorf("slides.md = %q", got)
	}
	if got := read(t, filepath.Join(content, "dist", "assets", "big.bin")); !bytes.Equal(got, bin) {
		t.Error("big.bin changed")
	}
	if got := read(t, filepath.Join(content, "dist", "assets", "small.bin")); !bytes.Equal(got, small) {
		t.Error("small.bin changed")
	}
	if got := read(t, filepath.Join(content, "dist", "index.html")); string(got) != "<html>" {
		t.Errorf("index.html = %q", got)
	}
	// The stage is gone.
	if stages, _ := os.ReadDir(filepath.Join(f.dir, "decks", ".staging")); len(stages) != 0 {
		t.Errorf("staging holds %v", stages)
	}
}

func TestRepublishKeepsID(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	first, _ := f.publish(t, alice, "pitch", "# First", decks.Entry{Name: "index.html", Body: "v1"}, decks.Entry{Name: "old.js", Body: "old"})
	other, _ := f.publish(t, bob, "pitch", "# Bob's")
	if other.ID == first.ID {
		t.Fatal("two owners got the same deck")
	}

	f.now = f.now.Add(time.Minute)
	second, created := f.publish(t, alice, "pitch", "# Second", decks.Entry{Name: "index.html", Body: "v2"})
	if created || second.ID != first.ID || second.ContentID == first.ContentID || second.Title != "Second" ||
		first.Version != 1 || second.Version != 2 ||
		!second.CreatedAt.Equal(first.CreatedAt) || !second.UpdatedAt.Equal(f.now) {
		t.Fatalf("republish = %+v, created %v; first %+v", second, created, first)
	}
	// Version 1 keeps its files as they were uploaded.
	old := f.storage.ContentDir(first.ID, first.ContentID)
	for path, want := range map[string]string{"slides.md": "# First", "dist/index.html": "v1", "dist/old.js": "old"} {
		if got := read(t, filepath.Join(old, filepath.FromSlash(path))); string(got) != want {
			t.Errorf("version 1 %s = %q, want %q", path, got, want)
		}
	}
	content := f.storage.ContentDir(second.ID, second.ContentID)
	if got := read(t, filepath.Join(content, "dist", "index.html")); string(got) != "v2" {
		t.Errorf("index.html = %q", got)
	}
	if _, err := os.Stat(filepath.Join(content, "dist", "old.js")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("old.js was carried over")
	}

	// A different case is a different name.
	upper, created := f.publish(t, alice, "Pitch", "# Upper")
	if !created || upper.ID == first.ID {
		t.Errorf("Pitch = %+v, created %v", upper, created)
	}
}

// Versions and Version show a deck's versions to whoever may see the deck,
// and nothing to anyone else.
func TestVersions(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	first, _ := f.publish(t, alice, "pitch", "---\ntags: [sales]\n---\n# First")
	f.now = f.now.Add(time.Minute)
	second, _ := f.publish(t, alice, "pitch", "# Second")

	list, err := f.svc.Versions(f.ctx, as(alice), first.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("Versions() = %+v, %v", list, err)
	}
	if v := list[0]; v.Number != 2 || v.ContentID != second.ContentID || v.Title != "Second" || len(v.Tags) != 0 ||
		v.PublishedBy != alice.ID || v.PublisherName != "alice" || !v.PublishedAt.Equal(f.now) || v.RestoredFrom != 0 {
		t.Errorf("Versions()[0] = %+v", v)
	}
	if v := list[1]; v.Number != 1 || v.ContentID != first.ContentID || v.Title != "First" ||
		!reflect.DeepEqual(v.Tags, []string{"sales"}) || !v.PublishedAt.Equal(first.UpdatedAt) {
		t.Errorf("Versions()[1] = %+v", v)
	}
	if v, err := f.svc.Version(f.ctx, as(alice), first.ID, 1); err != nil || !reflect.DeepEqual(v, list[1]) {
		t.Errorf("Version(1) = %+v, %v; want %+v", v, err, list[1])
	}

	// A hidden deck, a missing deck and a missing version are all missing.
	for name, call := range map[string]func() error{
		"Versions of a hidden deck": func() error { _, err := f.svc.Versions(f.ctx, as(bob), first.ID); return err },
		"Versions signed out":       func() error { _, err := f.svc.Versions(f.ctx, decks.Viewer{}, first.ID); return err },
		"Versions of a missing deck": func() error {
			_, err := f.svc.Versions(f.ctx, as(alice), "0123456789abcdef")
			return err
		},
		"Version of a hidden deck": func() error { _, err := f.svc.Version(f.ctx, as(bob), first.ID, 1); return err },
		"Version of a missing deck": func() error {
			_, err := f.svc.Version(f.ctx, as(alice), "0123456789abcdef", 1)
			return err
		},
		"a missing version": func() error { _, err := f.svc.Version(f.ctx, as(alice), first.ID, 3); return err },
	} {
		if err := call(); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("%s: error = %v, want ErrNotFound", name, err)
		}
	}
	if err := f.svc.SetVisibility(f.ctx, alice, first.ID, decks.VisibilitySignedIn, nil); err != nil {
		t.Fatal(err)
	}
	if list, err := f.svc.Versions(f.ctx, as(bob), first.ID); err != nil || len(list) != 2 {
		t.Errorf("Versions() for bob of a signed-in deck = %+v, %v", list, err)
	}
	if v, err := f.svc.Version(f.ctx, as(bob), first.ID, 1); err != nil || v.Title != "First" {
		t.Errorf("Version(1) for bob = %+v, %v", v, err)
	}
}

// A rollback adds a new version that points at the chosen version's files;
// no file is copied or touched, and search shows only the latest text.
func TestRollback(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	first, _ := f.publish(t, alice, "pitch", "---\ntags: [sales]\n---\n# First\n\nalpha plan", decks.Entry{Name: "index.html", Body: "<p>one"})
	f.now = f.now.Add(time.Minute)
	second, _ := f.publish(t, alice, "pitch", "# Second\n\nbeta plan", decks.Entry{Name: "index.html", Body: "<p>two"})
	if err := f.svc.SetVisibility(f.ctx, alice, first.ID, decks.VisibilitySignedIn, nil); err != nil {
		t.Fatal(err)
	}
	secondDir := f.storage.ContentDir(second.ID, second.ContentID)
	secondSlides, secondIndex := read(t, filepath.Join(secondDir, "slides.md")), read(t, filepath.Join(secondDir, "dist", "index.html"))
	treeBefore := f.tree(t)

	// Only the owner may roll back, even of a deck others may see.
	for name, tt := range map[string]struct {
		actor identity.User
		id    string
		n     int
		want  error
	}{
		"bob":            {bob, first.ID, 1, decks.ErrNotFound},
		"signed out":     {identity.User{}, first.ID, 1, decks.ErrNotFound},
		"a missing deck": {alice, "0123456789abcdef", 1, decks.ErrNotFound},
		"version 3":      {alice, first.ID, 3, decks.ErrInvalidVersion},
		"version 0":      {alice, first.ID, 0, decks.ErrInvalidVersion},
		"bob, version 3": {bob, first.ID, 3, decks.ErrNotFound},
	} {
		if d, err := f.svc.Rollback(f.ctx, tt.actor, tt.id, tt.n); !errors.Is(err, tt.want) {
			t.Errorf("%s: Rollback() = %+v, %v; want %v", name, d, err, tt.want)
		}
	}
	if d, _ := f.store.GetDeck(f.ctx, first.ID); d.Version != 2 || d.ContentID != second.ContentID {
		t.Fatalf("after refused rollbacks the deck is %+v", d)
	}

	f.now = f.now.Add(time.Minute)
	back, err := f.svc.Rollback(f.ctx, alice, first.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != first.ID || back.Version != 3 || back.ContentID != first.ContentID || back.Title != "First" ||
		!slices.Equal(back.Tags, []string{"sales"}) || !back.UpdatedAt.Equal(f.now) || !back.CreatedAt.Equal(first.CreatedAt) ||
		back.Visibility != decks.VisibilitySignedIn {
		t.Errorf("Rollback() = %+v", back)
	}
	if got, err := f.svc.Get(f.ctx, as(alice), first.ID); err != nil || got.ContentID != first.ContentID || got.Version != 3 {
		t.Errorf("Get() after rollback = %+v, %v; want version 3 of %s", got, err, first.ContentID)
	}

	list, err := f.svc.Versions(f.ctx, as(alice), first.ID)
	if err != nil || len(list) != 3 {
		t.Fatalf("Versions() = %+v, %v", list, err)
	}
	if v := list[0]; v.Number != 3 || v.ContentID != first.ContentID || v.Title != "First" || !slices.Equal(v.Tags, []string{"sales"}) ||
		v.PublishedBy != alice.ID || v.PublisherName != "alice" || !v.PublishedAt.Equal(f.now) || v.RestoredFrom != 1 {
		t.Errorf("Versions()[0] = %+v", v)
	}
	if v := list[1]; v.Number != 2 || v.ContentID != second.ContentID || v.RestoredFrom != 0 {
		t.Errorf("Versions()[1] = %+v", v)
	}
	if v := list[2]; v.Number != 1 || v.ContentID != first.ContentID || v.RestoredFrom != 0 {
		t.Errorf("Versions()[2] = %+v", v)
	}

	// No file was copied, changed or removed.
	if tree := f.tree(t); !slices.Equal(tree, treeBefore) {
		t.Errorf("files after rollback = %v, want %v", tree, treeBefore)
	}
	if !bytes.Equal(read(t, filepath.Join(secondDir, "slides.md")), secondSlides) ||
		!bytes.Equal(read(t, filepath.Join(secondDir, "dist", "index.html")), secondIndex) {
		t.Error("version 2's files changed")
	}

	// Search sees only the latest version's text, for bob too.
	for q, want := range map[string]int{"alpha": 1, "first": 1, "beta": 0, "second": 0, "plan": 1} {
		if got, _ := f.svc.Search(f.ctx, as(bob), q, ""); len(got) != want {
			t.Errorf("after rollback, Search(%q) = %v, want %d hits", q, resultIDs(got), want)
		}
	}
	if got, _ := f.svc.Search(f.ctx, as(alice), "", "sales"); !slices.Equal(resultIDs(got), []string{first.ID}) {
		t.Errorf("after rollback, tag sales = %v", resultIDs(got))
	}

	// The next publish comes after the rollback, and Sweep keeps every version.
	f.now = f.now.Add(time.Minute)
	if again, _ := f.publish(t, alice, "pitch", "# Fourth"); again.Version != 4 {
		t.Errorf("publish after rollback = version %d, want 4", again.Version)
	}
	if n, err := f.svc.Sweep(f.ctx); err != nil || n != 0 {
		t.Errorf("Sweep() = %d, %v; want nothing removed", n, err)
	}
}

func TestPublishRefuses(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	good := func() io.Reader { return dist(t, decks.Entry{Name: "index.html", Body: "x"}) }
	decks.SetMaxSlidesBytes(t, 100)
	for _, tt := range []struct {
		name         string
		deckName     string
		slides, dist io.Reader
		want         error
	}{
		{"bad name", " \t", strings.NewReader("# x"), good(), decks.ErrInvalidName},
		{"no slides", "a", nil, good(), decks.ErrMissingSlides},
		{"no dist", "a", strings.NewReader("# x"), nil, decks.ErrMissingIndex},
		{"slides too large", "a", strings.NewReader(strings.Repeat("x", 101)), good(), decks.ErrTooLarge},
		{"no index", "a", strings.NewReader("# x"), dist(t, decks.Entry{Name: "app.js"}), decks.ErrMissingIndex},
		{"unsafe dist", "a", strings.NewReader("# x"), dist(t, decks.Entry{Name: "index.html"}, decks.Entry{Name: "../x"}), decks.ErrInvalidArchive},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := publish(f.ctx, f.svc, alice, tt.deckName, tt.slides, tt.dist); !errors.Is(err, tt.want) {
				t.Fatalf("Publish() error = %v, want %v", err, tt.want)
			}
		})
	}
	// Nothing is kept: no row and no files but the empty staging dir.
	if list, _ := f.svc.List(f.ctx, as(alice)); len(list) != 0 {
		t.Errorf("List() = %v", list)
	}
	if got := f.tree(t); len(got) > 1 || (len(got) == 1 && got[0] != ".staging") {
		t.Errorf("decks dir holds %v", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.dir), "x")); err == nil {
		t.Error("../x escaped")
	}

	// slides.md exactly at the limit is fine.
	if _, _, err := publish(f.ctx, f.svc, alice, "a", strings.NewReader(strings.Repeat("x", 100)), good()); err != nil {
		t.Errorf("Publish() at the limit error = %v", err)
	}
}

func TestPublishDeletedUser(t *testing.T) {
	f := setup(t)
	gone := identity.User{ID: 999, Username: "gone"}
	if _, _, err := publish(f.ctx, f.svc, gone, "a", strings.NewReader("# x"), dist(t, decks.Entry{Name: "index.html"})); !errors.Is(err, decks.ErrNotFound) {
		t.Fatalf("Publish() error = %v, want ErrNotFound", err)
	}
	for _, p := range f.tree(t) {
		if p != ".staging" {
			t.Errorf("left %s", p)
		}
	}
}

func TestListAndGet(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	a, _ := f.publish(t, alice, "a", "# A")
	f.now = f.now.Add(time.Second)
	b, _ := f.publish(t, alice, "b", "# B")
	f.publish(t, bob, "c", "# C")

	list, err := f.svc.List(f.ctx, as(alice))
	if err != nil || len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("List() = %+v, %v; want b then a", list, err)
	}
	f.now = f.now.Add(time.Second)
	f.publish(t, alice, "a", "# A again")
	if list, _ := f.svc.List(f.ctx, as(alice)); list[0].ID != a.ID {
		t.Errorf("after republishing a, List()[0] = %+v", list[0])
	}
	if list, err := f.svc.List(f.ctx, decks.Viewer{UserID: 999}); err != nil || list == nil || len(list) != 0 {
		t.Errorf("List() for nobody = %#v, %v; want an empty list", list, err)
	}

	got, err := f.svc.Get(f.ctx, as(alice), a.ID)
	if err != nil || got.ID != a.ID || got.Title != "A again" {
		t.Errorf("Get() = %+v, %v", got, err)
	}
	if _, err := f.svc.Get(f.ctx, as(bob), a.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Get() of another's deck error = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Get(f.ctx, as(alice), "0123456789abcdef"); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Get() of a missing deck error = %v, want ErrNotFound", err)
	}
}

func TestSweep(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	v1, _ := f.publish(t, alice, "keep", "# Keep 1")
	keep, _ := f.publish(t, alice, "keep", "# Keep")
	gone, _ := f.publish(t, bob, "gone", "# Gone")

	// What a crash or a failed removal leaves: an upload in staging, an old
	// content dir beside the current one, and a deck dir with no row.
	root := filepath.Join(f.dir, "decks")
	for _, d := range []string{
		".staging/cut-off/dist",
		filepath.Join(keep.ID, "0000000000000000", "dist"),
		"ffffffffffffffff/1111111111111111/dist",
	} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// bob's decks go with him.
	if err := f.store.DeleteUser(f.ctx, bob.ID); err != nil {
		t.Fatal(err)
	}

	n, err := f.svc.Sweep(f.ctx)
	if err != nil || n != 4 {
		t.Errorf("Sweep() = %d, %v; want 4 removed", n, err)
	}
	// Both versions of keep stay.
	want := []string{".staging", keep.ID}
	for _, c := range []string{v1.ContentID, keep.ContentID} {
		dir := keep.ID + "/" + c
		want = append(want, dir, dir+"/dist", dir+"/dist/index.html", dir+"/slides.md")
	}
	slices.Sort(want)
	got := f.tree(t)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("after Sweep() the decks dir holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := os.Stat(filepath.Join(root, gone.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the deleted user's deck files are still there")
	}
	if n, err := f.svc.Sweep(f.ctx); err != nil || n != 0 {
		t.Errorf("second Sweep() = %d, %v", n, err)
	}
}

func TestSweepWithoutDecksDir(t *testing.T) {
	f := setup(t)
	if n, err := f.svc.Sweep(f.ctx); err != nil || n != 0 {
		t.Errorf("Sweep() = %d, %v", n, err)
	}
}

// An upload takes the dist before slides.md, and Close removes what an
// upload that is never committed wrote.
func TestUpload(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	stages := func() int {
		s, _ := os.ReadDir(filepath.Join(f.dir, "decks", ".staging"))
		return len(s)
	}

	u, err := f.svc.NewUpload()
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Dist(dist(t, decks.Entry{Name: "index.html", Body: "<p>"})); err != nil {
		t.Fatal(err)
	}
	if err := u.Dist(dist(t, decks.Entry{Name: "index.html"})); err == nil {
		t.Error("a second Dist() succeeded")
	}
	if err := u.Slides(strings.NewReader("# Dist first")); err != nil {
		t.Fatal(err)
	}
	d, created, err := u.Commit(f.ctx, alice, "a")
	if err != nil || !created || d.Title != "Dist first" {
		t.Fatalf("Commit() = %+v, %v, %v", d, created, err)
	}
	if err := u.Close(); err != nil || stages() != 0 {
		t.Errorf("Close() after Commit = %v, %d stages", err, stages())
	}

	u, err = f.svc.NewUpload()
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Slides(strings.NewReader("# Abandoned")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := u.Commit(f.ctx, alice, "b"); !errors.Is(err, decks.ErrMissingIndex) {
		t.Errorf("Commit() without a dist = %v, want ErrMissingIndex", err)
	}
	if stages() != 1 {
		t.Fatalf("%d stages while the upload is open, want 1", stages())
	}
	if err := u.Close(); err != nil || stages() != 0 {
		t.Errorf("Close() = %v, %d stages", err, stages())
	}
	if list, _ := f.svc.List(f.ctx, as(alice)); len(list) != 1 {
		t.Errorf("decks = %v, want only a", list)
	}
}

func resultIDs(rs []decks.Result) []string {
	ids := []string{}
	for _, r := range rs {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestSearch(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	cases, _ := f.publish(t, alice, "cases", "---\ntitle: 事例集\ntags: [Sales, 導入]\n---\n\n# 事例集\n\nうちの導入事例を紹介します。")
	f.now = f.now.Add(time.Second)
	cache, _ := f.publish(t, alice, "cache", "---\ntags:\n  - tech\n---\n# Redis\n\nAll about the cache layer, 50% faster.")
	f.now = f.now.Add(time.Second)
	tips, _ := f.publish(t, alice, "tips", "# Cache tips\n\nnothing else")
	f.now = f.now.Add(time.Second)
	f.publish(t, bob, "secret", "---\ntags: [sales]\n---\n# 導入 cache\n\nbob's 導入事例, the cache, 50%")

	if !slices.Equal(cases.Tags, []string{"sales", "導入"}) || !slices.Equal(cache.Tags, []string{"tech"}) || tips.Tags == nil || len(tips.Tags) != 0 {
		t.Fatalf("tags = %q, %q, %#v", cases.Tags, cache.Tags, tips.Tags)
	}
	if got, _ := f.svc.Get(f.ctx, as(alice), cases.ID); !slices.Equal(got.Tags, cases.Tags) {
		t.Errorf("Get().Tags = %q", got.Tags)
	}

	for _, tt := range []struct {
		name, q, tag string
		want         []string
	}{
		{"no query", "", "", []string{tips.ID, cache.ID, cases.ID}},
		{"blank query", " \u3000 ", "  ", []string{tips.ID, cache.ID, cases.ID}},
		{"Japanese", "導入", "", []string{cases.ID}},
		{"ASCII case, title first", "CACHE", "", []string{tips.ID, cache.ID}},
		{"two words", "cache layer", "", []string{cache.ID}},
		{"two words, one missing", "cache 導入", "", []string{}},
		{"literal percent", "50%", "", []string{cache.ID}},
		{"percent alone", "%", "", []string{cache.ID}},
		{"tag", "", "sales", []string{cases.ID}},
		{"tag, folded", "", " SALES ", []string{cases.ID}},
		{"tag is exact", "", "sale", []string{}},
		{"tag and query", "cache", "tech", []string{cache.ID}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.svc.Search(f.ctx, as(alice), tt.q, tt.tag)
			if err != nil {
				t.Fatal(err)
			}
			if ids := resultIDs(got); !slices.Equal(ids, tt.want) {
				t.Errorf("Search(%q, %q) = %v, want %v", tt.q, tt.tag, ids, tt.want)
			}
			for _, r := range got {
				if r.OwnerID != alice.ID {
					t.Errorf("got bob's deck %s", r.ID)
				}
			}
		})
	}

	got, err := f.svc.Search(f.ctx, as(alice), "導入", "")
	if err != nil || len(got) != 1 || got[0].Snippet != "事例集 うちの導入事例を紹介します。" {
		t.Errorf("Search(導入) = %+v, %v", got, err)
	}
	if got, _ := f.svc.Search(f.ctx, as(alice), "", "sales"); got[0].Snippet != "" {
		t.Errorf("snippet without a query = %q", got[0].Snippet)
	}

	// Publishing again drops the old text and tags and adds the new.
	f.now = f.now.Add(time.Second)
	f.publish(t, alice, "cases", "# Roadmap\n\n新しい計画")
	for q, want := range map[string]int{"導入": 0, "事例集": 0, "計画": 1, "roadmap": 1} {
		if got, _ := f.svc.Search(f.ctx, as(alice), q, ""); len(got) != want {
			t.Errorf("after republishing, Search(%q) = %v", q, resultIDs(got))
		}
	}
	if got, _ := f.svc.Search(f.ctx, as(alice), "", "sales"); len(got) != 0 {
		t.Errorf("after republishing, tag sales = %v", resultIDs(got))
	}

	// A deleted user's decks leave the index.
	if err := f.store.DeleteUser(f.ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := f.svc.Search(f.ctx, as(bob), "cache", ""); err != nil || len(got) != 0 {
		t.Errorf("deleted bob's Search() = %v, %v", got, err)
	}
}

// Reindex fills in the decks that have no searchable text, as the decks
// published before the search index have.
func TestReindex(t *testing.T) {
	f := setup(t)
	alice := f.user(t, "alice")
	old, _ := f.publish(t, alice, "old", "---\ntags: [Sales]\n---\n# Old\n\nうちの導入事例")
	gone, _ := f.publish(t, alice, "gone", "# Gone\n\n導入")
	kept, _ := f.publish(t, alice, "kept", "# Kept\n\n導入 too")

	// What migration 5 leaves for a deck published before it.
	db, err := sql.Open("sqlite", filepath.Join(f.dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DELETE FROM deck_search WHERE deck_id IN (?, ?); UPDATE decks SET tags = '[]' WHERE id = ?`, old.ID, gone.ID, old.ID); err != nil {
		t.Fatal(err)
	}
	// gone's slides.md cannot be read.
	if err := os.Remove(filepath.Join(f.storage.ContentDir(gone.ID, gone.ContentID), "slides.md")); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Search(f.ctx, as(alice), "導入", ""); !slices.Equal(resultIDs(got), []string{kept.ID}) {
		t.Fatalf("before Reindex Search() = %v", resultIDs(got))
	}

	slidesPath := filepath.Join(f.storage.ContentDir(old.ID, old.ContentID), "slides.md")
	slidesBefore, err := os.ReadFile(slidesPath)
	if err != nil {
		t.Fatal(err)
	}
	deckBefore, err := f.store.GetDeck(f.ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}

	n, err := f.svc.Reindex(f.ctx)
	if err != nil || n != 1 {
		t.Fatalf("Reindex() = %d, %v; want 1", n, err)
	}
	if after, err := os.ReadFile(slidesPath); err != nil || !bytes.Equal(after, slidesBefore) {
		t.Errorf("slides.md after Reindex = %q, %v; want it unchanged", after, err)
	}
	deckAfter, err := f.store.GetDeck(f.ctx, old.ID)
	if err != nil || !deckAfter.UpdatedAt.Equal(deckBefore.UpdatedAt) || deckAfter.Title != deckBefore.Title ||
		deckAfter.ContentID != deckBefore.ContentID || !slices.Equal(deckAfter.Tags, []string{"sales"}) {
		t.Errorf("deck after Reindex = %+v, %v; before %+v", deckAfter, err, deckBefore)
	}
	got, err := f.svc.Search(f.ctx, as(alice), "導入", "sales")
	if err != nil || !slices.Equal(resultIDs(got), []string{old.ID}) || got[0].Snippet != "Old うちの導入事例" ||
		!slices.Equal(got[0].Tags, []string{"sales"}) {
		t.Errorf("after Reindex Search() = %+v, %v", got, err)
	}
	if n, err := f.svc.Reindex(f.ctx); err != nil || n != 0 {
		t.Errorf("second Reindex() = %d, %v; want only the unreadable deck skipped", n, err)
	}
}

// as is the viewer of the user with no groups.
func as(u identity.User) decks.Viewer { return decks.Viewer{UserID: u.ID} }

// gone checks that every way to the deck gives ErrNotFound to its owner.
func (f *fixture) gone(t *testing.T, owner identity.User, d decks.Deck) {
	t.Helper()
	if _, err := f.svc.Get(f.ctx, as(owner), d.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Get() error = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Versions(f.ctx, as(owner), d.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Versions() error = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Version(f.ctx, as(owner), d.ID, 1); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Version(1) error = %v, want ErrNotFound", err)
	}
	if rs, err := f.svc.Search(f.ctx, as(owner), d.Title, ""); err != nil || slices.Contains(resultIDs(rs), d.ID) {
		t.Errorf("Search(%q) = %v, %v; want no deleted deck", d.Title, resultIDs(rs), err)
	}
	g := decks.Grant{DeckID: d.ID, Version: 1, OwnerID: owner.ID, UserID: owner.ID}
	if _, _, err := f.svc.ForGrant(f.ctx, g); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("ForGrant(user) error = %v, want ErrNotFound", err)
	}
}

func TestDelete(t *testing.T) {
	f := setup(t)
	files := &recordingRemove{Storage: f.storage}
	f.svc = decks.New(f.store, files, func() time.Time { return f.now }, slog.New(slog.DiscardHandler))
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	d, _ := f.publish(t, alice, "plans", "# Plans")
	v2, _ := f.publish(t, alice, "plans", "# Plans again")
	// Version 3 shares version 1's files.
	if _, err := f.svc.Rollback(f.ctx, alice, d.ID, 1); err != nil {
		t.Fatal(err)
	}
	l, token := f.link(t, alice, d.ID, decks.MinLinkTTL)
	other, _ := f.publish(t, bob, "other", "# Other")
	before := f.tree(t)

	if err := f.svc.Delete(f.ctx, alice, d.ID); err != nil {
		t.Fatalf("Delete() = %v", err)
	}
	removed := files.removed
	slices.Sort(removed)
	want := []string{d.ID + "/" + d.ContentID, d.ID + "/" + v2.ContentID}
	slices.Sort(want)
	if !slices.Equal(removed, want) {
		t.Errorf("Delete() removed %v, want each content once: %v", removed, want)
	}
	f.gone(t, alice, d)
	linked := decks.Grant{DeckID: d.ID, Version: 1, OwnerID: alice.ID, LinkID: l.ID}
	if _, _, err := f.svc.ForGrant(f.ctx, linked); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("ForGrant(link) error = %v, want ErrNotFound", err)
	}
	if f.opens(t, token, l, d.ID) {
		t.Error("the share link still opens the deleted deck")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "decks", d.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the deck's directory is still there: %v", err)
	}
	// The other deck keeps its rows and files.
	want = nil
	for _, p := range before {
		if !strings.HasPrefix(p, d.ID) {
			want = append(want, p)
		}
	}
	if got := f.tree(t); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("after Delete() the decks dir holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, err := f.svc.Get(f.ctx, as(bob), other.ID); err != nil || got.ContentID != other.ContentID {
		t.Errorf("Get() of the other deck = %+v, %v", got, err)
	}
	if _, err := f.storage.ReadSlides(f.ctx, other.ID, other.ContentID); err != nil {
		t.Errorf("the other deck's slides.md: %v", err)
	}
	if err := f.svc.Delete(f.ctx, alice, d.ID); !errors.Is(err, decks.ErrNotFound) {
		t.Errorf("second Delete() = %v, want ErrNotFound", err)
	}
}

func TestDeleteRefuses(t *testing.T) {
	f := setup(t)
	alice, bob := f.user(t, "alice"), f.user(t, "bob")
	admin, err := f.store.CreateUser(f.ctx, "root", identity.RoleAdmin, "x")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := f.publish(t, alice, "plans", "# Plans")
	f.publish(t, alice, "plans", "# Plans again")
	before := f.tree(t)

	for name, tt := range map[string]struct {
		actor identity.User
		id    string
	}{
		"another user":  {bob, d.ID},
		"an admin":      {admin, d.ID},
		"the zero user": {identity.User{}, d.ID},
		"a random id":   {alice, "0123456789abcdef"},
	} {
		if err := f.svc.Delete(f.ctx, tt.actor, tt.id); !errors.Is(err, decks.ErrNotFound) {
			t.Errorf("%s: Delete() = %v, want ErrNotFound", name, err)
		}
	}
	if vs, err := f.svc.Versions(f.ctx, as(alice), d.ID); err != nil || len(vs) != 2 {
		t.Errorf("Versions() = %d versions, %v; want 2", len(vs), err)
	}
	if got := f.tree(t); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Errorf("after refused deletes the decks dir holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(before, "\n"))
	}
}

// recordingRemove is the volume, recording each content it removes.
type recordingRemove struct {
	*decks.Storage
	removed []string
}

func (r *recordingRemove) RemoveContent(ctx context.Context, deckID, contentID string) error {
	r.removed = append(r.removed, deckID+"/"+contentID)
	return r.Storage.RemoveContent(ctx, deckID, contentID)
}

// failingRemove is the volume, except that no file can be removed.
type failingRemove struct{ *decks.Storage }

func (failingRemove) RemoveContent(context.Context, string, string) error {
	return errors.New("disk on fire")
}

func TestDeleteFileRemovalFails(t *testing.T) {
	f := setup(t)
	var logs bytes.Buffer
	f.svc = decks.New(f.store, failingRemove{f.storage}, func() time.Time { return f.now }, slog.New(slog.NewTextHandler(&logs, nil)))
	alice := f.user(t, "alice")
	d, _ := f.publish(t, alice, "plans", "# Plans")
	v2, _ := f.publish(t, alice, "plans", "# Plans again")

	if err := f.svc.Delete(f.ctx, alice, d.ID); err != nil {
		t.Fatalf("Delete() = %v, want nil though the files stay", err)
	}
	f.gone(t, alice, d)
	for _, c := range []string{d.ContentID, v2.ContentID} {
		if _, err := f.storage.ReadSlides(f.ctx, d.ID, c); err != nil {
			t.Errorf("content %s should be left behind: %v", c, err)
		}
	}
	if log := logs.String(); !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "deck="+d.ID) || !strings.Contains(log, "disk on fire") {
		t.Errorf("log = %q, want an error with the deck id", log)
	}

	// The deck directory goes as one.
	if n, err := f.svc.Sweep(f.ctx); err != nil || n != 1 {
		t.Errorf("Sweep() = %d, %v; want 1 removed", n, err)
	}
	if got := f.tree(t); len(got) != 1 || got[0] != ".staging" {
		t.Errorf("after Sweep() the decks dir holds %v", got)
	}
}
