package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	orderdomain "github.com/lucasaugustodeveloper/cardapio-api-go/internal/orders"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/tables"
)

type TablesService interface {
	Create(context.Context, string) (tables.CreatedTable, error)
	Resolve(context.Context, string) (tables.Table, error)
	List(context.Context, tables.Filters) ([]tables.Table, error)
	Deactivate(context.Context, string) error
	RotateQRToken(context.Context, string) (tables.CreatedTable, error)
	Delete(context.Context, string) error
	Join(context.Context, string, string) (tables.ParticipantEntry, error)
	ReadSession(context.Context, string, string) (tables.SessionView, error)
	AddItem(context.Context, string, string, int, tables.AddBasketItemInput) (tables.BasketMutation, error)
	SetParticipantObservation(context.Context, string, string, int, string) (int, error)
	RemoveItem(context.Context, string, string, int, string) (int, error)
	Leave(context.Context, string, string, int) (int, error)
	SendOrder(context.Context, string, string, int) (tables.SentOrder, error)
	TableOrders(context.Context, string) ([]orderdomain.Order, error)
	TransitionAccountOrders(context.Context, string, orderdomain.Status, auth.Principal) (int, error)
	Account(context.Context, string, string) (tables.AccountView, error)
	RequestAccountClose(context.Context, string, string) error
	AccountCloseRequests(context.Context) ([]tables.AccountCloseRequest, error)
	TableAccount(context.Context, string) (tables.AccountView, error)
	CloseTableAccount(context.Context, string, auth.Principal) error
}

type tablesHandler struct {
	service TablesService
	auth    AuthService
}

func (h *tablesHandler) register(mux *http.ServeMux) {
	mux.Handle("GET /tables/{first}/{second}", endpoint(h.readTableRoute))
	mux.Handle("GET /tables", h.managerOnly(endpoint(h.list)))
	mux.Handle("POST /tables", h.managerOnly(endpoint(h.create)))
	mux.Handle("PATCH /tables/{id}/deactivate", h.managerOnly(endpoint(h.deactivate)))
	mux.Handle("PATCH /tables/{id}/qr-token", h.managerOnly(endpoint(h.rotateQRToken)))
	mux.Handle("DELETE /tables/{id}", h.managerOnly(endpoint(h.delete)))
	mux.Handle("POST /table-order-sessions", endpoint(h.join))
	mux.Handle("GET /table-order-sessions/{sessionId}", endpoint(h.readSession))
	mux.Handle("POST /table-order-sessions/{sessionId}/items", endpoint(h.addItem))
	mux.Handle("PUT /table-order-sessions/{sessionId}/participants/me/observation", endpoint(h.setObservation))
	mux.Handle("DELETE /table-order-sessions/{sessionId}/items/{itemId}", endpoint(h.removeItem))
	mux.Handle("POST /table-order-sessions/{sessionId}/leave", endpoint(h.leave))
	mux.Handle("POST /table-order-sessions/{sessionId}/orders", endpoint(h.sendOrder))
	mux.Handle("POST /table-order-sessions/{sessionId}/confirm", endpoint(h.confirmOrder))
	mux.Handle("GET /table-order-sessions/{sessionId}/account", endpoint(h.publicAccount))
	mux.Handle("POST /table-order-sessions/{sessionId}/close-request", endpoint(h.requestAccountClose))
	operational := []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter}
	mux.Handle("POST /tables/{tableId}/orders/send-to-kitchen", h.operationalOnly(operational, endpoint(h.sendTableOrdersToKitchen)))
	mux.Handle("POST /tables/{tableId}/orders/cancel", h.operationalOnly(operational, endpoint(h.cancelTableOrders)))
	waiterOnly := []auth.Role{auth.RoleWaiter}
	mux.Handle("GET /tables/account-close-requests", h.operationalOnly(waiterOnly, endpoint(h.accountCloseRequests)))
	mux.Handle("GET /tables/{tableId}/account", h.operationalOnly(waiterOnly, endpoint(h.tableAccount)))
	mux.Handle("POST /tables/{tableId}/account/close", h.operationalOnly(waiterOnly, endpoint(h.closeTableAccount)))
}

