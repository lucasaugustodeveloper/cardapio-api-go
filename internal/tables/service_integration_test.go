package tables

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
	orderdomain "github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestTableQRLifecycleOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)

	created, err := service.Create(ctx, "  Patio  ")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.Label != "Patio" || created.MenuURL != "/mesa/"+created.Token || created.Token == "" {
		t.Fatalf("Create() = %+v, want trimmed label and relative menu URL", created)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "DiningTable" WHERE "id" = $1`, created.ID) })

	var storedHash []byte
	if err := db.QueryRowContext(ctx, `SELECT "qrTokenHash" FROM "DiningTable" WHERE "id" = $1`, created.ID).Scan(&storedHash); err != nil {
		t.Fatalf("read QR hash: %v", err)
	}
	if len(storedHash) != 32 || tokens.Matches(storedHash, created.Token) == false {
		t.Fatalf("stored QR credential is not the token hash")
	}
	var plaintextMatches int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "DiningTable" WHERE "id" = $1 AND "qrTokenHash" = $2`, created.ID, []byte(created.Token)).Scan(&plaintextMatches); err != nil {
		t.Fatalf("check QR plaintext persistence: %v", err)
	}
	if plaintextMatches != 0 {
		t.Fatal("QR token plaintext was stored")
	}

	resolved, err := service.Resolve(ctx, created.Token)
	if err != nil || resolved.Label != "Patio" {
		t.Fatalf("Resolve(valid token) = %+v, %v", resolved, err)
	}
	if _, err := service.Resolve(ctx, "invalid-token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(invalid token) error = %v, want ErrNotFound", err)
	}

	active := false
	listed, err := service.List(ctx, Filters{Active: &active})
	if err != nil {
		t.Fatalf("List(active=false): %v", err)
	}
	if containsTable(listed, created.ID) {
		t.Fatal("List(active=false) included an active table")
	}
	dateFiltered, err := service.List(ctx, Filters{From: "2026-12-01T00:00:00Z", To: "2026-12-31T00:00:00Z"})
	if err != nil || containsTable(dateFiltered, created.ID) {
		t.Fatalf("List(valid date range) = %+v, %v; want no table without a closed account in range", dateFiltered, err)
	}

	if err := service.Deactivate(ctx, created.ID); err != nil {
		t.Fatalf("Deactivate(): %v", err)
	}
	if _, err := service.Resolve(ctx, created.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(deactivated token) error = %v, want ErrNotFound", err)
	}
	inactive := false
	listed, err = service.List(ctx, Filters{Active: &inactive})
	if err != nil || !containsTable(listed, created.ID) {
		t.Fatalf("List(active=false) after deactivation includes table = %v, error = %v", containsTable(listed, created.ID), err)
	}

	rotated, err := service.RotateQRToken(ctx, created.ID)
	if err != nil {
		t.Fatalf("RotateQRToken(): %v", err)
	}
	if rotated.Token == created.Token || rotated.MenuURL != "/mesa/"+rotated.Token {
		t.Fatalf("RotateQRToken() = %+v, want new token and matching menu URL", rotated)
	}
	if _, err := service.Resolve(ctx, created.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(old token after rotation) error = %v, want ErrNotFound", err)
	}
	if _, err := service.Resolve(ctx, rotated.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(inactive rotated token) error = %v, want ErrNotFound", err)
	}

	if err := service.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete(): %v", err)
	}
	var deletedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT "deletedAt" FROM "DiningTable" WHERE "id" = $1`, created.ID).Scan(&deletedAt); err != nil || !deletedAt.Valid {
		t.Fatalf("deletedAt = %v, %v; want logical deletion", deletedAt, err)
	}
	if _, err := service.Resolve(ctx, rotated.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve(deleted table token) error = %v, want ErrNotFound", err)
	}
}

func TestTableCreateAndFiltersRejectInvalidInput(t *testing.T) {
	db := openTablesTestDatabase(t)
	service := NewService(db)
	ctx := context.Background()

	for _, label := range []string{"", "   ", strings.Repeat("x", 121)} {
		if _, err := service.Create(ctx, label); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Create(%d characters) error = %v, want ErrInvalidInput", len(label), err)
		}
	}
	if _, err := service.Resolve(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(empty token) error = %v, want ErrNotFound", err)
	}
	if _, err := service.List(ctx, Filters{From: "2026-12-07T00:00:00Z"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("List(from without to) error = %v, want ErrInvalidInput", err)
	}
	if _, err := service.List(ctx, Filters{From: "bad", To: "2026-12-07T00:00:00Z"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("List(invalid date range) error = %v, want ErrInvalidInput", err)
	}
}

func TestConcurrentFirstEntriesShareOneOpenAccountAndSessionOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Concurrent visit")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })

	const count = 8
	type result struct {
		participant ParticipantEntry
		err         error
	}
	results := make(chan result, count)
	var start sync.WaitGroup
	start.Add(1)
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			start.Wait()
			participant, err := service.Join(ctx, table.Token, fmt.Sprintf("Guest %d", i))
			results <- result{participant: participant, err: err}
		}(i)
	}
	start.Done()
	workers.Wait()
	close(results)

	participantIDs := make(map[string]bool, count)
	tokensSeen := make(map[string]bool, count)
	sessionID := ""
	for result := range results {
		if result.err != nil {
			t.Fatalf("Join() error = %v", result.err)
		}
		participant := result.participant
		if sessionID == "" {
			sessionID = participant.SessionID
		} else if participant.SessionID != sessionID {
			t.Errorf("concurrent participant sessionId = %q, want shared session %q", participant.SessionID, sessionID)
		}
		if participantIDs[participant.ParticipantID] || participant.ParticipantToken == "" || tokensSeen[participant.ParticipantToken] {
			t.Errorf("participant identity/token was empty or repeated: %+v", participant)
		}
		participantIDs[participant.ParticipantID] = true
		tokensSeen[participant.ParticipantToken] = true
		var storedHash []byte
		if err := db.QueryRowContext(ctx, `SELECT "tokenHash" FROM "TableOrderParticipant" WHERE "id" = $1`, participant.ParticipantID).Scan(&storedHash); err != nil {
			t.Fatalf("read participant token hash: %v", err)
		}
		if !tokens.Matches(storedHash, participant.ParticipantToken) {
			t.Errorf("participant token was not stored as its SHA-256 hash")
		}
	}
	var accountCount, sessionCount, participantCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableAccount" WHERE "tableId" = $1 AND "status" = 'OPEN'`, table.ID).Scan(&accountCount); err != nil {
		t.Fatalf("count active accounts: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderSession" WHERE "tableId" = $1 AND "isActive"`, table.ID).Scan(&sessionCount); err != nil {
		t.Fatalf("count active sessions: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderParticipant" WHERE "sessionId" = $1 AND "isActive"`, sessionID).Scan(&participantCount); err != nil {
		t.Fatalf("count active participants: %v", err)
	}
	if accountCount != 1 || sessionCount != 1 || participantCount != count {
		t.Fatalf("active visits = accounts:%d sessions:%d participants:%d; want 1, 1, %d", accountCount, sessionCount, participantCount, count)
	}
}

