package seed

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestApplyIsRepeatableAndCreatesLocalDemoFlowOnPostgres(t *testing.T) {
	db := openSeedTestDatabase(t)
	ctx := context.Background()
	t.Cleanup(func() { cleanupSeedFixtures(t, db) })

	if err := Apply(ctx, db); err != nil {
		t.Fatalf("Apply(first run): %v", err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("Apply(second run): %v", err)
	}

	for _, check := range []struct {
		name  string
		query string
		value string
		want  int
	}{
		{"demo user", `SELECT count(*) FROM "User" WHERE lower("email") = $1`, DemoEmail, 1},
		{"demo category", `SELECT count(*) FROM "Category" WHERE "name" = $1`, "Demonstração local", 1},
		{"demo product", `SELECT count(*) FROM "Product" WHERE "name" = $1`, "Café de demonstração", 1},
		{"demo table", `SELECT count(*) FROM "DiningTable" WHERE "label" = $1`, "Mesa de demonstração", 1},
		{"demo account", `SELECT count(*) FROM "TableAccount" a JOIN "DiningTable" t ON t."id" = a."tableId" WHERE t."label" = $1`, "Mesa de demonstração", 1},
		{"demo session", `SELECT count(*) FROM "TableOrderSession" s JOIN "DiningTable" t ON t."id" = s."tableId" WHERE t."label" = $1`, "Mesa de demonstração", 1},
		{"demo order", `SELECT count(*) FROM "Order" o JOIN "TableOrderSession" s ON s."id" = o."sessionId" JOIN "DiningTable" t ON t."id" = s."tableId" WHERE t."label" = $1`, "Mesa de demonstração", 1},
	} {
		t.Run(check.name, func(t *testing.T) {
			var got int
			if err := db.QueryRowContext(ctx, check.query, check.value).Scan(&got); err != nil {
				t.Fatalf("count seeded %s: %v", check.name, err)
			}
			if got != check.want {
				t.Fatalf("seeded %s count = %d, want %d", check.name, got, check.want)
			}
		})
	}

	session, err := auth.NewService(db, []byte(strings.Repeat("seed-test-secret-", 3)), nil).Login(ctx, DemoEmail, DemoPassword)
	if err != nil || session.AccessToken == "" || session.Role != auth.RoleManager {
		t.Fatalf("demo login = role %q, token present %t, error %v; want working MANAGER credentials", session.Role, session.AccessToken != "", err)
	}
}

func cleanupSeedFixtures(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	for _, item := range []struct {
		table string
		id    string
	}{
		{"Order", demoOrderID},
		{"TableOrderParticipant", demoParticipantID},
		{"TableOrderSession", demoSessionID},
		{"TableAccount", demoAccountID},
		{"DiningTable", demoTableID},
		{"Product", demoProductID},
		{"Category", demoCategoryID},
		{"User", demoUserID},
	} {
		if _, err := db.ExecContext(ctx, `DELETE FROM "`+item.table+`" WHERE "id" = $1`, item.id); err != nil {
			t.Errorf("clean seeded %s: %v", item.table, err)
		}
	}
}

func openSeedTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	if !strings.EqualFold(parsed.Path, "/CardapioTests") && !strings.HasSuffix(strings.ToLower(parsed.Path), "_test") {
		t.Fatal("TEST_DATABASE_URL must target a database named CardapioTests or with a _test suffix")
	}
	db, err := postgres.Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := postgres.ApplyMigrations(context.Background(), db, migrations.Files); err != nil {
		_ = db.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
