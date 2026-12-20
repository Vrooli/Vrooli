// Package config — orchestration settings define the control surface for
// run execution, safety isolation, health detection, and process termination.
// All numeric fields use int (not time.Duration) for clean JSON round-tripping.

package config

import (
	"fmt"
	"time"
)

// =============================================================================
// ORCHESTRATION SETTINGS
// =============================================================================

// OrchestrationSettings groups all tunable parameters that govern how runs
// are executed, isolated, monitored, and terminated.
type OrchestrationSettings struct {
	RunExecution       RunExecutionSettings       `json:"runExecution"`
	UsagePace          UsagePaceSettings          `json:"usagePace"`
	SafetyIsolation    SafetyIsolationSettings    `json:"safetyIsolation"`
	OperationApprovals OperationApprovalSettings  `json:"operationApprovals"`
	HealthDetection    HealthDetectionSettings    `json:"healthDetection"`
	ProcessTermination ProcessTerminationSettings `json:"processTermination"`
	GoalLoop           GoalLoopSettings           `json:"goalLoop"`
}

// GoalLoopSettings expose the engine goal loop through the live orchestration
// settings store, so it can be turned on and bounded without a redeploy. The
// loop is the non-interactive mimic of a harness `/goal`: after each settled
// turn it reads the run's own GOAL-STATUS line and, on `continue`, restates the
// completion contract and runs another turn. It drives only codec-pipe runs that
// carry a completion contract (`until`); interactive runs keep their native goal.
// Design: .vrooli/work/engine-goal-loop/README.md.
type GoalLoopSettings = GoalLoopLevers

// UsagePaceSettings keeps the operator-selected pace separate from the
// configured baseline concurrency. RunExecution.MaxConcurrentRuns is the
// effective admission ceiling while a pace target is active.
type UsagePaceSettings struct {
	SelectedTier          string `json:"selectedTier,omitempty"`
	TargetRunOutAt        string `json:"targetRunOutAt,omitempty"`
	BaseMaxConcurrentRuns int    `json:"baseMaxConcurrentRuns"`
}

// OperationApprovalSettings controls additional grants for agent operations.
// Verified identity, scope, ownership and human-only decisions remain separate.
type OperationApprovalSettings struct {
	RunCreation          bool                 `json:"runCreation"`
	RunManagement        bool                 `json:"runManagement"`
	RunDeletion          bool                 `json:"runDeletion"`
	Investigation        bool                 `json:"investigation"`
	EffortDelivery       bool                 `json:"effortDelivery"`
	EffortMetadata       bool                 `json:"effortMetadata"`
	TemporaryBypassUntil map[string]time.Time `json:"temporaryBypassUntil,omitempty"`
	// MaxBypassMinutes is the ceiling for one temporary approval bypass, in
	// minutes. 0 uses MaxTemporaryOperationApprovalBypass. It is a live lever:
	// the ceiling is part of the settings, not a compiled constant, so an
	// operator can widen a repair window without a rebuild.
	MaxBypassMinutes int `json:"maxBypassMinutes,omitempty"`
}

// MaxBypassDuration is the effective ceiling for one temporary approval bypass:
// the configured MaxBypassMinutes, or MaxTemporaryOperationApprovalBypass when
// it is unset.
func (s OperationApprovalSettings) MaxBypassDuration() time.Duration {
	if s.MaxBypassMinutes > 0 {
		return time.Duration(s.MaxBypassMinutes) * time.Minute
	}
	return MaxTemporaryOperationApprovalBypass
}

// RequiresApproval returns the configured state for an explicitly supported
// operation. Unknown operations remain governed by their existing policy.
func (s OperationApprovalSettings) RequiresApproval(operation string) (bool, bool) {
	return s.RequiresApprovalAt(operation, time.Now())
}

// SupportsOperation reports whether the additional approval policy has an
// explicit setting for operation.
func (s OperationApprovalSettings) SupportsOperation(operation string) bool {
	_, known := s.baseRequiresApproval(operation)
	return known
}

// RequiresApprovalAt applies a bounded operator override only while its
// persisted expiry is in the future. Identity, capability and target checks
// remain independent of this additional approval requirement.
func (s OperationApprovalSettings) RequiresApprovalAt(operation string, now time.Time) (bool, bool) {
	if until, ok := s.TemporaryBypassUntil[operation]; ok && now.Before(until) {
		if _, known := s.baseRequiresApproval(operation); known {
			return false, true
		}
	}
	return s.baseRequiresApproval(operation)
}

