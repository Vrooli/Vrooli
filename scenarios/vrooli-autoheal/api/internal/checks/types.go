// Package checks provides the health check domain model and registry
// [REQ:HEALTH-REGISTRY-001] [REQ:HEALTH-REGISTRY-002]
package checks

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/elevation"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
)

// Status represents the result of a health check
type Status string

const (
	StatusOK       Status = "ok"
	StatusWarning  Status = "warning"
	StatusCritical Status = "critical"
	// StatusNotApplicable is an honest platform boundary, not a successful
	// health observation. It is used when a check's capability does not exist
	// on the current host (for example, NVIDIA container access on a CPU host).
	StatusNotApplicable Status = "not-applicable"
	// StatusUndetermined means the check could not read its source. It is not
	// a successful observation and remains visible in aggregate readings.
	StatusUndetermined Status = "undetermined"
)

// Category groups related health checks for UI organization
type Category string

const (
	CategoryInfrastructure Category = "infrastructure"
	CategoryResource       Category = "resource"
	CategoryScenario       Category = "scenario"
	CategorySystem         Category = "system"
)

// SubCheck represents a single sub-check within a compound health check.
// Used to provide granular visibility into what passed/failed.
type SubCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// HealthMetrics provides structured health information beyond the simple status.
// This enables partial success reporting and granular health visibility.
type HealthMetrics struct {
	// Score is 0-100, where 100 is fully healthy. Optional.
	Score *int `json:"score,omitempty"`
	// SubChecks lists individual sub-checks for compound checks
	SubChecks []SubCheck `json:"subChecks,omitempty"`
}

// Result is the outcome of running a health check
type Result struct {
	CheckID   string                 `json:"checkId"`
	Status    Status                 `json:"status"`
	Message   string                 `json:"message"`
	Details   map[string]interface{} `json:"details,omitempty"`
	Metrics   *HealthMetrics         `json:"metrics,omitempty"`
	Timestamp time.Time              `json:"timestamp"`
	Duration  time.Duration          `json:"duration"`
}

// Check defines a single health check
type Check interface {
	ID() string
	Title() string       // Human-friendly name, e.g., "Internet Connection"
	Description() string // What this check does
	Importance() string  // Why this check matters / consequence of failure
	Category() Category  // Grouping: infrastructure, resource, scenario
	IntervalSeconds() int
	Platforms() []platform.Type // empty means all platforms
	Run(ctx context.Context) Result
}

// CheckTimeoutOverride is an optional per-check execution budget. Most checks
// use DefaultCheckTimeout; checks that deliberately observe a bounded fleet
// operation may request a larger budget without widening the timeout for every
// other check.
type CheckTimeoutOverride interface {
	CheckTimeout() time.Duration
}

// Info provides metadata about a registered check
type Info struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	Importance      string          `json:"importance"`
	Category        Category        `json:"category"`
	IntervalSeconds int             `json:"intervalSeconds"`
	Platforms       []platform.Type `json:"platforms,omitempty"`
}

// Summary provides an aggregate health summary
type Summary struct {
	Status             Status    `json:"status"`
	TotalCount         int       `json:"totalCount"`
	OkCount            int       `json:"okCount"`
	WarnCount          int       `json:"warningCount"`
	CritCount          int       `json:"criticalCount"`
	NotApplicableCount int       `json:"notApplicableCount"`
	UndeterminedCount  int       `json:"undeterminedCount"`
	SuspendedCount     int       `json:"suspendedCount"` // failing checks whose auto-heal is suspended
	HealHeldCount      int       `json:"healHeldCount"`  // failing checks whose restart is held by a recovery gate
	Checks             []Result  `json:"checks"`
	Timestamp          time.Time `json:"timestamp"`
}

// WorstStatus returns the most severe status between two statuses.
// Severity order: critical > warning > ok
func WorstStatus(a, b Status) Status {
	priority := map[Status]int{StatusNotApplicable: -1, StatusUndetermined: -1, StatusOK: 0, StatusWarning: 1, StatusCritical: 2}
	if a == StatusUndetermined && priority[b] == 0 {
		return a
	}
	if b == StatusUndetermined && priority[a] == 0 {
		return b
	}
	if priority[a] >= priority[b] {
		return a
	}
	return b
}

