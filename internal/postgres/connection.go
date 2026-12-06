package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Open creates a PostgreSQL pool and verifies that the database is reachable.
// The caller owns the returned pool and must close it when the process stops.
func Open(ctx context.Context, databaseURL string) (*sql.DB, error) {
	parsedURL, err := url.Parse(databaseURL)
	if err != nil || (parsedURL.Scheme != "postgres" && parsedURL.Scheme != "postgresql") || parsedURL.Host == "" {
		return nil, fmt.Errorf("open PostgreSQL connection: invalid database URL")
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL connection")
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("verify PostgreSQL connection")
	}
	return db, nil
}
