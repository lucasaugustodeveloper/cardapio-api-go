package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/clock"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
)

var (
	ErrInvalidTrackingToken    = errors.New("invalid order tracking token")
	ErrInvalidParticipantToken = errors.New("invalid participant token")
)

type Status string

const (
	StatusPendingWaitress Status = "PENDING_WAITRESS"
	StatusSentToKitchen   Status = "SENT_TO_KITCHEN"
	StatusPreparing       Status = "PREPARING"
	StatusReady           Status = "READY"
	StatusDelivered       Status = "DELIVERED"
	StatusCancelled       Status = "CANCELLED"
)

type OrderItem struct {
	ID              string  `json:"id"`
	ProductID       string  `json:"productId"`
	ProductName     string  `json:"productName"`
	UnitPriceCents  int32   `json:"unitPriceCents"`
	Quantity        int     `json:"quantity"`
	LineTotalCents  int32   `json:"lineTotalCents"`
	ParticipantName *string `json:"participantName,omitempty"`
	Observation     *string `json:"observation,omitempty"`
}

type Order struct {
	ID            string      `json:"id"`
	CustomerName  string      `json:"customerName,omitempty"`
	Status        Status      `json:"status"`
	SubtotalCents int32       `json:"subtotalCents"`
	TotalCents    int32       `json:"totalCents"`
	CreatedAt     time.Time   `json:"createdAt"`
	UpdatedAt     time.Time   `json:"updatedAt"`
	Items         []OrderItem `json:"items"`
}

type CreatedOrder struct {
	Order
	TrackingToken string `json:"trackingToken"`
}

type Service struct {
	db    *sql.DB
	clock clock.Clock
}

func NewService(db *sql.DB) *Service { return NewServiceWithClock(db, clock.System{}) }

func NewServiceWithClock(db *sql.DB, timeSource clock.Clock) *Service {
	if timeSource == nil {
		timeSource = clock.System{}
	}
	return &Service{db: db, clock: timeSource}
}

func (s *Service) Create(ctx context.Context, input CreateInput) (CreatedOrder, error) {
	if s == nil || s.db == nil {
		return CreatedOrder{}, errors.New("orders database is unavailable")
	}
	if err := ValidateCreateInput(input); err != nil {
		return CreatedOrder{}, err
	}

	productIDs := make([]string, 0, len(input.Items))
	seen := make(map[string]struct{}, len(input.Items))
	for _, item := range input.Items {
		if _, ok := seen[item.ProductID]; ok {
			continue
		}
		seen[item.ProductID] = struct{}{}
		productIDs = append(productIDs, item.ProductID)
	}
	trackingToken, err := tokens.Generate()
	if err != nil {
		return CreatedOrder{}, fmt.Errorf("generate order tracking token: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreatedOrder{}, fmt.Errorf("begin order creation: %w", err)
	}
	defer tx.Rollback()
	products, err := loadCurrentProducts(ctx, tx, productIDs)
	if err != nil {
		return CreatedOrder{}, err
	}
	pricing, err := Calculate(input, products)
	if err != nil {
		return CreatedOrder{}, err
	}
	var order Order
	order.CustomerName = strings.TrimSpace(input.CustomerName)
	order.Status = StatusPendingWaitress
	order.SubtotalCents = pricing.SubtotalCents
	order.TotalCents = pricing.SubtotalCents
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO "Order" ("customerName", "status", "subtotalCents", "totalCents", "trackingTokenHash")
		VALUES ($1, $2, $3, $3, $4)
		RETURNING "id"::text, "createdAt", "updatedAt"`,
		order.CustomerName, order.Status, order.SubtotalCents, tokens.Hash(trackingToken)).
		Scan(&order.ID, &order.CreatedAt, &order.UpdatedAt); err != nil {
		return CreatedOrder{}, fmt.Errorf("insert order: %w", err)
	}
	order.Items = make([]OrderItem, 0, len(pricing.Items))
	for _, snapshot := range pricing.Items {
		var item OrderItem
		item.ProductID = snapshot.ProductID
		item.ProductName = snapshot.ProductName
		item.UnitPriceCents = snapshot.UnitPriceCents
		item.Quantity = snapshot.Quantity
		item.LineTotalCents = snapshot.LineTotalCents
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO "OrderItem" ("orderId", "productId", "productName", "unitPriceCents", "quantity", "lineTotalCents")
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING "id"::text`, order.ID, item.ProductID, item.ProductName, item.UnitPriceCents, item.Quantity, item.LineTotalCents).
			Scan(&item.ID); err != nil {
			return CreatedOrder{}, fmt.Errorf("insert order item: %w", err)
		}
		order.Items = append(order.Items, item)
	}
	if err := tx.Commit(); err != nil {
		return CreatedOrder{}, fmt.Errorf("commit order creation: %w", err)
	}
	return CreatedOrder{Order: order, TrackingToken: trackingToken}, nil
}

