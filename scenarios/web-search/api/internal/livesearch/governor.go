package livesearch

import (
	"sync"
	"time"

	"github.com/vrooli/api-core/schedule"
)

// Default budget governor settings: how many upstream search calls are allowed per
// rolling window. Live web search is an EXTERNAL, rate-limited dependency, so
// the governor caps spend and degrades gracefully rather than hammering it.
const (
	DefaultGovernorCapacity = 60
	DefaultGovernorWindow   = time.Minute
)

// Governor is a fixed-window token-bucket limiter for upstream search calls.
// It refills capacity tokens at the start of each window. On exhaustion the
// service returns a degraded response without calling upstream. The clock is
// injected so window rollover is deterministic in tests.
type Governor struct {
	capacity int
	window   time.Duration
	clock    schedule.Clock

	mu          sync.Mutex
	tokens      int
	windowStart time.Time
}

// NewGovernor constructs a token-bucket governor. A non-positive capacity falls
// back to DefaultGovernorCapacity; a non-positive window to DefaultGovernorWindow;
// a nil clock to schedule.System. The bucket starts full.
func NewGovernor(capacity int, window time.Duration, clk schedule.Clock) *Governor {
	if capacity <= 0 {
		capacity = DefaultGovernorCapacity
	}
	if window <= 0 {
		window = DefaultGovernorWindow
	}
	if clk == nil {
		clk = schedule.System()
	}
	return &Governor{
		capacity:    capacity,
		window:      window,
		clock:       clk,
		tokens:      capacity,
		windowStart: clk.Now(),
	}
}

// Allow consumes one upstream-call token.
func (g *Governor) Allow() bool {
	return g.AllowN(1)
}

// AllowN consumes n upstream-call tokens atomically. A fan-out query is
// rejected as a whole if the complete provider set does not fit the budget.
func (g *Governor) AllowN(n int) bool {
	if n <= 0 {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clock.Now()
	if now.Sub(g.windowStart) >= g.window {
		g.tokens = g.capacity
		g.windowStart = now
	}
	if g.tokens < n {
		return false
	}
	g.tokens -= n
	return true
}
