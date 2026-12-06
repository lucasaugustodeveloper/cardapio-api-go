package menu

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/auth"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/postgres"
	"github.com/lucasaugustodeveloper/cardapio-api-go/migrations"
)

func TestCatalogVisibilityFiltersPaginationAndDetailsOnPostgres(t *testing.T) {
	db := openMenuTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)

	categoryID := createMenuTestCategory(t, ctx, db, "Drinks")
	otherCategoryID := createMenuTestCategory(t, ctx, db, "Food")
	t.Cleanup(func() { cleanupMenuTestCategories(t, db, categoryID, otherCategoryID) })
	visibleID := createMenuTestProduct(t, ctx, db, categoryID, "Guaraná", "3.50", true, false)
	createMenuTestProduct(t, ctx, db, categoryID, "Suco de laranja", "5.00", true, false)
	unavailableID := createMenuTestProduct(t, ctx, db, categoryID, "Limonada", "4.00", false, false)
	deletedID := createMenuTestProduct(t, ctx, db, categoryID, "Chá", "2.00", true, true)
	createMenuTestProduct(t, ctx, db, otherCategoryID, "Sanduíche", "12.00", true, false)

	publicCategories, err := service.ListCategories(ctx, "")
	if err != nil {
		t.Fatalf("ListCategories(public): %v", err)
	}
	var publicDrinks Category
	for _, category := range publicCategories {
		if category.ID == categoryID {
			publicDrinks = category
		}
	}
	if len(publicDrinks.Products) != 2 {
		t.Fatalf("public category product count = %d, want available, active products only", len(publicDrinks.Products))
	}
	for _, product := range publicDrinks.Products {
		if product.ID == unavailableID || product.ID == deletedID {
			t.Errorf("public category exposed hidden product %s", product.ID)
		}
	}

	managerCategories, err := service.ListCategories(ctx, auth.RoleManager)
	if err != nil {
		t.Fatalf("ListCategories(manager): %v", err)
	}
	if got := categoryByID(t, managerCategories, categoryID).Products; len(got) != 4 {
		t.Fatalf("manager category product count = %d, want all products", len(got))
	}
	publicDetail, err := service.GetCategory(ctx, categoryID, auth.RoleKitchen)
	if err != nil || len(publicDetail.Products) != 2 {
		t.Fatalf("GetCategory(KITCHEN) = %d products, %v; want only available and active", len(publicDetail.Products), err)
	}
	if _, err := service.GetProduct(ctx, unavailableID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetProduct(public unavailable) error = %v, want ErrNotFound", err)
	}
	if product, err := service.GetProduct(ctx, unavailableID, auth.RoleOwner); err != nil || product.ID != unavailableID {
		t.Fatalf("GetProduct(OWNER unavailable) = %+v, %v", product, err)
	}
	if _, err := service.GetProduct(ctx, deletedID, auth.RoleWaiter); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetProduct(WAITER deleted) error = %v, want ErrNotFound", err)
	}

	available := true
	page, err := service.ListProducts(ctx, ProductFilters{Name: "ANÁ", CategoryID: categoryID, Available: &available, Page: 1, Limit: 1}, "")
	if err != nil {
		t.Fatalf("ListProducts(public filters): %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != visibleID || page.Meta.Page != 1 || page.Meta.Limit != 1 || page.Meta.TotalItems != 1 || page.Meta.HasNextPage {
		t.Fatalf("filtered product page = %+v, want case-insensitive match and accurate metadata", page)
	}

	deleted := true
	adminPage, err := service.ListProducts(ctx, ProductFilters{CategoryID: categoryID, Deleted: &deleted}, auth.RoleManager)
	if err != nil || len(adminPage.Items) != 1 || adminPage.Items[0].ID != deletedID {
		t.Fatalf("ListProducts(manager deleted=true) = %+v, %v", adminPage, err)
	}
	if _, err := service.ListProducts(ctx, ProductFilters{Deleted: &deleted}, auth.RoleWaiter); !errors.Is(err, ErrForbiddenFilter) {
		t.Fatalf("ListProducts(WAITER deleted filter) error = %v, want ErrForbiddenFilter", err)
	}
	if _, err := service.ListProducts(ctx, ProductFilters{Page: -1}, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ListProducts(page=-1) error = %v, want ErrInvalidInput", err)
	}
	if _, err := service.ListProducts(ctx, ProductFilters{Page: int(^uint(0) >> 1)}, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ListProducts(page overflow) error = %v, want ErrInvalidInput", err)
	}
	secondPage, err := service.ListProducts(ctx, ProductFilters{Page: 2, Limit: 1}, "")
	if err != nil || secondPage.Meta.Page != 2 || secondPage.Meta.Limit != 1 || !secondPage.Meta.HasNextPage {
		t.Fatalf("ListProducts(page=2) metadata = %+v, %v", secondPage.Meta, err)
	}
}

