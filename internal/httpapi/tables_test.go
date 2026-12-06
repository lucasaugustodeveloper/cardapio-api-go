package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
	orderdomain "github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tables"
)

type stubTablesService struct {
	TablesService
	resolve               tables.Table
	filters               tables.Filters
	list                  []tables.Table
	created               tables.CreatedTable
	listCalls             int
	entry                 tables.ParticipantEntry
	view                  tables.SessionView
	joinCalls             int
	readToken             string
	mutationRevision      int
	mutationCalls         int
	mutationErr           error
	sentOrder             tables.SentOrder
	sendCalls             int
	sendToken             string
	tableOrders           []orderdomain.Order
	tableOrdersCalls      int
	batchCount            int
	batchCalls            int
	batchTarget           orderdomain.Status
	account               tables.AccountView
	accountCalls          int
	accountToken          string
	closeCalls            int
	closeRequestErr       error
	closeRequestList      []tables.AccountCloseRequest
	closeRequestListCalls int
	tableAccountCalls     int
	closeAccountCalls     int
	closePrincipal        auth.Principal
}

func (s *stubTablesService) Resolve(context.Context, string) (tables.Table, error) {
	return s.resolve, nil
}
func (s *stubTablesService) List(_ context.Context, filters tables.Filters) ([]tables.Table, error) {
	s.listCalls++
	s.filters = filters
	return s.list, nil
}
func (s *stubTablesService) Create(context.Context, string) (tables.CreatedTable, error) {
	return s.created, nil
}
func (s *stubTablesService) Deactivate(context.Context, string) error { return nil }
func (s *stubTablesService) RotateQRToken(context.Context, string) (tables.CreatedTable, error) {
	return s.created, nil
}
func (s *stubTablesService) Delete(context.Context, string) error { return nil }
func (s *stubTablesService) Join(context.Context, string, string) (tables.ParticipantEntry, error) {
	s.joinCalls++
	return s.entry, nil
}
func (s *stubTablesService) ReadSession(_ context.Context, _, token string) (tables.SessionView, error) {
	s.readToken = token
	return s.view, nil
}
func (s *stubTablesService) AddItem(_ context.Context, _, _ string, revision int, _ tables.AddBasketItemInput) (tables.BasketMutation, error) {
	s.mutationRevision = revision
	s.mutationCalls++
	return tables.BasketMutation{Revision: revision + 1}, s.mutationErr
}
func (s *stubTablesService) SetParticipantObservation(_ context.Context, _, _ string, revision int, _ string) (int, error) {
	s.mutationRevision = revision
	s.mutationCalls++
	return revision + 1, nil
}
func (s *stubTablesService) RemoveItem(_ context.Context, _, _ string, revision int, _ string) (int, error) {
	s.mutationRevision = revision
	s.mutationCalls++
	return revision + 1, nil
}
func (s *stubTablesService) Leave(_ context.Context, _, _ string, revision int) (int, error) {
	s.mutationRevision = revision
	s.mutationCalls++
	return revision + 1, nil
}
func (s *stubTablesService) SendOrder(_ context.Context, _, token string, revision int) (tables.SentOrder, error) {
	s.mutationRevision = revision
	s.sendCalls++
	s.sendToken = token
	s.sentOrder.Revision = revision + 1
	return s.sentOrder, s.mutationErr
}
func (s *stubTablesService) TableOrders(context.Context, string) ([]orderdomain.Order, error) {
	s.tableOrdersCalls++
	return s.tableOrders, nil
}
func (s *stubTablesService) TransitionAccountOrders(_ context.Context, _ string, target orderdomain.Status, _ auth.Principal) (int, error) {
	s.batchCalls++
	s.batchTarget = target
	return s.batchCount, nil
}
func (s *stubTablesService) Account(_ context.Context, _ string, token string) (tables.AccountView, error) {
	s.accountCalls++
	s.accountToken = token
	return s.account, nil
}
func (s *stubTablesService) RequestAccountClose(context.Context, string, string) error {
	s.closeCalls++
	return s.closeRequestErr
}
func (s *stubTablesService) AccountCloseRequests(context.Context) ([]tables.AccountCloseRequest, error) {
	s.closeRequestListCalls++
	return s.closeRequestList, nil
}
func (s *stubTablesService) TableAccount(context.Context, string) (tables.AccountView, error) {
	s.tableAccountCalls++
	return s.account, nil
}
func (s *stubTablesService) CloseTableAccount(_ context.Context, _ string, principal auth.Principal) error {
	s.closeAccountCalls++
	s.closePrincipal = principal
	return nil
}

