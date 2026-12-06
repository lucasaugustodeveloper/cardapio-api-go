// Package money provides exact decimal-price and cent arithmetic helpers.
package money

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const MaxProductOrderCents int64 = math.MaxInt32
const MaxSafeJSONInteger int64 = 1<<53 - 1

var (
	ErrInvalidPrice     = errors.New("price must be a positive decimal with at most two fractional digits")
	ErrOutOfRange       = errors.New("monetary amount is outside the supported range")
	ErrUnsafeJSONNumber = errors.New("account total cannot be represented exactly as a JSON number")
)

// ParsePriceCents converts a decimal price such as "12.34" to integer cents.
// It does not accept signs, whitespace, exponent notation, or silent rounding.
func ParsePriceCents(value string) (int32, error) {
	if value == "" || strings.TrimSpace(value) != value {
		return 0, ErrInvalidPrice
	}
	whole, fractional, hasPoint := strings.Cut(value, ".")
	if whole == "" || (hasPoint && (fractional == "" || len(fractional) > 2)) {
		return 0, ErrInvalidPrice
	}
	if strings.Contains(fractional, ".") || !decimalDigits(whole) || (hasPoint && !decimalDigits(fractional)) {
		return 0, ErrInvalidPrice
	}
	if !hasPoint {
		fractional = "00"
	} else if len(fractional) == 1 {
		fractional += "0"
	}
	wholeCents, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || wholeCents > MaxProductOrderCents/100 {
		return 0, ErrOutOfRange
	}
	fractionCents, _ := strconv.ParseInt(fractional, 10, 64)
	if wholeCents > (MaxProductOrderCents-fractionCents)/100 {
		return 0, ErrOutOfRange
	}
	total := wholeCents*100 + fractionCents
	if total <= 0 {
		return 0, ErrInvalidPrice
	}
	return int32(total), nil
}

// FormatPriceCents converts positive integer cents to an exact decimal string.
func FormatPriceCents(cents int64) (string, error) {
	if cents <= 0 {
		return "", ErrInvalidPrice
	}
	if cents > MaxProductOrderCents {
		return "", ErrOutOfRange
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100), nil
}

func decimalDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

// PriceCents is an int32 cent amount that encodes as an exact JSON decimal.
type PriceCents int32

func (p *PriceCents) UnmarshalJSON(data []byte) error {
	value, err := ParsePriceCents(string(data))
	if err != nil {
		return err
	}
	*p = PriceCents(value)
	return nil
}

func (p PriceCents) MarshalJSON() ([]byte, error) {
	formatted, err := FormatPriceCents(int64(p))
	if err != nil {
		return nil, err
	}
	return []byte(formatted), nil
}

// LineTotal multiplies a unit price by a positive quantity without overflow.
func LineTotal(unitPriceCents, quantity int64) (int32, error) {
	if unitPriceCents <= 0 || quantity <= 0 {
		return 0, ErrOutOfRange
	}
	if unitPriceCents > MaxProductOrderCents/quantity {
		return 0, ErrOutOfRange
	}
	return int32(unitPriceCents * quantity), nil
}

// OrderTotal adds line totals while keeping the order within the database and
// API limit of 2,147,483,647 cents.
func OrderTotal(lineTotals ...int64) (int32, error) {
	var total int64
	for _, lineTotal := range lineTotals {
		if lineTotal < 0 || lineTotal > MaxProductOrderCents-total {
			return 0, ErrOutOfRange
		}
		total += lineTotal
	}
	return int32(total), nil
}

// AccountTotalCents stores account totals in an int64 but refuses JSON numbers
// beyond JavaScript's exact integer range.
type AccountTotalCents int64

func (total AccountTotalCents) MarshalJSON() ([]byte, error) {
	if total < 0 {
		return nil, ErrOutOfRange
	}
	if int64(total) > MaxSafeJSONInteger {
		return nil, ErrUnsafeJSONNumber
	}
	return []byte(strconv.FormatInt(int64(total), 10)), nil
}

// AddAccountTotal sums nonnegative account totals with int64 overflow checks.
func AddAccountTotal(current, amount int64) (int64, error) {
	if current < 0 || amount < 0 || current > math.MaxInt64-amount {
		return 0, ErrOutOfRange
	}
	return current + amount, nil
}
