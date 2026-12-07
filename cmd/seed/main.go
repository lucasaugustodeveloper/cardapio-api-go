package main

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/seed"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

var (
	errSeedDisabled        = errors.New("demo seed is allowed only in development")
	errDatabaseURLRequired = errors.New("DATABASE_URL is required")
)

type seedConfig struct {
	DatabaseURL string
	Environment string
}

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("load .env: %v", err)
	}
	cfg, err := loadSeedConfig(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		log.Fatal(err)
	}
	if err := seed.Apply(ctx, db); err != nil {
		log.Fatal(err)
	}
	log.Printf("local demo data is ready (environment=%s)", cfg.Environment)
}

func loadSeedConfig(getenv func(string) string) (seedConfig, error) {
	if getenv == nil {
		return seedConfig{}, errors.New("seed configuration source is required")
	}
	environment := strings.ToLower(strings.TrimSpace(getenv("NODE_ENV")))
	if environment == "" {
		environment = "development"
	}
	if environment != "development" {
		return seedConfig{}, errSeedDisabled
	}
	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		return seedConfig{}, errDatabaseURLRequired
	}
	return seedConfig{DatabaseURL: databaseURL, Environment: environment}, nil
}
