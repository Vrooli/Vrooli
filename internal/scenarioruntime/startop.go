package scenarioruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	startopParameterA = 0.50
	startopParameterB = 0.90
	startopParameterC = 1000
)

// Start-operation records (scenario-lifecycle-start-wait-contract plan,
// Phase 3). A lifecycle operation is the durable, cross-process view of one
// in-flight `vrooli scenario start|restart|stop`: who is running it, which step it
// is on, and how it ended. It is DERIVED state — progress only, never
// authority. Health and port authority stay on runtime_instances /
// runtime_port_claims; readers treat a dead-initiator record as noise
// (abandoned), never as a reason to refuse a start.

// StartOperationStatus is the stable outcome vocabulary stored for one
// durable lifecycle operation. It intentionally has string wire values for
// SQLite, JSON, and protobuf compatibility.
type StartOperationStatus string

const (
	StartOperationStatusRunning   StartOperationStatus = "running"
	StartOperationStatusSucceeded StartOperationStatus = "succeeded"
	StartOperationStatusFailed    StartOperationStatus = "failed"
	// StartOperationStatusAbandoned marks a record whose initiator died (or
	// was superseded by a newer start) before reaching a terminal state.
	StartOperationStatusAbandoned StartOperationStatus = "abandoned"

	// StartOperationKeepTerminal bounds terminal record history per
	// (scenario, variant); older terminal records are pruned on begin.
	StartOperationKeepTerminal = 5
	// PhaseDurationKeep bounds the per-(scenario, variant, phase) duration
	// history used for ETA estimates (last-N smoothed).
	PhaseDurationKeep = 10
	// InitiatorTextLimit bounds each recorded provenance string. Command lines
	// are attacker- and agent-shaped input that can run to kilobytes; the
	// leading portion identifies the caller, and the record is forensics, not
	// a transcript.
	InitiatorTextLimit = 512
)

// truncateInitiatorText bounds one provenance string, marking any cut so a
// reader never mistakes a truncated command for the whole one.
func truncateInitiatorText(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= InitiatorTextLimit {
		return value
	}
	return value[:InitiatorTextLimit] + "…(truncated)"
}

// Step states within a start operation.
const (
	StartStepRuntimeIdentity = "runtime_identity"
	StartStepRunning         = "running"
	StartStepDone            = "done"
	StartStepFailed          = "failed"
)

// StartOperationStep is one recorded step of a start operation, serialized
// into the record's steps_json in execution order.
type StartOperationStep struct {
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	StartedAt time.Time         `json:"started_at"`
	EndedAt   *time.Time        `json:"ended_at,omitempty"`
	Evidence  map[string]string `json:"evidence,omitempty"`
}

// StartOperation is the durable record of one top-level lifecycle invocation.
// The type and repository retain their historical Start-prefixed names for
// persisted and API compatibility; Operation distinguishes start, restart and
// stop without a schema change.
type StartOperation struct {
	OperationID string
	// FenceOperationID links this start attempt to the provider's independent
	// maintenance-fence identity. The start-attempt ID remains unique and
	// immutable; a later retry may reuse this fence ID after a replacement
	// failed, without reusing or mutating the old attempt record.
	FenceOperationID string
	Scenario         string
	Variant          string
	Operation        string // start|restart
	Status           StartOperationStatus
	Verdict          string // health verdict on success (healthy|degraded|running)
	Error            string // failure message on failed
	// InitiatorPID is the orchestrating CLI process. Its liveness is the
	// staleness signal: a running record with a dead initiator is abandoned.
	InitiatorPID *int
	// The remaining initiator fields are provenance, not signal: they answer
	// "who started this?" after the initiating process is gone. A PID alone
	// cannot — it is stale within seconds on a host where short-lived CLIs
	// start work constantly, and PIDs are reused. Argv says what ran,
	// ParentArgv says who ran it, and Scope says where it belonged (on Linux
	// the cgroup, which outlives the process and names the pane, service, or
	// session). All are best-effort and may be empty.
	InitiatorArgv       string
	InitiatorParentPID  *int
	InitiatorParentArgv string
	InitiatorScope      string
	StartedAt           time.Time
	UpdatedAt           time.Time
	FinishedAt          *time.Time
	CurrentStep         string
	DependencyCurrent   string
	DependencyIndex     int
	DependencyTotal     int
	StepsJSON           string
}

