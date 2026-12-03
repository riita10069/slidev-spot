// Package s3 keeps the deck files in an S3-compatible bucket: the
// decks.Files used when S3_ENDPOINT and the rest are set. Objects are read
// and written by the server only; no presigned or bucket URL ever leaves
// it, so the decks origin's rules decide who sees them.
package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decks"
)

// prefix is the start of every key the files have in the bucket:
//
//	decks/<deckID>/<contentID>/slides.md
//	decks/<deckID>/<contentID>/dist/<path>
const prefix = "decks/"

// maxKey is the longest key S3 takes, in bytes.
const maxKey = 1024

// Files is the decks.Files in a bucket. Uploads are still staged on the
// local disk, under DATA_DIR/decks/.staging, before Install puts them in
// the bucket.
type Files struct {
	client *minio.Client
	bucket string
	stages string
	secret []string // the access key and the secret, kept out of errors
}

var _ decks.Files = (*Files)(nil)

// New returns the Files in cfg's bucket, staging uploads under
// dataDir/decks/.staging. It contacts nothing; Ping checks the bucket.
func New(cfg config.S3, dataDir string) (*Files, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return nil, errors.New("S3_ENDPOINT is not a URL") // config.Load checked it
	}
	client, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure: u.Scheme == "https",
		Region: cfg.Region,
		// Path-style for other endpoints (rclone serve s3, MinIO, ...),
		// virtual-host for AWS.
		BucketLookup: minio.BucketLookupAuto,
	})
	if err != nil {
		return nil, fmt.Errorf("S3 client for %s: %w", cfg.Endpoint, err)
	}
	return &Files{
		client: client,
		bucket: cfg.Bucket,
		stages: filepath.Join(dataDir, "decks", ".staging"),
		secret: []string{cfg.AccessKeyID, cfg.SecretAccessKey},
	}, nil
}

func contentPrefix(deckID, contentID string) string {
	return prefix + deckID + "/" + contentID + "/"
}

// NewStage makes a fresh, empty directory for an upload on the local disk.
func (f *Files) NewStage() (string, error) {
	if err := os.MkdirAll(f.stages, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(f.stages, "")
}

// Install puts every file of the stage into the bucket byte for byte, under
// the content's prefix, and removes the stage. On a failure it removes the
// objects it put and leaves the stage.
func (f *Files) Install(ctx context.Context, stage, deckID, contentID string) error {
	base := contentPrefix(deckID, contentID)
	taken, err := f.keys(ctx, base, 1)
	if err != nil {
		return err
	}
	if len(taken) > 0 {
		return fmt.Errorf("s3: content %s/%s already has files", deckID, contentID)
	}
	var put []string
	err = filepath.WalkDir(stage, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("s3: %s in the stage is not a regular file", p)
		}
		rel, err := filepath.Rel(stage, p)
		if err != nil {
			return err
		}
		key := base + filepath.ToSlash(rel)
		if err := f.put(ctx, key, p); err != nil {
			return err
		}
		put = append(put, key)
		return nil
	})
	if err != nil {
		// Even when ctx has ended, which may be why the put failed.
		return errors.Join(err, f.remove(context.WithoutCancel(ctx), put))
	}
	return os.RemoveAll(stage)
}

