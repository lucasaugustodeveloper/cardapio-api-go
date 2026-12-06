package postgres

import (
	"context"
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
}

func fstestMap(files map[string]string) fs.FS {
	entries := make(map[string]*fstest.MapFile, len(files))
	for name, content := range files {
		entries[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fstest.MapFS(entries)
}
