package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestCreateAndTrackOrderPersistsOnlyTokenHashAndSnapshots(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "Café", 1250, true, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })

	service := NewService(db)
	created, err := service.Create(ctx, CreateInput{CustomerName: "  Ana  ", Items: []CreateItem{{ProductID: productID, Quantity: 2}}})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.CustomerName != "Ana" || created.Status != StatusPendingWaitress || created.SubtotalCents != 2500 || created.TotalCents != 2500 {
		t.Fatalf("Create() = %+v, want trimmed customer, pending status and 2500 cents", created)
	}
	if len(created.Items) != 1 || created.Items[0].ProductName != "Café" || created.Items[0].UnitPriceCents != 1250 || created.Items[0].LineTotalCents != 2500 {
		t.Fatalf("created item snapshot = %+v", created.Items)
	}
	if created.TrackingToken == "" {
		t.Fatal("Create() returned an empty tracking token")
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID) })

	var persistedHash []byte
	if err := db.QueryRowContext(ctx, `SELECT "trackingTokenHash" FROM "Order" WHERE "id" = $1`, created.ID).Scan(&persistedHash); err != nil {
		t.Fatalf("read tracking token hash: %v", err)
	}
	if tokens.Matches(persistedHash, "not-the-token") || !tokens.Matches(persistedHash, created.TrackingToken) {
		t.Fatal("tracking token hash does not match the one-time response token")
	}
	var storedName string
	var storedPrice int32
	if err := db.QueryRowContext(ctx, `SELECT "productName", "unitPriceCents" FROM "OrderItem" WHERE "orderId" = $1`, created.ID).Scan(&storedName, &storedPrice); err != nil {
		t.Fatalf("read persisted snapshot: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Product" SET "name" = 'Novo café', "priceCents" = 2000 WHERE "id" = $1`, productID); err != nil {
		t.Fatalf("update product after order: %v", err)
	}
	tracked, err := service.Track(ctx, created.ID, created.TrackingToken)
	if err != nil {
		t.Fatalf("Track() error = %v", err)
	}
	if tracked.Items[0].ProductName != "Café" || tracked.Items[0].UnitPriceCents != 1250 || storedName != "Café" || storedPrice != 1250 {
		t.Fatalf("tracking returned changed catalog data: item=%+v persisted=(%q,%d)", tracked.Items[0], storedName, storedPrice)
	}
}

func TestCreateRejectsUnavailableProductsWithTheirIDs(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, unavailableID := createOrderTestProduct(t, ctx, db, "Pausado", 100, false, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })

	customerName := fmt.Sprintf("Unavailable-%d", time.Now().UnixNano())
	_, err := NewService(db).Create(ctx, CreateInput{CustomerName: customerName, Items: []CreateItem{{ProductID: unavailableID, Quantity: 1}}})
	var unavailable UnavailableProductsError
	if !errors.As(err, &unavailable) || len(unavailable.ProductIDs) != 1 || unavailable.ProductIDs[0] != unavailableID {
		t.Fatalf("Create() error = %v, want unavailable ID %s", err, unavailableID)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "Order" WHERE "customerName" = $1`, customerName).Scan(&count); err != nil {
		t.Fatalf("count orders after rejected create: %v", err)
	}
	if count != 0 {
		t.Fatalf("rejected Create() inserted %d orders", count)
	}
}

func TestTrackRequiresMatchingToken(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "Suco", 400, true, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })
	created, err := NewService(db).Create(ctx, CreateInput{CustomerName: "Bia", Items: []CreateItem{{ProductID: productID, Quantity: 1}}})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID) })
	if _, err := NewService(db).Track(ctx, created.ID, "wrong-token"); err != ErrInvalidTrackingToken {
		t.Fatalf("Track(wrong token) error = %v, want ErrInvalidTrackingToken", err)
	}
}

