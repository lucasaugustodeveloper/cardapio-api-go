package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
)

type OrdersService interface {
	Create(context.Context, orders.CreateInput) (orders.CreatedOrder, error)
	Track(context.Context, string, string) (orders.Order, error)
	CancelByParticipant(context.Context, string, string) (orders.Order, error)
	Transition(context.Context, string, orders.Status, auth.Principal) (orders.Order, error)
	List(context.Context, auth.Role) ([]orders.Order, error)
	Get(context.Context, string, auth.Role) (orders.Order, error)
	Summary(context.Context, string, string) (orders.Summary, error)
	ApprovalsSummary(context.Context, string, string) (orders.ApprovalsSummary, error)
}

type ordersHandler struct {
	service OrdersService
	auth    AuthService
}

func (h *ordersHandler) register(mux *http.ServeMux) {
	mux.Handle("POST /orders", endpoint(h.create))
	mux.Handle("GET /orders/{id}/tracking", endpoint(h.track))
	mux.Handle("POST /orders/{id}/participant-cancellation", endpoint(h.cancelByParticipant))
	if h.auth != nil {
		authMiddleware := &authHandler{service: h.auth}
		authenticated := authMiddleware.authenticated
		mux.Handle("GET /orders", authenticated(endpoint(h.list)))
		mux.Handle("GET /orders/{id}", authenticated(endpoint(h.get)))
		mux.Handle("PATCH /orders/{id}/status", authenticated(endpoint(h.transition)))
		managerOnly := authMiddleware.authenticated(authMiddleware.requireRoles([]auth.Role{auth.RoleOwner, auth.RoleManager}, endpoint(h.summary)))
		mux.Handle("GET /orders/summary", managerOnly)
		approvalsOnly := authMiddleware.authenticated(authMiddleware.requireRoles([]auth.Role{auth.RoleOwner, auth.RoleManager}, endpoint(h.approvalsSummary)))
		mux.Handle("GET /orders/approvals/summary", approvalsOnly)
	}
}

func (h *ordersHandler) list(w http.ResponseWriter, r *http.Request) error {
	principal, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
	if !ok {
		return authError(auth.ErrUnauthorized)
	}
	result, err := h.service.List(r.Context(), principal.Role)
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func (h *ordersHandler) get(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid order id")
	}
	principal, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
	if !ok {
		return authError(auth.ErrUnauthorized)
	}
	result, err := h.service.Get(r.Context(), id, principal.Role)
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func (h *ordersHandler) create(w http.ResponseWriter, r *http.Request) error {
	var input orders.CreateInput
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	if err := orders.ValidateCreateInput(input); err != nil {
		return ordersError(err)
	}
	created, err := h.service.Create(r.Context(), input)
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusCreated, created)
}

func (h *ordersHandler) track(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid order id")
	}
	order, err := h.service.Track(r.Context(), id, r.Header.Get("X-Order-Tracking-Token"))
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, order)
}

func (h *ordersHandler) cancelByParticipant(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid order id")
	}
	order, err := h.service.CancelByParticipant(r.Context(), id, r.Header.Get("X-Table-Participant-Token"))
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, order)
}

func (h *ordersHandler) transition(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Status orders.Status `json:"status"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	if !validOrderStatus(input.Status) {
		return badRequest("Invalid order status")
	}
	if !uuidPattern.MatchString(r.PathValue("id")) {
		return badRequest("Invalid order id")
	}
	principal, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
	if !ok {
		return authError(auth.ErrUnauthorized)
	}
	updated, err := h.service.Transition(r.Context(), r.PathValue("id"), input.Status, principal)
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, updated)
}

func (h *ordersHandler) summary(w http.ResponseWriter, r *http.Request) error {
	result, err := h.service.Summary(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func (h *ordersHandler) approvalsSummary(w http.ResponseWriter, r *http.Request) error {
	result, err := h.service.ApprovalsSummary(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		return ordersError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func validOrderStatus(status orders.Status) bool {
	switch status {
	case orders.StatusSentToKitchen, orders.StatusPreparing, orders.StatusReady, orders.StatusDelivered, orders.StatusCancelled:
		return true
	default:
		return false
	}
}

func ordersError(err error) error {
	var unavailable orders.UnavailableProductsError
	switch {
	case errors.Is(err, orders.ErrInvalidInput):
		return badRequest("Invalid order")
	case errors.Is(err, orders.ErrInvalidPeriod):
		return badRequest("Invalid summary period")
	case errors.As(err, &unavailable):
		return &APIError{StatusCode: http.StatusConflict, Message: "One or more products are unavailable", ErrorName: "Conflict", Code: "PRODUCTS_UNAVAILABLE", UnavailableProductIDs: unavailable.ProductIDs}
	case errors.Is(err, orders.ErrTotalOutOfRange):
		return &APIError{StatusCode: http.StatusUnprocessableEntity, Message: "Order total is outside the supported range", ErrorName: "Unprocessable Entity"}
	case errors.Is(err, orders.ErrInvalidTrackingToken):
		return &APIError{StatusCode: http.StatusUnauthorized, Message: "Invalid order tracking token", ErrorName: "Unauthorized"}
	case errors.Is(err, orders.ErrInvalidParticipantToken):
		return &APIError{StatusCode: http.StatusUnauthorized, Message: "Invalid participant token", ErrorName: "Unauthorized"}
	case errors.Is(err, orders.ErrForbidden):
		return &APIError{StatusCode: http.StatusForbidden, Message: "Forbidden", ErrorName: "Forbidden"}
	case errors.Is(err, orders.ErrNotFound):
		return &APIError{StatusCode: http.StatusNotFound, Message: "Order not found", ErrorName: "Not Found"}
	case errors.Is(err, orders.ErrInvalidTransition):
		return &APIError{StatusCode: http.StatusConflict, Message: "Order status transition conflicts with current state", ErrorName: "Conflict"}
	default:
		return err
	}
}
