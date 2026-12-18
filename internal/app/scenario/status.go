package scenarioapp

import (
	"time"

	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/process"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func scenarioStatus(detail orchestrator.Detail) (string, string, *time.Time) {
	status := detail.Details.Status
	if detail.StartOperation != nil && detail.StartOperation.Status == scenarioruntime.StartOperationStatusFailed {
		switch detail.StartOperation.Operation {
		case "", scenarioruntime.LifecycleOperationStart: // Empty is the persisted pre-operation compatibility case.
			return "start-failed", detail.StartOperation.Error, detail.StartOperation.FinishedAt
		case scenarioruntime.LifecycleOperationRestart:
			return "restart-failed", "", nil
		case scenarioruntime.LifecycleOperationStop:
			return "stop-failed", "", nil
		default:
			return "operation-failed", "", nil
		}
	}
	return status, "", nil
}

// NextActionKind is the closed, non-mutating recommendation vocabulary for
// scenario status. It describes the safest supported next operation from the
// durable operation record and observed runtime facts; it never executes it.
type NextActionKind string

const (
	NextActionObserve   NextActionKind = "observe"
	NextActionWait      NextActionKind = "wait"
	NextActionStart     NextActionKind = "start"
	NextActionRetry     NextActionKind = "retry"
	NextActionRetryStop NextActionKind = "retry_stop"
	NextActionUnknown   NextActionKind = "unknown"
)

// NextActionReason is a stable machine-readable explanation for NextAction.
type NextActionReason string

const (
	NextActionReasonHealthyRunning      NextActionReason = "healthy_running"
	NextActionReasonRunningNoHealth     NextActionReason = "running_without_health_check"
	NextActionReasonOperationInProgress NextActionReason = "operation_in_progress"
	NextActionReasonStartFailed         NextActionReason = "start_operation_failed"
	NextActionReasonStartAbandoned      NextActionReason = "start_operation_abandoned"
	NextActionReasonScenarioStopped     NextActionReason = "scenario_stopped"
	NextActionReasonStopFailed          NextActionReason = "stop_operation_failed"
	NextActionReasonStopAbandoned       NextActionReason = "stop_operation_abandoned"
	NextActionReasonRuntimeUnhealthy    NextActionReason = "runtime_health_unhealthy"
	NextActionReasonHealthUncertain     NextActionReason = "runtime_health_uncertain"
	NextActionReasonRuntimeUncertain    NextActionReason = "runtime_state_uncertain"
	NextActionReasonOperationUnknown    NextActionReason = "operation_kind_unknown"
)

type NextAction struct {
	Kind        NextActionKind   `json:"kind"`
	ReasonCode  NextActionReason `json:"reason_code"`
	OperationID string           `json:"operation_id,omitempty"`
}

func projectNextAction(detail orchestrator.Detail) NextAction {
	op := detail.StartOperation
	if op != nil {
		switch op.Status {
		case scenarioruntime.StartOperationStatusRunning:
			return NextAction{Kind: NextActionWait, ReasonCode: NextActionReasonOperationInProgress, OperationID: op.OperationID}
		case scenarioruntime.StartOperationStatusFailed, scenarioruntime.StartOperationStatusAbandoned:
			reason := NextActionReasonOperationUnknown
			if op.Operation == "" || op.Operation == scenarioruntime.LifecycleOperationStart || op.Operation == scenarioruntime.LifecycleOperationRestart {
				if op.Status == scenarioruntime.StartOperationStatusFailed {
					reason = NextActionReasonStartFailed
					return NextAction{Kind: NextActionRetry, ReasonCode: reason, OperationID: op.OperationID}
				}
				reason = NextActionReasonStartAbandoned
				return NextAction{Kind: NextActionRetry, ReasonCode: reason, OperationID: op.OperationID}
			}
			if op.Operation == scenarioruntime.LifecycleOperationStop {
				if op.Status == scenarioruntime.StartOperationStatusFailed {
					reason = NextActionReasonStopFailed
				} else {
					reason = NextActionReasonStopAbandoned
				}
				return NextAction{Kind: NextActionRetryStop, ReasonCode: reason, OperationID: op.OperationID}
			}
			return NextAction{Kind: NextActionUnknown, ReasonCode: reason, OperationID: op.OperationID}
		case scenarioruntime.StartOperationStatusSucceeded:
			// A terminal successful operation is interpreted together with the
			// observed runtime state below.
		default:
			return NextAction{Kind: NextActionUnknown, ReasonCode: NextActionReasonOperationUnknown, OperationID: op.OperationID}
		}
	}

	switch detail.Details.Status {
	case scenarioruntime.StatusRunning:
		switch detail.Details.Health {
		case scenarioruntime.HealthStatusHealthy:
			return NextAction{Kind: NextActionObserve, ReasonCode: NextActionReasonHealthyRunning}
		case scenarioruntime.HealthStatusNotConfigured, "":
			return NextAction{Kind: NextActionObserve, ReasonCode: NextActionReasonRunningNoHealth}
		case scenarioruntime.HealthStatusUnhealthy, scenarioruntime.HealthStatusDegraded:
			return NextAction{Kind: NextActionUnknown, ReasonCode: NextActionReasonRuntimeUnhealthy}
		default:
			return NextAction{Kind: NextActionUnknown, ReasonCode: NextActionReasonHealthUncertain}
		}
	case scenarioruntime.StatusStopped:
		return NextAction{Kind: NextActionStart, ReasonCode: NextActionReasonScenarioStopped}
	default:
		return NextAction{Kind: NextActionUnknown, ReasonCode: NextActionReasonRuntimeUncertain}
	}
}

