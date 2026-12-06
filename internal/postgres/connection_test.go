package postgres

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestOpenRejectsUnavailableDatabaseWithoutExposingCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_, err := Open(ctx, "postgres://cardapio:top-secret@127.0.0.1:1/cardapio?sslmode=disable")
	if err == nil {
		t.Fatal("Open() error = nil, want connection error")
	}
	if strings.Contains(err.Error(), "top-secret") || strings.Contains(err.Error(), "cardapio:top-secret") {
		t.Fatalf("Open() error exposes credentials: %v", err)
	}
}

func TestOpenRejectsMalformedDatabaseURL(t *testing.T) {
	if _, err := Open(context.Background(), "not-a-postgres-url"); err == nil {
		t.Fatal("Open() error = nil, want malformed URL error")
	}
}