func TestSessionReadSharesActiveParticipantsAndScopesParticipantTokenOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	firstTable, err := service.Create(ctx, "Shared visit")
	if err != nil {
		t.Fatalf("Create(first table): %v", err)
	}
	secondTable, err := service.Create(ctx, "Separate visit")
	if err != nil {
		t.Fatalf("Create(second table): %v", err)
	}
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, firstTable.ID)
		cleanupVisitTestData(t, db, secondTable.ID)
	})

	first, err := service.Join(ctx, firstTable.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(first participant): %v", err)
	}
	second, err := service.Join(ctx, firstTable.Token, "Bob")
	if err != nil {
		t.Fatalf("Join(second participant): %v", err)
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("second participant sessionId = %q, want %q", second.SessionID, first.SessionID)
	}
	left, err := service.Join(ctx, firstTable.Token, "Carlos")
	if err != nil {
		t.Fatalf("Join(participant who left): %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "TableOrderParticipant" SET "isActive" = FALSE, "leftAt" = now() WHERE "id" = $1`, left.ParticipantID); err != nil {
		t.Fatalf("deactivate participant fixture: %v", err)
	}
	otherSession, err := service.Join(ctx, secondTable.Token, "Mallory")
	if err != nil {
		t.Fatalf("Join(other session): %v", err)
	}

	view, err := service.ReadSession(ctx, first.SessionID, first.ParticipantToken)
	if err != nil {
		t.Fatalf("ReadSession(authorized participant): %v", err)
	}
	if view.SessionID != first.SessionID || view.Revision != 3 || len(view.Participants) != 2 || len(view.Orders) != 0 || view.BasketTotalCents != 0 {
		t.Fatalf("ReadSession() = %+v; want active participants, revision 3 and empty order/basket totals", view)
	}
	if view.Participants[0].Name != "Alice" || view.Participants[1].Name != "Bob" {
		t.Errorf("participants = %+v; want stable name order Alice, Bob", view.Participants)
	}
	if _, err := service.ReadSession(ctx, first.SessionID, otherSession.ParticipantToken); !errors.Is(err, ErrInvalidParticipantToken) {
		t.Errorf("ReadSession(cross-session token) error = %v, want ErrInvalidParticipantToken", err)
	}
	if _, err := service.ReadSession(ctx, first.SessionID, "invalid-token"); !errors.Is(err, ErrInvalidParticipantToken) {
		t.Errorf("ReadSession(invalid token) error = %v, want ErrInvalidParticipantToken", err)
	}
}

func TestJoinRejectsInvalidNamesAndInactiveQROnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	for _, name := range []string{"", "   ", strings.Repeat("x", 121)} {
		if _, err := service.Join(ctx, "some-token", name); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Join(name length %d) error = %v, want ErrInvalidInput", len(name), err)
		}
	}
	if _, err := service.Join(ctx, "invalid-token", "Alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Join(invalid QR) error = %v, want ErrNotFound", err)
	}
	table, err := service.Create(ctx, "Inactive QR")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	if err := service.Deactivate(ctx, table.ID); err != nil {
		t.Fatalf("Deactivate(): %v", err)
	}
	if _, err := service.Join(ctx, table.Token, "Alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Join(inactive QR) error = %v, want ErrNotFound", err)
	}
	var accountCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableAccount" WHERE "tableId" = $1`, table.ID).Scan(&accountCount); err != nil {
		t.Fatalf("count accounts after rejected entry: %v", err)
	}
	if accountCount != 0 {
		t.Fatalf("rejected QR entry created %d accounts; want none", accountCount)
	}
}

func TestBasketMutationsEnforceOwnershipAndExpectedRevisionOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Basket visit")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	alice, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(Alice): %v", err)
	}
	bob, err := service.Join(ctx, table.Token, "Bob")
	if err != nil {
		t.Fatalf("Join(Bob): %v", err)
	}
	categoryID, productID := createTableTestProduct(t, ctx, db, "Available soup", 325, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})

	mutation, err := service.AddItem(ctx, alice.SessionID, alice.ParticipantToken, bob.Revision, AddBasketItemInput{ProductID: productID, Quantity: 2, Observation: stringPointer("extra limão")})
	if err != nil || mutation.Revision != 3 || mutation.Item.LineTotalCents != 650 {
		t.Fatalf("AddItem() = %+v, %v; want revision 3 and 650 cents", mutation, err)
	}
	updated, err := service.AddItem(ctx, alice.SessionID, alice.ParticipantToken, mutation.Revision, AddBasketItemInput{ProductID: productID, Quantity: 3})
	if err != nil || updated.Item.ID != mutation.Item.ID || updated.Revision != 4 || updated.Item.Quantity != 3 || updated.Item.Observation != nil {
		t.Fatalf("AddItem(existing product) = %+v, %v; want update same row and clear omitted observation", updated, err)
	}
	if _, err := service.AddItem(ctx, alice.SessionID, alice.ParticipantToken, mutation.Revision, AddBasketItemInput{ProductID: productID, Quantity: 4}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("AddItem(stale revision) error = %v, want ErrRevisionConflict", err)
	}
	readAfterConflict, err := service.ReadSession(ctx, alice.SessionID, alice.ParticipantToken)
	if err != nil || len(readAfterConflict.Participants) != 2 || len(readAfterConflict.Participants[0].Items) != 1 || readAfterConflict.Participants[0].Items[0].Quantity != 3 || readAfterConflict.Revision != updated.Revision {
		t.Fatalf("session after stale write = %+v, %v; want original basket and revision preserved", readAfterConflict, err)
	}
	if _, err := service.RemoveItem(ctx, bob.SessionID, bob.ParticipantToken, updated.Revision, updated.Item.ID); !errors.Is(err, ErrBasketItemNotFound) {
		t.Fatalf("RemoveItem(other participant item) error = %v, want ErrBasketItemNotFound", err)
	}

	longObservation := strings.Repeat("x", 500)
	observationRevision, err := service.SetParticipantObservation(ctx, alice.SessionID, alice.ParticipantToken, updated.Revision, longObservation)
	if err != nil || observationRevision != 5 {
		t.Fatalf("SetParticipantObservation(500 chars) revision=%d error=%v; want revision 5", observationRevision, err)
	}
	if _, err := service.SetParticipantObservation(ctx, alice.SessionID, alice.ParticipantToken, observationRevision, strings.Repeat("x", 501)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SetParticipantObservation(501 chars) error = %v, want ErrInvalidInput", err)
	}
	clearedRevision, err := service.SetParticipantObservation(ctx, alice.SessionID, alice.ParticipantToken, observationRevision, "")
	if err != nil || clearedRevision != 6 {
		t.Fatalf("SetParticipantObservation(empty) revision=%d error=%v; want revision 6", clearedRevision, err)
	}
	var observationIsNull bool
	if err := db.QueryRowContext(ctx, `SELECT "observation" IS NULL FROM "TableOrderParticipant" WHERE "id" = $1`, alice.ParticipantID).Scan(&observationIsNull); err != nil || !observationIsNull {
		t.Fatalf("participant observation is NULL = %v, error = %v; want empty input to clear it", observationIsNull, err)
	}
	removedRevision, err := service.RemoveItem(ctx, alice.SessionID, alice.ParticipantToken, clearedRevision, updated.Item.ID)
	if err != nil || removedRevision != 7 {
		t.Fatalf("RemoveItem(own item) revision=%d error=%v; want revision 7", removedRevision, err)
	}
	if _, err := service.AddItem(ctx, alice.SessionID, alice.ParticipantToken, removedRevision, AddBasketItemInput{ProductID: productID, Quantity: 2}); err != nil {
		t.Fatalf("AddItem(before leaving): %v", err)
	}
	leftRevision, err := service.Leave(ctx, alice.SessionID, alice.ParticipantToken, removedRevision+1)
	if err != nil || leftRevision != 9 {
		t.Fatalf("Leave() revision=%d error=%v; want revision 9", leftRevision, err)
	}
	view, err := service.ReadSession(ctx, bob.SessionID, bob.ParticipantToken)
	if err != nil || len(view.Participants) != 1 || view.Participants[0].Name != "Bob" || view.BasketTotalCents != 0 || view.Revision != leftRevision {
		t.Fatalf("ReadSession(after leave) = %+v, %v; want Bob only, empty basket and revision %d", view, err, leftRevision)
	}
	if _, err := service.ReadSession(ctx, alice.SessionID, alice.ParticipantToken); !errors.Is(err, ErrInvalidParticipantToken) {
		t.Fatalf("ReadSession(left participant) error = %v, want ErrInvalidParticipantToken", err)
	}
}