// Steps decodes the recorded step list ([] on empty/corrupt JSON — the
// record is best-effort progress, not authority).
func (o StartOperation) Steps() []StartOperationStep {
	if strings.TrimSpace(o.StepsJSON) == "" {
		return nil
	}
	var steps []StartOperationStep
	if err := json.Unmarshal([]byte(o.StepsJSON), &steps); err != nil {
		return nil
	}
	return steps
}

// WithSteps encodes steps onto the record.
func (o *StartOperation) WithSteps(steps []StartOperationStep) {
	if len(steps) == 0 {
		o.StepsJSON = ""
		return
	}
	data, err := json.Marshal(steps)
	if err != nil {
		return
	}
	o.StepsJSON = string(data)
}

// IsTerminal reports whether the operation reached a final state.
func (o StartOperation) IsTerminal() bool {
	switch o.Status {
	case StartOperationStatusSucceeded, StartOperationStatusFailed, StartOperationStatusAbandoned:
		return true
	}
	return false
}

// finish applies a terminal transition to a running operation. Callers retain
// current-step and dependency evidence so the terminal record still explains
// where the operation ended.
func (o *StartOperation) finish(status StartOperationStatus, verdict, reason string, at time.Time) error {
	if o == nil || o.Status != StartOperationStatusRunning {
		return ErrNotFound
	}
	switch status {
	case StartOperationStatusSucceeded, StartOperationStatusFailed, StartOperationStatusAbandoned:
	default:
		return fmt.Errorf("finish start operation: status %q is not terminal", status)
	}
	at = at.UTC()
	o.Status = status
	o.Verdict = verdict
	o.Error = reason
	o.UpdatedAt = at
	o.FinishedAt = &at
	return nil
}

// abandon applies the durable abandoned transition and seals in-flight step
// evidence. The store persists the entire value in the same transaction as
// the terminal status so late progress writes cannot resurrect it.
func (o *StartOperation) abandon(reason string, at time.Time) error {
	if err := o.finish(StartOperationStatusAbandoned, o.Verdict, reason, at); err != nil {
		return err
	}
	o.WithSteps(abandonedOperationSteps(o.StepsJSON, o.CurrentStep, at))
	return nil
}

const (
	startOperationEvidenceStageKey    = "stage"
	startOperationEvidenceCategoryKey = "category"
	startOperationFailureAbandoned    = "abandoned"
)

// abandonedOperationSteps seals any in-flight step with stable failure
// evidence. Corrupt historical progress is tolerated because the operation
// outcome is authoritative and must still be recorded.
func abandonedOperationSteps(stepsJSON, currentStep string, at time.Time) []StartOperationStep {
	var steps []StartOperationStep
	if strings.TrimSpace(stepsJSON) != "" {
		_ = json.Unmarshal([]byte(stepsJSON), &steps)
	}
	stage := abandonedOperationFailureStage(currentStep)
	ended := at.UTC()
	foundRunning := false
	for i := range steps {
		if steps[i].Status != StartStepRunning {
			continue
		}
		foundRunning = true
		steps[i].Status = StartStepFailed
		steps[i].EndedAt = &ended
		if steps[i].Evidence == nil {
			steps[i].Evidence = make(map[string]string, 2)
		}
		steps[i].Evidence[startOperationEvidenceStageKey] = stage
		steps[i].Evidence[startOperationEvidenceCategoryKey] = startOperationFailureAbandoned
	}
	if foundRunning {
		return steps
	}
	name := currentStep
	if name == "" {
		name = "preparation"
	}
	return append(steps, StartOperationStep{
		Name: name, Status: StartStepFailed, StartedAt: ended, EndedAt: &ended,
		Evidence: map[string]string{
			startOperationEvidenceStageKey:    stage,
			startOperationEvidenceCategoryKey: startOperationFailureAbandoned,
		},
	})
}

