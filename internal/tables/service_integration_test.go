package tables

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestTableQRLifecycleOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)

	created, err := service.Create(ctx, "  Patio  ")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.Label != "Patio" || created.MenuURL != "/mesa/"+created.Token || created.Token == "" {
		t.Fatalf("Create() = %+v, want trimmed label and relative menu URL", created)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "DiningTable" WHERE "id" = $1`, created.ID) })

	var storedHash []byte
	if err := db.QueryRowContext(ctx, `SELECT "qrTokenHash" FROM "DiningTable" WHERE "id" = $1`, created.ID).Scan(&storedHash); err != nil {
		t.Fatalf("read QR hash: %v", err)
	}
	if len(storedHash) != 32 || tokens.Matches(storedHash, created.Token) == false {
		t.Fatalf("stored QR credential is not the token hash")
	}
	var plaintextMatches int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "DiningTable" WHERE "id" = $1 AND "qrTokenHash" = $2`, created.ID, []byte(created.Token)).Scan(&plaintextMatches); err != nil {
		t.Fatalf("check QR plaintext persistence: %v", err)
	}
	if plaintextMatches != 0 {
		t.Fatal("QR token plaintext was stored")
	}

	resolved, err := service.Resolve(ctx, created.Token)
	if err != nil || resolved.Label != "Patio" {
		t.Fatalf("Resolve(valid token) = %+v, %v", resolved, err)
	}
	if _, err := service.Resolve(ctx, "invalid-token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(invalid token) error = %v, want ErrNotFound", err)
	}

	active := false
	listed, err := service.List(ctx, Filters{Active: &active})
	if err != nil {
		t.Fatalf("List(active=false): %v", err)
	}
	if containsTable(listed, created.ID) {
		t.Fatal("List(active=false) included an active table")
	}
	dateFiltered, err := service.List(ctx, Filters{From: "2026-12-01T00:00:00Z", To: "2026-12-31T00:00:00Z"})
	if err != nil || containsTable(dateFiltered, created.ID) {
		t.Fatalf("List(valid date range) = %+v, %v; want no table without a closed account in range", dateFiltered, err)
	}

	if err := service.Deactivate(ctx, created.ID); err != nil {
		t.Fatalf("Deactivate(): %v", err)
	}
	if _, err := service.Resolve(ctx, created.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(deactivated token) error = %v, want ErrNotFound", err)
	}
	inactive := false
	listed, err = service.List(ctx, Filters{Active: &inactive})
	if err != nil || !containsTable(listed, created.ID) {
		t.Fatalf("List(active=false) after deactivation includes table = %v, error = %v", containsTable(listed, created.ID), err)
	}

	rotated, err := service.RotateQRToken(ctx, created.ID)
	if err != nil {
		t.Fatalf("RotateQRToken(): %v", err)
	}
	if rotated.Token == created.Token || rotated.MenuURL != "/mesa/"+rotated.Token {
		t.Fatalf("RotateQRToken() = %+v, want new token and matching menu URL", rotated)
	}
	if _, err := service.Resolve(ctx, created.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(old token after rotation) error = %v, want ErrNotFound", err)
	}
	if _, err := service.Resolve(ctx, rotated.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(inactive rotated token) error = %v, want ErrNotFound", err)
	}

	if err := service.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete(): %v", err)
	}
	var deletedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT "deletedAt" FROM "DiningTable" WHERE "id" = $1`, created.ID).Scan(&deletedAt); err != nil || !deletedAt.Valid {
		t.Fatalf("deletedAt = %v, %v; want logical deletion", deletedAt, err)
	}
	if _, err := service.Resolve(ctx, rotated.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(deleted table token) error = %v, want ErrNotFound", err)
	}
}

func TestTableCreateAndFiltersRejectInvalidInput(t *testing.T) {
	db := openTablesTestDatabase(t)
	service := NewService(db)
	ctx := context.Background()

	for _, label := range []string{"", "   ", strings.Repeat("x", 121)} {
		if _, err := service.Create(ctx, label); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Create(%d characters) error = %v, want ErrInvalidInput", len(label), err)
		}
	}
	if _, err := service.Resolve(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(empty token) error = %v, want ErrNotFound", err)
	}
	if _, err := service.List(ctx, Filters{From: "2026-12-07T00:00:00Z"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("List(from without to) error = %v, want ErrInvalidInput", err)
	}
	if _, err := service.List(ctx, Filters{From: "bad", To: "2026-12-07T00:00:00Z"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("List(invalid date range) error = %v, want ErrInvalidInput", err)
	}
}

func openTablesTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil || !(strings.HasSuffix(parsed.Path, "_test") || strings.EqualFold(strings.TrimPrefix(parsed.Path, "/"), "CardapioTests")) {
		t.Fatal("TEST_DATABASE_URL must target a database named CardapioTests or with a _test suffix")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open table test PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		t.Fatalf("apply table test migrations: %v", err)
	}
	return db
}

func containsTable(tables []Table, id string) bool {
	for _, table := range tables {
		if table.ID == id {
			return true
		}
	}
	return false
}
