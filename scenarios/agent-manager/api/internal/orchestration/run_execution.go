// This file coordinates agent execution after a run has been created.
package orchestration

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/webconsole"
	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/interactive"
	"agent-manager/internal/orchestration/obs"
	"agent-manager/internal/orchestration/phases"
	"agent-manager/internal/orchestration/spawn"
	"agent-manager/internal/promptmanager"
	"agent-manager/internal/runstate"

	"agent-manager/internal/identity"

	"github.com/google/uuid"
)

// executeRun handles the actual agent execution (runs in background).
// This delegates to RunExecutor for the actual work. `started` is the
// spawn dispatcher's slot-release callback, fired the moment the run
// reaches RunStatusRunning so the next queued run can begin its
// codex-bootstrap window.
func (o *Orchestrator) executeRun(ctx context.Context, run *domain.Run, task *domain.Task, profile *domain.AgentProfile, prompt string, systemPrompt string, existingSandboxWorkDir string, attachments []runner.Attachment, customEnv map[string]string, started spawn.StartedFn) {
	if o.deliveryEfforts != nil {
		pressure, err := o.deliveryEfforts.DeliveryInitialContext(ctx, run)
		if err != nil {
			started()
			phases.FailWithError(ctx, phases.FailWithErrorInput{Deps: phases.Deps{Runs: o.runs, Events: o.events, Broadcaster: o.broadcaster}, Run: run, Err: err})
			return
		}
		// Refresh the owner clock when a queued run actually starts.
		systemPrompt += pressure
	}
	// Interactive runs take the parallel execution path: agent-manager launches
	// the real interactive CLI in a web-console session and tails its transcript
	// to completion, instead of owning a codec stdout pipe. Selected by the run's
	// ExecutionMode (design §1).
	if run.ExecutionMode.Normalized() == domain.ExecutionModeInteractive {
		o.executeInteractiveRun(ctx, run, task, profile, interactiveInitialPrompt(systemPrompt, prompt), started)
		return
	}

	// Codec-pipe runners have no native objective channel, so the engine-owned
	// completion contract is delivered as exactly one prompt suffix. Interactive
	// runs decide inside executeInteractiveRun between /goal and this suffix.
	originalPrompt := prompt
	if goalLoopApplies(run, GoalLoopEnabled(o.runLevers())) {
		ctx = phases.WithEngineGoalTurn(ctx)
		prompt = strings.TrimSpace(prompt) + "\n\n" + GoalMarkerInstruction
	}
	prompt = initialPromptWithUntil(run, prompt)

	runStateRoot, err := o.resolveRunStateRoot(ctx)
	if err != nil {
		started()
		phases.FailWithError(ctx, phases.FailWithErrorInput{Deps: phases.Deps{Runs: o.runs, Events: o.events, Broadcaster: o.broadcaster}, Run: run, Err: fmt.Errorf("resolve run state root: %w", err)})
		return
	}
	executor := o.newRunExecutor(ctx, run, task, profile, prompt, systemPrompt, runStateRoot, started)
	if source, ok := o.promptClient.(promptmanager.SourceClient); ok {
		executor.WithSkillSource(source)
	}

	if o.healthStore != nil {
		executor.WithModelHealthReporter(newHealthMarkerAdapter(ctx, o.healthStore, run.ID.String()))
	}
	if run.SandboxID != nil {
		workDir := existingSandboxWorkDir
		if workDir == "" && o.sandbox != nil {
			if resolved, err := o.sandbox.GetWorkspacePath(ctx, *run.SandboxID); err == nil {
				workDir = resolved
			}
		}
		executor.WithExistingSandbox(*run.SandboxID, workDir)
	}
	if len(attachments) > 0 {
		executor.WithAttachments(attachments)
	}
	if len(customEnv) > 0 {
		executor.WithCustomEnvironment(customEnv)
	}
	executor.Execute(ctx)
	// A parked run keeps its attempt open — the wake leg owns the lifecycle.
	if executor.parked {
		return
	}
	o.driveGoalLoop(ctx, run, originalPrompt)
	// Completion-driven advance: a workflow run just reached terminal (a parked
	// run keeps its attempt open — the wake leg nudges when it later completes).
	o.nudgeWorkflowForRun(ctx, run.ID)
}