func (s OperationApprovalSettings) baseRequiresApproval(operation string) (bool, bool) {
	switch operation {
	case "run.create":
		return s.RunCreation, true
	case "agent.manage":
		return s.RunManagement, true
	case "run.delete":
		return s.RunDeletion, true
	case "agent.investigate":
		return s.Investigation, true
	case "effort.delivery":
		return s.EffortDelivery, true
	case "effort.reconcile":
		return s.EffortMetadata, true
	default:
		return true, false
	}
}

// MaxTemporaryOperationApprovalBypass bounds the time an operator can suspend
// an additional verified-agent approval requirement. It is a safety bound, not a
// policy: a repair window (for example two weeks) is a legitimate reason to
// suspend, but the override is never permanent and always expires.
const MaxTemporaryOperationApprovalBypass = 30 * 24 * time.Hour

// maxBypassMinutesCeiling bounds the configured ceiling itself: an override may
// widen a repair window but cannot make a bypass effectively permanent.
const maxBypassMinutesCeiling = 366 * 24 * 60

// SetTemporaryBypass records or clears one supported operation's expiry.
// A zero duration clears the override; positive durations are capped at
// MaxTemporaryOperationApprovalBypass.
func (s *OperationApprovalSettings) SetTemporaryBypass(operation string, now time.Time, duration time.Duration) error {
	if s == nil {
		return NewInvalid("operation", "operation approval settings are unavailable", nil)
	}
	if _, known := s.baseRequiresApproval(operation); !known {
		return NewInvalid("operation", fmt.Sprintf("unsupported operation %q", operation), nil)
	}
	if duration < 0 || duration > s.MaxBypassDuration() {
		return NewInvalid("duration", fmt.Sprintf("must be between 0 and %s", s.MaxBypassDuration()), nil)
	}
	if duration == 0 {
		delete(s.TemporaryBypassUntil, operation)
		if len(s.TemporaryBypassUntil) == 0 {
			s.TemporaryBypassUntil = nil
		}
		return nil
	}
	if s.TemporaryBypassUntil == nil {
		s.TemporaryBypassUntil = make(map[string]time.Time)
	}
	s.TemporaryBypassUntil[operation] = now.Add(duration).UTC()
	return nil
}

// RunExecutionSettings control how agent runs execute.
type RunExecutionSettings struct {
	// RunTimeoutMinutes is the global wall-clock ceiling, in minutes, for one
	// agent work turn. A profile or inline request may ask for less, but run
	// creation refuses requests above this value rather than truncating them.
	// Range: 1–9999. Default: 720 (12h), allowing long goal-mode campaigns;
	// shorter profiles continue to use their own resolved timeout.
	RunTimeoutMinutes int `json:"runTimeoutMinutes"`

	// MaxConcurrentRuns limits total simultaneous runs.
	// Higher = more parallelism, but more resource usage.
	// Range: 1–9999. Default: 10.
	MaxConcurrentRuns int `json:"maxConcurrentRuns"`

	// MaxTurns is the global conversation-turn ceiling for one run. A profile or
	// inline request may ask for less; larger requests are refused explicitly.
	// Range: 1–9999. Default: 1000.
	MaxTurns int `json:"maxTurns"`

	// MaxChildDepth is the deepest nesting Agent Manager admits for child runs
	// (created with a parent run): a root run is depth 0, its child 1. A child
	// that would be deeper is refused with POLICY_CHILD_DEPTH_EXCEEDED before
	// any admission effect. 0 disables Agent Manager child runs entirely.
	// Range: 0–10. Default: 3.
	MaxChildDepth int `json:"maxChildDepth"`
}

// DefaultMaxChildDepth admits a scheduler, its segment owners, their workers
// and one more level (LONG_EFFORT_DESIGN three tiers plus headroom).
const DefaultMaxChildDepth = 3

// maxChildDepthCeiling bounds runExecution.maxChildDepth.
const maxChildDepthCeiling = 10

