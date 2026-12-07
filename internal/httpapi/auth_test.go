package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
)

type stubAuthService struct {
	loginErr     error
	refreshErr   error
	logoutErr    error
	principal    auth.Principal
	team         []auth.TeamMember
	created      auth.TeamMember
	createErr    error
	loginCalls   int
	refreshes    int
	logouts      int
	creates      int
	refreshToken string
	logoutToken  string
}

func (s *stubAuthService) Login(_ context.Context, email, password string) (auth.Session, error) {
	s.loginCalls++
	if email != "manager@example.com" || password != "CorrectHorseBatteryStaple!" {
		return auth.Session{}, auth.ErrInvalidCredentials
	}
	return auth.Session{AccessToken: "access-token", RefreshToken: "refresh-token", Role: auth.RoleManager, ExpiresIn: 900, RefreshExpiresIn: 604800}, s.loginErr
}
func (s *stubAuthService) Refresh(_ context.Context, token string) (auth.Session, error) {
	s.refreshes++
	s.refreshToken = token
	if token != "refresh-token" {
		return auth.Session{}, auth.ErrInvalidRefreshToken
	}
	return auth.Session{AccessToken: "next-access-token", RefreshToken: "next-refresh-token", Role: auth.RoleManager, ExpiresIn: 900, RefreshExpiresIn: 604800}, s.refreshErr
}
func (s *stubAuthService) Logout(_ context.Context, token string) error {
	s.logouts++
	s.logoutToken = token
	if token != "refresh-token" && token != "next-refresh-token" {
		return auth.ErrInvalidRefreshToken
	}
	return s.logoutErr
}

func TestRefreshAndLogoutReuseRotatedCookieThroughHTTPJar(t *testing.T) {
	service := &stubAuthService{}
	server := httptest.NewServer(NewRouterWithAuth([]string{"http://localhost:5173"}, "development", "lax", service))
	defer server.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	client := &http.Client{Jar: jar}
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	serverURL.Path = "/auth/refresh"

	loginRequest, err := http.NewRequest(http.MethodPost, server.URL+"/auth/login", strings.NewReader(`{"email":"manager@example.com","password":"CorrectHorseBatteryStaple!"}`))
	if err != nil {
		t.Fatalf("create login request: %v", err)
	}
	loginRequest.Header.Set("Content-Type", "application/json")
	loginResponse, err := client.Do(loginRequest)
	if err != nil {
		t.Fatalf("send login request: %v", err)
	}
	loginResponse.Body.Close()
	if loginResponse.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, want %d", loginResponse.StatusCode, http.StatusOK)
	}
	cookies := jar.Cookies(serverURL)
	if len(cookies) != 1 || cookies[0].Name != "refresh_token" || cookies[0].Value != "refresh-token" {
		t.Fatalf("cookie jar after login = %#v, want initial refresh cookie", cookies)
	}

	refreshRequest, err := http.NewRequest(http.MethodPost, server.URL+"/auth/refresh", nil)
	if err != nil {
		t.Fatalf("create refresh request: %v", err)
	}
	refreshRequest.Header.Set("Origin", "http://localhost:5173")
	refreshResponse, err := client.Do(refreshRequest)
	if err != nil {
		t.Fatalf("send refresh request: %v", err)
	}
	refreshResponse.Body.Close()
	if refreshResponse.StatusCode != http.StatusOK || service.refreshToken != "refresh-token" {
		t.Fatalf("refresh status=%d token=%q, want 200 using the login cookie", refreshResponse.StatusCode, service.refreshToken)
	}
	cookies = jar.Cookies(serverURL)
	if len(cookies) != 1 || cookies[0].Value != "next-refresh-token" {
		t.Fatalf("cookie jar after refresh = %#v, want rotated refresh cookie", cookies)
	}

	logoutRequest, err := http.NewRequest(http.MethodPost, server.URL+"/auth/logout", nil)
	if err != nil {
		t.Fatalf("create logout request: %v", err)
	}
	logoutRequest.Header.Set("Origin", "http://localhost:5173")
	logoutResponse, err := client.Do(logoutRequest)
	if err != nil {
		t.Fatalf("send logout request: %v", err)
	}
	logoutResponse.Body.Close()
	if logoutResponse.StatusCode != http.StatusNoContent || service.logoutToken != "next-refresh-token" {
		t.Fatalf("logout status=%d token=%q, want 204 using the rotated cookie", logoutResponse.StatusCode, service.logoutToken)
	}
	if cookies = jar.Cookies(serverURL); len(cookies) != 0 {
		t.Fatalf("cookie jar after logout = %#v, want cleared cookie", cookies)
	}
}
func (s *stubAuthService) Authenticate(_ context.Context, _ string) (auth.Principal, error) {
	if s.principal.ID == "" {
		return auth.Principal{}, auth.ErrInvalidAccessToken
	}
	return s.principal, nil
}
func (s *stubAuthService) ListTeamMembers(context.Context) ([]auth.TeamMember, error) {
	return s.team, nil
}
func (s *stubAuthService) CreateTeamMember(_ context.Context, input auth.CreateTeamMemberInput) (auth.TeamMember, error) {
	s.creates++
	if input.Role == auth.RoleOwner {
		return auth.TeamMember{}, auth.ErrInvalidInput
	}
	return s.created, s.createErr
}

