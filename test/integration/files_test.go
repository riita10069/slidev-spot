//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/riita10069/slidev-spot/internal/config"
)

// filesVar selects where every product the tests start keeps its deck
// files: volumeFiles (the default) or s3Files. make test-integration runs
// the package once per backend.
const (
	filesVar    = "INTEGRATION_FILES"
	volumeFiles = "volume"
	s3Files     = "s3"
)

// filesBackend is the backend filesVar names.
func filesBackend(t *testing.T) string {
	t.Helper()
	switch b := os.Getenv(filesVar); b {
	case "", volumeFiles:
		return volumeFiles
	case s3Files:
		return s3Files
	default:
		t.Fatalf("%s=%q; want %s or %s", filesVar, b, volumeFiles, s3Files)
		return ""
	}
}

// deckFiles is where one product keeps its deck files: under DATA_DIR/decks
// on volumeFiles, or in a bucket of its own on s3Files.
type deckFiles struct {
	backend string
	dataDir string
	client  *minio.Client // s3Files only
	bucket  string        // s3Files only
}

// newDeckFiles chooses the deck files and the database (newDatabase) of a
// product that will run on dataDir and returns the files with the
// product's environment: productEnv (the rig sets OIDC_* for every
// command) and, on s3Files, S3_* naming a fresh bucket on
// TEST_S3_ENDPOINT. The bucket is fresh because the product's startup sweep
// deletes every object it does not know of; it is removed, with its
// objects, when the test ends. Start the product after this call, so it
// has stopped before the bucket goes.
func newDeckFiles(t *testing.T, dataDir string) (*deckFiles, []string) {
	t.Helper()
	newDatabase(t, dataDir)
	env := productEnv(dataDir)
	f := &deckFiles{backend: filesBackend(t), dataDir: dataDir}
	if f.backend == volumeFiles {
		return f, env
	}

	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	key, secret := os.Getenv("TEST_S3_ACCESS_KEY_ID"), os.Getenv("TEST_S3_SECRET_ACCESS_KEY")
	region := os.Getenv("TEST_S3_REGION")
	if endpoint == "" || key == "" || secret == "" {
		t.Fatalf("%s=%s needs TEST_S3_ENDPOINT, TEST_S3_ACCESS_KEY_ID and TEST_S3_SECRET_ACCESS_KEY", filesVar, s3Files)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		t.Fatalf("TEST_S3_ENDPOINT is not a URL: %v", err)
	}
	f.client, err = minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(key, secret, ""),
		Secure: u.Scheme == "https",
		Region: region,
	})
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	rand.Read(b)
	f.bucket = "spot-it-" + hex.EncodeToString(b)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := f.client.MakeBucket(ctx, f.bucket, minio.MakeBucketOptions{Region: region}); err != nil {
		t.Fatalf("MakeBucket(%s): %v", f.bucket, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		objs := make(chan minio.ObjectInfo)
		go func() {
			defer close(objs)
			for obj := range f.client.ListObjects(ctx, f.bucket, minio.ListObjectsOptions{Recursive: true}) {
				if obj.Err != nil {
					t.Errorf("listing the bucket %s: %v", f.bucket, obj.Err)
					return
				}
				objs <- obj
			}
		}()
		for e := range f.client.RemoveObjects(ctx, f.bucket, objs, minio.RemoveObjectsOptions{}) {
			t.Errorf("removing %s from the bucket %s: %v", e.ObjectName, f.bucket, e.Err)
		}
		if err := f.client.RemoveBucket(ctx, f.bucket); err != nil {
			t.Errorf("removing the bucket %s: %v", f.bucket, err)
		}
	})
	env = append(env,
		"S3_ENDPOINT="+endpoint,
		"S3_BUCKET="+f.bucket,
		"S3_ACCESS_KEY_ID="+key,
		"S3_SECRET_ACCESS_KEY="+secret,
	)
	if region != "" {
		env = append(env, "S3_REGION="+region)
	}
	return f, env
}

// productEnv is this process's environment without OIDC_*, S3_*,
// DATABASE_URL and DATA_DIR, so the product starts with SSO off and its
// data and deck files in DATA_DIR, plus DATA_DIR=dataDir and, when
// newDatabase gave the product on dataDir a PostgreSQL database, its
// DATABASE_URL. The token command takes the same environment.
func productEnv(dataDir string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OIDC_") && !strings.HasPrefix(kv, "S3_") &&
			!strings.HasPrefix(kv, "DATABASE_URL=") && !strings.HasPrefix(kv, "DATA_DIR=") {
			env = append(env, kv)
		}
	}
	env = append(env, "DATA_DIR="+dataDir)
	if u := databaseURL(dataDir); u != "" {
		env = append(env, "DATABASE_URL="+u)
	}
	return env
}

