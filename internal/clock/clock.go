// Package clock defines the replaceable time source used by domain services.
package clock

import "time"

// Clock is the time source accepted by services that depend on the current time.
type Clock interface {
	Now() time.Time
}

// System reads the process clock.
type System struct{}

func (System) Now() time.Time { return time.Now() }

// Func adapts a function to Clock, which is useful for deterministic tests.
type Func func() time.Time

func (f Func) Now() time.Time { return f() }
