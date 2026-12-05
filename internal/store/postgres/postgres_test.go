package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/usage"
)

var (
	_ auth.Repository  = (*Store)(nil)
	_ decks.Repository = (*Store)(nil)
	_ oauth.Repository = (*Store)(nil)
	_ usage.Repository = (*Store)(nil)
)

const password = "s3cr3t-Pa55word"

// Open's errors name neither a password it could parse nor one it could
// not. Port 1 refuses the connection, so no server is needed.
func TestOpenErrorsHideThePassword(t *testing.T) {
	for _, conn := range []string{
		"postgres://spot:" + password + "@127.0.0.1:1/spot?sslmode=disable&connect_timeout=5",
		"host=127.0.0.1 port=1 user=spot password=" + password + " dbname=spot sslmode=disable connect_timeout=5",
		"postgres://spot:" + password + "@127.0.0.1:notaport/spot",
		"postgres://spot:" + password + "@[::1/spot",
		"postgres://spot:" + password + "@127.0.0.1/spot?sslmode=sometimes",
		"host=127.0.0.1 password='" + password + " dbname=spot",
		"postgres://spot:" + password + "%zz@127.0.0.1/spot",
	} {
		s, err := Open(context.Background(), conn)
		if err == nil {
			s.Close()
			t.Errorf("Open() succeeded for a string with port 1 or a malformed one")
			continue
		}
		if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), "Pa55") {
			t.Errorf("Open() error names the password: %s", strings.ReplaceAll(err.Error(), password, "<password>"))
		}
	}
}

func TestRedact(t *testing.T) {
	s := &Store{password: password}
	boom := errors.New("boom")
	if got := s.redact(boom); got != boom {
		t.Errorf("redact(no password) = %v, want the same error", got)
	}
	if got := s.redact(errors.New("a " + password + " b")); got.Error() != "a xxxxx b" {
		t.Errorf("redact() = %q, want %q", got, "a xxxxx b")
	}
	if got := (&Store{}).redact(boom); got != boom {
		t.Errorf("redact() without a password = %v, want the same error", got)
	}
	if (&Store{password: password}).redact(nil) != nil {
		t.Error("redact(nil) != nil")
	}
}
