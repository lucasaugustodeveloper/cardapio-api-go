package money

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParsePriceCents(t *testing.T) {
	tests := []struct {
		input string
		want  int32
	}{
		{"0.01", 1},
		{"1", 100},
		{"1.2", 120},
		{"21474836.47", 2147483647},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := ParsePriceCents(test.input)
			if err != nil || got != test.want {
				t.Fatalf("ParsePriceCents(%q) = %d, %v; want %d, nil", test.input, got, err, test.want)
			}
		})
	}
}

func TestParsePriceCentsRejectsInvalidOrOutOfRangeValues(t *testing.T) {
	for _, input := range []string{"", "0", "0.00", "-1.00", "+1.00", "1.001", "1e2", " 1.00", "21474836.48", "2147483648"} {
		t.Run(input, func(t *testing.T) {
			if _, err := ParsePriceCents(input); err == nil {
				t.Fatalf("ParsePriceCents(%q) succeeded; want error", input)
			}
		})
	}
}

func TestFormatPriceCents(t *testing.T) {
	got, err := FormatPriceCents(1234)
	if err != nil || got != "12.34" {
		t.Fatalf("FormatPriceCents(1234) = %q, %v; want 12.34, nil", got, err)
	}
	if _, err := FormatPriceCents(0); err == nil {
		t.Fatal("FormatPriceCents(0) error = nil; want error")
	}
}

func TestPriceCentsJSONUsesExactDecimalNumber(t *testing.T) {
	var price PriceCents
	if err := json.Unmarshal([]byte("12.34"), &price); err != nil || price != 1234 {
		t.Fatalf("Unmarshal(12.34) = %d, %v; want 1234, nil", price, err)
	}
	encoded, err := json.Marshal(price)
	if err != nil || string(encoded) != "12.34" {
		t.Fatalf("Marshal(price) = %s, %v; want 12.34, nil", encoded, err)
	}
	for _, input := range []string{`"12.34"`, "12.345", "0", "-1"} {
		if err := json.Unmarshal([]byte(input), &price); err == nil {
			t.Errorf("Unmarshal(%s) succeeded; want error", input)
		}
	}
}

func TestLineAndOrderTotalsRejectOverflow(t *testing.T) {
	line, err := LineTotal(125, 3)
	if err != nil || line != 375 {
		t.Fatalf("LineTotal(125, 3) = %d, %v; want 375, nil", line, err)
	}
	if _, err := LineTotal(2147483647, 2); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("LineTotal overflow error = %v; want ErrOutOfRange", err)
	}
	if _, err := OrderTotal(1, 2147483647); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("OrderTotal overflow error = %v; want ErrOutOfRange", err)
	}
}

func TestAccountTotalUsesWideIntegerAndRejectsUnsafeJSONNumber(t *testing.T) {
	total, err := AddAccountTotal(5_000_000_000, 6_000_000_000)
	if err != nil || total != 11_000_000_000 {
		t.Fatalf("AddAccountTotal() = %d, %v; want 11000000000, nil", total, err)
	}
	if _, err := json.Marshal(AccountTotalCents(9007199254740992)); !errors.Is(err, ErrUnsafeJSONNumber) {
		t.Fatalf("Marshal unsafe total error = %v; want ErrUnsafeJSONNumber", err)
	}
	encoded, err := json.Marshal(AccountTotalCents(9007199254740991))
	if err != nil || string(encoded) != "9007199254740991" {
		t.Fatalf("Marshal max safe total = %s, %v", encoded, err)
	}
}
