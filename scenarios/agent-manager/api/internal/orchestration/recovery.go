// This file reclaims expired persisted state and orphaned run directories.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/obs"
	"agent-manager/internal/orchestration/phases"
	"agent-manager/internal/repository"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
)

const (
	missingRecoveryParser     = "no transcript parser available; terminal outcome is unverified"
	missingRecoveryTranscript = "runner is absent and no recovery transcript is available; terminal outcome is unverified"
)

var errNoRecoveryTranscript = errors.New("no retained recovery transcript")

type RecoverResult struct {
	Run              *domain.Run
	Recovered        bool
	Idempotent       bool
	Message          string
	TranscriptReplay *TranscriptReplayReceipt
}

func (r *Reconciler) RecoverInFlightRuns(ctx context.Context) error {
	running := domain.RunStatusRunning
	runs, err := r.runs.List(ctx, repository.RunListFilter{Status: &running})
	if err != nil {
		return err
	}

	// Snapshot both populations before starting any new continuations. A
	// recovered turn can complete while the rest of startup is still running.
	var decisions []*domain.Run
	if r.hooks != nil && r.events != nil {
		decisions, err = r.runs.List(ctx, repository.RunListFilter{PendingEngineDecision: true})
		if err != nil {
			return fmt.Errorf("list pending engine decisions: %w", err)
		}
	}
	recoveryLog := obs.Component("recovery")
	for _, run := range runs {
		if run.ExecutionMode.Normalized() == domain.ExecutionModeImported {
			continue
		}
		// List() returns runs with a pruned column set that omits
		// ResolvedConfig — re-fetch with Get so recoveryParser has the
		// runner type. Skipping this re-fetch silently no-ops recovery
		// (recoveryParser bails when ResolvedConfig is nil), which was
		// the original 2026-04-29 production bug surfaced by the
		// restart-resume integration test.
		full, err := r.runs.Get(ctx, run.ID)
		if err != nil || full == nil {
			recoveryLog.Warn("run hydrate failed", obs.KeyRunID, run.ID.String(), obs.KeyError, errString(err))
			continue
		}
		// Imported transcripts are externally owned, read-only history. Their
		// historical status can be running even though Agent Manager has no
		// executor to reattach; replaying them as managed runs can conflict
		// with the importer's existing event projection.
		if full.ExecutionMode.Normalized() == domain.ExecutionModeImported {
			continue
		}
		if _, err := r.recoverRun(ctx, full, true); err != nil {
			recoveryLog.Warn("run recovery failed", obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
		}
	}

	for _, candidate := range decisions {
		current, err := r.runs.Get(ctx, candidate.ID)
		if err != nil {
			return fmt.Errorf("read pending engine decision: %w", err)
		}
		if current == nil || current.LifecycleVersion != candidate.LifecycleVersion || current.ExecutionMode.Normalized() != domain.ExecutionModeCodecPipe {
			continue
		}
		r.resumeRecoveredGoal(ctx, current, candidate.LifecycleVersion-1)
	}

	pending := domain.RunStatusPending
	pendingRuns, err := r.runs.List(ctx, repository.RunListFilter{Status: &pending})
	if err != nil {
		return err
	}
	for _, run := range pendingRuns {
		if run.ExecutionMode.Normalized() == domain.ExecutionModeImported {
			continue
		}
		if r.pendingRunRecovery == nil {
			recoveryLog.Warn("pending run cannot be re-enqueued; recovery owner is not wired", obs.KeyRunID, run.ID.String())
			continue
		}
		if _, err := r.pendingRunRecovery.RecoverQueuedRun(ctx, run.ID); err != nil {
			recoveryLog.Warn("pending run re-enqueue failed", obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
		}
	}
	return nil
}

// errString returns the error message or "<nil>" when err is nil. Used
// by structured logging sites where err is nullable but we still want a
// stable string representation.
func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

func (r *Reconciler) RecoverRun(ctx context.Context, runID uuid.UUID) (*RecoverResult, error) {
	run, err := r.runs.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, domain.NewNotFoundErrorWithID("Run", runID.String())
	}
	return r.recoverRun(ctx, run, false)
}

// A failed discovery cannot authorize consuming a terminal marker, declaring
// interruption or retiring the identity needed to find a surviving executor.
func (r *Reconciler) requireExecutorExit(ctx context.Context, run *domain.Run, liveReason string) error {
	alive, err := r.probeRunProcess(ctx, run)
	if err != nil {
		return fmt.Errorf("executor exit unconfirmed: %w", err)
	}
	if alive {
		return errors.New(liveReason)
	}
	return nil
}

func (r *Reconciler) recoverRun(ctx context.Context, run *domain.Run, allowTail bool) (_ *RecoverResult, recoveryErr error) {
	if run.ExecutionMode.Normalized() == domain.ExecutionModeImported {
		return &RecoverResult{Run: run, Idempotent: true, Message: "imported history has no Agent Manager executor to recover"}, nil
	}
	defer func() {
		if recoveryErr != nil && run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive && r.isProcessAlive(ctx, run) {
			recoveryErr = fmt.Errorf("recovery outcome unknown; agent-manager owner diagnosis required for run %s transcript %q; live executor retained: %w", run.ID, run.TranscriptPath, recoveryErr)
		}
	}()
	if run.ExecutionMode.Normalized() == domain.ExecutionModeAttached {
		return r.recoverAttachedRun(ctx, run)
	}

	if !run.Status.LivenessPolicy().ExpectsProcess {
		if run.Status == domain.RunStatusComplete && run.ExecutionMode.Normalized() == domain.ExecutionModeInteractive &&
			run.Result != nil && run.Result.Success && run.Result.TerminalReason == "goal_complete" {
			return r.reconcileCompletedInteractiveGoal(ctx, run)
		}
		if run.RunnerPID > 0 || run.RunnerPGID > 0 {
			// Terminal rows may retain historical process identity from a crash
			// that happened after finalization. Do not let that stale identity
			// keep lifecycle admission unknown, but never clear it while the
			// exact tagged executor is still alive.
			if err := r.requireExecutorExit(ctx, run, "terminal run retains a live executor"); err != nil {
				return nil, err
			}
			if clearer, ok := r.runs.(repository.RunRecoveryProcessIdentityClearer); ok {
				cleared, err := clearer.ClearTerminalRunnerProcessIdentity(ctx, run.ID, run.LifecycleVersion, run.OwnerEpoch, int64(run.RunnerPID), int64(run.RunnerPGID))
				if err != nil {
					return nil, err
				}
				if cleared && r.events != nil {
					if err := r.events.Append(ctx, run.ID, domain.NewLogEvent(run.ID, "terminal_runner_identity_retired", fmt.Sprintf("retired absent runner pid=%d pgid=%d during recovery", run.RunnerPID, run.RunnerPGID))); err != nil {
						r.log().Warn("terminal runner identity event append failed", obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
					}
				}
			}
		}
		return &RecoverResult{Run: run, Idempotent: true, Message: "run no longer expects an executor"}, nil
	}
	// Interactive runs use a parallel recovery path: liveness is the web-console
	// session (GetSession), not a local process, and completion is driven by the
	// reattached transcript tailer's turn-boundary debounce, not a bare drain.
	if run.ExecutionMode.Normalized() == domain.ExecutionModeInteractive {
		return r.recoverInteractiveRun(ctx, run, allowTail)
	}

	parser, transcriptPath, state, err := r.recoveryParser(ctx, run)
	if err != nil {
		if errors.Is(err, errNoRecoveryTranscript) {
			return r.recoverWithoutTranscript(ctx, run, err)
		}
		return nil, err
	}
	if parser == nil {
		if err := r.requireExecutorExit(ctx, run, "no transcript parser available for live executor"); err != nil {
			return nil, err
		}
		return r.recordRecoveredInterruption(ctx, run, missingRecoveryParser)
	}

	terminal, err := r.drainTranscript(ctx, run, transcriptPath, state, parser)
	if err != nil {
		return nil, err
	}

	if terminal != nil {
		return r.finalizeRecoveredRun(ctx, run, terminal)
	}

	alive, probeErr := r.probeRunProcess(ctx, run)
	if probeErr != nil {
		return nil, fmt.Errorf("executor exit unconfirmed: %w", probeErr)
	}
	if alive {
		if allowTail {
			if err := r.startTailer(ctx, run, transcriptPath, state, parser); err != nil {
				return nil, err
			}
		}
		return &RecoverResult{Run: run, Recovered: true, Message: fmt.Sprintf("resumed run %s from transcript at offset %d", run.ID, run.TranscriptCursor)}, nil
	}

	// The executor may have written its final line between EOF and the
	// absence probe. Drain from the advanced cursor after confirmed exit.
	terminal, err = r.drainTranscript(ctx, run, transcriptPath, state, parser)
	if err != nil {
		return nil, err
	}
	return r.finalizeRecoveredRun(ctx, run, terminal)
}

func (r *Reconciler) finalizeRecoveredRun(ctx context.Context, run *domain.Run, terminal *runner.TranscriptTerminal) (*RecoverResult, error) {
	if terminal != nil && terminal.Success {
		result, summary, resultErr := r.buildRecoveredResult(ctx, run.ID, true, terminal.ExitCode, "completed")
		if resultErr == nil {
			if result.Selection.Status == domain.FinalOutputSelectionUnavailable && terminal.Summary != nil && terminal.Summary.Description != "" {
				evidence := domain.NewProviderMessageEvent(run.ID, "assistant", terminal.Summary.Description, domain.MessageEventData{
					ProviderOrigin:    "recovery",
					CompletionReason:  "terminal_summary",
					Terminal:          true,
					ProviderEventType: "transcript_terminal",
					RawEvidenceRef:    "transcript:terminal.summary",
				})
				result = domain.ResolveRunResult([]*domain.RunEvent{evidence}, true, terminal.ExitCode, "completed")
				summary = domain.SummaryFromRunResult(result, terminal.Summary.TurnsUsed, terminal.Summary.TokensUsed, terminal.Summary.ContextTokens, terminal.Summary.CostEstimate)
			}
		}
		return r.commitRecoveredTerminalResult(ctx, run, terminal, result, summary)
	}

	if terminal != nil && !terminal.Success {
		result, summary, resultErr := r.buildRecoveredResult(ctx, run.ID, false, terminal.ExitCode, "failed")
		if resultErr != nil {
			result, summary = nil, nil
		}
		return r.commitRecoveredTerminalResult(ctx, run, terminal, result, summary)
	}

	return r.recordRecoveredInterruption(ctx, run, "runner exited before terminal event")
}

func (r *Reconciler) commitRecoveredTerminalResult(ctx context.Context, run *domain.Run, terminal *runner.TranscriptTerminal, result *domain.RunResult, summary *domain.RunSummary) (*RecoverResult, error) {
	runningVersion := run.LifecycleVersion
	run.ExitCode = intPtr(terminal.ExitCode)
	execution := &runner.ExecuteResult{
		Success:      terminal.Success,
		ExitCode:     terminal.ExitCode,
		Summary:      summary,
		Result:       result,
		ErrorMessage: terminal.ErrorMessage,
		SessionID:    run.SessionID,
	}
	var executionErr error
	if !terminal.Success {
		failure := terminal.ErrorMessage
		if failure == "" {
			failure = "recovered terminal failure"
		}
		executionErr = errors.New(failure)
	}
	output := phases.HandleResult(ctx, phases.HandleResultInput{
		Deps: phases.Deps{
			Runs:              r.runs,
			Events:            r.events,
			Broadcaster:       r.broadcaster,
			StructuredResults: r.structuredResults,
			Clock:             r.clock,
		},
		Run:       run,
		Result:    execution,
		ExecErr:   executionErr,
		Sandbox:   r.sandbox,
		SandboxID: run.SandboxID,
	})
	if output.Deferred {
		return nil, fmt.Errorf("recovered result deferred because durable lifecycle state is unavailable")
	}
	current, err := r.runs.Get(ctx, run.ID)
	if err != nil {
		return nil, fmt.Errorf("read recovered run result: %w", err)
	}
	if current == nil || (!current.Status.IsTerminal() && current.Status != domain.RunStatusNeedsReview) {
		return nil, fmt.Errorf("recovered result was not durably finalized")
	}
	if !output.Persisted {
		// A concurrent recovery may have committed the same transcript result
		// while this snapshot was being reconciled. The durable terminal row is
		// authoritative, but this invocation did not win the lifecycle write and
		// must not repeat sandbox lifecycle teardown or terminal notifications.
		return &RecoverResult{Run: current, Idempotent: true, Message: "terminal result was already committed by the current run owner"}, nil
	}
	phases.Finalize(ctx, phases.FinalizeInput{
		Deps: phases.Deps{
			Runs:        r.runs,
			Events:      r.events,
			Broadcaster: r.broadcaster,
			Levers:      r.levers,
			Clock:       r.clock,
		},
		Run:       current,
		SandboxID: current.SandboxID,
		Sandbox:   r.sandbox,
	})
	r.markProjectionPending(ctx, current)
	if terminal.Success && r.resumeRecoveredGoal(ctx, current, runningVersion) {
		// A continuation can already own the run. Do not hand callers the
		// completed snapshot of the invocation it superseded.
		latest, readErr := r.runs.Get(ctx, current.ID)
		if readErr != nil {
			return nil, fmt.Errorf("read recovered goal decision: %w", readErr)
		}
		return &RecoverResult{Run: latest, Recovered: true, Message: "recovered invocation and evaluated its managed goal"}, nil
	}
	return &RecoverResult{Run: current, Recovered: true, Message: "recovered terminal result through normal run lifecycle"}, nil
}

// Only the winner of the terminal lifecycle write may transfer an admitted
// engine turn back to the driver. A manual turn can share its session and
// kernel, so the session activation alone is insufficient.
func (r *Reconciler) resumeRecoveredGoal(ctx context.Context, run *domain.Run, runningVersion int64) bool {
	if r.hooks == nil || r.events == nil || run.Status != domain.RunStatusComplete ||
		run.EngineGoalLifecycle == nil || *run.EngineGoalLifecycle != runningVersion ||
		run.LifecycleVersion != runningVersion+1 || run.SessionID == "" ||
		!managedEngineGoal(run) || !hasEngineGoalContract(run) || researchDeadline(run) == nil {
		return false
	}
	if !phases.ActiveResearchSession(ctx, r.events, run) {
		return false
	}
	brief := run.ResolvedConfig.WorkerBrief
	if brief == "" {
		brief = run.CharterPath
	}
	version := run.LifecycleVersion
	r.hooks.driveGoalLoopAt(phases.WithEngineGoalTurn(ctx), run, brief, &version)
	return true
}

func (r *Reconciler) recoverWithoutTranscript(ctx context.Context, run *domain.Run, transcriptErr error) (*RecoverResult, error) {
	alive, err := r.probeRunProcess(ctx, run)
	if alive || err != nil {
		return nil, errors.Join(transcriptErr, err)
	}
	return r.recordRecoveredInterruption(ctx, run, missingRecoveryTranscript)
}

func (r *Reconciler) recordRecoveredInterruption(ctx context.Context, run *domain.Run, message string) (*RecoverResult, error) {
	now := r.now()
	// A dead executor without a terminal transcript is not evidence of an
	// ordinary provider failure. Preserve the run as a resumable interruption
	// so an operator/supervisor can reconcile the missing boundary and continue
	// the same session. This is deliberately distinct from a terminal failure:
	// the transcript may contain accepted progress or an external effect whose
	// outcome was not observed by Agent Manager.
	run.Status = domain.RunStatusNeedsReview
	run.TerminalClass = domain.RunTerminalClassInterruption
	run.StopReason = domain.RunStopReasonCrash
	run.LastHandoff = message
	run.ErrorMsg = message
	run.EndedAt = &now
	run.UpdatedAt = now
	if err := r.runs.Update(ctx, run); err != nil {
		return nil, err
	}
	r.markProjectionPending(ctx, run)
	if r.broadcaster != nil {
		r.broadcaster.BroadcastRunStatus(ctx, run)
	}
	return &RecoverResult{Run: run, Recovered: true, Message: message}, nil
}

// markProjectionPending records the durable needs-projection mark for a run
// the Reconciler wrote to a terminal (or review) state directly, so these
// writes reach the read model like lifecycle transitions do.
func (r *Reconciler) markProjectionPending(ctx context.Context, run *domain.Run) {
	if r.hooks != nil {
		r.hooks.projectTerminalInvocationReadModel(ctx, run)
	}
}

func (r *Reconciler) drainTranscript(ctx context.Context, run *domain.Run, transcriptPath string, state *runstate.Snapshot, parser runner.TranscriptParser) (*runner.TranscriptTerminal, error) {
	runStateRoot := ""
	if state != nil {
		var err error
		runStateRoot, err = r.resolveRunStateRoot(ctx)
		if err != nil {
			return nil, err
		}
	}
	sink := r.recoveryEventSink(ctx, run.ID)
	transcriptParser := parser
	if factory, ok := parser.(runner.TranscriptParserFactory); ok {
		transcriptParser = factory.NewTranscriptParser()
	}
	if setter, ok := transcriptParser.(runner.TranscriptModelSetter); ok {
		setter.SetTranscriptModel(runTranscriptModel(run))
	}
	if setter, ok := transcriptParser.(runner.TranscriptBillingSetter); ok {
		setter.SetTranscriptBilling(run.Billing)
	}
	// The drain resumes at the persisted cursor, past the session's first
	// line; its usage reports must still name the session they count.
	if setter, ok := transcriptParser.(runner.TranscriptSessionSetter); ok {
		setter.SetTranscriptSession(run.SessionID, run.TranscriptCursor == 0)
	}
	persistedSessionID := run.SessionID
	restorer, _ := transcriptParser.(runner.TranscriptCursorRestorer)
	_, terminal, err := runner.Consume(ctx, runner.ConsumeArgs{
		Restorer:   restorer,
		RunID:      run.ID,
		Transcript: transcriptPath,
		StartAt:    run.TranscriptCursor,
		ParseFn: func(runID uuid.UUID, line string) runner.TranscriptParseResult {
			return transcriptParser.ParseTranscriptLine(runID, line)
		},
		EventSink: sink,
		OnTerminal: func(_ *runner.TranscriptTerminal) error {
			// A transcript may retain an earlier attempt's terminal/deadline.
			// Until the positively identified process exits, do not consume
			// that boundary or use it to settle the current lifecycle. Consume
			// calls this before OnAdvance, preserving it for later diagnosis.
			if err := r.requireExecutorExit(ctx, run, "terminal transcript evidence conflicts with a live executor"); err != nil {
				return err
			}
			return nil
		},
		OnAdvance: func(cursor, lastSeq int64) error {
			if cursor > run.TranscriptCursor {
				run.TranscriptCursor = cursor
			}
			if lastSeq > run.TranscriptLastSeq {
				run.TranscriptLastSeq = lastSeq
			}
			updated, err := r.runs.UpdateRunnerStreamState(ctx, run)
			if err != nil {
				return err
			}
			if !updated {
				return domain.NewStateError("Run", "superseded", "recover transcript", "lifecycle writer changed")
			}
			if state != nil {
				s, err := runstate.Open(run.ID, runstate.OpenOptions{
					RootDir:    runStateRoot,
					RunnerType: run.ResolvedConfig.RunnerType,
					WorkingDir: state.Meta.WorkingDir,
					StartedAt:  state.Meta.StartedAt,
					OnWrite: func() {
						if r.runStateResolver != nil {
							r.runStateResolver.RecordWrite(ctx)
						}
					},
				})
				if err == nil {
					_ = s.PersistCursor(run.TranscriptCursor, run.TranscriptLastSeq)
					_ = s.Close()
				}
			}
			return nil
		},
		OnSessionID: func(sessionID string) error {
			if sessionID == "" || persistedSessionID == sessionID {
				return nil
			}
			run.SessionID = sessionID
			updated, err := r.runs.UpdateRunnerStreamState(ctx, run)
			if err == nil && !updated {
				return domain.NewStateError("Run", "superseded", "recover transcript", "lifecycle writer changed")
			}
			if err == nil {
				persistedSessionID = sessionID
			}
			return err
		},
	})
	return terminal, err
}

func runTranscriptModel(run *domain.Run) string {
	if run == nil {
		return ""
	}
	if run.ResolvedConfig != nil && run.ResolvedConfig.Model != "" {
		return run.ResolvedConfig.Model
	}
	if run.ActualModel != "" {
		return run.ActualModel
	}
	return run.RequestedModel
}

func (r *Reconciler) recoveryParser(ctx context.Context, run *domain.Run) (runner.TranscriptParser, string, *runstate.Snapshot, error) {
	if run.ResolvedConfig == nil {
		return nil, "", nil, nil
	}
	rr, err := r.runners.Get(run.ResolvedConfig.RunnerType)
	if err != nil {
		return nil, "", nil, err
	}
	parser, ok := rr.(runner.TranscriptParser)
	if !ok {
		return nil, "", nil, nil
	}

	transcriptPath := run.TranscriptPath
	var state *runstate.Snapshot
	if transcriptPath != "" {
		root, rootErr := r.resolveRunStateRoot(ctx)
		if rootErr != nil {
			return nil, "", nil, rootErr
		}
		if snapshot, err := runstate.Load(run.ID, root); err == nil {
			state = snapshot
		}
		return parser, transcriptPath, state, nil
	}

	if run.ResolvedConfig.RunnerType == domain.RunnerTypeClaudeCode && run.SessionID != "" {
		fallback, err := findClaudeNativeTranscript(run.SessionID)
		if err == nil {
			return parser, fallback, state, nil
		}
	}

	return parser, "", state, fmt.Errorf("run %s: %w", run.ID, errNoRecoveryTranscript)
}

// recoveryEventSink builds a reattached run's sink through the one
// constructor with the orchestrator's hook set (wired by SetReconciler), so a
// recovered tail records quota and enforces token caps like a live one.
func (r *Reconciler) recoveryEventSink(ctx context.Context, runID uuid.UUID) runner.EventSink {
	return newRunEventSink(ctx, r.hooks, r.events, r.broadcaster, runID)
}

func (r *Reconciler) startTailer(ownerCtx context.Context, run *domain.Run, transcriptPath string, state *runstate.Snapshot, parser runner.TranscriptParser) error {
	if transcriptPath == "" {
		return fmt.Errorf("cannot attach recovery without a transcript path")
	}
	attacher, ok := r.runs.(repository.RunRecoveryAttacher)
	if !ok {
		return fmt.Errorf("run repository does not support guarded recovery attachment")
	}

	r.recoveryMu.Lock()
	if r.recoveryClosed {
		r.recoveryMu.Unlock()
		return domain.NewStateError("Reconciler", "stopped", "attach recovery", "recovery observers are closed")
	}
	previousCancel, previousOwner := r.tailers[run.ID], r.tailerOwners[run.ID]
	ctx, cancel := context.WithCancel(context.WithoutCancel(ownerCtx))
	r.tailers[run.ID] = cancel
	if r.tailerOwners == nil {
		r.tailerOwners = make(map[uuid.UUID]context.Context)
	}
	r.tailerOwners[run.ID] = ctx
	attachedAt := r.now().UTC()
	var attached bool
	var err error
	if claimer, ok := r.runs.(repository.RunRecoveryOwnerClaimer); ok {
		var epoch int64
		epoch, attached, err = claimer.ClaimRecoveryOwnership(ownerCtx, run.ID, run.LifecycleVersion, r.ownerIdentity, attachedAt)
		if err == nil && attached {
			run.OwnerIdentity = r.ownerIdentity
			run.OwnerEpoch = epoch
		}
	} else {
		attached, err = attacher.AttachRecovery(ownerCtx, run.ID, run.LifecycleVersion, attachedAt)
	}
	if err != nil || !attached {
		cancel()
		delete(r.tailers, run.ID)
		delete(r.tailerOwners, run.ID)
		if previousCancel != nil {
			r.tailers[run.ID], r.tailerOwners[run.ID] = previousCancel, previousOwner
		}
		r.recoveryMu.Unlock()
		if err != nil {
			return err
		}
		return domain.NewStateError("Run", "superseded", "attach recovery", "run lifecycle or cancellation changed before attachment")
	}
	if previousCancel != nil {
		previousCancel()
	}
	// Update only the returned snapshot's attachment fields. The repository
	// deliberately preserves all progress, accounting and transcript evidence.
	run.EndedAt, run.ExitCode = nil, nil
	run.ErrorMsg, run.TerminalClass, run.StopReason = "", "", ""
	if run.LastHeartbeat == nil || run.LastHeartbeat.Before(attachedAt) {
		run.LastHeartbeat = &attachedAt
	}
	r.recoveryWorkers.Add(1)
	r.recoveryMu.Unlock()

	go func() {
		defer r.recoveryWorkers.Done()
		defer cancel()
		defer func() {
			r.recoveryMu.Lock()
			if r.tailerOwners[run.ID] == ctx {
				delete(r.tailers, run.ID)
				delete(r.tailerOwners, run.ID)
			}
			r.recoveryMu.Unlock()
		}()
		// Log-only containment: the process may still be healthy, so the run
		// must not be failed here; the stale sweep is the backstop.
		defer obs.RecoverToFailure("recovery transcript tailer", nil)

		ticker := time.NewTicker(r.levers.Recovery.TranscriptTailInterval)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			// A tailer owns one lifecycle, never a mutable snapshot retained
			// through a park or subsequent continuation.
			current, err := r.runs.Get(ctx, run.ID)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				var databaseError *domain.DatabaseError
				if !errors.As(err, &databaseError) || !databaseError.IsTransient {
					r.log().Warn("recovery transcript observation stopped", obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
					return
				}
				r.log().Warn("recovery transcript observation retry scheduled", obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					continue
				}
			}
			if current.LifecycleVersion != run.LifecycleVersion || !current.Status.LivenessPolicy().ExpectsProcess {
				return
			}
			// The recovery decision owns the exit observation. A second probe
			// can race process exit and strand the last transcript lines.
			result, err := r.recoverRun(ctx, current, false)
			if err == nil && result != nil && result.Run != nil && (result.Run.LifecycleVersion != run.LifecycleVersion || !result.Run.Status.LivenessPolicy().ExpectsProcess) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			_, _ = transcriptPath, state
			_, _ = parser, run
		}
	}()
	return nil
}

func (r *Reconciler) buildRecoveredResult(ctx context.Context, runID uuid.UUID, success bool, exitCode int, terminalReason string) (*domain.RunResult, *domain.RunSummary, error) {
	return resolvePersistedRunResult(ctx, r.events, runID, success, exitCode, terminalReason)
}

func findClaudeNativeTranscript(sessionID string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	pattern := filepath.Join(home, ".claude", "projects", "*", sessionID+".jsonl")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return "", fmt.Errorf("native claude transcript not found for session %s", sessionID)
	}
	best := matches[0]
	bestInfo, _ := os.Stat(best)
	for _, match := range matches[1:] {
		info, err := os.Stat(match)
		if err == nil && bestInfo != nil && info.ModTime().After(bestInfo.ModTime()) {
			best = match
			bestInfo = info
		}
	}
	return best, nil
}

