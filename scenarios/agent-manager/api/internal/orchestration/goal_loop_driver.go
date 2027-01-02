// Drives managed goal continuation across runner turns.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/orchestration/phases"

	"github.com/google/uuid"
)

var errGoalLoopDisabled = errors.New("goal loop disabled")

// Engine goal-loop driver — the turn-boundary wiring for goal-less harnesses.
//
// The pure core (goal_loop.go) classifies a run's own output; this file owns the
// loop that acts on it. After a codec-pipe turn settles, the driver reads the
// run's final assistant text, and on `continue` restates the completion contract
// and runs another turn — the two jobs a native `/goal` does (re-inject the
// objective, decide continue vs stop), reproduced engine-side so goal pursuit
// needs no interactive session and no provider goal. Design:
// .vrooli/work/engine-goal-loop/README.md.
//
// The host seam is an interface so the loop is unit-testable without a runner:
// the Orchestrator is the production host, and tests inject a scripted one.

// goalLoopHost is everything the goal loop needs from the engine. It is a seam:
// production implements it on *Orchestrator; tests script it.
type goalLoopHost interface {
	// observe isolates the latest invocation and its usage receipts.
	observe(ctx context.Context, runID uuid.UUID) (goalObservation, error)
	compact(ctx context.Context, runID uuid.UUID) string
	// restart restates the contract and starts another turn. It returns once the
	// turn has been admitted (the next turn runs asynchronously).
	restart(ctx context.Context, runID uuid.UUID, message string, turn int, compactOnResume bool) error
	// settled blocks until the run's turn settles or the run parks, or the bound
	// elapses, and reports the observed status.
	settled(ctx context.Context, runID uuid.UUID, bound time.Duration) (domain.RunStatus, error)
	// recordVerdict records one turn-boundary verdict as a queryable signal
	// (eventlog.EventTypeGoalLoopVerdict in production).
	recordVerdict(ctx context.Context, runID uuid.UUID, payload eventlog.GoalLoopVerdictPayload) error
	// note records one observable step for the operator.
	note(ctx context.Context, runID uuid.UUID, message string)
}

// goalLoopOutcome is the terminal outcome of the engine goal loop.
type goalLoopOutcome struct {
	Verdict GoalVerdict
	Reason  string
	Turns   int
}

func goalLoopApplies(run *domain.Run, enabled bool) bool {
	return enabled && hasEngineGoalContract(run)
}

// Historical readback and parked-run validation check the contract separately
// from the current setting that governs new work.
func hasEngineGoalContract(run *domain.Run) bool {
	if run == nil || run.ResolvedConfig == nil {
		return false
	}
	spec := run.ResolvedConfig.ResultSpec
	return run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive && (spec == nil || spec.Kind == domain.ResultSpecKindNone) && strings.TrimSpace(run.ResolvedConfig.Until) != ""
}

func managedEngineGoal(run *domain.Run) bool {
	if run == nil || run.ResolvedConfig == nil {
		return false
	}
	cfg := run.ResolvedConfig
	return cfg.RunnerType == domain.RunnerTypeOpenCode && cfg.Admission != nil && cfg.Admission.CreateCaller != nil && cfg.Admission.CreateCaller.Kind == researchDispatchCallerKind
}

