package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tables"
)

type stubTablesService struct {
	TablesService
	resolve   tables.Table
	filters   tables.Filters
	list      []tables.Table
	created   tables.CreatedTable
	listCalls int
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
