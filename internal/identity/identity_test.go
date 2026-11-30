package identity

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func testHasher(t *testing.T) *Hasher {
	t.Helper()
	h, err := NewHasher(MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHashVerifyRoundTrip(t *testing.T) {
	h := testHasher(t)
	pw := "correct horse battery"
	hash, err := h.Hash(pw)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Verify(hash, pw) {
		t.Fatal("right password did not verify")
	}
	if h.Verify(hash, "correct horse batterY") {
		t.Fatal("wrong password verified")
	}
	if hash == pw || strings.Contains(hash, pw) {
		t.Fatalf("hash %q exposes the plaintext", hash)
	}
	other, _ := h.Hash(pw)
	if other == hash {
		t.Fatal("two hashes of the same password are equal; salt missing")
	}
}

func TestHashUsesCost(t *testing.T) {
	h := testHasher(t)
	hash, _ := h.Hash("12345678")
	if !strings.HasPrefix(hash, fmt.Sprintf("$2a$%02d$", MinCost)) {
		t.Fatalf("hash %q does not use cost %d", hash, MinCost)
	}
	for _, c := range []int{MinCost - 1, 32} {
		if _, err := NewHasher(c); err == nil {
			t.Fatalf("cost %d accepted", c)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	h := testHasher(t)
	for _, pw := range []string{"", "1234567", strings.Repeat("a", 73), strings.Repeat("あ", 25)} {
		if _, err := h.Hash(pw); !errors.Is(err, ErrInvalidPassword) {
			t.Errorf("Hash(%d bytes) err = %v, want invalid_password", len(pw), err)
		}
	}
	for _, pw := range []string{"12345678", strings.Repeat("a", 72), strings.Repeat("あ", 24)} {
		if _, err := h.Hash(pw); err != nil {
			t.Errorf("Hash(%d bytes) err = %v", len(pw), err)
		}
	}
}

func TestVerifyUnknownAndBroken(t *testing.T) {
	h := testHasher(t)
	if h.Verify("", "whatever123") {
		t.Fatal("empty hash (unknown user) verified")
	}
	if h.Verify("not-a-bcrypt-hash", "whatever123") {
		t.Fatal("malformed hash verified")
	}
	hash, _ := h.Hash(strings.Repeat("a", 72))
	if h.Verify(hash, strings.Repeat("a", 73)) {
		t.Fatal("a 73-byte password matched its 72-byte prefix")
	}
}

func TestParseRole(t *testing.T) {
	for _, s := range []string{"admin", "user"} {
		r, err := ParseRole(s)
		if err != nil || string(r) != s {
			t.Errorf("ParseRole(%q) = %q, %v", s, r, err)
		}
	}
	for _, s := range []string{"", "Admin", "USER", "owner", "admin ", "root"} {
		if _, err := ParseRole(s); !errors.Is(err, ErrInvalidRole) {
			t.Errorf("ParseRole(%q) err = %v, want invalid_role", s, err)
		}
	}
}

func TestCanRemoveUser(t *testing.T) {
	admin := User{ID: 1, Username: "a", Role: RoleAdmin}
	user := User{ID: 2, Username: "u", Role: RoleUser}
	if err := CanRemoveUser(admin, 1); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("last admin: err = %v, want last_admin", err)
	}
	if err := CanRemoveUser(admin, 0); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("zero admins: err = %v, want last_admin", err)
	}
	if err := CanRemoveUser(admin, 2); err != nil {
		t.Errorf("two admins: err = %v", err)
	}
	for _, n := range []int{0, 1, 2} {
		if err := CanRemoveUser(user, n); err != nil {
			t.Errorf("user with %d admins: err = %v", n, err)
		}
	}
}

func TestNormalizeUsername(t *testing.T) {
	ok := map[string]string{
		"alice":                 "alice",
		"  Alice.B_c-9  ":       "alice.b_c-9",
		"ALICE":                 "alice",
		"a":                     "a",
		strings.Repeat("x", 64): strings.Repeat("x", 64),
	}
	for in, want := range ok {
		got, err := NormalizeUsername(in)
		if err != nil || got != want {
			t.Errorf("NormalizeUsername(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{"", "   ", strings.Repeat("x", 65), "a b", "a@b", "名前", "\u212Aelvin", "a/b", "a\x00"}
	for _, in := range bad {
		if _, err := NormalizeUsername(in); !errors.Is(err, ErrInvalidUsername) {
			t.Errorf("NormalizeUsername(%q) err = %v, want invalid_username", in, err)
		}
	}
}

func TestNormalizeGroupName(t *testing.T) {
	ok := map[string]string{
		" Design ":              "Design",
		"開発チーム":                 "開発チーム",
		strings.Repeat("あ", 64): strings.Repeat("あ", 64),
	}
	for in, want := range ok {
		got, err := NormalizeGroupName(in)
		if err != nil || got != want {
			t.Errorf("NormalizeGroupName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", strings.Repeat("あ", 65), "a\nb", "a\u0085b", "a\x7fb", "\xff"} {
		if _, err := NormalizeGroupName(in); !errors.Is(err, ErrInvalidGroupName) {
			t.Errorf("NormalizeGroupName(%q) err = %v, want invalid_group_name", in, err)
		}
	}
}

func TestNormalizeSSOUsername(t *testing.T) {
	ok := map[string]string{
		" Alice@Example.COM ":    "Alice@Example.COM",
		"山田 太郎":                  "山田 太郎",
		"o'brien+team@x.example": "o'brien+team@x.example",
		strings.Repeat("あ", 254): strings.Repeat("あ", 254),
	}
	for in, want := range ok {
		got, err := NormalizeSSOUsername(in)
		if err != nil || got != want {
			t.Errorf("NormalizeSSOUsername(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", strings.Repeat("a", 255), "a\nb", "a\u0085b", "a\x00b", "\xff"} {
		if _, err := NormalizeSSOUsername(in); !errors.Is(err, ErrInvalidUsername) {
			t.Errorf("NormalizeSSOUsername(%q) err = %v, want invalid_username", in, err)
		}
	}
}

func TestUserAndGroupKinds(t *testing.T) {
	if (User{Username: "admin"}).IsSSO() {
		t.Error("a local user is SSO")
	}
	if !(User{Username: "admin", Issuer: "https://idp.example", Subject: "1"}).IsSSO() {
		t.Error("an SSO user is not SSO")
	}
	if (Group{Source: GroupLocal}).IsIdP() || !(Group{Source: GroupIdP}).IsIdP() {
		t.Error("IsIdP does not follow Source")
	}
}

func TestSessionToken(t *testing.T) {
	tok, digest := NewSessionToken()
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil || len(raw) != 32 {
		t.Fatalf("token %q: %d bytes, %v", tok, len(raw), err)
	}
	if digest != HashSessionToken(tok) || len(digest) != 64 || strings.Contains(digest, tok) {
		t.Fatalf("digest %q is not the SHA-256 hex of the token", digest)
	}
	// Known vector: SHA-256("abc").
	if got := HashSessionToken("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("HashSessionToken(abc) = %s", got)
	}
	tok2, _ := NewSessionToken()
	if tok2 == tok {
		t.Fatal("two tokens are equal")
	}
}

func TestErrorCodes(t *testing.T) {
	want := map[*Error]string{
		ErrInvalidUsername:  "invalid_username",
		ErrInvalidPassword:  "invalid_password",
		ErrInvalidRole:      "invalid_role",
		ErrUsernameTaken:    "username_taken",
		ErrGroupNameTaken:   "group_name_taken",
		ErrInvalidGroupName: "invalid_group_name",
		ErrLastAdmin:        "last_admin",
		ErrNotFound:         "not_found",
		ErrIdPGroup:         "idp_group",
		ErrInvalidTokenName: "invalid_token_name",
	}
	for e, code := range want {
		if e.Code() != code || e.Error() != code {
			t.Errorf("code = %q, want %q", e.Code(), code)
		}
	}
	var de *Error
	if !errors.As(fmt.Errorf("wrap: %w", ErrLastAdmin), &de) || de.Code() != "last_admin" {
		t.Fatal("wrapped error lost its code")
	}
}
