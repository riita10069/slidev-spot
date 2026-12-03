//go:build integration

package s3

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"

	"github.com/minio/minio-go/v7"

	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/decks/filestest"
)

// newBucketFiles returns Files on a fresh bucket of the TEST_S3_* server,
// made with MakeBucket and removed, with its objects, when the test ends.
func newBucketFiles(t *testing.T) *Files {
	t.Helper()
	cfg := config.S3{
		Endpoint:        os.Getenv("TEST_S3_ENDPOINT"),
		AccessKeyID:     os.Getenv("TEST_S3_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("TEST_S3_SECRET_ACCESS_KEY"),
		Region:          os.Getenv("TEST_S3_REGION"),
	}
	if cfg.Endpoint == "" {
		t.Fatal("TEST_S3_ENDPOINT is not set; make test-integration runs this package only when it is")
	}
	b := make([]byte, 6)
	rand.Read(b)
	cfg.Bucket = "spot-test-" + hex.EncodeToString(b)
	f, err := New(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := f.client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{Region: cfg.Region}); err != nil {
		t.Fatalf("MakeBucket(%s) error = %v", cfg.Bucket, err)
	}
	t.Cleanup(func() {
		keys, err := f.keys(ctx, "", 0)
		if err == nil {
			err = f.remove(ctx, keys)
		}
		if err == nil {
			err = f.client.RemoveBucket(ctx, cfg.Bucket)
		}
		if err != nil {
			t.Errorf("removing the bucket %s: %v", cfg.Bucket, err)
		}
	})
	return f
}

func TestFilesContract(t *testing.T) {
	filestest.Contract(t, func(t *testing.T) decks.Files { return newBucketFiles(t) })
}

func TestPingMissingBucket(t *testing.T) {
	f := newBucketFiles(t)
	missing := *f
	missing.bucket += "-missing"
	if err := missing.Ping(context.Background()); err == nil {
		t.Error("Ping() of a missing bucket = nil, want an error")
	}
}
