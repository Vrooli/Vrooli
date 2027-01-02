package scenarioruntime

import (
	"context"
	"fmt"
	"time"
)

type SupervisorRepository interface {
	CreateSupervisorSession(ctx context.Context, session SupervisorSession, ttl time.Duration) (SupervisorSession, error)
	ClaimSupervisorSession(ctx context.Context, session SupervisorSession, ttl time.Duration) (SupervisorSession, error)
	HeartbeatSupervisorSession(ctx context.Context, supervisorID string, ttl time.Duration) (SupervisorSession, error)
	StopSupervisorSession(ctx context.Context, supervisorID string, status string, reason string) (SupervisorSession, error)
	ListSupervisorSessions(ctx context.Context, filter SupervisorSessionFilter) ([]SupervisorSession, error)
	// ExpireStaleSupervisorSessions marks provably dead sessions failed.
	// Without it a SIGKILLed supervisor leaves a row claiming status='running'
	// forever, and readers cannot tell the live supervisor from its corpses.
	ExpireStaleSupervisorSessions(ctx context.Context, at time.Time, guard StartingLeaseGuard) ([]SupervisorSession, error)
	ClaimSupervision(ctx context.Context, claim SupervisionClaim) (Instance, error)
	ReleaseSupervision(ctx context.Context, instanceID string, generation int64, supervisorID string) (Instance, error)
	UpdateInstanceReconciliation(ctx context.Context, instanceID string, generation int64, status string, reason string) (Instance, error)
	HeartbeatSupervisedLeaseBatch(ctx context.Context, claims []SupervisionClaim, ttl time.Duration) ([]Instance, error)
}

type QueryRepository interface {
	GetInstance(ctx context.Context, instanceID string) (Instance, error)
	ListInstances(ctx context.Context, filter InstanceFilter) ([]Instance, error)
	ListPortClaims(ctx context.Context, filter PortClaimFilter) ([]PortClaim, error)
	GetHealthSnapshot(ctx context.Context, instanceID string) (HealthSnapshot, error)
}

type PortClaimRepository interface {
	AcquirePortClaim(ctx context.Context, claim PortClaim) (PortClaim, error)
	BindPortClaim(ctx context.Context, claimID string) (PortClaim, error)
	ReleasePortClaim(ctx context.Context, claimID string) (PortClaim, error)
	ReleaseActivePortClaimsForInstance(ctx context.Context, instanceID string) ([]PortClaim, error)
	ListPortClaims(ctx context.Context, filter PortClaimFilter) ([]PortClaim, error)
	ListExpiredActivePortClaims(ctx context.Context, at time.Time) ([]PortClaim, error)
	// UpdatePortClaimListenerEvidenceBatch records one tick's listener
	// observations for many claims in one transaction and returns how many
	// rows changed; a claim released before the write is skipped, not an error.
	UpdatePortClaimListenerEvidenceBatch(ctx context.Context, observations map[string]ListenerObservation) (int, error)
	RenewReservedPortClaimsForInstance(ctx context.Context, instanceID string, expiresAt time.Time) (int, error)
}

type HealthRepository interface {
	UpsertHealthSnapshot(ctx context.Context, snapshot HealthSnapshot) (HealthSnapshot, error)
	GetHealthSnapshot(ctx context.Context, instanceID string) (HealthSnapshot, error)
}

type CleanupRepository interface {
	ExpireStaleStartingLeases(ctx context.Context, at time.Time, guard StartingLeaseGuard) ([]Instance, error)
	ExpireInstance(ctx context.Context, instanceID string, reason string) (Instance, error)
	ExpirePortClaim(ctx context.Context, claimID string) (PortClaim, error)
}

type ProcessRefRepository interface {
	AddProcessRef(ctx context.Context, ref ProcessRef) (ProcessRef, error)
	UpdateProcessRefStatus(ctx context.Context, refID string, status string, endedAt *time.Time) (ProcessRef, error)
	ListProcessRefs(ctx context.Context, instanceID string) ([]ProcessRef, error)
}

type EventRepository interface {
	RecordEvent(ctx context.Context, event Event) (Event, error)
}

// RecoveryRepository persists the explicit desired-state/recovery contract.
// It deliberately exposes no implicit default policy: callers must upsert an
// explicit declaration before a workload can be selected for restoration.
type RecoveryRepository interface {
	UpsertRecoveryPolicy(ctx context.Context, policy RecoveryPolicy) (RecoveryPolicy, error)
	GetRecoveryPolicy(ctx context.Context, scenario, variant string) (RecoveryPolicy, error)
	ListRecoveryPolicies(ctx context.Context, filter RecoveryPolicyFilter) ([]RecoveryPolicy, error)
	CreatePressureEpoch(ctx context.Context, epoch PressureEpoch) (PressureEpoch, error)
	UpdatePressureEpoch(ctx context.Context, epoch PressureEpoch) (PressureEpoch, error)
	GetPressureEpoch(ctx context.Context, epochID string) (PressureEpoch, error)
	ListPressureEpochs(ctx context.Context, limit int) ([]PressureEpoch, error)
	RecordRecoveryDecision(ctx context.Context, decision RecoveryDecision) (RecoveryDecision, error)
	ListRecoveryDecisions(ctx context.Context, filter RecoveryDecisionFilter) ([]RecoveryDecision, error)
}