func (h *tablesHandler) readTableRoute(w http.ResponseWriter, r *http.Request) error {
	first, second := r.PathValue("first"), r.PathValue("second")
	if first == "resolve" {
		r.SetPathValue("token", second)
		return h.resolve(w, r)
	}
	if second == "orders" {
		r.SetPathValue("tableId", first)
		h.operationalOnly([]auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleWaiter}, endpoint(h.tableOrders)).ServeHTTP(w, r)
		return nil
	}
	return &APIError{StatusCode: http.StatusNotFound, Message: "Cannot find route", ErrorName: "Not Found"}
}

func (h *tablesHandler) operationalOnly(roles []auth.Role, next http.Handler) http.Handler {
	if h.auth == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeAPIError(w, authError(auth.ErrUnauthorized))
		})
	}
	middleware := &authHandler{service: h.auth}
	return middleware.authenticated(middleware.requireRoles(roles, next))
}

func (h *tablesHandler) tableOrders(w http.ResponseWriter, r *http.Request) error {
	tableID := r.PathValue("tableId")
	if !uuidPattern.MatchString(tableID) {
		return badRequest("Invalid table id")
	}
	result, err := h.service.TableOrders(r.Context(), tableID)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, result)
}

func (h *tablesHandler) publicAccount(w http.ResponseWriter, r *http.Request) error {
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	account, err := h.service.Account(r.Context(), sessionID, participantToken)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, account)
}

func (h *tablesHandler) requestAccountClose(w http.ResponseWriter, r *http.Request) error {
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	if err := h.service.RequestAccountClose(r.Context(), sessionID, participantToken); err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "CLOSE_REQUESTED"})
}

func (h *tablesHandler) accountCloseRequests(w http.ResponseWriter, r *http.Request) error {
	requests, err := h.service.AccountCloseRequests(r.Context())
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, requests)
}

func (h *tablesHandler) tableAccount(w http.ResponseWriter, r *http.Request) error {
	tableID := r.PathValue("tableId")
	if !uuidPattern.MatchString(tableID) {
		return badRequest("Invalid table id")
	}
	account, err := h.service.TableAccount(r.Context(), tableID)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, account)
}

func (h *tablesHandler) closeTableAccount(w http.ResponseWriter, r *http.Request) error {
	tableID := r.PathValue("tableId")
	if !uuidPattern.MatchString(tableID) {
		return badRequest("Invalid table id")
	}
	principal, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
	if !ok {
		return authError(auth.ErrUnauthorized)
	}
	if err := h.service.CloseTableAccount(r.Context(), tableID, principal); err != nil {
		return tableError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *tablesHandler) sendTableOrdersToKitchen(w http.ResponseWriter, r *http.Request) error {
	return h.transitionTableOrders(w, r, orderdomain.StatusSentToKitchen)
}

func (h *tablesHandler) cancelTableOrders(w http.ResponseWriter, r *http.Request) error {
	return h.transitionTableOrders(w, r, orderdomain.StatusCancelled)
}

func (h *tablesHandler) transitionTableOrders(w http.ResponseWriter, r *http.Request, target orderdomain.Status) error {
	tableID := r.PathValue("tableId")
	if !uuidPattern.MatchString(tableID) {
		return badRequest("Invalid table id")
	}
	principal, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
	if !ok {
		return authError(auth.ErrUnauthorized)
	}
	count, err := h.service.TransitionAccountOrders(r.Context(), tableID, target, principal)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusOK, struct {
		AffectedCount int `json:"affectedCount"`
	}{AffectedCount: count})
}

func (h *tablesHandler) sendOrder(w http.ResponseWriter, r *http.Request) error {
	return h.sendBasketOrder(w, r, false)
}

func (h *tablesHandler) confirmOrder(w http.ResponseWriter, r *http.Request) error {
	return h.sendBasketOrder(w, r, true)
}

