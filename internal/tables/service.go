package tables

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
)

var (
	ErrInvalidInput = errors.New("invalid table input")
	ErrNotFound     = errors.New("table not found")
)

type Service struct{ db *sql.DB }

func NewService(db *sql.DB) *Service { return &Service{db: db} }

type Table struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type CreatedTable struct {
	Table
	Token   string `json:"-"`
	MenuURL string `json:"menuUrl"`
}

type Filters struct {
	Active *bool
	From   string
	To     string
}

func (s *Service) Create(ctx context.Context, label string) (CreatedTable, error) {
	label = strings.TrimSpace(label)
	if s == nil || s.db == nil {
		return CreatedTable{}, errors.New("tables database is unavailable")
	}
	if utf8.RuneCountInString(label) < 1 || utf8.RuneCountInString(label) > 120 {
		return CreatedTable{}, ErrInvalidInput
	}
	token, err := tokens.Generate()
	if err != nil {
		return CreatedTable{}, fmt.Errorf("generate table QR token: %w", err)
	}
	var result CreatedTable
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO "DiningTable" ("label", "qrTokenHash") VALUES ($1, $2)
		RETURNING "id"::text, "label", "active", "createdAt", "updatedAt"`, label, tokens.Hash(token)).
		Scan(&result.ID, &result.Label, &result.Active, &result.CreatedAt, &result.UpdatedAt)
	if err != nil {
		return CreatedTable{}, fmt.Errorf("create table: %w", err)
	}
	result.Token = token
	result.MenuURL = "/mesa/" + token
	return result, nil
}

func (s *Service) Resolve(ctx context.Context, token string) (Table, error) {
	if s == nil || s.db == nil || token == "" {
		return Table{}, ErrNotFound
	}
	var result Table
	err := s.db.QueryRowContext(ctx, `
		SELECT "id"::text, "label", "active", "createdAt", "updatedAt"
		FROM "DiningTable" WHERE "qrTokenHash" = $1 AND "active" = TRUE AND "deletedAt" IS NULL`, tokens.Hash(token)).
		Scan(&result.ID, &result.Label, &result.Active, &result.CreatedAt, &result.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Table{}, ErrNotFound
	}
	if err != nil {
		return Table{}, fmt.Errorf("resolve table QR: %w", err)
	}
	return result, nil
}

func (s *Service) List(ctx context.Context, filters Filters) ([]Table, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("tables database is unavailable")
	}
	if (filters.From == "") != (filters.To == "") {
		return nil, ErrInvalidInput
	}
	var from, to time.Time
	hasDateRange := filters.From != ""
	if hasDateRange {
		var err error
		from, err = time.Parse(time.RFC3339, filters.From)
		if err != nil {
			return nil, ErrInvalidInput
		}
		to, err = time.Parse(time.RFC3339, filters.To)
		if err != nil || !from.Before(to) {
			return nil, ErrInvalidInput
		}
	}
	query := `SELECT t."id"::text, t."label", t."active", t."createdAt", t."updatedAt"
		FROM "DiningTable" t WHERE t."deletedAt" IS NULL`
	args := make([]any, 0, 3)
	if filters.Active != nil {
		args = append(args, *filters.Active)
		query += fmt.Sprintf(` AND t."active" = $%d`, len(args))
	}
	if hasDateRange {
		args = append(args, from, to)
		query += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM "TableAccount" a WHERE a."tableId" = t."id" AND a."closedAt" >= $%d AND a."closedAt" < $%d)`, len(args)-1, len(args))
	}
	query += ` ORDER BY t."createdAt", t."id"`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()
	result := make([]Table, 0)
	for rows.Next() {
		var table Table
		if err := rows.Scan(&table.ID, &table.Label, &table.Active, &table.CreatedAt, &table.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan table: %w", err)
		}
		result = append(result, table)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read tables: %w", err)
	}
	return result, nil
}

func (s *Service) Deactivate(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return errors.New("tables database is unavailable")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE "DiningTable" SET "active" = FALSE, "updatedAt" = now() WHERE "id" = $1 AND "deletedAt" IS NULL`, id)
	if err != nil {
		return fmt.Errorf("deactivate table: %w", err)
	}
	return requireTableAffected(result)
}

func (s *Service) RotateQRToken(ctx context.Context, id string) (CreatedTable, error) {
	if s == nil || s.db == nil {
		return CreatedTable{}, errors.New("tables database is unavailable")
	}
	token, err := tokens.Generate()
	if err != nil {
		return CreatedTable{}, fmt.Errorf("generate table QR token: %w", err)
	}
	var result CreatedTable
	err = s.db.QueryRowContext(ctx, `
		UPDATE "DiningTable" SET "qrTokenHash" = $2, "updatedAt" = now()
		WHERE "id" = $1 AND "deletedAt" IS NULL
		RETURNING "id"::text, "label", "active", "createdAt", "updatedAt"`, id, tokens.Hash(token)).
		Scan(&result.ID, &result.Label, &result.Active, &result.CreatedAt, &result.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return CreatedTable{}, ErrNotFound
	}
	if err != nil {
		return CreatedTable{}, fmt.Errorf("rotate table QR token: %w", err)
	}
	result.Token = token
	result.MenuURL = "/mesa/" + token
	return result, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return errors.New("tables database is unavailable")
	}
	token, err := tokens.Generate()
	if err != nil {
		return fmt.Errorf("revoke table QR token: %w", err)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE "DiningTable" SET "active" = FALSE, "deletedAt" = now(), "qrTokenHash" = $2, "updatedAt" = now() WHERE "id" = $1 AND "deletedAt" IS NULL`, id, tokens.Hash(token))
	if err != nil {
		return fmt.Errorf("delete table: %w", err)
	}
	return requireTableAffected(result)
}

func requireTableAffected(result sql.Result) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read affected table count: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
