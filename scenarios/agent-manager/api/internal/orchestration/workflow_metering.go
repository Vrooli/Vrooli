// Responsibility: persist workflow usage evidence before bounded driver nudges.
package orchestration

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/invocationreadmodel"
	"agent-manager/internal/orchestration/obs"
	"agent-manager/internal/runsignal"
	"agent-manager/internal/workflowruntime"

	"github.com/google/uuid"
)

// Reuse the bounded, deduplicating workflow driver. Event persistence precedes
// the nudge; periodic recovery remains the backstop for a lost notification.
func (o *Orchestrator) nudgeWorkflowUsage(ctx context.Context, runID uuid.UUID, evt *domain.RunEvent) {
	if evt == nil || evt.EventType != domain.EventTypeMetric || o.workflowNudger == nil || o.workflowExecutions == nil {
		return
	}
	id, err := o.workflowExecutions.ExecutionIDForRun(ctx, runID)
	if err != nil {
		obs.Component("workflow-nudge").Warn("resolve owning execution for usage failed", obs.KeyRunID, runID.String(), obs.KeyError, err.Error())
		return
	}
	if id != uuid.Nil {
		o.workflowNudger.Enqueue(ctx, id)
	}
}

// InspectMetered reads durable provider usage, not the completion-only summary.
// Use the same invocation boundaries and deduplication rules as owner
// accounting. Continuations reuse the Run ID and its cumulative event stream.
func (l workflowChildLauncher) InspectMetered(ctx context.Context, id uuid.UUID) (workflowruntime.ChildState, error) {
	run, state, _, err := l.o.meteredRun(ctx, id)
	if err == nil && run != nil && (state.Terminal || state.WorkerSettled) && (!state.TokensKnown || !state.ChargeMeasured) {
		state.AccountingRecoveryUnavailable = !l.terminalAccountingRecoveryAvailable(ctx, run)
	}
	return state, err
}

// terminalAccountingRecoveryAvailable is intentionally conservative. A
// terminal child may remain unresolved while a durable transcript or native
// interactive transcript can still produce an authoritative receipt. Once
// those bounded sources are absent, the workflow owner must terminalize with
// accounting_unknown rather than retrying forever or inventing zero usage.
func (l workflowChildLauncher) terminalAccountingRecoveryAvailable(ctx context.Context, run *domain.Run) bool {
	if run == nil || !run.Status.IsSettled() || run.SessionID == "" || run.ResolvedConfig == nil {
		return false
	}
	mode := run.ExecutionMode.Normalized()
	if mode != domain.ExecutionModeCodecPipe && mode != domain.ExecutionModeInteractive {
		return false
	}
	transcript := strings.TrimSpace(run.TranscriptPath)
	if transcript == "" && mode == domain.ExecutionModeInteractive && run.ResolvedConfig.RunnerType == domain.RunnerTypeClaudeCode {
		transcript, _ = findClaudeNativeTranscript(run.SessionID)
	}
	if transcript == "" || l.o == nil || l.o.runners == nil {
		return false
	}
	info, err := os.Stat(transcript)
	if err != nil || info.IsDir() {
		return false
	}
	owned, err := l.o.runners.Get(run.ResolvedConfig.RunnerType)
	if err != nil {
		return false
	}
	factory, ok := owned.(runner.TranscriptParserFactory)
	if !ok {
		return false
	}
	parser := factory.NewTranscriptParser()
	if setter, ok := parser.(runner.TranscriptModelSetter); ok {
		setter.SetTranscriptModel(runTranscriptModel(run))
	}
	if setter, ok := parser.(runner.TranscriptBillingSetter); ok {
		setter.SetTranscriptBilling(run.Billing)
	}
	_, _, err = readTranscriptTerminalReceipt(ctx, run, transcript, parser, mode == domain.ExecutionModeInteractive)
	return err == nil
}