func (h *tablesHandler) sendBasketOrder(w http.ResponseWriter, r *http.Request, confirmed bool) error {
	expectedRevision, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		return badRequest("A valid If-Match revision is required")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	sent, err := h.service.SendOrder(r.Context(), sessionID, participantToken, expectedRevision)
	if err != nil {
		return tableError(err)
	}
	sent.Confirmed = confirmed
	w.Header().Set("ETag", formatRevision(sent.Revision))
	return writeJSON(w, http.StatusCreated, sent)
}

func (h *tablesHandler) join(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		TableToken string `json:"tableToken"`
		Name       string `json:"name"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	entry, err := h.service.Join(r.Context(), input.TableToken, input.Name)
	if err != nil {
		return tableError(err)
	}
	return writeJSON(w, http.StatusCreated, entry)
}

func (h *tablesHandler) readSession(w http.ResponseWriter, r *http.Request) error {
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	participantToken := r.Header.Get("X-Table-Participant-Token")
	if participantToken == "" {
		return tableError(tables.ErrInvalidParticipantToken)
	}
	view, err := h.service.ReadSession(r.Context(), sessionID, participantToken)
	if err != nil {
		return tableError(err)
	}
	w.Header().Set("ETag", formatRevision(view.Revision))
	return writeJSON(w, http.StatusOK, view)
}

func (h *tablesHandler) addItem(w http.ResponseWriter, r *http.Request) error {
	expectedRevision, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		return badRequest("A valid If-Match revision is required")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	var input struct {
		ProductID   string  `json:"productId"`
		Quantity    int     `json:"quantity"`
		Observation *string `json:"observation"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	result, err := h.service.AddItem(r.Context(), sessionID, participantToken, expectedRevision, tables.AddBasketItemInput{
		ProductID: input.ProductID, Quantity: input.Quantity, Observation: input.Observation,
	})
	if err != nil {
		return tableError(err)
	}
	w.Header().Set("ETag", formatRevision(result.Revision))
	return writeJSON(w, http.StatusOK, result)
}

