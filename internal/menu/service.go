package menu

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
)

var (
	ErrInvalidInput        = errors.New("invalid catalog input")
	ErrNotFound            = errors.New("catalog item not found")
	ErrCategoryHasProducts = errors.New("category has products")
	ErrForbiddenFilter     = errors.New("catalog filter is not allowed")
)

type Service struct{ db *sql.DB }

func NewService(db *sql.DB) *Service { return &Service{db: db} }

type Category struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Products  []Product `json:"products"`
}

type Product struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description *string          `json:"description,omitempty"`
	Price       money.PriceCents `json:"price"`
	Available   bool             `json:"available"`
	CategoryID  string           `json:"categoryId"`
	Category    CategorySummary  `json:"category"`
	DeletedAt   *time.Time       `json:"deletedAt,omitempty"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
}

type CategorySummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ProductFilters struct {
	Name       string
	CategoryID string
	Available  *bool
	Deleted    *bool
	Page       int
	Limit      int
}

type PageMeta struct {
	Page        int  `json:"page"`
	Limit       int  `json:"limit"`
	TotalItems  int  `json:"totalItems"`
	HasNextPage bool `json:"hasNextPage"`
}

type ProductPage struct {
	Items []Product `json:"items"`
	Meta  PageMeta  `json:"meta"`
}

type CreateProductInput struct {
	Name        string
	Description *string
	Price       money.PriceCents
	Available   *bool
	CategoryID  string
}

type UpdateProductInput struct {
	Name        *string
	Description **string
	Price       *money.PriceCents
	Available   *bool
	CategoryID  *string
}

func (s *Service) ListCategories(ctx context.Context, role auth.Role) ([]Category, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("catalog database is unavailable")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT "id"::text, "name", "createdAt", "updatedAt" FROM "Category" ORDER BY "name", "id"`)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()
	categories := make([]Category, 0)
	for rows.Next() {
		var category Category
		if err := rows.Scan(&category.ID, &category.Name, &category.CreatedAt, &category.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		category.Products = make([]Product, 0)
		categories = append(categories, category)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read categories: %w", err)
	}
	for i := range categories {
		products, err := s.categoryProducts(ctx, categories[i].ID, role)
		if err != nil {
			return nil, err
		}
		categories[i].Products = products
	}
	return categories, nil
}

func (s *Service) GetCategory(ctx context.Context, id string, role auth.Role) (Category, error) {
	var category Category
	err := s.db.QueryRowContext(ctx, `SELECT "id"::text, "name", "createdAt", "updatedAt" FROM "Category" WHERE "id" = $1`, id).
		Scan(&category.ID, &category.Name, &category.CreatedAt, &category.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Category{}, ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("get category: %w", err)
	}
	category.Products, err = s.categoryProducts(ctx, id, role)
	return category, err
}

