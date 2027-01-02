package control

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// A step owns its receipt, evidence and readback across attempts. Only
// observation routes marked Retry in the catalog can take another attempt.
type flowStep struct {
	*flowRun
	operation         context.Context
	step              Step
	op                strategy.NativeOperation
	chapter           Chapter
	causationID       string
	redactionVerified bool
}

func (e *flowStep) run(request, runctx context.Context) {
	e.operation = runctx
	if err := runctx.Err(); err != nil {
		e.result.Disposition, e.chapter.Disposition = "cancelled", "cancelled"
		e.chapter.Message = "flow stopped: " + err.Error()
		return
	}
	if e.flow.SuppressActuation {
		if !e.op.Preview {
			e.chapter.Message = "actuation suppressed"
			e.outcome().DispatchStatus = "not_applicable"
			return
		}
		e.step.IdempotencyKey = ""
	}
	if e.step.TimeoutMS <= 0 {
		e.step.TimeoutMS = 30000
	}
	key := strings.TrimSpace(e.step.IdempotencyKey)
	if key != "" {
		claimed, err := e.claim(request, key)
		if err != nil {
			e.result.Disposition, e.chapter.Disposition = "failed", "failed"
			e.chapter.Message, e.chapter.FailureClass = err.Error(), classifyFlowFailure(err)
			return
		}
		if !claimed {
			return
		}
	}
	e.causationID = uuid.NewString()
	start := len(e.result.Evidence)
	ctx, cancel := context.WithTimeout(runctx, time.Duration(e.step.TimeoutMS)*time.Millisecond)
	err := e.execute(ctx)
	cancel()
	if key != "" {
		outcome := "passed"
		if err != nil {
			outcome = "failed"
			if runctx.Err() != nil || e.chapter.Outcome != nil && e.chapter.Outcome.DispatchStatus == "adapter_error" {
				outcome = "unknown"
			}
		}
		if receiptErr := e.service.finishCommandReceipt(request, e.deviceID, e.flow.Transport, key, outcome); receiptErr != nil && err == nil {
			err = receiptErr
		}
	}
	if err != nil {
		err = e.diagnose(runctx, err)
	}
	outcome := e.finish(request, runctx, err)
	for _, ref := range e.result.Evidence[start:] {
		e.chapter.EvidenceIDs = append(e.chapter.EvidenceIDs, ref.ID)
	}
	e.audit(request, outcome)
}

func (e *flowStep) claim(ctx context.Context, key string) (bool, error) {
	if prior, seen := e.receipts[key]; seen {
		if prior.Kind != e.step.Kind {
			return false, fmt.Errorf("idempotency key %q was previously bound to step %q", key, prior.Kind)
		}
		e.chapter.Message = "deduplicated from step " + prior.ID
		return false, nil
	}
	e.receipts[key] = e.step
	claimed, err := e.service.claimCommandReceipt(ctx, e.deviceID, e.flow.Transport, key, e.step.Kind, e.result.RunID)
	if !claimed && err == nil {
		e.chapter.Message = "deduplicated from a prior command receipt"
	}
	return claimed, err
}

