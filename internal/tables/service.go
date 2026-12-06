package tables

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
	orderdomain "github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
)

var (
	ErrInvalidInput            = errors.New("invalid table input")
	ErrNotFound                = errors.New("table not found")
	ErrInvalidParticipantToken = errors.New("invalid participant token")
	ErrVisitNotOpen            = errors.New("table visit is not open")
	ErrSessionNotFound         = errors.New("table session not found")
	ErrBasketTotalOutOfRange   = errors.New("basket total is outside the supported range")
	ErrRevisionConflict        = errors.New("table session revision is stale")
	ErrUnavailableProduct      = errors.New("basket product is unavailable")
	ErrBasketItemNotFound      = errors.New("basket item not found")
	ErrEmptyBasket             = errors.New("participant basket is empty")
	ErrForbidden               = errors.New("table operation is forbidden")
	ErrBatchConflict           = errors.New("table order batch conflicted")
	ErrBasketNotEmpty          = errors.New("active table baskets are not empty")
	ErrCloseRequestRequired    = errors.New("table account has no close request")
)

var tableUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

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

type ParticipantEntry struct {
	SessionID        string `json:"sessionId"`
	ParticipantID    string `json:"participantId"`
	ParticipantToken string `json:"participantToken"`
	Revision         int    `json:"revision"`
}

type SessionView struct {
	SessionID        string               `json:"sessionId"`
	TableID          string               `json:"tableId"`
	Revision         int                  `json:"revision"`
	Participants     []SessionParticipant `json:"participants"`
	Orders           []SessionOrder       `json:"orders"`
	BasketTotalCents int64                `json:"basketTotalCents"`
}

type SessionParticipant struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Observation *string      `json:"observation,omitempty"`
	Items       []BasketItem `json:"items"`
}

type BasketItem struct {
	ID             string  `json:"id"`
	ProductID      string  `json:"productId"`
	ProductName    string  `json:"productName"`
	UnitPriceCents int32   `json:"unitPriceCents"`
	Quantity       int     `json:"quantity"`
	LineTotalCents int64   `json:"lineTotalCents"`
	Observation    *string `json:"observation,omitempty"`
}

type SessionOrder struct {
	ID         string             `json:"id"`
	Status     string             `json:"status"`
	TotalCents int64              `json:"totalCents"`
	CreatedAt  time.Time          `json:"createdAt"`
	Items      []SessionOrderItem `json:"items"`
}

type SessionOrderItem struct {
	ID              string  `json:"id"`
	ProductName     string  `json:"productName"`
	UnitPriceCents  int32   `json:"unitPriceCents"`
	Quantity        int     `json:"quantity"`
	LineTotalCents  int32   `json:"lineTotalCents"`
	ParticipantName *string `json:"participantName,omitempty"`
	Observation     *string `json:"observation,omitempty"`
}

type AddBasketItemInput struct {
	ProductID   string
	Quantity    int
	Observation *string
}

type BasketMutation struct {
	Item     BasketItem `json:"item"`
	Revision int        `json:"revision"`
}

type RevisionResponse struct {
	Revision int `json:"revision"`
}

type SentOrder struct {
	orderdomain.CreatedOrder
	Revision  int  `json:"revision"`
	Confirmed bool `json:"confirmed,omitempty"`
}

type AccountView struct {
	AccountID      string                  `json:"accountId"`
	TableID        string                  `json:"tableId"`
	SessionID      string                  `json:"sessionId"`
	Status         string                  `json:"status"`
	TotalCents     money.AccountTotalCents `json:"totalCents"`
	Orders         []orderdomain.Order     `json:"orders"`
	TotalsByPerson []AccountPersonTotal    `json:"totalsByPerson,omitempty"`
}

type AccountPersonTotal struct {
	ParticipantID string                  `json:"participantId"`
	Name          string                  `json:"name"`
	TotalCents    money.AccountTotalCents `json:"totalCents"`
}

type AccountCloseRequest struct {
	AccountID        string                  `json:"accountId"`
	TableID          string                  `json:"tableId"`
	TableLabel       string                  `json:"tableLabel"`
	TotalCents       money.AccountTotalCents `json:"totalCents"`
	CloseRequestedAt time.Time               `json:"closeRequestedAt"`
}

// Account returns a participant-authorized account snapshot. The credential
// remains valid for this visit after it closes, so callers can review history.
func (s *Service) Account(ctx context.Context, sessionID, participantToken string) (AccountView, error) {
	if s == nil || s.db == nil || !tableUUIDPattern.MatchString(sessionID) || participantToken == "" {
		return AccountView{}, ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return AccountView{}, fmt.Errorf("begin participant account read: %w", err)
	}
	defer tx.Rollback()
	var accountID, tableID string
	err = tx.QueryRowContext(ctx, `
		SELECT s."accountId"::text, s."tableId"::text
		FROM "TableOrderSession" s
		JOIN "TableOrderParticipant" p ON p."sessionId" = s."id"
		WHERE s."id" = $1 AND p."tokenHash" = $2`, sessionID, tokens.Hash(participantToken)).Scan(&accountID, &tableID)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountView{}, ErrInvalidParticipantToken
	}
	if err != nil {
		return AccountView{}, fmt.Errorf("authorize participant account read: %w", err)
	}
	return loadAccountView(ctx, tx, accountID, tableID, sessionID, false)
}