// newRunExecutor owns the configuration shared by fresh and resumed turns.
// Each path adds only its own checkpoint, runner-policy, and workspace
// inputs after this common wiring.
func (o *Orchestrator) newRunExecutor(ctx context.Context, run *domain.Run, task *domain.Task, profile *domain.AgentProfile, prompt, systemPrompt, runStateRoot string, started spawn.StartedFn) *RunExecutor {
	executor := NewRunExecutor(
		o.runs,
		o.runners,
		o.sandbox,
		o.events,
		run,
		task,
		profile,
		prompt,
		systemPrompt,
	)
	executor.hooks = o
	executor.WithClock(o.now)
	executor.WithIdentitySecret(o.identitySecret)
	executor.WithStoreOwnerID(o.storeOwnerID)
	executor.WithTreasurySessionKeyStore(o.treasurySessionKeys)
	executor.WithTerminalObserver(func(terminalCtx context.Context, terminalRun *domain.Run) {
		o.projectTerminalInvocationReadModel(terminalCtx, terminalRun)
		o.revokeTerminalCredentialUse(terminalCtx, terminalRun)
	})
	executor.WithRunStateRoot(runStateRoot)
	executor.WithRunStateWriteObserver(func() { o.recordRunStateWrite(ctx) })
	executor.WithStructuredResultResolver(o.structuredResults)
	executor.WithApprovalNotifier(o)
	// Apply orchestration-settings overrides to executor levers when a store
	// is wired. Defaults come from config.DefaultLevers().
	if levers, ok := o.executorLevers(); ok {
		executor.WithLevers(levers)
	}
	if o.checkpoints != nil {
		executor.WithCheckpointRepository(o.checkpoints)
	}
	if o.broadcaster != nil {
		executor.WithBroadcaster(o.broadcaster)
	}
	if o.workspaceSandbox != nil {
		executor.WithWorkspaceSandboxEnsurer(o.workspaceSandbox)
	}
	executor.WithOnRunning(started)
	return executor
}

// interactiveInitialPrompt reconstructs the single-channel prompt to type into
// an interactive CLI. The codec-pipe path splits a task into a system prompt
// (instructions) and a user message (context + question); an interactive CLI
// launched raw has no separate system channel, so both halves are recombined
// into one prompt. When there is no system prompt (the common no-attachment
// case) the user message already carries the full task.
func interactiveInitialPrompt(systemPrompt, userMessage string) string {
	systemPrompt = strings.TrimSpace(systemPrompt)
	userMessage = strings.TrimSpace(userMessage)
	switch {
	case systemPrompt == "":
		return userMessage
	case userMessage == "":
		return systemPrompt
	default:
		return systemPrompt + "\n\n" + userMessage
	}
}

// initialPromptWithUntil builds the prompt-carried completion form used by
// codec-pipe runs and interactive runs whose full condition is not available
// verbatim in the native goal field or whose native delivery needs fallback.
func initialPromptWithUntil(run *domain.Run, prompt string) string {
	if run == nil || run.ResolvedConfig == nil || strings.TrimSpace(run.ResolvedConfig.Until) == "" {
		return prompt
	}
	until := strings.TrimSpace(run.ResolvedConfig.Until)
	return strings.TrimSpace(prompt) +
		"\n\nCompletion contract (engine-owned): stop only when this test is satisfied:\n" + until
}

// nativeObjectiveFor is the native goal objective for an interactive run whose
// runner declares native objective support for the run's sandbox, or "".
// runner.NativeGoalObjectiveFor decides between the full `until` and the short
// delegation; the task prompt carries the full `until` whenever it is delegated.
func nativeObjectiveFor(run *domain.Run, caps runner.Capabilities) string {
	if run == nil || run.ResolvedConfig == nil || strings.TrimSpace(run.ResolvedConfig.Until) == "" {
		return ""
	}
	sandbox := string(run.InteractiveSandboxMode())
	for _, capability := range caps.SpawnCapabilities {
		if capability.ExecutionMode != string(domain.ExecutionModeInteractive) || !capability.NativeObjective {
			continue
		}
		for _, mode := range capability.SandboxModes {
			if mode == sandbox {
				return runner.NativeGoalObjectiveFor(run.ResolvedConfig.RunnerType, run.ResolvedConfig.Until)
			}
		}
	}
	return ""
}

