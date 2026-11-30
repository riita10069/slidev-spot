package decks

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeDeckName(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"  Sales pitch ", "Sales pitch"},
		{"営業資料 2026", "営業資料 2026"},
		{"Q3", "Q3"},
		{"q3", "q3"}, // case-sensitive: kept as it is
		{strings.Repeat("あ", 64), strings.Repeat("あ", 64)},
	} {
		got, err := NormalizeDeckName(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("NormalizeDeckName(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	for _, in := range []string{"", "   ", strings.Repeat("あ", 65), "a\tb", "a\x00b", "a\u0085b", "bad\xffutf8"} {
		if _, err := NormalizeDeckName(in); !errors.Is(err, ErrInvalidName) {
			t.Errorf("NormalizeDeckName(%q) error = %v, want ErrInvalidName", in, err)
		}
	}
	if ErrInvalidName.Code() != "invalid_name" {
		t.Errorf("code = %q", ErrInvalidName.Code())
	}
}

func TestNewID(t *testing.T) {
	a, b := newID(), newID()
	if len(a) != 16 || strings.Trim(a, "0123456789abcdef") != "" || a == b {
		t.Errorf("newID() = %q, %q", a, b)
	}
}
