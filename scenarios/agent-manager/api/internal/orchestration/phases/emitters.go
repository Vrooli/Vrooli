// Event emission helpers used by every phase.
//
// All phase events flow through these helpers, which in turn route through
// the per-run emit.Gate when one is wired into Deps. This is the single
// choke point for run-event emission: future invariants (dedupe, audit
// hooks, ordering) attach inside the Gate so phases never need to know.
//
// The helpers also fall back to writing directly to the event store when no
// gate is wired (e.g. unit tests that drive a phase function in isolation).
// This keeps the test surface honest: phase functions don't silently no-op
// on missing gates — events still land in the store the test inspects.

package phases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"

	"github.com/google/uuid"
)

// EmitSystemEvent records a system-level log/status event for the run.
// Level is one of "info", "warn", "error".
func EmitSystemEvent(ctx context.Context, deps Deps, runID uuid.UUID, level, message string) {
	evt := domain.NewLogEvent(runID, level, message)
	publishEvent(ctx, deps, runID, evt)
}

// EmitFailureEvent captures a typed domain error as a structured run event.
func EmitFailureEvent(ctx context.Context, deps Deps, runID uuid.UUID, err domain.DomainError) {
	evt := domain.NewErrorEventFromDomainError(runID, err)
	publishEvent(ctx, deps, runID, evt)
}

// EmitGenericFailureEvent captures a non-domain error as a run event.
//
// The error chain is inspected for known typed sentinels so the run
// timeline carries a useful retryable code instead of a blanket INTERNAL
// — the difference between "the agent CLI couldn't be reached because the
// home overlay didn't mount" (retryable) and "something failed".
func EmitGenericFailureEvent(ctx context.Context, deps Deps, runID uuid.UUID, err error) {
	code := domain.ErrCodeInternal
	retryable := false
	if coded := errorCode(err); coded != "" {
		code = domain.ErrorCode(coded)
		if code == domain.ErrCodeSandboxHomeOverlayUnavailable {
			retryable = true
		}
	}
	evt := domain.NewErrorEvent(runID, string(code), err.Error(), retryable)
	if evidence, ok := guardCheckEvidence(err); ok {
		if data, ok := evt.Data.(*domain.ErrorEventData); ok {
			data.Details = map[string]interface{}{"guardCheck": map[string]interface{}{
				"source":        "workspace-sandbox-http-403",
				"checkId":       evidence.checkID,
				"outcome":       "blocked",
				"durationMs":    evidence.durationMS,
				"durationKnown": true,
			}}
		}
	}
	publishEvent(ctx, deps, runID, evt)
}

type guardCheckFact struct {
	checkID    string
	durationMS int64
}

func guardCheckEvidence(err error) (guardCheckFact, bool) {
	for cur := err; cur != nil; cur = errors.Unwrap(cur) {
		if source, ok := cur.(interface{ GuardCheckEvidence() (string, int64) }); ok {
			checkID, durationMS := source.GuardCheckEvidence()
			if strings.TrimSpace(checkID) != "" && durationMS >= 0 {
				return guardCheckFact{checkID: strings.TrimSpace(checkID), durationMS: durationMS}, true
			}
		}
	}
	return guardCheckFact{}, false
}

// EmitStatusTransition publishes the terminal status selected by orchestration
// after that status has been persisted. Runner invocations may end without the
// Run ending (for example when the agent parks), so provider exit is not itself
// a Run status transition.
func EmitStatusTransition(ctx context.Context, deps Deps, runID uuid.UUID, oldStatus, newStatus domain.RunStatus, reason string) {
	if oldStatus == newStatus {
		return
	}
	publishEvent(ctx, deps, runID, domain.NewStatusEvent(runID, string(oldStatus), string(newStatus), reason))
}

// publishEvent routes a constructed event through the Gate (if wired) or
// falls back to the event store. It never panics on a nil-shaped Deps so
// phase functions can be invoked from tests with partial wiring.
func publishEvent(ctx context.Context, deps Deps, runID uuid.UUID, events ...*domain.RunEvent) error {
	if deps.Gate != nil {
		for _, evt := range events {
			if err := deps.Gate.Emit(evt); err != nil {
				return err
			}
		}
		return nil
	}
	if deps.Events == nil {
		return errors.New("event store unavailable")
	}
	if err := deps.Events.Append(ctx, runID, events...); err != nil {
		return err
	}
	if deps.Broadcaster != nil {
		for _, evt := range events {
			if !evt.PersistenceReplay {
				deps.Broadcaster.BroadcastEvent(ctx, evt)
			}
		}
	}
	return nil
}

// =============================================================================
// TYPED-OPERATIONAL EVENT HELPERS
// =============================================================================
//
// One helper per event category. Each builds the typed *domain.RunEvent
// via the eventlog package and routes it through publishEvent so it
// shares the persist-before-broadcast path with every other event the
// run emits. Most callers use best-effort reporting. Goal continuations
// require the decision to persist before starting another turn.

