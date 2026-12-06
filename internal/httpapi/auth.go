package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
)

type AuthService interface {
	Login(context.Context, string, string) (auth.Session, error)
	Refresh(context.Context, string) (auth.Session, error)
	Logout(context.Context, string) error
	Authenticate(context.Context, string) (auth.Principal, error)
	ListTeamMembers(context.Context) ([]auth.TeamMember, error)
	CreateTeamMember(context.Context, auth.CreateTeamMemberInput) (auth.TeamMember, error)
}

type authHandler struct {
	service  AuthService
	secure   bool
	sameSite http.SameSite
}

type principalContextKey struct{}

func newAuthHandler(service AuthService, environment, configuredSameSite string) *authHandler {
	sameSite := http.SameSiteStrictMode
	switch strings.ToLower(configuredSameSite) {
	case "lax":
		sameSite = http.SameSiteLaxMode
	case "none":
		sameSite = http.SameSiteNoneMode
	}
	return &authHandler{service: service, secure: environment == "production", sameSite: sameSite}
}

func (h *authHandler) register(mux *http.ServeMux, origins []string) {
	mux.Handle("POST /auth/login", endpoint(h.login))
	mux.Handle("POST /auth/refresh", originGuard(origins, endpoint(h.refresh)))
	mux.Handle("POST /auth/logout", originGuard(origins, endpoint(h.logout)))
	teamMemberPolicy := []auth.Role{auth.RoleOwner, auth.RoleManager}
	mux.Handle("GET /team-members", h.authenticated(h.requireRoles(teamMemberPolicy, endpoint(h.listTeamMembers))))
	mux.Handle("POST /team-members", h.authenticated(h.requireRoles(teamMemberPolicy, endpoint(h.createTeamMember))))
}

func (h *authHandler) login(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	if !validEmail(input.Email) || auth.ValidatePassword(input.Password) != nil {
		return badRequest("Invalid email or password")
	}
	session, err := h.service.Login(r.Context(), input.Email, input.Password)
	if err != nil {
		return authError(err)
	}
	h.setRefreshCookie(w, session.RefreshToken, session.RefreshExpiresIn)
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(struct {
		AccessToken string    `json:"accessToken"`
		TokenType   string    `json:"tokenType"`
		ExpiresIn   int       `json:"expiresIn"`
		Role        auth.Role `json:"role"`
	}{session.AccessToken, "Bearer", session.ExpiresIn, session.Role})
}

func (h *authHandler) refresh(w http.ResponseWriter, r *http.Request) error {
	cookie, err := r.Cookie("refresh_token")
	if err != nil {
		return authError(auth.ErrInvalidRefreshToken)
	}
	session, err := h.service.Refresh(r.Context(), cookie.Value)
	if err != nil {
		return authError(err)
	}
	h.setRefreshCookie(w, session.RefreshToken, session.RefreshExpiresIn)
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(struct {
		AccessToken string    `json:"accessToken"`
		TokenType   string    `json:"tokenType"`
		ExpiresIn   int       `json:"expiresIn"`
		Role        auth.Role `json:"role"`
	}{session.AccessToken, "Bearer", session.ExpiresIn, session.Role})
}

func (h *authHandler) logout(w http.ResponseWriter, r *http.Request) error {
	if cookie, err := r.Cookie("refresh_token"); err == nil {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil {
			return authError(err)
		}
	}
	h.clearRefreshCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *authHandler) listTeamMembers(w http.ResponseWriter, r *http.Request) error {
	members, err := h.service.ListTeamMembers(r.Context())
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(members)
}

func (h *authHandler) createTeamMember(w http.ResponseWriter, r *http.Request) error {
	var input auth.CreateTeamMemberInput
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	if !validEmail(input.Email) || auth.ValidatePassword(input.Password) != nil {
		return badRequest("Invalid team member")
	}
	member, err := h.service.CreateTeamMember(r.Context(), input)
	if err != nil {
		return authError(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	return json.NewEncoder(w).Encode(member)
}

func (h *authHandler) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
			writeAPIError(w, authError(auth.ErrUnauthorized))
			return
		}
		token := strings.TrimSpace(header[len("Bearer "):])
		if token == "" {
			writeAPIError(w, authError(auth.ErrUnauthorized))
			return
		}
		principal, err := h.service.Authenticate(r.Context(), token)
		if err != nil {
			writeAPIError(w, authError(err))
			return
		}
		ctx := context.WithValue(r.Context(), principalContextKey{}, principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *authHandler) requireRoles(roles []auth.Role, next http.Handler) http.Handler {
	allowed := make(map[auth.Role]struct{}, len(roles))
	for _, role := range roles {
		allowed[role] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
		if !ok {
			writeAPIError(w, authError(auth.ErrUnauthorized))
			return
		}
		if _, ok := allowed[principal.Role]; !ok {
			writeAPIError(w, authError(auth.ErrForbidden))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *authHandler) setRefreshCookie(w http.ResponseWriter, token string, maxAge int) {
	if maxAge < 1 {
		maxAge = int((7 * 24 * time.Hour).Seconds())
	}
	http.SetCookie(w, &http.Cookie{
		Name: "refresh_token", Value: token, Path: "/auth", HttpOnly: true,
		Secure: h.secure, SameSite: h.sameSite, MaxAge: maxAge,
	})
}

func (h *authHandler) clearRefreshCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: "refresh_token", Value: "", Path: "/auth", HttpOnly: true,
		Secure: h.secure, SameSite: h.sameSite, MaxAge: -1, Expires: time.Unix(1, 0),
	})
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON value")
	}
	return nil
}

func validEmail(value string) bool {
	value = strings.TrimSpace(value)
	parsed, err := mail.ParseAddress(value)
	return err == nil && parsed.Address == value && strings.Contains(value, "@")
}

func badRequest(message string) error {
	return &APIError{StatusCode: http.StatusBadRequest, Message: message, ErrorName: "Bad Request"}
}

func authError(err error) error {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrInvalidRefreshToken), errors.Is(err, auth.ErrUnauthorized), errors.Is(err, auth.ErrInvalidAccessToken):
		return &APIError{StatusCode: http.StatusUnauthorized, Message: "Unauthorized", ErrorName: "Unauthorized"}
	case errors.Is(err, auth.ErrForbidden):
		return &APIError{StatusCode: http.StatusForbidden, Message: "Forbidden", ErrorName: "Forbidden"}
	case errors.Is(err, auth.ErrInvalidInput):
		return badRequest("Invalid request")
	case errors.Is(err, auth.ErrEmailInUse):
		return &APIError{StatusCode: http.StatusConflict, Message: "Email already in use", ErrorName: "Conflict", Code: "EMAIL_ALREADY_IN_USE"}
	default:
		return err
	}
}
