package scenarioruntime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

// PhasePlanning is persisted when lifecycle creates a managed runtime lease.
const (
	PhasePlanning = "planning"
	PhaseSetup    = "setup"
)

// LifecycleOperation names are persisted in operation records. Keep the
// durable vocabulary here so lifecycle writers and query adapters share it.
const (
	LifecycleOperationStart   = "start"
	LifecycleOperationRestart = "restart"
	LifecycleOperationStop    = "stop"
)

const (
	// SchemaVersion stamps PRAGMA user_version so an older or unknown database
	// fails loudly instead of being misread. schemaSQL describes the current
	// shape and schemaMigrations carries additive upgrades for local registries.
	// A version bump must update both the greenfield schema and its migration
	// rung; destructive conversions remain operator-owned.
	SchemaVersion = 18

	StatusStarting = "starting"
	StatusRunning  = "running"
	StatusStopping = "stopping"
	StatusStopped  = "stopped"
	StatusFailed   = "failed"
	StatusExpired  = "expired"

	SupervisorStatusRunning  = "running"
	SupervisorStatusStopping = "stopping"
	SupervisorStatusStopped  = "stopped"
	SupervisorStatusFailed   = "failed"

	OwnerKindLifecycle  = "lifecycle"
	OwnerKindSupervisor = "supervisor"
	OwnerKindManual     = "manual"

	ClaimStatusReserved = "reserved"
	ClaimStatusBound    = "bound"
	ClaimStatusReleased = "released"
	ClaimStatusExpired  = "expired"

	ListenerStatusUnknown               = "unknown"
	ListenerStatusListening             = "listening"
	ListenerStatusNotListening          = "not_listening"
	ListenerStatusInspectionUnavailable = "inspection_unavailable"
	ListenerStatusForeignListener       = "foreign_listener"

	HealthStatusHealthy       = "healthy"
	HealthStatusDegraded      = "degraded"
	HealthStatusUnhealthy     = "unhealthy"
	HealthStatusUnknown       = "unknown"
	HealthStatusNotConfigured = "not_configured"

	SupervisionPolicyManaged = "managed"
	SupervisionPolicyManual  = "manual"
	// SupervisionPolicyDemand marks an instance that was started for a
	// bounded consumer demand. The maintenance reconciler may stop only this
	// explicitly opted-in policy when no active demand lease remains.
	SupervisionPolicyDemand = "demand"

	// Process-ref statuses stored in runtime_process_refs.status; maintenance
	// and lifecycle read them back by value.
	ProcessRefStatusRunning       = "running"
	ProcessRefStatusExited        = "exited"
	DefaultMaxHealthResponseBytes = 64 * 1024
)

var (
	DefaultHeartbeatTTL = tuning.ScenarioHeartbeatTTL()
	// DefaultSupervisedLeaseTTL is the deadline written when ownership sits
	// with a supervisor session rather than a lifecycle process. It is longer
	// than DefaultHeartbeatTTL because one supervisor renews the whole fleet on
	// a shared interval, so its window must absorb a slow tick and a restart.
	// Shared here so the handover and the renewer cannot drift apart.
	DefaultSupervisedLeaseTTL = tuning.SupervisorHealthInterval()
	// DefaultReservedClaimTTL bounds how long a reserved (not yet bound) port
	// claim survives without renewal before any allocator may expire it. The
	// lifecycle renews reserved claims alongside its instance heartbeats so a
	// slow start (e.g. a long setup build) keeps its ports.
	DefaultReservedClaimTTL = tuning.ScenarioReservedClaimTTL()
	// DefaultDemandLeaseTTL is intentionally short enough to recover from a
	// crashed consumer, while callers can renew for longer operations.
	DefaultDemandLeaseTTL = 10 * time.Minute
	MaxDemandLeaseTTL     = 24 * time.Hour
)

// SchemaCompatibilityError reports that the runtime registry was written by a
// newer control-plane schema than this binary understands. Callers can use
// errors.As instead of parsing the human-readable message, which lets transport
// adapters return a typed, actionable precondition failure.
type SchemaCompatibilityError struct {
	DatabaseVersion int
	BinaryVersion   int
}

