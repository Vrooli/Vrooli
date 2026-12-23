// The single terminal seam for a run: apply-at-run-end, sandbox teardown,
// final phase advancement, terminal-status broadcast. This is the package's
// most-load-bearing file because it pins the contract that prevented the
// 2026-04-28 mount-leak incident:
//
//   - Authorized sandbox teardown MUST run even when the caller's ctx is cancelled.
//     Required unresolved finalization retains its sandbox for original-run recovery.
//     The teardown HTTP call uses a cancellation-detached operation-context
//     deadline (Heartbeat.TeardownTimeout), so timing out the run does not
//     orphan the fuse-overlayfs mount.
//
//   - A still-owned run advances to RunPhaseCompleted. A failed teardown
//     emits a warning without blocking phase advancement. Unavailable or
//     superseded durable ownership leaves finalization to recovery instead.
//     Cleared or expired pinned storage never falls back to primary storage.
//
//   - Finalize is idempotent. Re-entry is a no-op so callers can invoke
//     directly without races against the deferred call. Idempotency lives
//     on a flag carried by the caller (RunExecutor.finalized), not here —
//     this package is pure logic.

package phases

import (
	"context"
	"fmt"
	"time"

	"agent-manager/internal/adapters/sandbox"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/metrics"
	"agent-manager/internal/orchestration/obs"

	"github.com/google/uuid"
)

// FinalizeInput is the explicit input to Finalize.
type FinalizeInput struct {
	Deps      Deps
	Run       *domain.Run
	SandboxID *uuid.UUID
	Sandbox   sandbox.Provider
	// Event preserves a continuation's outcome even when manual review changes
	// its projected status. Empty selects the ordinary run-terminal event.
	Event domain.SandboxLifecycleEvent
}

// Finalize is the terminal seam: it advances the phase ladder to
// RunPhaseCleaningUp → RunPhaseCompleted, runs the sandbox lifecycle
// dispatcher, persists the final run state, and broadcasts terminal status.
//
// Finalize retains the operation's exact storage and identity context while
// detaching producer cancellation and deadlines. TeardownTimeout bounds cleanup.
func Finalize(parent context.Context, in FinalizeInput) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), in.Deps.Levers.Heartbeat.TeardownTimeout)
	defer cancel()
	if in.Deps.Runs != nil {
		current, err := in.Deps.Runs.Get(ctx, in.Run.ID)
		if err != nil || current == nil || current.LifecycleVersion != in.Run.LifecycleVersion {
			return // Superseded executors own neither cleanup nor projection.
		}
	}

	finalizeStart := in.Deps.Now()
	sink := finalizeSink(in.Deps)
	obs.EmitFinalizeStarted(sink, in.Run.ID, obs.FinalizeFields{
		SandboxID: in.SandboxID,
	})

	AdvancePhase(ctx, AdvancePhaseInput{
		Deps:  in.Deps,
		Run:   in.Run,
		Phase: domain.RunPhaseCleaningUp,
	})

	event := LifecycleEventForStatus(in.Run.Status)
	if in.Event != "" {
		event = in.Event
	}
	action := ApplySandboxLifecycle(ctx, ApplySandboxLifecycleInput{
		Deps:      in.Deps,
		Run:       in.Run,
		SandboxID: in.SandboxID,
		Sandbox:   in.Sandbox,
		Event:     event,
		Reason:    "finalize",
	})

	AdvancePhase(ctx, AdvancePhaseInput{
		Deps:  in.Deps,
		Run:   in.Run,
		Phase: domain.RunPhaseCompleted,
	})

	if in.Deps.Runs != nil {
		if err := in.Deps.Runs.Update(ctx, in.Run); err != nil {
			EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn",
				"failed to persist final run state: "+err.Error())
			return
		}
	}
	// A managed launch may be admitted for one turn with the loop off.
	// Close its observed session after persistence, including on recovery.
	// Engine turns own their own stop across invocation boundaries.
	if in.Run.Status == domain.RunStatusComplete && in.Run.EngineGoalLifecycle == nil && !IsEngineGoalTurn(ctx) &&
		ActiveResearchSession(ctx, in.Deps.Events, in.Run) {
		EmitEngineGoalStop(ctx, in.Deps, in.Run.ID, in.Run.ResolvedConfig.Until, 0, "goal_loop_disabled")
	}
	if in.Deps.Broadcaster != nil {
		in.Deps.Broadcaster.BroadcastRunStatus(ctx, in.Run)
	}

	obs.EmitFinalizeCompleted(sink, in.Run.ID, obs.FinalizeFields{
		SandboxID: in.SandboxID,
		Action:    action,
	}, time.Since(finalizeStart))
}

