package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/clock"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tokens"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestRefreshRotationReuseLogoutAndInactiveUserOnPostgres(t *testing.T) {
	db := openAuthTestDatabase(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	now := base
	secret := []byte(strings.Repeat("jwt-secret-", 4))
	service := NewService(db, secret, clock.Func(func() time.Time { return now }))
	email := fmt.Sprintf("auth-%d@example.test", time.Now().UnixNano())
	userID := createAuthTestUser(t, ctx, db, "Test Manager", email, "ValidPassword2026!")
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DELETE FROM "User" WHERE "id" = $1`, userID) })
	if _, err := service.Login(ctx, email, "WrongPassword2026!"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login() with wrong password error = %v, want ErrInvalidCredentials", err)
	}
	var families int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "RefreshTokenFamily" WHERE "userId" = $1`, userID).Scan(&families); err != nil {
		t.Fatalf("count families after failed login: %v", err)
	}
	if families != 0 {
		t.Fatalf("failed login created %d refresh families", families)
	}

	first, err := service.Login(ctx, email, "ValidPassword2026!")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	assertPersistedRefreshState(t, ctx, db, first.RefreshToken, base.Add(7*24*time.Hour), base.Add(30*24*time.Hour))
	principal, err := service.Authenticate(ctx, first.AccessToken)
	if err != nil || principal.ID != userID || principal.Role != RoleManager {
		t.Fatalf("Authenticate() = %+v, %v", principal, err)
	}

	now = base.Add(6 * 24 * time.Hour)
	second, err := service.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	assertPersistedRefreshState(t, ctx, db, second.RefreshToken, base.Add(13*24*time.Hour), base.Add(30*24*time.Hour))
	if _, err := service.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("reusing consumed refresh token error = %v, want ErrInvalidRefreshToken", err)
	}
	if _, err := service.Refresh(ctx, second.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh after family reuse error = %v, want ErrInvalidRefreshToken", err)
	}

	thirdLogin, err := service.Login(ctx, email, "ValidPassword2026!")
	if err != nil {
		t.Fatalf("second Login() error = %v", err)
	}
	if err := service.Logout(ctx, thirdLogin.RefreshToken); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if _, err := service.Refresh(ctx, thirdLogin.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh after logout error = %v, want ErrInvalidRefreshToken", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "User" SET "isActive" = false WHERE "id" = $1`, userID); err != nil {
		t.Fatalf("deactivate test user: %v", err)
	}
	if _, err := service.Authenticate(ctx, thirdLogin.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Authenticate() for inactive user error = %v, want ErrUnauthorized", err)
	}
}

