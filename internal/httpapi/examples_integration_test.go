package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/menu"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tables"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestDocumentedHTTPFlowsOnPostgres(t *testing.T) {
	db := openHTTPExampleTestDatabase(t)
	ctx := context.Background()
	stamp := time.Now().UTC().Format("20060102150405.000000000")
	managerEmail := "http-example-manager-" + strings.ReplaceAll(stamp, ".", "") + "@example.test"
	managerPassword := "ExampleOwnerPassword2026!"
	waiterEmail := "http-example-waiter-" + strings.ReplaceAll(stamp, ".", "") + "@example.test"
	waiterPassword := "ExampleWaiterPassword2026!"
	var categoryID, productID, tableID, sessionID, standaloneOrderID, tableOrderID string
	t.Cleanup(func() {
		for _, orderID := range []string{standaloneOrderID, tableOrderID} {
			if orderID != "" {
				if _, err := db.ExecContext(context.Background(), `DELETE FROM "Order" WHERE "id" = $1`, orderID); err != nil {
					t.Errorf("delete HTTP example order: %v", err)
				}
			}
		}
		if sessionID != "" {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "TableOrderParticipant" WHERE "sessionId" = $1`, sessionID); err != nil {
				t.Errorf("delete HTTP example participants: %v", err)
			}
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "TableOrderSession" WHERE "id" = $1`, sessionID); err != nil {
				t.Errorf("delete HTTP example session: %v", err)
			}
		}
		if tableID != "" {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "TableAccount" WHERE "tableId" = $1`, tableID); err != nil {
				t.Errorf("delete HTTP example account: %v", err)
			}
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "DiningTable" WHERE "id" = $1`, tableID); err != nil {
				t.Errorf("delete HTTP example table: %v", err)
			}
		}
		if productID != "" {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "Product" WHERE "id" = $1`, productID); err != nil {
				t.Errorf("delete HTTP example product: %v", err)
			}
		}
		if categoryID != "" {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "Category" WHERE "id" = $1`, categoryID); err != nil {
				t.Errorf("delete HTTP example category: %v", err)
			}
		}
		for _, email := range []string{managerEmail, waiterEmail} {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM "User" WHERE "email" = $1`, email); err != nil {
				t.Errorf("delete HTTP example user: %v", err)
			}
		}
	})

	if err := auth.ProvisionLocalOwner(ctx, db, "HTTP Example Owner", managerEmail, managerPassword); err != nil {
		t.Fatalf("provision example manager: %v", err)
	}
	catalog := menu.NewService(db)
	category, err := catalog.CreateCategory(ctx, "HTTP example category "+stamp)
	if err != nil {
		t.Fatalf("create example category: %v", err)
	}
	categoryID = category.ID
	product, err := catalog.CreateProduct(ctx, menu.CreateProductInput{
		CategoryID: category.ID,
		Name:       "HTTP example product " + stamp,
		Price:      money.PriceCents(850),
	})
	if err != nil {
		t.Fatalf("create example product: %v", err)
	}
	productID = product.ID

	const jwtSecret = "http-example-jwt-secret-at-least-32-bytes"
	authService := auth.NewService(db, []byte(jwtSecret), nil)
	ordersService := orders.NewService(db)
	tablesService := tables.NewService(db)
	handler := NewRouterWithCatalogAndOrders(
		[]string{"http://localhost:5173"}, "development", "lax", authService, catalog, ordersService, tablesService,
	)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create HTTP example cookie jar: %v", err)
	}
	client := &http.Client{Jar: jar, Transport: exampleHandlerTransport{handler: handler}}
	root := callHTTPExample(t, client, http.MethodGet, "/", nil, nil)
	requireExampleStatus(t, root, http.StatusOK)

	login := callHTTPExample(t, client, http.MethodPost, "/auth/login", map[string]any{"email": managerEmail, "password": managerPassword}, nil)
	requireExampleStatus(t, login, http.StatusOK)
	var loginBody struct {
		AccessToken string `json:"accessToken"`
	}
	decodeHTTPExample(t, login, &loginBody)
	if loginBody.AccessToken == "" {
		t.Fatal("login response omitted accessToken")
	}
	refresh := callHTTPExample(t, client, http.MethodPost, "/auth/refresh", nil, map[string]string{"Origin": "http://localhost:5173"})
	requireExampleStatus(t, refresh, http.StatusOK)
	logout := callHTTPExample(t, client, http.MethodPost, "/auth/logout", nil, map[string]string{"Origin": "http://localhost:5173"})
	requireExampleStatus(t, logout, http.StatusNoContent)
	login = callHTTPExample(t, client, http.MethodPost, "/auth/login", map[string]any{"email": managerEmail, "password": managerPassword}, nil)
	requireExampleStatus(t, login, http.StatusOK)
	decodeHTTPExample(t, login, &loginBody)
	managerToken := loginBody.AccessToken

	categories := callHTTPExample(t, client, http.MethodGet, "/categories", nil, nil)
	requireExampleStatus(t, categories, http.StatusOK)
	products := callHTTPExample(t, client, http.MethodGet, "/products?name="+url.QueryEscape(product.Name)+"&available=true&page=1&limit=10", nil, nil)
	requireExampleStatus(t, products, http.StatusOK)
	var productPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	decodeHTTPExample(t, products, &productPage)
	if len(productPage.Items) != 1 || productPage.Items[0].ID != productID {
		t.Fatalf("filtered product IDs = %#v, want only %s", productPage.Items, productID)
	}

	standalone := callHTTPExample(t, client, http.MethodPost, "/orders", map[string]any{
		"customerName": "HTTP Example Customer",
		"items":        []map[string]any{{"productId": productID, "quantity": 2}},
	}, nil)
	requireExampleStatus(t, standalone, http.StatusCreated)
	var standaloneBody struct {
		ID            string `json:"id"`
		TrackingToken string `json:"trackingToken"`
	}
	decodeHTTPExample(t, standalone, &standaloneBody)
	standaloneOrderID = standaloneBody.ID
	tracking := callHTTPExample(t, client, http.MethodGet, "/orders/"+standaloneBody.ID+"/tracking", nil, map[string]string{"X-Order-Tracking-Token": standaloneBody.TrackingToken})
	requireExampleStatus(t, tracking, http.StatusOK)

	createdTable := callHTTPExample(t, client, http.MethodPost, "/tables", map[string]string{"label": "HTTP example table " + stamp}, map[string]string{"Authorization": "Bearer " + managerToken})
	requireExampleStatus(t, createdTable, http.StatusCreated)
	var createdTableBody struct {
		ID      string `json:"id"`
		MenuURL string `json:"menuUrl"`
	}
	decodeHTTPExample(t, createdTable, &createdTableBody)
	tableID = createdTableBody.ID
	tableToken := strings.TrimPrefix(createdTableBody.MenuURL, "/mesa/")
	if tableToken == createdTableBody.MenuURL || tableToken == "" {
		t.Fatalf("created table menuUrl = %q, want /mesa/{token}", createdTableBody.MenuURL)
	}
	join := callHTTPExample(t, client, http.MethodPost, "/table-order-sessions", map[string]string{"tableToken": tableToken, "name": "HTTP Example Participant"}, nil)
	requireExampleStatus(t, join, http.StatusCreated)
	var joinBody struct {
		SessionID        string `json:"sessionId"`
		ParticipantToken string `json:"participantToken"`
	}
	decodeHTTPExample(t, join, &joinBody)
	sessionID = joinBody.SessionID
	participantHeaders := map[string]string{"X-Table-Participant-Token": joinBody.ParticipantToken}
	readSession := callHTTPExample(t, client, http.MethodGet, "/table-order-sessions/"+sessionID, nil, participantHeaders)
	requireExampleStatus(t, readSession, http.StatusOK)
	initialRevision := readSession.Header.Get("ETag")
	if initialRevision == "" {
		t.Fatal("session response omitted initial ETag")
	}
	addHeaders := map[string]string{"X-Table-Participant-Token": joinBody.ParticipantToken, "If-Match": initialRevision}
	add := callHTTPExample(t, client, http.MethodPost, "/table-order-sessions/"+sessionID+"/items", map[string]any{"productId": productID, "quantity": 1, "observation": "No sugar"}, addHeaders)
	requireExampleStatus(t, add, http.StatusOK)
	newRevision := add.Header.Get("ETag")
	if newRevision == "" {
		t.Fatal("basket response omitted ETag")
	}
	sent := callHTTPExample(t, client, http.MethodPost, "/table-order-sessions/"+sessionID+"/orders", nil, map[string]string{"X-Table-Participant-Token": joinBody.ParticipantToken, "If-Match": newRevision})
	requireExampleStatus(t, sent, http.StatusCreated)
	var sentBody struct {
		ID string `json:"id"`
	}
	decodeHTTPExample(t, sent, &sentBody)
	tableOrderID = sentBody.ID
	account := callHTTPExample(t, client, http.MethodGet, "/table-order-sessions/"+sessionID+"/account", nil, participantHeaders)
	requireExampleStatus(t, account, http.StatusOK)
	closeRequest := callHTTPExample(t, client, http.MethodPost, "/table-order-sessions/"+sessionID+"/close-request", nil, participantHeaders)
	requireExampleStatus(t, closeRequest, http.StatusOK)

	createdWaiter := callHTTPExample(t, client, http.MethodPost, "/team-members", map[string]string{
		"name": "HTTP Example Waiter", "email": waiterEmail, "password": waiterPassword, "role": "WAITER",
	}, map[string]string{"Authorization": "Bearer " + managerToken})
	requireExampleStatus(t, createdWaiter, http.StatusCreated)
	waiterLogin := callHTTPExample(t, client, http.MethodPost, "/auth/login", map[string]string{"email": waiterEmail, "password": waiterPassword}, nil)
	requireExampleStatus(t, waiterLogin, http.StatusOK)
	var waiterLoginBody struct {
		AccessToken string `json:"accessToken"`
	}
	decodeHTTPExample(t, waiterLogin, &waiterLoginBody)
	waiterHeaders := map[string]string{"Authorization": "Bearer " + waiterLoginBody.AccessToken}
	closeRequests := callHTTPExample(t, client, http.MethodGet, "/tables/account-close-requests", nil, waiterHeaders)
	requireExampleStatus(t, closeRequests, http.StatusOK)
	waiterAccount := callHTTPExample(t, client, http.MethodGet, "/tables/"+tableID+"/account", nil, waiterHeaders)
	requireExampleStatus(t, waiterAccount, http.StatusOK)
	closeAccount := callHTTPExample(t, client, http.MethodPost, "/tables/"+tableID+"/account/close", nil, waiterHeaders)
	requireExampleStatus(t, closeAccount, http.StatusNoContent)
}

type exampleHandlerTransport struct {
	handler http.Handler
}

func (t exampleHandlerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response := httptest.NewRecorder()
	t.handler.ServeHTTP(response, request)
	result := response.Result()
	result.Request = request
	return result, nil
}

type httpExampleResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

func callHTTPExample(t *testing.T, client *http.Client, method, path string, body any, headers map[string]string) httpExampleResponse {
	t.Helper()
	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode HTTP example request: %v", err)
		}
		requestBody = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, "http://example.test"+path, requestBody)
	if err != nil {
		t.Fatalf("create HTTP example request: %v", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("send HTTP example request %s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read HTTP example response %s %s: %v", method, path, err)
	}
	return httpExampleResponse{Status: response.StatusCode, Header: response.Header, Body: responseBody}
}

func requireExampleStatus(t *testing.T, response httpExampleResponse, status int) {
	t.Helper()
	if response.Status != status {
		t.Fatalf("HTTP example status = %d, want %d; body=%s", response.Status, status, response.Body)
	}
}

func decodeHTTPExample(t *testing.T, response httpExampleResponse, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body, target); err != nil {
		t.Fatalf("decode HTTP example response: %v; body=%s", err, response.Body)
	}
}

func openHTTPExampleTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	if !strings.EqualFold(parsed.Path, "/CardapioTests") && !strings.HasSuffix(strings.ToLower(parsed.Path), "_test") {
		t.Fatal("TEST_DATABASE_URL must target a database named CardapioTests or with a _test suffix")
	}
	db, err := postgres.Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("open HTTP example test database: %v", err)
	}
	if err := postgres.ApplyMigrations(context.Background(), db, migrations.Files); err != nil {
		_ = db.Close()
		t.Fatalf("apply HTTP example migrations: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
