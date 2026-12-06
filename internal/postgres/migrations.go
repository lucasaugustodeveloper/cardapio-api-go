package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

type migration struct {
	version int64
	name    string
	sql     string
}

const migrationLockID int64 = 0x70617261706F

// ApplyMigrations applies each embedded SQL migration once. Each migration and
// its history record commit atomically.
func ApplyMigrations(ctx context.Context, db *sql.DB, source fs.FS) error {
	if db == nil {
		return fmt.Errorf("apply migrations: database is required")
	}
	migrations, err := loadMigrations(source)
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version BIGINT PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("prepare migration history")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration run")
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockID); err != nil {
		return fmt.Errorf("lock migration runner: %w", err)
	}

	for _, item := range migrations {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, item.version).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %s", item.name)
		}
		if exists {
			continue
		}
		if _, err := tx.ExecContext(ctx, item.sql); err != nil {
			return fmt.Errorf("execute migration %s", item.name)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`, item.version, item.name); err != nil {
			return fmt.Errorf("record migration %s", item.name)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration run")
	}
	return nil
}

func loadMigrations(source fs.FS) ([]migration, error) {
	if source == nil {
		return nil, fmt.Errorf("migration source is required")
	}
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return nil, err
	}
	result := make([]migration, 0, len(entries))
	versions := make(map[int64]struct{}, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name()) != ".sql" {
			continue
		}
		name := entry.Name()
		separator := strings.IndexByte(name, '_')
		if separator < 1 {
			return nil, fmt.Errorf("migration %q must use <version>_<name>.sql", name)
		}
		version, err := strconv.ParseInt(name[:separator], 10, 64)
		if err != nil || version < 1 {
			return nil, fmt.Errorf("migration %q has an invalid version", name)
		}
		if _, duplicate := versions[version]; duplicate {
			return nil, fmt.Errorf("migration version %d is duplicated", version)
		}
		versions[version] = struct{}{}
		contents, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(string(contents)) == "" {
			return nil, fmt.Errorf("migration %q is empty", name)
		}
		result = append(result, migration{version: version, name: name, sql: string(contents)})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].version < result[j].version })
	return result, nil
}
