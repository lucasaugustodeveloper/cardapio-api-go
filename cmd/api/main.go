package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/config"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/httpapi"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	serverruntime "github.com/lucasaugustodeveloper/cardapio-api-go/internal/runtime"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func main() {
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
	server := &http.Server{
		Addr:    fmt.Sprintf("0.0.0.0:%d", cfg.Port),
		Handler: httpapi.NewRouterWithConfig(cfg.CORSOrigins, cfg.Environment),
	}
	if err := serverruntime.RunHTTPServer(ctx, server, db); err != nil {
		log.Fatal(err)
	}
}
