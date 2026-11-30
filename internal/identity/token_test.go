package identity

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestAPIToken(t *testing.T) {
	tok, digest := NewAPIToken()
	if len(tok) != 47 || !strings.HasPrefix(tok, "ssp_") {
		t.Fatalf("token %q: want ssp_ and 43 more characters", tok)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(tok, "ssp_"))
	if err != nil || len(raw) != 32 {
		t.Fatalf("token %q: %d bytes, %v", tok, len(raw), err)
	}
	// The digest covers the whole token, prefix included.
	if digest != HashAPIToken(tok) || digest != HashSessionToken(tok) || len(digest) != 64 || strings.Contains(digest, tok[4:]) {
		t.Fatalf("digest %q is not the SHA-256 hex of the token", digest)
	}
	if HashAPIToken(tok) == HashAPIToken(tok[4:]) {
		t.Fatal("the prefix is not part of the digest")
	}
	if tok2, _ := NewAPIToken(); tok2 == tok {
		t.Fatal("two tokens are equal")
	}
}

func TestNormalizeTokenName(t *testing.T) {
	for in, want := range map[string]string{
		"cli":                     "cli",
		"  formica-playbook \t":   "formica-playbook",
		"ノートPC の CLI":             "ノートPC の CLI",
		strings.Repeat("あ", 64):   strings.Repeat("あ", 64),
		"Claude Code (laptop) #2": "Claude Code (laptop) #2",
	} {
		if got, err := NormalizeTokenName(in); err != nil || got != want {
			t.Errorf("NormalizeTokenName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "   ", strings.Repeat("a", 65), "a\nb", "a\x00b", "a\u0085b", "\xff"} {
		if _, err := NormalizeTokenName(in); !errors.Is(err, ErrInvalidTokenName) {
			t.Errorf("NormalizeTokenName(%q) error = %v, want ErrInvalidTokenName", in, err)
		}
	}
}
