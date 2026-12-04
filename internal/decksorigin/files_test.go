package decksorigin

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
)

// failingFiles is the files of a store that fails to open one name, as an
// unreachable S3 bucket would; every other name is opened by the Files it
// wraps.
type failingFiles struct {
	decks.Files
	fail string
}

func (f failingFiles) Open(ctx context.Context, deckID, contentID, name string) (io.ReadSeekCloser, error) {
	if name == f.fail {
		return nil, errors.New("s3: connection refused to bucket.example.com")
	}
	return f.Files.Open(ctx, deckID, contentID, name)
}

// The deck files are served only through the server, whichever Files keeps
// them: no answer points anywhere else (no redirect to a bucket or a
// presigned URL), and a missing file, a 'directory', a store failure and
// a refused grant all give the one 404.
func TestFilesOnlyThroughTheServer(t *testing.T) {
	f := newFixtureFiles(t, func(files decks.Files) decks.Files { return failingFiles{files, "assets/broken.js"} })
	alice, bob := f.user("alice"), f.user("bob")
	d := f.publish(alice, "talk", "index.html", "<p>talk", "assets/app.js", "app();", "assets/broken.js", "x")
	c := browser(t)
	frame := f.frame(d, alice)

	found := map[string]answer{
		"the frame":                      f.get(c, frame, ""),
		"index.html":                     f.get(c, "/index.html", frame),
		"an asset":                       f.get(c, "/assets/app.js", frame),
		"an asset's range":               f.do(c, "GET", "/assets/app.js", map[string]string{"Referer": frame, "Range": "bytes=0-2"}),
		"a history route":                f.get(c, "/3", frame),
		"a 'directory' is a page":        f.get(c, "/assets", frame),
		"a 'directory' with a slash":     f.get(c, "/assets/", frame),
		"a HEAD of an asset":             f.do(c, "HEAD", "/assets/app.js", map[string]string{"Referer": frame}),
		"index.html without the Referer": f.get(c, "/index.html", ""),
	}
	for what, a := range found {
		if a.status != 200 && a.status != 206 {
			t.Errorf("%s = %d %q, want it served", what, a.status, a.body)
		}
		if loc := a.header.Get("Location"); loc != "" {
			t.Errorf("%s has Location %q", what, loc)
		}
	}
	if a := found["an asset's range"]; a.status != 206 || a.body != "app" {
		t.Errorf("an asset's range = %d %q, want 206 \"app\"", a.status, a.body)
	}

	missing := map[string]answer{
		"a missing asset":                  f.get(c, "/assets/missing.js", frame),
		"a name through a file":            f.get(c, "/index.html/x.js", frame),
		"an asset the store fails":         f.get(c, "/assets/broken.js", frame),
		"another user's view of the frame": f.get(browser(t), f.frame(d, bob), ""),
		"a visitor's asset":                f.get(browser(t), "/assets/app.js", ""),
		"a forged grant":                   f.get(browser(t), f.url+"/?"+decks.GrantParam+"=e30.AAAA", ""),
	}
	for what, a := range missing {
		f.wantNotFound(a, what) // the exact 404, so without a Location
	}
	if !strings.Contains(f.logs.String(), "connection refused") {
		t.Errorf("the store failure is not logged: %s", f.logs.String())
	}
}