// SafetyIsolationSettings control accident prevention and isolation.
type SafetyIsolationSettings struct {
	// RequireSandbox makes all runs use sandbox isolation.
	// true = safer but slower due to sandbox overhead. Default: true.
	RequireSandbox bool `json:"requireSandbox"`

	// RequireApproval is a retained legacy setting; run sandbox review instead
	// uses its resolved manualReview and autoApply configuration.
	RequireApproval bool `json:"requireApproval"`

	// NetworkAccess controls network access for sandboxed runs.
	// "none" = no network, "localhost" = local only, "full" = unrestricted.
	// Default: "localhost".
	NetworkAccess string `json:"networkAccess"`
}

// HealthDetectionSettings control how the system monitors run health.
type HealthDetectionSettings struct {
	// HeartbeatIntervalSeconds is the executor-owned liveness pulse cadence, in
	// seconds. It runs on a timer independent of agent output or work progress.
	// Range: 1–9999. Default: 60.
	HeartbeatIntervalSeconds int `json:"heartbeatIntervalSeconds"`

	// StaleThresholdSeconds is the executor-liveness warning threshold, in
	// seconds without a heartbeat. It does not limit agent work duration.
	// Must be greater than HeartbeatIntervalSeconds.
	// Range: 10–9999. Default: 1000.
	StaleThresholdSeconds int `json:"staleThresholdSeconds"`

	// MaxRecoveryAgeSeconds is the executor-liveness failure threshold, in
	// seconds without a heartbeat. Beyond it, a live child process is reaped
	// instead of recovered. It is measured from executor behavior and is not an
	// agent work timeout. Must be greater than StaleThresholdSeconds.
	// Range: 30–9999. Default: 1100.
	MaxRecoveryAgeSeconds int `json:"maxRecoveryAgeSeconds"`

	// ReconcilerIntervalSeconds is how often the reconciler checks for stale runs.
	// Range: 5–9999. Default: 30.
	ReconcilerIntervalSeconds int `json:"reconcilerIntervalSeconds"`
}

// ProcessTerminationSettings control how processes are shut down.
type ProcessTerminationSettings struct {
	// GracePeriodSeconds is how long to wait after SIGTERM before SIGKILL.
	// Range: 1–9999. Default: 5.
	GracePeriodSeconds int `json:"gracePeriodSeconds"`

	// KillProcessGroup sends signals to the entire process group.
	// Default: true.
	KillProcessGroup bool `json:"killProcessGroup"`

	// KillOrphans terminates orphaned child processes after run completion.
	// Default: true.
	KillOrphans bool `json:"killOrphans"`

	// OrphanGracePeriodSeconds is how long orphan processes may live before kill.
	// Range: 30–9999. Default: 600.
	OrphanGracePeriodSeconds int `json:"orphanGracePeriodSeconds"`

	// TerminationMaxRetries is how many times to retry termination.
	// Range: 1–99. Default: 3.
	TerminationMaxRetries int `json:"terminationMaxRetries"`
}

// =============================================================================
// DEFAULTS
// =============================================================================

// DefaultOrchestrationSettings returns production-ready defaults.
func DefaultOrchestrationSettings() OrchestrationSettings {
	return OrchestrationSettings{
		RunExecution: RunExecutionSettings{
			RunTimeoutMinutes: 720,
			MaxConcurrentRuns: 10,
			MaxTurns:          1000,
			MaxChildDepth:     DefaultMaxChildDepth,
		},
		UsagePace: UsagePaceSettings{BaseMaxConcurrentRuns: 10},
		SafetyIsolation: SafetyIsolationSettings{
			RequireSandbox:  true,
			RequireApproval: true,
			NetworkAccess:   "localhost",
		},
		HealthDetection: HealthDetectionSettings{
			HeartbeatIntervalSeconds:  60,
			StaleThresholdSeconds:     1000,
			MaxRecoveryAgeSeconds:     1100,
			ReconcilerIntervalSeconds: 30,
		},
		ProcessTermination: ProcessTerminationSettings{
			GracePeriodSeconds:       5,
			KillProcessGroup:         true,
			KillOrphans:              true,
			OrphanGracePeriodSeconds: 600,
			TerminationMaxRetries:    3,
		},
		GoalLoop: GoalLoopSettings{
			Enabled:               false,
			MaxTurns:              40,
			MaxConsecutiveUnknown: 2,
		},
	}
}

// =============================================================================
// VALIDATION
// =============================================================================