// list returns the names, relative to dir and slash-separated, of every
// file the product keeps under dir (as "decks/<id>"), sorted; none when
// dir is not there.
func (f *deckFiles) list(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	if f.backend == volumeFiles {
		root := filepath.Join(f.dataDir, filepath.FromSlash(dir))
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if p == root && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if e.Type().IsRegular() {
				rel, err := filepath.Rel(root, p)
				if err != nil {
					return err
				}
				names = append(names, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("listing %s: %v", root, err)
		}
	} else {
		prefix := strings.TrimSuffix(dir, "/") + "/"
		for obj := range f.client.ListObjects(context.Background(), f.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
			if obj.Err != nil {
				t.Fatalf("listing %s in the bucket %s: %v", prefix, f.bucket, obj.Err)
			}
			names = append(names, strings.TrimPrefix(obj.Key, prefix))
		}
		// The deck's files are in the bucket only.
		if _, err := os.Stat(filepath.Join(f.dataDir, filepath.FromSlash(dir))); !os.IsNotExist(err) {
			t.Errorf("%s is in DATA_DIR too (%v); with S3 the deck files are in the bucket only", dir, err)
		}
	}
	slices.Sort(names)
	return names
}

// read returns the file the product keeps as name (as
// "decks/<id>/<content>/slides.md").
func (f *deckFiles) read(t *testing.T, name string) []byte {
	t.Helper()
	if f.backend == volumeFiles {
		b, err := os.ReadFile(filepath.Join(f.dataDir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	obj, err := f.client.GetObject(context.Background(), f.bucket, name, minio.GetObjectOptions{})
	if err != nil {
		t.Fatalf("GetObject(%s): %v", name, err)
	}
	defer obj.Close()
	b, err := io.ReadAll(obj)
	if err != nil {
		t.Fatalf("reading %s from the bucket %s: %v", name, f.bucket, err)
	}
	return b
}

// checkNoSecrets fails t when out, the output of the product on dataDir,
// has the S3 access key or secret of the test environment, or the password
// of TEST_DATABASE_URL (checkNoDatabasePassword). The product logs
// dataDir, a path that may contain the access key by chance, so it is
// left out of the check.
func checkNoSecrets(t *testing.T, out, dataDir string) {
	t.Helper()
	checkNoDatabasePassword(t, out, dataDir)
	out = strings.ReplaceAll(out, dataDir, "<DATA_DIR>")
	for _, v := range []string{"TEST_S3_ACCESS_KEY_ID", "TEST_S3_SECRET_ACCESS_KEY"} {
		if s := os.Getenv(v); s != "" && strings.Contains(out, s) {
			t.Errorf("the product's output has %s:\n%s", v, hideSecrets(out))
		}
	}
}

// hideSecrets returns out, the output of a product or a message about it,
// with every secret of the test environment replaced by <secret>: the S3
// access key and secret and the password of TEST_DATABASE_URL. Messages
// show the output through it, so a failing run does not print them. A
// weak password is replaced inside other words too (slidev-<secret>).
func hideSecrets(out string) string {
	secrets := config.DB{URL: os.Getenv("TEST_DATABASE_URL")}.Secrets()
	for _, v := range []string{"TEST_S3_ACCESS_KEY_ID", "TEST_S3_SECRET_ACCESS_KEY"} {
		if s := os.Getenv(v); s != "" {
			secrets = append(secrets, s)
		}
	}
	// Longest first, so no secret is left in part.
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, s := range secrets {
		out = strings.ReplaceAll(out, s, "<secret>")
	}
	return out
}

// s3Keys are the access key and secret the refusal tests give the product:
// the test environment's, or made-up ones without it.
func s3Keys() (key, secret string) {
	key, secret = os.Getenv("TEST_S3_ACCESS_KEY_ID"), os.Getenv("TEST_S3_SECRET_ACCESS_KEY")
	if key == "" || secret == "" {
		key, secret = "integration-s3-access-key", "integration-s3-secret-key"
	}
	return key, secret
}

// refusedStart runs the binary on a fresh DATA_DIR with SSO off, no
// deck-files variables but vars, and the local admin; it must exit
// non-zero before startTimeout with exactly one line of output, which has
// neither key of s3Keys nor any secret of the test environment
// (checkNoSecrets). It returns that line.
func refusedStart(t *testing.T, vars ...string) string {
	t.Helper()
	bin, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	appPort, decksPort := freePorts(t)
	cmd := exec.Command(bin)
	cmd.Env = append(productEnv(dataDir),
		"PORT="+strconv.Itoa(appPort),
		"DECKS_PORT="+strconv.Itoa(decksPort),
		"ADMIN_USERNAME=admin",
		"ADMIN_PASSWORD="+adminPassword,
	)
	cmd.Env = append(cmd.Env, vars...)
	done := make(chan struct{})
	var out []byte
	go func() { out, err = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(startTimeout):
		cmd.Process.Kill()
		<-done
		t.Fatalf("still running %s with %s; output:\n%s", startTimeout, hideSecrets(fmt.Sprintf("%q", vars)), hideSecrets(string(out)))
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("exit = %v, want a non-zero exit code; output:\n%s", err, hideSecrets(string(out)))
	}
	key, secret := s3Keys()
	if strings.Contains(string(out), key) || strings.Contains(string(out), secret) {
		t.Errorf("the output has the S3 access key or secret:\n%s", hideSecrets(string(out)))
	}
	checkNoSecrets(t, string(out), dataDir)
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("output has %d lines, want one:\n%s", len(lines), hideSecrets(string(out)))
	}
	return lines[0]
}

// With only some S3 variables set the product refuses to start, in one
// line that names the missing ones and has no key.
func TestStartWithPartialS3(t *testing.T) {
	key, secret := s3Keys()
	all := map[string]string{
		"S3_ENDPOINT":          "http://127.0.0.1:9",
		"S3_BUCKET":            "spot-it-partial",
		"S3_ACCESS_KEY_ID":     key,
		"S3_SECRET_ACCESS_KEY": secret,
	}
	for _, missing := range [][]string{
		{"S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"},
		{"S3_ENDPOINT", "S3_BUCKET"},
		{"S3_SECRET_ACCESS_KEY"},
		{"S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY_ID"},
	} {
		t.Run(strings.Join(missing, "+"), func(t *testing.T) {
			var vars []string
			for name, v := range all {
				if !slices.Contains(missing, name) {
					vars = append(vars, name+"="+v)
				}
			}
			verb := "are"
			if len(missing) == 1 {
				verb = "is"
			}
			want := strings.Join(missing, " and ") + " " + verb + " not set; S3 storage needs"
			if line := refusedStart(t, vars...); !strings.Contains(line, want) {
				t.Errorf("output = %q, want it to say %q", line, want)
			}
		})
	}
}

// When the bucket cannot be reached, or does not exist, the product
// refuses to start in one clear line without the keys, before it creates
// the first admin.
func TestStartWithUnreachableS3(t *testing.T) {
	key, secret := s3Keys()
	keys := []string{"S3_ACCESS_KEY_ID=" + key, "S3_SECRET_ACCESS_KEY=" + secret}

	t.Run("unreachable endpoint", func(t *testing.T) {
		// Nothing listens on a port freePort just closed.
		endpoint := "http://127.0.0.1:" + strconv.Itoa(freePort(t))
		line := refusedStart(t, append(keys, "S3_ENDPOINT="+endpoint, "S3_BUCKET=spot-it-unreachable")...)
		if want := "cannot reach S3 bucket spot-it-unreachable at " + endpoint; !strings.Contains(line, want) {
			t.Errorf("output = %q, want it to say %q", line, want)
		}
	})

	t.Run("missing bucket", func(t *testing.T) {
		endpoint := os.Getenv("TEST_S3_ENDPOINT")
		if endpoint == "" {
			// No S3 server here: one that has no bucket at all.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusNotFound)
				if r.Method != http.MethodHead {
					io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchBucket</Code><Message>The specified bucket does not exist</Message></Error>`)
				}
			}))
			t.Cleanup(srv.Close)
			endpoint = srv.URL
		}
		b := make([]byte, 6)
		rand.Read(b)
		bucket := "spot-it-missing-" + hex.EncodeToString(b)
		line := refusedStart(t, append(keys, "S3_ENDPOINT="+endpoint, "S3_BUCKET="+bucket)...)
		if want := "cannot reach S3 bucket " + bucket + " at " + endpoint + ": the bucket " + bucket + " does not exist"; !strings.Contains(line, want) {
			t.Errorf("output = %q, want it to say %q", line, want)
		}
	})
}
