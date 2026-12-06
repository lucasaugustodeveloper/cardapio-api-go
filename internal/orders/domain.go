package orders

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/lucasaugustodeveloper/cardapio-api-go/internal/money"
)

var (
	ErrInvalidInput      = errors.New("invalid order input")
	ErrTotalOutOfRange   = errors.New("order total is outside the supported range")
	ErrInvalidTransition = errors.New("order status transition is not allowed")
	ErrForbidden         = errors.New("order operation is not allowed for this role")
	ErrNotFound          = errors.New("order not found")
)

var orderUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type UnavailableProductsError struct {
	ProductIDs []string
}

func (e UnavailableProductsError) Error() string {
	return "one or more products are unavailable"
}

type CreateInput struct {
	CustomerName string       `json:"customerName"`
	Items        []CreateItem `json:"items"`
}

type CreateItem struct {
	ProductID string `json:"productId"`
	Quantity  int    `json:"quantity"`
}

type ProductPrice struct {
	ID         string
	Name       string
	PriceCents int32
	Available  bool
	Deleted    bool
}

type ItemSnapshot struct {
	ProductID      string
	ProductName    string
	UnitPriceCents int32
	Quantity       int
	LineTotalCents int32
}

type Pricing struct {
	Items         []ItemSnapshot
	SubtotalCents int32
}

func ValidateCreateInput(input CreateInput) error {
	name := strings.TrimSpace(input.CustomerName)
	if name == "" || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 120 {
		return ErrInvalidInput
	}
	if len(input.Items) < 1 || len(input.Items) > 50 {
		return ErrInvalidInput
	}
	for _, item := range input.Items {
		if !orderUUIDPattern.MatchString(item.ProductID) || item.Quantity < 1 || item.Quantity > 99 {
			return ErrInvalidInput
		}
	}
	return nil
}

func Calculate(input CreateInput, products map[string]ProductPrice) (Pricing, error) {
	if err := ValidateCreateInput(input); err != nil {
		return Pricing{}, err
	}

	pricing := Pricing{Items: make([]ItemSnapshot, 0, len(input.Items))}
	lineTotals := make([]int64, 0, len(input.Items))
	unavailable := make([]string, 0)
	seenUnavailable := make(map[string]struct{})
	for _, requested := range input.Items {
		product, found := products[requested.ProductID]
		if !found || !product.Available || product.Deleted {
			if _, exists := seenUnavailable[requested.ProductID]; !exists {
				unavailable = append(unavailable, requested.ProductID)
				seenUnavailable[requested.ProductID] = struct{}{}
			}
			continue
		}
		lineTotal, err := money.LineTotal(int64(product.PriceCents), int64(requested.Quantity))
		if err != nil {
			return Pricing{}, fmt.Errorf("calculate order line: %w", ErrTotalOutOfRange)
		}
		pricing.Items = append(pricing.Items, ItemSnapshot{
			ProductID:      product.ID,
			ProductName:    product.Name,
			UnitPriceCents: product.PriceCents,
			Quantity:       requested.Quantity,
			LineTotalCents: lineTotal,
		})
		lineTotals = append(lineTotals, int64(lineTotal))
	}
	if len(unavailable) > 0 {
		return Pricing{}, UnavailableProductsError{ProductIDs: unavailable}
	}
	var err error
	pricing.SubtotalCents, err = money.OrderTotal(lineTotals...)
	if err != nil {
		return Pricing{}, fmt.Errorf("calculate order total: %w", ErrTotalOutOfRange)
	}
	return pricing, nil
}

func TransitionAllowed(from, to Status, role string) bool {
	if !TransitionRoleAllowed(to, role) {
		return false
	}
	switch {
	case from == StatusPendingWaitress && to == StatusSentToKitchen:
		return true
	case from == StatusSentToKitchen && to == StatusPreparing:
		return true
	case from == StatusPreparing && to == StatusReady:
		return true
	case from == StatusReady && to == StatusDelivered:
		return true
	case (from == StatusPendingWaitress || from == StatusSentToKitchen) && to == StatusCancelled:
		return true
	default:
		return false
	}
}

func TransitionRoleAllowed(to Status, role string) bool {
	switch to {
	case StatusSentToKitchen, StatusCancelled:
		return role == "OWNER" || role == "MANAGER" || role == "WAITER"
	case StatusPreparing, StatusReady:
		return role == "OWNER" || role == "MANAGER" || role == "KITCHEN"
	case StatusDelivered:
		return role == "WAITER"
	default:
		return false
	}
}
