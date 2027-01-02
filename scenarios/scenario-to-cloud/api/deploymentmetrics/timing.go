// Package deploymentmetrics derives the deployment performance measures
// (total deployment time and total downtime) from durable operation facts.
//
// The analytical source of truth is the durable operation record: the
// cloud_operations row carries created_at / terminal_at and the committed
// per-step receipts (workload.stop, workload.start). Nothing here is computed
// from ambient wall-clock reads or in-memory progress events — every value is
// a deterministic fold over the persisted record, so a re-read reproduces the
// same answer.
//
// A timing is honest about what it does not know: a first deploy has no
// predecessor to take out of service, so its downtime is *unknown*, not zero;
// a config-only update that never stops the workload has a measured downtime
// of zero. Unknown and zero are distinct states and never collapsed.
package deploymentmetrics

import (
	"encoding/json"
	"time"

	"scenario-to-cloud/domain"
)

// Step ids of the actions the timing fold reads. These mirror the execplan op
// vocabulary; they are re-stated here so the metrics package depends only on
// the durable record shape, not on the plan compiler.
const (
	StepWorkloadStop  = "workload.stop"
	StepWorkloadStart = "workload.start"
)

// Downtime is the [workload stop, new release serving) window of one
// deployment run. Measured is false when the window is genuinely unknown
// (first deploy, or a run that stopped the workload without restarting it);
// Ms is nil in that case. A measured zero (Ms==0) means the run never took the
// workload out of service.
type Downtime struct {
	Measured bool   `json:"measured"`
	Ms       *int64 `json:"ms,omitempty"`
	StartAt  string `json:"start_at,omitempty"`
	EndAt    string `json:"end_at,omitempty"`
	// Reason explains an unmeasured downtime, or why a measured one is zero.
	Reason string `json:"reason,omitempty"`
}

// Timing is the derived performance of one deployment operation.
type Timing struct {
	OperationID  string `json:"operation_id"`
	DeploymentID string `json:"deployment_id"`
	// Scope is the admitted plan scope (full|install|runtime|start|retire|stop).
	Scope string `json:"scope,omitempty"`
	// Outcome is the terminal operation state, or the current state when the
	// operation has not finished.
	Outcome string `json:"outcome"`
	// StartedAt is the operation admission time (RFC3339Nano).
	StartedAt string `json:"started_at"`
	// CompletedAt is the terminal time; empty while the operation is running.
	CompletedAt string `json:"completed_at,omitempty"`
	// DurationMs is the total deployment time; nil until the operation is
	// terminal.
	DurationMs *int64   `json:"duration_ms,omitempty"`
	Downtime   Downtime `json:"downtime"`
}

// Terminal reports whether the run has finished and therefore has a total
// duration.
func (t Timing) Terminal() bool { return t.DurationMs != nil }

// Reasons a downtime window is unmeasured or zero. They are stable strings so
// they can be asserted on and surfaced.
const (
	ReasonFirstDeploy      = "no workload.stop step ran (first deploy or non-runtime scope); no predecessor was taken out of service"
	ReasonNoSwap           = "workload.stop reported the predecessor was not serving; no downtime window"
	ReasonStopNotRestarted = "workload was stopped but no successful workload.start receipt exists in this run"
	ReasonStopNotCompleted = "workload.stop did not succeed; the downtime window did not open"
)

// Derive folds one durable operation record into a Timing. It reads only
// persisted fields (created_at, terminal_at/updated_at, committed step
// receipts, the admitted plan scope) and never consults the clock.
func Derive(op *domain.CloudOperation) Timing {
	if op == nil {
		return Timing{}
	}
	t := Timing{
		OperationID:  op.ID,
		DeploymentID: op.DeploymentID,
		Scope:        planScope(op),
		Outcome:      string(op.State),
		StartedAt:    op.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	if completed, ok := terminalTime(op); ok {
		t.CompletedAt = completed.UTC().Format(time.RFC3339Nano)
		ms := completed.Sub(op.CreatedAt).Milliseconds()
		if ms < 0 {
			ms = 0
		}
		t.DurationMs = &ms
	}
	t.Downtime = deriveDowntime(op)
	return t
}

// terminalTime returns the operation's completion instant when it is terminal.
// terminal_at is authoritative; updated_at is the fallback for rows written
// before terminal_at existed.
func terminalTime(op *domain.CloudOperation) (time.Time, bool) {
	if !op.State.IsTerminal() {
		return time.Time{}, false
	}
	if op.TerminalAt != nil {
		return *op.TerminalAt, true
	}
	if !op.UpdatedAt.IsZero() {
		return op.UpdatedAt, true
	}
	return time.Time{}, false
}

// planScope reads the admitted plan's scope without importing the plan
// compiler. An unreadable plan yields an empty scope.
func planScope(op *domain.CloudOperation) string {
	if len(op.Plan) == 0 || string(op.Plan) == "null" {
		return ""
	}
	var plan struct {
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal(op.Plan, &plan); err != nil {
		return ""
	}
	return plan.Scope
}

// deriveDowntime folds the workload stop/start receipts into the downtime
// window. See the Downtime doc for the measured/zero/unknown contract.
func deriveDowntime(op *domain.CloudOperation) Downtime {
	stop, hasStop := op.Receipt(StepWorkloadStop)
	if !hasStop {
		return Downtime{Measured: false, Reason: ReasonFirstDeploy}
	}
	switch stop.Outcome {
	case domain.StepUnchanged, domain.StepSkipped:
		zero := int64(0)
		return Downtime{Measured: true, Ms: &zero, Reason: ReasonNoSwap}
	case domain.StepSucceeded:
		// fall through to the restart check below
	default:
		return Downtime{Measured: false, Reason: ReasonStopNotCompleted}
	}

	stopAt, ok := receiptTime(stop)
	if !ok {
		return Downtime{Measured: false, Reason: ReasonStopNotCompleted}
	}
	start, hasStart := op.Receipt(StepWorkloadStart)
	if !hasStart || start.Outcome != domain.StepSucceeded {
		return Downtime{
			Measured: false,
			StartAt:  stopAt.UTC().Format(time.RFC3339Nano),
			Reason:   ReasonStopNotRestarted,
		}
	}
	startAt, ok := receiptTime(start)
	if !ok {
		return Downtime{
			Measured: false,
			StartAt:  stopAt.UTC().Format(time.RFC3339Nano),
			Reason:   ReasonStopNotRestarted,
		}
	}
	ms := startAt.Sub(stopAt).Milliseconds()
	if ms < 0 {
		ms = 0
	}
	return Downtime{
		Measured: true,
		Ms:       &ms,
		StartAt:  stopAt.UTC().Format(time.RFC3339Nano),
		EndAt:    startAt.UTC().Format(time.RFC3339Nano),
	}
}

// receiptTime resolves a receipt's completion instant, falling back to its
// start when completion was not recorded.
func receiptTime(r *domain.StepReceipt) (time.Time, bool) {
	for _, raw := range []string{r.CompletedAt, r.StartedAt} {
		if raw == "" {
			continue
		}
		if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return ts, true
		}
		if ts, err := time.Parse(time.RFC3339, raw); err == nil {
			return ts, true
		}
	}
	return time.Time{}, false
}
