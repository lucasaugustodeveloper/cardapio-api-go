package main

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

var (
	ErrProvisioningDisabled = errors.New("OWNER provisioning is disabled in production")
	ErrDatabaseURLRequired  = errors.New("DATABASE_URL is required")
)

type provisionConfig struct {
	DatabaseURL string
	Name        string
	Email       string
	Password    string
}

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("load .env: %v", err)
	}
	cfg, err := loadProvisionConfig(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		log.Fatal(err)
	}
	if err := auth.ProvisionLocalOwner(ctx, db, cfg.Name, cfg.Email, cfg.Password); err != nil {
		log.Fatal(err)
	}
	log.Print("local OWNER is provisioned")
}

func loadProvisionConfig(getenv func(string) string) (provisionConfig, error) {
	if getenv == nil {
		return provisionConfig{}, errors.New("provisioning configuration source is required")
	}
	environment := strings.ToLower(strings.TrimSpace(getenv("NODE_ENV")))
	if environment == "production" {
		return provisionConfig{}, ErrProvisioningDisabled
	}
	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		return provisionConfig{}, ErrDatabaseURLRequired
	}
	return provisionConfig{
		DatabaseURL: databaseURL,
		Name:        getenv("OWNER_NAME"),
		Email:       getenv("OWNER_EMAIL"),
		Password:    getenv("OWNER_PASSWORD"),
	}, nil
}
