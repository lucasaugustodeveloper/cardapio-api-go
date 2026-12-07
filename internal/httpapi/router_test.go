package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/menu"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
)

type stubCatalogService struct {
	CatalogService
	category    menu.Category
	createCalls int
	lastRole    auth.Role
}

func (s *stubCatalogService) ListCategories(_ context.Context, role auth.Role) ([]menu.Category, error) {
	s.lastRole = role
	return []menu.Category{{ID: "category-1", Name: "Drinks", Products: []menu.Product{}}}, nil
}
func (s *stubCatalogService) CreateCategory(_ context.Context, name string) (menu.Category, error) {
	s.createCalls++
	s.category = menu.Category{ID: "category-1", Name: name}
	return s.category, nil
}
func (s *stubCatalogService) ListProducts(_ context.Context, filters menu.ProductFilters, _ auth.Role) (menu.ProductPage, error) {
	if filters.Page < 1 {
		return menu.ProductPage{}, menu.ErrInvalidInput
	}
	return menu.ProductPage{}, nil
}
func (s *stubCatalogService) GetCategory(_ context.Context, id string, _ auth.Role) (menu.Category, error) {
	return menu.Category{ID: id, Name: "Drinks", Products: []menu.Product{}}, nil
}
func (s *stubCatalogService) GetProduct(_ context.Context, id string, _ auth.Role) (menu.Product, error) {
	return menu.Product{ID: id, Name: "Soda", Price: money.PriceCents(350), Available: true}, nil
}
func (s *stubCatalogService) UpdateCategory(_ context.Context, id, name string) (menu.Category, error) {
	return menu.Category{ID: id, Name: name, Products: []menu.Product{}}, nil
}
func (s *stubCatalogService) DeleteCategory(context.Context, string) (bool, error) { return true, nil }
func (s *stubCatalogService) CreateProduct(_ context.Context, input menu.CreateProductInput) (menu.Product, error) {
	return menu.Product{ID: "product-1", Name: input.Name, Price: input.Price, Available: true, CategoryID: input.CategoryID}, nil
}
func (s *stubCatalogService) UpdateProduct(_ context.Context, id string, input menu.UpdateProductInput) (menu.Product, error) {
	return menu.Product{ID: id, Name: "Soda", Price: money.PriceCents(350), Available: true}, nil
}
func (s *stubCatalogService) DeleteProduct(context.Context, string) error { return nil }

func TestRootReturnsReferenceResponse(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	NewRouter().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/json")
	}
	if got := response.Body.String(); got != `{"message":"Enjoy the silence...","version":"0.1.0"}` {
		t.Fatalf("body = %q, want the documented JSON response", got)
	}
}

