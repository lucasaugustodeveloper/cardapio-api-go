// Package seed creates the development-only demo data used by the HTTP examples.
package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
)

const (
	DemoEmail    = "demo@cardapio.local"
	DemoPassword = "CardapioDemo2026!"

	demoUserID        = "90000000-0000-4000-8000-000000000001"
	demoCategoryID    = "90000000-0000-4000-8000-000000000002"
	demoProductID     = "90000000-0000-4000-8000-000000000003"
	demoTableID       = "90000000-0000-4000-8000-000000000004"
	demoAccountID     = "90000000-0000-4000-8000-000000000005"
	demoSessionID     = "90000000-0000-4000-8000-000000000006"
	demoParticipantID = "90000000-0000-4000-8000-000000000007"
	demoOrderID       = "90000000-0000-4000-8000-000000000008"
	demoOrderItemID   = "90000000-0000-4000-8000-000000000009"
)

// Apply inserts the demonstration manager, catalog, table visit, and sample
// order. Stable IDs and conflict-safe inserts make repeated runs idempotent.
func Apply(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("seed database is required")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin demo seed: %w", err)
	}
	defer tx.Rollback()

	var managerID string
	var role auth.Role
	err = tx.QueryRowContext(ctx, `SELECT "id"::text, "role" FROM "User" WHERE lower("email") = $1`, DemoEmail).Scan(&managerID, &role)
	if errors.Is(err, sql.ErrNoRows) {
		passwordHash, hashErr := auth.NewPasswordHasher().Hash(DemoPassword)
		if hashErr != nil {
			return fmt.Errorf("hash demo password: %w", hashErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO "User" ("id", "name", "email", "passwordHash", "role") VALUES ($1, 'Usuário demonstrativo', $2, $3, 'MANAGER') ON CONFLICT DO NOTHING`, demoUserID, DemoEmail, passwordHash); err != nil {
			return fmt.Errorf("insert demo user: %w", err)
		}
		err = tx.QueryRowContext(ctx, `SELECT "id"::text, "role" FROM "User" WHERE lower("email") = $1`, DemoEmail).Scan(&managerID, &role)
	}
	if err != nil {
		return fmt.Errorf("verify demo user: %w", err)
	}
	if role != auth.RoleManager {
		return errors.New("demo email is already used by a non-MANAGER account")
	}

	qrToken, err := tokens.Generate()
	if err != nil {
		return fmt.Errorf("generate demo QR token: %w", err)
	}
	participantToken, err := tokens.Generate()
	if err != nil {
		return fmt.Errorf("generate demo participant token: %w", err)
	}
	trackingToken, err := tokens.Generate()
	if err != nil {
		return fmt.Errorf("generate demo tracking token: %w", err)
	}

	statements := []struct {
		name string
		sql  string
		args []any
	}{
		{"category", `INSERT INTO "Category" ("id", "name") VALUES ($1, 'Demonstração local') ON CONFLICT ("id") DO NOTHING`, []any{demoCategoryID}},
		{"product", `INSERT INTO "Product" ("id", "categoryId", "name", "description", "priceCents", "available") VALUES ($1, $2, 'Café de demonstração', 'Produto criado pelo seed local', 850, TRUE) ON CONFLICT ("id") DO NOTHING`, []any{demoProductID, demoCategoryID}},
		{"table", `INSERT INTO "DiningTable" ("id", "label", "qrTokenHash") VALUES ($1, 'Mesa de demonstração', $2) ON CONFLICT ("id") DO NOTHING`, []any{demoTableID, tokens.Hash(qrToken)}},
		{"account", `INSERT INTO "TableAccount" ("id", "tableId", "status") VALUES ($1, $2, 'OPEN') ON CONFLICT ("id") DO NOTHING`, []any{demoAccountID, demoTableID}},
		{"session", `INSERT INTO "TableOrderSession" ("id", "tableId", "accountId", "isActive") VALUES ($1, $2, $3, TRUE) ON CONFLICT ("id") DO NOTHING`, []any{demoSessionID, demoTableID, demoAccountID}},
		{"participant", `INSERT INTO "TableOrderParticipant" ("id", "sessionId", "name", "tokenHash") VALUES ($1, $2, 'Cliente demonstrativo', $3) ON CONFLICT ("id") DO NOTHING`, []any{demoParticipantID, demoSessionID, tokens.Hash(participantToken)}},
		{"order", `INSERT INTO "Order" ("id", "tableId", "accountId", "sessionId", "participantId", "status", "subtotalCents", "totalCents", "trackingTokenHash", "approvedByUserId", "approvedByRole", "approvedAt") VALUES ($1, $2, $3, $4, $5, 'SENT_TO_KITCHEN', 850, 850, $6, $7, 'MANAGER', now()) ON CONFLICT ("id") DO NOTHING`, []any{demoOrderID, demoTableID, demoAccountID, demoSessionID, demoParticipantID, tokens.Hash(trackingToken), managerID}},
		{"order item", `INSERT INTO "OrderItem" ("id", "orderId", "productId", "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantId", "participantName") VALUES ($1, $2, $3, 'Café de demonstração', 850, 1, 850, $4, 'Cliente demonstrativo') ON CONFLICT ("id") DO NOTHING`, []any{demoOrderItemID, demoOrderID, demoProductID, demoParticipantID}},
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("insert demo %s: %w", statement.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit demo seed: %w", err)
	}
	return nil
}