// AggregateStatus calculates the overall status from a slice of results.
// Returns the worst status among all results, or StatusOK if empty.
func AggregateStatus(results []Result) Status {
	overall := StatusOK
	for _, r := range results {
		overall = WorstStatus(overall, r.Status)
	}
	return overall
}

// ComputeSummary builds a Summary from a slice of results.
// This is pure domain logic - no I/O or coordination.
func ComputeSummary(results []Result) Summary {
	summary := Summary{
		TotalCount: len(results),
		Checks:     results,
		Timestamp:  time.Now(),
	}

	for _, r := range results {
		if flagged, _ := r.Details["autoHealSuspended"].(bool); flagged {
			summary.SuspendedCount++
		}
		if flagged, _ := r.Details["healHeld"].(bool); flagged {
			summary.HealHeldCount++
		}
		switch r.Status {
		case StatusOK:
			summary.OkCount++
		case StatusWarning:
			summary.WarnCount++
		case StatusCritical:
			summary.CritCount++
		case StatusNotApplicable:
			summary.NotApplicableCount++
		case StatusUndetermined:
			summary.UndeterminedCount++
		}
	}

	summary.Status = AggregateStatus(results)
	return summary
}

// RecoveryAction represents a possible recovery action for a health check
// [REQ:HEAL-ACTION-001]
type RecoveryAction struct {
	ID          string `json:"id"`                   // Unique identifier, e.g., "start", "restart"
	Name        string `json:"name"`                 // Human-friendly name, e.g., "Start Resource"
	Description string `json:"description"`          // What this action does
	Dangerous   bool   `json:"dangerous"`            // Requires confirmation before executing
	ManualOnly  bool   `json:"manualOnly,omitempty"` // Diagnostic/operator actions are never scheduled as automatic repairs.
	Available   bool   `json:"available"`            // Can run in current state (e.g., can't start if already running)
}

// HealTarget is the stable identity of the runtime object an action changes.
// Different checks may observe the same target (for example, a resource health
// check and its accelerator-placement check), so check IDs are not target IDs.
type HealTarget struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// String returns the operator-facing target identity used in refusal records.
func (t HealTarget) String() string {
	if t.Kind == "" {
		return t.Name
	}
	return t.Kind + ":" + t.Name
}

// HealTargetProvider lets a check explicitly declare the object its actions
// affect. The registry has a conservative check-ID fallback for legacy checks.
type HealTargetProvider interface {
	HealTarget() HealTarget
}

// ActionRefusal is a typed, machine-readable reason an action was not run.
// It is intentionally separate from Error: callers can distinguish a safety
// decision from an execution failure without treating the refusal as success.
type ActionRefusal struct {
	Kind              string     `json:"kind"`
	Reason            string     `json:"reason"`
	Target            HealTarget `json:"target"`
	SourceCheckID     string     `json:"sourceCheckId"`
	AttemptingCheckID string     `json:"attemptingCheckId"`
	SourceActionID    string     `json:"sourceActionId"`
	SourceTimestamp   time.Time  `json:"sourceTimestamp"`
	Window            string     `json:"window"`
}

// ActionResult represents the outcome of executing a recovery action
// [REQ:HEAL-ACTION-001]
type ActionResult struct {
	ActionID  string             `json:"actionId"`
	CheckID   string             `json:"checkId"`
	Success   bool               `json:"success"`
	TimedOut  bool               `json:"timedOut,omitempty"` // True when the action exceeded its per-action timeout. Distinct from Success=false so callers can retry quickly instead of cooling down on the exponential failure backoff.
	Message   string             `json:"message"`
	Warning   string             `json:"warning,omitempty"`
	Output    string             `json:"output,omitempty"` // Command output if any
	Error     string             `json:"error,omitempty"`  // Error message if failed
	Timestamp time.Time          `json:"timestamp"`
	Duration  time.Duration      `json:"duration"`
	Elevation *elevation.Outcome `json:"elevation,omitempty"`
	Refusal   *ActionRefusal     `json:"refusal,omitempty"`
}

// HealableCheck extends Check with recovery action capabilities
// [REQ:HEAL-ACTION-001]
type HealableCheck interface {
	Check
	// RecoveryActions returns the available recovery actions for this check
	// based on the current state (from lastResult)
	RecoveryActions(lastResult *Result) []RecoveryAction
	// ExecuteAction runs the specified recovery action
	ExecuteAction(ctx context.Context, actionID string) ActionResult
}