func abandonedOperationFailureStage(currentStep string) string {
	switch currentStep {
	case "stop":
		return "cleanup_runtime"
	case "runtime_identity", "dependencies", "setup", "develop", "health", "provider_fence":
		return currentStep
	default:
		return "preparation"
	}
}

// StartOperationRepository persists lifecycle-operation records and the
// per-phase duration history behind ETA estimates.
type StartOperationRepository interface {
	// BeginStartOperation inserts a new running record, marks any prior
	// running records for the same (scenario, variant) abandoned (superseded),
	// and prunes terminal history beyond StartOperationKeepTerminal.
	BeginStartOperation(ctx context.Context, op StartOperation) (StartOperation, error)
	// SetStartOperationFenceOperationID links a live attempt to its independent
	// provider maintenance fence before the lifecycle crosses a stop boundary.
	// The link is write-once and terminal attempts are immutable.
	SetStartOperationFenceOperationID(ctx context.Context, operationID, fenceOperationID string) error
	// UpdateStartOperation overwrites the mutable fields of a still-RUNNING
	// record by id. Terminal records are immutable: once a record is
	// abandoned (signal handler, supersede) or finished, a late in-flight
	// flush cannot resurrect it — the update affects zero rows and returns
	// ErrNotFound. The lifecycle is the single writer for a running
	// operation (it holds the scenario lock), so last-write-wins is safe
	// while running.
	UpdateStartOperation(ctx context.Context, op StartOperation) (StartOperation, error)
	// GetLatestStartOperation returns the most recently started record for
	// the instance, ErrNotFound when none exists.
	GetLatestStartOperation(ctx context.Context, scenario, variant string) (StartOperation, error)
	// GetStartOperation reads one exact admitted attempt for an attached waiter.
	GetStartOperation(ctx context.Context, operationID string) (StartOperation, error)
	// GetStartOperationFenceRecoveryOwner returns the newest linked terminal
	// attempt only when it failed or was abandoned. Unlinked preparation
	// failures must not erase the durable owner of an already closed fence.
	GetStartOperationFenceRecoveryOwner(ctx context.Context, scenario, variant string) (StartOperation, error)
	// GetStartOperationFenceOwner finds the exact attempt linked to one provider
	// fence. Callers must still verify terminal state and scenario identity.
	GetStartOperationFenceOwner(ctx context.Context, scenario, variant, fenceOperationID string) (StartOperation, error)
	// MarkStartOperationAbandoned transitions a running record to abandoned
	// (dead initiator or explicit Ctrl-C handoff).
	MarkStartOperationAbandoned(ctx context.Context, operationID string, reason string) (StartOperation, error)
	// RecordPhaseDuration appends one successful phase duration and prunes
	// history beyond PhaseDurationKeep.
	RecordPhaseDuration(ctx context.Context, scenario, variant, phase string, duration time.Duration) error
	// PhaseDurationEstimates returns the smoothed (mean of last-N) duration
	// per phase for the instance. Phases with no history are absent — the
	// caller renders "unknown", never a fabricated number.
	PhaseDurationEstimates(ctx context.Context, scenario, variant string) (map[string]time.Duration, error)
	// StartTimingSummaries returns step timing aggregates over retained terminal
	// start-operation records. An empty scenario includes both per-scenario and
	// fleet rows; a named scenario only includes that scenario.
	StartTimingSummaries(ctx context.Context, scenario string) ([]StartTimingSummary, error)
}

// StartTimingSummary is the typed read model behind `vrooli scenario
// timings`. Durations are milliseconds so the JSON surface remains stable and
// easy for non-Go consumers to decode.
type StartTimingSummary struct {
	Scenario  string  `json:"scenario"`
	Operation string  `json:"operation"`
	Step      string  `json:"step"`
	Count     int     `json:"count"`
	MeanMS    float64 `json:"mean_ms"`
	P50MS     float64 `json:"p50_ms"`
	P90MS     float64 `json:"p90_ms"`
	TotalMS   float64 `json:"total_ms"`
	Share     float64 `json:"share"`
}
