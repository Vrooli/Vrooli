// Package exposure manages remote access grants and retryable removal.
// Saved addresses survive closure. Running an app never publishes it.
package exposure

import (
	"fmt"
	"time"
)

// DefaultTTL is the lease duration applied when a caller passes 0 (~1 week).
const DefaultTTL = 7 * 24 * time.Hour

// LeaseStatus is the lifecycle state of a lease. String-typed so it
// round-trips through SQLite; handlers translate to the proto enum.
type LeaseStatus string

const (
	LeaseClosing LeaseStatus = "closing"
	LeaseActive  LeaseStatus = "active"
	LeaseExpired LeaseStatus = "expired"
	LeaseRevoked LeaseStatus = "revoked"
)

var leaseTransitions = map[LeaseStatus]map[LeaseStatus]struct{}{
	LeaseClosing: {LeaseExpired: {}, LeaseRevoked: {}},
	LeaseActive:  {LeaseClosing: {}, LeaseActive: {}, LeaseExpired: {}, LeaseRevoked: {}},
	LeaseExpired: {LeaseExpired: {}, LeaseRevoked: {}},
	LeaseRevoked: {LeaseRevoked: {}},
}

// ErrInvalidLeaseTransition reports an illegal or unknown persisted lease
// status edge. Lease status is owned here so callers cannot revive a lease
// after reconciliation or operator revocation.
type ErrInvalidLeaseTransition struct {
	From LeaseStatus
	To   LeaseStatus
}

// ErrInvalidLeaseState reports corrupt or unsupported persisted status data.
type ErrInvalidLeaseState struct {
	Status LeaseStatus
}

func (e ErrInvalidLeaseState) Error() string {
	return fmt.Sprintf("invalid persisted lease status %q", e.Status)
}

func (e ErrInvalidLeaseTransition) Error() string {
	return fmt.Sprintf("invalid lease status transition %q -> %q", e.From, e.To)
}

// TransitionStatus advances a lease through its persisted lifecycle. Repeating
// the current state is allowed for metadata-only updates such as extension.
func (l *Lease) TransitionStatus(next LeaseStatus) error {
	if l == nil {
		from := LeaseStatus("")
		return ErrInvalidLeaseTransition{From: from, To: next}
	}
	allowed, known := leaseTransitions[l.Status]
	if !known || !validLeaseStatus(next) {
		return ErrInvalidLeaseTransition{From: l.Status, To: next}
	}
	if _, ok := allowed[next]; !ok {
		return ErrInvalidLeaseTransition{From: l.Status, To: next}
	}
	l.Status = next
	return nil
}

func validLeaseStatus(status LeaseStatus) bool {
	_, ok := leaseTransitions[status]
	return ok
}

// Tier values mirror the routes domain's tiers as plain strings for the
// reconciled exposure view.
const (
	TierCore   = "core"
	TierLeased = "leased"
)

// Lease records an on-demand exposure grant for a scenario.
type Lease struct {
	ID            string
	Scenario      string
	RequestedBy   string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	ExtendedCount int
	Status        LeaseStatus
}

// Exposure is the reconciled view of one scenario's exposure state.
type Exposure struct {
	Scenario  string
	Subdomain string
	PublicURL string
	LocalPort int
	Tier      string
	Enabled   bool
	// Lease is set when Tier == leased and an active lease exists.
	Lease *Lease
}

// ExposeInput is the explicit input to Service.Expose.
type ExposeInput struct {
	LocalOwnerID string
	Scenario     string
	Duration
	RequestedBy string
}

// ErrInvalidExposure is the typed sentinel for bad input. Handlers map it
// to CodeInvalidArgument.
type ErrInvalidExposure struct {
	Field  string
	Reason string
}

func (e ErrInvalidExposure) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Reason)
}

// ErrLeaseNotFound is returned when no lease matches an id. Maps to
// CodeNotFound.
type ErrLeaseNotFound struct {
	ID string
}

func (e ErrLeaseNotFound) Error() string {
	return fmt.Sprintf("lease %q not found", e.ID)
}

// ErrPortUnresolved is returned when a scenario's fixed UI port cannot be
// determined (no service.json / ranged port). Maps to CodeFailedPrecondition.
type ErrPortUnresolved struct {
	Scenario string
	Reason   string
}

func (e ErrPortUnresolved) Error() string {
	return fmt.Sprintf("cannot resolve UI port for %q: %s", e.Scenario, e.Reason)
}

// ErrNotPublished is returned when an address stays off the tunnel because it
// isn't proven that it asks for the sign-in. Maps to CodeFailedPrecondition.
type ErrNotPublished struct {
	Host   string
	Reason string
}

func (e ErrNotPublished) Error() string {
	return fmt.Sprintf("%s was not published: %s", e.Host, e.Reason)
}

// Duration accepts one relative or absolute deadline, or explicit opt-out.
type Duration struct {
	TTL          time.Duration
	UntilStopped bool
	ExpiresAt    time.Time
}

// SQLite requires a timestamp. Reserve the last representable instant for
// open-ended grants and never expose that storage value as a deadline.
var noDeadline = time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)

func (l Lease) UntilStopped() bool         { return l.ExpiresAt.Equal(noDeadline) }
func (l Lease) expired(now time.Time) bool { return !l.UntilStopped() && !l.ExpiresAt.After(now) }

func (d Duration) deadline(now time.Time) (time.Time, error) {
	if !d.validChoice() {
		return time.Time{}, ErrInvalidExposure{Field: "duration", Reason: "choose one positive duration, end time or until stopped"}
	}
	if d.UntilStopped {
		return noDeadline, nil
	}
	if !d.ExpiresAt.IsZero() {
		if !d.ExpiresAt.After(now) || !d.ExpiresAt.Before(noDeadline) {
			return time.Time{}, ErrInvalidExposure{Field: "expires_at", Reason: "choose a future time"}
		}
		return d.ExpiresAt.UTC(), nil
	}
	if d.TTL == 0 {
		d.TTL = DefaultTTL
	}
	return now.Add(d.TTL), nil
}

func (d Duration) validChoice() bool {
	if d.TTL < 0 {
		return false
	}
	if d.UntilStopped {
		return d.TTL == 0 && d.ExpiresAt.IsZero()
	}
	return d.TTL == 0 || d.ExpiresAt.IsZero()
}