// initialNativeGoalOrigin uses only the immutable server-owned admission. An
// explicitly requested completion contract accepted from an authorized caller
// is user-directed even when that caller is delegated; this does not make the
// caller human or grant a new operation. Defaults, inherited objectives and
// historical rows without admission evidence never acquire that provenance.
// A standing service grant alone proves authorization, not user-directed intent.
func initialNativeGoalOrigin(run *domain.Run) webconsole.NativeGoalOrigin {
	if run == nil || run.ResolvedConfig == nil || run.ResolvedConfig.Admission == nil {
		return webconsole.NativeGoalAutomatic
	}
	config := run.ResolvedConfig
	admission := config.Admission
	caller := admission.CreateCaller
	if admission.RequestedGoalMode != "until" || strings.TrimSpace(config.Until) == "" || admission.EffectiveUntil != config.Until || caller == nil || strings.TrimSpace(caller.Subject) == "" || caller.Subject != run.OwnerSubject {
		return webconsole.NativeGoalAutomatic
	}
	switch caller.Kind {
	case "human", "run", "agent-baseline", "operation-grant", researchDispatchCallerKind:
		return webconsole.NativeGoalUserDirected
	default:
		return webconsole.NativeGoalAutomatic
	}
}

// nativeGoalPointer avoids duplicating a completion contract the native goal
// carries in full. A delegated native goal keeps the full task-prompt copy.
const nativeGoalPointer = "\n\nYour goal is installed with /goal; the finish line is its text."

