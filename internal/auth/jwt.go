package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/clock"
)

const accessTokenLifetime = 15 * time.Minute

var ErrInvalidAccessToken = errors.New("invalid access token")

type Role string

const (
	RoleOwner   Role = "OWNER"
	RoleManager Role = "MANAGER"
	RoleWaiter  Role = "WAITER"
	RoleKitchen Role = "KITCHEN"
)

func (r Role) Valid() bool {
	switch r {
	case RoleOwner, RoleManager, RoleWaiter, RoleKitchen:
		return true
	default:
		return false
	}
}

type AccessClaims struct {
	Subject   string
	Role      Role
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type IssuedAccessToken struct {
	Token     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type jwtService struct {
	secret []byte
	clock  clock.Clock
}

func NewJWTService(secret []byte, timeSource clock.Clock) *jwtService {
	if timeSource == nil {
		timeSource = clock.System{}
	}
	return &jwtService{secret: append([]byte(nil), secret...), clock: timeSource}
}

func (s *jwtService) Issue(subject string, role Role) (IssuedAccessToken, error) {
	if s == nil || len(s.secret) < 32 || strings.TrimSpace(subject) == "" || !role.Valid() {
		return IssuedAccessToken{}, ErrInvalidAccessToken
	}
	now := s.clock.Now().UTC().Truncate(time.Second)
	claims := struct {
		Subject string `json:"sub"`
		Role    Role   `json:"role"`
		Issued  int64  `json:"iat"`
		Expires int64  `json:"exp"`
	}{subject, role, now.Unix(), now.Add(accessTokenLifetime).Unix()}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		return IssuedAccessToken{}, fmt.Errorf("encode access token claims: %w", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	unsigned := header + "." + payload
	signature := s.sign(unsigned)
	return IssuedAccessToken{Token: unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), IssuedAt: now, ExpiresAt: now.Add(accessTokenLifetime)}, nil
}

func (s *jwtService) Parse(token string) (AccessClaims, error) {
	if s == nil || len(s.secret) < 32 {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	var header struct {
		Algorithm string `json:"alg"`
		Type      string `json:"typ"`
	}
	if json.Unmarshal(headerJSON, &header) != nil || header.Algorithm != "HS256" || header.Type != "JWT" {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(signature, s.sign(parts[0]+"."+parts[1])) {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	var raw struct {
		Subject string `json:"sub"`
		Role    Role   `json:"role"`
		Issued  int64  `json:"iat"`
		Expires int64  `json:"exp"`
	}
	if json.Unmarshal(payloadJSON, &raw) != nil || raw.Subject == "" || !raw.Role.Valid() || raw.Issued <= 0 || raw.Expires <= raw.Issued {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	now := s.clock.Now()
	issuedAt, expiresAt := time.Unix(raw.Issued, 0), time.Unix(raw.Expires, 0)
	if now.Before(issuedAt) || !now.Before(expiresAt) || expiresAt.Sub(issuedAt) != accessTokenLifetime {
		return AccessClaims{}, ErrInvalidAccessToken
	}
	return AccessClaims{Subject: raw.Subject, Role: raw.Role, IssuedAt: issuedAt, ExpiresAt: expiresAt}, nil
}

func (s *jwtService) sign(message string) []byte {
	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write([]byte(message))
	return mac.Sum(nil)
}
