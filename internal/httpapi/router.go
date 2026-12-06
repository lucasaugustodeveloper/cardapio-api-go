package httpapi

import (
	"log/slog"
	"net/http"
	"time"
)

func NewRouter() http.Handler {
	return NewRouterWithConfig([]string{"http://localhost:5173"}, "development")
}

func NewRouterWithOrigins(origins []string) http.Handler {
	return NewRouterWithConfig(origins, "development")
}

func NewRouterWithConfig(origins []string, environment string) http.Handler {
	return newRouter(origins, environment, "strict", nil, nil, nil)
}

func NewRouterWithAuth(origins []string, environment, sameSite string, service AuthService) http.Handler {
	return newRouter(origins, environment, sameSite, service, nil, nil)
}

func NewRouterWithCatalog(origins []string, environment, sameSite string, authService AuthService, catalogService CatalogService) http.Handler {
	return newRouter(origins, environment, sameSite, authService, catalogService, nil)
}

func NewRouterWithOrders(origins []string, environment, sameSite string, orderService OrdersService) http.Handler {
	return newRouter(origins, environment, sameSite, nil, nil, orderService)
}

func NewRouterWithCatalogAndOrders(origins []string, environment, sameSite string, authService AuthService, catalogService CatalogService, orderService OrdersService, tableServices ...TablesService) http.Handler {
	return newRouter(origins, environment, sameSite, authService, catalogService, orderService, tableServices...)
}

func NewRouterWithTables(origins []string, environment, sameSite string, authService AuthService, tableService TablesService) http.Handler {
	return newRouter(origins, environment, sameSite, authService, nil, nil, tableService)
}

func newRouter(origins []string, environment, sameSite string, authService AuthService, catalogService CatalogService, orderService OrdersService, tableServices ...TablesService) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"message":"Enjoy the silence...","version":"0.1.0"}`))
	})
	if environment == "development" {
		mux.HandleFunc("GET /docs-json", openAPIDocumentHandler)
		mux.HandleFunc("GET /docs", swaggerUIHandler)
	}
	if authService != nil {
		newAuthHandler(authService, environment, sameSite).register(mux, origins)
	}
	if catalogService != nil {
		(&menuHandler{catalog: catalogService, auth: authService}).register(mux)
	}
	if orderService != nil {
		(&ordersHandler{service: orderService, auth: authService}).register(mux)
	}
	if len(tableServices) > 0 && tableServices[0] != nil {
		(&tablesHandler{service: tableServices[0], auth: authService}).register(mux)
	}
	mux.Handle("/", endpoint(func(w http.ResponseWriter, _ *http.Request) error {
		return &APIError{StatusCode: http.StatusNotFound, Message: "Cannot find route", ErrorName: "Not Found"}
	}))
	handler := corsMiddleware(origins, newRateLimiter(100, time.Minute, nil).middleware(mux))
	return correlationMiddleware(slog.Default(), handler)
}