// RequestAccountClose takes the same table-first lock as basket edits and order
// sends, then checks that every active participant basket is empty.
func (s *Service) RequestAccountClose(ctx context.Context, sessionID, participantToken string) error {
	if s == nil || s.db == nil || !tableUUIDPattern.MatchString(sessionID) || participantToken == "" {
		return ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin table account close request: %w", err)
	}
	defer tx.Rollback()
	var tableID string
	if err := tx.QueryRowContext(ctx, `SELECT "tableId"::text FROM "TableOrderSession" WHERE "id"=$1`, sessionID).Scan(&tableID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSessionNotFound
		}
		return fmt.Errorf("find table for account close request: %w", err)
	}
	var lockedTableID string
	if err := tx.QueryRowContext(ctx, `SELECT "id"::text FROM "DiningTable" WHERE "id"=$1 FOR UPDATE`, tableID).Scan(&lockedTableID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSessionNotFound
		}
		return fmt.Errorf("lock table for account close request: %w", err)
	}
	var accountID string
	err = tx.QueryRowContext(ctx, `
		SELECT s."accountId"::text
		FROM "TableOrderSession" s
		JOIN "TableOrderParticipant" p ON p."sessionId" = s."id"
		WHERE s."id" = $1 AND s."isActive"=TRUE AND p."tokenHash" = $2 AND p."isActive"=TRUE
		FOR UPDATE OF s`, sessionID, tokens.Hash(participantToken)).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidParticipantToken
	}
	if err != nil {
		return fmt.Errorf("authorize account close request: %w", err)
	}
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT "status" FROM "TableAccount" WHERE "id"=$1 FOR UPDATE`, accountID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSessionNotFound
		}
		return fmt.Errorf("lock account for close request: %w", err)
	}
	if status != "OPEN" {
		return ErrVisitNotOpen
	}
	var hasItems bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM "TableOrderItem" i
			JOIN "TableOrderParticipant" p ON p."id"=i."participantId"
			JOIN "TableOrderSession" s ON s."id"=p."sessionId"
			WHERE s."accountId"=$1 AND s."isActive"=TRUE AND p."isActive"=TRUE
		)`, accountID).Scan(&hasItems); err != nil {
		return fmt.Errorf("check active participant baskets: %w", err)
	}
	if hasItems {
		return ErrBasketNotEmpty
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "TableAccount" SET "status"='CLOSE_REQUESTED', "closeRequestedAt"=now() WHERE "id"=$1 AND "status"='OPEN'`, accountID); err != nil {
		return fmt.Errorf("request account close: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit account close request: %w", err)
	}
	return nil
}

func (s *Service) AccountCloseRequests(ctx context.Context) ([]AccountCloseRequest, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalidInput
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a."id"::text, a."tableId"::text, t."label", a."closeRequestedAt",
			COALESCE(SUM(o."totalCents") FILTER (WHERE o."status" <> 'CANCELLED'), 0)::bigint
		FROM "TableAccount" a
		JOIN "DiningTable" t ON t."id"=a."tableId"
		LEFT JOIN "Order" o ON o."accountId"=a."id"
		WHERE a."status"='CLOSE_REQUESTED'
		GROUP BY a."id", a."tableId", t."label", a."closeRequestedAt"
		ORDER BY a."closeRequestedAt", a."id"`)
	if err != nil {
		return nil, fmt.Errorf("list account close requests: %w", err)
	}
	defer rows.Close()
	result := make([]AccountCloseRequest, 0)
	for rows.Next() {
		var request AccountCloseRequest
		var total int64
		if err := rows.Scan(&request.AccountID, &request.TableID, &request.TableLabel, &request.CloseRequestedAt, &total); err != nil {
			return nil, fmt.Errorf("scan account close request: %w", err)
		}
		request.TotalCents = money.AccountTotalCents(total)
		if total < 0 {
			return nil, money.ErrOutOfRange
		}
		if total > money.MaxSafeJSONInteger {
			return nil, money.ErrUnsafeJSONNumber
		}
		result = append(result, request)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate account close requests: %w", err)
	}
	return result, nil
}

func (s *Service) TableAccount(ctx context.Context, tableID string) (AccountView, error) {
	if s == nil || s.db == nil || !tableUUIDPattern.MatchString(tableID) {
		return AccountView{}, ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return AccountView{}, fmt.Errorf("begin operational account read: %w", err)
	}
	defer tx.Rollback()
	var accountID, sessionID string
	err = tx.QueryRowContext(ctx, `
		SELECT a."id"::text, COALESCE(s."id"::text, '')
		FROM "TableAccount" a LEFT JOIN "TableOrderSession" s ON s."accountId"=a."id" AND s."isActive"=TRUE
		WHERE a."tableId"=$1 AND a."status" IN ('OPEN','CLOSE_REQUESTED')`, tableID).Scan(&accountID, &sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountView{}, ErrNotFound
	}
	if err != nil {
		return AccountView{}, fmt.Errorf("load active table account: %w", err)
	}
	return loadAccountView(ctx, tx, accountID, tableID, sessionID, true)
}

func (s *Service) CloseTableAccount(ctx context.Context, tableID string, principal auth.Principal) error {
	if s == nil || s.db == nil || !tableUUIDPattern.MatchString(tableID) || strings.TrimSpace(principal.ID) == "" {
		return ErrInvalidInput
	}
	if principal.Role != auth.RoleWaiter {
		return ErrForbidden
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin account close: %w", err)
	}
	defer tx.Rollback()
	var lockedTableID string
	if err := tx.QueryRowContext(ctx, `SELECT "id"::text FROM "DiningTable" WHERE "id"=$1 FOR UPDATE`, tableID).Scan(&lockedTableID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("lock table to close account: %w", err)
	}
	var accountID string
	err = tx.QueryRowContext(ctx, `SELECT "id"::text FROM "TableAccount" WHERE "tableId"=$1 AND "status" IN ('OPEN','CLOSE_REQUESTED') FOR UPDATE`, tableID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock account to close: %w", err)
	}
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT "status" FROM "TableAccount" WHERE "id"=$1`, accountID).Scan(&status); err != nil {
		return fmt.Errorf("read account status: %w", err)
	}
	if status != "CLOSE_REQUESTED" {
		return ErrCloseRequestRequired
	}
	var total int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM("totalCents") FILTER (WHERE "status" <> 'CANCELLED'),0)::bigint FROM "Order" WHERE "accountId"=$1`, accountID).Scan(&total); err != nil {
		return fmt.Errorf("calculate final account total: %w", err)
	}
	if total < 0 {
		return money.ErrOutOfRange
	}
	if total > money.MaxSafeJSONInteger {
		return money.ErrUnsafeJSONNumber
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "TableAccount" SET "status"='CLOSED', "finalTotalCents"=$2, "closedByUserId"=$3, "closedAt"=now() WHERE "id"=$1 AND "status"='CLOSE_REQUESTED'`, accountID, total, principal.ID); err != nil {
		return fmt.Errorf("freeze final account total: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "TableOrderSession" SET "isActive"=FALSE, "closedAt"=now() WHERE "accountId"=$1 AND "isActive"=TRUE`, accountID); err != nil {
		return fmt.Errorf("close table session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit account close: %w", err)
	}
	return nil
}

type accountQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func loadAccountView(ctx context.Context, q accountQuerier, accountID, tableID, sessionID string, includePeople bool) (AccountView, error) {
	var result AccountView
	result.AccountID, result.TableID, result.SessionID = accountID, tableID, sessionID
	var finalTotal sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT "status", "finalTotalCents" FROM "TableAccount" WHERE "id"=$1`, accountID).Scan(&result.Status, &finalTotal)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountView{}, ErrSessionNotFound
	}
	if err != nil {
		return AccountView{}, fmt.Errorf("load account state: %w", err)
	}
	if result.Status == "CLOSED" {
		if !finalTotal.Valid {
			return AccountView{}, money.ErrOutOfRange
		}
		result.TotalCents = money.AccountTotalCents(finalTotal.Int64)
	} else if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM("totalCents") FILTER (WHERE "status" <> 'CANCELLED'),0)::bigint FROM "Order" WHERE "accountId"=$1`, accountID).Scan((*int64)(&result.TotalCents)); err != nil {
		return AccountView{}, fmt.Errorf("calculate account total: %w", err)
	}
	if int64(result.TotalCents) < 0 {
		return AccountView{}, money.ErrOutOfRange
	}
	if int64(result.TotalCents) > money.MaxSafeJSONInteger {
		return AccountView{}, money.ErrUnsafeJSONNumber
	}
	orders, err := listVisibleAccountOrders(ctx, q, accountID)
	if err != nil {
		return AccountView{}, err
	}
	result.Orders = orders
	if includePeople {
		people, err := listAccountPersonTotals(ctx, q, accountID)
		if err != nil {
			return AccountView{}, err
		}
		result.TotalsByPerson = people
	}
	return result, nil
}

func listVisibleAccountOrders(ctx context.Context, q accountQuerier, accountID string) ([]orderdomain.Order, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT "id"::text, COALESCE("customerName",''), "status", "subtotalCents", "totalCents", "createdAt", "updatedAt"
		FROM "Order" WHERE "accountId"=$1 AND "status" <> 'CANCELLED' AND "approvedByRole"='WAITER'
		ORDER BY "createdAt", "id"`, accountID)
	if err != nil {
		return nil, fmt.Errorf("list account orders: %w", err)
	}
	orders := make([]orderdomain.Order, 0)
	for rows.Next() {
		var order orderdomain.Order
		if err := rows.Scan(&order.ID, &order.CustomerName, &order.Status, &order.SubtotalCents, &order.TotalCents, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan account order: %w", err)
		}
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate account orders: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close account orders: %w", err)
	}
	for i := range orders {
		order := &orders[i]
		order.Items = make([]orderdomain.OrderItem, 0)
		itemRows, err := q.QueryContext(ctx, `SELECT "id"::text, COALESCE("productId"::text,''), "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantName", "observation" FROM "OrderItem" WHERE "orderId"=$1 ORDER BY "id"`, order.ID)
		if err != nil {
			return nil, fmt.Errorf("list account order items: %w", err)
		}
		for itemRows.Next() {
			var item orderdomain.OrderItem
			if err := itemRows.Scan(&item.ID, &item.ProductID, &item.ProductName, &item.UnitPriceCents, &item.Quantity, &item.LineTotalCents, &item.ParticipantName, &item.Observation); err != nil {
				itemRows.Close()
				return nil, fmt.Errorf("scan account order item: %w", err)
			}
			order.Items = append(order.Items, item)
		}
		if err := itemRows.Err(); err != nil {
			itemRows.Close()
			return nil, fmt.Errorf("iterate account order items: %w", err)
		}
		itemRows.Close()
	}
	return orders, nil
}

func listAccountPersonTotals(ctx context.Context, q accountQuerier, accountID string) ([]AccountPersonTotal, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT o."participantId"::text, COALESCE(p."name", MAX(o."customerName"), ''), SUM(o."totalCents")::bigint
		FROM "Order" o LEFT JOIN "TableOrderParticipant" p ON p."id"=o."participantId"
		WHERE o."accountId"=$1 AND o."status" <> 'CANCELLED' AND o."participantId" IS NOT NULL
		GROUP BY o."participantId", p."name" ORDER BY COALESCE(p."name", MAX(o."customerName"), ''), o."participantId"`, accountID)
	if err != nil {
		return nil, fmt.Errorf("list account totals by person: %w", err)
	}
	defer rows.Close()
	result := make([]AccountPersonTotal, 0)
	for rows.Next() {
		var person AccountPersonTotal
		var total int64
		if err := rows.Scan(&person.ParticipantID, &person.Name, &total); err != nil {
			return nil, fmt.Errorf("scan account person total: %w", err)
		}
		person.TotalCents = money.AccountTotalCents(total)
		if total < 0 {
			return nil, money.ErrOutOfRange
		}
		if total > money.MaxSafeJSONInteger {
			return nil, money.ErrUnsafeJSONNumber
		}
		result = append(result, person)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate account person totals: %w", err)
	}
	return result, nil
}