func (e *flowStep) execute(ctx context.Context) error {
	budget := e.step.RetryBudget
	if e.flow.RetryBudget > 0 && (budget == 0 || e.flow.RetryBudget < budget) {
		budget = e.flow.RetryBudget
	}
	for {
		e.chapter.Attempts++
		err := e.attempt(ctx)
		if err == nil || !e.op.Retry || e.chapter.Attempts > budget || errors.Is(err, ErrAgentRunOperationUnauthorized) {
			return err
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (e *flowStep) attempt(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	if err := e.checkRoutedLease(ctx); err != nil {
		return err
	}
	if err := e.service.checkLeaseAttachment(ctx, e.session); err != nil {
		return err
	}
	// Controller holds bind their own effect and neutral release atomically.
	if !e.flow.SuppressActuation && e.op.Route != strategy.RouteController {
		adapter, err := e.service.flowEffectStrategy(ctx, e.session, e.flow.Transport, e.adapter)
		if err != nil {
			return err
		}
		e.adapter = adapter
	}
	if e.op.Visible {
		if reader, ok := e.adapter.(strategy.StateReader); ok {
			state, err := reader.ReadState(ctx)
			if e.op.Route == strategy.RouteWebView && state.ForegroundPackage != e.step.Target {
				return errWebViewStale
			}
			if err != nil {
				return strategy.NewFailureError(strategy.FailureSurfaceUnavailable, fmt.Sprintf("visible surface unavailable: state could not be read: %v", err))
			}
			if state.ScreenState != "on" {
				return strategy.NewFailureError(strategy.FailureScreenOff, fmt.Sprintf("visible surface unavailable: screen state is %q and lock state is %q", state.ScreenState, state.LockState))
			}
			if state.LockState != "unlocked" {
				return strategy.NewFailureError(strategy.FailureDeviceLocked, fmt.Sprintf("visible surface unavailable: lock state is %q and screen state is %q", state.LockState, state.ScreenState))
			}
		}
	}
	if e.step.ObservationRequired && len(e.lastFrame) == 0 {
		return fmt.Errorf("step %q requires a prior observation", e.step.ID)
	}
	for _, condition := range e.step.Preconditions {
		if err := e.service.evaluateFlowCondition(ctx, e.adapter, condition, e.previousFrame, e.lastFrame); err != nil {
			return fmt.Errorf("precondition %q failed: %w", condition.Kind, err)
		}
	}
	perform := nativeHandlers[e.op.Route]
	if perform == nil {
		return fmt.Errorf("no handler for step %q", e.step.Kind)
	}
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	if err := perform(e, ctx); err != nil {
		return err
	}
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	return e.postconditions(ctx)
}

func (e *flowStep) postconditions(ctx context.Context) error {
	for _, condition := range e.step.Postconditions {
		kind := strings.ToLower(strings.TrimSpace(condition.Kind))
		wanted, screen := screenConditionTarget(kind)
		var err error
		if e.op.Route == strategy.RouteScreen && screen {
			err = e.observeScreen(ctx, wanted)
		} else {
			err = e.service.evaluateFlowCondition(ctx, e.adapter, condition, e.previousFrame, e.lastFrame)
			if out := e.chapter.Outcome; out != nil && (err != nil || out.PostconditionStatus != "verified") {
				out.ObservationSource, out.ObservedState = "flow-postcondition", kind
				out.ObservationStatus, out.PostconditionStatus = "matching", "verified"
				if err != nil {
					out.ObservationStatus, out.PostconditionStatus = "mismatching", "failed"
				}
			}
		}
		if err != nil {
			return fmt.Errorf("postcondition %q failed: %w", condition.Kind, err)
		}
	}
	return nil
}

func (e *flowStep) diagnose(ctx context.Context, err error) error {
	var unavailable *strategy.AvailabilityError
	if e.declaration.Capabilities[strategy.CapScreenshot].Status != strategy.StatusAvailable || ctx.Err() != nil || errors.As(err, &unavailable) || errors.Is(err, ErrAgentRunOperationUnauthorized) {
		return err
	}
	switch e.op.Route {
	case strategy.RouteSemanticAssert, strategy.RouteSemanticTarget, strategy.RouteForeground:
		diagnostic, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if authorizeAgentRunOperation(diagnostic) != nil || e.service.checkLeaseAttachment(diagnostic, e.session) != nil {
			return err
		}
		ref, captureErr := e.service.captureAssertionFailure(diagnostic, e.adapter, e.flow, e.step, e.actor)
		if captureErr != nil {
			return fmt.Errorf("%w; failure frame unavailable", err)
		}
		e.result.Evidence = append(e.result.Evidence, *ref)
	}
	return err
}

func (e *flowStep) finish(ctx, runctx context.Context, err error) string {
	if err == nil {
		return "success"
	}
	var evidenceUnavailable *strategy.EvidenceUnavailableError
	var disconnected *strategy.AvailabilityError
	if !e.result.Incomplete && errors.As(err, &evidenceUnavailable) {
		e.result.Disposition = "no_evidence"
		e.chapter.Disposition, e.chapter.Message = "unavailable", evidenceUnavailable.Reason
		return "no_evidence"
	}
	e.chapter.FailureClass = classifyFlowFailure(err)
	if failure, ok := strategy.FailureOf(err); ok {
		e.chapter.FailureCode = failure.Code
	}
	switch {
	case errors.As(err, &disconnected):
		e.result.Disposition, e.chapter.Disposition = "device_disconnected", "device_disconnected"
		e.result.Incomplete = true
		e.result.DisconnectReason, e.result.DisconnectStep = disconnected.Reason, e.step.ID
		e.chapter.Message = "device transport stopped answering: " + disconnected.Reason
		_, _ = e.service.ReleaseContext(ctx, e.session.ID)
	case runctx.Err() != nil:
		e.result.Disposition, e.chapter.Disposition = "cancelled", "cancelled"
		e.chapter.Message = "flow stopped: " + runctx.Err().Error()
	default:
		e.result.Disposition, e.chapter.Disposition = "failed", "failed"
		e.chapter.Message = err.Error()
	}
	return "failure"
}

func (e *flowStep) outcome() *OperationOutcome {
	if e.chapter.Outcome == nil {
		e.chapter.Outcome = ptrOperationOutcome(execution.NewOperationOutcome(e.step.Kind))
	}
	return e.chapter.Outcome
}

func (e *flowStep) audit(ctx context.Context, outcome string) {
	audit := Audit{EvidenceBacked: len(e.chapter.EvidenceIDs) > 0, ID: uuid.NewString(), Actor: e.actor, DeviceID: e.deviceID, Transport: e.flow.Transport, CausationID: e.causationID, LeaseID: e.session.ID, Verb: e.step.Kind, Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: e.redactionVerified, RedactionOptedOut: e.flow.AllowUnredactedCapture}
	if install := e.chapter.ArtifactInstall; install != nil {
		audit.Details = map[string]string{
			"immutable_ref":                        install.ImmutableRef,
			"artifact_checksum":                    install.ArtifactChecksum,
			"apk_checksum":                         install.APKChecksum,
			"signing_certificate_sha256":           install.SigningCertificateSHA256,
			"installed_signing_certificate_sha256": install.InstalledSigningCertificateSHA256,
			"package_name":                         install.PackageName,
			"version_name":                         install.VersionName,
			"version_code":                         strconv.FormatInt(install.VersionCode, 10),
			"installed_version_code":               strconv.FormatInt(install.InstalledVersionCode, 10),
			"install_accepted":                     strconv.FormatBool(install.InstallAccepted),
			"installed":                            strconv.FormatBool(install.Installed),
			"installed_version":                    install.InstalledVersion,
			"post_install_verified":                strconv.FormatBool(install.PostInstallVerified),
		}
	}
	e.service.journal.Append(ctx, audit)
}
