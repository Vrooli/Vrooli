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
	restart(ctx context.Context, runID uuid.UUID, message string, turn int) error
	// settled blocks until the run's turn settles or the run parks, or the bound
	// elapses, and reports the observed status.
	settled(ctx context.Context, runID uuid.UUID, bound time.Duration) (domain.RunStatus, error)
	// recordVerdict records one turn-boundary verdict as a queryable signal
	// (eventlog.EventTypeGoalLoopVerdict in production).
	recordVerdict(ctx context.Context, runID uuid.UUID, payload eventlog.GoalLoopVerdictPayload)
	// note records one observable step for the operator.
	note(ctx context.Context, runID uuid.UUID, message string)
}

// goalLoopOutcome is the terminal outcome of the engine goal loop.
type goalLoopOutcome struct {
	Verdict GoalVerdict
	Reason  string
	Turns   int
}

// goalLoopApplies reports whether the engine loop should drive a run: the run
// must carry a completion contract and the GoalLoop lever must be on. A run with
// no contract has no finish line for the loop to read.
func goalLoopApplies(run *domain.Run, enabled bool) bool {
	if !enabled || run == nil || run.ResolvedConfig == nil {
		return false
	}
	spec := run.ResolvedConfig.ResultSpec
	return run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive && (spec == nil || spec.Kind == domain.ResultSpecKindNone) && strings.TrimSpace(run.ResolvedConfig.Until) != ""
}

// runGoalLoop drives turns until the run's own output reports the goal met or
// blocked, or the policy caps the loop. It is pure apart from the host calls, so
// the control flow is unit-testable with a scripted host.
func runGoalLoop(ctx context.Context, host goalLoopHost, runID uuid.UUID, kernel string, policy GoalLoopPolicy, bound time.Duration) goalLoopOutcome {
	turns, unknown := 0, 0
	repaired := false
	previous := ""
	interrupt := func(reason string) goalLoopOutcome {
		host.recordVerdict(ctx, runID, eventlog.GoalLoopVerdictPayload{Verdict: string(GoalUnknown), Turn: turns, Terminal: true, StopReason: reason})
		return goalLoopOutcome{Verdict: GoalUnknown, Reason: reason, Turns: turns}
	}
	for {
		obs, err := host.observe(ctx, runID)
		if err != nil {
			host.note(ctx, runID, "goal-loop ended reason=unreadable_output error="+oneLine(err.Error()))
			return interrupt("unreadable_output")
		}
		verdict, why := CompletionVerdict(obs.text)
		repair := verdict == GoalAchieved && !obs.activity && !repaired
		if repair {
			repaired = true
			verdict, why = GoalContinue, "no observed tool success; verify the claim"
		} else if verdict == GoalAchieved {
			verdict, why = GoalPending, "independent checks required"
		}
		if verdict == GoalBlocked && why == "" {
			verdict, why = GoalUnknown, "missing blocker"
		}

		if verdict == GoalUnknown {
			unknown++
		} else {
			unknown = 0
		}
		done, stop := policy.Decide(verdict, turns, unknown)
		host.recordVerdict(ctx, runID, eventlog.GoalLoopVerdictPayload{
			Verdict: string(verdict), Reason: oneLine(why), Turn: turns, Terminal: done, StopReason: stop,
			Tokens: obs.tokens, ContextTokens: obs.context, WindowTokens: obs.window, ToolSuccess: obs.activity,
		})
		if done {
			host.note(ctx, runID, "goal-loop ended reason="+stop)
			return goalLoopOutcome{Verdict: verdict, Reason: stop, Turns: turns}
		}
		turns++
		condition := ClassifyGoalTurn(turns)
		if obs.low && !obs.activity {
			condition = GoalConditionRepeated
		}
		if verdict == GoalUnknown {
			condition = GoalConditionMissingMarker
		}
		message := GoalContinuation(kernel, condition)
		if repair {
			message = "Check the claimed outcome against the completion criteria. Provide reproducible evidence and resolve any gaps. Avoid unnecessary changes.\n" + message
		}
		if !repair && verdict == GoalContinue && previous != "" && previous == oneLine(obs.text) {
			message = "Your last two reports are identical. Identify the recurring obstacle, choose a different route, and test whether it changes the result. If the obstacle is structural, fix its owner and replay the failing case.\n" + message
		}
		previous = oneLine(obs.text)
		if obs.pressure {
			compactCtx, cancel := context.WithTimeout(ctx, min(bound, 2*time.Minute))
			result := host.compact(compactCtx, runID)
			cancel()
			host.note(ctx, runID, "goal-loop compact="+oneLine(result))
			if result == "completed" {
				message = obs.anchor() + message
			} else {
				message = "Context pressure detected. Save a concise handoff with verified results and remaining work before continuing.\n" + message
			}
		}
		host.note(ctx, runID, fmt.Sprintf("goal-loop turn=%d tokens=%d context=%d window=%d low=%t pressure=%t activity=%t", turns, obs.tokens, obs.context, obs.window, obs.low, obs.pressure, obs.activity))
		if err := host.restart(ctx, runID, message, turns); err != nil {
			if errors.Is(err, errAllowanceExpired) {
				return interrupt("allowance_expired")
			}
			host.note(ctx, runID, "goal-loop ended reason=continuation_failed error="+oneLine(err.Error()))
			return interrupt("continuation_failed")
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
	outcome := runGoalLoop(loopCtx, orchestratorGoalLoopHost{o: o, prompt: prompt}, run.ID, kernel, policy, bound)
	// Close the managed activation on the same public stream the Desk reads.
	// Process completion alone can be the gap between two engine turns.
	cfg := run.ResolvedConfig
	if cfg.RunnerType == domain.RunnerTypeOpenCode && cfg.Admission != nil && cfg.Admission.CreateCaller != nil && cfg.Admission.CreateCaller.Kind == "research-desk-commission" {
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
	o      *Orchestrator
	prompt string
}

func (h orchestratorGoalLoopHost) restart(ctx context.Context, runID uuid.UUID, message string, turn int) error {
	_, err := h.o.ContinueRun(ctx, ContinueRunRequest{
		RunID:          runID,
		Message:        message,
		IdempotencyKey: fmt.Sprintf("goal-loop:%s:%d", runID, turn),
	})
	return err
}

func (h orchestratorGoalLoopHost) settled(ctx context.Context, runID uuid.UUID, bound time.Duration) (domain.RunStatus, error) {
	return h.o.waitRunSettled(ctx, runID, bound)
}

func (h orchestratorGoalLoopHost) note(ctx context.Context, runID uuid.UUID, message string) {
	phases.EmitSystemEvent(ctx, phases.Deps{Events: h.o.events, Broadcaster: h.o.broadcaster}, runID, "info", message)
}

func (h orchestratorGoalLoopHost) recordVerdict(ctx context.Context, runID uuid.UUID, payload eventlog.GoalLoopVerdictPayload) {
	phases.EmitGoalLoopVerdict(ctx, phases.Deps{Events: h.o.events, Broadcaster: h.o.broadcaster}, runID, payload)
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
