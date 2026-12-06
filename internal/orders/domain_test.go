package orders

import (
	"errors"
	"strings"
	"testing"
)

const (
	testProduct1 = "d157bd18-e84b-4c55-98c6-ae586b668eaf"
	testProduct2 = "9c5be3a4-e683-4a67-a8bc-60f8088227b8"
)

func TestValidateCreateInput(t *testing.T) {
	tests := []struct {
		name  string
		input CreateInput
		valid bool
	}{
		{name: "minimum customer name and one item", input: CreateInput{CustomerName: "A", Items: []CreateItem{{ProductID: testProduct1, Quantity: 1}}}, valid: true},
		{name: "maximum customer name", input: CreateInput{CustomerName: strings.Repeat("a", 120), Items: []CreateItem{{ProductID: testProduct1, Quantity: 99}}}, valid: true},
		{name: "maximum item count", input: CreateInput{CustomerName: "Ana", Items: makeItems(50, 1)}, valid: true},
		{name: "empty customer name", input: CreateInput{CustomerName: "  ", Items: []CreateItem{{ProductID: testProduct1, Quantity: 1}}}},
		{name: "customer name too long", input: CreateInput{CustomerName: strings.Repeat("a", 121), Items: []CreateItem{{ProductID: testProduct1, Quantity: 1}}}},
		{name: "empty items", input: CreateInput{CustomerName: "Ana"}},
		{name: "too many items", input: CreateInput{CustomerName: "Ana", Items: makeItems(51, 1)}},
		{name: "missing product id", input: CreateInput{CustomerName: "Ana", Items: []CreateItem{{Quantity: 1}}}},
		{name: "malformed product id", input: CreateInput{CustomerName: "Ana", Items: []CreateItem{{ProductID: "product-1", Quantity: 1}}}},
		{name: "zero quantity", input: CreateInput{CustomerName: "Ana", Items: []CreateItem{{ProductID: testProduct1, Quantity: 0}}}},
		{name: "negative quantity", input: CreateInput{CustomerName: "Ana", Items: []CreateItem{{ProductID: testProduct1, Quantity: -1}}}},
		{name: "quantity too large", input: CreateInput{CustomerName: "Ana", Items: []CreateItem{{ProductID: testProduct1, Quantity: 100}}}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateCreateInput(test.input)
			if test.valid && err != nil {
				t.Fatalf("expected valid input, got %v", err)
			}
			if !test.valid && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestCalculateUsesCurrentProductsAndCreatesSnapshots(t *testing.T) {
	input := CreateInput{
		CustomerName: "Ana",
		Items:        []CreateItem{{ProductID: testProduct1, Quantity: 2}, {ProductID: testProduct2, Quantity: 3}},
	}
	products := map[string]ProductPrice{
		testProduct1: {ID: testProduct1, Name: "Café", PriceCents: 1250, Available: true},
		testProduct2: {ID: testProduct2, Name: "Bolo", PriceCents: 800, Available: true},
	}

	pricing, err := Calculate(input, products)
	if err != nil {
		t.Fatalf("Calculate() error = %v", err)
	}
	if pricing.SubtotalCents != 4900 {
		t.Fatalf("SubtotalCents = %d, want 4900", pricing.SubtotalCents)
	}
	if len(pricing.Items) != 2 || pricing.Items[0].ProductName != "Café" || pricing.Items[0].UnitPriceCents != 1250 || pricing.Items[0].LineTotalCents != 2500 {
		t.Fatalf("first item snapshot = %+v", pricing.Items)
	}
	products[testProduct1] = ProductPrice{ID: testProduct1, Name: "Café novo", PriceCents: 2000, Available: true}
	if pricing.Items[0].ProductName != "Café" || pricing.Items[0].UnitPriceCents != 1250 {
		t.Fatalf("existing snapshot changed after catalog update: %+v", pricing.Items[0])
	}
}

func TestCalculateReportsUnavailableProducts(t *testing.T) {
	deletedID, pausedID, missingID := testProduct1, testProduct2, "04c73111-8c31-46b1-a689-c85c36200001"
	input := CreateInput{CustomerName: "Ana", Items: []CreateItem{{ProductID: deletedID, Quantity: 1}, {ProductID: pausedID, Quantity: 1}, {ProductID: missingID, Quantity: 1}}}
	products := map[string]ProductPrice{
		deletedID: {ID: deletedID, Name: "Antigo", PriceCents: 100, Available: true, Deleted: true},
		pausedID:  {ID: pausedID, Name: "Pausado", PriceCents: 100, Available: false},
	}

	_, err := Calculate(input, products)
	var unavailable UnavailableProductsError
	if !errors.As(err, &unavailable) {
		t.Fatalf("expected UnavailableProductsError, got %v", err)
	}
	if got, want := unavailable.ProductIDs, []string{deletedID, pausedID, missingID}; !equalStrings(got, want) {
		t.Fatalf("ProductIDs = %v, want %v", got, want)
	}
}

func TestCalculateRejectsTotalOverflow(t *testing.T) {
	input := CreateInput{CustomerName: "Ana", Items: []CreateItem{{ProductID: testProduct1, Quantity: 2}}}
	products := map[string]ProductPrice{testProduct1: {ID: testProduct1, Name: "Grande", PriceCents: 1_500_000_000, Available: true}}
	if _, err := Calculate(input, products); !errors.Is(err, ErrTotalOutOfRange) {
		t.Fatalf("Calculate() error = %v, want ErrTotalOutOfRange", err)
	}
}

func TestTransitionAllowedMatchesOperationalRoleMatrix(t *testing.T) {
	tests := []struct {
		from, to Status
		role     string
		allowed  bool
	}{
		{StatusPendingWaitress, StatusSentToKitchen, "OWNER", true},
		{StatusPendingWaitress, StatusSentToKitchen, "MANAGER", true},
		{StatusPendingWaitress, StatusSentToKitchen, "WAITER", true},
		{StatusPendingWaitress, StatusSentToKitchen, "KITCHEN", false},
		{StatusSentToKitchen, StatusPreparing, "KITCHEN", true},
		{StatusSentToKitchen, StatusPreparing, "WAITER", false},
		{StatusPreparing, StatusReady, "MANAGER", true},
		{StatusPreparing, StatusReady, "WAITER", false},
		{StatusReady, StatusDelivered, "WAITER", true},
		{StatusReady, StatusDelivered, "OWNER", false},
		{StatusPendingWaitress, StatusCancelled, "WAITER", true},
		{StatusSentToKitchen, StatusCancelled, "KITCHEN", false},
		{StatusDelivered, StatusCancelled, "OWNER", false},
		{StatusCancelled, StatusPreparing, "MANAGER", false},
	}
	for _, test := range tests {
		if got := TransitionAllowed(test.from, test.to, test.role); got != test.allowed {
			t.Errorf("TransitionAllowed(%s, %s, %s) = %t, want %t", test.from, test.to, test.role, got, test.allowed)
		}
	}
}

func makeItems(count, quantity int) []CreateItem {
	items := make([]CreateItem, count)
	for i := range items {
		items[i] = CreateItem{ProductID: testProduct1, Quantity: quantity}
	}
	return items
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