// finalizeSink converts the phase Deps into the obs.Sink shape used by
// the lifecycle helpers. Falls back to nil — obs helpers tolerate it.
func finalizeSink(deps Deps) obs.Sink {
	if deps.Gate != nil {
		return deps.Gate
	}
	return nil
}

// LifecycleEventForStatus maps the run's terminal status to the
// SandboxLifecycleEvent that finalize should fire. Centralized so the
// switch is not duplicated across handlers.
//
// NeedsReview maps to RunCompleted: the apply step succeeded enough to
// require operator review, so any StopOn=run_completed rule should fire.
// Defensive default (status not yet terminal — e.g., panic before
// handleResult) maps to RunFailed: treat as a failed run for teardown
// purposes; the sandbox config decides whether to preserve.
func LifecycleEventForStatus(status domain.RunStatus) domain.SandboxLifecycleEvent {
	switch status {
	case domain.RunStatusComplete:
		return domain.SandboxLifecycleRunCompleted
	case domain.RunStatusCancelled:
		return domain.SandboxLifecycleRunCancelled
	case domain.RunStatusNeedsReview:
		return domain.SandboxLifecycleRunCompleted
	default:
		return domain.SandboxLifecycleRunFailed
	}
}

// ApplySandboxLifecycleInput is the explicit input to ApplySandboxLifecycle.
type ApplySandboxLifecycleInput struct {
	Deps      Deps
	Run       *domain.Run
	SandboxID *uuid.UUID
	Sandbox   sandbox.Provider
	Event     domain.SandboxLifecycleEvent
	Reason    string
}

// ApplySandboxLifecycle issues Delete or Stop on the sandbox per the run's
// lifecycle config. Called only from Finalize; not safe to call from other
// paths (no internal idempotency — the gate is the caller's finalized flag).
//
// Returns a short action label ("delete" | "stop" | "preserve") describing
// which path executed, so callers can include it in lifecycle events for
// auditability without re-deriving the decision.
//
// The HTTP call uses a DETACHED context, not the supplied ctx. The supplied
// ctx is used only for event emission. Detaching here makes the function's
// contract explicit: teardown is independent of any caller deadline.
func ApplySandboxLifecycle(ctx context.Context, in ApplySandboxLifecycleInput) string {
	if in.Run.RunMode != domain.RunModeSandboxed || in.SandboxID == nil || in.Sandbox == nil {
		return ""
	}
	cfg := EffectiveSandboxConfig(in.Run)
	if cfg == nil {
		return ""
	}

	// Deletion or stopping would discard the active overlay needed to retry
	// unapplied accepted changes. Preserve it under its original run identity.
	if domain.RequiredFinalizationPending(in.Run) {
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn", "sandbox preserved: required finalization is unresolved; recover the original run before lifecycle cleanup")
		return "preserve"
	}

	events := []domain.SandboxLifecycleEvent{in.Event}
	if in.Event == domain.SandboxLifecycleRunCompleted ||
		in.Event == domain.SandboxLifecycleRunFailed ||
		in.Event == domain.SandboxLifecycleRunCancelled ||
		in.Event == domain.SandboxLifecycleTurnCompleted ||
		in.Event == domain.SandboxLifecycleTurnFailed ||
		in.Event == domain.SandboxLifecycleTurnCancelled {
		events = append(events, domain.SandboxLifecycleTerminal)
	}

	teardownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), in.Deps.Levers.Heartbeat.TeardownTimeout)
	defer cancel()

	if HasLifecycleEvent(cfg.Lifecycle.DeleteOn, events) {
		started := in.Deps.Now()
		if err := in.Sandbox.Delete(teardownCtx, *in.SandboxID); err != nil {
			EmitSandboxOperation(ctx, in.Deps, in.Run.ID, eventlog.SandboxOperationPayload{
				Operation:  eventlog.SandboxOpDelete,
				Success:    false,
				DurationMS: time.Since(started).Milliseconds(),
				Reason:     in.Reason,
				Message:    err.Error(),
			})
		} else {
			EmitSandboxOperation(ctx, in.Deps, in.Run.ID, eventlog.SandboxOperationPayload{
				Operation:  eventlog.SandboxOpDelete,
				Success:    true,
				DurationMS: time.Since(started).Milliseconds(),
				Reason:     in.Reason,
			})
		}
		return "delete"
	}

	if HasLifecycleEvent(cfg.Lifecycle.StopOn, events) {
		started := in.Deps.Now()
		if err := in.Sandbox.Stop(teardownCtx, *in.SandboxID); err != nil {
			EmitSandboxOperation(ctx, in.Deps, in.Run.ID, eventlog.SandboxOperationPayload{
				Operation:  eventlog.SandboxOpStop,
				Success:    false,
				DurationMS: time.Since(started).Milliseconds(),
				Reason:     in.Reason,
				Message:    err.Error(),
			})
		} else {
			EmitSandboxOperation(ctx, in.Deps, in.Run.ID, eventlog.SandboxOperationPayload{
				Operation:  eventlog.SandboxOpStop,
				Success:    true,
				DurationMS: time.Since(started).Milliseconds(),
				Reason:     in.Reason,
			})
		}
		return "stop"
	}
	return "preserve"
}