func TestBasketMutationRejectsUnavailableProductsAndInvalidQuantitiesOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Basket validation")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	categoryID, unavailableID := createTableTestProduct(t, ctx, db, "Unavailable soup", 100, false)
	deletedCategoryID, deletedID := createTableTestProduct(t, ctx, db, "Deleted soup", 100, true)
	updateCategoryID, updateProductID := createTableTestProduct(t, ctx, db, "Soup becoming unavailable", 100, true)
	if _, err := db.ExecContext(ctx, `UPDATE "Product" SET "deletedAt" = now() WHERE "id" = $1`, deletedID); err != nil {
		t.Fatalf("soft-delete product fixture: %v", err)
	}
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, unavailableID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, deletedID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, deletedCategoryID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, updateProductID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, updateCategoryID)
	})
	for _, quantity := range []int{0, -1, 100} {
		if _, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: unavailableID, Quantity: quantity}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("AddItem(quantity=%d) error = %v, want ErrInvalidInput", quantity, err)
		}
	}
	if _, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: unavailableID, Quantity: 1}); !errors.Is(err, ErrUnavailableProduct) {
		t.Fatalf("AddItem(unavailable product) error = %v, want ErrUnavailableProduct", err)
	}
	if _, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: deletedID, Quantity: 1}); !errors.Is(err, ErrUnavailableProduct) {
		t.Fatalf("AddItem(deleted product) error = %v, want ErrUnavailableProduct", err)
	}
	if _, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: "not-a-uuid", Quantity: 1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("AddItem(invalid product id) error = %v, want ErrInvalidInput", err)
	}
	initial, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: updateProductID, Quantity: 2})
	if err != nil {
		t.Fatalf("AddItem(available product): %v", err)
	}
	if _, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, initial.Revision, AddBasketItemInput{ProductID: updateProductID, Quantity: 2, Observation: stringPointer(strings.Repeat("x", 501))}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("AddItem(observation=501 characters) error = %v, want ErrInvalidInput", err)
	}
	withMaxObservation, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, initial.Revision, AddBasketItemInput{ProductID: updateProductID, Quantity: 2, Observation: stringPointer(strings.Repeat("x", 500))})
	if err != nil || withMaxObservation.Revision != initial.Revision+1 {
		t.Fatalf("AddItem(observation=500 characters) revision=%d error=%v; want accepted", withMaxObservation.Revision, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Product" SET "available" = FALSE WHERE "id" = $1`, updateProductID); err != nil {
		t.Fatalf("make basket product unavailable: %v", err)
	}
	if _, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, withMaxObservation.Revision, AddBasketItemInput{ProductID: updateProductID, Quantity: 3}); !errors.Is(err, ErrUnavailableProduct) {
		t.Fatalf("AddItem(update to unavailable product) error = %v, want ErrUnavailableProduct", err)
	}
	view, err := service.ReadSession(ctx, participant.SessionID, participant.ParticipantToken)
	if err != nil || view.Revision != withMaxObservation.Revision || len(view.Participants) != 1 || len(view.Participants[0].Items) != 1 || view.Participants[0].Items[0].Quantity != 2 || view.Participants[0].Items[0].Observation == nil || len(*view.Participants[0].Items[0].Observation) != 500 {
		t.Fatalf("basket after unavailable update = %+v, %v; want original item and revision preserved", view, err)
	}
}

func TestBasketQuantityBoundariesOneAndNinetyNineAreAcceptedOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Quantity boundaries")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	categoryID, productID := createTableTestProduct(t, ctx, db, "Boundary product", 1, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})
	one, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: productID, Quantity: 1})
	if err != nil || one.Item.Quantity != 1 {
		t.Fatalf("AddItem(quantity=1) = %+v, %v; want accepted", one, err)
	}
	ninetyNine, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, one.Revision, AddBasketItemInput{ProductID: productID, Quantity: 99})
	if err != nil || ninetyNine.Item.Quantity != 99 {
		t.Fatalf("AddItem(quantity=99) = %+v, %v; want accepted", ninetyNine, err)
	}
}

