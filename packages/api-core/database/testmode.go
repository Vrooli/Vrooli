package database

import "context"

// testModeKey is the unexported context key that carries the "this request
// should be served from the test pool" signal across the request path.
type testModeKey struct{}

// WithTestMode returns a context that, when passed to a *RoutedDB method,
// causes the RoutedDB to route the call to its installed test pool (if any).
// In the absence of a test pool the routing falls back to the primary pool.
func WithTestMode(ctx context.Context) context.Context {
	return context.WithValue(ctx, testModeKey{}, true)
}

// IsTestMode reports whether ctx has been marked as test-mode by WithTestMode.
func IsTestMode(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(testModeKey{}).(bool)
	return v
}

// A request's lease ID is a constraint, never an authority to enter test
// mode. The HTTP owner supplies a principal check that is re-evaluated at
// storage selection, including when authentication ran inside the marker.
type testRequestKey struct{}
type testRequest struct {
	expected string
	allowed  func(context.Context) bool
}

func WithTestModeRequest(ctx context.Context, expected string, allowed func(context.Context) bool) context.Context {
	return context.WithValue(WithTestMode(ctx), testRequestKey{}, testRequest{expected: expected, allowed: allowed})
}

func TestLeaseID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	request, _ := ctx.Value(testRequestKey{}).(testRequest)
	return request.expected
}

// TestRouteMatches preserves legacy in-process routing. For a managed
// request, a missing, expired or replaced lease cannot fall back to primary.
func TestRouteMatches(ctx context.Context, active string) bool {
	if ctx == nil {
		return true
	}
	request, ok := ctx.Value(testRequestKey{}).(testRequest)
	if !ok {
		return true
	}
	return request.allowed != nil && request.allowed(ctx) && (request.expected == "" || request.expected == active)
}

// RoutingPartition is an opaque, comparable key for in-memory work and event
// delivery. A pinned pool's exact generation is distinct from primary storage,
// unpinned test traffic, other owners and replacement pools with the same lease
// ID. Keep the key in memory; it is not a durable identity or authorization.
type RoutingPartition struct {
	testMode bool
	expected string
	pin      testPoolPin
}

// ContextPartition retains the routing identity already carried by ctx. It
// grants no storage access and does not prove the lease is still live: every
// actual database operation must continue through RoutedDB's pin validation.
// Clearing or replacing a lease never reclassifies its old key as primary.
func ContextPartition(ctx context.Context) RoutingPartition {
	if ctx != nil {
		if pin, ok := ctx.Value(testPoolPinKey{}).(testPoolPin); ok {
			return RoutingPartition{testMode: true, pin: pin}
		}
	}
	return RoutingPartition{testMode: IsTestMode(ctx), expected: TestLeaseID(ctx)}
}

// Retired reports whether this pinned generation has been cleared, replaced
// or expired. Owners can discard associated in-memory work without giving
// that work access to a replacement pool. An unpinned key has no generation
// to retire. Use PinTestPool to authorize actual database access.
func (p RoutingPartition) Retired() bool {
	r := p.pin.owner
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.test != p.pin.pool || r.lease.id != p.pin.leaseID || !r.testPoolIsLiveLocked()
}
