package recovery

import (
	"tunnel-manager/handlers"
	"tunnel-manager/handlers/prototime"
	"tunnel-manager/internal/recovery"

	recoveryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/recovery"
)

// stateToProto converts the internal state snapshot into the wire shape.
// Zero timestamps map to nil (the field stays unset) so the UI can show
// "never" rather than the epoch.
func stateToProto(s recovery.RecoveryState) *recoveryv1.RecoveryState {
	return &recoveryv1.RecoveryState{
		Status:           statusToProto(s.Status),
		ConsecFailures:   handlers.Int32(s.ConsecFailures),
		BackoffLevel:     handlers.Int32(s.BackoffLevel),
		FailedRecoveries: handlers.Int32(s.FailedRecovery),
		CircuitOpen:      s.CircuitIsOpen(),
		LastCheck:        prototime.OptionalTimestamp(s.LastCheck),
		LastRecovery:     prototime.OptionalTimestamp(s.LastRecovery),
		NextRetryAfter:   prototime.OptionalTimestamp(s.NextRetryAfter),
	}
}

func eventToProto(e recovery.RecoveryEvent) *recoveryv1.RecoveryEvent {
	if e.ID == "" && e.Trigger == "" {
		return nil
	}
	return &recoveryv1.RecoveryEvent{
		Id:        e.ID,
		Trigger:   e.Trigger,
		Action:    e.Action,
		Outcome:   outcomeToProto(e.Outcome),
		Details:   e.Details,
		Attempt:   handlers.Int32(e.Attempt),
		CreatedAt: prototime.OptionalTimestamp(e.CreatedAt),
	}
}

func statusToProto(s recovery.RecoveryStatus) recoveryv1.RecoveryStatus {
	switch s {
	case recovery.StatusIdle:
		return recoveryv1.RecoveryStatus_RECOVERY_STATUS_IDLE
	case recovery.StatusMonitoring:
		return recoveryv1.RecoveryStatus_RECOVERY_STATUS_MONITORING
	case recovery.StatusRecovering:
		return recoveryv1.RecoveryStatus_RECOVERY_STATUS_RECOVERING
	case recovery.StatusCircuitOpen:
		return recoveryv1.RecoveryStatus_RECOVERY_STATUS_CIRCUIT_OPEN
	default:
		return recoveryv1.RecoveryStatus_RECOVERY_STATUS_UNSPECIFIED
	}
}

func outcomeToProto(o recovery.EventOutcome) recoveryv1.EventOutcome {
	switch o {
	case recovery.OutcomeSuccess:
		return recoveryv1.EventOutcome_EVENT_OUTCOME_SUCCESS
	case recovery.OutcomeFailure:
		return recoveryv1.EventOutcome_EVENT_OUTCOME_FAILURE
	case recovery.OutcomeSkipped:
		return recoveryv1.EventOutcome_EVENT_OUTCOME_SKIPPED
	default:
		return recoveryv1.EventOutcome_EVENT_OUTCOME_UNSPECIFIED
	}
}