// runGoalLoop drives turns until the run's own output reports the goal met or
// blocked, or the policy caps the loop. It is pure apart from the host calls, so
// the control flow is unit-testable with a scripted host.
func runGoalLoop(ctx context.Context, host goalLoopHost, runID uuid.UUID, kernel string, policy GoalLoopPolicy, bound time.Duration) goalLoopOutcome {
	turns, unknown := 0, 0
	repaired, idleRetry := false, false
	previousReport, previousStep := "", ""
	var settledLifecycle int64
	interrupt := func(reason string) goalLoopOutcome {
		host.recordVerdict(ctx, runID, eventlog.GoalLoopVerdictPayload{SettledLifecycle: settledLifecycle, Verdict: string(GoalUnknown), Turn: turns, Terminal: true, StopReason: reason})
		return goalLoopOutcome{Verdict: GoalUnknown, Reason: reason, Turns: turns}
	}
	for {
		obs, err := host.observe(ctx, runID)
		if err != nil {
			host.note(ctx, runID, "goal-loop ended reason=unreadable_output error="+oneLine(err.Error()))
			return interrupt("unreadable_output")
		}
		settledLifecycle = obs.settledLifecycle
		if progress := obs.managed; progress != nil {
			turns, unknown, repaired = progress.turns, progress.unknown, progress.repaired
			idleRetry = progress.idleRetry
			previousReport, previousStep = progress.previousReport, progress.previousStep
		}
		if obs.compactionFailed && obs.saved == nil {
			return interrupt("compaction_failed")
		}
		verdict, why, repair := settledGoalVerdict(obs.text, obs.activity, repaired)
		repaired = repaired || repair

		if saved := obs.saved; saved != nil {
			if saved.Terminal && saved.StopReason != "" {
				return goalLoopOutcome{Verdict: GoalVerdict(saved.Verdict), Reason: saved.StopReason, Turns: saved.Turn}
			}
			if saved.Terminal || saved.Turn != turns || (saved.Verdict != string(GoalContinue) && saved.Verdict != string(GoalUnknown)) {
				return interrupt("invalid_saved_decision")
			}
			verdict, why, repair = GoalVerdict(saved.Verdict), saved.Reason, saved.ClaimRepair
		}
		if verdict == GoalUnknown {
			unknown++
		} else {
			unknown = 0
		}
		report, step := oneLine(obs.text), oneLine(why)
		repeated := !repair && verdict == GoalContinue &&
			repeatedGoalReport(report, previousReport, step, previousStep)
		done, stop := policy.Decide(verdict, turns, unknown)
		// Preserve independently terminal reports. The switch controls further
		// work, including compaction, without discarding this turn's evidence.
		if !done && obs.disabled {
			done, stop = true, "goal_loop_disabled"
		}
		if obs.saved != nil {
			// The prior owner already recorded this turn. Recheck current
			// limits, but never consume a second turn for the same report.
			if done {
				return interrupt(stop)
			}
			repeated = obs.saved.RepeatedStep
			// Older decisions lack guidance and retain the original recomputation.
			if g := obs.saved.Guidance; g != nil {
				obs.low, obs.pressure = g.LowUsage, g.ContextPressure
				obs.activity = obs.saved.ToolSuccess
				obs.tokens, obs.output = obs.saved.Tokens, obs.saved.OutputTokens
				obs.context, obs.window = obs.saved.ContextTokens, obs.saved.WindowTokens
			}
		} else {
			// Give a repeated step one explicit change-of-approach prompt.
			// A successful read of identical evidence does not reset a stuck retry.
			if !done && (stalledGoalRetry(idleRetry, repeated, obs.activity, report, previousReport) || repeated && obs.unchangedRead) {
				done, stop = true, "no_progress"
			}
			err = host.recordVerdict(ctx, runID, eventlog.GoalLoopVerdictPayload{
				Guidance: &eventlog.GoalLoopGuidance{
					LowUsagePercent: obs.lowPercent, CompactPercent: obs.compactPercent,
					LowUsage: obs.low, ContextPressure: obs.pressure,
				},
				SettledLifecycle: settledLifecycle,
				Verdict:          string(verdict), Reason: oneLine(why), Turn: turns, Terminal: done, StopReason: stop,
				ClaimRepair: repair, RepeatedStep: repeated, ToolSuccess: obs.activity,
				Tokens: obs.tokens, OutputTokens: obs.output, OutputLimitTokens: obs.outputLimit,
				ContextTokens: obs.context, WindowTokens: obs.window,
			})
		}
		if err != nil {
			host.note(ctx, runID, "goal-loop ended reason=verdict_unavailable")
			return goalLoopOutcome{Verdict: GoalUnknown, Reason: "verdict_unavailable", Turns: turns}
		}
		if done {
			host.note(ctx, runID, "goal-loop ended reason="+stop)
			return goalLoopOutcome{Verdict: verdict, Reason: stop, Turns: turns}
		}
		idleRetry = repeated && !obs.activity
		turns++
		message := settledGoalPrompt(kernel, turns, verdict, obs.low, obs.activity, repair, repeated)
		if !repair && verdict == GoalContinue {
			previousReport, previousStep = report, step
		} else {
			previousReport, previousStep = "", ""
		}
		if obs.pressure {
			// A prior attempt may have compacted before a crash. Keep the
			// continuation identical regardless of the side effect's outcome.
			if !obs.compactOnResume && obs.saved == nil {
				compactCtx, cancel := context.WithTimeout(ctx, min(bound, 2*time.Minute))
				result := host.compact(compactCtx, runID)
				cancel()
				host.note(ctx, runID, "goal-loop compact="+oneLine(result))
			}
			message = obs.reanchor(message)
		}
		host.note(ctx, runID, fmt.Sprintf("goal-loop turn=%d tokens=%d output=%d context=%d window=%d low=%t pressure=%t activity=%t", turns, obs.tokens, obs.output, obs.context, obs.window, obs.low, obs.pressure, obs.activity))
		// OpenCode compacts inside the admitted continuation. A saved
		// decision for this same lifecycle has not crossed admission yet.
		compactOnResume := obs.pressure && obs.compactOnResume
		if err := host.restart(ctx, runID, message, turns, compactOnResume); err != nil {
			if errors.Is(err, errGoalLoopDisabled) {
				turns-- // No new invocation was admitted.
				return interrupt("goal_loop_disabled")
			}
			if errors.Is(err, errAllowanceExpired) {
				return interrupt("allowance_expired")
			}
			host.note(ctx, runID, "goal-loop ended reason=continuation_failed error="+oneLine(err.Error()))
			return interrupt("continuation_failed")
		}
		// The next managed invocation drives its own boundary after cleanup.
		// A parked invocation has no terminal verdict and transfers to WakeRun.
		if obs.managed != nil {
			return goalLoopOutcome{Verdict: GoalContinue, Turns: turns}
		}
		status, err := host.settled(ctx, runID, bound)
		if err != nil {
			host.note(ctx, runID, "goal-loop ended reason=wait_failed error="+oneLine(err.Error()))
			return interrupt("wait_failed")
		}
		if status != domain.RunStatusComplete && status != domain.RunStatusParked {
			return interrupt(string(status))
		}
		if status == domain.RunStatusParked {
			host.note(ctx, runID, "goal-loop ended reason=parked")
			return interrupt("parked")
		}
	}
}