func TestWeatherforecastIsNotRegistered(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/weatherforecast", nil)
	response := httptest.NewRecorder()

	NewRouter().ServeHTTP(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
	if !strings.Contains(response.Body.String(), `"statusCode":404`) {
		t.Fatalf("body = %q, want documented error envelope", response.Body.String())
	}
}

func TestOpenAPIDocumentDescribesRootCamelCaseAndErrorResponses(t *testing.T) {
	response := httptest.NewRecorder()
	NewRouterWithConfig([]string{"http://localhost:5173"}, "development").ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/docs-json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /docs-json status = %d, want %d", response.Code, http.StatusOK)
	}
	var document struct {
		OpenAPI    string                                `json:"openapi"`
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
			SecuritySchemes map[string]struct {
				Type         string `json:"type"`
				Scheme       string `json:"scheme"`
				BearerFormat string `json:"bearerFormat"`
				In           string `json:"in"`
				Name         string `json:"name"`
			} `json:"securitySchemes"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatalf("/docs-json is invalid JSON: %v", err)
	}
	if document.OpenAPI == "" || document.Paths["/"]["get"] == nil {
		t.Fatalf("OpenAPI document omits version or GET /: %+v", document)
	}
	for _, route := range []struct {
		path   string
		method string
	}{
		{path: "/auth/login", method: "post"},
		{path: "/auth/refresh", method: "post"},
		{path: "/auth/logout", method: "post"},
		{path: "/team-members", method: "get"},
		{path: "/team-members", method: "post"},
		{path: "/categories", method: "get"},
		{path: "/categories", method: "post"},
		{path: "/categories/{id}", method: "get"},
		{path: "/categories/{id}", method: "put"},
		{path: "/categories/{id}", method: "delete"},
		{path: "/products", method: "get"},
		{path: "/products", method: "post"},
		{path: "/products/{id}", method: "get"},
		{path: "/products/{id}", method: "put"},
		{path: "/products/{id}", method: "delete"},
		{path: "/orders", method: "post"},
		{path: "/orders", method: "get"},
		{path: "/orders/summary", method: "get"},
		{path: "/orders/approvals/summary", method: "get"},
		{path: "/orders/{id}", method: "get"},
		{path: "/orders/{id}/tracking", method: "get"},
		{path: "/orders/{id}/participant-cancellation", method: "post"},
		{path: "/orders/{id}/status", method: "patch"},
		{path: "/tables/resolve/{token}", method: "get"},
		{path: "/tables", method: "get"},
		{path: "/tables", method: "post"},
		{path: "/tables/{tableId}/orders", method: "get"},
		{path: "/tables/{tableId}/orders/send-to-kitchen", method: "post"},
		{path: "/tables/{tableId}/orders/cancel", method: "post"},
		{path: "/tables/{id}/deactivate", method: "patch"},
		{path: "/tables/{id}/qr-token", method: "patch"},
		{path: "/tables/{id}", method: "delete"},
		{path: "/table-order-sessions", method: "post"},
		{path: "/table-order-sessions/{sessionId}", method: "get"},
		{path: "/table-order-sessions/{sessionId}/items", method: "post"},
		{path: "/table-order-sessions/{sessionId}/participants/me/observation", method: "put"},
		{path: "/table-order-sessions/{sessionId}/items/{itemId}", method: "delete"},
		{path: "/table-order-sessions/{sessionId}/leave", method: "post"},
		{path: "/table-order-sessions/{sessionId}/orders", method: "post"},
		{path: "/table-order-sessions/{sessionId}/confirm", method: "post"},
	} {
		if document.Paths[route.path][route.method] == nil {
			t.Errorf("OpenAPI omits %s %s", strings.ToUpper(route.method), route.path)
		}
	}
	rootProperties := document.Components.Schemas["RootResponse"].Properties
	if _, ok := rootProperties["message"]; !ok {
		t.Errorf("RootResponse properties = %#v, want camelCase message", rootProperties)
	}
	if _, ok := rootProperties["version"]; !ok {
		t.Errorf("RootResponse properties = %#v, want version", rootProperties)
	}
	for _, schema := range []string{"LoginResponse", "TeamMember", "CreateTeamMember", "Category", "Product", "ProductPage", "PageMeta", "CreateOrder", "CreateOrderItem", "CreatedOrder", "SentTableOrder", "ConfirmedTableOrder", "Order", "OrderItem", "OrderStatusUpdate", "OrdersSummary", "ApprovalsSummary", "WaiterApprovalCount"} {
		if _, ok := document.Components.Schemas[schema]; !ok {
			t.Errorf("OpenAPI omits %s schema", schema)
		}
	}
	for name, want := range map[string]struct{ typ, scheme, bearerFormat, in, header string }{
		"BearerAuth":            {typ: "http", scheme: "bearer", bearerFormat: "JWT"},
		"RefreshCookie":         {typ: "apiKey", in: "cookie", header: "refresh_token"},
		"OrderTrackingToken":    {typ: "apiKey", in: "header", header: "X-Order-Tracking-Token"},
		"TableParticipantToken": {typ: "apiKey", in: "header", header: "X-Table-Participant-Token"},
	} {
		got, ok := document.Components.SecuritySchemes[name]
		if !ok || got.Type != want.typ || got.Scheme != want.scheme || got.BearerFormat != want.bearerFormat || got.In != want.in || got.Name != want.header {
			t.Errorf("OpenAPI security scheme %s = %+v, want %+v", name, got, want)
		}
	}
	for _, protected := range []struct{ path, method, scheme string }{
		{"/team-members", "get", "BearerAuth"},
		{"/auth/refresh", "post", "RefreshCookie"},
		{"/auth/logout", "post", "RefreshCookie"},
		{"/orders/{id}/tracking", "get", "OrderTrackingToken"},
		{"/orders/{id}/participant-cancellation", "post", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}", "get", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/items", "post", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/participants/me/observation", "put", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/items/{itemId}", "delete", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/leave", "post", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/orders", "post", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/confirm", "post", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/account", "get", "TableParticipantToken"},
		{"/table-order-sessions/{sessionId}/close-request", "post", "TableParticipantToken"},
	} {
		var operation struct {
			Security []map[string]json.RawMessage `json:"security"`
		}
		if err := json.Unmarshal(document.Paths[protected.path][protected.method], &operation); err != nil {
			t.Fatalf("decode %s %s security: %v", protected.method, protected.path, err)
		}
		if len(operation.Security) != 1 {
			t.Errorf("%s %s security = %#v, want %s", protected.method, protected.path, operation.Security, protected.scheme)
			continue
		}
		if _, ok := operation.Security[0][protected.scheme]; !ok {
			t.Errorf("%s %s security = %#v, want %s", protected.method, protected.path, operation.Security, protected.scheme)
		}
	}
	var rootOperation struct {
		Responses map[string]json.RawMessage `json:"responses"`
	}
	if err := json.Unmarshal(document.Paths["/"]["get"], &rootOperation); err != nil {
		t.Fatalf("decode root OpenAPI operation: %v", err)
	}
	for _, status := range []string{"400", "401", "403", "409", "422", "429"} {
		if _, ok := rootOperation.Responses[status]; !ok {
			t.Errorf("GET / responses omit %s", status)
		}
	}
}

func TestCatalogRoutesArePublicForReadsAndManagerOnlyForWrites(t *testing.T) {
	catalog := &stubCatalogService{}
	authService := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: auth.RoleManager}}
	router := NewRouterWithCatalog(nil, "test", "strict", authService, catalog)

	read := httptest.NewRecorder()
	router.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/categories", nil))
	if read.Code != http.StatusOK || catalog.lastRole != "" {
		t.Fatalf("public GET /categories status=%d role=%q body=%s", read.Code, catalog.lastRole, read.Body.String())
	}

	unauthenticated := httptest.NewRecorder()
	router.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodPost, "/categories", strings.NewReader(`{"name":"Drinks"}`)))
	if unauthenticated.Code != http.StatusUnauthorized || catalog.createCalls != 0 {
		t.Fatalf("unauthenticated POST status=%d calls=%d body=%s", unauthenticated.Code, catalog.createCalls, unauthenticated.Body.String())
	}

	for _, role := range []auth.Role{auth.RoleWaiter, auth.RoleKitchen} {
		authService.principal.Role = role
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/categories", strings.NewReader(`{"name":"Drinks"}`))
		request.Header.Set("Authorization", "Bearer valid")
		router.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden || catalog.createCalls != 0 {
			t.Errorf("%s POST /categories status=%d calls=%d", role, response.Code, catalog.createCalls)
		}
	}

	authService.principal.Role = auth.RoleManager
	request := httptest.NewRequest(http.MethodPost, "/categories", strings.NewReader(`{"name":"Drinks"}`))
	request.Header.Set("Authorization", "Bearer valid")
	created := httptest.NewRecorder()
	router.ServeHTTP(created, request)
	if created.Code != http.StatusCreated || catalog.createCalls != 1 || !strings.Contains(created.Body.String(), `"name":"Drinks"`) {
		t.Fatalf("manager POST /categories status=%d calls=%d body=%s", created.Code, catalog.createCalls, created.Body.String())
	}
}

func TestCatalogRoutePermissionMatrix(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	cases := []struct {
		name, method, path, body string
		publicStatus             int
		managerStatus            int
	}{
		{"list categories", http.MethodGet, "/categories", "", http.StatusOK, http.StatusOK},
		{"get category", http.MethodGet, "/categories/" + id, "", http.StatusOK, http.StatusOK},
		{"create category", http.MethodPost, "/categories", `{"name":"Drinks"}`, http.StatusUnauthorized, http.StatusCreated},
		{"update category", http.MethodPut, "/categories/" + id, `{"name":"Drinks"}`, http.StatusUnauthorized, http.StatusOK},
		{"delete category", http.MethodDelete, "/categories/" + id, "", http.StatusUnauthorized, http.StatusNoContent},
		{"list products", http.MethodGet, "/products", "", http.StatusOK, http.StatusOK},
		{"get product", http.MethodGet, "/products/" + id, "", http.StatusOK, http.StatusOK},
		{"create product", http.MethodPost, "/products", `{"name":"Soda","price":3.50,"categoryId":"` + id + `"}`, http.StatusUnauthorized, http.StatusCreated},
		{"update product", http.MethodPut, "/products/" + id, `{"available":false}`, http.StatusUnauthorized, http.StatusOK},
		{"delete product", http.MethodDelete, "/products/" + id, "", http.StatusUnauthorized, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog := &stubCatalogService{}
			authService := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: auth.RoleManager}}
			router := NewRouterWithCatalog(nil, "test", "strict", authService, catalog)
			request := func(role auth.Role, withToken bool) *httptest.ResponseRecorder {
				req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
				if withToken {
					authService.principal.Role = role
					req.Header.Set("Authorization", "Bearer valid")
				}
				response := httptest.NewRecorder()
				router.ServeHTTP(response, req)
				return response
			}
			if got := request("", false).Code; got != tc.publicStatus {
				t.Errorf("public status=%d, want %d", got, tc.publicStatus)
			}
			if tc.publicStatus == http.StatusUnauthorized {
				for _, role := range []auth.Role{auth.RoleWaiter, auth.RoleKitchen} {
					if got := request(role, true).Code; got != http.StatusForbidden {
						t.Errorf("%s status=%d, want %d", role, got, http.StatusForbidden)
					}
				}
				if got := request(auth.RoleManager, true).Code; got != tc.managerStatus {
					t.Errorf("MANAGER status=%d, want %d", got, tc.managerStatus)
				}
				if got := request(auth.RoleOwner, true).Code; got != tc.managerStatus {
					t.Errorf("OWNER status=%d, want %d", got, tc.managerStatus)
				}
			}
		})
	}
}

func TestProductPaginationRejectsInvalidPageAndDeletedFilterRequiresManager(t *testing.T) {
	catalog := &stubCatalogService{}
	authService := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: auth.RoleWaiter}}
	router := NewRouterWithCatalog(nil, "test", "strict", authService, catalog)

	invalidPage := httptest.NewRecorder()
	router.ServeHTTP(invalidPage, httptest.NewRequest(http.MethodGet, "/products?page=0", nil))
	if invalidPage.Code != http.StatusBadRequest {
		t.Fatalf("GET /products?page=0 status=%d body=%s", invalidPage.Code, invalidPage.Body.String())
	}

	request := httptest.NewRequest(http.MethodGet, "/products?deleted=true", nil)
	request.Header.Set("Authorization", "Bearer valid")
	forbidden := httptest.NewRecorder()
	router.ServeHTTP(forbidden, request)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("WAITER GET /products?deleted=true status=%d body=%s", forbidden.Code, forbidden.Body.String())
	}
}

func TestProductPriceOverLimitReturnsUnprocessableEntity(t *testing.T) {
	catalog := &stubCatalogService{}
	authService := &stubAuthService{principal: auth.Principal{ID: "user-1", Role: auth.RoleManager}}
	router := NewRouterWithCatalog(nil, "test", "strict", authService, catalog)
	request := httptest.NewRequest(http.MethodPost, "/products", strings.NewReader(`{"name":"Expensive","price":21474836.48,"categoryId":"00000000-0000-4000-8000-000000000001"}`))
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"statusCode":422`) {
		t.Fatalf("over-limit product price status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestSwaggerUIIsAvailableOnlyInDevelopment(t *testing.T) {
	for _, environment := range []string{"development", "production"} {
		t.Run(environment, func(t *testing.T) {
			response := httptest.NewRecorder()
			NewRouterWithConfig([]string{"https://menu.example.com"}, environment).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/docs", nil))
			if environment == "development" {
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "SwaggerUIBundle") {
					t.Fatalf("GET /docs response = %d %q, want Swagger UI", response.Code, response.Body.String())
				}
			} else if response.Code != http.StatusNotFound {
				t.Fatalf("GET /docs in production status = %d, want %d", response.Code, http.StatusNotFound)
			}
		})
	}
}