func (s *Service) Track(ctx context.Context, id, trackingToken string) (Order, error) {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" || trackingToken == "" {
		return Order{}, ErrInvalidTrackingToken
	}
	var hash []byte
	var order Order
	err := s.db.QueryRowContext(ctx, `
		SELECT "id"::text, COALESCE("customerName", ''), "status", "subtotalCents", "totalCents", "createdAt", "updatedAt", "trackingTokenHash"
		FROM "Order" WHERE "id" = $1`, id).
		Scan(&order.ID, &order.CustomerName, &order.Status, &order.SubtotalCents, &order.TotalCents, &order.CreatedAt, &order.UpdatedAt, &hash)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !tokens.Matches(hash, trackingToken) {
		return Order{}, ErrInvalidTrackingToken
	}
	if err != nil {
		return Order{}, fmt.Errorf("load order tracking: %w", err)
	}
	return loadOrder(ctx, s.db, id)
}

func (s *Service) CancelByParticipant(ctx context.Context, id, participantToken string) (Order, error) {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" || participantToken == "" {
		return Order{}, ErrInvalidParticipantToken
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin participant cancellation: %w", err)
	}
	defer tx.Rollback()
	var current Status
	var tokenHash []byte
	err = tx.QueryRowContext(ctx, `
		SELECT o."status", p."tokenHash"
		FROM "Order" o LEFT JOIN "TableOrderParticipant" p ON p."id" = o."participantId"
		WHERE o."id" = $1 FOR UPDATE OF o`, id).Scan(&current, &tokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrInvalidParticipantToken
	}
	if err != nil {
		return Order{}, fmt.Errorf("load participant order: %w", err)
	}
	if !tokens.Matches(tokenHash, participantToken) {
		return Order{}, ErrInvalidParticipantToken
	}
	if current != StatusPendingWaitress && current != StatusSentToKitchen {
		return Order{}, ErrInvalidTransition
	}
	result, err := tx.ExecContext(ctx, `UPDATE "Order" SET "status" = $2, "cancelledAt" = now(), "updatedAt" = now() WHERE "id" = $1 AND "status" = $3 AND "status" IN ('PENDING_WAITRESS', 'SENT_TO_KITCHEN')`, id, StatusCancelled, current)
	if err != nil {
		return Order{}, fmt.Errorf("cancel participant order: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Order{}, fmt.Errorf("check participant cancellation: %w", err)
	}
	if changed != 1 {
		return Order{}, ErrInvalidTransition
	}
	order, err := loadOrder(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit participant cancellation: %w", err)
	}
	return order, nil
}

func (s *Service) Transition(ctx context.Context, id string, target Status, principal auth.Principal) (Order, error) {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(principal.ID) == "" {
		return Order{}, ErrInvalidInput
	}
	if !TransitionRoleAllowed(target, string(principal.Role)) {
		return Order{}, ErrForbidden
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin order transition: %w", err)
	}
	defer tx.Rollback()
	var current Status
	if err := tx.QueryRowContext(ctx, `SELECT "status" FROM "Order" WHERE "id" = $1 FOR UPDATE`, id).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	} else if err != nil {
		return Order{}, fmt.Errorf("load order status: %w", err)
	}
	if !TransitionAllowed(current, target, string(principal.Role)) {
		return Order{}, ErrInvalidTransition
	}
	var update string
	args := []any{id, target, current}
	switch target {
	case StatusSentToKitchen:
		update = `"approvedByUserId" = $3, "approvedByRole" = $4, "approvedAt" = now(), `
		args = []any{id, target, principal.ID, principal.Role, current}
	case StatusPreparing:
		update = `"preparingAt" = now(), `
	case StatusReady:
		update = `"readyAt" = now(), `
	case StatusDelivered:
		update = `"deliveredAt" = now(), `
	case StatusCancelled:
		update = `"cancelledAt" = now(), `
	}
	stateParameter := "$3"
	if target == StatusSentToKitchen {
		stateParameter = "$5"
	}
	result, err := tx.ExecContext(ctx, `UPDATE "Order" SET `+update+`"status" = $2, "updatedAt" = now() WHERE "id" = $1 AND "status" = `+stateParameter, args...)
	if err != nil {
		return Order{}, fmt.Errorf("update order status: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Order{}, fmt.Errorf("check order transition: %w", err)
	}
	if changed != 1 {
		return Order{}, ErrInvalidTransition
	}
	order, err := loadOrder(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit order transition: %w", err)
	}
	return order, nil
}