func TestCatalogMutationsValidateAndPreserveSoftDeletedProductsOnPostgres(t *testing.T) {
	db := openMenuTestDatabase(t)
	ctx := context.Background()
	service := NewService(db)

	if _, err := service.CreateCategory(ctx, "  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("CreateCategory(blank) error = %v, want ErrInvalidInput", err)
	}
	category, err := service.CreateCategory(ctx, "  Meals  ")
	if err != nil || category.Name != "Meals" {
		t.Fatalf("CreateCategory() = %+v, %v", category, err)
	}
	t.Cleanup(func() { cleanupMenuTestCategories(t, db, category.ID) })
	product, err := service.CreateProduct(ctx, CreateProductInput{CategoryID: category.ID, Name: "  Soup  ", Price: money.PriceCents(1234)})
	if err != nil || product.Name != "Soup" || product.Price != money.PriceCents(1234) {
		t.Fatalf("CreateProduct() = %+v, %v", product, err)
	}
	if _, err := service.CreateProduct(ctx, CreateProductInput{CategoryID: category.ID, Name: "Bad price", Price: 0}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("CreateProduct(inexact price) error = %v, want ErrInvalidInput", err)
	}
	if _, err := service.DeleteCategory(ctx, category.ID); !errors.Is(err, ErrCategoryHasProducts) {
		t.Fatalf("DeleteCategory(with product) error = %v, want ErrCategoryHasProducts", err)
	}
	if _, err := service.UpdateProduct(ctx, product.ID, UpdateProductInput{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("UpdateProduct(empty) error = %v, want ErrInvalidInput", err)
	}
	updated, err := service.UpdateProduct(ctx, product.ID, UpdateProductInput{Available: boolPointer(false), Price: pricePointer(money.PriceCents(1300))})
	if err != nil || updated.Available || updated.Price != money.PriceCents(1300) {
		t.Fatalf("UpdateProduct() = %+v, %v", updated, err)
	}
	if err := service.DeleteProduct(ctx, product.ID); err != nil {
		t.Fatalf("DeleteProduct() error = %v", err)
	}
	if _, err := service.UpdateProduct(ctx, product.ID, UpdateProductInput{Name: textPointer("Resurrected")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateProduct(deleted) error = %v, want ErrNotFound", err)
	}
	var deletedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT "deletedAt" FROM "Product" WHERE "id" = $1`, product.ID).Scan(&deletedAt); err != nil || !deletedAt.Valid {
		t.Fatalf("product deletedAt = %v, %v; want soft deletion", deletedAt, err)
	}
	if _, err := service.DeleteCategory(ctx, category.ID); !errors.Is(err, ErrCategoryHasProducts) {
		t.Fatalf("DeleteCategory(soft-deleted product remains linked) error = %v, want ErrCategoryHasProducts", err)
	}
}

func openMenuTestDatabase(t *testing.T) *sql.DB {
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
		t.Fatalf("open menu test PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := postgres.ApplyMigrations(ctx, db, migrations.Files); err != nil {
		t.Fatalf("apply menu test migrations: %v", err)
	}
	return db
}

func createMenuTestCategory(t *testing.T, ctx context.Context, db *sql.DB, name string) string {
	t.Helper()
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO "Category" ("name") VALUES ($1) RETURNING "id"::text`, fmt.Sprintf("%s-%d", name, time.Now().UnixNano())).Scan(&id); err != nil {
		t.Fatalf("insert test category: %v", err)
	}
	return id
}

func createMenuTestProduct(t *testing.T, ctx context.Context, db *sql.DB, categoryID, name, price string, available, deleted bool) string {
	t.Helper()
	priceCents := 100
	if price == "3.50" {
		priceCents = 350
	}
	if price == "5.00" {
		priceCents = 500
	}
	if price == "4.00" {
		priceCents = 400
	}
	if price == "2.00" {
		priceCents = 200
	}
	if price == "12.00" {
		priceCents = 1200
	}
	var id string
	var deletedAt any
	if deleted {
		deletedAt = time.Now().UTC()
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO "Product" ("categoryId", "name", "priceCents", "available", "deletedAt") VALUES ($1, $2, $3, $4, $5) RETURNING "id"::text`, categoryID, fmt.Sprintf("%s-%d", name, time.Now().UnixNano()), priceCents, available, deletedAt).Scan(&id); err != nil {
		t.Fatalf("insert test product: %v", err)
	}
	return id
}

func categoryByID(t *testing.T, categories []Category, id string) Category {
	t.Helper()
	for _, category := range categories {
		if category.ID == id {
			return category
		}
	}
	t.Fatalf("category %s not found", id)
	return Category{}
}

func cleanupMenuTestCategories(t *testing.T, db *sql.DB, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, err := db.ExecContext(context.Background(), `DELETE FROM "Product" WHERE "categoryId" = $1`, id); err != nil {
			t.Errorf("delete test products for category %s: %v", id, err)
		}
		if _, err := db.ExecContext(context.Background(), `DELETE FROM "Category" WHERE "id" = $1`, id); err != nil {
			t.Errorf("delete test category %s: %v", id, err)
		}
	}
}

func boolPointer(value bool) *bool                          { return &value }
func pricePointer(value money.PriceCents) *money.PriceCents { return &value }
func textPointer(value string) *string                      { return &value }