// executeInteractiveRun drives an interactive run to completion via the
// interactive.Coordinator: it launches the real interactive CLI in a web-console
// session, tails the agent-owned transcript, and finalizes the run on the
// terminal marker (design §1). It is the parallel path to the codec-pipe
// RunExecutor and leaves the Continue/Stop seam (Substrate.Stop, SendText) for
// Phase 5.
func (o *Orchestrator) executeInteractiveRun(ctx context.Context, run *domain.Run, task *domain.Task, profile *domain.AgentProfile, initialPrompt string, started spawn.StartedFn) {
	// The spawn slot must be released even if we fail before reaching Running.
	releaseOnce := sync.Once{}
	release := func() {
		if started != nil {
			releaseOnce.Do(started)
		}
	}
	defer release()

	if o.interactiveSessions == nil {
		o.failInteractiveRun(ctx, run, "interactive execution mode is not configured (no web-console session controller wired)")
		return
	}
	if run.ResolvedConfig == nil {
		o.failInteractiveRun(ctx, run, "interactive run has no resolved config")
		return
	}
	if !interactive.SupportsInteractive(run.ResolvedConfig.RunnerType) {
		o.failInteractiveRun(ctx, run, fmt.Sprintf("runner %q is not supported in interactive mode", run.ResolvedConfig.RunnerType))
		return
	}
	// Recheck at launch, including retained rows admitted by older versions.
	// Reading/recovering a running session does not invoke this launch gate.
	if err := validateExecutionContainment(run.ExecutionMode, run.InteractiveSandboxMode(), run.ResolvedConfig); err != nil {
		o.failInteractiveRun(ctx, run, err.Error())
		return
	}
	// The interactive coordinator's first invocation CAS expects a durable
	// Starting owner. Codec-pipe execution records this transition in its
	// executor; interactive execution must do so before preparing or launching
	// the external Web Console session.
	if run.Status == domain.RunStatusPending {
		now := o.now()
		run.StartedAt = &now
		starting, transitionErr := o.applyRunStatusTransition(ctx, RunStatusTransitionInput{
			Run:           run,
			NewStatus:     domain.RunStatusStarting,
			Phase:         domain.RunPhaseInitializing,
			Reason:        "Interactive run starting",
			LastHeartbeat: &now,
		})
		if starting == nil {
			reason := "run transition was not committed"
			if transitionErr != nil {
				reason = transitionErr.Error()
			}
			obs.Component("interactive").Warn("interactive run could not enter Starting before launch",
				obs.KeyRunID, run.ID.String(), obs.KeyError, reason)
			return
		}
		run = starting
		if transitionErr != nil {
			// The run-row transition committed; only its event publication failed.
			// Continue the owned launch while keeping the missing event visible.
			obs.Component("interactive").Warn("interactive Starting status committed but event publication failed",
				obs.KeyRunID, run.ID.String(), obs.KeyError, transitionErr.Error())
		}
	} else if run.Status != domain.RunStatusStarting {
		// A stale dispatch must not launch a run that has already moved to a
		// different lifecycle state. In particular, do not write a failure over
		// the newer owner through failInteractiveRun.
		obs.Component("interactive").Warn("interactive dispatch refused outside Pending or Starting",
			obs.KeyRunID, run.ID.String(), "status", string(run.Status))
		return
	}

	runStateRoot, err := o.resolveRunStateRoot(ctx)
	if err != nil {
		o.failInteractiveRun(ctx, run, "resolve interactive run state: "+err.Error())
		return
	}

	var workDir string
	if run.RunMode == domain.RunModeSandboxed {
		setup, err := phases.SetupWorkspace(ctx, phases.SetupWorkspaceInput{
			Deps: phases.Deps{Runs: o.runs, Events: o.events, Broadcaster: o.broadcaster, Levers: o.runLevers(), WorkspaceSandbox: o.workspaceSandbox},
			Run:  run, Task: task, Sandbox: o.sandbox, RunStateRoot: runStateRoot,
		})
		if err != nil {
			o.failInteractiveRun(ctx, run, fmt.Sprintf("prepare protected interactive tracking workspace: %v", err))
			return
		}
		run.SandboxID = setup.SandboxID
		workDir = setup.WorkDir
	} else {
		var err error
		workDir, err = phases.UseInPlaceWorkspace(task)
		if err != nil {
			o.failInteractiveRun(ctx, run, fmt.Sprintf("resolve interactive working directory: %v", err))
			return
		}
	}
	runDir, err := runstate.RunDir(runStateRoot, run.ID)
	if err != nil {
		o.failInteractiveRun(ctx, run, "resolve interactive run state: "+err.Error())
		return
	}

	coord := interactive.NewCoordinator(interactive.CoordinatorDeps{
		RecoveryReceipts: o.idempotency,
		Substrate:        interactive.NewSubstrate(o.interactiveSessions, interactive.RegistryLaunchInfo(o.runners)),
		Tailer:           interactive.NewTailer(interactive.RegistryParser(o.runners)),
		Sessions:         o.interactiveSessions,
		Runs:             o.runs,
		MintIdentityToken: func(mintCtx context.Context, mintRun *domain.Run, sessionID string) (string, error) {
			if len(o.identitySecret) == 0 {
				return "", fmt.Errorf("agent identity signing is not configured")
			}
			// Generate against a value copy: a failed persistence/readback must not
			// leave an unverified replacement hash on the coordinator's live run.
			mintedRun := *mintRun
			meta := workflowIdentityMeta(mintRun.CustomEnv)
			meta["web_console_session_id"] = sessionID
			token := phases.GenerateIdentityToken(mintCtx, phases.GenerateIdentityTokenInput{
				Deps: phases.Deps{Runs: o.runs, Events: o.events, Broadcaster: o.broadcaster, Clock: o.now},
				Run:  &mintedRun, Profile: profile, Task: task, Secret: o.identitySecret,
				RequestedScopes: mintRun.RequestedScopes, Meta: meta,
			})
			if token == "" {
				return "", fmt.Errorf("identity token generation failed")
			}
			persisted, readErr := o.runs.Get(mintCtx, mintRun.ID)
			if readErr != nil {
				return "", fmt.Errorf("verify persisted child identity: %w", readErr)
			}
			if persisted == nil || persisted.WebConsoleSessionID != sessionID || persisted.IdentityTokenHash != identity.HashToken(token) || persisted.IdentityTokenRevokedAt != nil {
				return "", fmt.Errorf("child identity hash/session binding was not durably verified")
			}
			mintRun.IdentityTokenHash = mintedRun.IdentityTokenHash
			mintRun.IdentityTokenRevokedAt = mintedRun.IdentityTokenRevokedAt
			mintRun.IdentityTokenIssuedAt = mintedRun.IdentityTokenIssuedAt
			o.interactiveDrivers.mu.Lock()
			if d := o.interactiveDrivers.m[mintRun.ID]; d != nil {
				d.paneIdentity = token
			}
			o.interactiveDrivers.mu.Unlock()
			return token, nil
		},
		Broadcaster: o.broadcaster,
		NewSink:     o.runEventSink,
		Result:      o.persistedResultBuilder,
	})

	// Register the live coordinator so StopRun can cancel it deterministically and
	// wait for it to exit before finalizing (no late tail Update can resurrect a
	// stopped run). The context is cancellable via the registry; unregister +
	// signal done when Execute returns.
	runCtx, driver := o.interactiveDrivers.register(ctx, run.ID)
	defer o.interactiveDrivers.finish(run.ID, driver)

	// Interactive runs carry the same context deadline the codec-pipe path
	// derives from the resolved config. Without it a goal run whose harness
	// never reaches a terminal idles until the process dies (B4). Reaching the
	// deadline surfaces as context.DeadlineExceeded; the coordinator records it
	// as the timeout interruption Phase 3 types.
	if run.ResolvedConfig.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = turnContext(runCtx, run, run.ResolvedConfig.Timeout)
		defer cancel()
	} else if end := researchDeadline(run); end != nil {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithDeadline(runCtx, *end)
		defer cancel()
	}

	selectedRunner, _ := o.runners.Get(run.ResolvedConfig.RunnerType)
	var nativeObjective string
	if selectedRunner != nil {
		nativeObjective = nativeObjectiveFor(run, selectedRunner.Capabilities())
	}
	// Keep both delivery forms available. Native delivery is preferred, while the
	// full task-channel contract remains ready if the native marker cannot be
	// acknowledged by the transcript watcher. When the native goal is the short
	// delegation, the task prompt carries the complete condition even if native
	// installation succeeds.
	promptCarriedFallback := initialPromptWithUntil(run, initialPrompt)
	deliveredPrompt := promptCarriedFallback
	if nativeObjective != "" && nativeObjective == strings.TrimSpace(run.ResolvedConfig.Until) {
		deliveredPrompt = strings.TrimSpace(initialPrompt) + nativeGoalPointer
	}
	managedResearch := run.ResolvedConfig.Admission != nil && run.ResolvedConfig.Admission.CreateCaller != nil &&
		run.ResolvedConfig.Admission.CreateCaller.Kind == researchDispatchCallerKind
	if managedResearch {
		check, ok := runCtx.Value(researchDispatchStartKey{}).(func(context.Context) error)
		if !ok || check(runCtx) != nil {
			now := o.now()
			const reason = "Research Desk launch authority could not be rechecked before the native effect"
			_, err := o.applyRunStatusTransition(context.WithoutCancel(runCtx), RunStatusTransitionInput{
				Run: run, NewStatus: domain.RunStatusFailed, Phase: domain.RunPhaseCompleted,
				EndedAt: &now, ErrorMsg: reason, Reason: reason,
			})
			if err != nil {
				obs.Component("interactive").Warn("could not record refused research dispatch",
					obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
			}
			return
		}
	}
	managedResearchReview := managedResearch && o.hasReservedResearchReviewProfile(runCtx, run.ID)
	if err := coord.Execute(runCtx, run, interactive.LaunchParams{
		RunID:                 run.ID,
		RunnerType:            run.ResolvedConfig.RunnerType,
		Tag:                   run.GetTag(),
		StoreOwnerID:          o.storeOwnerID,
		WorkingDir:            workDir,
		RunDir:                runDir,
		DisplayLabel:          run.GetTag(),
		Prompt:                deliveredPrompt,
		NativeObjective:       nativeObjective,
		FreshRecovery:         !managedResearch && len(run.SourceRunIDs) == 1 && run.IdempotencyKey == freshRecoveryKey(run.SourceRunIDs[0]),
		NativeGoalOrigin:      initialNativeGoalOrigin(run),
		PromptCarriedFallback: promptCarriedFallback,
		Model:                 run.ResolvedConfig.Model,
		Effort:                run.ResolvedConfig.Effort,
		Config:                run.ResolvedConfig,
		HumanOwnerSubject:     humanSpawnOwner(run),
		ManagedResearchReview: managedResearchReview,
		PersistManagedReviewCreateFingerprint: func(ctx context.Context, fingerprint string) error {
			if err := o.PersistManagedReviewCreateFingerprint(ctx, run.ID, run.WebConsoleSessionID, fingerprint); err != nil {
				return err
			}
			if run.ResolvedConfig != nil && run.ResolvedConfig.Admission != nil {
				run.ResolvedConfig.Admission.ManagedReviewCreateFingerprint = fingerprint
			}
			return nil
		},
	}, release); err != nil {
		obs.Component("interactive").Warn("interactive run finalize failed",
			obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
	}
	// Human-session delegation (Phase 5): a verified-human tunnel-UI spawn mints a
	// short-lived, session-scoped grant keyed to (human subject, web-console
	// session id) so work spawned inside this operator session inherits the
	// operator's authority, bounded and attributable. Only for a human-owned run
	// with a live session id; revoked when the session closes (see interactive
	// stop) and TTL-capped as a backstop. Best-effort: a mint failure must not
	// fail the run.
	if owner := humanSpawnOwner(run); owner != "" && run.WebConsoleSessionID != "" {
		if _, err := o.CreateSessionGrant(ctx, owner, run.WebConsoleSessionID, MaxSessionGrantLifetime); err != nil {
			obs.Component("interactive").Warn("interactive run: session grant mint failed",
				obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
		}
	}
	// Tracking mode uses the same sandbox provenance/lifecycle contract as
	// codec-pipe execution. The coordinator owns terminal detection; once it
	// returns, finalize the attributed sandbox before exposing the terminal run.
	o.finalizeSandboxForTerminalRun(ctx, run)
}

// humanSpawnOwner returns the run's owner subject ONLY when the run was admitted
// as a verified independent human spawn (CreateCaller.Kind == "human"), the
// tunnel-UI case. For a service/agent/effort-spawned run it returns empty, so
// web-console is never handed a non-human subject as the session's stable-create
// owner. This is the server-verified gate behind the X-Human-Owner-Subject
// header: the kind was set at admission from the verified human owner token, not
// from anything the caller supplied.
func humanSpawnOwner(run *domain.Run) string {
	if run == nil || run.ResolvedConfig == nil || run.ResolvedConfig.Admission == nil {
		return ""
	}
	caller := run.ResolvedConfig.Admission.CreateCaller
	if caller == nil || caller.Kind != "human" {
		return ""
	}
	return strings.TrimSpace(run.OwnerSubject)
}

// Interactive execution uses a host web-console terminal, not the protected
// launcher. Capability declarations alone cannot enforce this boundary: direct
// requests and previously persisted rows also reach this path.
func validateExecutionContainment(mode domain.ExecutionMode, sandboxMode domain.SandboxMode, cfg *domain.RunConfig) error {
	if mode != domain.ExecutionModeInteractive {
		return nil
	}
	required := sandboxMode.Effective() == domain.SandboxModeProtected
	if cfg != nil {
		required = required || cfg.RequireEffectContainment || (cfg.SandboxConfig != nil && cfg.SandboxConfig.WritePolicy != nil)
	}
	if required {
		return domain.NewValidationErrorWithHint("executionMode", "interactive execution cannot enforce protected containment", "Use codec_pipe with protected mode; tracking/off interactive sessions do not provide containment")
	}
	return nil
}

// failInteractiveRun marks an interactive run failed with an explicit reason
// (used for pre-launch misconfiguration/validation failures).
func (o *Orchestrator) failInteractiveRun(ctx context.Context, run *domain.Run, reason string) {
	now := o.now()
	run.Status = domain.RunStatusFailed
	run.Phase = domain.RunPhaseCompleted
	run.ErrorMsg = reason
	run.EndedAt = &now
	run.UpdatedAt = now
	if err := o.runs.Update(ctx, run); err != nil {
		obs.Component("interactive").Warn("failed to persist interactive run failure",
			obs.KeyRunID, run.ID.String(), obs.KeyError, err.Error())
	}
	if o.broadcaster != nil {
		o.broadcaster.BroadcastRunStatus(ctx, run)
	}
}

// executorLevers folds the runtime OrchestrationSettings store (when wired)
// onto the static config.DefaultLevers() to produce the per-run lever set
// the executor reads. Returns ok=false when no override store is configured —
// callers fall through to the executor's built-in defaults.
//
// Only fields that the OrchestrationSettings model actually exposes are
// overridden. Other levers (recovery polls, scanner buffers, diagnostics)
// stay at compile-time defaults until they are surfaced as runtime knobs.
func (o *Orchestrator) executorLevers() (agentconfig.Levers, bool) {
	if o.orchestrationSettings == nil {
		return agentconfig.Levers{}, false
	}
	return o.runLevers(), true
}

func (o *Orchestrator) runLevers() agentconfig.Levers {
	levers := agentconfig.DefaultLevers()
	if o.orchestrationSettings == nil {
		return levers
	}
	s := o.orchestrationSettings.Get()
	if s.RunExecution.RunTimeoutMinutes > 0 {
		levers.Execution.DefaultTimeout = time.Duration(s.RunExecution.RunTimeoutMinutes) * time.Minute
	}
	if s.HealthDetection.HeartbeatIntervalSeconds > 0 {
		levers.Heartbeat.RunHeartbeatInterval = time.Duration(s.HealthDetection.HeartbeatIntervalSeconds) * time.Second
	}
	if s.HealthDetection.StaleThresholdSeconds > 0 {
		levers.Heartbeat.StaleThreshold = time.Duration(s.HealthDetection.StaleThresholdSeconds) * time.Second
	}
	levers.GoalLoop = s.GoalLoop
	return levers
}

// -----------------------------------------------------------------------------
// Run Resumption Operations (Interruption Resilience)
// -----------------------------------------------------------------------------

// ResumeRun attempts to resume a stalled or interrupted run from its last checkpoint.
// This enables safe recovery from crashes, network issues, or intentional pauses.
//
// IDEMPOTENCY: Resuming an already-running or completed run is a no-op.
// TEMPORAL FLOW: Validates the run hasn't exceeded its stale threshold.
// PROGRESS CONTINUITY: Uses checkpoints to skip completed phases.
func (o *Orchestrator) ResumeRun(ctx context.Context, id uuid.UUID) (*domain.Run, error) {
	run, err := o.GetRun(ctx, id)
	if err != nil {
		return nil, err
	}
	if run.ExecutionMode.Normalized() == domain.ExecutionModeImported {
		return nil, importedRunLifecycleError("resume")
	}

	// Validate resumability using domain decision helper
	if !run.IsResumable() {
		return nil, domain.NewStateError("Run", string(run.Status), "resume",
			fmt.Sprintf("run in %s state cannot be resumed", run.Status))
	}
	// A resting review resumption is new admission. Take this fence before
	// reading resource policy so maintenance refusal remains authoritative and
	// does not require a retained run configuration or resource CLI.
	var releaseAdmission func()
	if run.Status != domain.RunStatusPending && run.Status != domain.RunStatusStarting && run.Status != domain.RunStatusRunning && run.Status != domain.RunStatusParked {
		releaseAdmission, err = o.admitMaintenance(ctx)
		if err != nil {
			return nil, err
		}
		defer releaseAdmission()
	}
	if err := validateExecutionModel(run.ResolvedConfig); err != nil {
		return nil, err
	}
	currentExclusions, err := currentModelExclusions(ctx, run.ResolvedConfig, o.rolePolicy, o.roleResolver)
	if err != nil {
		return nil, err
	}
	// Get the last checkpoint
	var checkpoint *domain.RunCheckpoint
	if o.checkpoints != nil {
		checkpoint, err = o.checkpoints.Get(ctx, id)
		if err != nil {
			return nil, err
		}
	}

	// A missing or divergent checkpoint cannot safely be treated as a fresh
	// run. AdvancePhase persists the run and checkpoint independently, so a
	// failed checkpoint write can leave the run ahead; replaying from queued
	// would repeat already-started side effects. Only a genuinely queued run
	// may start without a persisted checkpoint.
	if checkpoint == nil {
		if run.Phase != domain.RunPhaseQueued {
			return nil, resumeCheckpointStateError(run, nil)
		}
		checkpoint = domain.NewCheckpoint(id, domain.RunPhaseQueued)
	} else if checkpoint.RunID != run.ID || !checkpoint.Phase.IsValid() ||
		!checkpoint.Phase.CanResumeFromPhase() || checkpoint.Phase != run.Phase {
		return nil, resumeCheckpointStateError(run, checkpoint)
	}

	// Get associated entities
	task, err := o.GetTask(ctx, run.TaskID)
	if err != nil {
		return nil, err
	}
	if err := o.ensureCurrentTaskRun(ctx, run); err != nil {
		return nil, err
	}

	// Get profile if available (may be nil for inline config runs)
	var profile *domain.AgentProfile
	if run.AgentProfileID != nil {
		profile, err = o.GetProfile(ctx, *run.AgentProfileID)
		if err != nil {
			return nil, err
		}
	}

	admission, err := o.dispatcher.ReserveAdmission(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			o.dispatcher.ReleaseAdmission(run.ID, admission)
		}
	}()
	if err := o.ensureCurrentTaskRun(ctx, run); err != nil {
		return nil, err
	}

	// Update status to running under the loaded lifecycle version. Keep the
	// prior state so a dispatcher rejection can restore it without writing over
	// a concurrent cancel or newer lifecycle transition.
	previousStatus := run.Status
	run.UpdatedAt = o.now()
	updated, err := o.runs.AdmitCurrentRun(ctx, run, previousStatus, run.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, domain.NewStateError("Task", "not_current", "resume run", "task cancellation or a newer attempt won before runner dispatch")
	}

	// As in initial dispatch, the caller owns the admitted snapshot. The
	// executor can already be writing subsequent phases before Enqueue returns.
	executionRun := *run
	// Resume goes through the same dispatcher as initial spawn —
	// per contract decision 2 in SEAMS.md, no goroutine spawn outside
	// spawn.Dispatcher.Enqueue.
	if err := o.dispatcher.EnqueueAdmitted(&spawn.Job{
		RunID:      run.ID,
		RunMode:    run.RunMode,
		RunnerType: runnerTypeOrEmpty(run),
		Sink:       o.dispatcherSink(admission.Context(), run.ID),
		Fn: func(started spawn.StartedFn) {
			defer o.dispatcher.ReleaseAdmission(run.ID, admission)
			defer obs.RecoverToFailure("run resumption dispatch", func(failure obs.PanicFailure) {
				o.recoverPanickedRun(ctx, run, failure)
			})
			o.resumeRun(admission.Context(), &executionRun, task, profile, checkpoint, currentExclusions, started)
		},
		OnPanic: func(failure obs.PanicFailure) {
			o.recoverPanickedRun(ctx, run, failure)
		},
	}, admission); err != nil {
		// Enqueue did not accept the executor. Restore the prior resumable state
		// through the ordinary lifecycle-version CAS; cancellation or another
		// lifecycle writer advances that version and makes this restoration fail
		// closed instead of resurrecting stale work.
		run.Status = previousStatus
		run.UpdatedAt = o.now()
		if restoreErr := o.runs.Update(context.WithoutCancel(ctx), run); restoreErr != nil {
			return nil, fmt.Errorf("enqueue run resume: %v; restore prior run state: %w", err, restoreErr)
		}
		return nil, err
	}
	handedOff = true

	return o.attachRunActions(ctx, run), nil
}

func resumeCheckpointStateError(run *domain.Run, checkpoint *domain.RunCheckpoint) error {
	checkpointPhase := "missing"
	checkpointRunID := uuid.Nil
	if checkpoint != nil {
		checkpointPhase = string(checkpoint.Phase)
		checkpointRunID = checkpoint.RunID
	}
	return domain.NewStateError("RunCheckpoint", checkpointPhase, "resume",
		fmt.Sprintf("checkpoint run %s phase %q does not match resumable run %s phase %q", checkpointRunID, checkpointPhase, run.ID, run.Phase))
}

// resumeRun handles the actual agent resumption (runs in background).
// `started` is the spawn dispatcher's slot-release callback.
func (o *Orchestrator) resumeRun(ctx context.Context, run *domain.Run, task *domain.Task, profile *domain.AgentProfile, checkpoint *domain.RunCheckpoint, currentExclusions map[domain.RunnerType][]string, started spawn.StartedFn) {
	runStateRoot, err := o.resolveRunStateRoot(ctx)
	if err != nil {
		started()
		phases.FailWithError(ctx, phases.FailWithErrorInput{Deps: phases.Deps{Runs: o.runs, Events: o.events, Broadcaster: o.broadcaster}, Run: run, Err: fmt.Errorf("resolve run state root: %w", err)})
		return
	}
	executor := o.newRunExecutor(ctx, run, task, profile, "", "", runStateRoot, started)
	executor.WithCurrentModelExclusions(currentExclusions)
	executor.WithCurrentModelAdmission(func(admissionCtx context.Context, candidate domain.ExecutionCandidate, model string) (bool, error) {
		return o.currentCandidateAllowed(admissionCtx, run.ResolvedConfig, candidate, model)
	})

	// Configure for resumption
	executor.WithResumeFrom(checkpoint)

	executor.Execute(ctx)
	// Completion-driven advance for a workflow run recovered/resumed after a
	// restart between run-terminal and the original nudge.
	if !executor.parked {
		o.nudgeWorkflowForRun(ctx, run.ID)
	}
}
