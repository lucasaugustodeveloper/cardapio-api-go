package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/menu"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
)

type CatalogService interface {
	ListCategories(context.Context, auth.Role) ([]menu.Category, error)
	GetCategory(context.Context, string, auth.Role) (menu.Category, error)
	ListProducts(context.Context, menu.ProductFilters, auth.Role) (menu.ProductPage, error)
	GetProduct(context.Context, string, auth.Role) (menu.Product, error)
	CreateCategory(context.Context, string) (menu.Category, error)
	UpdateCategory(context.Context, string, string) (menu.Category, error)
	DeleteCategory(context.Context, string) (bool, error)
	CreateProduct(context.Context, menu.CreateProductInput) (menu.Product, error)
	UpdateProduct(context.Context, string, menu.UpdateProductInput) (menu.Product, error)
	DeleteProduct(context.Context, string) error
}

type menuHandler struct {
	catalog CatalogService
	auth    AuthService
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (h *menuHandler) register(mux *http.ServeMux) {
	mux.Handle("GET /categories", endpoint(h.listCategories))
	mux.Handle("GET /categories/{id}", endpoint(h.getCategory))
	mux.Handle("POST /categories", endpoint(h.createCategory))
	mux.Handle("PUT /categories/{id}", endpoint(h.updateCategory))
	mux.Handle("DELETE /categories/{id}", endpoint(h.deleteCategory))
	mux.Handle("GET /products", endpoint(h.listProducts))
	mux.Handle("GET /products/{id}", endpoint(h.getProduct))
	mux.Handle("POST /products", endpoint(h.createProduct))
	mux.Handle("PUT /products/{id}", endpoint(h.updateProduct))
	mux.Handle("DELETE /products/{id}", endpoint(h.deleteProduct))
}

func (h *menuHandler) listCategories(w http.ResponseWriter, r *http.Request) error {
	role, err := h.optionalPrincipal(r)
	if err != nil {
		return err
	}
	categories, err := h.catalog.ListCategories(r.Context(), role)
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusOK, categories)
}

func (h *menuHandler) getCategory(w http.ResponseWriter, r *http.Request) error {
	role, err := h.optionalPrincipal(r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid category id")
	}
	category, err := h.catalog.GetCategory(r.Context(), id, role)
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusOK, category)
}

func (h *menuHandler) listProducts(w http.ResponseWriter, r *http.Request) error {
	role, err := h.optionalPrincipal(r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	filters := menu.ProductFilters{Name: query.Get("name"), CategoryID: query.Get("categoryId")}
	if filters.CategoryID != "" && !uuidPattern.MatchString(filters.CategoryID) {
		return badRequest("Invalid categoryId filter")
	}
	filters.Page = 1
	filters.Limit = 20
	if value := query.Get("available"); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return badRequest("Invalid available filter")
		}
		filters.Available = &parsed
	}
	if value := query.Get("deleted"); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return badRequest("Invalid deleted filter")
		}
		if role != auth.RoleOwner && role != auth.RoleManager {
			return authError(auth.ErrForbidden)
		}
		filters.Deleted = &parsed
	}
	if value := query.Get("page"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return badRequest("Invalid page")
		}
		filters.Page = parsed
	}
	if value := query.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 20 {
			return badRequest("Invalid limit")
		}
		filters.Limit = parsed
	}
	page, err := h.catalog.ListProducts(r.Context(), filters, role)
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusOK, page)
}

func (h *menuHandler) getProduct(w http.ResponseWriter, r *http.Request) error {
	role, err := h.optionalPrincipal(r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid product id")
	}
	product, err := h.catalog.GetProduct(r.Context(), id, role)
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusOK, product)
}

func (h *menuHandler) createCategory(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.requireManager(r); err != nil {
		return err
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	category, err := h.catalog.CreateCategory(r.Context(), input.Name)
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusCreated, category)
}

func (h *menuHandler) updateCategory(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.requireManager(r); err != nil {
		return err
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &input); err != nil {
		return badRequest("Invalid request body")
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid category id")
	}
	category, err := h.catalog.UpdateCategory(r.Context(), id, input.Name)
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusOK, category)
}