func meteredWorkflowChildState(run *domain.Run, events []*domain.RunEvent, now time.Time) (workflowruntime.ChildState, error) {
	state := childStateFromRun(run)
	// Quantities read the whole stream through the run's usage account. Charge
	// completeness reads the receipt view, so a closing receipt with a known
	// charge settles its invocation even when earlier samples were unpriced.
	account := runsignal.AccountUsage(events)
	fact := invocationreadmodel.ProjectRun(run, events, now)
	receiptView := terminalWorkflowReceiptProjection(events)
	if run != nil && run.EndedAt != nil {
		state.TerminalObservedAt = *run.EndedAt
	}
	state.Tokens, state.Turns, state.ChargeMicroUSD = 0, 0, 0
	state.ChargeMeasured = false
	latestUsage, latestCharge := false, false
	priorChargesComplete := true
	chargeObserved, chargeComplete := false, true
	preEffectProven := false
	runnerAcquired := false
	var terminalFailure *domain.ErrorEventData
	observeCharge := func(charge *domain.ChargeEventData) error {
		if charge == nil {
			return nil
		}
		chargeObserved = true
		latestCharge = true
		if charge.AmountMicroUSD == nil {
			chargeComplete = false
			return nil
		}
		if *charge.AmountMicroUSD < 0 {
			return fmt.Errorf("negative provider charge for run %s", run.ID)
		}
		switch charge.Basis {
		case domain.ChargeBasisMetered:
			// Preserve the existing owner metered-charge contract.
		case domain.ChargeBasisSubscription, domain.ChargeBasisLocal:
			// Known zero marginal charge is backed by the immutable run
			// snapshot and an explicit charge event, never a cost estimate.
			if run.Billing.EffectiveBasis() != charge.Basis || *charge.AmountMicroUSD != 0 {
				chargeComplete = false
			}
		default:
			chargeComplete = false
		}
		return nil
	}
	var observations []time.Time
	for _, evt := range receiptView {
		if evt == nil {
			continue
		}
		if invocationreadmodel.BeginsRunInvocation(evt) {
			if latestUsage && !latestCharge {
				priorChargesComplete = false
			}
			latestUsage, latestCharge = false, false
		}
		if goal, ok := evt.Data.(*domain.GoalStatusChangedEventData); ok {
			status := runner.GoalStatus(goal.Status)
			if status.Valid() {
				state.GoalStatus, state.GoalObjective = status, goal.Objective
			}
		}
		if lifecycle, ok := evt.Data.(*domain.LifecycleEventData); ok {
			if lifecycle.Phase == domain.LifecyclePhaseRunnerAcquired {
				runnerAcquired = true
			}
		}
		if failure, ok := evt.Data.(*domain.ErrorEventData); ok && failure.Details != nil {
			known, started := executionEffectEvidence(failure.Details)
			if known && !started {
				preEffectProven = true
			}
		}
		if failure, ok := evt.Data.(*domain.ErrorEventData); ok {
			// Keep only the last typed failure receipt. Its message is intentionally
			// not copied: runner messages can contain stderr, transcript text, or
			// credentials. workflowFailureSummary emits an allowlisted code and a
			// bounded operator-safe message instead.
			terminalFailure = failure
		}
		if usage, ok := evt.Data.(*domain.UsageEventData); ok {
			if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.CacheReadTokens < 0 || usage.CacheCreationTokens < 0 || usage.Turns < 0 {
				return state, fmt.Errorf("negative provider usage for run %s", run.ID)
			}
			state.TokensKnown = true
			latestUsage = true
			// An earlier receipt cannot close usage observed after its cut.
			// A later authoritative receipt may establish completion again.
			if !evt.Timestamp.IsZero() {
				observations = append(observations, evt.Timestamp)
			}
			if err := observeCharge(usage.Charge); err != nil {
				return state, err
			}
		}
		if charge, ok := evt.Data.(*domain.ChargeEventData); ok {
			if err := observeCharge(charge); err != nil {
				return state, err
			}
		}
	}
	if state.Failed && terminalFailure != nil && (state.FailureCode == "" || state.FailureCode == "child_failed" ||
		(state.FailureCode == "child_runner_failed" && legacySandboxLifecycleUnavailableFailure(terminalFailure))) {
		state.FailureCode, state.FailureMessage, state.FailureRetryable = workflowFailureSummary(terminalFailure)
	}
	state.MeterCadence = workflowruntime.MeterCadenceFromObservations(observations)
	state.MeterCadence.TerminalAuthority = account.LatestInvocationAuthoritative
	if fact.TotalTokens < 0 || int64(int(fact.TotalTokens)) != fact.TotalTokens {
		return state, fmt.Errorf("provider token total overflow for run %s", run.ID)
	}
	state.Tokens, state.Turns = int(fact.TotalTokens), int(fact.Turns)
	state.ChargeMicroUSD = fact.MeteredChargeMicroUSD
	state.ChargeMeasured = chargeObserved && chargeComplete && priorChargesComplete && latestUsage && latestCharge
	// A runner adapter can explicitly prove that launch failed before any
	// provider process existed. In that case zero usage and zero marginal
	// charge are authoritative, even though no provider receipt was emitted.
	// The legacy start-process shape is retained as a read-only compatibility
	// bridge for terminal runs written before execution-effect evidence was
	// added; new failures always use the typed detail above.
	if state.Terminal && !latestUsage && !runnerAcquired && !preEffectProven && legacyPreEffectFailure(run) {
		preEffectProven = true
	}
	if state.Terminal && preEffectProven && !latestUsage {
		state.TokensKnown = true
		state.ChargeMeasured = chargeBasisCanMeasureZero(run.Billing.EffectiveBasis())
	}
	// StopRun can publish cancelled before the final accounting tail arrives.
	// A terminal status plus a prior live reading is not a terminal receipt.
	if (state.Terminal || state.WorkerSettled) && !preEffectProven && (!account.LatestInvocationAuthoritative || !account.AllInvocationsAuthoritative) {
		state.TokensKnown = false
	}
	return state, nil
}