func TestConcurrentBasketMutationsWithSameRevisionHaveSingleWinnerOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Concurrent basket")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	categoryID, productID := createTableTestProduct(t, ctx, db, "Concurrent product", 250, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})

	start := make(chan struct{})
	type result struct {
		mutation BasketMutation
		err      error
	}
	results := make(chan result, 2)
	for _, quantity := range []int{2, 3} {
		go func(quantity int) {
			<-start
			mutation, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: productID, Quantity: quantity})
			results <- result{mutation: mutation, err: err}
		}(quantity)
	}
	close(start)
	first := <-results
	second := <-results
	winners, conflicts := 0, 0
	for _, result := range []result{first, second} {
		switch {
		case result.err == nil:
			winners++
		case errors.Is(result.err, ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("concurrent AddItem() error = %v, want success or ErrRevisionConflict", result.err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatalf("concurrent mutations winners=%d conflicts=%d; want 1 each", winners, conflicts)
	}
	view, err := service.ReadSession(ctx, participant.SessionID, participant.ParticipantToken)
	if err != nil {
		t.Fatalf("ReadSession(): %v", err)
	}
	if view.Revision != participant.Revision+1 || len(view.Participants[0].Items) != 1 {
		t.Fatalf("session after race = revision %d items %d; want one revision and one item", view.Revision, len(view.Participants[0].Items))
	}
}

func TestSessionReadIncludesParticipantBasketsAndOrderSnapshotsOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Session details")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	var categoryID, productID string
	categoryName := fmt.Sprintf("Session category %d", time.Now().UnixNano())
	if err := db.QueryRowContext(ctx, `INSERT INTO "Category" ("name") VALUES ($1) RETURNING "id"::text`, categoryName).Scan(&categoryID); err != nil {
		t.Fatalf("insert category: %v", err)
	}
	productName := fmt.Sprintf("Soup %d", time.Now().UnixNano())
	if err := db.QueryRowContext(ctx, `INSERT INTO "Product" ("categoryId", "name", "priceCents") VALUES ($1, $2, 325) RETURNING "id"::text`, categoryID, productName).Scan(&productID); err != nil {
		t.Fatalf("insert product: %v", err)
	}
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})
	if _, err := db.ExecContext(ctx, `INSERT INTO "TableOrderItem" ("participantId", "productId", "quantity", "observation") VALUES ($1, $2, 2, 'extra quente')`, participant.ParticipantID, productID); err != nil {
		t.Fatalf("insert participant basket item: %v", err)
	}
	var orderID string
	if err := db.QueryRowContext(ctx, `
		INSERT INTO "Order" ("tableId", "accountId", "sessionId", "participantId", "customerName", "status", "subtotalCents", "totalCents", "trackingTokenHash")
		SELECT $1, a."id", $2, $3, 'Alice', 'PENDING_WAITRESS', 300, 300, $4
		FROM "TableAccount" a WHERE a."tableId" = $1 AND a."status" = 'OPEN'
		RETURNING "id"::text`, table.ID, participant.SessionID, participant.ParticipantID, tokens.Hash("tracking-"+table.ID)).Scan(&orderID); err != nil {
		t.Fatalf("insert session order: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO "OrderItem" ("orderId", "productName", "unitPriceCents", "quantity", "lineTotalCents", "participantId", "participantName", "observation") VALUES ($1, 'Soup snapshot', 150, 2, 300, $2, 'Alice', 'sem sal')`, orderID, participant.ParticipantID); err != nil {
		t.Fatalf("insert order snapshot: %v", err)
	}

	view, err := service.ReadSession(ctx, participant.SessionID, participant.ParticipantToken)
	if err != nil {
		t.Fatalf("ReadSession(): %v", err)
	}
	if view.BasketTotalCents != 650 || len(view.Participants) != 1 || len(view.Participants[0].Items) != 1 {
		t.Fatalf("basket view = %+v; want one item totaling 650 cents", view)
	}
	basketItem := view.Participants[0].Items[0]
	if basketItem.ProductID != productID || basketItem.ProductName != productName || basketItem.Quantity != 2 || basketItem.LineTotalCents != 650 || basketItem.Observation == nil || *basketItem.Observation != "extra quente" {
		t.Errorf("basket item = %+v; want current product and observation", basketItem)
	}
	if len(view.Orders) != 1 || view.Orders[0].ID != orderID || view.Orders[0].Status != "PENDING_WAITRESS" || view.Orders[0].TotalCents != 300 || len(view.Orders[0].Items) != 1 {
		t.Fatalf("session orders = %+v; want one pending order with one snapshot", view.Orders)
	}
	orderItem := view.Orders[0].Items[0]
	if orderItem.ProductName != "Soup snapshot" || orderItem.UnitPriceCents != 150 || orderItem.LineTotalCents != 300 || orderItem.ParticipantName == nil || *orderItem.ParticipantName != "Alice" {
		t.Errorf("order item = %+v; want immutable item snapshot", orderItem)
	}
}

func TestSendBasketCreatesIndividualOrderSnapshotsAndPreservesOtherBasketOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Order visit")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	alice, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(Alice): %v", err)
	}
	bob, err := service.Join(ctx, table.Token, "Bob")
	if err != nil {
		t.Fatalf("Join(Bob): %v", err)
	}
	categoryA, productA := createTableTestProduct(t, ctx, db, "Soup", 325, true)
	categoryB, productB := createTableTestProduct(t, ctx, db, "Tea", 150, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" IN ($1, $2)`, productA, productB)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" IN ($1, $2)`, categoryA, categoryB)
	})
	first, err := service.AddItem(ctx, alice.SessionID, alice.ParticipantToken, bob.Revision, AddBasketItemInput{ProductID: productA, Quantity: 2, Observation: stringPointer("sem cebola")})
	if err != nil {
		t.Fatalf("AddItem(Alice soup): %v", err)
	}
	second, err := service.AddItem(ctx, alice.SessionID, alice.ParticipantToken, first.Revision, AddBasketItemInput{ProductID: productB, Quantity: 1})
	if err != nil {
		t.Fatalf("AddItem(Alice tea): %v", err)
	}
	third, err := service.AddItem(ctx, bob.SessionID, bob.ParticipantToken, second.Revision, AddBasketItemInput{ProductID: productA, Quantity: 1})
	if err != nil {
		t.Fatalf("AddItem(Bob soup): %v", err)
	}

	sent, err := service.SendOrder(ctx, alice.SessionID, alice.ParticipantToken, third.Revision)
	if err != nil {
		t.Fatalf("SendOrder(): %v", err)
	}
	if sent.Revision != third.Revision+1 || sent.TrackingToken == "" || sent.Status != orderdomain.StatusPendingWaitress || sent.CustomerName != "Alice" || len(sent.Items) != 2 || sent.SubtotalCents != 800 {
		t.Fatalf("SendOrder() = %+v; want Alice's 2-item pending order, 800 cents and next revision", sent)
	}
	soupSnapshot := orderItemByProductID(t, sent.Items, productA)
	if soupSnapshot.ProductName != "Soup" || soupSnapshot.UnitPriceCents != 325 || soupSnapshot.Quantity != 2 || soupSnapshot.LineTotalCents != 650 {
		t.Errorf("soup order snapshot = %+v", soupSnapshot)
	}
	if soupSnapshot.ParticipantName == nil || *soupSnapshot.ParticipantName != "Alice" || soupSnapshot.Observation == nil || *soupSnapshot.Observation != "sem cebola" {
		t.Errorf("participant/observation snapshot = %+v; want Alice and sem cebola", soupSnapshot)
	}
	var storedHash []byte
	if err := db.QueryRowContext(ctx, `SELECT "trackingTokenHash" FROM "Order" WHERE "id" = $1`, sent.ID).Scan(&storedHash); err != nil || !tokens.Matches(storedHash, sent.TrackingToken) {
		t.Fatalf("tracking token was not persisted as a hash: hashLen=%d err=%v", len(storedHash), err)
	}
	var aliceBasketCount, bobBasketCount, linkedOrderCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderItem" WHERE "participantId" = $1`, alice.ParticipantID).Scan(&aliceBasketCount); err != nil {
		t.Fatalf("count Alice basket: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderItem" WHERE "participantId" = $1`, bob.ParticipantID).Scan(&bobBasketCount); err != nil {
		t.Fatalf("count Bob basket: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "Order" WHERE "id" = $1 AND "tableId" = $2 AND "sessionId" = $3 AND "participantId" = $4`, sent.ID, table.ID, alice.SessionID, alice.ParticipantID).Scan(&linkedOrderCount); err != nil {
		t.Fatalf("check linked order: %v", err)
	}
	if aliceBasketCount != 0 || bobBasketCount != 1 || linkedOrderCount != 1 {
		t.Fatalf("after send Alice basket=%d Bob basket=%d linked orders=%d; want 0, 1, 1", aliceBasketCount, bobBasketCount, linkedOrderCount)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Product" SET "name" = 'Changed soup', "priceCents" = 999 WHERE "id" = $1`, productA); err != nil {
		t.Fatalf("update catalog after order: %v", err)
	}
	tracked, err := orderdomain.NewService(db).Track(ctx, sent.ID, sent.TrackingToken)
	if err != nil {
		t.Fatalf("Track(sent table order): %v", err)
	}
	trackedSoup := orderItemByProductID(t, tracked.Items, productA)
	if trackedSoup.ProductName != "Soup" || trackedSoup.UnitPriceCents != 325 || trackedSoup.LineTotalCents != 650 || trackedSoup.ParticipantName == nil || *trackedSoup.ParticipantName != "Alice" || trackedSoup.Observation == nil || *trackedSoup.Observation != "sem cebola" {
		t.Fatalf("Track(sent table order) soup snapshot = %+v; want immutable snapshot", trackedSoup)
	}
	if _, err := orderdomain.NewService(db).CancelByParticipant(ctx, sent.ID, alice.ParticipantToken); err != nil {
		t.Fatalf("creator cancellation of pending table order: %v", err)
	}
}

