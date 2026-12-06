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

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("load .env: %v", err)
	}
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("NODE_ENV")))
	if environment == "production" {
		log.Fatal("OWNER provisioning is disabled in production")
	}
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		log.Fatal(err)
	}
	if err := auth.ProvisionLocalOwner(ctx, db, os.Getenv("OWNER_NAME"), os.Getenv("OWNER_EMAIL"), os.Getenv("OWNER_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	log.Print("local OWNER is provisioned")
}