func TestTransitionsPersistAuditTimestampsAndRejectTerminalChanges(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "Prato", 1200, true, false)
	created, err := NewService(db).Create(ctx, CreateInput{CustomerName: "Caio", Items: []CreateItem{{ProductID: productID, Quantity: 1}}})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})
	userID := createOrderTestUser(t, ctx, db, "WAITER")
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" = $1`, userID) })
	service := NewService(db)

	approved, err := service.Transition(ctx, created.ID, StatusSentToKitchen, auth.Principal{ID: userID, Role: auth.RoleWaiter})
	if err != nil || approved.Status != StatusSentToKitchen {
		t.Fatalf("Transition(to sent) = %+v, %v", approved, err)
	}
	var approvedBy, approvedRole string
	var approvedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT "approvedByUserId"::text, "approvedByRole", "approvedAt" FROM "Order" WHERE "id" = $1`, created.ID).Scan(&approvedBy, &approvedRole, &approvedAt); err != nil {
		t.Fatalf("read approval audit: %v", err)
	}
	if approvedBy != userID || approvedRole != "WAITER" || !approvedAt.Valid {
		t.Fatalf("approval audit=(%s,%s,%v), want actor, role and timestamp", approvedBy, approvedRole, approvedAt)
	}
	if _, err := service.Transition(ctx, created.ID, StatusPreparing, auth.Principal{ID: userID, Role: auth.RoleWaiter}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("WAITER starting preparation error = %v, want ErrForbidden", err)
	}
	if _, err := service.Transition(ctx, created.ID, StatusPreparing, auth.Principal{ID: userID, Role: auth.RoleKitchen}); err != nil {
		t.Fatalf("KITCHEN starting preparation: %v", err)
	}
	if _, err := service.Transition(ctx, created.ID, StatusReady, auth.Principal{ID: userID, Role: auth.RoleKitchen}); err != nil {
		t.Fatalf("KITCHEN completing preparation: %v", err)
	}
	delivered, err := service.Transition(ctx, created.ID, StatusDelivered, auth.Principal{ID: userID, Role: auth.RoleWaiter})
	if err != nil || delivered.Status != StatusDelivered {
		t.Fatalf("WAITER delivering order = %+v, %v", delivered, err)
	}
	if _, err := service.Transition(ctx, created.ID, StatusCancelled, auth.Principal{ID: userID, Role: auth.RoleWaiter}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("terminal order transition error = %v, want ErrInvalidTransition", err)
	}
}

func TestConcurrentApprovalChangesOrderOnce(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "Corrida", 700, true, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })
	created, err := NewService(db).Create(ctx, CreateInput{CustomerName: "Disputa", Items: []CreateItem{{ProductID: productID, Quantity: 1}}})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID) })
	userID := createOrderTestUser(t, ctx, db, "WAITER")
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" = $1`, userID) })
	service := NewService(db)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			_, err := service.Transition(ctx, created.ID, StatusSentToKitchen, auth.Principal{ID: userID, Role: auth.RoleWaiter})
			results <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	succeeded, conflicted := 0, 0
	for err := range results {
		if err == nil {
			succeeded++
		} else if errors.Is(err, ErrInvalidTransition) {
			conflicted++
		} else {
			t.Errorf("concurrent transition error = %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("concurrent transitions: succeeded=%d conflicts=%d, want one of each", succeeded, conflicted)
	}
	var status Status
	var approvedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT "status", "approvedAt" FROM "Order" WHERE "id" = $1`, created.ID).Scan(&status, &approvedAt); err != nil {
		t.Fatalf("read concurrent transition result: %v", err)
	}
	if status != StatusSentToKitchen || !approvedAt.Valid {
		t.Fatalf("concurrent order state=(%s,%v), want sent once with approval time", status, approvedAt)
	}
}

func TestParticipantCancellationRequiresOwnerTokenAndStopsAtPreparation(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "QR", 900, true, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })
	managerID := createOrderTestUser(t, ctx, db, "MANAGER")
	kitchenID := createOrderTestUser(t, ctx, db, "KITCHEN")
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" IN ($1, $2)`, managerID, kitchenID) })
	service := NewService(db)

	pending, pendingToken := createParticipantOrder(t, ctx, db, service, productID)
	if _, err := service.CancelByParticipant(ctx, pending.ID, "wrong-participant-token"); !errors.Is(err, ErrInvalidParticipantToken) {
		t.Fatalf("cancel with another token error = %v, want ErrInvalidParticipantToken", err)
	}
	cancelled, err := service.CancelByParticipant(ctx, pending.ID, pendingToken)
	if err != nil || cancelled.Status != StatusCancelled {
		t.Fatalf("participant cancel pending order = %+v, %v", cancelled, err)
	}

	sent, sentToken := createParticipantOrder(t, ctx, db, service, productID)
	if _, err := service.Transition(ctx, sent.ID, StatusSentToKitchen, auth.Principal{ID: managerID, Role: auth.RoleManager}); err != nil {
		t.Fatalf("approve QR order: %v", err)
	}
	cancelled, err = service.CancelByParticipant(ctx, sent.ID, sentToken)
	if err != nil || cancelled.Status != StatusCancelled {
		t.Fatalf("participant cancel sent order = %+v, %v", cancelled, err)
	}

	preparing, preparingToken := createParticipantOrder(t, ctx, db, service, productID)
	if _, err := service.Transition(ctx, preparing.ID, StatusSentToKitchen, auth.Principal{ID: managerID, Role: auth.RoleManager}); err != nil {
		t.Fatalf("approve preparing fixture: %v", err)
	}
	if _, err := service.Transition(ctx, preparing.ID, StatusPreparing, auth.Principal{ID: kitchenID, Role: auth.RoleKitchen}); err != nil {
		t.Fatalf("start preparing fixture: %v", err)
	}
	if _, err := service.CancelByParticipant(ctx, preparing.ID, preparingToken); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("participant cancel after preparation starts error = %v, want ErrInvalidTransition", err)
	}
}

