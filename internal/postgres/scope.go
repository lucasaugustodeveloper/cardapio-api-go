package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sync"
)

var ErrScopeClosed = errors.New("persistence scope is closed")

type scopeContextKey struct{}

// Scope owns one lazily acquired PostgreSQL connection for a request. Queries
// still receive the operation context so cancellation reaches database/sql.
type Scope struct {
	parent context.Context
	db     *sql.DB

	mu     sync.Mutex
	conn   *sql.Conn
	closed bool
}

// NewScope creates a request scope without opening a database connection.
func NewScope(parent context.Context, db *sql.DB) (*Scope, error) {
	if parent == nil {
		return nil, fmt.Errorf("create persistence scope: context is required")
	}
	if db == nil {
		return nil, fmt.Errorf("create persistence scope: database is required")
	}
	return &Scope{parent: parent, db: db}, nil
}

// Conn returns the scope's connection, acquiring it from the pool on first use.
func (s *Scope) Conn(ctx context.Context) (*sql.Conn, error) {
	if s == nil {
		return nil, ErrScopeClosed
	}
	if ctx == nil {
		return nil, fmt.Errorf("acquire persistence connection: context is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrScopeClosed
	}
	if err := s.parent.Err(); err != nil {
		return nil, err
	}
	if s.conn != nil {
		return s.conn, nil
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire persistence connection: %w", err)
	}
	s.conn = conn
	return conn, nil
}

func (s *Scope) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	conn, err := s.Conn(ctx)
	if err != nil {
		return nil, err
	}
	return conn.ExecContext(ctx, query, args...)
}

func (s *Scope) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	conn, err := s.Conn(ctx)
	if err != nil {
		return nil, err
	}
	return conn.QueryContext(ctx, query, args...)
}

// QueryRowContext returns a row wrapper so connection-acquisition failures are
// preserved and surfaced by Scan.
func (s *Scope) QueryRowContext(ctx context.Context, query string, args ...any) ScopedRow {
	conn, err := s.Conn(ctx)
	if err != nil {
		return ScopedRow{err: err}
	}
	return ScopedRow{row: conn.QueryRowContext(ctx, query, args...)}
}

func (s *Scope) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	conn, err := s.Conn(ctx)
	if err != nil {
		return nil, err
	}
	return conn.BeginTx(ctx, opts)
}

// Close releases the acquired connection to the pool and is safe to call more
// than once. A scope that has been closed cannot acquire another connection.
func (s *Scope) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.conn == nil {
		return nil
	}
	return s.conn.Close()
}

// ScopedRow carries errors raised before a database/sql row could be created.
type ScopedRow struct {
	row *sql.Row
	err error
}

func (r ScopedRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return r.row.Scan(dest...)
}

// ScopeMiddleware creates one lazy persistence scope per HTTP request and
// returns its connection to the pool when the handler finishes.
func ScopeMiddleware(db *sql.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scope, err := NewScope(r.Context(), db)
			if err != nil {
				http.Error(w, "Persistence unavailable", http.StatusInternalServerError)
				return
			}
			defer scope.Close()
			ctx := context.WithValue(r.Context(), scopeContextKey{}, scope)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// FromContext retrieves the request persistence scope, if one was installed.
func FromContext(ctx context.Context) (*Scope, bool) {
	if ctx == nil {
		return nil, false
	}
	scope, ok := ctx.Value(scopeContextKey{}).(*Scope)
	return scope, ok && scope != nil
}
