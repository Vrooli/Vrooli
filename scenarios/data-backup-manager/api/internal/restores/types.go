// Package restores is the domain-scoped home for restore/verify operations:
// RestoreTarget restores a snapshot to a caller-chosen location; VerifyTarget
// test-restores to a scratch directory, checksums the result, records
// last-verified-at, and cleans up — it is the gate that must pass before any
// committed runtime data is removed from git. A false "verified" is the worst
// possible failure (OT-P0-006): the service invariants and lifecycle model
// actively prevent it.
//
// The orchestration depends on narrow reader/effect seams this package declares
// (deps.go): TargetLookup, DestinationLookup, the KopiaEngine, the sources
// Registry, and the Repository. None of the sibling domains import restores, so
// there is no import cycle; main.go wires thin adapters from the concrete
// services to these seams.
package restores

import (
	"fmt"
	"time"
)

// RestoreMode distinguishes a real restore from a verify test-restore.
type RestoreMode string

const (
	ModeRestore RestoreMode = "restore"
	ModeVerify  RestoreMode = "verify"
)

// RestoreStatus is the lifecycle state of a restore/verify operation. The legal
// transitions and invariants live in lifecycle.go (the Level-2 workflow model).
type RestoreStatus string

const (
	RestoreRequested RestoreStatus = "requested"
	RestoreRestoring RestoreStatus = "restoring"
	RestoreVerifying RestoreStatus = "verifying"
	RestoreVerified  RestoreStatus = "verified"
	RestoreRestored  RestoreStatus = "restored"
	RestoreFailed    RestoreStatus = "failed"
)

// Restore is the internal domain shape for one restore/verify operation.
type Restore struct {
	ID             string
	TargetID       string
	DestinationID  string
	SnapshotID     string
	Mode           RestoreMode
	Status         RestoreStatus
	Location       string    // restore destination path (restore mode); empty for verify
	Checksum       string    // sha256 of restored artifact (verify mode evidence)
	LastVerifiedAt time.Time // set when a verify succeeds; zero otherwise
	RequestedAt    time.Time
	FinishedAt     time.Time
	// UpdatedAt is the heartbeat: the last time the record's status was
	// persisted. It makes a long-running or wedged restore observable and lets
	// startup reconciliation age non-terminal restores (mirrors runs).
	UpdatedAt time.Time
	// CancelRequestedAt and CancelReason retain operator cancellation intent
	// independently of the final failed terminal state.
	CancelRequestedAt time.Time
	CancelReason      string
	Error             string
	// StartedAt is when its turn came. RequestedAt is earlier when it waited.
	StartedAt time.Time
	// Bytes is the size of the copy, for a verification. Zero is unknown.
	Bytes int64
	// Limit is how long it may run from StartedAt. Zero is without limit.
	Limit time.Duration
	// CutOff is set on a failed verification that was ended without a result.
	CutOff CutOff
}

// VerifiedStatus is the latest successful verify for one target, derived from
// restore history. It is the "proven-restorable" half of a target's posture
// (the runs rollup owns the "backed up" half). Powers the verified-restore-age
// metric and the unverified chip without a per-target restore-history fan-out.
type VerifiedStatus struct {
	TargetID       string
	LastVerifiedAt time.Time
	SnapshotID     string // snapshot that was proven restorable
}

// DestinationVerifiedStatus is the latest successful verify for one target ×
// destination pair. It prevents one good copy from standing in for all copies.
type DestinationVerifiedStatus struct {
	TargetID       string
	DestinationID  string
	LastVerifiedAt time.Time
	SnapshotID     string
}

// ErrRestoreNotFound is the typed sentinel for an unknown restore id.
type ErrRestoreNotFound struct{ ID string }

func (e ErrRestoreNotFound) Error() string { return fmt.Sprintf("restore %q not found", e.ID) }

// ErrInvalidRestore is the typed validation sentinel.
type ErrInvalidRestore struct {
	Field  string
	Reason string
}

func (e ErrInvalidRestore) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

// ErrRestoreCancellationPrecondition reports a stale or unsafe cancellation request.
type ErrRestoreCancellationPrecondition struct {
	ID     string
	Reason string
}

func (e ErrRestoreCancellationPrecondition) Error() string {
	return fmt.Sprintf("restore %q cannot be cancelled: %s", e.ID, e.Reason)
}