// EffectiveSandboxConfig returns the run's resolved sandbox config or nil.
func EffectiveSandboxConfig(run *domain.Run) *domain.SandboxConfig {
	if run != nil && run.SandboxConfig != nil {
		return run.SandboxConfig
	}
	if run != nil && run.ResolvedConfig != nil && run.ResolvedConfig.SandboxConfig != nil {
		return run.ResolvedConfig.SandboxConfig
	}
	return nil
}

// HasLifecycleEvent returns true if any candidate appears in events.
func HasLifecycleEvent(events []domain.SandboxLifecycleEvent, candidates []domain.SandboxLifecycleEvent) bool {
	for _, candidate := range candidates {
		for _, event := range events {
			if event == candidate {
				return true
			}
		}
	}
	return false
}

// ShouldPreserveSandbox returns true when neither StopOn nor DeleteOn would
// fire for the supplied event (or the synthetic Terminal event). Used by
// the failure path to log "sandbox preserved for inspection" before
// finalize runs the actual teardown.
func ShouldPreserveSandbox(run *domain.Run, event domain.SandboxLifecycleEvent) bool {
	if domain.RequiredFinalizationPending(run) {
		return true
	}
	cfg := EffectiveSandboxConfig(run)
	if cfg == nil {
		return true
	}
	events := []domain.SandboxLifecycleEvent{event, domain.SandboxLifecycleTerminal}
	if HasLifecycleEvent(cfg.Lifecycle.StopOn, events) || HasLifecycleEvent(cfg.Lifecycle.DeleteOn, events) {
		return false
	}
	return true
}

// ApplyAtRunEndInput is the explicit input to ApplyAtRunEnd.
type ApplyAtRunEndInput struct {
	Deps      Deps
	Run       *domain.Run
	SandboxID *uuid.UUID
	Sandbox   sandbox.Provider
	Outcome   domain.ContractRunOutcome
	Cost      float64
}

