// Package tokens creates opaque credentials and derives safe database values.
package tokens

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"io"
)

const tokenBytes = 32

// Generate returns a 256-bit cryptographically random URL-safe token.
func Generate() (string, error) {
	var raw [tokenBytes]byte
	if _, err := io.ReadFull(rand.Reader, raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// Hash returns the SHA-256 digest suitable for persistence instead of token text.
func Hash(token string) []byte {
	digest := sha256.Sum256([]byte(token))
	return digest[:]
}

// Matches compares a persisted SHA-256 digest with a candidate token in constant time.
func Matches(expectedHash []byte, candidate string) bool {
	if len(expectedHash) != sha256.Size {
		return false
	}
	actualHash := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(expectedHash, actualHash[:]) == 1
}
