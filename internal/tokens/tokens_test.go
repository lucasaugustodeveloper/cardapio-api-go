package tokens

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestGenerateReturnsOpaqueCryptographicallyRandomTokens(t *testing.T) {
	first, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	second, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if first == second {
		t.Fatal("Generate() returned the same token twice")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(first)
	if err != nil || len(decoded) != 32 {
		t.Fatalf("generated token does not encode 32 random bytes: len=%d err=%v", len(decoded), err)
	}
}

func TestHashAndMatchesUseSHA256AndRejectPlaintext(t *testing.T) {
	token := "opaque-test-token"
	hash := Hash(token)
	if len(hash) != 32 {
		t.Fatalf("Hash() length = %d; want 32", len(hash))
	}
	if !Matches(hash, token) {
		t.Fatal("Matches(hash, original token) = false")
	}
	if Matches(hash, "different-token") {
		t.Fatal("Matches(hash, different token) = true")
	}
	if Matches(bytes.Repeat([]byte{0}, 31), token) {
		t.Fatal("Matches() accepted a non-SHA-256-sized hash")
	}
	if bytes.Contains(hash, []byte(token)) {
		t.Fatal("stored token hash contains the plaintext token")
	}
}
