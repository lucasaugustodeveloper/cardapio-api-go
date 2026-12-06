package orders

import (
	"errors"
	"testing"
	"time"
)

func TestParseSummaryPeriodUsesSaoPauloDay(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 30, 0, 0, time.UTC) // 22:30 on Dec 6 in São Paulo.
	period, err := ParseSummaryPeriod("", "", now, true)
	if err != nil {
		t.Fatalf("ParseSummaryPeriod(default) error = %v", err)
	}
	if want := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC); !period.From.Equal(want) {
		t.Errorf("From = %s, want %s", period.From, want)
	}
	if want := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC); !period.To.Equal(want) {
		t.Errorf("To = %s, want %s", period.To, want)
	}
}

func TestParseSummaryPeriodRequiresAValidPairWithExplicitTimezone(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name, from, to string
	}{
		{name: "from only", from: "2026-12-06T00:00:00Z"},
		{name: "to only", to: "2026-12-07T00:00:00Z"},
		{name: "missing timezone", from: "2026-12-06T00:00:00", to: "2026-12-07T00:00:00Z"},
		{name: "invalid timestamp", from: "yesterday", to: "2026-12-07T00:00:00Z"},
		{name: "empty interval", from: "2026-12-06T00:00:00Z", to: "2026-12-06T00:00:00Z"},
		{name: "reversed interval", from: "2026-12-07T00:00:00Z", to: "2026-12-06T00:00:00Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseSummaryPeriod(test.from, test.to, now, false); !errors.Is(err, ErrInvalidPeriod) {
				t.Fatalf("ParseSummaryPeriod() error = %v, want ErrInvalidPeriod", err)
			}
		})
	}
}

func TestParseOptionalPeriodAllowsNoFiltersButRequiresBothBounds(t *testing.T) {
	if period, err := ParseSummaryPeriod("", "", time.Time{}, false); err != nil || !period.IsZero() {
		t.Fatalf("empty optional period = %+v, %v; want zero period", period, err)
	}
	if _, err := ParseSummaryPeriod("2026-12-06T00:00:00Z", "", time.Time{}, false); !errors.Is(err, ErrInvalidPeriod) {
		t.Fatalf("one bound error = %v, want ErrInvalidPeriod", err)
	}
}