func (e *SchemaCompatibilityError) Error() string {
	if e == nil {
		return "runtime registry schema is newer than the control-plane binary"
	}
	return fmt.Sprintf(
		"runtime registry schema_version %d > supported %d: control-plane binary is older than database. Install the newer Vrooli again; a copy from before its upgrade is kept beside the database",
		e.DatabaseVersion,
		e.BinaryVersion,
	)
}

var (
	activeInstanceStatuses        = []string{StatusStarting, StatusRunning}
	stopCandidateInstanceStatuses = []string{StatusStarting, StatusRunning, StatusFailed, StatusExpired}
	activePortClaimStatuses       = []string{ClaimStatusReserved, ClaimStatusBound}
)

var (
	ErrNotFound            = errors.New("scenario runtime record not found")
	ErrStaleGeneration     = errors.New("scenario runtime generation is stale")
	ErrActiveClaimConflict = errors.New("active scenario runtime port claim already exists")
	// ErrClaimNotReservable signals that BindPortClaim found the row but
	// its status was no longer 'reserved' — typically because another
	// process expired or released it between acquire and bind. Surfacing
	// this as a typed error lets the lifecycle layer treat "lost the
	// lease" cleanly instead of failing with a raw SQLite UNIQUE error.
	ErrClaimNotReservable  = errors.New("scenario runtime port claim is no longer reservable")
	ErrDemandLeaseExpired  = errors.New("scenario demand lease is expired")
	ErrDemandLeaseConflict = errors.New("scenario demand lease conflicts with current state")
)

func ActiveInstanceStatuses() []string {
	return append([]string(nil), activeInstanceStatuses...)
}

func IsActiveInstanceStatus(status string) bool {
	return slices.Contains(activeInstanceStatuses, status)
}

func StopCandidateInstanceStatuses() []string {
	return append([]string(nil), stopCandidateInstanceStatuses...)
}

func ActivePortClaimStatuses() []string {
	return append([]string(nil), activePortClaimStatuses...)
}

func IsActivePortClaimStatus(status string) bool {
	return slices.Contains(activePortClaimStatuses, status)
}

func IsDiscoverablePortClaimStatus(status string) bool {
	return status == ClaimStatusBound
}

type Instance struct {
	InstanceID string
	Scenario   string
	// BuildIdentity is the authored source identity the managed process must
	// serve. Empty preserves compatibility with pre-identity registry rows.
	BuildIdentity string
	// RuntimeReleaseID is the exact immutable artifact selected for this
	// process. It stays empty for mutable source runs.
	RuntimeReleaseID string
	// RuntimeReleaseOperationID identifies the CAS selection that routed the
	// process to RuntimeReleaseID; it is provenance, not new authority.
	RuntimeReleaseOperationID string
	StartOperationID          string
	// Variant names which instance of the scenario this is ("live" for the
	// canonical primary, "shadow" etc. for alternates). Empty is normalized to
	// DefaultVariant on create, so pre-variant callers address the live instance.
	Variant              string
	Generation           int64
	ScopePath            string
	SandboxID            string
	Status               string
	Phase                string
	StartedAt            time.Time
	UpdatedAt            time.Time
	LastHeartbeatAt      *time.Time
	HeartbeatDeadlineAt  *time.Time
	StoppedAt            *time.Time
	StopReason           string
	OwnerKind            string
	OwnerPID             *int
	WorkingDir           string
	HostBootID           string
	HostSessionID        string
	SupervisorID         string
	SupervisedAt         *time.Time
	LastReconciledAt     *time.Time
	ReconciliationStatus string
	ReconciliationReason string
	SupervisionPolicy    string
	SchemaVersion        int
}

const (
	DemandLeaseExplicit   = "explicit"
	DemandLeaseCore       = "core"
	DemandLeaseDependency = "dependency"
	DemandLeaseProgram    = "program"
	DemandLeaseJob        = "job"

	DemandLeaseActive   = "active"
	DemandLeaseReleased = "released"
	DemandLeaseExpired  = "expired"
)

type DemandLease struct {
	LeaseID       string
	Scenario      string
	Variant       string
	ConsumerID    string
	Kind          string
	RequestID     string
	CreatedAt     time.Time
	LastRenewedAt time.Time
	ExpiresAt     time.Time
	Status        string
	StopReason    string
	MetadataJSON  string
}

