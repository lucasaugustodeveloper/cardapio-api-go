package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/clock"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
)

const (
	refreshWindow       = 7 * 24 * time.Hour
	refreshFamilyWindow = 30 * 24 * time.Hour
)

var (
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
	ErrUnauthorized        = errors.New("unauthorized")
	ErrForbidden           = errors.New("forbidden")
	ErrInvalidInput        = errors.New("invalid input")
	ErrEmailInUse          = errors.New("email already in use")
)

type Principal struct {
	ID    string
	Name  string
	Email string
	Role  Role
}

type TeamMember struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Role      Role      `json:"role"`
	IsActive  bool      `json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
}

type CreateTeamMemberInput struct {
	Name     string
	Email    string
	Password string
	Role     Role
}

type Session struct {
	AccessToken      string
	RefreshToken     string
	Role             Role
	ExpiresIn        int
	RefreshExpiresIn int
}

type Service struct {
	db       *sql.DB
	clock    clock.Clock
	password PasswordHasher
	jwt      *jwtService
}

func NewService(db *sql.DB, secret []byte, timeSource clock.Clock) *Service {
	if timeSource == nil {
		timeSource = clock.System{}
	}
	return &Service{db: db, clock: timeSource, password: NewPasswordHasher(), jwt: NewJWTService(secret, timeSource)}
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email = normalizeEmail(email)
	if s == nil || s.db == nil || ValidatePassword(password) != nil || !validEmail(email) {
		return Session{}, ErrInvalidCredentials
	}
	var user Principal
	var passwordHash string
	var active bool
	err := s.db.QueryRowContext(ctx, `SELECT "id"::text, "name", "email", "role", "passwordHash", "isActive" FROM "User" WHERE lower("email") = $1`, email).
		Scan(&user.ID, &user.Name, &user.Email, &user.Role, &passwordHash, &active)
	if errors.Is(err, sql.ErrNoRows) || !active || !user.Role.Valid() || s.password.Verify(passwordHash, password) != nil {
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, fmt.Errorf("load login user: %w", err)
	}
	return s.createSession(ctx, user)
}

func (s *Service) createSession(ctx context.Context, user Principal) (Session, error) {
	refreshToken, err := tokens.Generate()
	if err != nil {
		return Session{}, fmt.Errorf("generate refresh token: %w", err)
	}
	accessToken, err := s.jwt.Issue(user.ID, user.Role)
	if err != nil {
		return Session{}, err
	}
	now := s.clock.Now().UTC()
	abs := now.Add(refreshFamilyWindow)
	expires := minTime(now.Add(refreshWindow), abs)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, fmt.Errorf("begin refresh family: %w", err)
	}
	defer tx.Rollback()
	var familyID string
	if err := tx.QueryRowContext(ctx, `INSERT INTO "RefreshTokenFamily" ("userId", "createdAt", "absoluteExpiresAt") VALUES ($1, $2, $3) RETURNING "id"::text`, user.ID, now, abs).Scan(&familyID); err != nil {
		return Session{}, fmt.Errorf("create refresh family: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO "RefreshToken" ("familyId", "tokenHash", "createdAt", "expiresAt") VALUES ($1, $2, $3, $4)`, familyID, tokens.Hash(refreshToken), now, expires); err != nil {
		return Session{}, fmt.Errorf("create refresh token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Session{}, fmt.Errorf("commit refresh family: %w", err)
	}
	return Session{AccessToken: accessToken.Token, RefreshToken: refreshToken, Role: user.Role, ExpiresIn: int(accessTokenLifetime.Seconds()), RefreshExpiresIn: int(expires.Sub(now).Seconds())}, nil
}

func (s *Service) Refresh(ctx context.Context, rawToken string) (Session, error) {
	if s == nil || s.db == nil || rawToken == "" {
		return Session{}, ErrInvalidRefreshToken
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, fmt.Errorf("begin refresh rotation: %w", err)
	}
	defer tx.Rollback()
	now := s.clock.Now().UTC()
	var tokenID, familyID, userID string
	var tokenExpires, familyExpires time.Time
	var usedAt, tokenRevokedAt, familyRevokedAt sql.NullTime
	var role Role
	var active bool
	err = tx.QueryRowContext(ctx, `
		SELECT rt."id"::text, rt."familyId"::text, rt."expiresAt", rt."usedAt", rt."revokedAt",
		       f."absoluteExpiresAt", f."revokedAt", u."id"::text, u."role", u."isActive"
		FROM "RefreshToken" rt
		JOIN "RefreshTokenFamily" f ON f."id" = rt."familyId"
		JOIN "User" u ON u."id" = f."userId"
		WHERE rt."tokenHash" = $1
		FOR UPDATE OF rt, f, u`, tokens.Hash(rawToken)).
		Scan(&tokenID, &familyID, &tokenExpires, &usedAt, &tokenRevokedAt, &familyExpires, &familyRevokedAt, &userID, &role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return Session{}, fmt.Errorf("load refresh token: %w", err)
	}
	if usedAt.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE "RefreshTokenFamily" SET "revokedAt" = COALESCE("revokedAt", $2) WHERE "id" = $1`, familyID, now); err != nil {
			return Session{}, fmt.Errorf("revoke reused refresh family: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return Session{}, fmt.Errorf("commit reused refresh revocation: %w", err)
		}
		return Session{}, ErrInvalidRefreshToken
	}
	if tokenRevokedAt.Valid || familyRevokedAt.Valid || !active || !role.Valid() || !now.Before(tokenExpires) || !now.Before(familyExpires) {
		return Session{}, ErrInvalidRefreshToken
	}
	refreshToken, err := tokens.Generate()
	if err != nil {
		return Session{}, fmt.Errorf("generate refresh token: %w", err)
	}
	accessToken, err := s.jwt.Issue(userID, role)
	if err != nil {
		return Session{}, err
	}
	expires := minTime(now.Add(refreshWindow), familyExpires)
	if _, err := tx.ExecContext(ctx, `UPDATE "RefreshToken" SET "usedAt" = $2 WHERE "id" = $1 AND "usedAt" IS NULL`, tokenID, now); err != nil {
		return Session{}, fmt.Errorf("consume refresh token: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO "RefreshToken" ("familyId", "tokenHash", "createdAt", "expiresAt") VALUES ($1, $2, $3, $4)`, familyID, tokens.Hash(refreshToken), now, expires); err != nil {
		return Session{}, fmt.Errorf("create rotated refresh token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Session{}, fmt.Errorf("commit refresh rotation: %w", err)
	}
	return Session{AccessToken: accessToken.Token, RefreshToken: refreshToken, Role: role, ExpiresIn: int(accessTokenLifetime.Seconds()), RefreshExpiresIn: int(expires.Sub(now).Seconds())}, nil
}

