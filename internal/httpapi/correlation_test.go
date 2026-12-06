package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCorrelationMiddlewareReturnsAndLogsValidatedID(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := correlationMiddleware(logger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("X-Correlation-ID", "req_0123456789")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if got := response.Header().Get("X-Correlation-ID"); got != "req_0123456789" {
		t.Fatalf("X-Correlation-ID = %q, want validated request ID", got)
	}
	if !strings.Contains(logs.String(), `"correlation_id":"req_0123456789"`) {
		t.Fatalf("structured logs omit correlation ID: %s", logs.String())
	}
}

func TestCorrelationMiddlewareReplacesUnsafeIDAndDoesNotLogRequestPath(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := correlationMiddleware(logger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/tables/private-qr-token", nil)
	request.Header.Set("X-Correlation-ID", "bad\nsecret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	got := response.Header().Get("X-Correlation-ID")
	if got == "" || got == "bad\nsecret" || strings.ContainsAny(got, "\r\n") {
		t.Fatalf("unsafe correlation ID was not replaced: %q", got)
	}
	if strings.Contains(logs.String(), "private-qr-token") || strings.Contains(logs.String(), "secret") {
		t.Fatalf("logs expose URL token or invalid ID content: %s", logs.String())
	}
}

func TestOriginGuardRejectsMissingOrUnlistedOrigin(t *testing.T) {
	guard := originGuard([]string{"https://menu.example.com"}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, origin := range []string{"", "https://attacker.example.com"} {
		t.Run(origin, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
			if origin != "" {
				request.Header.Set("Origin", origin)
			}
			response := httptest.NewRecorder()
			guard.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), `"code":"ORIGIN_NOT_ALLOWED"`) {
				t.Fatalf("response = %d %s, want 403 ORIGIN_NOT_ALLOWED", response.Code, response.Body.String())
			}
		})
	}
}
