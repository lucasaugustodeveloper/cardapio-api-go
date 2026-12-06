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
	return newRouter(origins, environment, "strict", nil)
}

func NewRouterWithAuth(origins []string, environment, sameSite string, service AuthService) http.Handler {
	return newRouter(origins, environment, sameSite, service)
}

func newRouter(origins []string, environment, sameSite string, authService AuthService) http.Handler {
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
	mux.Handle("/", endpoint(func(w http.ResponseWriter, _ *http.Request) error {
		return &APIError{StatusCode: http.StatusNotFound, Message: "Cannot find route", ErrorName: "Not Found"}
	}))
	handler := corsMiddleware(origins, newRateLimiter(100, time.Minute, nil).middleware(mux))
	return correlationMiddleware(slog.Default(), handler)
}