// ContextAwareHealableCheck is implemented by checks whose recovery-action
// discovery performs host probes. Callers should prefer this seam so those
// probes inherit the request/tick context instead of creating an unbounded
// root context.
type ContextAwareHealableCheck interface {
	HealableCheck
	RecoveryActionsWithContext(ctx context.Context, lastResult *Result) []RecoveryAction
}

// OperatorDecisionCheck marks a check whose remediation path is an operator
// decision, not a scripted recovery action. It deliberately exposes no action:
// a coverage reading that only counts RecoveryActions would otherwise report a
// decision-capable finding as unreachable.
type OperatorDecisionCheck interface {
	Check
	HasOperatorDecisionPath() bool
}

// ConfigProvider provides check configuration for the registry.
// This interface decouples the registry from the userconfig package.
// [REQ:CONFIG-CHECK-001]
type ConfigProvider interface {
	// IsCheckEnabled returns whether a check should run
	IsCheckEnabled(checkID string) bool
	// IsAutoHealEnabled returns whether auto-healing is enabled for a check
	IsAutoHealEnabled(checkID string) bool
	// GetAutoHealOn returns when auto-heal should trigger for this check.
	// Valid values: "critical", "critical+signature", "warning+critical".
	GetAutoHealOn(checkID string) string
}

// PollConfig configures the polling behavior for recovery verification.
type PollConfig struct {
	// Timeout is the maximum time to wait for the check to pass.
	Timeout time.Duration
	// Interval is the time between polling attempts.
	Interval time.Duration
	// InitialDelay is the time to wait before the first poll (allows service to start).
	InitialDelay time.Duration
}

// DefaultPollConfig returns sensible defaults for recovery verification polling.
func DefaultPollConfig() PollConfig {
	return PollConfig{
		Timeout:      30 * time.Second,
		Interval:     2 * time.Second,
		InitialDelay: 1 * time.Second,
	}
}

// PollResult contains the outcome of a polling operation.
type PollResult struct {
	Success     bool
	FinalResult *Result
	Attempts    int
	Elapsed     time.Duration
}

// PollForSuccess repeatedly runs a check until it passes or times out.
// This is used by recovery actions to verify that a fix actually worked.
// [REQ:HEAL-ACTION-001]
func PollForSuccess(ctx context.Context, check Check, config PollConfig) PollResult {
	return PollForResult(ctx, check, config, func(result Result) bool { return result.Status == StatusOK })
}

// PollForResult repeatedly runs a check until the caller's typed acceptance
// predicate is satisfied or the timeout expires. This supports domains where
// a warning can still mean the recovery objective succeeded (for example, a
// resource that is serving while a non-serving companion is degraded).
func PollForResult(ctx context.Context, check Check, config PollConfig, accept func(Result) bool) PollResult {
	start := time.Now()
	attempts := 0

	// Initial delay to let the service start
	if config.InitialDelay > 0 {
		select {
		case <-ctx.Done():
			return PollResult{
				Success:  false,
				Elapsed:  time.Since(start),
				Attempts: attempts,
			}
		case <-time.After(config.InitialDelay):
		}
	}

	// Create deadline for polling
	deadline := time.Now().Add(config.Timeout)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return PollResult{
				Success:  false,
				Elapsed:  time.Since(start),
				Attempts: attempts,
			}
		default:
		}

		attempts++
		result := check.Run(ctx)

		if accept(result) {
			return PollResult{
				Success:     true,
				FinalResult: &result,
				Attempts:    attempts,
				Elapsed:     time.Since(start),
			}
		}

		// Wait before next attempt, but respect deadline
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return PollResult{
				Success:     false,
				FinalResult: &result,
				Attempts:    attempts,
				Elapsed:     time.Since(start),
			}
		}

		waitTime := config.Interval
		if waitTime > remaining {
			waitTime = remaining
		}

		select {
		case <-ctx.Done():
			return PollResult{
				Success:     false,
				FinalResult: &result,
				Elapsed:     time.Since(start),
				Attempts:    attempts,
			}
		case <-time.After(waitTime):
		}
	}

	// Final attempt at deadline
	attempts++
	result := check.Run(ctx)
	return PollResult{
		Success:     accept(result),
		FinalResult: &result,
		Attempts:    attempts,
		Elapsed:     time.Since(start),
	}
}