func TestSendBasketRollsBackOrderAndKeepsBasketWhenSnapshotInsertFailsOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Rollback visit")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	categoryA, productA := createTableTestProduct(t, ctx, db, "Rollback product A", 200, true)
	categoryB, productB := createTableTestProduct(t, ctx, db, "Rollback product B", 300, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" IN ($1, $2)`, productA, productB)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" IN ($1, $2)`, categoryA, categoryB)
	})
	first, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: productA, Quantity: 1})
	if err != nil {
		t.Fatalf("AddItem(first product): %v", err)
	}
	second, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, first.Revision, AddBasketItemInput{ProductID: productB, Quantity: 1})
	if err != nil {
		t.Fatalf("AddItem(second product): %v", err)
	}
	indexName := fmt.Sprintf("test_fail_order_item_%d", time.Now().UnixNano())
	indexQuery := fmt.Sprintf(`CREATE UNIQUE INDEX %s ON "OrderItem" ("orderId") WHERE "participantId" = '%s'::uuid`, indexName, participant.ParticipantID)
	if _, err := db.ExecContext(ctx, indexQuery); err != nil {
		t.Fatalf("create rollback test constraint: %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DROP INDEX IF EXISTS `+indexName) })

	if _, err := service.SendOrder(ctx, participant.SessionID, participant.ParticipantToken, second.Revision); err == nil {
		t.Fatal("SendOrder() error = nil, want failure during second snapshot insert")
	}
	var orderCount, basketCount, revision int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "Order" WHERE "sessionId" = $1 AND "participantId" = $2`, participant.SessionID, participant.ParticipantID).Scan(&orderCount); err != nil {
		t.Fatalf("count orders after rollback: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderItem" WHERE "participantId" = $1`, participant.ParticipantID).Scan(&basketCount); err != nil {
		t.Fatalf("count basket after rollback: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT "revision" FROM "TableOrderSession" WHERE "id" = $1`, participant.SessionID).Scan(&revision); err != nil {
		t.Fatalf("read revision after rollback: %v", err)
	}
	if orderCount != 0 || basketCount != 2 || revision != second.Revision {
		t.Fatalf("after failed send orders=%d basketItems=%d revision=%d; want 0, 2, %d", orderCount, basketCount, revision, second.Revision)
	}
}

func TestSendBasketRejectsEmptyOrUnavailableBasketWithoutClearingItOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Unavailable visit")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	if _, err := service.SendOrder(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision); !errors.Is(err, ErrEmptyBasket) {
		t.Fatalf("SendOrder(empty basket) error = %v, want ErrEmptyBasket", err)
	}
	categoryID, productID := createTableTestProduct(t, ctx, db, "Paused product", 200, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})
	mutation, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: productID, Quantity: 2})
	if err != nil {
		t.Fatalf("AddItem(): %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "TableAccount" SET "status" = 'CLOSE_REQUESTED', "closeRequestedAt" = now() WHERE "tableId" = $1 AND "status" = 'OPEN'`, table.ID); err != nil {
		t.Fatalf("request account close: %v", err)
	}
	if _, err := service.SendOrder(ctx, participant.SessionID, participant.ParticipantToken, mutation.Revision); !errors.Is(err, ErrVisitNotOpen) {
		t.Fatalf("SendOrder(close-requested account) error = %v, want ErrVisitNotOpen", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "TableAccount" SET "status" = 'OPEN', "closeRequestedAt" = NULL WHERE "tableId" = $1 AND "status" = 'CLOSE_REQUESTED'`, table.ID); err != nil {
		t.Fatalf("reopen account fixture: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Product" SET "available" = FALSE WHERE "id" = $1`, productID); err != nil {
		t.Fatalf("pause product: %v", err)
	}
	if _, err := service.SendOrder(ctx, participant.SessionID, participant.ParticipantToken, mutation.Revision); err == nil {
		t.Fatal("SendOrder(unavailable product) error = nil, want rejection")
	}
	var basketCount, orderCount, revision int
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderItem" WHERE "participantId" = $1`, participant.ParticipantID).Scan(&basketCount)
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM "Order" WHERE "participantId" = $1`, participant.ParticipantID).Scan(&orderCount)
	_ = db.QueryRowContext(ctx, `SELECT "revision" FROM "TableOrderSession" WHERE "id" = $1`, participant.SessionID).Scan(&revision)
	if basketCount != 1 || orderCount != 0 || revision != mutation.Revision {
		t.Fatalf("after rejected send basket=%d orders=%d revision=%d; want 1, 0, %d", basketCount, orderCount, revision, mutation.Revision)
	}
}

func TestTableOrdersListsOnlyNonCancelledOrdersFromActiveAccountOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Operational orders")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	pending := insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 800)
	approved := insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "SENT_TO_KITCHEN", 1200)
	insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "CANCELLED", 500)

	orders, err := service.TableOrders(ctx, table.ID)
	if err != nil {
		t.Fatalf("TableOrders(): %v", err)
	}
	if len(orders) != 2 {
		t.Fatalf("TableOrders() returned %d orders, want pending and approved only: %+v", len(orders), orders)
	}
	var total int64
	seen := map[string]bool{}
	for _, order := range orders {
		seen[order.ID] = true
		total += int64(order.TotalCents)
	}
	if !seen[pending] || !seen[approved] || total != 2000 {
		t.Fatalf("TableOrders() ids=%v total=%d, want active non-cancelled orders totaling 2000 cents", seen, total)
	}
}

func TestBatchTransitionAccountOrdersApprovesWithAuditThenCancelsEligibleOrdersOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Batch operations")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	pendingA := insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 300)
	pendingB := insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 400)
	userID := createTableTestUser(t, ctx, db, "WAITER")
	principal := auth.Principal{ID: userID, Role: auth.RoleWaiter}

	approved, err := service.TransitionAccountOrders(ctx, table.ID, orderdomain.StatusSentToKitchen, principal)
	if err != nil || approved != 2 {
		t.Fatalf("approve batch = %d, %v; want 2, nil", approved, err)
	}
	var audited int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "Order" WHERE "id" IN ($1, $2) AND "status" = 'SENT_TO_KITCHEN' AND "approvedByUserId" = $3 AND "approvedByRole" = 'WAITER' AND "approvedAt" IS NOT NULL`, pendingA, pendingB, userID).Scan(&audited); err != nil {
		t.Fatalf("count approved audit records: %v", err)
	}
	if audited != 2 {
		t.Fatalf("audited approvals = %d, want 2", audited)
	}
	insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 500)
	cancelled, err := service.TransitionAccountOrders(ctx, table.ID, orderdomain.StatusCancelled, principal)
	if err != nil || cancelled != 3 {
		t.Fatalf("cancel batch = %d, %v; want pending and sent orders (3), nil", cancelled, err)
	}
	empty, err := service.TransitionAccountOrders(ctx, table.ID, orderdomain.StatusCancelled, principal)
	if err != nil || empty != 0 {
		t.Fatalf("empty cancel batch = %d, %v; want 0, nil", empty, err)
	}
}