func (h *tablesHandler) setObservation(w http.ResponseWriter, r *http.Request) error {
	expectedRevision, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		return badRequest("A valid If-Match revision is required")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	var input struct {
		Observation *string `json:"observation"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	if input.Observation == nil {
		return badRequest("Invalid request body")
	}
	revision, err := h.service.SetParticipantObservation(r.Context(), sessionID, participantToken, expectedRevision, *input.Observation)
	if err != nil {
		return tableError(err)
	}
	w.Header().Set("ETag", formatRevision(revision))
	return writeJSON(w, http.StatusOK, tables.RevisionResponse{Revision: revision})
}

func (h *tablesHandler) removeItem(w http.ResponseWriter, r *http.Request) error {
	expectedRevision, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		return badRequest("A valid If-Match revision is required")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	sessionID, itemID := r.PathValue("sessionId"), r.PathValue("itemId")
	if !uuidPattern.MatchString(sessionID) || !uuidPattern.MatchString(itemID) {
		return badRequest("Invalid session or item id")
	}
	revision, err := h.service.RemoveItem(r.Context(), sessionID, participantToken, expectedRevision, itemID)
	if err != nil {
		return tableError(err)
	}
	w.Header().Set("ETag", formatRevision(revision))
	return writeJSON(w, http.StatusOK, tables.RevisionResponse{Revision: revision})
}

func (h *tablesHandler) leave(w http.ResponseWriter, r *http.Request) error {
	expectedRevision, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		return badRequest("A valid If-Match revision is required")
	}
	participantToken, err := participantTokenFromRequest(r)
	if err != nil {
		return err
	}
	sessionID := r.PathValue("sessionId")
	if !uuidPattern.MatchString(sessionID) {
		return badRequest("Invalid session id")
	}
	revision, err := h.service.Leave(r.Context(), sessionID, participantToken, expectedRevision)
	if err != nil {
		return tableError(err)
	}
	w.Header().Set("ETag", formatRevision(revision))
	return writeJSON(w, http.StatusOK, tables.RevisionResponse{Revision: revision})
}

func participantTokenFromRequest(r *http.Request) (string, error) {
	participantToken := strings.TrimSpace(r.Header.Get("X-Table-Participant-Token"))
	if participantToken == "" {
		return "", tableError(tables.ErrInvalidParticipantToken)
	}
	return participantToken, nil
}

func parseIfMatch(value string) (int, error) {
	value = strings.TrimSpace(value)
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return 0, errors.New("invalid If-Match revision")
	}
	digits := value[1 : len(value)-1]
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return 0, errors.New("invalid If-Match revision")
		}
	}
	revision, err := strconv.Atoi(digits)
	if err != nil {
		return 0, errors.New("invalid If-Match revision")
	}
	return revision, nil
}

func formatRevision(revision int) string { return `"` + strconv.Itoa(revision) + `"` }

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
	case errors.Is(err, tables.ErrBasketItemNotFound):
		return &APIError{StatusCode: http.StatusNotFound, Message: "Basket item not found", ErrorName: "Not Found"}
	case errors.Is(err, tables.ErrSessionNotFound):
		return &APIError{StatusCode: http.StatusNotFound, Message: "Table session not found", ErrorName: "Not Found"}
	case errors.Is(err, tables.ErrInvalidParticipantToken):
		return &APIError{StatusCode: http.StatusUnauthorized, Message: "Invalid participant token", ErrorName: "Unauthorized"}
	case errors.Is(err, tables.ErrVisitNotOpen):
		return &APIError{StatusCode: http.StatusConflict, Message: "Table visit is not open", ErrorName: "Conflict"}
	case errors.Is(err, tables.ErrBasketNotEmpty):
		return &APIError{StatusCode: http.StatusConflict, Message: "Active participant baskets must be empty before closing", ErrorName: "Conflict", Code: "BASKETS_NOT_EMPTY"}
	case errors.Is(err, tables.ErrCloseRequestRequired):
		return &APIError{StatusCode: http.StatusConflict, Message: "Table account has no close request", ErrorName: "Conflict", Code: "CLOSE_REQUEST_REQUIRED"}
	case errors.Is(err, tables.ErrBasketTotalOutOfRange):
		return &APIError{StatusCode: http.StatusUnprocessableEntity, Message: "Basket total is outside the supported range", ErrorName: "Unprocessable Entity"}
	case errors.Is(err, tables.ErrEmptyBasket):
		return &APIError{StatusCode: http.StatusConflict, Message: "Participant basket is empty", ErrorName: "Conflict", Code: "EMPTY_BASKET"}
	case errors.Is(err, tables.ErrRevisionConflict):
		return &APIError{StatusCode: http.StatusConflict, Message: "Table session revision is stale", ErrorName: "Conflict", Code: "SESSION_REVISION_CONFLICT"}
	case errors.Is(err, tables.ErrBatchConflict):
		return &APIError{StatusCode: http.StatusConflict, Message: "Table order batch conflicted", ErrorName: "Conflict", Code: "TABLE_ORDER_BATCH_CONFLICT"}
	case errors.Is(err, tables.ErrForbidden):
		return authError(auth.ErrForbidden)
	case errors.Is(err, tables.ErrUnavailableProduct):
		return &APIError{StatusCode: http.StatusConflict, Message: "Product is unavailable", ErrorName: "Conflict", Code: "PRODUCT_UNAVAILABLE"}
	case errors.Is(err, orderdomain.ErrInvalidInput):
		return badRequest("Invalid table order")
	case errors.Is(err, orderdomain.ErrTotalOutOfRange):
		return &APIError{StatusCode: http.StatusUnprocessableEntity, Message: "Order total is outside the supported range", ErrorName: "Unprocessable Entity"}
	default:
		var unavailable orderdomain.UnavailableProductsError
		if errors.As(err, &unavailable) {
			return &APIError{StatusCode: http.StatusConflict, Message: "One or more products are unavailable", ErrorName: "Conflict", Code: "PRODUCTS_UNAVAILABLE", UnavailableProductIDs: unavailable.ProductIDs}
		}
		return err
	}
}