// validNetworkAccess is the set of allowed NetworkAccess values.
var validNetworkAccess = map[string]bool{
	"none":      true,
	"localhost": true,
	"full":      true,
}

// Validate checks all settings are within safe bounds.
func (s *OrchestrationSettings) Validate() error {
	if err := s.RunExecution.validate(); err != nil {
		return wrapConfigSection("runExecution", err)
	}
	if s.OperationApprovals.MaxBypassMinutes < 0 || s.OperationApprovals.MaxBypassMinutes > maxBypassMinutesCeiling {
		return wrapConfigSection("operationApprovals", NewInvalid("maxBypassMinutes", fmt.Sprintf("must be between 0 and %d", maxBypassMinutesCeiling), nil))
	}
	for operation, until := range s.OperationApprovals.TemporaryBypassUntil {
		if _, known := s.OperationApprovals.baseRequiresApproval(operation); !known {
			return wrapConfigSection("operationApprovals", NewInvalid("temporaryBypassUntil", fmt.Sprintf("unsupported operation %q", operation), nil))
		}
		if until.IsZero() {
			return wrapConfigSection("operationApprovals", NewInvalid("temporaryBypassUntil", fmt.Sprintf("expiry for %q must be a non-zero instant", operation), nil))
		}
		if time.Until(until) > s.OperationApprovals.MaxBypassDuration() {
			return wrapConfigSection("operationApprovals", NewInvalid("temporaryBypassUntil", fmt.Sprintf("expiry for %q exceeds the %s maximum", operation, s.OperationApprovals.MaxBypassDuration()), nil))
		}
	}
	if s.UsagePace.BaseMaxConcurrentRuns < 1 || s.UsagePace.BaseMaxConcurrentRuns > 9999 {
		return wrapConfigSection("usagePace", NewInvalid("baseMaxConcurrentRuns", fmt.Sprintf("must be between 1 and 9999, got %d", s.UsagePace.BaseMaxConcurrentRuns), nil))
	}
	switch s.UsagePace.SelectedTier {
	case "", "at_reset", "use_by_thursday", "use_by_wednesday", "extra_allowance":
	default:
		return wrapConfigSection("usagePace", NewInvalid("selectedTier", fmt.Sprintf("unsupported tier %q", s.UsagePace.SelectedTier), nil))
	}
	if s.UsagePace.SelectedTier == "" {
		if s.UsagePace.TargetRunOutAt != "" {
			return wrapConfigSection("usagePace", NewInvalid("targetRunOutAt", "must be empty when no pace tier is selected", nil))
		}
	} else {
		target, err := time.Parse(time.RFC3339, s.UsagePace.TargetRunOutAt)
		if err != nil || target.IsZero() {
			return wrapConfigSection("usagePace", NewInvalid("targetRunOutAt", "must be a non-zero RFC3339 instant when a pace tier is selected", err))
		}
	}
	if err := s.SafetyIsolation.validate(); err != nil {
		return wrapConfigSection("safetyIsolation", err)
	}
	if err := s.HealthDetection.validate(); err != nil {
		return wrapConfigSection("healthDetection", err)
	}
	if err := s.ProcessTermination.validate(); err != nil {
		return wrapConfigSection("processTermination", err)
	}
	if err := s.GoalLoop.Validate(); err != nil {
		return wrapConfigSection("goalLoop", err)
	}

	// Cross-field: heartbeat must fire before stale detection kicks in.
	if s.HealthDetection.HeartbeatIntervalSeconds >= s.HealthDetection.StaleThresholdSeconds {
		return wrapConfigSection("healthDetection", NewInvalid(
			"heartbeatIntervalSeconds",
			fmt.Sprintf("must be less than staleThresholdSeconds (%d), got %d",
				s.HealthDetection.StaleThresholdSeconds, s.HealthDetection.HeartbeatIntervalSeconds),
			nil,
		))
	}

	// Cross-field: stale threshold must be less than recovery age.
	if s.HealthDetection.StaleThresholdSeconds >= s.HealthDetection.MaxRecoveryAgeSeconds {
		return wrapConfigSection("healthDetection", NewInvalid(
			"staleThresholdSeconds",
			fmt.Sprintf("must be less than maxRecoveryAgeSeconds (%d), got %d",
				s.HealthDetection.MaxRecoveryAgeSeconds, s.HealthDetection.StaleThresholdSeconds),
			nil,
		))
	}

	// Cross-field: total termination time must fit within stale detection window.
	totalTermination := s.ProcessTermination.GracePeriodSeconds * s.ProcessTermination.TerminationMaxRetries
	if totalTermination >= s.HealthDetection.StaleThresholdSeconds {
		return wrapConfigSection("processTermination", NewInvalid(
			"gracePeriodSeconds",
			fmt.Sprintf("gracePeriodSeconds (%d) * terminationMaxRetries (%d) = %d must be less than staleThresholdSeconds (%d)",
				s.ProcessTermination.GracePeriodSeconds, s.ProcessTermination.TerminationMaxRetries,
				totalTermination, s.HealthDetection.StaleThresholdSeconds),
			nil,
		))
	}

	return nil
}