func (s *Service) Logout(ctx context.Context, rawToken string) error {
	if s == nil || s.db == nil || rawToken == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE "RefreshTokenFamily" f SET "revokedAt" = COALESCE(f."revokedAt", now()) FROM "RefreshToken" rt WHERE rt."familyId" = f."id" AND rt."tokenHash" = $1`, tokens.Hash(rawToken))
	if err != nil {
		return fmt.Errorf("revoke refresh family: %w", err)
	}
	return nil
}

func (s *Service) Authenticate(ctx context.Context, rawToken string) (Principal, error) {
	claims, err := s.jwt.Parse(rawToken)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	var principal Principal
	var active bool
	err = s.db.QueryRowContext(ctx, `SELECT "id"::text, "name", "email", "role", "isActive" FROM "User" WHERE "id" = $1`, claims.Subject).
		Scan(&principal.ID, &principal.Name, &principal.Email, &principal.Role, &active)
	if errors.Is(err, sql.ErrNoRows) || !active || !principal.Role.Valid() {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, fmt.Errorf("load authenticated user: %w", err)
	}
	return principal, nil
}

func (s *Service) ListTeamMembers(ctx context.Context) ([]TeamMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT "id"::text, "name", "email", "role", "isActive", "createdAt" FROM "User" WHERE "role" <> 'OWNER' ORDER BY "createdAt", "id"`)
	if err != nil {
		return nil, fmt.Errorf("list team members: %w", err)
	}
	defer rows.Close()
	members := make([]TeamMember, 0)
	for rows.Next() {
		var member TeamMember
		if err := rows.Scan(&member.ID, &member.Name, &member.Email, &member.Role, &member.IsActive, &member.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan team member: %w", err)
		}
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read team members: %w", err)
	}
	return members, nil
}

func (s *Service) CreateTeamMember(ctx context.Context, input CreateTeamMemberInput) (TeamMember, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Email = normalizeEmail(input.Email)
	if len([]rune(input.Name)) == 0 || len([]rune(input.Name)) > 120 || !validEmail(input.Email) || !input.Role.Valid() || input.Role == RoleOwner || ValidatePassword(input.Password) != nil {
		return TeamMember{}, ErrInvalidInput
	}
	passwordHash, err := s.password.Hash(input.Password)
	if err != nil {
		return TeamMember{}, fmt.Errorf("hash team member password: %w", err)
	}
	var member TeamMember
	err = s.db.QueryRowContext(ctx, `INSERT INTO "User" ("name", "email", "passwordHash", "role") VALUES ($1, $2, $3, $4) RETURNING "id"::text, "name", "email", "role", "isActive", "createdAt"`, input.Name, input.Email, passwordHash, input.Role).
		Scan(&member.ID, &member.Name, &member.Email, &member.Role, &member.IsActive, &member.CreatedAt)
	if err != nil {
		var state interface{ SQLState() string }
		if errors.As(err, &state) && state.SQLState() == "23505" {
			return TeamMember{}, ErrEmailInUse
		}
		return TeamMember{}, fmt.Errorf("create team member: %w", err)
	}
	return member, nil
}

// ProvisionLocalOwner idempotently creates the initial OWNER for an explicit
// local provisioning command. It never changes an existing account.
func ProvisionLocalOwner(ctx context.Context, db *sql.DB, name, email, password string) error {
	name = strings.TrimSpace(name)
	email = normalizeEmail(email)
	if len([]rune(name)) == 0 || len([]rune(name)) > 120 || !validEmail(email) || ValidatePassword(password) != nil {
		return ErrInvalidInput
	}
	if db == nil {
		return fmt.Errorf("database is required")
	}
	passwordHash, err := NewPasswordHasher().Hash(password)
	if err != nil {
		return fmt.Errorf("hash owner password: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin owner provisioning: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO "User" ("name", "email", "passwordHash", "role") VALUES ($1, $2, $3, 'OWNER') ON CONFLICT DO NOTHING`, name, email, passwordHash); err != nil {
		return fmt.Errorf("insert provisioned owner: %w", err)
	}
	var role Role
	err = tx.QueryRowContext(ctx, `SELECT "role" FROM "User" WHERE lower("email") = $1`, email).Scan(&role)
	if err != nil {
		return fmt.Errorf("verify provisioned owner: %w", err)
	}
	if role != RoleOwner {
		return ErrEmailInUse
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit owner provisioning: %w", err)
	}
	return nil
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && strings.Contains(email, "@")
}

func minTime(first, second time.Time) time.Time {
	if first.Before(second) {
		return first
	}
	return second
}
