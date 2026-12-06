package auth

import (
	"strings"
	"testing"
)

func TestPasswordHasherStoresSaltedNonReversibleHash(t *testing.T) {
	hasher := NewPasswordHasher()
	password := "CardapioDemo2026!"

	first, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	second, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("second Hash() error = %v", err)
	}
	if first == second {
		t.Fatal("Hash() returned identical values; each password hash must use a fresh salt")
	}
	if strings.Contains(first, password) {
		t.Fatal("password hash contains the original password")
	}
	if err := hasher.Verify(first, password); err != nil {
		t.Fatalf("Verify() rejected the original password: %v", err)
	}
	if err := hasher.Verify(first, "another-password"); err == nil {
		t.Fatal("Verify() accepted a different password")
	}
}

func TestValidatePasswordLengthUsesUTF8Characters(t *testing.T) {
	valid := strings.Repeat("é", 12)
	if err := ValidatePassword(valid); err != nil {
		t.Fatalf("ValidatePassword() rejected 12 UTF-8 characters: %v", err)
	}
	for _, password := range []string{strings.Repeat("a", 11), strings.Repeat("a", 129)} {
		if err := ValidatePassword(password); err == nil {
			t.Errorf("ValidatePassword(%d characters) error = nil", len([]rune(password)))
		}
	}
}