func TestAuthLoginReturnsAccessTokenAndSetsHttpOnlyRefreshCookie(t *testing.T) {
	service := &stubAuthService{}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":"manager@example.com","password":"CorrectHorseBatteryStaple!"}`))
	NewRouterWithAuth([]string{"http://localhost:5173"}, "production", "lax", service).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("POST /auth/login status = %d, body=%s", response.Code, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if body["accessToken"] != "access-token" || body["tokenType"] != "Bearer" || body["expiresIn"] != float64(900) || body["role"] != "MANAGER" {
		t.Fatalf("login response = %#v", body)
	}
	if _, exists := body["refreshToken"]; exists {
		t.Fatalf("refresh token leaked into response body: %#v", body)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "refresh_token" || cookies[0].Value != "refresh-token" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Path != "/auth" || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("refresh cookie = %#v", cookies)
	}
}

func TestRefreshAndLogoutRequireAllowedOriginAndRotateCookie(t *testing.T) {
	for _, path := range []string{"/auth/refresh", "/auth/logout"} {
		for _, origin := range []string{"", "https://evil.example.com"} {
			t.Run(path+"/"+origin, func(t *testing.T) {
				service := &stubAuthService{}
				request := httptest.NewRequest(http.MethodPost, path, nil)
				request.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-token"})
				if origin != "" {
					request.Header.Set("Origin", origin)
				}
				response := httptest.NewRecorder()
				NewRouterWithAuth([]string{"http://localhost:5173"}, "development", "strict", service).ServeHTTP(response, request)
				if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), `"code":"ORIGIN_NOT_ALLOWED"`) {
					t.Fatalf("status=%d body=%s, want ORIGIN_NOT_ALLOWED", response.Code, response.Body.String())
				}
				if service.refreshes != 0 || service.logouts != 0 {
					t.Fatal("auth operation ran before Origin validation")
				}
			})
		}
	}
	service := &stubAuthService{}
	request := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	request.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-token"})
	response := httptest.NewRecorder()
	NewRouterWithAuth([]string{"http://localhost:5173"}, "development", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.refreshes != 1 {
		t.Fatalf("refresh status=%d calls=%d body=%s", response.Code, service.refreshes, response.Body.String())
	}
	if got := response.Result().Cookies(); len(got) != 1 || got[0].Value != "next-refresh-token" {
		t.Fatalf("rotated cookies = %#v", got)
	}
}

func TestTeamRoutesEnforceRolesAndNeverExposePasswordHash(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter, auth.RoleKitchen} {
		t.Run(string(role), func(t *testing.T) {
			service := &stubAuthService{
				principal: auth.Principal{ID: "user-1", Role: role},
				team:      []auth.TeamMember{{ID: "user-2", Name: "Waiter", Email: "waiter@example.com", Role: auth.RoleWaiter}},
			}
			request := httptest.NewRequest(http.MethodGet, "/team-members", nil)
			request.Header.Set("Authorization", "Bearer valid")
			response := httptest.NewRecorder()
			NewRouterWithAuth([]string{"http://localhost:5173"}, "development", "strict", service).ServeHTTP(response, request)
			if role == auth.RoleOwner || role == auth.RoleManager {
				if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "passwordHash") || strings.Contains(response.Body.String(), "hash") {
					t.Fatalf("allowed team response status=%d body=%s", response.Code, response.Body.String())
				}
			} else if response.Code != http.StatusForbidden {
				t.Fatalf("role %s status=%d, want 403 body=%s", role, response.Code, response.Body.String())
			}
		})
	}
}

