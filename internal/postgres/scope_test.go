package postgres

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScopeMiddlewareCreatesLazyScopeAndReleasesIt(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://cardapio:secret@127.0.0.1:1/cardapio?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()

	var requestScope *Scope
	handler := ScopeMiddleware(db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, ok := FromContext(r.Context())
		if !ok {
			t.Error("FromContext() did not find request scope")
			return
		}
		requestScope = scope
		if scope.conn != nil {
			t.Error("request scope opened a database connection before use")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

	if response.Code != http.StatusNoContent {
		t.Fatalf("response status = %d; want %d", response.Code, http.StatusNoContent)
	}
	if requestScope == nil || !requestScope.closed {
		t.Fatal("request scope was not released after handler returned")
	}
	if got := db.Stats().OpenConnections; got != 0 {
		t.Fatalf("open connections = %d; want 0", got)
	}
}

func TestScopeRejectsOperationsAfterRelease(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://cardapio:secret@127.0.0.1:1/cardapio?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()

	scope, err := NewScope(context.Background(), db)
	if err != nil {
		t.Fatalf("NewScope() error = %v", err)
	}
	if err := scope.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := scope.ExecContext(context.Background(), "SELECT 1"); err == nil {
		t.Fatal("ExecContext() after Close() error = nil; want error")
	}
}

func TestScopePropagatesRequestCancellation(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://cardapio:secret@127.0.0.1:1/cardapio?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	scope, err := NewScope(ctx, db)
	if err != nil {
		t.Fatalf("NewScope() error = %v", err)
	}
	cancel()
	if _, err := scope.Conn(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Conn() after request cancellation error = %v; want context.Canceled", err)
	}
}