func (s *Service) List(ctx context.Context, role auth.Role) ([]Order, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("orders database is unavailable")
	}
	query := `SELECT "id"::text, COALESCE("customerName", ''), "status", "subtotalCents", "totalCents", "createdAt", "updatedAt" FROM "Order"`
	var args []any
	switch role {
	case auth.RoleWaiter:
		query += ` WHERE "status" = $1`
		args = []any{StatusPendingWaitress}
	case auth.RoleKitchen:
		query += ` WHERE "status" IN ($1, $2)`
		args = []any{StatusSentToKitchen, StatusPreparing}
	case auth.RoleOwner, auth.RoleManager:
	default:
		return nil, ErrForbidden
	}
	query += ` ORDER BY "createdAt", "id"`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list operational orders: %w", err)
	}
	defer rows.Close()
	result := make([]Order, 0)
	for rows.Next() {
		var order Order
		if err := rows.Scan(&order.ID, &order.CustomerName, &order.Status, &order.SubtotalCents, &order.TotalCents, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan operational order: %w", err)
		}
		result = append(result, order)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read operational orders: %w", err)
	}
	for i := range result {
		items, err := loadOrderItems(ctx, s.db, result[i].ID)
		if err != nil {
			return nil, err
		}
		result[i].Items = items
	}
	return result, nil
}

func (s *Service) Get(ctx context.Context, id string, role auth.Role) (Order, error) {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" {
		return Order{}, ErrNotFound
	}
	order, err := loadOrder(ctx, s.db, id)
	if err != nil {
		return Order{}, err
	}
	if !orderVisibleToRole(order.Status, role) {
		return Order{}, ErrNotFound
	}
	return order, nil
}

func orderVisibleToRole(status Status, role auth.Role) bool {
	switch role {
	case auth.RoleOwner, auth.RoleManager:
		return true
	case auth.RoleWaiter:
		return status == StatusPendingWaitress
	case auth.RoleKitchen:
		return status == StatusSentToKitchen || status == StatusPreparing
	default:
		return false
	}
}

type Summary struct {
	From                         time.Time `json:"from"`
	To                           time.Time `json:"to"`
	TotalOrders                  int64     `json:"totalOrders"`
	PendingApprovalCount         int64     `json:"pendingApprovalCount"`
	WaitingForPreparationCount   int64     `json:"waitingForPreparationCount"`
	PreparingCount               int64     `json:"preparingCount"`
	AverageApprovalWaitMs        *float64  `json:"averageApprovalWaitMs"`
	AverageKitchenQueueWaitMs    *float64  `json:"averageKitchenQueueWaitMs"`
	AveragePreparationDurationMs *float64  `json:"averagePreparationDurationMs"`
}

type WaiterApprovalCount struct {
	WaiterID      string `json:"waiterId"`
	WaiterName    string `json:"waiterName"`
	ApprovalCount int64  `json:"approvalCount"`
}

type ApprovalsSummary struct {
	Items []WaiterApprovalCount `json:"items"`
}

func (s *Service) Summary(ctx context.Context, from, to string) (Summary, error) {
	if s == nil {
		return Summary{}, ErrInvalidPeriod
	}
	period, err := ParseSummaryPeriod(from, to, s.clock.Now(), true)
	if err != nil {
		return Summary{}, err
	}
	return s.Summarize(ctx, period)
}

func (s *Service) ApprovalsSummary(ctx context.Context, from, to string) (ApprovalsSummary, error) {
	if s == nil {
		return ApprovalsSummary{}, ErrInvalidPeriod
	}
	period, err := ParseSummaryPeriod(from, to, time.Time{}, false)
	if err != nil {
		return ApprovalsSummary{}, err
	}
	return s.SummarizeApprovals(ctx, period)
}