func TestConcurrentBatchTransitionAccountOrdersHasOneCompleteWinnerOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Concurrent batch")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	for i := 0; i < 3; i++ {
		insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", int32(100+i))
	}
	userID := createTableTestUser(t, ctx, db, "WAITER")
	principal := auth.Principal{ID: userID, Role: auth.RoleWaiter}
	type result struct {
		count int
		err   error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			count, err := service.TransitionAccountOrders(ctx, table.ID, orderdomain.StatusSentToKitchen, principal)
			results <- result{count: count, err: err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.count+second.count != 3 {
		t.Fatalf("concurrent batch results = (%d, %v), (%d, %v); want one complete batch of 3 and one empty batch", first.count, first.err, second.count, second.err)
	}
	var pending, sent int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE "status" = 'PENDING_WAITRESS'), count(*) FILTER (WHERE "status" = 'SENT_TO_KITCHEN') FROM "Order" WHERE "accountId" = (SELECT "id" FROM "TableAccount" WHERE "tableId" = $1 AND "status" = 'OPEN')`, table.ID).Scan(&pending, &sent); err != nil {
		t.Fatalf("count statuses after concurrent batches: %v", err)
	}
	if pending != 0 || sent != 3 {
		t.Fatalf("statuses after concurrent batches = pending %d, sent %d; want 0, 3", pending, sent)
	}
}

func TestBatchTransitionAccountOrdersRollsBackOnIntermediateDatabaseFailureOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Atomic batch")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	first := insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 300)
	second := insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 400)
	userID := createTableTestUser(t, ctx, db, "WAITER")
	principal := auth.Principal{ID: userID, Role: auth.RoleWaiter}

	functionName := fmt.Sprintf("test_fail_order_batch_%d", time.Now().UnixNano())
	triggerName := functionName + "_trigger"
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW."id" = '%s'::uuid THEN RAISE EXCEPTION 'injected batch failure'; END IF; RETURN NEW; END $$`, functionName, second)); err != nil {
		t.Fatalf("create batch failure function: %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DROP FUNCTION IF EXISTS `+functionName+`() CASCADE`) })
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON "Order" FOR EACH ROW EXECUTE FUNCTION %s()`, triggerName, functionName)); err != nil {
		t.Fatalf("create batch failure trigger: %v", err)
	}
	if _, err := service.TransitionAccountOrders(ctx, table.ID, orderdomain.StatusSentToKitchen, principal); err == nil {
		t.Fatal("TransitionAccountOrders() error = nil, want injected second-row update failure")
	}
	var firstStatus, secondStatus string
	if err := db.QueryRowContext(ctx, `SELECT "status" FROM "Order" WHERE "id" = $1`, first).Scan(&firstStatus); err != nil {
		t.Fatalf("read first order: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT "status" FROM "Order" WHERE "id" = $1`, second).Scan(&secondStatus); err != nil {
		t.Fatalf("read second order: %v", err)
	}
	if firstStatus != "PENDING_WAITRESS" || secondStatus != "PENDING_WAITRESS" {
		t.Fatalf("statuses after failed batch = %s, %s; want both orders unchanged", firstStatus, secondStatus)
	}
}