func (s *Service) TableOrders(ctx context.Context, tableID string) ([]orderdomain.Order, error) {
	if s == nil || s.db == nil || !tableUUIDPattern.MatchString(tableID) {
		return nil, ErrInvalidInput
	}
	var accountID string
	err := s.db.QueryRowContext(ctx, `SELECT "id"::text FROM "TableAccount" WHERE "tableId" = $1 AND "status" IN ('OPEN', 'CLOSE_REQUESTED')`, tableID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load active table account: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT "id"::text, COALESCE("customerName", ''), "status", "subtotalCents", "totalCents", "createdAt", "updatedAt"
		FROM "Order"
		WHERE "accountId" = $1 AND "status" <> 'CANCELLED'
		ORDER BY "createdAt", "id"`, accountID)
	if err != nil {
		return nil, fmt.Errorf("list active table orders: %w", err)
	}
	defer rows.Close()
	orders := make([]orderdomain.Order, 0)
	for rows.Next() {
		var order orderdomain.Order
		if err := rows.Scan(&order.ID, &order.CustomerName, &order.Status, &order.SubtotalCents, &order.TotalCents, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan active table order: %w", err)
		}
		order.Items = make([]orderdomain.OrderItem, 0)
		itemRows, err := s.db.QueryContext(ctx, `SELECT "id"::text, COALESCE("productId"::text, ''), "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantName", "observation" FROM "OrderItem" WHERE "orderId" = $1 ORDER BY "id"`, order.ID)
		if err != nil {
			return nil, fmt.Errorf("list table order items: %w", err)
		}
		for itemRows.Next() {
			var item orderdomain.OrderItem
			if err := itemRows.Scan(&item.ID, &item.ProductID, &item.ProductName, &item.UnitPriceCents, &item.Quantity, &item.LineTotalCents, &item.ParticipantName, &item.Observation); err != nil {
				itemRows.Close()
				return nil, fmt.Errorf("scan table order item: %w", err)
			}
			order.Items = append(order.Items, item)
		}
		if err := itemRows.Err(); err != nil {
			itemRows.Close()
			return nil, fmt.Errorf("iterate table order items: %w", err)
		}
		itemRows.Close()
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active table orders: %w", err)
	}
	return orders, nil
}

func (s *Service) TransitionAccountOrders(ctx context.Context, tableID string, target orderdomain.Status, principal auth.Principal) (int, error) {
	if s == nil || s.db == nil || !tableUUIDPattern.MatchString(tableID) || strings.TrimSpace(principal.ID) == "" {
		return 0, ErrInvalidInput
	}
	if principal.Role != auth.RoleOwner && principal.Role != auth.RoleManager && principal.Role != auth.RoleWaiter {
		return 0, ErrForbidden
	}
	var eligible []orderdomain.Status
	switch target {
	case orderdomain.StatusSentToKitchen:
		eligible = []orderdomain.Status{orderdomain.StatusPendingWaitress}
	case orderdomain.StatusCancelled:
		eligible = []orderdomain.Status{orderdomain.StatusPendingWaitress, orderdomain.StatusSentToKitchen}
	default:
		return 0, ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin table order batch: %w", err)
	}
	defer tx.Rollback()
	var accountID string
	err = tx.QueryRowContext(ctx, `SELECT "id"::text FROM "TableAccount" WHERE "tableId" = $1 AND "status" IN ('OPEN', 'CLOSE_REQUESTED') FOR UPDATE`, tableID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lock active table account: %w", err)
	}
	ids := make([]string, 0)
	orderRows, err := tx.QueryContext(ctx, `SELECT "id"::text FROM "Order" WHERE "accountId" = $1 AND "status" = ANY($2) ORDER BY "id" FOR UPDATE`, accountID, statusStrings(eligible))
	if err != nil {
		return 0, fmt.Errorf("select eligible table orders: %w", err)
	}
	for orderRows.Next() {
		var id string
		if err := orderRows.Scan(&id); err != nil {
			orderRows.Close()
			return 0, fmt.Errorf("scan eligible table order: %w", err)
		}
		ids = append(ids, id)
	}
	if err := orderRows.Err(); err != nil {
		orderRows.Close()
		return 0, fmt.Errorf("iterate eligible table orders: %w", err)
	}
	orderRows.Close()
	if len(ids) == 0 {
		if err := tx.Commit(); err != nil {
			return 0, fmt.Errorf("commit empty table order batch: %w", err)
		}
		return 0, nil
	}
	var result sql.Result
	if target == orderdomain.StatusSentToKitchen {
		result, err = tx.ExecContext(ctx, `UPDATE "Order" SET "status" = $1, "approvedByUserId" = $2, "approvedByRole" = $3, "approvedAt" = now(), "updatedAt" = now() WHERE "id" = ANY($4) AND "status" = 'PENDING_WAITRESS'`, target, principal.ID, principal.Role, ids)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE "Order" SET "status" = $1, "cancelledAt" = now(), "updatedAt" = now() WHERE "id" = ANY($2) AND "status" = ANY($3)`, target, ids, statusStrings(eligible))
	}
	if err != nil {
		return 0, fmt.Errorf("update table order batch: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count changed table orders: %w", err)
	}
	if changed != int64(len(ids)) {
		return 0, ErrBatchConflict
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit table order batch: %w", err)
	}
	return len(ids), nil
}