func (s *Service) categoryProducts(ctx context.Context, categoryID string, role auth.Role) ([]Product, error) {
	filter := ` WHERE p."categoryId" = $1`
	if !canManage(role) {
		filter += ` AND p."available" = TRUE AND p."deletedAt" IS NULL`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p."id"::text, p."name", p."description", p."priceCents", p."available", p."categoryId"::text, c."name", p."deletedAt", p."createdAt", p."updatedAt" FROM "Product" p JOIN "Category" c ON c."id" = p."categoryId"`+filter+` ORDER BY p."name", p."id"`, categoryID)
	if err != nil {
		return nil, fmt.Errorf("list category products: %w", err)
	}
	defer rows.Close()
	products := make([]Product, 0)
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read category products: %w", err)
	}
	return products, nil
}

func (s *Service) ListProducts(ctx context.Context, filters ProductFilters, role auth.Role) (ProductPage, error) {
	page, limit := filters.Page, filters.Limit
	if page == 0 {
		page = 1
	}
	if limit == 0 {
		limit = 20
	}
	maxInt := int(^uint(0) >> 1)
	if page < 1 || limit < 1 || limit > 20 || page > maxInt/limit {
		return ProductPage{}, ErrInvalidInput
	}
	if filters.Deleted != nil && !canManage(role) {
		return ProductPage{}, ErrForbiddenFilter
	}
	filters.Page, filters.Limit = page, limit
	where := []string{"TRUE"}
	args := make([]any, 0, 6)
	add := func(value any) string { args = append(args, value); return fmt.Sprintf("$%d", len(args)) }
	if trimmed := strings.TrimSpace(filters.Name); trimmed != "" {
		where = append(where, `p."name" ILIKE '%' || `+add(trimmed)+` || '%'`)
	}
	if filters.CategoryID != "" {
		where = append(where, `p."categoryId" = `+add(filters.CategoryID))
	}
	if canManage(role) {
		if filters.Available != nil {
			where = append(where, `p."available" = `+add(*filters.Available))
		}
		if filters.Deleted != nil {
			if *filters.Deleted {
				where = append(where, `p."deletedAt" IS NOT NULL`)
			} else {
				where = append(where, `p."deletedAt" IS NULL`)
			}
		}
	} else {
		where = append(where, `p."available" = TRUE`, `p."deletedAt" IS NULL`)
		if filters.Available != nil {
			where = append(where, `p."available" = `+add(*filters.Available))
		}
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM "Product" p WHERE `+clause, args...).Scan(&total); err != nil {
		return ProductPage{}, fmt.Errorf("count products: %w", err)
	}
	pageArgs := append(append([]any(nil), args...), limit, (page-1)*limit)
	rows, err := s.db.QueryContext(ctx, `SELECT p."id"::text, p."name", p."description", p."priceCents", p."available", p."categoryId"::text, c."name", p."deletedAt", p."createdAt", p."updatedAt" FROM "Product" p JOIN "Category" c ON c."id" = p."categoryId" WHERE `+clause+fmt.Sprintf(` ORDER BY p."name", p."id" LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2), pageArgs...)
	if err != nil {
		return ProductPage{}, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()
	items := make([]Product, 0)
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return ProductPage{}, err
		}
		items = append(items, product)
	}
	if err := rows.Err(); err != nil {
		return ProductPage{}, fmt.Errorf("read products: %w", err)
	}
	return ProductPage{Items: items, Meta: PageMeta{Page: page, Limit: limit, TotalItems: total, HasNextPage: page*limit < total}}, nil
}

func (s *Service) GetProduct(ctx context.Context, id string, role auth.Role) (Product, error) {
	where := `p."id" = $1`
	if !canManage(role) {
		where += ` AND p."available" = TRUE AND p."deletedAt" IS NULL`
	}
	row := s.db.QueryRowContext(ctx, `SELECT p."id"::text, p."name", p."description", p."priceCents", p."available", p."categoryId"::text, c."name", p."deletedAt", p."createdAt", p."updatedAt" FROM "Product" p JOIN "Category" c ON c."id" = p."categoryId" WHERE `+where, id)
	product, err := scanProductRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return product, err
}

func (s *Service) CreateCategory(ctx context.Context, name string) (Category, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return Category{}, ErrInvalidInput
	}
	var category Category
	err := s.db.QueryRowContext(ctx, `INSERT INTO "Category" ("name") VALUES ($1) RETURNING "id"::text, "name", "createdAt", "updatedAt"`, name).
		Scan(&category.ID, &category.Name, &category.CreatedAt, &category.UpdatedAt)
	if err != nil {
		return Category{}, fmt.Errorf("create category: %w", err)
	}
	category.Products = []Product{}
	return category, nil
}

func (s *Service) UpdateCategory(ctx context.Context, id, name string) (Category, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return Category{}, ErrInvalidInput
	}
	var category Category
	err := s.db.QueryRowContext(ctx, `UPDATE "Category" SET "name" = $2, "updatedAt" = now() WHERE "id" = $1 RETURNING "id"::text, "name", "createdAt", "updatedAt"`, id, name).
		Scan(&category.ID, &category.Name, &category.CreatedAt, &category.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Category{}, ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("update category: %w", err)
	}
	category.Products = []Product{}
	return category, nil
}

func (s *Service) DeleteCategory(ctx context.Context, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM "Category" WHERE "id" = $1`, id)
	if err != nil {
		var state interface{ SQLState() string }
		if errors.As(err, &state) && state.SQLState() == "23503" {
			return false, ErrCategoryHasProducts
		}
		return false, fmt.Errorf("delete category: %w", err)
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (s *Service) CreateProduct(ctx context.Context, input CreateProductInput) (Product, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len([]rune(input.Name)) > 120 || input.CategoryID == "" || input.Price <= 0 {
		return Product{}, ErrInvalidInput
	}
	description := nullableTrimmed(input.Description)
	available := true
	if input.Available != nil {
		available = *input.Available
	}
	product, err := scanProductRow(s.db.QueryRowContext(ctx, `INSERT INTO "Product" ("categoryId", "name", "description", "priceCents", "available") VALUES ($1, $2, $3, $4, $5) RETURNING "id"::text, "name", "description", "priceCents", "available", "categoryId"::text, (SELECT "name" FROM "Category" WHERE "id" = "Product"."categoryId"), "deletedAt", "createdAt", "updatedAt"`, input.CategoryID, input.Name, description, int32(input.Price), available))
	if err != nil {
		if isForeignKeyViolation(err) {
			return Product{}, ErrInvalidInput
		}
		return Product{}, fmt.Errorf("create product: %w", err)
	}
	return product, nil
}

func (s *Service) UpdateProduct(ctx context.Context, id string, input UpdateProductInput) (Product, error) {
	if input.Name == nil && input.Description == nil && input.Price == nil && input.Available == nil && input.CategoryID == nil {
		return Product{}, ErrInvalidInput
	}
	var current Product
	var err error
	current, err = s.GetProduct(ctx, id, auth.RoleOwner)
	if err != nil {
		return Product{}, err
	}
	if current.DeletedAt != nil {
		return Product{}, ErrNotFound
	}
	name, description, price, available, categoryID := current.Name, current.Description, current.Price, current.Available, current.CategoryID
	if input.Name != nil {
		name = strings.TrimSpace(*input.Name)
		if name == "" || len([]rune(name)) > 120 {
			return Product{}, ErrInvalidInput
		}
	}
	if input.Description != nil {
		description = *input.Description
		if description != nil {
			*description = strings.TrimSpace(*description)
		}
	}
	if input.Price != nil {
		price = *input.Price
		if price <= 0 {
			return Product{}, ErrInvalidInput
		}
	}
	if input.Available != nil {
		available = *input.Available
	}
	if input.CategoryID != nil {
		categoryID = strings.TrimSpace(*input.CategoryID)
		if categoryID == "" {
			return Product{}, ErrInvalidInput
		}
	}
	updated, err := scanProductRow(s.db.QueryRowContext(ctx, `UPDATE "Product" p SET "name" = $2, "description" = $3, "priceCents" = $4, "available" = $5, "categoryId" = $6, "updatedAt" = now() WHERE p."id" = $1 AND p."deletedAt" IS NULL RETURNING p."id"::text, p."name", p."description", p."priceCents", p."available", p."categoryId"::text, (SELECT "name" FROM "Category" WHERE "id" = p."categoryId"), p."deletedAt", p."createdAt", p."updatedAt"`, id, name, nullableTrimmed(description), int32(price), available, categoryID))
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if isForeignKeyViolation(err) {
		return Product{}, ErrInvalidInput
	}
	if err != nil {
		return Product{}, fmt.Errorf("update product: %w", err)
	}
	return updated, nil
}

func (s *Service) DeleteProduct(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE "Product" SET "deletedAt" = COALESCE("deletedAt", now()), "updatedAt" = now() WHERE "id" = $1 AND "deletedAt" IS NULL`, id)
	if err != nil {
		return fmt.Errorf("delete product: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanProduct(rows *sql.Rows) (Product, error) { return scanProductRow(rows) }

func scanProductRow(row scanner) (Product, error) {
	var product Product
	var description sql.NullString
	var deletedAt sql.NullTime
	var price int32
	err := row.Scan(&product.ID, &product.Name, &description, &price, &product.Available, &product.CategoryID, &product.Category.Name, &deletedAt, &product.CreatedAt, &product.UpdatedAt)
	if err != nil {
		return Product{}, err
	}
	product.Price = money.PriceCents(price)
	product.Category.ID = product.CategoryID
	if description.Valid {
		product.Description = &description.String
	}
	if deletedAt.Valid {
		product.DeletedAt = &deletedAt.Time
	}
	return product, nil
}

func nullableTrimmed(value *string) any {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func canManage(role auth.Role) bool { return role == auth.RoleOwner || role == auth.RoleManager }

func isForeignKeyViolation(err error) bool {
	var state interface{ SQLState() string }
	return errors.As(err, &state) && state.SQLState() == "23503"
}