func (f *Files) put(ctx context.Context, key, file string) error {
	r, err := os.Open(file)
	if err != nil {
		return err
	}
	defer r.Close()
	fi, err := r.Stat()
	if err != nil {
		return err
	}
	_, err = f.client.PutObject(ctx, f.bucket, key, r, fi.Size(), minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}

// RemoveContent removes every object of the content.
func (f *Files) RemoveContent(ctx context.Context, deckID, contentID string) error {
	keys, err := f.keys(ctx, contentPrefix(deckID, contentID), 0)
	if err != nil {
		return err
	}
	return f.remove(ctx, keys)
}

// ReadSlides reads the content's slides.md.
func (f *Files) ReadSlides(ctx context.Context, deckID, contentID string) ([]byte, error) {
	key := contentPrefix(deckID, contentID) + "slides.md"
	obj, err := f.client.GetObject(ctx, f.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, notExist(key, err)
	}
	defer obj.Close()
	b, err := io.ReadAll(obj)
	if err != nil {
		return nil, notExist(key, err)
	}
	return b, nil
}

// Open opens the object of name in the content's dist. A key with no
// object, as a 'directory' prefix has none, is fs.ErrNotExist.
func (f *Files) Open(ctx context.Context, deckID, contentID, name string) (io.ReadSeekCloser, error) {
	key := contentPrefix(deckID, contentID) + "dist/" + name
	// No object has such a key; minio would refuse it before asking.
	if name == "" || len(key) > maxKey || !utf8.ValidString(name) || path.Clean("/"+name) != "/"+name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if _, err := f.client.StatObject(ctx, f.bucket, key, minio.StatObjectOptions{}); err != nil {
		return nil, notExist(name, err)
	}
	obj, err := f.client.GetObject(ctx, f.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, notExist(name, err)
	}
	return obj, nil
}

// Sweep removes every local stage and the objects of every content that
// keep does not name, and returns how many stages and contents it removed.
func (f *Files) Sweep(ctx context.Context, keep map[string][]string) (int, error) {
	removed := 0
	var errs []error
	stages, err := os.ReadDir(f.stages)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, st := range stages {
		if err := os.RemoveAll(filepath.Join(f.stages, st.Name())); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}

	keys, err := f.keys(ctx, prefix, 0)
	if err != nil {
		return removed, errors.Join(append(errs, err)...)
	}
	// The keys of each unkept content, in the order they were listed.
	var contents []string
	unkept := map[string][]string{}
	for _, key := range keys {
		parts := strings.SplitN(strings.TrimPrefix(key, prefix), "/", 3)
		if len(parts) == 3 && kept(keep, parts[0], parts[1]) {
			continue
		}
		// A key outside the layout is not any version's file either.
		c := parts[0]
		if len(parts) == 3 {
			c += "/" + parts[1]
		}
		if _, ok := unkept[c]; !ok {
			contents = append(contents, c)
		}
		unkept[c] = append(unkept[c], key)
	}
	for _, c := range contents {
		if err := f.remove(ctx, unkept[c]); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

func kept(keep map[string][]string, deckID, contentID string) bool {
	for _, c := range keep[deckID] {
		if c == contentID {
			return true
		}
	}
	return false
}

// Ping checks that the bucket can be reached and exists. Its error, that
// of the startup check, never contains the access key or the secret, even
// when the server's refusal (as of the bucket location lookup) echoes them.
func (f *Files) Ping(ctx context.Context) error {
	ok, err := f.client.BucketExists(ctx, f.bucket)
	if err != nil {
		return f.redact(err)
	}
	if !ok {
		return fmt.Errorf("the bucket %s does not exist", f.bucket)
	}
	return nil
}

// keys lists the keys under p, at most max of them when max > 0.
func (f *Files) keys(ctx context.Context, p string, max int) ([]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // stops the listing when it ends early
	var keys []string
	for obj := range f.client.ListObjects(ctx, f.bucket, minio.ListObjectsOptions{Prefix: p, Recursive: true, MaxKeys: max}) {
		if obj.Err != nil {
			return nil, obj.Err
		}
		keys = append(keys, obj.Key)
		if max > 0 && len(keys) == max {
			break
		}
	}
	return keys, nil
}

// remove deletes the objects of the keys.
func (f *Files) remove(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	objs := make(chan minio.ObjectInfo, len(keys))
	for _, k := range keys {
		objs <- minio.ObjectInfo{Key: k}
	}
	close(objs)
	var errs []error
	for e := range f.client.RemoveObjects(ctx, f.bucket, objs, minio.RemoveObjectsOptions{}) {
		errs = append(errs, fmt.Errorf("remove %s: %w", e.ObjectName, e.Err))
	}
	return errors.Join(errs...)
}

// redact replaces the access key and the secret wherever err's text has
// them.
func (f *Files) redact(err error) error {
	msg := err.Error()
	for _, s := range f.secret {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[redacted]")
		}
	}
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

// notExist makes the answer of a missing key an fs.ErrNotExist error.
func notExist(name string, err error) error {
	if r := minio.ToErrorResponse(err); r.StatusCode == http.StatusNotFound && r.Code != "NoSuchBucket" || r.Code == "NoSuchKey" {
		return &fs.PathError{Op: "open", Path: name, Err: fmt.Errorf("%w: %w", fs.ErrNotExist, err)}
	}
	return err
}