func intPtr(v int) *int {
	return &v
}

// cleanupRestingRunStateDirs covers runs whose process has exited but which
// are not terminal. needs_review waits for an operator: its caches go after the
// grace period, and the whole directory once the review is untouched past the
// stale window. parked waits on an await handle and wake resumes its session
// home, so only its regenerable caches are ever removed.
func (r *Reconciler) cleanupRestingRunStateDirs(ctx context.Context, root string, now time.Time) {
	staleDays := r.levers.Storage.StaleRunStateRetentionDays
	for _, status := range []domain.RunStatus{domain.RunStatusNeedsReview, domain.RunStatusParked} {
		if status.LivenessPolicy().ExpectsProcess {
			continue
		}
		runs, err := r.runs.List(ctx, repository.RunListFilter{Status: &status})
		if err != nil {
			continue
		}
		for _, run := range runs {
			if run == nil || r.recoveryTailerActive(run.ID) {
				continue
			}
			runDir, err := runstate.RunDir(root, run.ID)
			if err != nil {
				continue
			}
			idle := now.Sub(run.UpdatedAt)
			switch {
			case status == domain.RunStatusNeedsReview && staleDays > 0 && idle >= time.Duration(staleDays)*24*time.Hour:
				_ = os.RemoveAll(runDir)
			case idle >= runStateCacheGrace:
				_ = PruneRunnerCaches(runDir)
			}
		}
	}
}

