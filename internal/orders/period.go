package orders

import (
	"errors"
	"time"
)

var ErrInvalidPeriod = errors.New("invalid order summary period")

type Period struct {
	From time.Time
	To   time.Time
}

func (p Period) IsZero() bool { return p.From.IsZero() && p.To.IsZero() }

// ParseSummaryPeriod parses an optional ISO 8601 interval. When defaultToDay is
// true, an omitted interval expands to the current calendar day in São Paulo.
func ParseSummaryPeriod(from, to string, now time.Time, defaultToDay bool) (Period, error) {
	if from == "" && to == "" {
		if !defaultToDay {
			return Period{}, nil
		}
		location, err := time.LoadLocation("America/Sao_Paulo")
		if err != nil {
			return Period{}, ErrInvalidPeriod
		}
		localNow := now.In(location)
		start := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location)
		return Period{From: start.UTC(), To: start.AddDate(0, 0, 1).UTC()}, nil
	}
	if from == "" || to == "" {
		return Period{}, ErrInvalidPeriod
	}
	start, startErr := time.Parse(time.RFC3339, from)
	end, endErr := time.Parse(time.RFC3339, to)
	if startErr != nil || endErr != nil || !end.After(start) {
		return Period{}, ErrInvalidPeriod
	}
	return Period{From: start.UTC(), To: end.UTC()}, nil
}