// ApplyAtRunEnd is the single shared post-turn apply seam called from every
// terminal handler (success, failure, cancel, timeout). It encodes the
// auditability contract: in-acceptance changes apply at turn end, regardless
// of run outcome, and out-of-acceptance changes are retained as
// state=pending-review on the resulting provenance record. When the sandbox
// lifecycle declares a continuable turn checkpoint, this seam calls
// TurnCheckpoint explicitly; otherwise it calls the final apply-at-run-end
// provider method.
//
// Returns true iff the run's terminal status should be RunStatusComplete
// with ApprovalState=Approved (i.e., apply succeeded). Returns false in
// three cases: ManualReview=true (sandbox persists for operator approval),
// AutoApply=false (operator opted out), or apply failed.
//
// Mutates in.Run: Status, ApprovalState, ApprovedBy, ApprovedAt are set
// based on the apply outcome.
func ApplyAtRunEnd(ctx context.Context, in ApplyAtRunEndInput) bool {
	// Out-of-band operator notification for terminal, non-review outcomes.
	// The ManualReview branch returns before this fires (it notifies via
	// NotifyRunNeedsReview instead), so a needs_review run is never
	// double-notified. Best-effort: scheduled on return so every non-review
	// exit path of this seam is covered without threading a call into each.
	defer func() {
		if in.Deps.ApprovalNotifier == nil || in.Run == nil {
			return
		}
		switch in.Run.Status {
		case domain.RunStatusComplete, domain.RunStatusFailed:
			in.Deps.ApprovalNotifier.NotifyRunOutcome(ctx, in.Run)
		default:
			// needs_review notifies via NotifyRunNeedsReview; cancelled and any
			// non-terminal status raise no outcome notification.
		}
	}()

	cfg := EffectiveSandboxConfig(in.Run)
	if cfg == nil {
		// Defensive: resolveSandboxConfig guarantees a non-nil config for
		// sandboxed runs since 2026-04-24. If we land here, the orchestrator
		// constructed a run without going through resolveSandboxConfig — a bug.
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn",
			"apply-at-run-end skipped: run has no sandbox config (resolve bug — please report)")
		domain.MarkFinalizationFailed(in.Run, fmt.Errorf("run has no sandbox config"), in.Deps.Now())
		return false
	}
	if in.Sandbox == nil || in.SandboxID == nil {
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn",
			"apply-at-run-end skipped: no sandbox available")
		domain.MarkFinalizationFailed(in.Run, fmt.Errorf("no sandbox available"), in.Deps.Now())
		return false
	}

	// ManualReview=true defers apply until operator approval. The sandbox
	// persists past run end; the run terminates as Complete with
	// ApprovalState=Pending so the AI Changes review queue surfaces it.
	if cfg.ManualReview {
		// A review is only useful when there is a verified patch to decide on.
		// Read failures, partial wire payloads, and uncaptured archives remain
		// unknown and follow the existing review path below.
		if diff, err := in.Sandbox.GetDiff(ctx, *in.SandboxID); err == nil && sandbox.IsVerifiedEmptyDiff(diff, *in.SandboxID) {
			var withdrawalErr error
			if in.Deps.ApprovalNotifier != nil {
				withdrawer, ok := in.Deps.ApprovalNotifier.(ApprovalWithdrawalNotifier)
				if !ok {
					withdrawalErr = fmt.Errorf("approval notifier cannot confirm exact review-request withdrawal")
				} else {
					withdrawalErr = withdrawer.WithdrawRunNeedsReview(ctx, in.Run, "verified_empty_diff")
				}
			}
			if withdrawalErr != nil {
				// Keep this run in the existing pending-review reconciler so it can
				// retry exact cleanup. A verified empty patch suppresses a new Ask,
				// but does not prove a prior Ask was withdrawn.
				now := in.Deps.Now()
				in.Run.Status = domain.RunStatusNeedsReview
				in.Run.ApprovalState = domain.ApprovalStatePending
				in.Run.ApprovedBy = ""
				in.Run.ApprovedAt = &now
				if in.Run.FinalizationStatus != domain.RunFinalizationStatusFailed {
					domain.MarkFinalizationSkipped(in.Run, "manualReview=true; verified empty diff; exact review withdrawal pending: "+withdrawalErr.Error(), now)
				}
				EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn",
					"verified empty review remains pending because exact Ask withdrawal failed")
				return false
			}
			now := in.Deps.Now()
			in.Run.ApprovalState = domain.ApprovalStateNone
			in.Run.ApprovedBy = ""
			in.Run.ApprovedAt = nil
			domain.MarkFinalizationSkipped(in.Run, "manualReview=true; verified empty diff; no approval needed", now)
			EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info",
				"manual review skipped: verified sandbox diff is empty")
			return false
		}

		now := in.Deps.Now()
		in.Run.ApprovalState = domain.ApprovalStatePending
		in.Run.ApprovedAt = &now
		in.Run.Status = domain.RunStatusNeedsReview
		domain.MarkFinalizationSkipped(in.Run, "manualReview=true", now)
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info",
			"apply deferred: manualReview=true (operator approval required)")
		// Alert the operator out-of-band (best-effort; never blocks the
		// terminal transition). The single run-end seam is the one place the
		// needs_review transition happens, so every caller path notifies here.
		if in.Deps.ApprovalNotifier != nil {
			in.Deps.ApprovalNotifier.NotifyRunNeedsReview(ctx, in.Run)
		}
		return false
	}

	if !cfg.GetAutoApply() {
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info", "apply skipped: autoApply=false")
		domain.MarkFinalizationSkipped(in.Run, "autoApply=false", in.Deps.Now())
		return false
	}

	if in.Outcome != domain.ContractRunOutcomeSuccess && !cfg.GetApplyOnFailure() {
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info",
			fmt.Sprintf("apply skipped: applyOnFailure=false (outcome=%s)", in.Outcome))
		domain.MarkFinalizationSkipped(in.Run, fmt.Sprintf("applyOnFailure=false (outcome=%s)", in.Outcome), in.Deps.Now())
		return false
	}

	domain.MarkFinalizationRunning(in.Run, in.Deps.Now())
	result, err := applyOrCheckpointTurn(ctx, cfg, in)
	if err != nil {
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn", "apply-at-run-end failed: "+err.Error())
		metrics.Get().RecordProvenanceSkipped()
		domain.MarkFinalizationFailed(in.Run, err, in.Deps.Now())
		return false
	}

	metrics.Get().RecordProvenanceWrite()
	if result != nil {
		in.Run.ChangedFiles = result.Applied
		in.Run.TotalSizeBytes = result.TotalSizeBytes
		in.Run.DiffPath = result.DiffPath
		if result.CommitHash != "" {
			in.Run.CommitHash = result.CommitHash
		}
	}

	now := in.Deps.Now()
	in.Run.ApprovedBy = "applyAtRunEnd"
	in.Run.ApprovedAt = &now

	if result != nil && result.IsPartial {
		// Out-of-acceptance files retained as state=pending-review.
		in.Run.ApprovalState = domain.ApprovalStateApproved
		if in.Outcome == domain.ContractRunOutcomeSuccess {
			in.Run.Status = domain.RunStatusComplete
		}
		domain.MarkFinalizationSucceeded(in.Run, now)
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info",
			fmt.Sprintf("partial apply: %d applied, %d pending review", result.Applied, result.Remaining))
		return true
	}

	if result != nil && result.Applied == 0 {
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info",
			"apply-at-run-end recorded empty provenance (no changes)")
		if in.Outcome != domain.ContractRunOutcomeSuccess {
			// Empty provenance + non-success outcome: nothing was applied,
			// so the "change is the audit unit" contract does NOT promote
			// the failed run to Complete.
			// Regression of the 2026-04-28 silent-COMPLETE-despite-error bug.
			domain.MarkFinalizationSucceeded(in.Run, now)
			return false
		}
	}
	in.Run.ApprovalState = domain.ApprovalStateApproved
	if in.Outcome == domain.ContractRunOutcomeSuccess {
		in.Run.Status = domain.RunStatusComplete
	}
	domain.MarkFinalizationSucceeded(in.Run, now)
	return true
}

