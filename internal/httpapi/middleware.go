package httpapi

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
)

// APIError is a safe, caller-visible error response.
type APIError struct {
	StatusCode            int      `json:"statusCode"`
	Message               string   `json:"message"`
	ErrorName             string   `json:"error"`
	Code                  string   `json:"code,omitempty"`
	UnavailableProductIDs []string `json:"unavailableProductIds,omitempty"`
}

func (e *APIError) Error() string {
	return e.Message
}

type endpointFunc func(http.ResponseWriter, *http.Request) error

func endpoint(next endpointFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := next(w, r); err != nil {
			writeAPIError(w, err)
		}
	})
}

func writeAPIError(w http.ResponseWriter, err error) {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		switch {
		case errors.Is(err, money.ErrInvalidPrice):
			apiErr = &APIError{StatusCode: http.StatusBadRequest, Message: "Invalid price", ErrorName: "Bad Request"}
		case errors.Is(err, money.ErrOutOfRange), errors.Is(err, money.ErrUnsafeJSONNumber):
			apiErr = &APIError{StatusCode: http.StatusUnprocessableEntity, Message: "Monetary amount is outside the supported range", ErrorName: "Unprocessable Entity"}
		default:
			apiErr = &APIError{
				StatusCode: http.StatusInternalServerError,
				Message:    "Internal server error",
				ErrorName:  "Internal Server Error",
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(apiErr.StatusCode)
	_ = json.NewEncoder(w).Encode(apiErr)
}

var corsAllowedHeaders = []string{
	"Authorization",
	"Content-Type",
	"X-Order-Tracking-Token",
	"X-Table-Participant-Token",
	"If-Match",
}

func corsMiddleware(origins []string, next http.Handler) http.Handler {
	allowedOrigins := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		allowedOrigins[origin] = struct{}{}
	}
	allowedHeaders := make(map[string]string, len(corsAllowedHeaders))
	for _, header := range corsAllowedHeaders {
		allowedHeaders[strings.ToLower(header)] = header
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		_, originAllowed := allowedOrigins[origin]
		if originAllowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Add("Vary", "Access-Control-Request-Method")
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			if originAllowed {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				requested := strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",")
				permitted := make([]string, 0, len(requested))
				for _, header := range requested {
					if canonical, ok := allowedHeaders[strings.ToLower(strings.TrimSpace(header))]; ok {
						permitted = append(permitted, canonical)
					}
				}
				if len(permitted) > 0 {
					w.Header().Set("Access-Control-Allow-Headers", strings.Join(permitted, ", "))
				}
				w.Header().Set("Access-Control-Max-Age", strconv.Itoa(int(10*time.Minute/time.Second)))
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func originGuard(origins []string, next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		allowed[origin] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := allowed[r.Header.Get("Origin")]; !ok {
			writeAPIError(w, &APIError{
				StatusCode: http.StatusForbidden,
				Message:    "Origin not allowed",
				ErrorName:  "Forbidden",
				Code:       "ORIGIN_NOT_ALLOWED",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

var fallbackCorrelationID atomic.Uint64

func correlationMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Correlation-ID")
		if !validCorrelationID(id) {
			id = newCorrelationID()
		}
		w.Header().Set("X-Correlation-ID", id)
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		logger.Info("http request", "method", r.Method, "status", status, "correlation_id", id)
	})
}

func validCorrelationID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, char := range id {
		if !(char >= 'a' && char <= 'z') && !(char >= 'A' && char <= 'Z') &&
			!(char >= '0' && char <= '9') && char != '-' && char != '_' && char != '.' {
			return false
		}
	}
	return true
}

func newCorrelationID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return fmt.Sprintf("%x", raw[:])
	}
	return fmt.Sprintf("fallback-%d", fallbackCorrelationID.Add(1))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type rateLimitEntry struct {
	windowStart time.Time
	count       int
}

type rateLimiter struct {
	limit   int
	window  time.Duration
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]rateLimitEntry
}

func newRateLimiter(limit int, window time.Duration, now func() time.Time) *rateLimiter {
	if now == nil {
		now = time.Now
	}
	return &rateLimiter{limit: limit, window: window, now: now, entries: make(map[string]rateLimitEntry)}
}

func (l *rateLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := clientIP(r.RemoteAddr)
		now := l.now()
		l.mu.Lock()
		entry := l.entries[key]
		if entry.windowStart.IsZero() || !now.Before(entry.windowStart.Add(l.window)) {
			entry = rateLimitEntry{windowStart: now}
		}
		entry.count++
		l.entries[key] = entry
		if len(l.entries) > 1024 {
			for client, candidate := range l.entries {
				if !now.Before(candidate.windowStart.Add(l.window)) {
					delete(l.entries, client)
				}
			}
		}
		limited := entry.count > l.limit
		l.mu.Unlock()

		if limited {
			writeAPIError(w, &APIError{StatusCode: http.StatusTooManyRequests, Message: "Too many requests", ErrorName: "Too Many Requests"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}