func TestPublicAccountRoutesRequireParticipantTokenAndReturnAccount(t *testing.T) {
	const sessionID = "00000000-0000-4000-8000-000000000001"
	service := &stubTablesService{account: tables.AccountView{Status: "OPEN", TotalCents: 2500, Orders: []orderdomain.Order{}}}
	router := NewRouterWithTables(nil, "test", "strict", nil, service)
	withoutToken := httptest.NewRecorder()
	router.ServeHTTP(withoutToken, httptest.NewRequest(http.MethodGet, "/table-order-sessions/"+sessionID+"/account", nil))
	if withoutToken.Code != http.StatusUnauthorized || service.accountCalls != 0 {
		t.Fatalf("GET public account without token status=%d calls=%d; want 401 and no service call", withoutToken.Code, service.accountCalls)
	}
	request := httptest.NewRequest(http.MethodGet, "/table-order-sessions/"+sessionID+"/account", nil)
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.accountCalls != 1 || service.accountToken != "participant-secret" || !strings.Contains(response.Body.String(), `"totalCents":2500`) {
		t.Fatalf("GET public account status=%d calls=%d token=%q body=%s", response.Code, service.accountCalls, service.accountToken, response.Body.String())
	}
	closeRequest := httptest.NewRequest(http.MethodPost, "/table-order-sessions/"+sessionID+"/close-request", nil)
	closeRequest.Header.Set("X-Table-Participant-Token", "participant-secret")
	closeResponse := httptest.NewRecorder()
	router.ServeHTTP(closeResponse, closeRequest)
	if closeResponse.Code != http.StatusOK || service.closeCalls != 1 {
		t.Fatalf("POST close request status=%d calls=%d body=%s; want 200 and one service call", closeResponse.Code, service.closeCalls, closeResponse.Body.String())
	}
}

func TestAccountRejectsTotalOutsideSafeJSONIntegerRange(t *testing.T) {
	service := &stubTablesService{account: tables.AccountView{
		Status: "OPEN", TotalCents: money.AccountTotalCents(money.MaxSafeJSONInteger + 1), Orders: []orderdomain.Order{},
	}}
	request := httptest.NewRequest(http.MethodGet, "/table-order-sessions/00000000-0000-4000-8000-000000000001/account", nil)
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	response := httptest.NewRecorder()
	NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"statusCode":422`) {
		t.Fatalf("GET account with unsafe total status=%d body=%s; want 422", response.Code, response.Body.String())
	}
}

func TestAccountOperationsAreRestrictedToWaiter(t *testing.T) {
	const tableID = "00000000-0000-4000-8000-000000000001"
	for _, test := range []struct{ method, path string }{
		{http.MethodGet, "/tables/account-close-requests"},
		{http.MethodGet, "/tables/" + tableID + "/account"},
		{http.MethodPost, "/tables/" + tableID + "/account/close"},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			for _, role := range []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter, auth.RoleKitchen} {
				service := &stubTablesService{account: tables.AccountView{Status: "CLOSE_REQUESTED", TotalCents: 300}}
				identity := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: role}}
				request := httptest.NewRequest(test.method, test.path, nil)
				request.Header.Set("Authorization", "Bearer valid")
				response := httptest.NewRecorder()
				NewRouterWithTables(nil, "test", "strict", identity, service).ServeHTTP(response, request)
				if role == auth.RoleWaiter {
					wantStatus := http.StatusOK
					if test.method == http.MethodPost {
						wantStatus = http.StatusNoContent
					}
					if response.Code != wantStatus {
						t.Errorf("WAITER status=%d body=%s; want %d", response.Code, response.Body.String(), wantStatus)
					}
				} else if response.Code != http.StatusForbidden {
					t.Errorf("role %s status=%d body=%s; want 403", role, response.Code, response.Body.String())
				}
				if role != auth.RoleWaiter && (service.tableAccountCalls != 0 || service.closeAccountCalls != 0 || service.closeRequestListCalls != 0) {
					t.Errorf("forbidden route reached account service: account=%d close=%d requests=%d", service.tableAccountCalls, service.closeAccountCalls, service.closeRequestListCalls)
				}
			}
		})
	}
}

func TestResolveTableQRIsPublicAndReturnsOnlyLabel(t *testing.T) {
	service := &stubTablesService{resolve: tables.Table{ID: "hidden-id", Label: "Pátio", Active: true}}
	response := httptest.NewRecorder()
	NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tables/resolve/qr-token", nil))
	if response.Code != http.StatusOK || response.Body.String() != "{\"label\":\"Pátio\"}\n" {
		t.Fatalf("GET resolve status=%d body=%s; want only table label", response.Code, response.Body.String())
	}
}

func TestTableAdministrationRequiresOwnerOrManager(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter, auth.RoleKitchen} {
		t.Run(string(role), func(t *testing.T) {
			service := &stubTablesService{created: tables.CreatedTable{Table: tables.Table{ID: "table-id", Label: "Pátio"}, MenuURL: "/mesa/token"}}
			identity := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: role}}
			request := httptest.NewRequest(http.MethodPost, "/tables", strings.NewReader(`{"label":"Pátio"}`))
			request.Header.Set("Authorization", "Bearer valid")
			response := httptest.NewRecorder()
			NewRouterWithTables(nil, "test", "strict", identity, service).ServeHTTP(response, request)
			if role == auth.RoleOwner || role == auth.RoleManager {
				if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"menuUrl":"/mesa/token"`) || strings.Contains(response.Body.String(), `"token"`) {
					t.Fatalf("allowed table creation status=%d body=%s", response.Code, response.Body.String())
				}
			} else if response.Code != http.StatusForbidden {
				t.Fatalf("role %s status=%d body=%s; want 403", role, response.Code, response.Body.String())
			}
		})
	}
}

