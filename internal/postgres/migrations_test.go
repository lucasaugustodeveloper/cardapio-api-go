package postgres

import (
	"context"
	"database/sql"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestLoadMigrationsSortsByVersionAndRejectsDuplicates(t *testing.T) {
	files := fstestMap(map[string]string{
		"002_second.sql": "SELECT 2;",
		"001_first.sql":  "SELECT 1;",
	})
	loaded, err := loadMigrations(files)
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(loaded) != 2 || loaded[0].version != 1 || loaded[1].version != 2 {
		t.Fatalf("migration order = %#v, want versions 1 then 2", loaded)
	}

	duplicates := fstestMap(map[string]string{
		"001_first.sql":  "SELECT 1;",
		"001_second.sql": "SELECT 2;",
	})
	if _, err := loadMigrations(duplicates); err == nil {
		t.Fatal("loadMigrations() error = nil, want duplicate version error")
	}
}

func TestEmbeddedInitialMigrationDefinesDomainSchema(t *testing.T) {
	loaded, err := loadMigrations(migrations.Files)
	if err != nil {
		t.Fatalf("load embedded migrations: %v", err)
	}
	if len(loaded) == 0 {
		t.Fatal("embedded migrations are empty")
	}

	joined := strings.Join(func() []string {
		contents := make([]string, len(loaded))
		for i, item := range loaded {
			contents[i] = item.sql
		}
		return contents
	}(), "\n")
	required := []string{
		`CREATE TABLE "User"`,
		`CREATE TABLE "RefreshTokenFamily"`,
		`CREATE TABLE "RefreshToken"`,
		`CREATE TABLE "Category"`,
		`CREATE TABLE "Product"`,
		`CREATE TABLE "DiningTable"`,
		`CREATE TABLE "TableAccount"`,
		`CREATE TABLE "TableOrderSession"`,
		`CREATE TABLE "TableOrderParticipant"`,
		`CREATE TABLE "TableOrderItem"`,
		`CREATE TABLE "Order"`,
		`CREATE TABLE "OrderItem"`,
		`users_email_unique`,
		`users_role_check`,
		`table_accounts_one_active_per_table`,
		`table_order_sessions_one_active_per_table`,
		`table_order_items_participant_product_unique`,
	}
	for _, fragment := range required {
		if !strings.Contains(joined, fragment) {
			t.Errorf("embedded migrations do not contain %q", fragment)
		}
	}
}

func TestApplyMigrationsOnDedicatedPostgresDatabase(t *testing.T) {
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
	db, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test PostgreSQL: %v", err)
	}
	defer db.Close()
	if err := ApplyMigrations(ctx, db, migrations.Files); err != nil {
		t.Fatalf("ApplyMigrations() error = %v", err)
	}
	var tableExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&tableExists); err != nil {
		t.Fatalf("query migration history: %v", err)
	}
	if !tableExists {
		t.Fatal("migration history table was not created")
	}
	assertInitialSchema(t, ctx, db)
	assertStandaloneOrderCompatibility(t, ctx, db)
	assertScopedConnectionLifecycle(t, ctx, db)
}

func assertStandaloneOrderCompatibility(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var orderID string
	if err := db.QueryRowContext(ctx, `
		INSERT INTO "Order" ("customerName", "subtotalCents", "totalCents", "trackingTokenHash")
		VALUES ('Legacy order', 100, 100, decode(md5(random()::text) || md5(clock_timestamp()::text), 'hex'))
		RETURNING "id"::text`).Scan(&orderID); err != nil {
		t.Fatalf("insert standalone order after table schema migration: %v", err)
	}
	defer func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, orderID) }()
	var hasTable, hasAccount, hasSession, hasParticipant bool
	if err := db.QueryRowContext(ctx, `
		SELECT "tableId" IS NOT NULL, "accountId" IS NOT NULL, "sessionId" IS NOT NULL, "participantId" IS NOT NULL
		FROM "Order" WHERE "id" = $1`, orderID).Scan(&hasTable, &hasAccount, &hasSession, &hasParticipant); err != nil {
		t.Fatalf("read standalone order table links: %v", err)
	}
	if hasTable || hasAccount || hasSession || hasParticipant {
		t.Fatalf("standalone order unexpectedly has table links: table=%v account=%v session=%v participant=%v", hasTable, hasAccount, hasSession, hasParticipant)
	}
}

func assertScopedConnectionLifecycle(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	baseline := db.Stats().InUse
	scope, err := NewScope(ctx, db)
	if err != nil {
		t.Fatalf("NewScope() error = %v", err)
	}
	if got := db.Stats().InUse; got != baseline {
		t.Fatalf("scope acquired connection eagerly: in-use=%d baseline=%d", got, baseline)
	}
	var echoed int
	if err := scope.QueryRowContext(ctx, `SELECT $1::integer`, 42).Scan(&echoed); err != nil {
		t.Fatalf("parameterized scoped query: %v", err)
	}
	if echoed != 42 {
		t.Fatalf("scoped query returned %d; want 42", echoed)
	}
	if got := db.Stats().InUse; got != baseline+1 {
		t.Fatalf("in-use connections after query = %d; want %d", got, baseline+1)
	}
	if err := scope.Close(); err != nil {
		t.Fatalf("close persistence scope: %v", err)
	}
	if got := db.Stats().InUse; got != baseline {
		t.Fatalf("in-use connections after release = %d; want %d", got, baseline)
	}
}

func assertInitialSchema(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()

	entities := []string{
		"User", "RefreshTokenFamily", "RefreshToken", "Category", "Product",
		"DiningTable", "TableAccount", "TableOrderSession", "TableOrderParticipant",
		"TableOrderItem", "Order", "OrderItem",
	}
	for _, entity := range entities {
		var exists bool
		query := `SELECT to_regclass('public."` + entity + `"') IS NOT NULL`
		if err := db.QueryRowContext(ctx, query).Scan(&exists); err != nil {
			t.Fatalf("check %s table: %v", entity, err)
		}
		if !exists {
			t.Errorf("migration did not create %s table", entity)
		}
	}

	constraints := []struct {
		table string
		name  string
	}{
		{"User", "users_email_unique"},
		{"User", "users_role_check"},
		{"Product", "products_category_id_fkey"},
		{"TableOrderItem", "table_order_items_participant_product_unique"},
	}
	for _, constraint := range constraints {
		var exists bool
		if err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_constraint
				WHERE conrelid = to_regclass($1) AND conname = $2
			)`, `public."`+constraint.table+`"`, constraint.name).Scan(&exists); err != nil {
			t.Fatalf("check constraint %s: %v", constraint.name, err)
		}
		if !exists {
			t.Errorf("migration did not create constraint %s on %s", constraint.name, constraint.table)
		}
	}

	indexes := []string{"table_accounts_one_active_per_table", "table_order_sessions_one_active_per_table", "users_email_lower_unique"}
	for _, index := range indexes {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, `public."`+index+`"`).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", index, err)
		}
		if !exists {
			t.Errorf("migration did not create partial unique index %s", index)
		}
	}
}

func fstestMap(files map[string]string) fs.FS {
	entries := make(map[string]*fstest.MapFile, len(files))
	for name, content := range files {
		entries[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fstest.MapFS(entries)
}
