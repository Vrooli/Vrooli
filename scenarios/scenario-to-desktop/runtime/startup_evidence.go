package bundleruntime

import (
	"errors"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/diagnostics"
)

// launchStageError tags a pre-start error with the owner step that failed.
// Error text stays unchanged for callers and logs; evidence uses the tag.
type launchStageError struct {
	stage     diagnostics.Stage
	operation string
	err       error
}

func (e *launchStageError) Error() string { return e.err.Error() }

func (e *launchStageError) Unwrap() error { return e.err }

func atLaunchStage(stage diagnostics.Stage, operation string, err error) error {
	if err == nil {
		return nil
	}
	return &launchStageError{stage: stage, operation: operation, err: err}
}

func launchStage(err error) (diagnostics.Stage, string) {
	var staged *launchStageError
	if errors.As(err, &staged) {
		return staged.stage, staged.operation
	}
	return diagnostics.StagePrepare, "start_service"
}

func (s *Supervisor) newFailure(serviceID string, stage diagnostics.Stage, operation string, err error, exitCode *int) diagnostics.Failure {
	failure := diagnostics.Classify(serviceID, stage, operation, err, exitCode)
	if s.clock != nil {
		failure.ObservedAt = s.clock.Now().UTC()
	} else {
		failure.ObservedAt = time.Now().UTC()
	}
	return failure
}

func (s *Supervisor) recordFailure(failure diagnostics.Failure) {
	if s.fs == nil || s.appData == "" {
		return
	}
	s.evidenceMu.Lock()
	defer s.evidenceMu.Unlock()
	_ = diagnostics.Record(s.fs, s.appData, failure)
}

// recordRuntimeFailure makes an early runtime.Start failure durable even when
// the desktop shell no longer has a live stderr pipe.
func (s *Supervisor) recordRuntimeFailure(operation string, err error) {
	failure := s.newFailure("", diagnostics.StageRuntimeStart, operation, err, nil)
	s.recordFailure(failure)
	if s.telemetry != nil {
		fields := failureEvidenceFields(failure)
		fields["operation"] = operation
		_ = s.telemetry.Record("runtime_start_failed", fields)
	}
}

func failureEvidenceFields(failure diagnostics.Failure) map[string]interface{} {
	fields := map[string]interface{}{
		"stage":  string(failure.Stage),
		"reason": string(failure.Reason),
	}
	if failure.Operation != "" {
		fields["operation"] = failure.Operation
	}
	if failure.ExitCode != nil {
		fields["exit_code"] = *failure.ExitCode
	}
	return fields
}