// recoveryTailerActive reports whether a recovery tailer is following this
// run's transcript; its state is in use regardless of the run's status.
func (r *Reconciler) recoveryTailerActive(runID uuid.UUID) bool {
	r.recoveryMu.Lock()
	defer r.recoveryMu.Unlock()
	_, active := r.tailers[runID]
	return active
}

// runStateCacheGrace is how long a run that stopped keeps its downloaded runner
// caches, so a prompt follow-up turn does not immediately fetch them again.
const runStateCacheGrace = time.Hour

// Directory retention uses hour/day thresholds; scanning the retained corpus
// on each seconds-scale liveness cycle adds no useful recovery evidence.
const runStateCleanupInterval = 15 * time.Minute

func (r *Reconciler) cleanupRunStateDirsIfDue(ctx context.Context) {
	now := r.now()
	r.recoveryMu.Lock()
	elapsed := now.Sub(r.lastRunStateCleanup)
	if !r.lastRunStateCleanup.IsZero() && elapsed >= 0 && elapsed < runStateCleanupInterval {
		r.recoveryMu.Unlock()
		return
	}
	r.lastRunStateCleanup = now
	r.recoveryMu.Unlock()
	r.cleanupRunStateDirs(ctx)
}

func (r *Reconciler) cleanupRunStateDirs(ctx context.Context) {
	now := r.now()
	cutoff := now.Add(-time.Duration(r.levers.Storage.RunStateRetentionDays) * 24 * time.Hour)
	root, rootErr := r.resolveRunStateRoot(ctx)
	if rootErr != nil {
		r.log().Warn("run-state retention skipped: root unavailable", obs.KeyError, rootErr.Error())
		return
	}
	// Unknown is terminal: imported history without a trustworthy terminal
	// signal has no process and never resumes, so its directory ages out like
	// any other finished run's.
	statuses := []domain.RunStatus{
		domain.RunStatusComplete,
		domain.RunStatusFailed,
		domain.RunStatusCancelled,
		domain.RunStatusUnknown,
	}
	for _, status := range statuses {
		runs, err := r.runs.List(ctx, repository.RunListFilter{Status: &status})
		if err != nil {
			continue
		}
		for _, run := range runs {
			if run == nil || r.recoveryTailerActive(run.ID) {
				continue
			}
			terminalAt := run.UpdatedAt
			if run.EndedAt != nil && !run.EndedAt.IsZero() {
				terminalAt = *run.EndedAt
			}
			runDir, err := runstate.RunDir(root, run.ID)
			if err != nil {
				continue
			}
			switch {
			case !terminalAt.After(cutoff):
				_ = os.RemoveAll(runDir)
			case now.Sub(terminalAt) >= runStateCacheGrace:
				_ = PruneRunnerCaches(runDir)
			}
		}
	}
	r.cleanupRestingRunStateDirs(ctx, root, now)

	// Rows can disappear before their private state directory (for example a
	// failed transaction or a manually deleted run). Sweep those orphaned UUID
	// directories by age as well; row-driven cleanup alone can never reclaim
	// them.
	runs, err := r.runs.List(ctx, repository.RunListFilter{})
	if err != nil {
		r.log().Warn("run-state orphan retention skipped: list runs failed", obs.KeyError, err.Error())
		return
	}
	known := make(map[string]struct{}, len(runs))
	live := make(map[uuid.UUID]bool, len(runs))
	for _, run := range runs {
		if run != nil {
			known[run.ID.String()] = struct{}{}
			live[run.ID] = true
		}
	}
	if err := SweepOrphanedSkillScopes(root, live); err != nil {
		r.log().Warn("skill-scope orphan sweep failed", obs.KeyError, err.Error())
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			r.log().Warn("run-state orphan retention skipped: list root failed", obs.KeyError, err.Error())
		}
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := uuid.Parse(entry.Name()); err != nil {
			continue
		}
		if _, exists := known[entry.Name()]; exists {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			r.log().Warn("remove orphaned run-state directory failed", "runDir", entry.Name(), obs.KeyError, err.Error())
		}
	}
}