// emitTyped is the internal funnel for every typed helper below. Phases
// never call BuildEvent directly so the construction → publishEvent flow
// stays in one place.
func emitTyped(ctx context.Context, deps Deps, runID uuid.UUID, payload eventlog.Payload) error {
	evt, err := eventlog.BuildEvent(runID, payload)
	if err != nil {
		slog.Error("phases: build typed event", "run_id", runID, "error", err)
		return err
	}
	return publishEvent(ctx, deps, runID, evt)
}

// EmitRunnerFallbackAttempted records a single step of the runner
// fallback chain walk.
func EmitRunnerFallbackAttempted(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.RunnerFallbackAttemptedPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitRunnerFallbackExhausted records that the runner fallback chain
// completed without finding an available candidate.
func EmitRunnerFallbackExhausted(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.RunnerFallbackExhaustedPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitModelFallbackAttempted records a single step of the preset chain
// walk inside ExecuteWithModelFallback.
func EmitModelFallbackAttempted(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.ModelFallbackAttemptedPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitModelFallbackExhausted records that the preset chain has been
// exhausted without finding an acceptable model.
func EmitModelFallbackExhausted(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.ModelFallbackExhaustedPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitPolicyCandidateAttempt records one snapshot candidate state with its
// immutable catalog digest and index.
func EmitPolicyCandidateAttempt(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.PolicyCandidateAttemptPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitSandboxOperation records the outcome of a sandbox lifecycle action
// (delete or stop) issued from finalize.
func EmitSandboxOperation(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.SandboxOperationPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitHeartbeatMiss records a heartbeat write that failed.
func EmitHeartbeatMiss(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.HeartbeatMissPayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitCheckpointFailure records a checkpoint write that failed.
func EmitCheckpointFailure(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.CheckpointFailurePayload) {
	emitTyped(ctx, deps, runID, p)
}

// EmitGoalLoopVerdict records one engine goal-loop decision at a turn boundary.
func EmitGoalLoopVerdict(ctx context.Context, deps Deps, runID uuid.UUID, p eventlog.GoalLoopVerdictPayload) error {
	verdict, err := eventlog.BuildEvent(runID, p)
	if err != nil {
		return err
	}
	// The goal driver writes both observations in one SQLite transaction.
	// Desk must not retain an earlier repetition flag after a terminal verdict.
	var repeated float64
	if p.RepeatedStep && !p.Terminal {
		repeated = 1
	}
	metric := domain.NewMetricEvent(runID, "goal.loop.repeated_step", repeated, "boolean")
	if p.SettledLifecycle > 0 {
		// A continuation can be followed by a terminal dispatch refusal for
		// the same invocation. Replaying either fact preserves its identity.
		key := fmt.Sprintf("goal-loop/%d/%t", p.SettledLifecycle, p.Terminal)
		verdict.ID = uuid.NewSHA1(runID, []byte(key+"/verdict"))
		metric.ID = uuid.NewSHA1(runID, []byte(key+"/repeated"))
	}
	return publishEvent(ctx, deps, runID, verdict, metric)
}

// errorCode extracts a stable string error code from err if any error in
// its chain implements `Code() string`. Returns "" otherwise.
func errorCode(err error) string {
	for cur := err; cur != nil; cur = errors.Unwrap(cur) {
		if c, ok := cur.(interface{ Code() string }); ok {
			if code := c.Code(); code != "" {
				return code
			}
		}
		if c, ok := cur.(interface{ EventCode() string }); ok {
			if code := c.EventCode(); code != "" {
				return code
			}
		}
	}
	return ""
}

// ActiveResearchSession checks the latest activation before recovery or
// single-turn closeout. An old activation cannot supersede a later stop.
func ActiveResearchSession(ctx context.Context, store event.Store, run *domain.Run) bool {
	if store == nil || run.SessionID == "" || !managedResearchSession(run.ResolvedConfig) {
		return false
	}
	events, err := store.Get(ctx, run.ID, event.GetOptions{AfterSequence: -1, EventTypes: []domain.RunEventType{domain.EventTypeGoalStatusChanged}})
	if err != nil || len(events) == 0 {
		return false
	}
	active, ok := events[len(events)-1].Data.(*domain.GoalStatusChangedEventData)
	if !ok || active == nil || active.Status != "active" || active.Objective != run.ResolvedConfig.Until ||
		active.LastReason != "engine session "+run.SessionID {
		return false
	}
	if active.SingleTurnLifecycle != nil {
		return run.EngineGoalLifecycle == nil && *active.SingleTurnLifecycle+1 == run.LifecycleVersion
	}
	return run.EngineGoalLifecycle != nil
}

func managedResearchSession(config *domain.RunConfig) bool {
	return config != nil && config.RunnerType == domain.RunnerTypeOpenCode && config.Until != "" &&
		config.Admission != nil && config.Admission.CreateCaller != nil && config.Admission.CreateCaller.Kind == "research-desk-commission"
}

// EmitEngineGoalStop ends engine ownership without claiming acceptance of the research.
func EmitEngineGoalStop(ctx context.Context, deps Deps, runID uuid.UUID, kernel string, turns int, reason string) {
	publishEvent(ctx, deps, runID, domain.NewGoalStatusChangedEvent(runID, kernel, "stopped", turns, reason))
}
