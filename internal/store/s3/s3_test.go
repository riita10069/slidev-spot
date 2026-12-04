package s3

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/config"
)

// A server that echoes the access key in its refusal still gives a Ping
// error, the one of the startup check and /healthz, without the key or the
// secret.
func TestPingErrorHasNoKeys(t *testing.T) {
	const key, secret = "AKIAEXAMPLEKEYID", "example-secret-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>InvalidAccessKeyId</Code>` +
			`<Message>The key ` + key + ` with ` + secret + ` is unknown.</Message></Error>`))
	}))
	defer srv.Close()
	f, err := New(config.S3{Endpoint: srv.URL, Bucket: "slidev-spot", AccessKeyID: key, SecretAccessKey: secret}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = f.Ping(context.Background())
	if err == nil {
		t.Fatal("Ping() = nil, want the refusal")
	}
	t.Logf("Ping() error = %v", err)
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), secret) {
		t.Errorf("Ping() error %q contains the access key or the secret", err)
	}
}