type postTurnApplyResult struct {
	Applied        int
	Remaining      int
	IsPartial      bool
	CommitHash     string
	AppliedAt      time.Time
	TotalSizeBytes int64
	DiffPath       string
}

func applyOrCheckpointTurn(ctx context.Context, cfg *domain.SandboxConfig, in ApplyAtRunEndInput) (*postTurnApplyResult, error) {
	turnEvent := TurnLifecycleEventForOutcome(in.Outcome)
	if HasLifecycleEvent(cfg.Lifecycle.CheckpointOn, []domain.SandboxLifecycleEvent{turnEvent}) {
		req := sandbox.TurnCheckpointRequest{
			SandboxID:      *in.SandboxID,
			RunID:          in.Run.ID.String(),
			ConversationID: in.Run.ConversationID,
			Cost:           in.Cost,
			RunOutcome:     string(in.Outcome),
			Actor:          "applyAtRunEnd",
		}
		result, err := postTurnSandboxOperation(ctx, in, "turn_checkpoint", func() (*sandbox.TurnCheckpointResult, error) {
			return in.Sandbox.TurnCheckpoint(ctx, req)
		})
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, fmt.Errorf("turn checkpoint returned no provenance result")
		}
		if !result.Success {
			return nil, fmt.Errorf("turn checkpoint refused finalization: %s", result.ErrorMsg)
		}
		return &postTurnApplyResult{
			Applied:        result.Applied,
			Remaining:      result.Remaining,
			IsPartial:      result.IsPartial,
			CommitHash:     result.CommitHash,
			AppliedAt:      result.AppliedAt,
			TotalSizeBytes: result.TotalSizeBytes,
			DiffPath:       result.DiffPath,
		}, nil
	}

	req := sandbox.ApplyAtRunEndRequest{
		SandboxID:      *in.SandboxID,
		RunID:          in.Run.ID.String(),
		ConversationID: in.Run.ConversationID,
		Cost:           in.Cost,
		RunOutcome:     string(in.Outcome),
		Actor:          "applyAtRunEnd",
	}
	result, err := postTurnSandboxOperation(ctx, in, "apply_at_run_end", func() (*sandbox.ApplyAtRunEndResult, error) {
		return in.Sandbox.ApplyAtRunEnd(ctx, req)
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("run-end apply returned no provenance result")
	}
	if !result.Success {
		return nil, fmt.Errorf("run-end apply refused finalization: %s", result.ErrorMsg)
	}
	return &postTurnApplyResult{
		Applied:        result.Applied,
		Remaining:      result.Remaining,
		IsPartial:      result.IsPartial,
		CommitHash:     result.CommitHash,
		AppliedAt:      result.AppliedAt,
		TotalSizeBytes: result.TotalSizeBytes,
		DiffPath:       result.DiffPath,
	}, nil
}