func TestTableOrderOperationsAllowWaiterAndDenyKitchen(t *testing.T) {
	const tableID = "00000000-0000-4000-8000-000000000001"
	for _, test := range []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/tables/" + tableID + "/orders"},
		{method: http.MethodPost, path: "/tables/" + tableID + "/orders/send-to-kitchen"},
		{method: http.MethodPost, path: "/tables/" + tableID + "/orders/cancel"},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			for _, role := range []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter, auth.RoleKitchen} {
				service := &stubTablesService{
					batchCount:  2,
					tableOrders: []orderdomain.Order{{ID: "order-id", CustomerName: "Alice", Status: orderdomain.StatusPendingWaitress, SubtotalCents: 300, TotalCents: 300}},
				}
				identity := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: role}}
				request := httptest.NewRequest(test.method, test.path, nil)
				request.Header.Set("Authorization", "Bearer valid")
				response := httptest.NewRecorder()
				NewRouterWithTables(nil, "test", "strict", identity, service).ServeHTTP(response, request)
				allowed := role == auth.RoleOwner || role == auth.RoleManager || role == auth.RoleWaiter
				if allowed && response.Code != http.StatusOK {
					t.Errorf("role %s status=%d body=%s; want 200", role, response.Code, response.Body.String())
				}
				if !allowed && response.Code != http.StatusForbidden {
					t.Errorf("role %s status=%d body=%s; want 403", role, response.Code, response.Body.String())
				}
				if allowed && test.method == http.MethodPost && (service.batchCalls != 1 || !strings.Contains(response.Body.String(), `"affectedCount":2`)) {
					t.Errorf("batch response calls=%d body=%s; want affectedCount 2", service.batchCalls, response.Body.String())
				}
				if allowed && test.method == http.MethodPost {
					wantTarget := orderdomain.StatusCancelled
					if strings.HasSuffix(test.path, "/send-to-kitchen") {
						wantTarget = orderdomain.StatusSentToKitchen
					}
					if service.batchTarget != wantTarget {
						t.Errorf("batch target = %s, want %s", service.batchTarget, wantTarget)
					}
				}
				if allowed && test.method == http.MethodGet && service.tableOrdersCalls != 1 {
					t.Errorf("TableOrders() calls=%d, want 1", service.tableOrdersCalls)
				}
				if allowed && test.method == http.MethodGet && !strings.Contains(response.Body.String(), `"totalCents":300`) {
					t.Errorf("GET table orders body=%s; want standard order totals", response.Body.String())
				}
				if !allowed && (service.batchCalls != 0 || service.tableOrdersCalls != 0) {
					t.Errorf("forbidden request reached service: batch=%d list=%d", service.batchCalls, service.tableOrdersCalls)
				}
			}
		})
	}
}

func TestTableListValidatesFiltersBeforeCallingService(t *testing.T) {
	service := &stubTablesService{}
	identity := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: auth.RoleOwner}}
	for _, target := range []string{"/tables?active=perhaps", "/tables?from=2026-12-01T00:00:00Z", "/tables?from=bad&to=2026-12-02T00:00:00Z"} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, target, nil)
		request.Header.Set("Authorization", "Bearer valid")
		NewRouterWithTables(nil, "test", "strict", identity, service).ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("GET %s status=%d body=%s; want 400", target, response.Code, response.Body.String())
		}
	}
	if service.listCalls != 0 {
		t.Fatalf("List() called %d times after invalid request filters", service.listCalls)
	}
}