type DemandLeaseFilter struct {
	Scenario   string
	Variant    string
	ConsumerID string
	Statuses   []string
}

type SupervisorSession struct {
	SupervisorID        string
	HostBootID          string
	HostSessionID       string
	PID                 *int
	Status              string
	StartedAt           time.Time
	LastHeartbeatAt     time.Time
	HeartbeatDeadlineAt time.Time
	StoppedAt           *time.Time
	StopReason          string
	Version             string
	MetadataJSON        string
}

type PortClaim struct {
	ClaimID    string
	InstanceID string
	Scenario   string
	// Variant denormalizes the owning instance's variant onto the claim so
	// port-conflict queries can be scoped to a variant without a join. Empty is
	// normalized to DefaultVariant on acquire.
	Variant                   string
	PortName                  string
	EnvVar                    string
	Port                      int
	BindHost                  string
	URL                       string
	Status                    string
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
	ExpiresAt                 *time.Time
	LastBoundAt               *time.Time
	LastListenerCheckAt       *time.Time
	LastListenerSeenAt        *time.Time
	FirstUnboundAt            *time.Time
	ConsecutiveListenerMisses int
	ListenerStatus            string
	ListenerPID               *int
	ListenerProcessLabel      string
}

type HealthSnapshot struct {
	InstanceID                string
	Scenario                  string
	Status                    string
	Readiness                 *bool
	CheckedAt                 *time.Time
	LatencyMillis             *int64
	Error                     string
	ResponseJSON              string
	SchemaValid               *bool
	BuildIdentity             string
	RuntimeReleaseID          string
	RuntimeReleaseOperationID string
	StartOperationID          string
}

type ProcessRef struct {
	RefID      string
	InstanceID string
	PID        *int
	PGID       *int
	ProcessID  string
	Step       string
	Command    string
	LogFile    string
	Status     string
	StartedAt  time.Time
	EndedAt    *time.Time
	HostBootID string
}

type Event struct {
	EventID     string
	InstanceID  string
	Scenario    string
	EventType   string
	CreatedAt   time.Time
	DetailsJSON string
}

// RecoveryPolicy is the durable declaration that permits a workload to be
// restored after a pressure incident. It is intentionally independent of an
// observed lease: a dead instance is never recoverable merely because it was
// once running. Recovery is disabled unless Enabled and Critical are both
// true, and OptOut always wins over every other field.
type RecoveryPolicy struct {
	Scenario       string
	Variant        string
	Critical       bool
	DependencyTier int
	Enabled        bool
	RetryBudget    int
	OptOut         bool
	UpdatedAt      time.Time
}

// RecoveryPolicyFilter narrows policy inspection. Empty fields are wildcards.
type RecoveryPolicyFilter struct {
	Scenario string
	Variant  string
	Enabled  *bool
}

// PressureEpoch is a correlated period of host pressure. The controller owns
// its state transitions; signal collectors only create or update evidence.
type PressureEpoch struct {
	EpochID     string
	Status      string
	Source      string
	DetectedAt  time.Time
	ClearedAt   *time.Time
	UpdatedAt   time.Time
	DetailsJSON string
}

const (
	PressureEpochDetected  = "detected"
	PressureEpochGated     = "gated"
	PressureEpochCleared   = "cleared"
	PressureEpochRegressed = "regressed"
)

// RecoveryDecision is the immutable audit record for one controller outcome.
// A stable IdempotencyKey deduplicates replay after a controller restart.
type RecoveryDecision struct {
	DecisionID     string
	EpochID        string
	Scenario       string
	Variant        string
	State          string
	Reason         string
	Attempt        int
	CooldownUntil  *time.Time
	IdempotencyKey string
	CreatedAt      time.Time
	DetailsJSON    string
}

const (
	RecoveryDecisionDetected = "detected"
	RecoveryDecisionGated    = "gated"
	RecoveryDecisionQueued   = "queued"
	RecoveryDecisionRestored = "restored"
	RecoveryDecisionSkipped  = "skipped"
	RecoveryDecisionFailed   = "failed"
)

type RecoveryDecisionFilter struct {
	EpochID  string
	Scenario string
	Variant  string
	Limit    int
}