func TestTableAccountSeparatesGrandTotalVisibleOrdersAndHomonymousPeopleOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Account view")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	first, err := service.Join(ctx, table.Token, "Alex")
	if err != nil {
		t.Fatalf("Join(first): %v", err)
	}
	second, err := service.Join(ctx, table.Token, "Alex")
	if err != nil {
		t.Fatalf("Join(second): %v", err)
	}
	waiterID := createTableTestUser(t, ctx, db, "WAITER")
	managerID := createTableTestUser(t, ctx, db, "MANAGER")
	waiterOrder := insertTableTestOrder(t, ctx, db, table.ID, first.SessionID, first.ParticipantID, "SENT_TO_KITCHEN", 2000)
	managerOrder := insertTableTestOrder(t, ctx, db, table.ID, second.SessionID, second.ParticipantID, "SENT_TO_KITCHEN", 1200)
	insertTableTestOrder(t, ctx, db, table.ID, first.SessionID, first.ParticipantID, "PENDING_WAITRESS", 800)
	insertTableTestOrder(t, ctx, db, table.ID, second.SessionID, second.ParticipantID, "CANCELLED", 500)
	for _, record := range []struct{ orderID, userID, role string }{
		{waiterOrder, waiterID, "WAITER"},
		{managerOrder, managerID, "MANAGER"},
	} {
		if _, err := db.ExecContext(ctx, `UPDATE "Order" SET "approvedByUserId"=$2, "approvedByRole"=$3, "approvedAt"=now() WHERE "id"=$1`, record.orderID, record.userID, record.role); err != nil {
			t.Fatalf("approve account fixture: %v", err)
		}
	}

	view, err := service.Account(ctx, first.SessionID, first.ParticipantToken)
	if err != nil {
		t.Fatalf("Account(): %v", err)
	}
	if view.TotalCents != 4000 || view.Status != "OPEN" {
		t.Errorf("public account total/status = %d/%s; want 4000/OPEN", view.TotalCents, view.Status)
	}
	if len(view.Orders) != 1 || view.Orders[0].ID != waiterOrder {
		t.Errorf("public account visible orders = %+v; want only WAITER-approved order %s", view.Orders, waiterOrder)
	}

	operational, err := service.TableAccount(ctx, table.ID)
	if err != nil {
		t.Fatalf("TableAccount(): %v", err)
	}
	if operational.TotalCents != 4000 || len(operational.Orders) != 1 || operational.Orders[0].ID != waiterOrder {
		t.Errorf("waiter account = total %d, orders %+v; want 4000 and only %s", operational.TotalCents, operational.Orders, waiterOrder)
	}
	if len(operational.TotalsByPerson) != 2 {
		t.Fatalf("totalsByPerson = %+v; want two homonymous participants keyed independently", operational.TotalsByPerson)
	}
	people := map[string]int64{}
	for _, total := range operational.TotalsByPerson {
		if total.Name != "Alex" {
			t.Errorf("person total name = %q; want Alex", total.Name)
		}
		people[total.ParticipantID] = int64(total.TotalCents)
	}
	if people[first.ParticipantID] != 2800 || people[second.ParticipantID] != 1200 {
		t.Errorf("person totals = %v; want %s:2800 and %s:1200", people, first.ParticipantID, second.ParticipantID)
	}
}

func TestAccountCloseRequestRequiresEmptyActiveBasketsAndPreservesClosedHistoryOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Account lifecycle")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	participant, err := service.Join(ctx, table.Token, "Alice")
	if err != nil {
		t.Fatalf("Join(): %v", err)
	}
	waiterID := createTableTestUser(t, ctx, db, "WAITER")
	insertTableTestOrder(t, ctx, db, table.ID, participant.SessionID, participant.ParticipantID, "PENDING_WAITRESS", 500)
	categoryID, productID := createTableTestProduct(t, ctx, db, "Water", 350, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id" = $1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, categoryID)
	})
	mutation, err := service.AddItem(ctx, participant.SessionID, participant.ParticipantToken, participant.Revision, AddBasketItemInput{ProductID: productID, Quantity: 1})
	if err != nil {
		t.Fatalf("AddItem(): %v", err)
	}
	if err := service.RequestAccountClose(ctx, participant.SessionID, participant.ParticipantToken); !errors.Is(err, ErrBasketNotEmpty) {
		t.Fatalf("RequestAccountClose(non-empty basket) = %v; want ErrBasketNotEmpty", err)
	}
	if err := service.CloseTableAccount(ctx, table.ID, auth.Principal{ID: waiterID, Role: auth.RoleWaiter}); !errors.Is(err, ErrCloseRequestRequired) {
		t.Fatalf("CloseTableAccount(OPEN) = %v; want ErrCloseRequestRequired", err)
	}
	if _, err := service.RemoveItem(ctx, participant.SessionID, participant.ParticipantToken, mutation.Revision, mutation.Item.ID); err != nil {
		t.Fatalf("RemoveItem(): %v", err)
	}
	if err := service.RequestAccountClose(ctx, participant.SessionID, participant.ParticipantToken); err != nil {
		t.Fatalf("RequestAccountClose(): %v", err)
	}
	requests, err := service.AccountCloseRequests(ctx)
	if err != nil || len(requests) != 1 || int64(requests[0].TotalCents) != 500 || requests[0].TableID != table.ID {
		t.Fatalf("AccountCloseRequests() = %+v, %v; want this table with 500 cents", requests, err)
	}
	requestedView, err := service.TableAccount(ctx, table.ID)
	if err != nil || requestedView.Status != "CLOSE_REQUESTED" || int64(requestedView.TotalCents) != 500 {
		t.Fatalf("TableAccount(close requested) = %+v, %v; want CLOSE_REQUESTED / 500", requestedView, err)
	}
	if _, err := service.Join(ctx, table.Token, "Bob"); !errors.Is(err, ErrVisitNotOpen) {
		t.Fatalf("Join(close-requested account) = %v; want ErrVisitNotOpen", err)
	}
	if err := service.CloseTableAccount(ctx, table.ID, auth.Principal{ID: waiterID, Role: auth.RoleWaiter}); err != nil {
		t.Fatalf("CloseTableAccount(): %v", err)
	}
	oldView, err := service.Account(ctx, participant.SessionID, participant.ParticipantToken)
	if err != nil || oldView.Status != "CLOSED" || int64(oldView.TotalCents) != 500 {
		t.Fatalf("Account(closed history) = status %q total %d err %v; want CLOSED/500 and no error", oldView.Status, oldView.TotalCents, err)
	}
	var finalTotal int64
	if err := db.QueryRowContext(ctx, `SELECT "finalTotalCents" FROM "TableAccount" WHERE "id"=$1`, oldView.AccountID).Scan(&finalTotal); err != nil || finalTotal != 500 {
		t.Fatalf("stored final total = %d, err %v; want 500", finalTotal, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "Order" SET "totalCents"=900 WHERE "accountId"=$1`, oldView.AccountID); err != nil {
		t.Fatalf("change historical order fixture: %v", err)
	}
	oldView, err = service.Account(ctx, participant.SessionID, participant.ParticipantToken)
	if err != nil || int64(oldView.TotalCents) != 500 {
		t.Fatalf("Account(after history mutation) total=%d err=%v; want frozen 500", oldView.TotalCents, err)
	}
	newParticipant, err := service.Join(ctx, table.Token, "Bob")
	if err != nil {
		t.Fatalf("Join(new visit): %v", err)
	}
	if newParticipant.SessionID == participant.SessionID {
		t.Fatalf("new visit reused session %s", newParticipant.SessionID)
	}
	newView, err := service.Account(ctx, newParticipant.SessionID, newParticipant.ParticipantToken)
	if err != nil || newView.Status != "OPEN" || newView.TotalCents != 0 {
		t.Fatalf("new visit account = %+v, err %v; want empty OPEN account", newView, err)
	}
}

func TestConcurrentAccountCloseRequestAndBasketSendRemainConsistentOnPostgres(t *testing.T) {
	db := openTablesTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)
	table, err := service.Create(ctx, "Account close race")
	if err != nil {
		t.Fatalf("Create(table): %v", err)
	}
	t.Cleanup(func() { cleanupVisitTestData(t, db, table.ID) })
	requester, err := service.Join(ctx, table.Token, "Requester")
	if err != nil {
		t.Fatalf("Join(requester): %v", err)
	}
	sender, err := service.Join(ctx, table.Token, "Sender")
	if err != nil {
		t.Fatalf("Join(sender): %v", err)
	}
	categoryID, productID := createTableTestProduct(t, ctx, db, "Tea", 250, true)
	t.Cleanup(func() {
		cleanupVisitTestData(t, db, table.ID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Product" WHERE "id"=$1`, productID)
		_, _ = db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id"=$1`, categoryID)
	})
	mutation, err := service.AddItem(ctx, sender.SessionID, sender.ParticipantToken, sender.Revision, AddBasketItemInput{ProductID: productID, Quantity: 1})
	if err != nil {
		t.Fatalf("AddItem(): %v", err)
	}
	type closeResult struct{ err error }
	type sendResult struct {
		order SentOrder
		err   error
	}
	start := make(chan struct{})
	closed := make(chan closeResult, 1)
	sent := make(chan sendResult, 1)
	go func() {
		<-start
		closed <- closeResult{err: service.RequestAccountClose(ctx, requester.SessionID, requester.ParticipantToken)}
	}()
	go func() {
		<-start
		order, err := service.SendOrder(ctx, sender.SessionID, sender.ParticipantToken, mutation.Revision)
		sent <- sendResult{order: order, err: err}
	}()
	close(start)
	closeAttempt, sendAttempt := <-closed, <-sent
	if sendAttempt.err != nil {
		t.Fatalf("SendOrder() in close race = %v; want serialized successful send", sendAttempt.err)
	}
	if closeAttempt.err != nil && !errors.Is(closeAttempt.err, ErrBasketNotEmpty) {
		t.Fatalf("RequestAccountClose() in race = %v; want success or ErrBasketNotEmpty", closeAttempt.err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT "status" FROM "TableAccount" WHERE "tableId"=$1`, table.ID).Scan(&status); err != nil {
		t.Fatalf("read account state: %v", err)
	}
	var basketCount, orderCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "TableOrderItem" WHERE "participantId"=$1`, sender.ParticipantID).Scan(&basketCount); err != nil {
		t.Fatalf("count sent basket: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "Order" WHERE "accountId"=(SELECT "id" FROM "TableAccount" WHERE "tableId"=$1)`, table.ID).Scan(&orderCount); err != nil {
		t.Fatalf("count sent orders: %v", err)
	}
	if basketCount != 0 || orderCount != 1 {
		t.Fatalf("after close race status=%s basket=%d orders=%d; want sent basket cleared and one order", status, basketCount, orderCount)
	}
	if (closeAttempt.err == nil) != (status == "CLOSE_REQUESTED") {
		t.Fatalf("close result=%v account status=%s; request result and persisted state disagree", closeAttempt.err, status)
	}
}

func insertTableTestOrder(t *testing.T, ctx context.Context, db *sql.DB, tableID, sessionID, participantID, status string, total int32) string {
	t.Helper()
	var id string
	if err := db.QueryRowContext(ctx, `
		INSERT INTO "Order" ("tableId", "accountId", "sessionId", "participantId", "customerName", "status", "subtotalCents", "totalCents", "trackingTokenHash")
		SELECT $1, a."id", $2, $3, 'Alice', $4, $5, $5, $6
		FROM "TableAccount" a WHERE a."tableId" = $1 AND a."status" = 'OPEN'
		RETURNING "id"::text`, tableID, sessionID, participantID, status, total, tokens.Hash(fmt.Sprintf("tracking-%d-%d", time.Now().UnixNano(), total))).Scan(&id); err != nil {
		t.Fatalf("insert table order: %v", err)
	}
	return id
}

func createTableTestUser(t *testing.T, ctx context.Context, db *sql.DB, role string) string {
	t.Helper()
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO "User" ("name", "email", "passwordHash", "role") VALUES ('Table test user', $1, 'unused-test-hash', $2) RETURNING "id"::text`, fmt.Sprintf("tables-%s-%d@example.test", strings.ToLower(role), time.Now().UnixNano()), role).Scan(&id); err != nil {
		t.Fatalf("insert table test user: %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM "User" WHERE "id" = $1`, id) })
	return id
}