func (r *RunExecutionSettings) validate() error {
	if r.RunTimeoutMinutes < 1 || r.RunTimeoutMinutes > 9999 {
		return NewInvalid("runTimeoutMinutes", fmt.Sprintf("must be between 1 and 9999, got %d", r.RunTimeoutMinutes), nil)
	}
	if r.MaxConcurrentRuns < 1 || r.MaxConcurrentRuns > 9999 {
		return NewInvalid("maxConcurrentRuns", fmt.Sprintf("must be between 1 and 9999, got %d", r.MaxConcurrentRuns), nil)
	}
	if r.MaxTurns < 1 || r.MaxTurns > 9999 {
		return NewInvalid("maxTurns", fmt.Sprintf("must be between 1 and 9999, got %d", r.MaxTurns), nil)
	}
	if r.MaxChildDepth < 0 || r.MaxChildDepth > maxChildDepthCeiling {
		return NewInvalid("maxChildDepth", fmt.Sprintf("must be between 0 and %d, got %d", maxChildDepthCeiling, r.MaxChildDepth), nil)
	}
	return nil
}

func (s *SafetyIsolationSettings) validate() error {
	if !validNetworkAccess[s.NetworkAccess] {
		return NewInvalid("networkAccess", fmt.Sprintf("must be one of none, localhost, full; got %q", s.NetworkAccess), nil)
	}
	return nil
}

func (h *HealthDetectionSettings) validate() error {
	if h.HeartbeatIntervalSeconds < 1 || h.HeartbeatIntervalSeconds > 9999 {
		return NewInvalid("heartbeatIntervalSeconds", fmt.Sprintf("must be between 1 and 9999, got %d", h.HeartbeatIntervalSeconds), nil)
	}
	if h.StaleThresholdSeconds < 10 || h.StaleThresholdSeconds > 9999 {
		return NewInvalid("staleThresholdSeconds", fmt.Sprintf("must be between 10 and 9999, got %d", h.StaleThresholdSeconds), nil)
	}
	if h.MaxRecoveryAgeSeconds < 30 || h.MaxRecoveryAgeSeconds > 9999 {
		return NewInvalid("maxRecoveryAgeSeconds", fmt.Sprintf("must be between 30 and 9999, got %d", h.MaxRecoveryAgeSeconds), nil)
	}
	if h.ReconcilerIntervalSeconds < 5 || h.ReconcilerIntervalSeconds > 9999 {
		return NewInvalid("reconcilerIntervalSeconds", fmt.Sprintf("must be between 5 and 9999, got %d", h.ReconcilerIntervalSeconds), nil)
	}
	return nil
}

func (p *ProcessTerminationSettings) validate() error {
	if p.GracePeriodSeconds < 1 || p.GracePeriodSeconds > 9999 {
		return NewInvalid("gracePeriodSeconds", fmt.Sprintf("must be between 1 and 9999, got %d", p.GracePeriodSeconds), nil)
	}
	if p.OrphanGracePeriodSeconds < 30 || p.OrphanGracePeriodSeconds > 9999 {
		return NewInvalid("orphanGracePeriodSeconds", fmt.Sprintf("must be between 30 and 9999, got %d", p.OrphanGracePeriodSeconds), nil)
	}
	if p.TerminationMaxRetries < 1 || p.TerminationMaxRetries > 99 {
		return NewInvalid("terminationMaxRetries", fmt.Sprintf("must be between 1 and 99, got %d", p.TerminationMaxRetries), nil)
	}
	return nil
}