func TestPublicParticipantJoinReturnsOneTimeCredential(t *testing.T) {
	service := &stubTablesService{entry: tables.ParticipantEntry{
		SessionID: "00000000-0000-4000-8000-000000000001", ParticipantID: "00000000-0000-4000-8000-000000000002",
		ParticipantToken: "participant-secret", Revision: 0,
	}}
	request := httptest.NewRequest(http.MethodPost, "/table-order-sessions", strings.NewReader(`{"tableToken":"qr-secret","name":"Alice"}`))
	response := httptest.NewRecorder()
	NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"sessionId":"00000000-0000-4000-8000-000000000001"`) || !strings.Contains(response.Body.String(), `"participantToken":"participant-secret"`) {
		t.Fatalf("POST /table-order-sessions status=%d body=%s", response.Code, response.Body.String())
	}
	if service.joinCalls != 1 {
		t.Fatalf("Join() calls = %d, want 1", service.joinCalls)
	}
}

func TestSessionReadRequiresParticipantTokenHeader(t *testing.T) {
	service := &stubTablesService{view: tables.SessionView{SessionID: "00000000-0000-4000-8000-000000000001", Revision: 0}}
	router := NewRouterWithTables(nil, "test", "strict", nil, service)
	withoutToken := httptest.NewRecorder()
	router.ServeHTTP(withoutToken, httptest.NewRequest(http.MethodGet, "/table-order-sessions/00000000-0000-4000-8000-000000000001", nil))
	if withoutToken.Code != http.StatusUnauthorized {
		t.Fatalf("GET session without token status=%d body=%s; want 401", withoutToken.Code, withoutToken.Body.String())
	}
	request := httptest.NewRequest(http.MethodGet, "/table-order-sessions/00000000-0000-4000-8000-000000000001", nil)
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.readToken != "participant-secret" || response.Header().Get("ETag") != `"0"` {
		t.Fatalf("GET session with participant token status=%d readToken=%q etag=%q body=%s", response.Code, service.readToken, response.Header().Get("ETag"), response.Body.String())
	}
}

func TestBasketWriteUsesIfMatchRevisionAndReturnsNewETag(t *testing.T) {
	service := &stubTablesService{}
	router := NewRouterWithTables(nil, "test", "strict", nil, service)
	request := httptest.NewRequest(http.MethodPost, "/table-order-sessions/00000000-0000-4000-8000-000000000001/items", strings.NewReader(`{"productId":"00000000-0000-4000-8000-000000000002","quantity":2}`))
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	request.Header.Set("If-Match", `"7"`)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.mutationCalls != 1 || service.mutationRevision != 7 || response.Header().Get("ETag") != `"8"` {
		t.Fatalf("POST basket status=%d calls=%d revision=%d etag=%q body=%s", response.Code, service.mutationCalls, service.mutationRevision, response.Header().Get("ETag"), response.Body.String())
	}
}

func TestEveryBasketMutationUsesIfMatchAndReturnsNewETag(t *testing.T) {
	const sessionID = "00000000-0000-4000-8000-000000000001"
	const itemID = "00000000-0000-4000-8000-000000000002"
	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodPost, path: "/table-order-sessions/" + sessionID + "/items", body: `{"productId":"00000000-0000-4000-8000-000000000002","quantity":1}`},
		{method: http.MethodPut, path: "/table-order-sessions/" + sessionID + "/participants/me/observation", body: `{"observation":"hello"}`},
		{method: http.MethodDelete, path: "/table-order-sessions/" + sessionID + "/items/" + itemID},
		{method: http.MethodPost, path: "/table-order-sessions/" + sessionID + "/leave"},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			service := &stubTablesService{}
			request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			request.Header.Set("X-Table-Participant-Token", "participant-secret")
			request.Header.Set("If-Match", `"5"`)
			response := httptest.NewRecorder()
			NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
			if response.Code != http.StatusOK || service.mutationCalls != 1 || service.mutationRevision != 5 || response.Header().Get("ETag") != `"6"` {
				t.Fatalf("status=%d calls=%d expectedRevision=%d etag=%q body=%s", response.Code, service.mutationCalls, service.mutationRevision, response.Header().Get("ETag"), response.Body.String())
			}
		})
	}
}

func TestBasketWriteRejectsMissingOrMalformedIfMatch(t *testing.T) {
	service := &stubTablesService{}
	for _, ifMatch := range []string{"", "7", `W/"7"`, `"-1"`, `"abc"`} {
		request := httptest.NewRequest(http.MethodPost, "/table-order-sessions/00000000-0000-4000-8000-000000000001/items", strings.NewReader(`{"productId":"00000000-0000-4000-8000-000000000002","quantity":1}`))
		request.Header.Set("X-Table-Participant-Token", "participant-secret")
		if ifMatch != "" {
			request.Header.Set("If-Match", ifMatch)
		}
		response := httptest.NewRecorder()
		NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("If-Match %q status=%d body=%s; want 400", ifMatch, response.Code, response.Body.String())
		}
	}
	if service.mutationCalls != 0 {
		t.Fatalf("service mutation calls = %d for invalid If-Match", service.mutationCalls)
	}
}

func TestStaleSessionRevisionMapsToConflict(t *testing.T) {
	service := &stubTablesService{mutationErr: tables.ErrRevisionConflict}
	request := httptest.NewRequest(http.MethodPost, "/table-order-sessions/00000000-0000-4000-8000-000000000001/items", strings.NewReader(`{"productId":"00000000-0000-4000-8000-000000000002","quantity":1}`))
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	request.Header.Set("If-Match", `"0"`)
	response := httptest.NewRecorder()
	NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"code":"SESSION_REVISION_CONFLICT"`) {
		t.Fatalf("stale revision status=%d body=%s; want 409 SESSION_REVISION_CONFLICT", response.Code, response.Body.String())
	}
}

