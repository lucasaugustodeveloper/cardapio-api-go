package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/clock"
)

func TestAccessTokenUsesHS256AndExpiresAfterFifteenMinutes(t *testing.T) {
	now := time.Date(2026, time.December, 6, 12, 0, 0, 0, time.UTC)
	service := NewJWTService([]byte(strings.Repeat("s", 32)), clock.Func(func() time.Time { return now }))
	issued, err := service.Issue("user-123", RoleManager)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	parts := strings.Split(issued.Token, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT has %d segments, want 3", len(parts))
	}
	if got, want := issued.ExpiresAt.Sub(issued.IssuedAt), 15*time.Minute; got != want {
		t.Fatalf("token lifetime = %s, want %s", got, want)
	}
	claims, err := service.Parse(issued.Token)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if claims.Subject != "user-123" || claims.Role != RoleManager {
		t.Fatalf("claims = %+v, want subject user-123 and role MANAGER", claims)
	}
}

func TestAccessTokenRejectsTamperingAndExpiredClaims(t *testing.T) {
	now := time.Date(2026, time.December, 6, 12, 0, 0, 0, time.UTC)
	currentTime := now
	service := NewJWTService([]byte(strings.Repeat("s", 32)), clock.Func(func() time.Time { return currentTime }))
	issued, err := service.Issue("user-123", RoleWaiter)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if _, err := service.Parse(issued.Token + "x"); err == nil {
		t.Fatal("Parse() accepted a tampered signature")
	}
	currentTime = issued.ExpiresAt
	if _, err := service.Parse(issued.Token); err == nil {
		t.Fatal("Parse() accepted an expired token")
	}
}
