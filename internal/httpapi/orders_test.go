package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
)

type stubOrdersService struct {
	input         orders.CreateInput
	created       orders.CreatedOrder
	cancelled     orders.Order
	cancelID      string
	cancelToken   string
	cancelErr     error
	tracked       orders.Order
	trackID       string
	trackToken    string
	createErr     error
	trackErr      error
	transitioned  orders.Order
	transitionID  string
	transitionTo  orders.Status
	principal     auth.Principal
	transitionErr error
	listed        []orders.Order
	listRole      auth.Role
	listErr       error
	got           orders.Order
	getID         string
	getRole       auth.Role
	getErr        error
	summary       orders.Summary
	summaryFrom   string
	summaryTo     string
	summaryErr    error
	approvals     orders.ApprovalsSummary
	approvalFrom  string
	approvalTo    string
	approvalErr   error
}

func (s *stubOrdersService) Create(_ context.Context, input orders.CreateInput) (orders.CreatedOrder, error) {
	s.input = input
	return s.created, s.createErr
}

func (s *stubOrdersService) Track(_ context.Context, id, token string) (orders.Order, error) {
	s.trackID, s.trackToken = id, token
	return s.tracked, s.trackErr
}

func (s *stubOrdersService) CancelByParticipant(_ context.Context, id, token string) (orders.Order, error) {
	s.cancelID, s.cancelToken = id, token
	return s.cancelled, s.cancelErr
}

func (s *stubOrdersService) Transition(_ context.Context, id string, target orders.Status, principal auth.Principal) (orders.Order, error) {
	s.transitionID, s.transitionTo, s.principal = id, target, principal
	return s.transitioned, s.transitionErr
}

func (s *stubOrdersService) List(_ context.Context, role auth.Role) ([]orders.Order, error) {
	s.listRole = role
	return s.listed, s.listErr
}

func (s *stubOrdersService) Get(_ context.Context, id string, role auth.Role) (orders.Order, error) {
	s.getID, s.getRole = id, role
	return s.got, s.getErr
}

func (s *stubOrdersService) Summary(_ context.Context, from, to string) (orders.Summary, error) {
	s.summaryFrom, s.summaryTo = from, to
	return s.summary, s.summaryErr
}

func (s *stubOrdersService) ApprovalsSummary(_ context.Context, from, to string) (orders.ApprovalsSummary, error) {
	s.approvalFrom, s.approvalTo = from, to
	return s.approvals, s.approvalErr
}

func TestCreateOrderIsPublicAndReturnsTrackingTokenOnce(t *testing.T) {
	service := &stubOrdersService{created: orders.CreatedOrder{
		Order:         orders.Order{ID: "9c5be3a4-e683-4a67-a8bc-60f8088227b8", CustomerName: "Ana", Status: orders.StatusPendingWaitress, SubtotalCents: 750, TotalCents: 750, Items: []orders.OrderItem{}},
		TrackingToken: "tracking-secret",
	}}
	request := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"customerName":"Ana","items":[{"productId":"d157bd18-e84b-4c55-98c6-ae586b668eaf","quantity":3}]}`))
	response := httptest.NewRecorder()
	NewRouterWithOrders(nil, "test", "strict", service).ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("POST /orders status = %d, body=%s; want 201", response.Code, response.Body.String())
	}
	if service.input.CustomerName != "Ana" || len(service.input.Items) != 1 || service.input.Items[0].Quantity != 3 {
		t.Fatalf("Create() input = %+v", service.input)
	}
	var body struct {
		ID            string `json:"id"`
		Status        string `json:"status"`
		TrackingToken string `json:"trackingToken"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.ID != service.created.ID || body.Status != string(orders.StatusPendingWaitress) || body.TrackingToken != "tracking-secret" {
		t.Fatalf("response = %+v", body)
	}
}