func createParticipantOrder(t *testing.T, ctx context.Context, db *sql.DB, service *Service, productID string) (Order, string) {
	t.Helper()
	created, err := service.Create(ctx, CreateInput{CustomerName: fmt.Sprintf("QR-%d", time.Now().UnixNano()), Items: []CreateItem{{ProductID: productID, Quantity: 1}}})
	if err != nil {
		t.Fatalf("create QR test order: %v", err)
	}
	qrToken, err := tokens.Generate()
	if err != nil {
		t.Fatalf("generate QR fixture token: %v", err)
	}
	var tableID, accountID, sessionID, participantID string
	if err := db.QueryRowContext(ctx, `INSERT INTO "DiningTable" ("label", "qrTokenHash") VALUES ($1, $2) RETURNING "id"::text`, fmt.Sprintf("QR table %d", time.Now().UnixNano()), tokens.Hash(qrToken)).Scan(&tableID); err != nil {
		t.Fatalf("create QR fixture table: %v", err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO "TableAccount" ("tableId") VALUES ($1) RETURNING "id"::text`, tableID).Scan(&accountID); err != nil {
		t.Fatalf("create QR fixture account: %v", err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO "TableOrderSession" ("tableId", "accountId") VALUES ($1, $2) RETURNING "id"::text`, tableID, accountID).Scan(&sessionID); err != nil {
		t.Fatalf("create QR fixture session: %v", err)
	}
	participantToken, err := tokens.Generate()
	if err != nil {
		t.Fatalf("generate participant fixture token: %v", err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO "TableOrderParticipant" ("sessionId", "name", "tokenHash") VALUES ($1, 'QR participant', $2) RETURNING "id"::text`, sessionID, tokens.Hash(participantToken)).Scan(&participantID); err != nil {
		t.Fatalf("create QR fixture participant: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Order" SET "tableId" = $2, "accountId" = $3, "sessionId" = $4, "participantId" = $5 WHERE "id" = $1`, created.ID, tableID, accountID, sessionID, participantID); err != nil {
		t.Fatalf("link QR fixture order: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "TableOrderParticipant" WHERE "id" = $1`, participantID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "TableOrderSession" WHERE "id" = $1`, sessionID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "TableAccount" WHERE "id" = $1`, accountID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "DiningTable" WHERE "id" = $1`, tableID)
	})
	return created.Order, participantToken
}

func TestOrderQueuesAndDetailsRespectStaffVisibility(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "Fila", 500, true, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })
	service := NewService(db)
	create := func(name string) Order {
		t.Helper()
		created, err := service.Create(ctx, CreateInput{CustomerName: fmt.Sprintf("%s-%d", name, time.Now().UnixNano()), Items: []CreateItem{{ProductID: productID, Quantity: 1}}})
		if err != nil {
			t.Fatalf("Create(%s): %v", name, err)
		}
		t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID) })
		return created.Order
	}
	waiting := create("waiting")
	sent := create("sent")
	preparing := create("preparing")
	managerID := createOrderTestUser(t, ctx, db, "MANAGER")
	kitchenID := createOrderTestUser(t, ctx, db, "KITCHEN")
	waiterID := createOrderTestUser(t, ctx, db, "WAITER")
	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" IN ($1, $2, $3)`, managerID, kitchenID, waiterID)
	})
	if _, err := service.Transition(ctx, sent.ID, StatusSentToKitchen, auth.Principal{ID: managerID, Role: auth.RoleManager}); err != nil {
		t.Fatalf("approve sent order: %v", err)
	}
	if _, err := service.Transition(ctx, preparing.ID, StatusSentToKitchen, auth.Principal{ID: managerID, Role: auth.RoleManager}); err != nil {
		t.Fatalf("approve preparing order: %v", err)
	}
	if _, err := service.Transition(ctx, preparing.ID, StatusPreparing, auth.Principal{ID: kitchenID, Role: auth.RoleKitchen}); err != nil {
		t.Fatalf("start preparation: %v", err)
	}

	waiterOrders, err := service.List(ctx, auth.RoleWaiter)
	if err != nil || !containsOrder(waiterOrders, waiting.ID) || containsOrder(waiterOrders, sent.ID) || containsOrder(waiterOrders, preparing.ID) {
		t.Fatalf("WAITER queue = %v, %v; want pending only", orderIDs(waiterOrders), err)
	}
	kitchenOrders, err := service.List(ctx, auth.RoleKitchen)
	if err != nil || containsOrder(kitchenOrders, waiting.ID) || !containsOrder(kitchenOrders, sent.ID) || !containsOrder(kitchenOrders, preparing.ID) {
		t.Fatalf("KITCHEN queue = %v, %v; want sent and preparing", orderIDs(kitchenOrders), err)
	}
	managerOrders, err := service.List(ctx, auth.RoleManager)
	if err != nil || !containsOrder(managerOrders, waiting.ID) || !containsOrder(managerOrders, sent.ID) || !containsOrder(managerOrders, preparing.ID) {
		t.Fatalf("MANAGER queue = %v, %v; want all statuses", orderIDs(managerOrders), err)
	}
	if _, err := service.Get(ctx, sent.ID, auth.RoleWaiter); !errors.Is(err, ErrNotFound) {
		t.Fatalf("WAITER detail outside queue error = %v, want ErrNotFound", err)
	}
	if got, err := service.Get(ctx, sent.ID, auth.RoleKitchen); err != nil || got.Status != StatusSentToKitchen {
		t.Fatalf("KITCHEN detail = %+v, %v", got, err)
	}
	if _, err := service.List(ctx, auth.Role("UNKNOWN")); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unknown role queue error = %v, want ErrForbidden", err)
	}
}