type InstanceFilter struct {
	Scenario string
	// Variant, when non-empty, restricts the query to one variant so live and
	// shadow each resolve their own authoritative instance. Empty matches all
	// variants (the pre-variant behavior).
	Variant      string
	Statuses     []string
	SupervisorID string
	// LatestOnly selects the highest matching generation for one exact
	// (scenario, variant) pair. Fleet and ownership scans need every row.
	LatestOnly bool
}

type SupervisorSessionFilter struct {
	Statuses []string
}

type SupervisionClaim struct {
	InstanceID   string
	Generation   int64
	SupervisorID string
}

type PortClaimFilter struct {
	Scenario   string
	Variant    string
	InstanceID string
	Statuses   []string
}

type LifecycleRepository interface {
	CreateInstance(ctx context.Context, in Instance) (Instance, error)
	CreateLease(ctx context.Context, in Instance, ttl time.Duration) (Instance, error)
	HeartbeatLease(ctx context.Context, instanceID string, generation int64, ttl time.Duration) (Instance, error)
	ExpireStaleLeases(ctx context.Context, at time.Time) ([]Instance, error)
	StopLease(ctx context.Context, instanceID string, generation int64, reason string) (Instance, error)
	UpdateInstanceStatus(ctx context.Context, instanceID string, generation int64, status string, phase string) (Instance, error)
	UpdateInstanceBuildIdentity(ctx context.Context, instanceID string, generation int64, identity string) (Instance, error)
	GetInstance(ctx context.Context, instanceID string) (Instance, error)
	ListInstances(ctx context.Context, filter InstanceFilter) ([]Instance, error)
	// AttachLiveSupervision hands the instance to the live supervisor session
	// before the starting process exits, so lifecycle ownership never outlives
	// the command that created it. Reports false when no live session exists.
	AttachLiveSupervision(ctx context.Context, instanceID string, generation int64, ttl time.Duration) (Instance, bool, error)
}

// DemandLeaseRepository tracks why a scenario should remain available. It is
// deliberately separate from process heartbeat leases: a live caller can keep
// demand while a scenario is idle, and a running process can exist without a
// caller-owned demand hold.
type DemandLeaseRepository interface {
	// RetainExplicitInstance promotes a running demand instance when an
	// operator explicitly starts it. It cannot undo a committed stop claim.
	RetainExplicitInstance(ctx context.Context, instanceID string, generation int64) (Instance, error)
	AcquireDemandLease(ctx context.Context, lease DemandLease, ttl time.Duration) (DemandLease, error)
	RenewDemandLease(ctx context.Context, leaseID string, ttl time.Duration) (DemandLease, error)
	ReleaseDemandLease(ctx context.Context, leaseID string, reason string) (DemandLease, error)
	ExpireDemandLeases(ctx context.Context, at time.Time) ([]DemandLease, error)
	ListDemandLeases(ctx context.Context, filter DemandLeaseFilter) ([]DemandLease, error)
	HasActiveDemand(ctx context.Context, scenario, variant string) (bool, error)
	// ClaimDemandStopCandidates atomically marks opted-in running instances as
	// stopping when no unexpired demand lease exists. The returned rows are
	// safe for the control plane to tear down; a concurrent lease acquisition
	// that wins before this transaction commits prevents the claim.
	ClaimDemandStopCandidates(ctx context.Context, at time.Time, reason string) ([]Instance, error)
	// RestoreDemandStopCandidate returns a failed identity preflight to running
	// and clears the transient stop reason so the next sweep can retry it.
	RestoreDemandStopCandidate(ctx context.Context, instanceID string, generation int64, phase string) (Instance, error)
}

// DemandStopRepository keeps resumable stop intent separate from consumer demand.
// Callers hold the local stop lock from state inspection through finalization.
type DemandStopRepository interface {
	AcquireDemandStopLock(ctx context.Context) (func(), error)
	PendingDemandStops(ctx context.Context) ([]Instance, error)
	DemandStopStarted(ctx context.Context, instanceID string, generation int64) (bool, error)
	BeginDemandStop(ctx context.Context, instanceID string, generation int64) error
	CompleteDemandStop(ctx context.Context, instanceID string, generation int64) error
}
