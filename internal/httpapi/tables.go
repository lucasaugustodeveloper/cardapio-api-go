package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tables"
)

type TablesService interface {
	Create(context.Context, string) (tables.CreatedTable, error)
	Resolve(context.Context, string) (tables.Table, error)
	List(context.Context, tables.Filters) ([]tables.Table, error)
	Deactivate(context.Context, string) error
	RotateQRToken(context.Context, string) (tables.CreatedTable, error)
	Delete(context.Context, string) error
}

type tablesHandler struct {
	service TablesService
	auth    AuthService
}

func (h *tablesHandler) register(mux *http.ServeMux) {
	mux.Handle("GET /tables/resolve/{token}", endpoint(h.resolve))
	mux.Handle("GET /tables", h.managerOnly(endpoint(h.list)))
	mux.Handle("POST /tables", h.managerOnly(endpoint(h.create)))
	mux.Handle("PATCH /tables/{id}/deactivate", h.managerOnly(endpoint(h.deactivate)))
	mux.Handle("PATCH /tables/{id}/qr-token", h.managerOnly(endpoint(h.rotateQRToken)))
	mux.Handle("DELETE /tables/{id}", h.managerOnly(endpoint(h.delete)))
}

func (h *tablesHandler) managerOnly(next http.Handler) http.Handler {
	if h.auth == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeAPIError(w, authError(auth.ErrUnauthorized))
		})
	}
	middleware := &authHandler{service: h.auth}
	return middleware.authenticated(middleware.requireRoles([]auth.Role{auth.RoleOwner, auth.RoleManager}, next))
}

func (h *tablesHandler) resolve(w http.ResponseWriter, r *http.Request) error {
	table, err := h.service.Resolve(r.Context(), r.PathValue("token"))
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, struct {
		Label string `json:"label"`
	}{Label: table.Label})
}

func (h *tablesHandler) list(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	filters := tables.Filters{From: query.Get("from"), To: query.Get("to")}
	if value := query.Get("active"); value != "" {
		active, err := strconv.ParseBool(value)
		if err != nil {
			return badRequest("Invalid active filter")
		}
		filters.Active = &active
	}
	if (filters.From == "") != (filters.To == "") {
		return badRequest("Invalid table date range")
	}
	if filters.From != "" {
		from, err := time.Parse(time.RFC3339, filters.From)
		if err != nil {
			return badRequest("Invalid table date range")
		}
		to, err := time.Parse(time.RFC3339, filters.To)
		if err != nil || !from.Before(to) {
			return badRequest("Invalid table date range")
		}
	}
	result, err := h.service.List(r.Context(), filters)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func (h *tablesHandler) create(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Label string `json:"label"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	created, err := h.service.Create(r.Context(), input.Label)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusCreated, created)
}

func (h *tablesHandler) deactivate(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid table id")
	}
	if err := h.service.Deactivate(r.Context(), id); err != nil {
		return tableError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *tablesHandler) rotateQRToken(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid table id")
	}
	result, err := h.service.RotateQRToken(r.Context(), id)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func (h *tablesHandler) delete(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid table id")
	}
	if err := h.service.Delete(r.Context(), id); err != nil {
		return tableError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func tableError(err error) error {
	switch {
	case errors.Is(err, tables.ErrInvalidInput):
		return badRequest("Invalid table input")
	case errors.Is(err, tables.ErrNotFound):
		return &APIError{StatusCode: http.StatusNotFound, Message: "Table not found", ErrorName: "Not Found"}
	default:
		return err
	}
}