func TestOrderSummariesApplyPeriodAndKeepQueueCountsGlobal(t *testing.T) {
	db := openOrdersTestDatabase(t)
	ctx := context.Background()
	categoryID, productID := createOrderTestProduct(t, ctx, db, "Métrica", 600, true, false)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID) })
	service := NewService(db)
	create := func(name string) Order {
		t.Helper()
		created, err := service.Create(ctx, CreateInput{CustomerName: fmt.Sprintf("%s-%d", name, time.Now().UnixNano()), Items: []CreateItem{{ProductID: productID, Quantity: 1}}})
		if err != nil {
			t.Fatalf("Create(%s): %v", name, err)
		}
		t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "id" = $1`, created.ID) })
		return created.Order
	}
	pending, approved, cancelled, outsidePeriod := create("summary-pending"), create("summary-approved"), create("summary-cancelled"), create("summary-outside")
	waiterID := createOrderTestUser(t, ctx, db, "WAITER")
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" = $1`, waiterID) })
	actor := auth.Principal{ID: waiterID, Role: auth.RoleWaiter}
	if _, err := service.Transition(ctx, approved.ID, StatusSentToKitchen, actor); err != nil {
		t.Fatalf("approve fixture: %v", err)
	}
	kitchenID := createOrderTestUser(t, ctx, db, "KITCHEN")
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" = $1`, kitchenID) })
	if _, err := service.Transition(ctx, approved.ID, StatusPreparing, auth.Principal{ID: kitchenID, Role: auth.RoleKitchen}); err != nil {
		t.Fatalf("start fixture preparation: %v", err)
	}
	if _, err := service.Transition(ctx, approved.ID, StatusReady, auth.Principal{ID: kitchenID, Role: auth.RoleKitchen}); err != nil {
		t.Fatalf("finish fixture preparation: %v", err)
	}
	if _, err := service.Transition(ctx, cancelled.ID, StatusCancelled, actor); err != nil {
		t.Fatalf("cancel fixture: %v", err)
	}
	base := time.Date(2001, 2, 3, 12, 0, 0, 0, time.UTC)
	if _, err := db.ExecContext(ctx, `UPDATE "Order" SET "createdAt" = $2::timestamptz, "approvedAt" = CASE WHEN "id" = $3 THEN $2::timestamptz + interval '1 second' ELSE "approvedAt" END, "preparingAt" = CASE WHEN "id" = $3 THEN $2::timestamptz + interval '3 seconds' ELSE "preparingAt" END, "readyAt" = CASE WHEN "id" = $3 THEN $2::timestamptz + interval '6 seconds' ELSE "readyAt" END WHERE "id" IN ($1, $3, $4)`, pending.ID, base, approved.ID, cancelled.ID); err != nil {
		t.Fatalf("set summary fixture timestamps: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Order" SET "createdAt" = $2 WHERE "id" = $1`, outsidePeriod.ID, base.Add(time.Hour)); err != nil {
		t.Fatalf("move global queue fixture outside period: %v", err)
	}
	period := Period{From: base, To: base.Add(time.Hour)}
	result, err := service.Summarize(ctx, period)
	if err != nil {
		t.Fatalf("Summarize() error = %v", err)
	}
	if result.TotalOrders != 3 || result.PendingApprovalCount < 2 {
		t.Fatalf("Summary totals = %+v, want three period orders and global pending queue", result)
	}
	if result.AverageApprovalWaitMs == nil || *result.AverageApprovalWaitMs != 1000 || result.AverageKitchenQueueWaitMs == nil || *result.AverageKitchenQueueWaitMs != 2000 || result.AveragePreparationDurationMs == nil || *result.AveragePreparationDurationMs != 3000 {
		t.Fatalf("Summary averages = (%v,%v,%v), want (1000,2000,3000)", result.AverageApprovalWaitMs, result.AverageKitchenQueueWaitMs, result.AveragePreparationDurationMs)
	}
	approvals, err := service.SummarizeApprovals(ctx, period)
	if err != nil {
		t.Fatalf("SummarizeApprovals() error = %v", err)
	}
	var found bool
	for _, item := range approvals.Items {
		if item.WaiterID == waiterID {
			found = item.ApprovalCount == 1
		}
	}
	if !found {
		t.Fatalf("approval summary = %+v, want one approval for %s", approvals.Items, waiterID)
	}
}

func TestEmptyOrderSummaryAveragesAreNull(t *testing.T) {
	db := openOrdersTestDatabase(t)
	period := Period{
		From: time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(1800, 1, 2, 0, 0, 0, 0, time.UTC),
	}
	result, err := NewService(db).Summarize(context.Background(), period)
	if err != nil {
		t.Fatalf("Summarize(empty period) error = %v", err)
	}
	if result.TotalOrders != 0 || result.AverageApprovalWaitMs != nil || result.AverageKitchenQueueWaitMs != nil || result.AveragePreparationDurationMs != nil {
		t.Fatalf("empty summary = %+v; want zero orders and null averages", result)
	}
}

func containsOrder(orders []Order, id string) bool {
	for _, order := range orders {
		if order.ID == id {
			return true
		}
	}
	return false
}

func orderIDs(orders []Order) []string {
	ids := make([]string, 0, len(orders))
	for _, order := range orders {
		ids = append(ids, order.ID)
	}
	return ids
}

func openOrdersTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil || !(strings.HasSuffix(parsed.Path, "_test") || strings.EqualFold(strings.TrimPrefix(parsed.Path, "/"), "CardapioTests")) {
		t.Fatal("TEST_DATABASE_URL must target a database named CardapioTests or with a _test suffix")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open orders test PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		t.Fatalf("apply orders test migrations: %v", err)
	}
	return db
}

func createOrderTestProduct(t *testing.T, ctx context.Context, db *sql.DB, name string, price int32, available, deleted bool) (string, string) {
	t.Helper()
	var categoryID, productID string
	if err := db.QueryRowContext(ctx, `INSERT INTO "Category" ("name") VALUES ($1) RETURNING "id"::text`, fmt.Sprintf("orders-%d", time.Now().UnixNano())).Scan(&categoryID); err != nil {
		t.Fatalf("create order test category: %v", err)
	}
	var deletedAt any
	if deleted {
		deletedAt = time.Now().UTC()
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO "Product" ("categoryId", "name", "priceCents", "available", "deletedAt") VALUES ($1, $2, $3, $4, $5) RETURNING "id"::text`, categoryID, name, price, available, deletedAt).Scan(&productID); err != nil {
		t.Fatalf("create order test product: %v", err)
	}
	return categoryID, productID
}

func createOrderTestUser(t *testing.T, ctx context.Context, db *sql.DB, role string) string {
	t.Helper()
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO "User" ("name", "email", "passwordHash", "role") VALUES ($1, $2, 'unused-test-hash', $3) RETURNING "id"::text`, "Order test user", fmt.Sprintf("orders-%s-%d@example.test", strings.ToLower(role), time.Now().UnixNano()), role).Scan(&id); err != nil {
		t.Fatalf("create order test user: %v", err)
	}
	return id
}