func statusStrings(statuses []orderdomain.Status) []string {
	values := make([]string, len(statuses))
	for i, status := range statuses {
		values[i] = string(status)
	}
	return values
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

func (s *Service) Join(ctx context.Context, tableToken, name string) (ParticipantEntry, error) {
	name = strings.TrimSpace(name)
	if s == nil || s.db == nil {
		return ParticipantEntry{}, errors.New("tables database is unavailable")
	}
	if tableToken == "" || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 120 {
		return ParticipantEntry{}, ErrInvalidInput
	}
	participantToken, err := tokens.Generate()
	if err != nil {
		return ParticipantEntry{}, fmt.Errorf("generate participant token: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ParticipantEntry{}, fmt.Errorf("begin table visit: %w", err)
	}
	defer tx.Rollback()
	var tableID string
	err = tx.QueryRowContext(ctx, `
		SELECT "id"::text FROM "DiningTable"
		WHERE "qrTokenHash" = $1 AND "active" = TRUE AND "deletedAt" IS NULL
		FOR UPDATE`, tokens.Hash(tableToken)).Scan(&tableID)
	if errors.Is(err, sql.ErrNoRows) {
		return ParticipantEntry{}, ErrNotFound
	}
	if err != nil {
		return ParticipantEntry{}, fmt.Errorf("lock table for visit: %w", err)
	}

	var accountID, accountStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT "id"::text, "status" FROM "TableAccount"
		WHERE "tableId" = $1 AND "status" IN ('OPEN', 'CLOSE_REQUESTED')
		FOR UPDATE`, tableID).Scan(&accountID, &accountStatus)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.QueryRowContext(ctx, `INSERT INTO "TableAccount" ("tableId", "status") VALUES ($1, 'OPEN') RETURNING "id"::text`, tableID).Scan(&accountID); err != nil {
			return ParticipantEntry{}, fmt.Errorf("create table account: %w", err)
		}
		accountStatus = "OPEN"
	} else if err != nil {
		return ParticipantEntry{}, fmt.Errorf("load table account: %w", err)
	}
	if accountStatus != "OPEN" {
		return ParticipantEntry{}, ErrVisitNotOpen
	}

	var result ParticipantEntry
	var sessionRevision int
	err = tx.QueryRowContext(ctx, `
		SELECT "id"::text, "revision" FROM "TableOrderSession"
		WHERE "tableId" = $1 AND "accountId" = $2 AND "isActive" = TRUE
		FOR UPDATE`, tableID, accountID).Scan(&result.SessionID, &sessionRevision)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO "TableOrderSession" ("tableId", "accountId", "revision") VALUES ($1, $2, 0)
			RETURNING "id"::text, "revision"`, tableID, accountID).Scan(&result.SessionID, &sessionRevision); err != nil {
			return ParticipantEntry{}, fmt.Errorf("create table session: %w", err)
		}
	} else if err != nil {
		return ParticipantEntry{}, fmt.Errorf("load active table session: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO "TableOrderParticipant" ("sessionId", "name", "tokenHash") VALUES ($1, $2, $3)
		RETURNING "id"::text`, result.SessionID, name, tokens.Hash(participantToken)).Scan(&result.ParticipantID); err != nil {
		return ParticipantEntry{}, fmt.Errorf("create table participant: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE "TableOrderSession" SET "revision" = "revision" + 1
		WHERE "id" = $1 RETURNING "revision"`, result.SessionID).Scan(&result.Revision); err != nil {
		return ParticipantEntry{}, fmt.Errorf("advance session revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ParticipantEntry{}, fmt.Errorf("commit table visit: %w", err)
	}
	result.ParticipantToken = participantToken
	return result, nil
}

func (s *Service) ReadSession(ctx context.Context, sessionID, participantToken string) (SessionView, error) {
	if s == nil || s.db == nil {
		return SessionView{}, errors.New("tables database is unavailable")
	}
	if sessionID == "" || participantToken == "" {
		return SessionView{}, ErrInvalidParticipantToken
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return SessionView{}, fmt.Errorf("begin table session read: %w", err)
	}
	defer tx.Rollback()
	var participantExists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM "TableOrderParticipant" p
			JOIN "TableOrderSession" s ON s."id" = p."sessionId"
			WHERE p."tokenHash" = $1 AND p."sessionId" = $2 AND p."isActive" = TRUE AND s."isActive" = TRUE
		)`, tokens.Hash(participantToken), sessionID).Scan(&participantExists); err != nil {
		return SessionView{}, fmt.Errorf("authorize table session read: %w", err)
	}
	if !participantExists {
		return SessionView{}, ErrInvalidParticipantToken
	}
	var result SessionView
	err = tx.QueryRowContext(ctx, `
		SELECT "id"::text, "tableId"::text, "revision"
		FROM "TableOrderSession" WHERE "id" = $1 AND "isActive" = TRUE`, sessionID).
		Scan(&result.SessionID, &result.TableID, &result.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionView{}, ErrSessionNotFound
	}
	if err != nil {
		return SessionView{}, fmt.Errorf("load table session: %w", err)
	}
	result.Participants = make([]SessionParticipant, 0)
	participantIndexes := make(map[string]int)
	rows, err := tx.QueryContext(ctx, `
		SELECT "id"::text, "name", "observation"
		FROM "TableOrderParticipant"
		WHERE "sessionId" = $1 AND "isActive" = TRUE
		ORDER BY "name", "id"`, sessionID)
	if err != nil {
		return SessionView{}, fmt.Errorf("list session participants: %w", err)
	}
	for rows.Next() {
		var participant SessionParticipant
		var observation sql.NullString
		if err := rows.Scan(&participant.ID, &participant.Name, &observation); err != nil {
			rows.Close()
			return SessionView{}, fmt.Errorf("scan session participant: %w", err)
		}
		if observation.Valid {
			participant.Observation = &observation.String
		}
		participant.Items = make([]BasketItem, 0)
		participantIndexes[participant.ID] = len(result.Participants)
		result.Participants = append(result.Participants, participant)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return SessionView{}, fmt.Errorf("read session participants: %w", err)
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `
		SELECT i."id"::text, i."participantId"::text, i."productId"::text, p."name", p."priceCents", i."quantity", i."observation"
		FROM "TableOrderItem" i
		JOIN "TableOrderParticipant" participant ON participant."id" = i."participantId" AND participant."isActive" = TRUE
		JOIN "Product" p ON p."id" = i."productId"
		WHERE participant."sessionId" = $1
		ORDER BY i."createdAt", i."id"`, sessionID)
	if err != nil {
		return SessionView{}, fmt.Errorf("list session basket items: %w", err)
	}
	for rows.Next() {
		var item BasketItem
		var participantID string
		var observation sql.NullString
		if err := rows.Scan(&item.ID, &participantID, &item.ProductID, &item.ProductName, &item.UnitPriceCents, &item.Quantity, &observation); err != nil {
			rows.Close()
			return SessionView{}, fmt.Errorf("scan session basket item: %w", err)
		}
		if observation.Valid {
			item.Observation = &observation.String
		}
		lineTotal := int64(item.UnitPriceCents) * int64(item.Quantity)
		if lineTotal < 0 || math.MaxInt64-result.BasketTotalCents < lineTotal {
			rows.Close()
			return SessionView{}, ErrBasketTotalOutOfRange
		}
		item.LineTotalCents = lineTotal
		result.BasketTotalCents += lineTotal
		if index, found := participantIndexes[participantID]; found {
			result.Participants[index].Items = append(result.Participants[index].Items, item)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return SessionView{}, fmt.Errorf("read session basket items: %w", err)
	}
	rows.Close()
	result.Orders = make([]SessionOrder, 0)
	orderRows, err := tx.QueryContext(ctx, `
		SELECT "id"::text, "status", "totalCents", "createdAt"
		FROM "Order" WHERE "sessionId" = $1 ORDER BY "createdAt", "id"`, sessionID)
	if err != nil {
		return SessionView{}, fmt.Errorf("list session orders: %w", err)
	}
	for orderRows.Next() {
		var order SessionOrder
		if err := orderRows.Scan(&order.ID, &order.Status, &order.TotalCents, &order.CreatedAt); err != nil {
			orderRows.Close()
			return SessionView{}, fmt.Errorf("scan session order: %w", err)
		}
		order.Items = make([]SessionOrderItem, 0)
		result.Orders = append(result.Orders, order)
	}
	if err := orderRows.Err(); err != nil {
		orderRows.Close()
		return SessionView{}, fmt.Errorf("read session orders: %w", err)
	}
	orderRows.Close()
	for i := range result.Orders {
		items, err := loadSessionOrderItems(ctx, tx, result.Orders[i].ID)
		if err != nil {
			return SessionView{}, err
		}
		result.Orders[i].Items = items
	}
	if err := tx.Commit(); err != nil {
		return SessionView{}, fmt.Errorf("finish table session read: %w", err)
	}
	return result, nil
}

func loadSessionOrderItems(ctx context.Context, tx *sql.Tx, orderID string) ([]SessionOrderItem, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT "id"::text, "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantName", "observation"
		FROM "OrderItem" WHERE "orderId" = $1 ORDER BY "createdAt", "id"`, orderID)
	if err != nil {
		return nil, fmt.Errorf("list table order items: %w", err)
	}
	defer rows.Close()
	items := make([]SessionOrderItem, 0)
	for rows.Next() {
		var item SessionOrderItem
		var participantName, observation sql.NullString
		if err := rows.Scan(&item.ID, &item.ProductName, &item.UnitPriceCents, &item.Quantity, &item.LineTotalCents, &participantName, &observation); err != nil {
			return nil, fmt.Errorf("scan table order item: %w", err)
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
		return nil, fmt.Errorf("read table order items: %w", err)
	}
	return items, nil
}

func (s *Service) AddItem(ctx context.Context, sessionID, participantToken string, expectedRevision int, input AddBasketItemInput) (BasketMutation, error) {
	if !tableUUIDPattern.MatchString(input.ProductID) || input.Quantity < 1 || input.Quantity > 99 || !validObservation(input.Observation) {
		return BasketMutation{}, ErrInvalidInput
	}
	tx, participantID, revision, err := s.beginParticipantMutation(ctx, sessionID, participantToken, expectedRevision)
	if err != nil {
		return BasketMutation{}, err
	}
	defer tx.Rollback()
	var productName string
	var unitPriceCents int32
	err = tx.QueryRowContext(ctx, `
		SELECT "name", "priceCents" FROM "Product"
		WHERE "id" = $1 AND "available" = TRUE AND "deletedAt" IS NULL FOR SHARE`, input.ProductID).
		Scan(&productName, &unitPriceCents)
	if errors.Is(err, sql.ErrNoRows) {
		return BasketMutation{}, ErrUnavailableProduct
	}
	if err != nil {
		return BasketMutation{}, fmt.Errorf("load basket product: %w", err)
	}
	var observation any
	if input.Observation != nil && *input.Observation != "" {
		observation = *input.Observation
	}
	var result BasketMutation
	result.Item.ProductID = input.ProductID
	result.Item.ProductName = productName
	result.Item.UnitPriceCents = unitPriceCents
	result.Item.Quantity = input.Quantity
	if observation != nil {
		result.Item.Observation = input.Observation
	}
	result.Item.LineTotalCents = int64(unitPriceCents) * int64(input.Quantity)
	err = tx.QueryRowContext(ctx, `
		INSERT INTO "TableOrderItem" ("participantId", "productId", "quantity", "observation")
		VALUES ($1, $2, $3, $4)
		ON CONFLICT ("participantId", "productId") DO UPDATE SET "quantity" = EXCLUDED."quantity", "observation" = EXCLUDED."observation", "updatedAt" = now()
		RETURNING "id"::text`, participantID, input.ProductID, input.Quantity, observation).Scan(&result.Item.ID)
	if err != nil {
		return BasketMutation{}, fmt.Errorf("upsert basket item: %w", err)
	}
	result.Revision, err = advanceSessionRevision(ctx, tx, sessionID, revision)
	if err != nil {
		return BasketMutation{}, err
	}
	if err := tx.Commit(); err != nil {
		return BasketMutation{}, fmt.Errorf("commit basket mutation: %w", err)
	}
	return result, nil
}

func (s *Service) SetParticipantObservation(ctx context.Context, sessionID, participantToken string, expectedRevision int, observation string) (int, error) {
	if utf8.RuneCountInString(observation) > 500 {
		return 0, ErrInvalidInput
	}
	tx, participantID, revision, err := s.beginParticipantMutation(ctx, sessionID, participantToken, expectedRevision)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var stored any
	if observation != "" {
		stored = observation
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "TableOrderParticipant" SET "observation" = $2 WHERE "id" = $1`, participantID, stored); err != nil {
		return 0, fmt.Errorf("update participant observation: %w", err)
	}
	nextRevision, err := advanceSessionRevision(ctx, tx, sessionID, revision)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit participant observation: %w", err)
	}
	return nextRevision, nil
}

func (s *Service) RemoveItem(ctx context.Context, sessionID, participantToken string, expectedRevision int, itemID string) (int, error) {
	if !tableUUIDPattern.MatchString(itemID) {
		return 0, ErrInvalidInput
	}
	tx, participantID, revision, err := s.beginParticipantMutation(ctx, sessionID, participantToken, expectedRevision)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM "TableOrderItem" WHERE "id" = $1 AND "participantId" = $2`, itemID, participantID)
	if err != nil {
		return 0, fmt.Errorf("remove basket item: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read removed basket item count: %w", err)
	}
	if affected == 0 {
		return 0, ErrBasketItemNotFound
	}
	nextRevision, err := advanceSessionRevision(ctx, tx, sessionID, revision)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit basket item removal: %w", err)
	}
	return nextRevision, nil
}