func workflowFailureSummary(failure *domain.ErrorEventData) (code, message string, retryable bool) {
	if failure == nil {
		return "agent_execution_failed", "Agent run failed.", true
	}
	// Older Workspace Sandbox versions returned the exact socket failure text
	// without the structured reason field. Accept that compatibility shape only
	// when the runner receipt also proves the provider process never started.
	if legacySandboxLifecycleUnavailableFailure(failure) {
		return "sandbox_lifecycle_unavailable", "Workspace Sandbox could not access its private lifecycle control socket. The agent did not start; check Workspace Sandbox health, then retry the saved input.", true
	}
	// These codes have stable, useful operator meanings. Every other runner or
	// internal code is collapsed to one safe category; do not forward arbitrary
	// provider strings through workflow status into consumer UIs.
	switch strings.ToUpper(strings.TrimSpace(failure.Code)) {
	case string(domain.ErrCodePolicySandbox), string(domain.ErrCodePolicyApproval), string(domain.ErrCodePolicyRunner), string(domain.ErrCodePolicyScope), string(domain.ErrCodePolicyLimit), string(domain.ErrCodePolicyChildDepth):
		return "policy_denied", "Agent Manager policy denied this run. Review policy or approval requirements before starting a new run.", false
	case string(domain.ErrCodeCapacityRuns):
		return "agent_capacity_reached", "Agent Manager is at run capacity. Wait for capacity before retrying.", failure.Retryable
	case string(domain.ErrCodeCapacityStorage), string(domain.ErrCodeDatabaseConnection), string(domain.ErrCodeDatabaseQuery):
		return "agent_storage_unavailable", "Agent Manager could not persist run state. Check storage health before retrying.", failure.Retryable
	case string(domain.ErrCodeRunnerUnavailable):
		return "runner_unavailable", "Agent runner is unavailable.", failure.Retryable
	case string(domain.ErrCodeRunnerTimeout):
		return "runner_timeout", "Agent runner timed out.", failure.Retryable
	case string(domain.ErrCodeRunnerCommunication):
		return "runner_communication_failed", "Agent runner communication failed.", failure.Retryable
	case string(domain.ErrCodeSandboxNoExitInfo):
		return "runner_result_unavailable", "Agent runner did not provide a completion result.", failure.Retryable
	case string(domain.ErrCodeSandboxLifecycleUnavailable):
		return "sandbox_lifecycle_unavailable", "Workspace Sandbox could not access its private lifecycle control socket. The agent did not start; check Workspace Sandbox health, then retry the saved input.", failure.Retryable
	case string(domain.ErrCodeRunnerSessionExpired), string(domain.ErrCodeRunnerSessionStateLost):
		return "runner_session_unavailable", "Agent runner session could not be resumed. Retry starts a new execution from the saved input.", true
	case string(domain.ErrCodeSandboxLaunchFailed), string(domain.ErrCodeSandboxHomeOverlayUnavailable):
		return "sandbox_launch_failed", "The agent workspace could not be prepared. Check Workspace Sandbox readiness before retrying.", failure.Retryable
	default:
		return "agent_execution_failed", "Agent run failed.", failure.Retryable
	}
}