func (h *menuHandler) deleteCategory(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.requireManager(r); err != nil {
		return err
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid category id")
	}
	deleted, err := h.catalog.DeleteCategory(r.Context(), id)
	if err != nil {
		return catalogError(err)
	}
	if !deleted {
		return catalogError(menu.ErrNotFound)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *menuHandler) createProduct(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.requireManager(r); err != nil {
		return err
	}
	var input struct {
		Name        string           `json:"name"`
		Description *string          `json:"description"`
		Price       money.PriceCents `json:"price"`
		Available   *bool            `json:"available"`
		CategoryID  string           `json:"categoryId"`
	}
	if err := decodeCatalogJSON(r, &input); err != nil {
		return err
	}
	product, err := h.catalog.CreateProduct(r.Context(), menu.CreateProductInput{Name: input.Name, Description: input.Description, Price: input.Price, Available: input.Available, CategoryID: input.CategoryID})
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusCreated, product)
}

func (h *menuHandler) updateProduct(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.requireManager(r); err != nil {
		return err
	}
	var input struct {
		Name        *string           `json:"name"`
		Description json.RawMessage   `json:"description"`
		Price       *money.PriceCents `json:"price"`
		Available   *bool             `json:"available"`
		CategoryID  *string           `json:"categoryId"`
	}
	if err := decodeCatalogJSON(r, &input); err != nil {
		return err
	}
	var description **string
	if input.Description != nil {
		var value *string
		if string(input.Description) != "null" {
			if err := json.Unmarshal(input.Description, &value); err != nil {
				return badRequest("Invalid description")
			}
		}
		description = &value
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid product id")
	}
	product, err := h.catalog.UpdateProduct(r.Context(), id, menu.UpdateProductInput{Name: input.Name, Description: description, Price: input.Price, Available: input.Available, CategoryID: input.CategoryID})
	if err != nil {
		return catalogError(err)
	}
	return writeJSON(w, http.StatusOK, product)
}

func (h *menuHandler) deleteProduct(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.requireManager(r); err != nil {
		return err
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		return badRequest("Invalid product id")
	}
	if err := h.catalog.DeleteProduct(r.Context(), id); err != nil {
		return catalogError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func decodeCatalogJSON(r *http.Request, target any) error {
	if err := decodeJSON(r, target); err != nil {
		switch {
		case errors.Is(err, money.ErrOutOfRange):
			return &APIError{StatusCode: http.StatusUnprocessableEntity, Message: "Monetary amount is outside the supported range", ErrorName: "Unprocessable Entity"}
		case errors.Is(err, money.ErrInvalidPrice):
			return badRequest("Invalid price")
		default:
			return badRequest("Invalid request body")
		}
	}
	return nil
}

func (h *menuHandler) optionalPrincipal(r *http.Request) (auth.Role, error) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", nil
	}
	if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") || h.auth == nil {
		return "", authError(auth.ErrUnauthorized)
	}
	principal, err := h.auth.Authenticate(r.Context(), strings.TrimSpace(header[len("Bearer "):]))
	if err != nil {
		return "", authError(err)
	}
	return principal.Role, nil
}

func (h *menuHandler) requireManager(r *http.Request) (auth.Principal, error) {
	if h.auth == nil {
		return auth.Principal{}, authError(auth.ErrUnauthorized)
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		return auth.Principal{}, authError(auth.ErrUnauthorized)
	}
	principal, err := h.auth.Authenticate(r.Context(), strings.TrimSpace(header[len("Bearer "):]))
	if err != nil {
		return auth.Principal{}, authError(err)
	}
	if principal.Role != auth.RoleOwner && principal.Role != auth.RoleManager {
		return auth.Principal{}, authError(auth.ErrForbidden)
	}
	return principal, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode JSON response: %w", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(append(body, '\n')); err != nil {
		return fmt.Errorf("write JSON response: %w", err)
	}
	return nil
}

func catalogError(err error) error {
	switch {
	case errors.Is(err, menu.ErrInvalidInput), errors.Is(err, money.ErrInvalidPrice), errors.Is(err, money.ErrOutOfRange):
		status := http.StatusBadRequest
		if errors.Is(err, money.ErrOutOfRange) {
			status = http.StatusUnprocessableEntity
		}
		return &APIError{StatusCode: status, Message: "Invalid catalog input", ErrorName: http.StatusText(status)}
	case errors.Is(err, menu.ErrNotFound):
		return &APIError{StatusCode: http.StatusNotFound, Message: "Not Found", ErrorName: "Not Found"}
	case errors.Is(err, menu.ErrForbiddenFilter):
		return authError(auth.ErrForbidden)
	case errors.Is(err, menu.ErrCategoryHasProducts):
		return &APIError{StatusCode: http.StatusConflict, Message: "Category has linked products", ErrorName: "Conflict", Code: "CATEGORY_HAS_PRODUCTS"}
	default:
		return err
	}
}
