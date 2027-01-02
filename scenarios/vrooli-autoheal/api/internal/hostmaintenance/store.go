package hostmaintenance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/operatordecision"
)

// Errors the resolution path distinguishes. A stale answer is not a failure: it
// is an answer about a generation or boot that no longer exists, and the webhook
// acknowledges it so vrooli-events does not retry a poison message.
var (
	ErrUnavailable       = errors.New("host maintenance service is unavailable")
	ErrNotOurDecision    = errors.New("not a host maintenance decision")
	ErrStaleResolution   = errors.New("host maintenance resolution is stale")
	ErrDecisionExhausted = errors.New("host maintenance decision was already resolved or expired")
)

// Grant states. A grant is written only by an operator's reboot-scheduled
// answer and is never executed here. A later executor must re-validate the same
// boot, fingerprint, generation and expiry, then claim it, then call the
// privileged host action.
const (
	GrantStatePendingExecution = "pending_execution"
	GrantStateConsumed         = "consumed"
	GrantStateRevoked          = "revoked"
	GrantStateExpired          = "expired"
)

// Suppression kinds. They are different answers with different horizons:
// remind-later is time-only, while ignore is scoped to the boot it was given on
// so the next boot asks again. unanswered_backoff is written automatically
// when a raised ask expires/withdraws without an answer, so the next reminder
// backs off instead of repeating immediately.
const (
	SuppressionRemindLater = "remind_later"
	SuppressionIgnore      = "ignore"
	SuppressionUnanswered  = "unanswered_backoff"
)

// ErrGrantNotUsable is returned by Grant.Validate when the world has moved
// since the operator authorised the reboot. A later executor must refuse on
// this error rather than calling the privileged host action.
var ErrGrantNotUsable = errors.New("host maintenance grant is not usable")

// Grant is a durable, human-authorised reboot authorisation. It is deliberately
// shaped as data and not an action: the fields let a later executor re-check that
// the world has not moved before it calls privilegebroker.ActionSystemReboot.
type Grant struct {
	GrantID     string    `json:"grant_id"`
	BootID      string    `json:"boot_id"`
	Fingerprint string    `json:"fingerprint"`
	Generation  int       `json:"generation"`
	DecisionID  string    `json:"decision_id"`
	NotBefore   time.Time `json:"not_before"`
	ExpiresAt   time.Time `json:"expires_at"`
	State       string    `json:"state"`
	ApprovedBy  string    `json:"approved_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Validate is the revalidation a later executor owes the operator: the same
// boot, fingerprint and generation, still pending, inside its notice window.
// It never executes anything; it only says whether execution is allowed.
func (g Grant) Validate(bootID, fingerprint string, generation int, now time.Time) error {
	switch {
	case g.State != GrantStatePendingExecution:
		return fmt.Errorf("%w: state is %q", ErrGrantNotUsable, g.State)
	case g.BootID == "" || g.BootID != bootID:
		return fmt.Errorf("%w: grant is for boot %q and the host is on %q", ErrGrantNotUsable, g.BootID, bootID)
	case g.Fingerprint != fingerprint:
		return fmt.Errorf("%w: grant is for %q and the condition is %q", ErrGrantNotUsable, g.Fingerprint, fingerprint)
	case g.Generation != generation:
		return fmt.Errorf("%w: grant is for generation %d and the condition is at %d", ErrGrantNotUsable, g.Generation, generation)
	case now.Before(g.NotBefore):
		return fmt.Errorf("%w: the minimum notice ends at %s", ErrGrantNotUsable, g.NotBefore.UTC().Format(time.RFC3339))
	case !now.Before(g.ExpiresAt):
		return fmt.Errorf("%w: it expired at %s", ErrGrantNotUsable, g.ExpiresAt.UTC().Format(time.RFC3339))
	}
	return nil
}

// Suppression records an operator answer that keeps the ask closed. An empty
// BootID means the suppression survives a reboot (remind-later); a set BootID
// means it ends at the next boot (ignore).
type Suppression struct {
	Fingerprint string    `json:"fingerprint"`
	BootID      string    `json:"boot_id,omitempty"`
	Kind        string    `json:"kind"`
	Until       time.Time `json:"until"`
	Reason      string    `json:"reason,omitempty"`
	DecisionID  string    `json:"decision_id"`
	CreatedAt   time.Time `json:"created_at"`
}

// Store is the scenario's own durable record for this feature. It is backed by
// the existing SQLite persistence.Store; the interfaces are narrow so the
// resolution mapping can be tested without a database.
type Store interface {
	GetMaintenanceBaseline(ctx context.Context, bootID, fingerprint string) (*Baseline, error)
	EnsureMaintenanceBaseline(ctx context.Context, baseline Baseline) (*Baseline, error)
	AdvanceMaintenanceGeneration(ctx context.Context, bootID, fingerprint string) (int, error)

	// The three methods below satisfy operatordecision.PendingStore.
	GetMaintenanceAsk(ctx context.Context, id string) (*operatordecision.PendingAsk, error)
	PutMaintenanceAsk(ctx context.Context, ask *operatordecision.PendingAsk) error
	CountOutstandingMaintenanceAsks(ctx context.Context, subject string, now time.Time) (int, error)

	ActiveMaintenanceSuppression(ctx context.Context, fingerprint, bootID string, now time.Time) (*Suppression, error)
	RecordMaintenanceSuppression(ctx context.Context, suppression Suppression) error

	RecordMaintenanceGrant(ctx context.Context, grant Grant) (bool, error)
	ActiveMaintenanceGrant(ctx context.Context, fingerprint, bootID string, generation int, now time.Time) (*Grant, error)
	GetMaintenanceGrant(ctx context.Context, grantID string) (*Grant, error)
	// ConsumeMaintenanceGrant marks one pending grant as executed. It must only
	// transition a grant that is still pending, so a retry after a successful
	// reboot cannot consume a grant twice.
	ConsumeMaintenanceGrant(ctx context.Context, grantID string, at time.Time) error
	RevokeMaintenanceGrants(ctx context.Context, fingerprint, bootID string, generation int, at time.Time) error
}

// Publisher publishes a full decision or withdrawal event. It is
// operatordecision.Publisher, kept as a local name so the service reads without
// importing the substrate everywhere.
type Publisher interface {
	PublishDomainEvent(context.Context, eventbus.DomainEvent) error
}