func legacySandboxLifecycleUnavailableFailure(failure *domain.ErrorEventData) bool {
	if failure == nil || strings.ToUpper(strings.TrimSpace(failure.Code)) != string(domain.ErrCodeRunnerExecution) {
		return false
	}
	known, started := executionEffectEvidence(failure.Details)
	if !known || started {
		return false
	}
	cause, ok := failure.Details["cause"].(string)
	return ok && strings.Contains(strings.ToLower(cause), "private lifecycle control socket is unavailable")
}

func executionEffectEvidence(details map[string]interface{}) (known, started bool) {
	knownValue, ok := details["execution_started_known"].(bool)
	if !ok || !knownValue {
		return false, false
	}
	startedValue, ok := details["execution_started"].(bool)
	if !ok {
		return false, false
	}
	return true, startedValue
}

func chargeBasisCanMeasureZero(basis domain.ChargeBasis) bool {
	switch basis {
	case domain.ChargeBasisMetered, domain.ChargeBasisSubscription, domain.ChargeBasisLocal:
		return true
	default:
		return false
	}
}

func legacyPreEffectFailure(run *domain.Run) bool {
	if run == nil || run.Status != domain.RunStatusFailed || strings.TrimSpace(run.ErrorMsg) == "" {
		return false
	}
	// All supported launchers wrap a failed process creation at this stable
	// boundary. Keep this narrow so an old post-launch/provider failure cannot
	// be mistaken for zero usage merely because its receipt is missing.
	return strings.Contains(strings.ToLower(run.ErrorMsg), "start process:")
}

// An embedded terminal charge covers the same complete invocation as its
// authoritative usage. Earlier unpriced/interim samples remain durable but
// must not permanently poison that original receipt's charge completeness.
// Token quantities never read this view; they come from the usage account.
// No receipt means no substitution; each continuation keeps its own boundary.
// Later observations are outside the receipt's coverage and must survive.
func terminalWorkflowReceiptProjection(events []*domain.RunEvent) []*domain.RunEvent {
	invocation := 0
	selected := map[int]int{}
	for i, item := range events {
		if invocationreadmodel.BeginsRunInvocation(item) {
			invocation++
		}
		if item == nil {
			continue
		}
		if usage, ok := item.Data.(*domain.UsageEventData); ok && usage.ReconciliationAuthority && usage.Charge != nil && usage.Charge.AmountMicroUSD != nil {
			selected[invocation] = i
		}
	}
	if len(selected) == 0 {
		return events
	}
	var out []*domain.RunEvent
	invocation = 0
	for i, item := range events {
		if invocationreadmodel.BeginsRunInvocation(item) {
			invocation++
		}
		if selectedIndex, ok := selected[invocation]; ok && i < selectedIndex && item != nil {
			switch data := item.Data.(type) {
			case *domain.UsageEventData:
				// Invalid observations still fail validation; reconciliation
				// cannot hide malformed retained accounting.
				if data.InputTokens >= 0 && data.OutputTokens >= 0 && data.CacheReadTokens >= 0 && data.CacheCreationTokens >= 0 && data.Turns >= 0 {
					continue
				}
			case *domain.ChargeEventData:
				if data.AmountMicroUSD == nil || *data.AmountMicroUSD >= 0 {
					continue
				}
			}
		}
		out = append(out, item)
	}
	return out
}