func TestCreateOrderRejectsInvalidInputBeforeCallingService(t *testing.T) {
	service := &stubOrdersService{}
	request := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"customerName":" ","items":[]}`))
	response := httptest.NewRecorder()
	NewRouterWithOrders(nil, "test", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("POST /orders status = %d, body=%s; want 400", response.Code, response.Body.String())
	}
	if service.input.CustomerName != "" {
		t.Fatalf("invalid request reached service: %+v", service.input)
	}
}

func TestOrderTrackingRequiresHeaderAndReturnsUnauthorizedForWrongToken(t *testing.T) {
	service := &stubOrdersService{trackErr: orders.ErrInvalidTrackingToken}
	request := httptest.NewRequest(http.MethodGet, "/orders/9c5be3a4-e683-4a67-a8bc-60f8088227b8/tracking", nil)
	response := httptest.NewRecorder()
	NewRouterWithOrders(nil, "test", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("tracking without token status = %d, body=%s; want 401", response.Code, response.Body.String())
	}
	if service.trackID != "9c5be3a4-e683-4a67-a8bc-60f8088227b8" || service.trackToken != "" {
		t.Fatalf("Track() arguments = (%q, %q)", service.trackID, service.trackToken)
	}

	service.trackErr = nil
	service.tracked = orders.Order{ID: service.trackID, Status: orders.StatusPendingWaitress}
	request = httptest.NewRequest(http.MethodGet, "/orders/9c5be3a4-e683-4a67-a8bc-60f8088227b8/tracking", nil)
	request.Header.Set("X-Order-Tracking-Token", "candidate-token")
	response = httptest.NewRecorder()
	NewRouterWithOrders(nil, "test", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.trackToken != "candidate-token" {
		t.Fatalf("tracking with token status = %d token=%q body=%s", response.Code, service.trackToken, response.Body.String())
	}
}

func TestParticipantCancellationUsesParticipantHeader(t *testing.T) {
	orderID := "9c5be3a4-e683-4a67-a8bc-60f8088227b8"
	service := &stubOrdersService{cancelled: orders.Order{ID: orderID, Status: orders.StatusCancelled}}
	request := httptest.NewRequest(http.MethodPost, "/orders/"+orderID+"/participant-cancellation", nil)
	request.Header.Set("X-Table-Participant-Token", "participant-secret")
	response := httptest.NewRecorder()
	NewRouterWithOrders(nil, "test", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.cancelID != orderID || service.cancelToken != "participant-secret" {
		t.Fatalf("participant cancellation status=%d id=%q token=%q body=%s", response.Code, service.cancelID, service.cancelToken, response.Body.String())
	}
}

func TestUnavailableProductErrorIncludesProductIDs(t *testing.T) {
	service := &stubOrdersService{createErr: orders.UnavailableProductsError{ProductIDs: []string{"d157bd18-e84b-4c55-98c6-ae586b668eaf"}}}
	request := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"customerName":"Ana","items":[{"productId":"d157bd18-e84b-4c55-98c6-ae586b668eaf","quantity":1}]}`))
	response := httptest.NewRecorder()
	NewRouterWithOrders(nil, "test", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("POST /orders status = %d, body=%s; want 409", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"unavailableProductIds":["d157bd18-e84b-4c55-98c6-ae586b668eaf"]`) {
		t.Fatalf("error response omits unavailable product ids: %s", response.Body.String())
	}
}

func TestTransitionRequiresAuthenticationAndForwardsPrincipal(t *testing.T) {
	orderID := "9c5be3a4-e683-4a67-a8bc-60f8088227b8"
	service := &stubOrdersService{transitioned: orders.Order{ID: orderID, Status: orders.StatusPreparing}}
	identity := &stubAuthService{principal: auth.Principal{ID: "b36b01a9-9d83-424f-89af-202fd8715b01", Role: auth.RoleKitchen}}
	router := NewRouterWithCatalogAndOrders(nil, "test", "strict", identity, nil, service)

	request := httptest.NewRequest(http.MethodPatch, "/orders/"+orderID+"/status", strings.NewReader(`{"status":"PREPARING"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("PATCH without bearer token status = %d, want 401", response.Code)
	}

	request = httptest.NewRequest(http.MethodPatch, "/orders/"+orderID+"/status", strings.NewReader(`{"status":"PREPARING"}`))
	request.Header.Set("Authorization", "Bearer kitchen-token")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("PATCH with bearer token status = %d body=%s, want 200", response.Code, response.Body.String())
	}
	if service.transitionID != orderID || service.transitionTo != orders.StatusPreparing || service.principal.ID != identity.principal.ID || service.principal.Role != auth.RoleKitchen {
		t.Fatalf("Transition() received id=%q target=%q principal=%+v", service.transitionID, service.transitionTo, service.principal)
	}
}

func TestOperationalQueueRequiresStaffAuthentication(t *testing.T) {
	service := &stubOrdersService{listed: []orders.Order{{ID: "9c5be3a4-e683-4a67-a8bc-60f8088227b8", Status: orders.StatusPendingWaitress}}}
	identity := &stubAuthService{principal: auth.Principal{ID: "b36b01a9-9d83-424f-89af-202fd8715b01", Role: auth.RoleWaiter}}
	router := NewRouterWithCatalogAndOrders(nil, "test", "strict", identity, nil, service)
	request := httptest.NewRequest(http.MethodGet, "/orders", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("GET /orders without bearer status = %d, want 401", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/orders", nil)
	request.Header.Set("Authorization", "Bearer waiter-token")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.listRole != auth.RoleWaiter {
		t.Fatalf("GET /orders status=%d role=%s body=%s", response.Code, service.listRole, response.Body.String())
	}
}

func TestOrderSummariesAreRestrictedToOwnerAndManager(t *testing.T) {
	service := &stubOrdersService{summary: orders.Summary{TotalOrders: 4}, approvals: orders.ApprovalsSummary{Items: []orders.WaiterApprovalCount{}}}
	for _, role := range []auth.Role{auth.RoleWaiter, auth.RoleKitchen} {
		identity := &stubAuthService{principal: auth.Principal{ID: "b36b01a9-9d83-424f-89af-202fd8715b01", Role: role}}
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/orders/summary", nil)
		request.Header.Set("Authorization", "Bearer staff-token")
		NewRouterWithCatalogAndOrders(nil, "test", "strict", identity, nil, service).ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Errorf("GET /orders/summary as %s status = %d, want 403", role, response.Code)
		}
	}
	identity := &stubAuthService{principal: auth.Principal{ID: "b36b01a9-9d83-424f-89af-202fd8715b01", Role: auth.RoleOwner}}
	router := NewRouterWithCatalogAndOrders(nil, "test", "strict", identity, nil, service)
	request := httptest.NewRequest(http.MethodGet, "/orders/summary?from=2026-12-06T00:00:00-03:00&to=2026-12-07T00:00:00-03:00", nil)
	request.Header.Set("Authorization", "Bearer owner-token")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.summaryFrom != "2026-12-06T00:00:00-03:00" || service.summaryTo != "2026-12-07T00:00:00-03:00" {
		t.Fatalf("GET /orders/summary status=%d range=(%q,%q) body=%s", response.Code, service.summaryFrom, service.summaryTo, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/orders/approvals/summary", nil)
	request.Header.Set("Authorization", "Bearer owner-token")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.approvalFrom != "" || service.approvalTo != "" {
		t.Fatalf("GET /orders/approvals/summary status=%d range=(%q,%q) body=%s", response.Code, service.approvalFrom, service.approvalTo, response.Body.String())
	}
}