type StatusItemOutput struct {
	Name                      string           `json:"name"`
	DisplayName               string           `json:"display_name,omitempty"`
	Description               string           `json:"description,omitempty"`
	Tags                      []string         `json:"tags"`
	Status                    string           `json:"status"`
	Processes                 int              `json:"processes"`
	Runtime                   string           `json:"runtime"`
	StartedAt                 *time.Time       `json:"started_at,omitempty"`
	Ports                     map[string]int   `json:"ports"`
	PortBindings              []ListPortOutput `json:"port_bindings,omitempty"`
	Health                    any              `json:"health_status"`
	HealthError               string           `json:"health_error,omitempty"`
	BuildIdentity             string           `json:"build_identity,omitempty"`
	RuntimeReleaseID          string           `json:"runtime_release_id,omitempty"`
	RuntimeReleaseOperationID string           `json:"runtime_release_operation_id,omitempty"`
	StartOperationID          string           `json:"start_operation_id,omitempty"`
	// StartOperation is the latest lifecycle operation record (in-flight
	// progress with ETA + recommended_next_check_seconds, or the last
	// terminal outcome); nil when never started or the registry is
	// unavailable. Populated on single-scenario status only.
	StartOperation     *lifecycle.StartOperationView `json:"start_operation,omitempty"`
	NextAction         NextAction                    `json:"next_action"`
	StartFailureReason string                        `json:"start_failure_reason,omitempty"`
	StartFailedAt      *time.Time                    `json:"start_failed_at,omitempty"`
}

func BuildStatusItem(item scenariomodel.Scenario, runtime process.ScenarioRuntime) StatusItemOutput {
	return BuildStatusDetail(orchestrator.Detail{
		Scenario: item,
		Runtime:  runtime,
		Details:  scenariomodel.DescribeRuntime(item.Manifest, runtime),
	})
}

func BuildStatusDetail(detail orchestrator.Detail) StatusItemOutput {
	health := any(nil)
	if detail.Details.Health != "" {
		health = detail.Details.Health
	}
	status, startFailureReason, startFailedAt := scenarioStatus(detail)
	healthError := detail.Details.HealthError
	if status == "start-failed" {
		// A failed start is materially different from a scenario that is simply
		// stopped/off. The operation record is the durable source of the failure
		// reason; the runtime record remains failed for lifecycle ownership and
		// cleanup semantics.
		status = "start-failed"
		if healthError == "" {
			healthError = detail.StartOperation.Error
		}
	}
	return StatusItemOutput{
		Name:                      detail.Scenario.Slug,
		DisplayName:               detail.Scenario.Manifest.Service.DisplayName,
		Description:               detail.Scenario.Manifest.Service.Description,
		Tags:                      CopyStrings(detail.Scenario.Manifest.Service.Tags),
		Status:                    status,
		Processes:                 detail.Details.Processes,
		Runtime:                   detail.Details.Runtime,
		StartedAt:                 detail.Details.StartedAt,
		Ports:                     CopyIntMap(detail.Details.Ports),
		PortBindings:              RuntimePortOutputs(detail.Details.PortBindings),
		Health:                    health,
		HealthError:               healthError,
		BuildIdentity:             detail.Details.BuildIdentity,
		RuntimeReleaseID:          detail.Details.RuntimeReleaseID,
		RuntimeReleaseOperationID: detail.Details.RuntimeReleaseOperationID,
		StartOperationID:          detail.Details.StartOperationID,
		StartOperation:            detail.StartOperation,
		NextAction:                projectNextAction(detail),
		// The single-status surface uses health_error for the same reason; the
		// explicit list fields below keep the list projection machine-readable.
		StartFailureReason: startFailureReason,
		StartFailedAt:      startFailedAt,
	}
}