func (s *Service) Leave(ctx context.Context, sessionID, participantToken string, expectedRevision int) (int, error) {
	tx, participantID, revision, err := s.beginParticipantMutation(ctx, sessionID, participantToken, expectedRevision)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM "TableOrderItem" WHERE "participantId" = $1`, participantID); err != nil {
		return 0, fmt.Errorf("clear participant basket: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "TableOrderParticipant" SET "isActive" = FALSE, "leftAt" = now() WHERE "id" = $1`, participantID); err != nil {
		return 0, fmt.Errorf("deactivate participant: %w", err)
	}
	nextRevision, err := advanceSessionRevision(ctx, tx, sessionID, revision)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit participant leave: %w", err)
	}
	return nextRevision, nil
}

func (s *Service) SendOrder(ctx context.Context, sessionID, participantToken string, expectedRevision int) (SentOrder, error) {
	tx, participantID, revision, err := s.beginParticipantMutation(ctx, sessionID, participantToken, expectedRevision)
	if err != nil {
		return SentOrder{}, err
	}
	defer tx.Rollback()
	var tableID, accountID, participantName string
	if err := tx.QueryRowContext(ctx, `
		SELECT s."tableId"::text, s."accountId"::text, p."name"
		FROM "TableOrderSession" s
		JOIN "TableOrderParticipant" p ON p."id" = $2
		WHERE s."id" = $1`, sessionID, participantID).Scan(&tableID, &accountID, &participantName); err != nil {
		return SentOrder{}, fmt.Errorf("load participant visit for order: %w", err)
	}
	type basketRow struct {
		productID   string
		quantity    int
		observation sql.NullString
	}
	input := orderdomain.CreateInput{CustomerName: participantName, Items: make([]orderdomain.CreateItem, 0)}
	products := make(map[string]orderdomain.ProductPrice)
	basket := make(map[string]basketRow)
	rows, err := tx.QueryContext(ctx, `
		SELECT i."productId"::text, i."quantity", i."observation", p."name", p."priceCents", p."available", (p."deletedAt" IS NOT NULL)
		FROM "TableOrderItem" i
		JOIN "Product" p ON p."id" = i."productId"
		WHERE i."participantId" = $1
		ORDER BY i."createdAt", i."id"
		FOR SHARE OF p`, participantID)
	if err != nil {
		return SentOrder{}, fmt.Errorf("load participant basket for order: %w", err)
	}
	for rows.Next() {
		var product orderdomain.ProductPrice
		var item basketRow
		if err := rows.Scan(&item.productID, &item.quantity, &item.observation, &product.Name, &product.PriceCents, &product.Available, &product.Deleted); err != nil {
			rows.Close()
			return SentOrder{}, fmt.Errorf("scan participant basket for order: %w", err)
		}
		product.ID = item.productID
		products[item.productID] = product
		basket[item.productID] = item
		input.Items = append(input.Items, orderdomain.CreateItem{ProductID: item.productID, Quantity: item.quantity})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return SentOrder{}, fmt.Errorf("read participant basket for order: %w", err)
	}
	rows.Close()
	if len(input.Items) == 0 {
		return SentOrder{}, ErrEmptyBasket
	}
	if len(input.Items) > 50 {
		return SentOrder{}, ErrInvalidInput
	}
	pricing, err := orderdomain.Calculate(input, products)
	if err != nil {
		return SentOrder{}, err
	}
	trackingToken, err := tokens.Generate()
	if err != nil {
		return SentOrder{}, fmt.Errorf("generate table order tracking token: %w", err)
	}
	created := orderdomain.CreatedOrder{}
	created.CustomerName = participantName
	created.Status = orderdomain.StatusPendingWaitress
	created.SubtotalCents = pricing.SubtotalCents
	created.TotalCents = pricing.SubtotalCents
	err = tx.QueryRowContext(ctx, `
		INSERT INTO "Order" ("tableId", "accountId", "sessionId", "participantId", "customerName", "status", "subtotalCents", "totalCents", "trackingTokenHash")
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8)
		RETURNING "id"::text, "createdAt", "updatedAt"`, tableID, accountID, sessionID, participantID, participantName, created.Status, created.SubtotalCents, tokens.Hash(trackingToken)).
		Scan(&created.ID, &created.CreatedAt, &created.UpdatedAt)
	if err != nil {
		return SentOrder{}, fmt.Errorf("insert table order: %w", err)
	}
	created.Items = make([]orderdomain.OrderItem, 0, len(pricing.Items))
	for _, snapshot := range pricing.Items {
		var item orderdomain.OrderItem
		item.ProductID = snapshot.ProductID
		item.ProductName = snapshot.ProductName
		item.UnitPriceCents = snapshot.UnitPriceCents
		item.Quantity = snapshot.Quantity
		item.LineTotalCents = snapshot.LineTotalCents
		nameSnapshot := participantName
		item.ParticipantName = &nameSnapshot
		basketItem := basket[snapshot.ProductID]
		var observation any
		if basketItem.observation.Valid {
			observation = basketItem.observation.String
			observationSnapshot := basketItem.observation.String
			item.Observation = &observationSnapshot
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO "OrderItem" ("orderId", "productId", "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantId", "participantName", "observation")
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING "id"::text`,
			created.ID, item.ProductID, item.ProductName, item.UnitPriceCents, item.Quantity, item.LineTotalCents, participantID, participantName, observation).
			Scan(&item.ID); err != nil {
			return SentOrder{}, fmt.Errorf("insert table order snapshot: %w", err)
		}
		created.Items = append(created.Items, item)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "TableOrderItem" WHERE "participantId" = $1`, participantID); err != nil {
		return SentOrder{}, fmt.Errorf("clear participant basket after send: %w", err)
	}
	nextRevision, err := advanceSessionRevision(ctx, tx, sessionID, revision)
	if err != nil {
		return SentOrder{}, err
	}
	if err := tx.Commit(); err != nil {
		return SentOrder{}, fmt.Errorf("commit table order: %w", err)
	}
	created.TrackingToken = trackingToken
	return SentOrder{CreatedOrder: created, Revision: nextRevision}, nil
}

func (s *Service) beginParticipantMutation(ctx context.Context, sessionID, participantToken string, expectedRevision int) (*sql.Tx, string, int, error) {
	if s == nil || s.db == nil {
		return nil, "", 0, errors.New("tables database is unavailable")
	}
	if !tableUUIDPattern.MatchString(sessionID) || participantToken == "" || expectedRevision < 0 {
		return nil, "", 0, ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", 0, fmt.Errorf("begin participant mutation: %w", err)
	}
	rollback := func(operationErr error) (*sql.Tx, string, int, error) {
		_ = tx.Rollback()
		return nil, "", 0, operationErr
	}
	var tableID string
	err = tx.QueryRowContext(ctx, `SELECT "tableId"::text FROM "TableOrderSession" WHERE "id" = $1`, sessionID).Scan(&tableID)
	if errors.Is(err, sql.ErrNoRows) {
		return rollback(ErrSessionNotFound)
	}
	if err != nil {
		return rollback(fmt.Errorf("find table for participant mutation: %w", err))
	}
	var lockedTableID string
	if err := tx.QueryRowContext(ctx, `SELECT "id"::text FROM "DiningTable" WHERE "id" = $1 FOR UPDATE`, tableID).Scan(&lockedTableID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rollback(ErrSessionNotFound)
		}
		return rollback(fmt.Errorf("lock table for participant mutation: %w", err))
	}
	var currentRevision int
	var accountStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT s."revision", a."status"
		FROM "TableOrderSession" s JOIN "TableAccount" a ON a."id" = s."accountId"
		WHERE s."id" = $1 AND s."isActive" = TRUE
		FOR UPDATE OF s, a`, sessionID).Scan(&currentRevision, &accountStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return rollback(ErrSessionNotFound)
	}
	if err != nil {
		return rollback(fmt.Errorf("lock active session and account: %w", err))
	}
	if accountStatus != "OPEN" {
		return rollback(ErrVisitNotOpen)
	}
	var participantID string
	err = tx.QueryRowContext(ctx, `
		SELECT "id"::text FROM "TableOrderParticipant"
		WHERE "sessionId" = $1 AND "tokenHash" = $2 AND "isActive" = TRUE
		FOR UPDATE`, sessionID, tokens.Hash(participantToken)).Scan(&participantID)
	if errors.Is(err, sql.ErrNoRows) {
		return rollback(ErrInvalidParticipantToken)
	}
	if err != nil {
		return rollback(fmt.Errorf("authorize participant mutation: %w", err))
	}
	if currentRevision != expectedRevision {
		return rollback(ErrRevisionConflict)
	}
	return tx, participantID, currentRevision, nil
}

func advanceSessionRevision(ctx context.Context, tx *sql.Tx, sessionID string, expectedRevision int) (int, error) {
	var revision int
	err := tx.QueryRowContext(ctx, `
		UPDATE "TableOrderSession" SET "revision" = "revision" + 1
		WHERE "id" = $1 AND "revision" = $2 RETURNING "revision"`, sessionID, expectedRevision).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrRevisionConflict
	}
	if err != nil {
		return 0, fmt.Errorf("advance table session revision: %w", err)
	}
	return revision, nil
}

func validObservation(observation *string) bool {
	return observation == nil || utf8.RuneCountInString(*observation) <= 500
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