func TestProvisionLocalOwnerIsRepeatableAndDoesNotResetCredentialsOnPostgres(t *testing.T) {
	db := openAuthTestDatabase(t)
	ctx := context.Background()
	email := fmt.Sprintf("owner-%d@example.test", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM "User" WHERE lower("email") = $1`, email)
	})
	if err := ProvisionLocalOwner(ctx, db, "Local Owner", email, "OwnerPassword2026!"); err != nil {
		t.Fatalf("first ProvisionLocalOwner() error = %v", err)
	}
	if err := ProvisionLocalOwner(ctx, db, "Changed Name", email, "OtherPassword2026!"); err != nil {
		t.Fatalf("repeat ProvisionLocalOwner() error = %v", err)
	}
	var count int
	var name string
	var passwordHash string
	if err := db.QueryRowContext(ctx, `SELECT count(*), min("name"), min("passwordHash") FROM "User" WHERE lower("email") = $1`, email).Scan(&count, &name, &passwordHash); err != nil {
		t.Fatalf("read provisioned owner: %v", err)
	}
	if count != 1 || name != "Local Owner" {
		t.Fatalf("provisioned rows=%d name=%q, want one original owner", count, name)
	}
	if err := NewPasswordHasher().Verify(passwordHash, "OwnerPassword2026!"); err != nil {
		t.Fatalf("repeat provisioning changed initial password: %v", err)
	}
}

func TestConcurrentRefreshConsumesTokenOnceAndRevokesFamilyOnReplay(t *testing.T) {
	db := openAuthTestDatabase(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	service := NewService(db, []byte(strings.Repeat("jwt-secret-", 4)), clock.Func(func() time.Time { return now }))
	email := fmt.Sprintf("refresh-race-%d@example.test", time.Now().UnixNano())
	userID := createAuthTestUser(t, ctx, db, "Refresh Race", email, "ValidPassword2026!")
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DELETE FROM "User" WHERE "id" = $1`, userID) })
	session, err := service.Login(ctx, email, "ValidPassword2026!")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	start := make(chan struct{})
	type result struct {
		session Session
		err     error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			rotated, err := service.Refresh(ctx, session.RefreshToken)
			results <- result{session: rotated, err: err}
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	succeeded, rejected := 0, 0
	var familyID string
	for result := range results {
		if result.err == nil {
			succeeded++
			if err := db.QueryRowContext(ctx, `SELECT "familyId"::text FROM "RefreshToken" WHERE "tokenHash" = $1`, tokens.Hash(result.session.RefreshToken)).Scan(&familyID); err != nil {
				t.Fatalf("find rotated token family: %v", err)
			}
		} else if errors.Is(result.err, ErrInvalidRefreshToken) {
			rejected++
		} else {
			t.Fatalf("Refresh() error = %v, want success or replay rejection", result.err)
		}
	}
	if succeeded != 1 || rejected != 1 {
		t.Fatalf("concurrent refresh outcomes success=%d rejected=%d, want 1 each", succeeded, rejected)
	}
	var revokedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT "revokedAt" FROM "RefreshTokenFamily" WHERE "id" = $1`, familyID).Scan(&revokedAt); err != nil {
		t.Fatalf("read refresh family revocation: %v", err)
	}
	if !revokedAt.Valid {
		t.Fatal("family was not revoked after concurrent replay")
	}
}

func TestTeamMemberEmailIsNormalizedUniqueAndQueriesOmitPasswordHashOnPostgres(t *testing.T) {
	db := openAuthTestDatabase(t)
	ctx := context.Background()
	service := NewService(db, []byte(strings.Repeat("jwt-secret-", 4)), nil)
	email := fmt.Sprintf("team-%d@example.test", time.Now().UnixNano())
	ownerEmail := fmt.Sprintf("team-owner-%d@example.test", time.Now().UnixNano())
	if err := ProvisionLocalOwner(ctx, db, "Team Owner", ownerEmail, "OwnerPassword2026!"); err != nil {
		t.Fatalf("provision test OWNER: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM "User" WHERE lower("email") IN ($1, $2)`, email, ownerEmail)
	})
	created, err := service.CreateTeamMember(ctx, CreateTeamMemberInput{Name: "Waiter", Email: email, Password: "WaiterPassword2026!", Role: RoleWaiter})
	if err != nil {
		t.Fatalf("CreateTeamMember() error = %v", err)
	}
	if created.Email != email || created.Role != RoleWaiter || created.ID == "" {
		t.Fatalf("created team member = %+v", created)
	}
	if _, err := service.CreateTeamMember(ctx, CreateTeamMemberInput{Name: "Another Waiter", Email: strings.ToUpper(email), Password: "AnotherPassword2026!", Role: RoleWaiter}); !errors.Is(err, ErrEmailInUse) {
		t.Fatalf("duplicate normalized email error = %v, want ErrEmailInUse", err)
	}
	members, err := service.ListTeamMembers(ctx)
	if err != nil {
		t.Fatalf("ListTeamMembers() error = %v", err)
	}
	found := false
	for _, member := range members {
		if member.ID == created.ID {
			found = true
		}
		if member.Role == RoleOwner {
			t.Errorf("ListTeamMembers() exposed OWNER %+v", member)
		}
	}
	if !found {
		t.Fatal("ListTeamMembers() omitted the created team member")
	}
}

func openAuthTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil || !(strings.HasSuffix(parsed.Path, "_test") || strings.EqualFold(strings.TrimPrefix(parsed.Path, "/"), "CardapioTests")) {
		t.Fatal("TEST_DATABASE_URL must target a database named CardapioTests or with a _test suffix")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open auth test PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		t.Fatalf("apply auth test migrations: %v", err)
	}
	return db
}

func createAuthTestUser(t *testing.T, ctx context.Context, db *sql.DB, name, email, password string) string {
	t.Helper()
	passwordHash, err := NewPasswordHasher().Hash(password)
	if err != nil {
		t.Fatalf("hash test user password: %v", err)
	}
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO "User" ("name", "email", "passwordHash", "role") VALUES ($1, $2, $3, 'MANAGER') RETURNING "id"::text`, name, email, passwordHash).Scan(&id); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	return id
}

func assertPersistedRefreshState(t *testing.T, ctx context.Context, db *sql.DB, token string, wantSliding, wantAbsolute time.Time) {
	t.Helper()
	var expiresAt, absoluteExpiresAt time.Time
	err := db.QueryRowContext(ctx, `SELECT rt."expiresAt", f."absoluteExpiresAt" FROM "RefreshToken" rt JOIN "RefreshTokenFamily" f ON f."id" = rt."familyId" WHERE rt."tokenHash" = $1`, tokens.Hash(token)).Scan(&expiresAt, &absoluteExpiresAt)
	if err != nil {
		t.Fatalf("read refresh state: %v", err)
	}
	if !expiresAt.Equal(wantSliding) || !absoluteExpiresAt.Equal(wantAbsolute) {
		t.Fatalf("refresh expiry=%s absolute=%s, want %s and %s", expiresAt, absoluteExpiresAt, wantSliding, wantAbsolute)
	}
}
