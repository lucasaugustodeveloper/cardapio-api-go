package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/config"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/httpapi"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/menu"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	serverruntime "github.com/lucasaugustodeveloper/cardapio-api-go/internal/runtime"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tables"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("load .env: %v", err)
	}

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	db, err := postgres.Open(startupCtx, cfg.DatabaseURL)
	if err != nil {
		cancelStartup()
		log.Fatal(err)
	}
	if err := postgres.ApplyMigrations(startupCtx, db, migrations.Files); err != nil {
		cancelStartup()
		_ = db.Close()
		log.Fatal(err)
	}
	cancelStartup()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := newHTTPServer(cfg, db)
	if err := serverruntime.RunHTTPServer(ctx, server, db); err != nil {
		log.Fatal(err)
	}
}

func newHTTPServer(cfg config.Config, db *sql.DB) *http.Server {
	handler := httpapi.NewRouterWithCatalogAndOrders(
		cfg.CORSOrigins,
		cfg.Environment,
		cfg.AuthCookieSameSite,
		auth.NewService(db, []byte(cfg.JWTSecret), nil),
		menu.NewService(db),
		orders.NewService(db),
		tables.NewService(db),
	)
	return &http.Server{
		Addr:    fmt.Sprintf("0.0.0.0:%d", cfg.Port),
		Handler: postgres.ScopeMiddleware(db)(handler),
	}
}
