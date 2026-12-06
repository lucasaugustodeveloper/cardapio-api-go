package clock

import (
	"testing"
	"time"
)

func TestClockCanBeReplacedWithDeterministicFunction(t *testing.T) {
	want := time.Date(2026, time.December, 6, 12, 30, 0, 0, time.UTC)
	var c Clock = Func(func() time.Time { return want })
	if got := c.Now(); !got.Equal(want) {
		t.Fatalf("Clock.Now() = %v; want %v", got, want)
	}
}