// driveGoalLoop runs the engine goal loop for one freshly settled run. It is a
// no-op unless the GoalLoop lever is on and the run carries a completion
// contract. The caller must have confirmed the run did not park.
func (o *Orchestrator) driveGoalLoop(ctx context.Context, run *domain.Run, prompt string) {
	o.driveGoalLoopAt(ctx, run, prompt, nil)
}

func (o *Orchestrator) driveGoalLoopAt(ctx context.Context, run *domain.Run, prompt string, recoveredLifecycle *int64) {
	levers := o.runLevers()
	if !phases.IsEngineGoalTurn(ctx) {
		return
	}
	kernel := strings.TrimSpace(run.ResolvedConfig.Until)
	policy := GoalPolicyFromLevers(levers)
	bound := goalTurnWaitBound(levers, run)
	// Detach from the dispatch context: the loop must outlive the request that
	// began the run, exactly like a parked run's wake.
	loopCtx := context.WithoutCancel(ctx)
	outcome := runGoalLoop(loopCtx, orchestratorGoalLoopHost{o: o, prompt: prompt, recoveredLifecycle: recoveredLifecycle}, run.ID, kernel, policy, bound)
	// Close the managed activation on the same public stream the Desk reads.
	// Process completion alone can be the gap between two engine turns.
	if managedEngineGoal(run) && outcome.Reason != "" {
		phases.EmitEngineGoalStop(loopCtx, phases.Deps{Events: o.events, Broadcaster: o.broadcaster}, run.ID, kernel, outcome.Turns, outcome.Reason)
	}
}