func TestInvalidBasketInputMapsToBadRequest(t *testing.T) {
	service := &stubTablesService{mutationErr: tables.ErrInvalidInput}
	request := httptest.NewRequest(http.MethodPost, "/table-order-sessions/00000000-0000-4000-8000-000000000001/items", strings.NewReader(`{"productId":"00000000-0000-4000-8000-000000000002","quantity":1,"observation":"too long"}`))
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	request.Header.Set("If-Match", `"0"`)
	response := httptest.NewRecorder()
	NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid basket input status=%d body=%s; want 400", response.Code, response.Body.String())
	}
}

func TestParticipantObservationRequiresAStringField(t *testing.T) {
	for _, body := range []string{`{}`, `{"observation":null}`} {
		service := &stubTablesService{}
		request := httptest.NewRequest(http.MethodPut, "/table-order-sessions/00000000-0000-4000-8000-000000000001/participants/me/observation", strings.NewReader(body))
		request.Header.Set("X-Table-Participant-Token", "participant-secret")
		request.Header.Set("If-Match", `"0"`)
		response := httptest.NewRecorder()
		NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || service.mutationCalls != 0 {
			t.Errorf("observation body %s status=%d mutationCalls=%d; want 400 before service", body, response.Code, service.mutationCalls)
		}
	}
}

func TestSessionOrderSendAndConfirmAliasUseParticipantTokenAndRevision(t *testing.T) {
	const sessionID = "00000000-0000-4000-8000-000000000001"
	for _, test := range []struct {
		name      string
		path      string
		confirmed bool
	}{
		{name: "send", path: "/table-order-sessions/" + sessionID + "/orders"},
		{name: "confirm alias", path: "/table-order-sessions/" + sessionID + "/confirm", confirmed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &stubTablesService{sentOrder: tables.SentOrder{CreatedOrder: orderdomain.CreatedOrder{
				Order: orderdomain.Order{ID: "00000000-0000-4000-8000-000000000003", Status: orderdomain.StatusPendingWaitress}, TrackingToken: "tracking-secret",
			}}}
			request := httptest.NewRequest(http.MethodPost, test.path, nil)
			request.Header.Set("X-Table-Participant-Token", "participant-secret")
			request.Header.Set("If-Match", `"4"`)
			response := httptest.NewRecorder()
			NewRouterWithTables(nil, "test", "strict", nil, service).ServeHTTP(response, request)
			containsConfirmed := strings.Contains(response.Body.String(), `"confirmed":true`)
			if response.Code != http.StatusCreated || service.sendCalls != 1 || service.sendToken != "participant-secret" || service.mutationRevision != 4 || response.Header().Get("ETag") != `"5"` || !strings.Contains(response.Body.String(), `"trackingToken":"tracking-secret"`) || containsConfirmed != test.confirmed {
				t.Fatalf("POST %s status=%d calls=%d revision=%d etag=%q body=%s", test.path, response.Code, service.sendCalls, service.mutationRevision, response.Header().Get("ETag"), response.Body.String())
			}
		})
	}
}