func postTurnSandboxOperation[T any](ctx context.Context, in ApplyAtRunEndInput, operation string, call func() (*T, error)) (*T, error) {
	maxAttempts := in.Deps.Levers.Sandbox.OperationMaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 1
	}

	var lastErr error
	ensured := false
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		result, err := call()
		if err == nil {
			if attempt > 1 {
				EmitSystemEvent(ctx, in.Deps, in.Run.ID, "info",
					fmt.Sprintf("%s succeeded after %d attempts", operation, attempt))
			}
			return result, nil
		}
		lastErr = err
		if !retryableSandboxError(err) || attempt == maxAttempts {
			break
		}
		EmitSystemEvent(ctx, in.Deps, in.Run.ID, "warn",
			fmt.Sprintf("%s attempt %d/%d failed; retrying: %v", operation, attempt, maxAttempts, err))
		if !ensured && in.Deps.WorkspaceSandbox != nil {
			ensured = true
			if ensureErr := in.Deps.WorkspaceSandbox.EnsureAvailable(ctx); ensureErr != nil {
				return nil, workspaceSandboxUnavailableError(operation, err.Error(), ensureErr)
			}
		}
		if waitErr := waitForSandboxRetry(ctx, in.Deps.Levers.Sandbox, attempt); waitErr != nil {
			return nil, waitErr
		}
	}
	return nil, lastErr
}

// TurnLifecycleEventForOutcome keeps checkpointing and terminal cleanup on the
// original turn outcome, independently of the later approval-state projection.
func TurnLifecycleEventForOutcome(outcome domain.ContractRunOutcome) domain.SandboxLifecycleEvent {
	switch outcome {
	case domain.ContractRunOutcomeFailure, domain.ContractRunOutcomeTimeout:
		return domain.SandboxLifecycleTurnFailed
	case domain.ContractRunOutcomeCancelled:
		return domain.SandboxLifecycleTurnCancelled
	default:
		return domain.SandboxLifecycleTurnCompleted
	}
}