func TestTeamCreationIsLimitedToManagersAndNeverAcceptsOwnerRole(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter, auth.RoleKitchen} {
		t.Run(string(role), func(t *testing.T) {
			service := &stubAuthService{
				principal: auth.Principal{ID: "user-1", Role: role},
				created:   auth.TeamMember{ID: "user-2", Name: "Waiter", Email: "waiter@example.com", Role: auth.RoleWaiter},
			}
			request := httptest.NewRequest(http.MethodPost, "/team-members", strings.NewReader(`{"name":"Waiter","email":"waiter@example.com","password":"CorrectHorseBatteryStaple!","role":"WAITER"}`))
			request.Header.Set("Authorization", "Bearer valid")
			response := httptest.NewRecorder()
			NewRouterWithAuth(nil, "development", "strict", service).ServeHTTP(response, request)
			if role == auth.RoleOwner || role == auth.RoleManager {
				if response.Code != http.StatusCreated || service.creates != 1 || strings.Contains(response.Body.String(), "passwordHash") {
					t.Fatalf("allowed create status=%d calls=%d body=%s", response.Code, service.creates, response.Body.String())
				}
			} else if response.Code != http.StatusForbidden || service.creates != 0 {
				t.Fatalf("role %s status=%d calls=%d body=%s", role, response.Code, service.creates, response.Body.String())
			}
		})
	}
	service := &stubAuthService{principal: auth.Principal{ID: "owner", Role: auth.RoleOwner}}
	request := httptest.NewRequest(http.MethodPost, "/team-members", strings.NewReader(`{"name":"Owner","email":"other@example.com","password":"CorrectHorseBatteryStaple!","role":"OWNER"}`))
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()
	NewRouterWithAuth(nil, "development", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || service.creates != 1 {
		t.Fatalf("OWNER creation status=%d calls=%d body=%s", response.Code, service.creates, response.Body.String())
	}
}

func TestLogoutWithAllowedOriginReturns204AndClearsCookie(t *testing.T) {
	service := &stubAuthService{}
	request := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	request.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-token"})
	response := httptest.NewRecorder()
	NewRouterWithAuth([]string{"http://localhost:5173"}, "development", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || service.logouts != 1 {
		t.Fatalf("logout status=%d calls=%d body=%s", response.Code, service.logouts, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "refresh_token" || cookies[0].MaxAge >= 0 || cookies[0].Value != "" {
		t.Fatalf("logout cookie = %#v, want an expired refresh cookie", cookies)
	}
}

func TestTeamCreationMapsDuplicateEmailToConflictCode(t *testing.T) {
	service := &stubAuthService{principal: auth.Principal{ID: "manager", Role: auth.RoleManager}, createErr: auth.ErrEmailInUse}
	request := httptest.NewRequest(http.MethodPost, "/team-members", strings.NewReader(`{"name":"Waiter","email":"waiter@example.com","password":"CorrectHorseBatteryStaple!","role":"WAITER"}`))
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()
	NewRouterWithAuth(nil, "development", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"code":"EMAIL_ALREADY_IN_USE"`) {
		t.Fatalf("duplicate email status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestLoginMapsInvalidCredentialsAndValidationErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want int
	}{
		{name: "malformed", body: `{`, want: http.StatusBadRequest},
		{name: "short password", body: `{"email":"manager@example.com","password":"short"}`, want: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(test.body))
			NewRouterWithAuth(nil, "development", "strict", &stubAuthService{}).ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), test.want)
			}
		})
	}
	service := &stubAuthService{loginErr: auth.ErrInvalidCredentials}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":"manager@example.com","password":"CorrectHorseBatteryStaple!"}`))
	NewRouterWithAuth(nil, "development", "strict", service).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), "password") {
		t.Fatalf("invalid credential response status=%d body=%s", response.Code, response.Body.String())
	}
}