// goalTurnWaitBound is how long the loop waits for one continuation turn to
// settle: the turn's own timeout plus a small settle margin. It is not the
// public WaitRun cap (15m) — a goal turn may legitimately run for hours.
func goalTurnWaitBound(levers agentconfig.Levers, run *domain.Run) time.Duration {
	timeout := levers.Execution.DefaultTimeout
	if run != nil && run.ResolvedConfig != nil && run.ResolvedConfig.Timeout > 0 {
		timeout = run.ResolvedConfig.Timeout
	}
	if timeout <= 0 {
		timeout = time.Hour
	}
	return timeout + 2*time.Minute
}

// oneLine collapses whitespace so an event message stays exactly one line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// orchestratorGoalLoopHost is the production goalLoopHost.
type orchestratorGoalLoopHost struct {
	recoveredLifecycle *int64
	o                  *Orchestrator
	prompt             string
}

func (h orchestratorGoalLoopHost) restart(ctx context.Context, runID uuid.UUID, message string, turn int, compactOnResume bool) error {
	_, err := h.o.ContinueRun(ctx, ContinueRunRequest{
		recoveredLifecycle: h.recoveredLifecycle,
		compactOnResume:    compactOnResume,
		RunID:              runID,
		Message:            message,
		IdempotencyKey:     fmt.Sprintf("goal-loop:%s:%d", runID, turn),
	})
	return err
}

func (h orchestratorGoalLoopHost) settled(ctx context.Context, runID uuid.UUID, bound time.Duration) (domain.RunStatus, error) {
	return h.o.waitRunSettled(ctx, runID, bound)
}

func (h orchestratorGoalLoopHost) note(ctx context.Context, runID uuid.UUID, message string) {
	phases.EmitSystemEvent(ctx, phases.Deps{Events: h.o.events, Broadcaster: h.o.broadcaster}, runID, "info", message)
}

func (h orchestratorGoalLoopHost) recordVerdict(ctx context.Context, runID uuid.UUID, payload eventlog.GoalLoopVerdictPayload) error {
	return phases.EmitGoalLoopVerdict(ctx, phases.Deps{Events: h.o.events, Broadcaster: h.o.broadcaster}, runID, payload)
}

// waitRunSettled blocks until the run settles or parks, or bound elapses. Unlike
// the public WaitRun it is not capped at 15m, so it can wait out a long turn; it
// also treats a parked run as a stop (the park owns its own wake lifecycle).
func (o *Orchestrator) waitRunSettled(ctx context.Context, id uuid.UUID, bound time.Duration) (domain.RunStatus, error) {
	reader := repositoryChildReader{o: o}
	var observed domain.RunStatus
	timedOut, err := o.blockUntil(ctx, bound, func() (bool, error) {
		run, err := reader.GetRun(ctx, id)
		if err != nil {
			return false, err
		}
		observed = run.Status
		return observed.IsSettled() || observed == domain.RunStatusParked, nil
	})
	if err != nil {
		return observed, err
	}
	if timedOut {
		return observed, fmt.Errorf("goal turn did not settle within %s", bound)
	}
	return observed, nil
}

func repeatedGoalReport(report, previousReport, step, previousStep string) bool {
	return previousReport != "" && previousReport == report || previousStep != "" && strings.EqualFold(previousStep, step)
}
func stalledGoalRetry(idleRetry, repeated, activity bool, report, previousReport string) bool {
	return idleRetry && repeated && !activity && report != "" && report == previousReport
}
func (g goalObservation) reanchor(message string) string {
	return "Context pressure detected. Preserve a concise handoff with verified results and remaining work.\n" + g.anchor() + message
}