func (s *Service) Summarize(ctx context.Context, period Period) (Summary, error) {
	if s == nil || s.db == nil || period.IsZero() || !period.To.After(period.From) {
		return Summary{}, ErrInvalidPeriod
	}
	var result Summary
	var approvalWait, kitchenQueueWait, preparationDuration sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		SELECT
			count(*) FILTER (WHERE "createdAt" >= $1 AND "createdAt" < $2),
			count(*) FILTER (WHERE "status" = 'PENDING_WAITRESS'),
			count(*) FILTER (WHERE "status" = 'SENT_TO_KITCHEN'),
			count(*) FILTER (WHERE "status" = 'PREPARING'),
			avg(extract(epoch FROM ("approvedAt" - "createdAt")) * 1000) FILTER (WHERE "approvedAt" IS NOT NULL AND "createdAt" >= $1 AND "createdAt" < $2),
			avg(extract(epoch FROM ("preparingAt" - "approvedAt")) * 1000) FILTER (WHERE "preparingAt" IS NOT NULL AND "createdAt" >= $1 AND "createdAt" < $2),
			avg(extract(epoch FROM ("readyAt" - "preparingAt")) * 1000) FILTER (WHERE "readyAt" IS NOT NULL AND "createdAt" >= $1 AND "createdAt" < $2)
		FROM "Order"`, period.From, period.To).
		Scan(&result.TotalOrders, &result.PendingApprovalCount, &result.WaitingForPreparationCount, &result.PreparingCount, &approvalWait, &kitchenQueueWait, &preparationDuration)
	if err != nil {
		return Summary{}, fmt.Errorf("summarize orders: %w", err)
	}
	result.From, result.To = period.From, period.To
	result.AverageApprovalWaitMs = nullableFloat(approvalWait)
	result.AverageKitchenQueueWaitMs = nullableFloat(kitchenQueueWait)
	result.AveragePreparationDurationMs = nullableFloat(preparationDuration)
	return result, nil
}

func (s *Service) SummarizeApprovals(ctx context.Context, period Period) (ApprovalsSummary, error) {
	if s == nil || s.db == nil || !period.IsZero() && !period.To.After(period.From) {
		return ApprovalsSummary{}, ErrInvalidPeriod
	}
	query := `SELECT u."id"::text, u."name", count(*)
		FROM "Order" o JOIN "User" u ON u."id" = o."approvedByUserId"
		WHERE o."approvedByRole" = 'WAITER' AND o."approvedAt" IS NOT NULL`
	args := make([]any, 0, 2)
	if !period.IsZero() {
		query += ` AND o."approvedAt" >= $1 AND o."approvedAt" < $2`
		args = append(args, period.From, period.To)
	}
	query += ` GROUP BY u."id", u."name" ORDER BY u."name", u."id"`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ApprovalsSummary{}, fmt.Errorf("summarize waiter approvals: %w", err)
	}
	defer rows.Close()
	result := ApprovalsSummary{Items: make([]WaiterApprovalCount, 0)}
	for rows.Next() {
		var item WaiterApprovalCount
		if err := rows.Scan(&item.WaiterID, &item.WaiterName, &item.ApprovalCount); err != nil {
			return ApprovalsSummary{}, fmt.Errorf("scan waiter approval summary: %w", err)
		}
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return ApprovalsSummary{}, fmt.Errorf("read waiter approval summary: %w", err)
	}
	return result, nil
}

func nullableFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	return &value.Float64
}

func loadOrder(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id string) (Order, error) {
	var order Order
	err := queryer.QueryRowContext(ctx, `
		SELECT "id"::text, COALESCE("customerName", ''), "status", "subtotalCents", "totalCents", "createdAt", "updatedAt"
		FROM "Order" WHERE "id" = $1`, id).
		Scan(&order.ID, &order.CustomerName, &order.Status, &order.SubtotalCents, &order.TotalCents, &order.CreatedAt, &order.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load order: %w", err)
	}
	items, err := loadOrderItems(ctx, queryer, id)
	if err != nil {
		return Order{}, err
	}
	order.Items = items
	return order, nil
}

func loadCurrentProducts(ctx context.Context, queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, ids []string) (map[string]ProductPrice, error) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := `SELECT p."id"::text, p."name", p."priceCents", p."available", p."deletedAt" IS NOT NULL
		FROM "Product" p WHERE p."id" IN (` + strings.Join(placeholders, ",") + `) FOR SHARE OF p`
	rows, err := queryer.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load order products: %w", err)
	}
	defer rows.Close()
	products := make(map[string]ProductPrice, len(ids))
	for rows.Next() {
		var product ProductPrice
		if err := rows.Scan(&product.ID, &product.Name, &product.PriceCents, &product.Available, &product.Deleted); err != nil {
			return nil, fmt.Errorf("scan order product: %w", err)
		}
		products[product.ID] = product
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read order products: %w", err)
	}
	return products, nil
}

func loadOrderItems(ctx context.Context, queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, orderID string) ([]OrderItem, error) {
	rows, err := queryer.QueryContext(ctx, `
		SELECT "id"::text, COALESCE("productId"::text, ''), "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantName", "observation"
		FROM "OrderItem" WHERE "orderId" = $1 ORDER BY "createdAt", "id"`, orderID)
	if err != nil {
		return nil, fmt.Errorf("load order items: %w", err)
	}
	defer rows.Close()
	items := make([]OrderItem, 0)
	for rows.Next() {
		var item OrderItem
		var participantName, observation sql.NullString
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ProductName, &item.UnitPriceCents, &item.Quantity, &item.LineTotalCents, &participantName, &observation); err != nil {
			return nil, fmt.Errorf("scan order item: %w", err)
		}
		if participantName.Valid {
			item.ParticipantName = &participantName.String
		}
		if observation.Valid {
			item.Observation = &observation.String
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read order items: %w", err)
	}
	return items, nil
}
