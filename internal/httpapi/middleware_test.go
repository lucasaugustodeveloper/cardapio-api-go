package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
)

func TestEndpointWritesDocumentedErrorEnvelope(t *testing.T) {
	handler := endpoint(func(http.ResponseWriter, *http.Request) error {
		return &APIError{StatusCode: http.StatusConflict, Message: "Order already changed", ErrorName: "Conflict", Code: "ORDER_CONFLICT"}
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/orders", nil))

	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusConflict)
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body["statusCode"] != float64(http.StatusConflict) || body["message"] != "Order already changed" || body["error"] != "Conflict" || body["code"] != "ORDER_CONFLICT" {
		t.Fatalf("error body = %#v, want documented conflict envelope", body)
	}
}

func TestEndpointMapsDocumentedHTTPErrorStatuses(t *testing.T) {
	for _, status := range []int{
		http.StatusBadRequest,
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusConflict,
		http.StatusUnprocessableEntity,
	} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			handler := endpoint(func(http.ResponseWriter, *http.Request) error {
				return &APIError{StatusCode: status, Message: "safe message", ErrorName: "Safe Error"}
			})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
			if response.Code != status {
				t.Fatalf("status = %d, want %d", response.Code, status)
			}
			if !strings.Contains(response.Body.String(), `"statusCode":`) || !strings.Contains(response.Body.String(), `"message":"safe message"`) || !strings.Contains(response.Body.String(), `"error":"Safe Error"`) {
				t.Fatalf("body = %q, want standard error envelope", response.Body.String())
			}
		})
	}
}

func TestEndpointMapsMoneyErrorsToValidationAndRangeResponses(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want int
	}{
		{"invalid price", money.ErrInvalidPrice, http.StatusBadRequest},
		{"order overflow", money.ErrOutOfRange, http.StatusUnprocessableEntity},
		{"unsafe account total", money.ErrUnsafeJSONNumber, http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := endpoint(func(http.ResponseWriter, *http.Request) error { return test.err })
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/products", nil))
			if response.Code != test.want {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.want, response.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v", err)
			}
			if body["statusCode"] != float64(test.want) || body["message"] == "" || body["error"] == "" {
				t.Fatalf("response envelope = %#v; want documented status/message/error", body)
			}
		})
	}
}

func TestCORSMiddlewareAllowsOnlyConfiguredOriginAndHeaders(t *testing.T) {
	handler := corsMiddleware([]string{"https://menu.example.com"}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	t.Run("allowed preflight", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodOptions, "/auth/refresh", nil)
		request.Header.Set("Origin", "https://menu.example.com")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		request.Header.Set("Access-Control-Request-Headers", "authorization, content-type, x-order-tracking-token, x-table-participant-token, if-match")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		if response.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
		}
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "https://menu.example.com" {
			t.Errorf("Access-Control-Allow-Origin = %q", got)
		}
		if got := response.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
			t.Errorf("Access-Control-Allow-Credentials = %q, want true", got)
		}
		if got := strings.ToLower(response.Header().Get("Access-Control-Allow-Headers")); !strings.Contains(got, "authorization") || !strings.Contains(got, "x-order-tracking-token") || !strings.Contains(got, "x-table-participant-token") || !strings.Contains(got, "if-match") {
			t.Errorf("Access-Control-Allow-Headers = %q, want permitted headers", got)
		}
	})

	t.Run("unlisted origin and header", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodOptions, "/auth/refresh", nil)
		request.Header.Set("Origin", "https://evil.example.com")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		request.Header.Set("Access-Control-Request-Headers", "x-private-header")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("unlisted origin received Access-Control-Allow-Origin %q", got)
		}
		if got := response.Header().Get("Access-Control-Allow-Headers"); got != "" {
			t.Errorf("unlisted header was granted in %q", got)
		}
	})

	t.Run("allowed origin does not grant unlisted header", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodOptions, "/auth/refresh", nil)
		request.Header.Set("Origin", "https://menu.example.com")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		request.Header.Set("Access-Control-Request-Headers", "x-private-header")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if got := response.Header().Get("Access-Control-Allow-Headers"); got != "" {
			t.Errorf("unlisted header was granted in %q", got)
		}
	})
}

func TestRateLimitIsSharedAcrossRoutesAndReturns429Envelope(t *testing.T) {
	limiter := newRateLimiter(100, time.Minute, func() time.Time { return time.Unix(100, 0) })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /other", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := limiter.middleware(mux)

	for i := 0; i < 100; i++ {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		if i == 99 {
			request = httptest.NewRequest(http.MethodGet, "/other", nil)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Fatalf("request %d status = %d, want %d", i+1, response.Code, http.StatusNoContent)
		}
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/other", nil))
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("101st request status = %d, want %d", response.Code, http.StatusTooManyRequests)
	}
	if !strings.Contains(response.Body.String(), `"statusCode":429`) || !strings.Contains(response.Body.String(), `"error":"Too Many Requests"`) {
		t.Fatalf("429 body = %q, want documented error envelope", response.Body.String())
	}
}

func TestErrorEncoderDoesNotExposeInternalErrorText(t *testing.T) {
	handler := endpoint(func(http.ResponseWriter, *http.Request) error {
		return fmt.Errorf("database password is top-secret")
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

	if strings.Contains(response.Body.String(), "top-secret") {
		t.Fatalf("response exposes internal error: %q", response.Body.String())
	}
}