// LocalPortURL returns the canonical loopback URL stored with runtime port
// claims when the port kind has an HTTP surface Vrooli can safely advertise.
func LocalPortURL(portName string, port int) string {
	if port <= 0 {
		return ""
	}
	switch portName {
	case "api":
		return fmt.Sprintf("http://127.0.0.1:%d", port)
	default:
		return ""
	}
}

type ListenerObservation struct {
	CheckedAt    time.Time
	Status       string
	PID          *int
	ProcessLabel string
}

// EditorLease is one live agent session editing a tree: who it is, where it
// is, which containment scope it runs in, and the advisory paths it claims.
// It is a projection of a process, not a lock: the row expires only on proof
// of death (boot mismatch or the pid gone), never on a slow heartbeat.
type EditorLease struct {
	BindingID  string
	SessionID  string
	Harness    string
	Agent      string
	PID        int
	HostBootID string
	WorkingDir string
	// Scope is the intended stable scope unit/name for legacy joins and diagnostics.
	// It does not attest successful containment; consult binding provenance.
	Scope               string
	ContainmentMethod   string
	Claims              []string
	Status              string
	CreatedAt           time.Time
	LastHeartbeatAt     time.Time
	HeartbeatDeadlineAt time.Time
	StoppedAt           *time.Time
	StopReason          string
	// Owner is what the session belongs to: the Agent Manager run, the
	// web-console session, the bundled desktop app or the operator terminal
	// that started it. It is recorded at launch, or backfilled from kernel
	// and environment evidence for a session launched before owners existed;
	// it is never derived from the scope name. See internal/agentsession.
	Owner EditorLeaseOwner
}

// EditorLeaseOwner is the persisted owner of one agent session.
type EditorLeaseOwner struct {
	// Kind is one of agentsession's owner kinds; empty means not recorded.
	Kind string
	// Ref identifies the owner within its kind (run id, web-console session
	// id, desktop app data directory).
	Ref string
	// EvidenceJSON is the evidence the owner was read from, as JSON.
	EvidenceJSON string
	// Source says how it was recorded: "launch" or "backfill".
	Source     string
	RecordedAt *time.Time
}

// Editor lease owner sources.
const (
	EditorLeaseOwnerLaunch   = "launch"
	EditorLeaseOwnerBackfill = "backfill"
)

// EditorLeaseRepository is the registry's view of live agent sessions.
type EditorLeaseRepository interface {
	CreateEditorLease(ctx context.Context, lease EditorLease, ttl time.Duration) (EditorLease, error)
	HeartbeatEditorLease(ctx context.Context, sessionID string, ttl time.Duration) (EditorLease, error)
	StopEditorLease(ctx context.Context, sessionID, reason string) (EditorLease, error)
	ListEditorLeases(ctx context.Context, includeStopped bool) ([]EditorLease, error)
	ExpireStaleEditorLeases(ctx context.Context, at time.Time, guard StartingLeaseGuard) ([]EditorLease, error)
	BackfillEditorLeaseOwner(ctx context.Context, sessionID string, owner EditorLeaseOwner) (bool, error)
	RefreshEditorLeaseOwnerEvidence(ctx context.Context, sessionID string, owner EditorLeaseOwner) (bool, error)
}

// AgentSessionReap is the audit record of one owner-safe reap: which session
// was stopped (or would have been, or failed to be), the owner evidence that
// made it eligible, and what it held when it was stopped.
type AgentSessionReap struct {
	ReapID            string
	SessionID         string
	Scope             string
	OwnerKind         string
	OwnerRef          string
	OwnerEvidenceJSON string
	LivenessDetail    string
	MemoryBytes       int64
	SwapBytes         int64
	Tasks             int64
	// Outcome is stopped, failed or unsupported.
	Outcome   string
	Error     string
	Initiator string
	CreatedAt time.Time
}

// Agent session reap outcomes.
const (
	AgentSessionReapStopped     = "stopped"
	AgentSessionReapFailed      = "failed"
	AgentSessionReapUnsupported = "unsupported"
)

// AgentSessionReapRepository records and lists reap audits.
type AgentSessionReapRepository interface {
	RecordAgentSessionReap(ctx context.Context, reap AgentSessionReap) (AgentSessionReap, error)
	ListAgentSessionReaps(ctx context.Context, limit int) ([]AgentSessionReap, error)
}