func cleanupVisitTestData(t *testing.T, db *sql.DB, tableID string) {
	t.Helper()
	ctx := context.Background()
	_, _ = db.ExecContext(ctx, `DELETE FROM "OrderItem" WHERE "orderId" IN (SELECT "id" FROM "Order" WHERE "tableId" = $1)`, tableID)
	_, _ = db.ExecContext(ctx, `DELETE FROM "Order" WHERE "tableId" = $1`, tableID)
	_, _ = db.ExecContext(ctx, `DELETE FROM "TableOrderItem" WHERE "participantId" IN (SELECT p."id" FROM "TableOrderParticipant" p JOIN "TableOrderSession" s ON s."id" = p."sessionId" WHERE s."tableId" = $1)`, tableID)
	_, _ = db.ExecContext(ctx, `DELETE FROM "TableOrderParticipant" p USING "TableOrderSession" s WHERE p."sessionId" = s."id" AND s."tableId" = $1`, tableID)
	_, _ = db.ExecContext(ctx, `DELETE FROM "TableOrderSession" WHERE "tableId" = $1`, tableID)
	_, _ = db.ExecContext(ctx, `DELETE FROM "TableAccount" WHERE "tableId" = $1`, tableID)
	_, err := db.ExecContext(ctx, `DELETE FROM "DiningTable" WHERE "id" = $1`, tableID)
	if err != nil {
		t.Errorf("cleanup table visit data: %v", err)
	}
}

func createTableTestProduct(t *testing.T, ctx context.Context, db *sql.DB, name string, price int, available bool) (string, string) {
	t.Helper()
	categoryName := fmt.Sprintf("Table category %d", time.Now().UnixNano())
	var categoryID, productID string
	if err := db.QueryRowContext(ctx, `INSERT INTO "Category" ("name") VALUES ($1) RETURNING "id"::text`, categoryName).Scan(&categoryID); err != nil {
		t.Fatalf("insert table test category: %v", err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO "Product" ("categoryId", "name", "priceCents", "available") VALUES ($1, $2, $3, $4) RETURNING "id"::text`, categoryID, name, price, available).Scan(&productID); err != nil {
		t.Fatalf("insert table test product: %v", err)
	}
	return categoryID, productID
}

func stringPointer(value string) *string { return &value }

func orderItemByProductID(t *testing.T, items []orderdomain.OrderItem, productID string) orderdomain.OrderItem {
	t.Helper()
	for _, item := range items {
		if item.ProductID == productID {
			return item
		}
	}
	t.Fatalf("order items do not include product %s", productID)
	return orderdomain.OrderItem{}
}

func openTablesTestDatabase(t *testing.T) *sql.DB {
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
		t.Fatalf("open table test PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		t.Fatalf("apply table test migrations: %v", err)
	}
	return db
}

func containsTable(tables []Table, id string) bool {
	for _, table := range tables {
		if table.ID == id {
			return true
		}
	}
	return false
}