// Attached sessions have an external process owner, never a managed transcript
// executor. Periodic attached liveness owns exit detection. The sole repair here
// corrects the former parser-based interruption after proving the same session.
func (r *Reconciler) recoverAttachedRun(ctx context.Context, run *domain.Run) (*RecoverResult, error) {
	unchanged := &RecoverResult{Run: run, Idempotent: true, Message: "attached session retained under its external process owner"}
	if run.Status != domain.RunStatusNeedsReview || run.ErrorMsg != missingRecoveryParser || run.TerminalClass != domain.RunTerminalClassInterruption || run.StopReason != domain.RunStopReasonCrash || run.Result != nil || run.Summary != nil || run.ApprovalState != domain.ApprovalStateNone || run.ParentRunID != nil || run.CancelRequestedAt != nil || run.IdentityTokenRevokedAt != nil {
		return unchanged, nil
	}
	store, ok := r.runs.(repository.AttachedRunRecoveryRepository)
	if !ok || r.sessionBindingProofReader == nil {
		return nil, fmt.Errorf("attached session recovery owner proof unavailable")
	}
	proof, err := r.sessionBindingProofReader.ReadSessionBinding(ctx, SessionBindingRequest{RunID: run.ID, HarnessSessionID: run.HarnessSessionID, WebConsoleSessionID: run.WebConsoleSessionID, HarnessKind: run.HarnessKind, ProcessID: run.RunnerPID})
	if err != nil {
		// The CLI proof reader exposes only a fixed allowlist of owner failure
		// categories. Preserve those for recovery diagnostics without logging
		// subprocess stderr or arbitrary reader errors.
		var reason bindingProofReason
		if errors.As(err, &reason) {
			return nil, fmt.Errorf("attached session recovery binding unavailable: %w", reason)
		}
		return nil, fmt.Errorf("attached session recovery binding unavailable")
	}
	if proof.Binding.PID != run.RunnerPID || !validSessionBindingTuple(proof, run.ID, run.HarnessSessionID, run.WebConsoleSessionID, run.HarnessKind, proof.Binding) {
		return nil, fmt.Errorf("attached session recovery binding mismatch")
	}
	restored, err := store.RestoreAttachedRun(ctx, run, r.now().UTC())
	if err != nil {
		return nil, err
	}
	if !restored {
		return nil, domain.NewStateError("Run", "superseded", "restore attached session", "lifecycle or process binding changed")
	}
	current, err := r.runs.Get(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	if r.events != nil {
		if err := r.events.Append(ctx, run.ID, domain.NewLogEvent(run.ID, "attached_session_restored", "restored external session after verified live binding; parser recovery does not own this process")); err != nil {
			r.log().Warn("attached recovery event append failed", obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
		}
	}
	if r.broadcaster != nil {
		r.broadcaster.BroadcastRunStatus(ctx, current)
	}
	return &RecoverResult{Run: current, Recovered: true, Message: "restored the same verified live attached session"}, nil
}
