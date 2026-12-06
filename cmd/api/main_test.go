package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/config"
)

func TestNewHTTPServerWiresRootAndAuthenticatedOrderAndTableRoutes(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://test:test@localhost:5432/cardapio_test?sslmode=disable")
	if err != nil {
		t.Fatalf("open lazy test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	server := newHTTPServer(config.Config{
		Port:               4312,
		Environment:        "development",
		CORSOrigins:        []string{"http://localhost:5173"},
		AuthCookieSameSite: "strict",
		JWTSecret:          "0123456789abcdef0123456789abcdef",
	}, db)

	if server.Addr != "0.0.0.0:4312" {
		t.Fatalf("server address = %q, want %q", server.Addr, "0.0.0.0:4312")
	}
	root := httptest.NewRecorder()
	server.Handler.ServeHTTP(root, httptest.NewRequest(http.MethodGet, "/", nil))
	if root.Code != http.StatusOK || root.Body.String() != `{"message":"Enjoy the silence...","version":"0.1.0"}` {
		t.Fatalf("GET / status=%d body=%q", root.Code, root.Body.String())
	}
	orders := httptest.NewRecorder()
	server.Handler.ServeHTTP(orders, httptest.NewRequest(http.MethodGet, "/orders", nil))
	if orders.Code != http.StatusUnauthorized {
		t.Fatalf("GET /orders without credentials status=%d body=%q, want registered protected route", orders.Code, orders.Body.String())
	}
	tables := httptest.NewRecorder()
	server.Handler.ServeHTTP(tables, httptest.NewRequest(http.MethodGet, "/tables", nil))
	if tables.Code != http.StatusUnauthorized {
		t.Fatalf("GET /tables without credentials status=%d body=%q, want registered protected route", tables.Code, tables.Body.String())
	}
}
