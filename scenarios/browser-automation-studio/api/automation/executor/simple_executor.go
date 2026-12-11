package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/browser-automation-studio/automation/contracts"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/automation/engine"
	"github.com/vrooli/browser-automation-studio/automation/events"
	executionwriter "github.com/vrooli/browser-automation-studio/automation/execution-writer"
	"github.com/vrooli/browser-automation-studio/automation/state"
	"github.com/vrooli/browser-automation-studio/config"
	credentialuse "github.com/vrooli/browser-automation-studio/internal/credentialuse"
	sessionprofilepersistence "github.com/vrooli/browser-automation-studio/services/session-profile/persistence"
	"github.com/vrooli/browser-automation-studio/storage"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
)

// SimpleExecutor provides a minimal sequential executor that delegates step
// execution to an AutomationEngine and persists outcomes via a Recorder. It
// keeps telemetry/event emission contained so we can grow into the new
// architecture without touching handlers yet.
type SimpleExecutor struct {
	sequencer    events.Sequencer
	telemetrySeq map[string]uint64
	telemetryMu  sync.Mutex

	// telemetry is the instrumentation seam invoked around each step.
	// Defaults to driver.NoOpCollector (inert); P2 supplies a real one.
	telemetry driver.TelemetryCollector
}

type executionContext struct {
	caps       contracts.EngineCapabilities
	compiler   PlanCompiler
	maxDepth   int
	callStack  []uuid.UUID
	navigation *navigationState
}

// NewSimpleExecutor constructs a SimpleExecutor. If no sequencer is supplied,
// a per-execution sequencer is used.
func NewSimpleExecutor(seq events.Sequencer) *SimpleExecutor {
	if seq == nil {
		seq = events.NewPerExecutionSequencer()
	}
	return &SimpleExecutor{
		sequencer:    seq,
		telemetrySeq: make(map[string]uint64),
		telemetry:    driver.NoOpCollector{},
	}
}

// WithTelemetryCollector sets the instrumentation seam invoked around each
// step. A nil collector resets to the inert NoOpCollector. Returns the
// executor for chaining at construction time.
func (e *SimpleExecutor) WithTelemetryCollector(c driver.TelemetryCollector) *SimpleExecutor {
	if c == nil {
		c = driver.NoOpCollector{}
	}
	e.telemetry = c
	return e
}

// Execute runs the plan sequentially. Retries/branching will be layered on
// later; this is the minimal happy path required to exercise the abstraction.
func (e *SimpleExecutor) Execute(ctx context.Context, req Request) (err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	startedAt := time.Now()
	engineName := req.EngineName
	defer func() {
		status := "success"
		if err != nil {
			status = "failed"
		}
		logrus.WithFields(logrus.Fields{
			"execution_id": req.Plan.ExecutionID,
			"workflow_id":  req.Plan.WorkflowID,
			"engine":       engineName,
			"status":       status,
			"duration_ms":  time.Since(startedAt).Milliseconds(),
		}).Info("Execution completed")
	}()

	// Log context deadline for debugging timeout issues
	if deadline, ok := ctx.Deadline(); ok {
		logrus.WithFields(logrus.Fields{
			"execution_id":   req.Plan.ExecutionID,
			"deadline":       deadline,
			"time_remaining": time.Until(deadline).String(),
		}).Debug("Execute called with context deadline")
	} else {
		logrus.WithField("execution_id", req.Plan.ExecutionID).Debug("Execute called without context deadline")
	}

	if err := e.validateRequest(req); err != nil {
		return err
	}

	if timeout := executionTimeout(req.Plan); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
		logrus.WithFields(logrus.Fields{
			"execution_id": req.Plan.ExecutionID,
			"timeout":      timeout.String(),
		}).Debug("Set execution timeout")
	} else {
		logrus.WithField("execution_id", req.Plan.ExecutionID).Debug("No execution timeout set")
	}

	if engineName == "" {
		engineName = "playwright"
	}
	logrus.WithFields(logrus.Fields{
		"execution_id": req.Plan.ExecutionID,
		"workflow_id":  req.Plan.WorkflowID,
		"engine":       engineName,
	}).Info("Execution started")

	compiler := req.PlanCompiler
	if compiler == nil {
		compiler = PlanCompilerForEngine(engineName)
	}
	maxDepth := req.MaxSubflowDepth
	if maxDepth <= 0 {
		maxDepth = config.Load().Execution.MaxSubflowDepth
		if maxDepth <= 0 {
			maxDepth = 5
		}
	}

	eng, err := req.EngineFactory.Resolve(ctx, engineName)
	if err != nil {
		return fmt.Errorf("resolve engine %q: %w", engineName, err)
	}

	reuseMode := resolveReuseMode(req)
	requirements, requirementReasons := analyzeRequirements(req.Plan)

	// Capabilities are fetched up front to allow callers to validate or log.
	caps := req.EngineCaps
	if caps == nil {
		fields := logrus.Fields{
			"execution_id": req.Plan.ExecutionID,
			"engine":       engineName,
		}
		if deadline, ok := ctx.Deadline(); ok {
			fields["deadline"] = deadline
			fields["time_remaining"] = time.Until(deadline).String()
		}
		logrus.WithFields(fields).Debug("Fetching engine capabilities")

		descriptor, err := eng.Capabilities(ctx)
		if err != nil {
			logrus.WithFields(logrus.Fields{
				"execution_id": req.Plan.ExecutionID,
				"engine":       engineName,
				"error":        err.Error(),
			}).Debug("Engine capabilities fetch failed")
			return fmt.Errorf("engine capabilities: %w", err)
		}
		logrus.WithField("execution_id", req.Plan.ExecutionID).Debug("Engine capabilities fetched successfully")
		caps = &descriptor
	}
	if err := caps.Validate(); err != nil {
		return fmt.Errorf("engine capabilities invalid: %w", err)
	}
	if gap := caps.CheckCompatibility(requirements); !gap.Satisfied() {
		return &CapabilityError{
			Engine:    eng.Name(),
			Missing:   gap.Missing,
			Warnings:  gap.Warnings,
			Reasons:   filterReasons(requirementReasons, gap.Missing),
			Execution: req.Plan.ExecutionID,
			Workflow:  req.Plan.WorkflowID,
		}
	}

	viewportWidth, viewportHeight := extractViewport(req.Plan.Metadata)
	frameStreamingConfig := extractFrameStreamingConfig(req.Plan.Metadata, req.Plan.ExecutionID)
	fakeMicrophoneWav := extractFakeMicrophoneWav(req.Plan.Metadata)
	electronTarget, validationContext, err := extractElectronValidation(req.Plan.Metadata)
	if err != nil {
		return err
	}
	spec := engine.SessionSpec{
		ExecutionID:           req.Plan.ExecutionID,
		WorkflowID:            req.Plan.WorkflowID,
		ReuseMode:             reuseMode,
		SessionProfileVersion: req.SessionProfileVersion,
		ViewportWidth:         viewportWidth,
		ViewportHeight:        viewportHeight,
		// The fake_microphone label partitions session pooling: a session
		// bound to a fake-media browser must never be reused by an execution
		// that expects real devices, and vice versa.
		Labels:            map[string]string{"fake_microphone": fakeMicrophoneWav},
		Capabilities:      requirements,
		FrameStreaming:    frameStreamingConfig,
		BrowserProfile:    req.BrowserProfile,
		StorageState:      req.StorageState,
		FakeMicrophoneWav: fakeMicrophoneWav,
		AppTarget:         electronTarget,
		ValidationContext: validationContext,
	}

	var session engine.EngineSession
	defer func() {
		if session != nil {
			// Capture storage state before closing session if callback is provided
			// Only capture on successful execution (err == nil)
			if err == nil && req.SaveStorageStateCallback != nil {
				captureCtx, captureCancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer captureCancel()
				if storageState, captureErr := session.GetStorageState(captureCtx); captureErr == nil {
					if saveErr := req.SaveStorageStateCallback(storageState); saveErr != nil {
						logrus.WithFields(logrus.Fields{
							"execution_id": req.Plan.ExecutionID,
							"error":        saveErr.Error(),
						}).Warn("Failed to save storage state via callback")
					} else {
						logrus.WithField("execution_id", req.Plan.ExecutionID).Info("Storage state saved via callback")
					}
				} else {
					logrus.WithFields(logrus.Fields{
						"execution_id": req.Plan.ExecutionID,
						"error":        captureErr.Error(),
					}).Warn("Failed to capture storage state from session")
				}
			}
			closeCtx, closeCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer closeCancel()
			if closeErr := closeSessionWithArtifacts(closeCtx, session, req.Plan, req.Recorder); closeErr != nil {
				err = errors.Join(err, &ExecutionFinalizationError{Cause: closeErr})
			}
		}
	}()

	// Explicit store inputs override plan defaults for fresh and resumed runs.
	initialStore := make(map[string]any)
	metaVars, _ := req.Plan.Metadata["variables"].(map[string]any)
	for key, value := range metaVars {
		initialStore[key] = value
	}
	for key, value := range req.InitialStore {
		initialStore[key] = value
	}
	execState := state.New(initialStore, req.InitialParams, req.Env)

	execState.SetNextIndexFromPlan(req.Plan)

	execCtx := executionContext{
		caps:     *caps,
		compiler: compiler,
		maxDepth: maxDepth,
		callStack: func() []uuid.UUID {
			stack := append([]uuid.UUID{}, req.SubflowStack...)
			if req.Plan.WorkflowID != uuid.Nil {
				stack = append(stack, req.Plan.WorkflowID)
			}
			return stack
		}(),
		navigation: &navigationState{},
	}
	if decideLifecycle(reuseMode, executionStart, session != nil).ResetNavigation {
		resetNavigation(execCtx.navigation)
	}

	session, err = e.runPlan(ctx, req, execCtx, eng, spec, session, execState, reuseMode)
	return err
}

func (e *SimpleExecutor) runPlan(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, execState *state.ExecutionState, reuseMode engine.SessionReuseMode) (engine.EngineSession, error) {
	var err error
	instructionStart := 0
	hasGraph := req.Plan.Graph != nil && len(req.Plan.Graph.Steps) > 0
	graphStart := firstStep(req.Plan.Graph)

	// Log resume context if resuming from a previous execution
	if req.ResumeAfterStep != nil {
		instructionStart, graphStart, err = resumeStart(req.Plan, *req.ResumeAfterStep)
		if err != nil {
			return session, err
		}
		logrus.WithFields(logrus.Fields{
			"execution_id":        req.Plan.ExecutionID,
			"resume_after_step":   *req.ResumeAfterStep,
			"resumed_from_id":     req.ResumedFromID,
			"initial_store_count": len(req.InitialStore),
		}).Info("Resuming execution from checkpoint")
	}
	if (hasGraph && graphStart == nil) || (!hasGraph && instructionStart == len(req.Plan.Instructions)) {
		return session, nil
	}

	// Restore tabs from session profile before workflow execution
	session, err = e.maybeRestoreTabs(ctx, req, eng, spec, session)
	if err != nil {
		return session, err
	}

	session, err = e.maybeRunEntrypointProbe(ctx, req.Plan, eng, spec, session, execState, req.StartURL)
	if err != nil {
		return session, err
	}

	if hasGraph {
		return e.executeGraph(ctx, req, execCtx, eng, spec, session, execState, reuseMode, graphStart)
	}

	for _, instruction := range req.Plan.Instructions[instructionStart:] {
		instrStepType := InstructionStepType(instruction)

		if ctx.Err() != nil {
			_, err := e.recordTerminatedStep(ctx, req, instruction, ctx.Err())
			return session, err
		}

		if session == nil {
			s, err := eng.StartSession(ctx, spec)
			if err != nil {
				return session, fmt.Errorf("start session: %w", err)
			}
			session = s
		}
		instruction.Action, err = resolveRuntimeSelectors(instruction.Action, execState)
		if err != nil {
			return session, fmt.Errorf("resolve selector: %w", err)
		}
		instruction = e.interpolateInstruction(instruction, execState)
		instrStepType = InstructionStepType(instruction) // Refresh after interpolation
		instruction, err = rewriteAppTargetScenarioNavigation(instruction, spec.AppTarget)
		if err != nil {
			return session, err
		}

		if strings.EqualFold(strings.TrimSpace(instrStepType), "workflowcall") {
			return session, fmt.Errorf("workflowCall nodes are no longer supported; use subflow instead")
		}

		if isSubflowInstruction(instruction) {
			step := planStepToInstructionStep(instruction)
			outcome, updatedSession, err := e.executeSubflow(ctx, req, execCtx, eng, spec, session, step, execState, reuseMode)
			session = updatedSession
			if err != nil {
				return session, err
			}
			if !outcome.Success {
				return session, fmt.Errorf("subflow %s failed: %s", step.NodeID, e.failureMessage(outcome))
			}
			continue
		}

		if isWorkflowStateAction(instruction.Action) {
			if _, stateErr := e.executeWorkflowStateAction(ctx, req, instruction, execState); stateErr != nil {
				return session, stateErr
			}
			continue
		}

		session, err = e.ensureNavigation(ctx, req, execCtx, eng, spec, session, instruction.NodeID, instrStepType)
		if err != nil {
			return session, err
		}

		stepCtx, cancel := context.WithCancel(ctx)
		startedAt := time.Now().UTC()
		attempt := 1

		e.emitEvent(stepCtx, req, contracts.EventKindStepStarted, &instruction.Index, &attempt, map[string]any{
			"node_id":   instruction.NodeID,
			"step_type": instrStepType,
		})

		stopHeartbeat := e.startHeartbeat(stepCtx, req, instruction.Index, attempt, startedAt)

		outcome, runErr := e.runWithRetries(stepCtx, req, session, instruction)
		if stopHeartbeat != nil {
			stopHeartbeat()
		}
		cancel()

		normalized := e.normalizeOutcome(req.Plan, instruction, attempt, startedAt, outcome, runErr)

		if normalized.Success {
			storeActionResult(instruction.Action, normalized.ExtractedData, execState)
		}

		if recordErr := e.recordOutcome(ctx, req, normalized, execState); recordErr != nil {
			return session, errors.Join(runErr, recordErr)
		}

		if isNavigateInstruction(instruction) {
			if normalized.Success {
				markNavigation(execCtx.navigation)
			} else {
				recordFailedNavigate(execCtx.navigation, instruction, e.failureMessage(normalized))
			}
		}

		if decideLifecycle(reuseMode, betweenSteps, session != nil).ResetNavigation {
			resetNavigation(execCtx.navigation)
		}

		// Check if we should continue despite errors/failures
		if runErr != nil || !normalized.Success {
			if shouldContinueOnError(instruction, req.ContinueOnError) {
				// Log the error but continue execution
				logrus.WithFields(logrus.Fields{
					"step_index": instruction.Index,
					"node_id":    instruction.NodeID,
					"error":      runErr,
					"success":    normalized.Success,
				}).Warn("Step failed but continue_on_error is enabled, continuing execution")
				// Continue to next instruction
			} else {
				// Stop execution on error
				if runErr != nil {
					return session, runErr
				}
				return session, fmt.Errorf("step %d failed: %s", normalized.StepIndex, e.failureMessage(normalized))
			}
		}
	}

	return session, nil
}

func (e *SimpleExecutor) validateRequest(req Request) error {
	switch {
	case req.EngineFactory == nil:
		return errors.New("engine factory is required")
	case req.Recorder == nil:
		return errors.New("recorder is required")
	case req.EventSink == nil:
		return errors.New("event sink is required")
	case req.Plan.ExecutionID == uuid.Nil:
		return errors.New("plan execution_id is required")
	case req.Plan.WorkflowID == uuid.Nil:
		return errors.New("plan workflow_id is required")
	case req.Plan.SchemaVersion != "" && req.Plan.SchemaVersion != contracts.ExecutionPlanSchemaVersion:
		return fmt.Errorf("plan schema_version mismatch: got %s want %s", req.Plan.SchemaVersion, contracts.ExecutionPlanSchemaVersion)
	case req.Plan.PayloadVersion != "" && req.Plan.PayloadVersion != contracts.PayloadVersion:
		return fmt.Errorf("plan payload_version mismatch: got %s want %s", req.Plan.PayloadVersion, contracts.PayloadVersion)
	}

	// Validate WorkflowResolver is provided if plan contains external subflow references
	if err := e.validateSubflowResolver(req); err != nil {
		return err
	}
	if policy := req.CredentialPolicy; policy != nil {
		for _, instruction := range req.Plan.Instructions {
			if err := credentialuse.ValidateAction(policy, instruction.Action, policy.GetOrigin(), policy.GetDocumentId()); err != nil {
				return fmt.Errorf("credential browser action %q rejected: %w", instruction.NodeID, err)
			}
		}
	}

	return nil
}

// validateSubflowResolver checks that WorkflowResolver is provided for every
// subflow. Inline workflow definitions are not an execution contract.
// This catches configuration errors early with a clear message.
func (e *SimpleExecutor) validateSubflowResolver(req Request) error {
	if req.WorkflowResolver != nil {
		return nil // Resolver present, no validation needed
	}

	// Check compiled instructions
	for _, instr := range req.Plan.Instructions {
		if !isSubflowInstruction(instr) {
			continue
		}

		return fmt.Errorf(
			"WorkflowResolver is required: subflow node %q requires a referenced workflow - "+
				"provide a WorkflowResolver in the execution request",
			instr.NodeID,
		)
	}

	return nil
}

func (e *SimpleExecutor) normalizeOutcome(plan contracts.ExecutionPlan, instruction contracts.CompiledInstruction, attempt int, startedAt time.Time, outcome contracts.StepOutcome, runErr error) contracts.StepOutcome {
	now := time.Now().UTC()
	outcome.SchemaVersion = valueOrDefault(outcome.SchemaVersion, contracts.StepOutcomeSchemaVersion)
	outcome.PayloadVersion = valueOrDefault(outcome.PayloadVersion, contracts.PayloadVersion)
	outcome.ExecutionID = uuidOrDefault(outcome.ExecutionID, plan.ExecutionID)
	outcome.StepIndex = intOrDefault(outcome.StepIndex, instruction.Index)
	outcome.NodeID = valueOrDefault(outcome.NodeID, instruction.NodeID)
	outcome.StepType = valueOrDefault(outcome.StepType, InstructionStepType(instruction))
	outcome.Attempt = intOrDefault(outcome.Attempt, attempt)

	if outcome.StartedAt.IsZero() {
		outcome.StartedAt = startedAt
	}
	if outcome.CompletedAt == nil {
		t := now
		outcome.CompletedAt = &t
	}
	if outcome.DurationMs == 0 && !outcome.StartedAt.IsZero() && outcome.CompletedAt != nil {
		outcome.DurationMs = int(outcome.CompletedAt.Sub(outcome.StartedAt).Milliseconds())
	}

	if runErr != nil {
		outcome.Success = false
		if outcome.Failure == nil {
			kind := contracts.FailureKindEngine
			retryable := true
			switch {
			case errors.Is(runErr, context.DeadlineExceeded):
				kind = contracts.FailureKindTimeout
				retryable = false
			case errors.Is(runErr, context.Canceled):
				kind = contracts.FailureKindCancelled
				retryable = false
			}
			outcome.Failure = &contracts.StepFailure{
				Kind:      kind,
				Message:   runErr.Error(),
				Retryable: retryable,
				Source: func() contracts.FailureSource {
					if errors.Is(runErr, context.DeadlineExceeded) || errors.Is(runErr, context.Canceled) {
						return contracts.FailureSourceExecutor
					}
					return contracts.FailureSourceEngine
				}(),
				OccurredAt: func() *time.Time {
					t := now
					return &t
				}(),
			}
		}
	}

	if !outcome.Success && outcome.Failure == nil {
		message := "step failed without failure metadata"
		details := map[string]any{}
		if outcome.Assertion != nil {
			if outcome.Assertion.Message != "" {
				message = outcome.Assertion.Message
			} else if outcome.Assertion.Selector != "" || outcome.Assertion.Mode != "" {
				message = fmt.Sprintf("assertion failed (mode=%s selector=%s)", outcome.Assertion.Mode, outcome.Assertion.Selector)
			}
			details["assertion"] = outcome.Assertion
		} else if instruction.Action != nil && instruction.Action.GetAssert() != nil {
			assertParams := instruction.Action.GetAssert()
			mode := assertParams.GetMode().String()
			selector := assertParams.GetSelector()
			if selector != "" || mode != "" {
				message = fmt.Sprintf("assertion failed (mode=%s selector=%s)", mode, selector)
			}
			details["assertion"] = map[string]any{
				"mode":     mode,
				"selector": selector,
			}
		}
		if outcome.Condition != nil {
			details["condition"] = outcome.Condition
		}
		outcome.Failure = &contracts.StepFailure{
			Kind:      contracts.FailureKindEngine,
			Message:   message,
			Retryable: false,
			Source:    contracts.FailureSourceEngine,
			Details:   details,
			OccurredAt: func() *time.Time {
				t := now
				return &t
			}(),
		}
	}

	if outcome.Failure != nil && outcome.Failure.Source == "" {
		outcome.Failure.Source = contracts.FailureSourceEngine
	}

	return outcome
}

func (e *SimpleExecutor) failureMessage(outcome contracts.StepOutcome) string {
	if outcome.Failure != nil && outcome.Failure.Message != "" {
		return outcome.Failure.Message
	}
	return "unknown failure"
}

// calculateProgress computes execution progress as a percentage (0-100).
// For linear execution, progress = (completedStepIndex + 1) / totalSteps * 100.
// The +1 accounts for zero-based indexing so completing step 0 shows some progress.
func calculateProgress(stepIndex, totalSteps int) int {
	if totalSteps <= 0 {
		return 0
	}
	// Add 1 to stepIndex to convert from "current step" to "completed steps"
	progress := (stepIndex + 1) * 100 / totalSteps
	if progress > 100 {
		progress = 100
	}
	return progress
}

const (
	entryProbeNodeID      = "__entry_probe__"
	tabRestoreNodeID      = "__tab_restore__"
	defaultEntryTimeoutMs = 3000
	minEntryTimeoutMs     = 250
)

type profileTabSession interface {
	CreatePage(context.Context, string) (*driver.CreatePageResponse, error)
	CreatePopupPage(context.Context, string, string) (*driver.CreatePageResponse, error)
	SetActivePage(context.Context, string) error
	InitialDriverPageID() string
}

// maybeRestoreTabs restores persisted URLs and active-tab identity in stable
// creation order before workflow execution begins.
func (e *SimpleExecutor) maybeRestoreTabs(ctx context.Context, req Request, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession) (engine.EngineSession, error) {
	if !req.RestoreTabs || len(req.OpenTabs) == 0 {
		return session, nil
	}

	logrus.WithFields(logrus.Fields{
		"execution_id": req.Plan.ExecutionID,
		"tab_count":    len(req.OpenTabs),
	}).Info("Restoring tabs from session profile")

	orderedTabs := append([]sessionprofilepersistence.TabState(nil), req.OpenTabs...)
	sort.SliceStable(orderedTabs, func(i, j int) bool { return orderedTabs[i].Order < orderedTabs[j].Order })
	orderedTabs = sessionprofilepersistence.LimitRestoredTabs(orderedTabs)
	tabs := make([]sessionprofilepersistence.TabState, 0, len(orderedTabs))
	for _, tab := range orderedTabs {
		url := strings.TrimSpace(tab.URL)
		if url == "" || url == "about:blank" {
			continue
		}
		tab.URL = url
		tabs = append(tabs, tab)
	}
	if len(tabs) == 0 {
		logrus.WithField("execution_id", req.Plan.ExecutionID).Debug("No valid tab URLs to restore")
		return session, nil
	}

	// Start session if needed
	if session == nil {
		var err error
		session, err = eng.StartSession(ctx, spec)
		if err != nil {
			return session, fmt.Errorf("start session for tab restoration: %w", err)
		}
	}

	pageSession, supportsPageRestore := session.(profileTabSession)
	if len(tabs) > 1 && !supportsPageRestore {
		return session, errors.New("engine session does not support restoring multiple profile tabs")
	}
	orderToIndex := make(map[int]int, len(tabs))
	for index, tab := range tabs {
		if _, exists := orderToIndex[tab.Order]; exists && tab.OpenerOrder != nil {
			return session, fmt.Errorf("profile tab order %d is ambiguous for popup restoration", tab.Order)
		}
		orderToIndex[tab.Order] = index
		if tab.OpenerOrder != nil {
			openerIndex, ok := orderToIndex[*tab.OpenerOrder]
			if !ok || openerIndex >= index {
				return session, fmt.Errorf("profile popup tab at order %d references unavailable opener order %d", tab.Order, *tab.OpenerOrder)
			}
		}
	}
	firstTabURL := tabs[0].URL
	// Navigate the session's initial page to the first saved tab.
	instr := contracts.CompiledInstruction{
		Index:  -1,
		NodeID: tabRestoreNodeID,
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &basactions.ActionDefinition_Navigate{
				Navigate: &basactions.NavigateParams{
					Url: firstTabURL,
				},
			},
		},
	}

	outcome, err := session.Run(ctx, instr)
	if err != nil {
		return session, fmt.Errorf("tab restoration navigation failed (%s): %w", firstTabURL, err)
	}
	if !outcome.Success {
		return session, fmt.Errorf("tab restoration navigation failed (%s): %s", firstTabURL, e.failureMessage(outcome))
	}

	activePageID := ""
	activeTabChosen := false
	pageIDByOrder := make(map[int]string, len(tabs))
	if supportsPageRestore {
		initialPageID := pageSession.InitialDriverPageID()
		pageIDByOrder[tabs[0].Order] = initialPageID
		activePageID = initialPageID
		activeTabChosen = tabs[0].IsActive
	}
	for _, tab := range tabs[1:] {
		var page *driver.CreatePageResponse
		var err error
		if tab.OpenerOrder != nil {
			openerPageID, ok := pageIDByOrder[*tab.OpenerOrder]
			if !ok || strings.TrimSpace(openerPageID) == "" {
				return session, fmt.Errorf("profile popup tab at order %d has no restored opener identity", tab.Order)
			}
			page, err = pageSession.CreatePopupPage(ctx, tab.URL, openerPageID)
		} else {
			page, err = pageSession.CreatePage(ctx, tab.URL)
		}
		if err != nil {
			return session, fmt.Errorf("restore profile tab %q: %w", tab.URL, err)
		}
		pageIDByOrder[tab.Order] = page.DriverPageID
		if tab.IsActive && !activeTabChosen {
			activePageID = page.DriverPageID
			activeTabChosen = true
		}
	}
	if activePageID != "" {
		if err := pageSession.SetActivePage(ctx, activePageID); err != nil {
			return session, fmt.Errorf("select restored active profile tab: %w", err)
		}
	}

	logrus.WithFields(logrus.Fields{
		"execution_id": req.Plan.ExecutionID,
		"url":          firstTabURL,
	}).Info("Tab restoration: navigated to first tab URL")

	if len(tabs) > 1 {
		logrus.WithFields(logrus.Fields{
			"execution_id":  req.Plan.ExecutionID,
			"restored_tabs": len(tabs),
		}).Info("Restored profile tabs")
	}

	return session, nil
}

func (e *SimpleExecutor) maybeRunEntrypointProbe(ctx context.Context, plan contracts.ExecutionPlan, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, execState *state.ExecutionState, startURL string) (engine.EngineSession, error) {
	if execState == nil || execState.HasCheckedEntry() {
		return session, nil
	}
	if strings.TrimSpace(startURL) != "" {
		execState.MarkEntryChecked()
		return session, nil
	}
	selector, timeoutMs := entrySelectorFromPlan(plan)
	execState.MarkEntryChecked()
	if strings.TrimSpace(selector) == "" {
		return session, nil
	}
	if strings.Contains(selector, "${") {
		// Skip probes on unresolved template placeholders to avoid false negatives
		return session, nil
	}
	if timeoutMs <= 0 {
		timeoutMs = defaultEntryTimeoutMs
	}
	if timeoutMs < minEntryTimeoutMs {
		timeoutMs = minEntryTimeoutMs
	}

	if session == nil {
		var err error
		session, err = eng.StartSession(ctx, spec)
		if err != nil {
			return session, fmt.Errorf("start session for entry probe: %w", err)
		}
	}

	probeCtx := ctx
	if timeoutMs > 0 {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
		defer cancel()
	}

	instr := contracts.CompiledInstruction{
		Index:  -1,
		NodeID: entryProbeNodeID,
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_WAIT,
			Params: &basactions.ActionDefinition_Wait{
				Wait: &basactions.WaitParams{
					WaitFor: &basactions.WaitParams_Selector{Selector: selector},
				},
			},
		},
	}

	outcome, err := session.Run(probeCtx, instr)
	if err != nil {
		return session, fmt.Errorf("entry selector %q not reachable within %dms: %w", selector, timeoutMs, err)
	}
	if !outcome.Success {
		return session, fmt.Errorf("entry selector %q not reachable within %dms: %s", selector, timeoutMs, e.failureMessage(outcome))
	}
	return session, nil
}

func entrySelectorFromPlan(plan contracts.ExecutionPlan) (string, int) {
	if selector, ok := readString(plan.Metadata, "entrySelector"); ok {
		logrus.WithFields(logrus.Fields{
			"execution_id": plan.ExecutionID,
			"selector":     selector,
			"source":       "metadata",
		}).Debug("Using explicit entrySelector from metadata")
		return selector, readInt(plan.Metadata, "entrySelectorTimeoutMs", "entryTimeoutMs")
	}

	// Skip entry probe whenever the first actionable instruction is navigation.
	// Many workflows (especially playbooks) begin with bookkeeping steps (seed state,
	// store variables, etc.) and then navigate. Probing selectors before navigation
	// creates false timeouts because the page context doesn't exist yet.
	if len(plan.Instructions) > 0 {
		sorted := append([]contracts.CompiledInstruction{}, plan.Instructions...)
		sort.Slice(sorted, func(i, j int) bool {
			return sorted[i].Index < sorted[j].Index
		})
		for _, instr := range sorted {
			instrType := InstructionStepType(instr)
			if instrType == "navigate" {
				logrus.WithField("execution_id", plan.ExecutionID).Debug("Skipping entry probe - workflow navigates before first selector-bearing instruction")
				return "", 0
			}
			if instrType == "subflow" {
				logrus.WithField("execution_id", plan.ExecutionID).Debug("Skipping entry probe - workflow starts with subflow")
				return "", 0
			}
			if selector := actionPrimarySelector(instr.Action); selector != "" {
				timeout := readInt(plan.Metadata, "entrySelectorTimeoutMs", "entryTimeoutMs")
				logrus.WithFields(logrus.Fields{
					"execution_id": plan.ExecutionID,
					"selector":     selector,
					"instruction":  instrType,
					"source":       "instructions",
				}).Debug("Extracted entry selector from first selector-bearing instruction")
				return selector, timeout
			}
		}
	}

	selector := firstSelectorFromInstructions(plan.Instructions)
	logrus.WithFields(logrus.Fields{
		"execution_id":      plan.ExecutionID,
		"selector":          selector,
		"instruction_count": len(plan.Instructions),
		"source":            "instructions",
	}).Debug("Extracted entry selector from instructions")
	return selector, readInt(plan.Metadata, "entrySelectorTimeoutMs", "entryTimeoutMs")
}

func firstSelectorFromInstructions(instructions []contracts.CompiledInstruction) string {
	if len(instructions) == 0 {
		return ""
	}
	sorted := append([]contracts.CompiledInstruction{}, instructions...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Index < sorted[j].Index
	})
	for _, instr := range sorted {
		// Skip navigation instructions - they don't have meaningful selectors for entry probe
		// Navigation establishes the page context, so we should wait for the first
		// interactive element instead
		if InstructionStepType(instr) == "navigate" {
			continue
		}
		selector := actionPrimarySelector(instr.Action)
		if selector != "" {
			return selector
		}
	}
	return ""
}

func readString(meta map[string]any, key string) (string, bool) {
	if meta == nil {
		return "", false
	}
	raw, ok := meta[key]
	if !ok {
		return "", false
	}
	switch v := raw.(type) {
	case string:
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func readInt(meta map[string]any, keys ...string) int {
	if meta == nil {
		return 0
	}
	for _, key := range keys {
		if raw, ok := meta[key]; ok {
			switch v := raw.(type) {
			case float64:
				if v > 0 {
					return int(v)
				}
			case int:
				if v > 0 {
					return v
				}
			case int64:
				if v > 0 {
					return int(v)
				}
			}
		}
	}
	return 0
}

func (e *SimpleExecutor) emitEvent(ctx context.Context, req Request, kind contracts.EventKind, stepIndex *int, attempt *int, payload any) {
	if req.EventSink == nil {
		return
	}
	ev := contracts.EventEnvelope{
		SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
		PayloadVersion: contracts.PayloadVersion,
		Kind:           kind,
		ExecutionID:    req.Plan.ExecutionID,
		WorkflowID:     req.Plan.WorkflowID,
		StepIndex:      stepIndex,
		Attempt:        attempt,
		Sequence:       e.sequencer.Next(req.Plan.ExecutionID),
		Timestamp:      time.Now().UTC(),
		Payload:        payload,
	}
	_ = req.EventSink.Publish(ctx, ev) // Sink decides drop policy; executor is fire-and-forget.
}

func (e *SimpleExecutor) emitTelemetry(ctx context.Context, req Request, telemetry contracts.StepTelemetry) {
	if req.EventSink == nil {
		return
	}
	if telemetry.Sequence == 0 {
		telemetry.Sequence = e.nextTelemetrySequence(req.Plan.ExecutionID, telemetry.StepIndex, telemetry.Attempt)
	}
	ev := contracts.EventEnvelope{
		SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
		PayloadVersion: contracts.PayloadVersion,
		Kind:           contracts.EventKindStepTelemetry,
		ExecutionID:    req.Plan.ExecutionID,
		WorkflowID:     req.Plan.WorkflowID,
		StepIndex:      &telemetry.StepIndex,
		Attempt:        &telemetry.Attempt,
		Sequence:       e.sequencer.Next(req.Plan.ExecutionID),
		Timestamp:      telemetry.Timestamp,
		Payload:        telemetry,
	}
	_ = req.EventSink.Publish(ctx, ev)
}

func (e *SimpleExecutor) startHeartbeat(ctx context.Context, req Request, stepIndex int, attempt int, started time.Time) func() {
	if req.HeartbeatInterval <= 0 {
		return nil
	}
	ticker := time.NewTicker(req.HeartbeatInterval)
	done := make(chan struct{})

	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-done:
				ticker.Stop()
				return
			case t := <-ticker.C:
				elapsed := t.Sub(started).Milliseconds()
				telemetry := contracts.StepTelemetry{
					SchemaVersion:  contracts.TelemetrySchemaVersion,
					PayloadVersion: contracts.PayloadVersion,
					ExecutionID:    req.Plan.ExecutionID,
					StepIndex:      stepIndex,
					Attempt:        attempt,
					Kind:           contracts.TelemetryKindHeartbeat,
					Sequence:       0, // Sequence within attempt can be layered later; envelope carries ordering.
					Timestamp:      t.UTC(),
					ElapsedMs:      elapsed,
					Heartbeat: &contracts.HeartbeatTelemetry{
						Progress: 0,
						Message:  "heartbeat",
					},
				}
				e.emitTelemetry(ctx, req, telemetry)
			}
		}
	}()

	return func() { close(done) }
}

func (e *SimpleExecutor) telemetryKey(executionID uuid.UUID, stepIndex, attempt int) string {
	return fmt.Sprintf("%s:%d:%d", executionID.String(), stepIndex, attempt)
}

func (e *SimpleExecutor) nextTelemetrySequence(executionID uuid.UUID, stepIndex, attempt int) uint64 {
	e.telemetryMu.Lock()
	defer e.telemetryMu.Unlock()

	if e.telemetrySeq == nil {
		e.telemetrySeq = make(map[string]uint64)
	}
	key := e.telemetryKey(executionID, stepIndex, attempt)
	e.telemetrySeq[key]++
	return e.telemetrySeq[key]
}

func valueOrDefault(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func intOrDefault(value, fallback int) int {
	if value != 0 {
		return value
	}
	return fallback
}

// resolveReuseMode selects the session reuse policy from the request, plan metadata, or environment.

func (e *SimpleExecutor) ensureNavigation(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, nodeID string, stepType string) (engine.EngineSession, error) {
	if !requiresNavigationStepType(stepType) {
		return session, nil
	}
	if execCtx.navigation != nil && execCtx.navigation.hasNavigated {
		return session, nil
	}
	startURL := strings.TrimSpace(req.StartURL)
	if startURL == "" {
		if attempt := lastFailedNavigate(execCtx.navigation); attempt != nil {
			return session, fmt.Errorf(
				"navigation required before step %q (%s): prior navigate step %q (url=%s) failed: %s; "+
					"fix the navigate target or add a fallback (CLI: --start-url <url>)",
				nodeID,
				stepType,
				attempt.nodeID,
				attempt.url,
				attempt.summary,
			)
		}
		return session, fmt.Errorf(
			"navigation required before step %q (%s): no prior navigate step and no start_url provided; "+
				"add a navigate node in a parent workflow or pass execution parameters start_url (CLI: --start-url <url>)",
			nodeID,
			stepType,
		)
	}
	if session == nil {
		newSession, err := eng.StartSession(ctx, spec)
		if err != nil {
			return session, fmt.Errorf("start session for start_url navigation: %w", err)
		}
		session = newSession
	}

	instruction := contracts.CompiledInstruction{
		Index:  -1,
		NodeID: "__start_url__",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &basactions.ActionDefinition_Navigate{
				Navigate: &basactions.NavigateParams{
					Url: startURL,
				},
			},
		},
	}

	outcome, err := session.Run(ctx, instruction)
	if err != nil {
		return session, fmt.Errorf("start_url navigation failed (%s) before step %q: %w", startURL, nodeID, err)
	}
	if !outcome.Success {
		return session, fmt.Errorf("start_url navigation failed (%s) before step %q: %s", startURL, nodeID, e.failureMessage(outcome))
	}

	markNavigation(execCtx.navigation)
	return session, nil
}

func requiresNavigationStepType(stepType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(stepType))
	normalized = strings.ReplaceAll(normalized, "_", "")
	switch normalized {
	// Evaluate can seed or transform execution state without accessing the
	// browser (for example the reusable load-seed-state fixture). Requiring a
	// page navigation for it makes those deterministic setup flows impossible.
	case "", "navigate", "setvariable", "evaluate", "subflow", "loop", "conditional":
		return false
	default:
		return true
	}
}

func isNavigateInstruction(instruction contracts.CompiledInstruction) bool {
	return IsActionType(instruction, basactions.ActionType_ACTION_TYPE_NAVIGATE)
}

type sessionArtifactCloser interface {
	CloseWithArtifacts(ctx context.Context) (*driver.CloseSessionResponse, error)
}

type sessionArtifactDownloader interface {
	DownloadArtifact(ctx context.Context, path string) (*driver.ArtifactDownload, error)
}

// ExecutionFinalizationError marks artifact/session teardown failure so the
// workflow owner can retain it when cancellation is also the terminal cause.
type ExecutionFinalizationError struct {
	Cause error
}

func (e *ExecutionFinalizationError) Error() string {
	if e == nil || e.Cause == nil {
		return "execution finalization failed"
	}
	return e.Cause.Error()
}

func (e *ExecutionFinalizationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Finalization is part of the execution outcome. Persist available evidence even
// when another artifact fails, while retaining every failure in the returned error.
func closeSessionWithArtifacts(ctx context.Context, session engine.EngineSession, plan contracts.ExecutionPlan, recorder executionwriter.ExecutionWriter) error {
	if session == nil {
		return nil
	}
	closer, ok := session.(sessionArtifactCloser)
	if !ok {
		return session.Close(ctx)
	}
	artifacts, closeErr := closer.CloseWithArtifacts(ctx)
	if artifacts == nil || recorder == nil {
		return closeErr
	}

	candidates := make([]executionwriter.ExternalArtifact, 0, len(artifacts.VideoPaths)+2)
	for index, path := range artifacts.VideoPaths {
		candidates = append(candidates, executionwriter.ExternalArtifact{
			ArtifactType: "video_meta", Label: fmt.Sprintf("video-%d", index+1), Path: path,
			Payload: map[string]any{"page_index": index},
		})
	}
	candidates = append(candidates,
		executionwriter.ExternalArtifact{ArtifactType: "trace_meta", Label: "trace", Path: artifacts.TracePath},
		executionwriter.ExternalArtifact{ArtifactType: "har_meta", Label: "har", Path: artifacts.HARPath})
	downloader, _ := session.(sessionArtifactDownloader)
	external := make([]executionwriter.ExternalArtifact, 0, len(candidates))
	result := closeErr
	extensions := map[string]string{"video_meta": ".webm", "trace_meta": ".zip", "har_meta": ".har"}
	for _, artifact := range candidates {
		source := strings.TrimSpace(artifact.Path)
		if source == "" {
			continue
		}
		extension := extensions[artifact.ArtifactType]
		path, contentType, cleanup, err := resolveArtifactPath(ctx, downloader, source, extension)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("resolve %s artifact %q: %w", artifact.Label, source, err))
			continue
		}
		if cleanup != nil {
			defer cleanup()
		}
		artifact.Path, artifact.ContentType = path, contentType
		if artifact.Payload == nil {
			artifact.Payload = make(map[string]any)
		}
		artifact.Payload["source_path"] = source
		external = append(external, artifact)
	}
	if len(external) > 0 {
		if err := recorder.RecordExecutionArtifacts(ctx, plan, external); err != nil {
			result = errors.Join(result, fmt.Errorf("persist execution artifacts: %w", err))
		}
	}
	return result
}

func downloadSessionArtifact(ctx context.Context, downloader sessionArtifactDownloader, sourcePath string, fallbackExt string) (string, string, func(), error) {
	if downloader == nil {
		return "", "", nil, errors.New("artifact downloader unavailable")
	}
	download, err := downloader.DownloadArtifact(ctx, sourcePath)
	if err != nil {
		return "", "", nil, err
	}
	if download == nil || download.Reader == nil {
		return "", "", nil, errors.New("artifact download returned empty reader")
	}
	defer download.Reader.Close()

	ext := filepath.Ext(sourcePath)
	if ext == "" {
		ext = extensionForContentType(download.ContentType)
	}
	if ext == "" {
		ext = fallbackExt
	}
	if ext == "" {
		ext = ".bin"
	}
	tmpFile, err := os.CreateTemp("", "bas-artifact-*"+ext)
	if err != nil {
		return "", "", nil, err
	}
	if _, err := storage.CopyReaderToOpenFile(download.Reader, tmpFile); err != nil {
		_ = os.Remove(tmpFile.Name())
		return "", "", nil, err
	}
	cleanup := func() { _ = os.Remove(tmpFile.Name()) }
	return tmpFile.Name(), download.ContentType, cleanup, nil
}

func resolveArtifactPath(ctx context.Context, downloader sessionArtifactDownloader, sourcePath string, fallbackExt string) (string, string, func(), error) {
	info, statErr := os.Stat(sourcePath)
	if statErr == nil {
		if !info.Mode().IsRegular() {
			return "", "", nil, fmt.Errorf("artifact is not a regular file: %s", sourcePath)
		}
		return sourcePath, "", nil, nil
	}
	if downloader == nil {
		return "", "", nil, statErr
	}
	return downloadSessionArtifact(ctx, downloader, sourcePath, fallbackExt)
}

func extensionForContentType(contentType string) string {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "image/gif":
		return ".gif"
	default:
		return ""
	}
}

func extractViewport(metadata map[string]any) (int, int) {
	raw, ok := metadata["executionViewport"].(map[string]any)
	if !ok || raw == nil {
		logrus.WithFields(logrus.Fields{
			"metadata":          metadata,
			"executionViewport": metadata["executionViewport"],
			"type_ok":           ok,
		}).Warn("extractViewport: executionViewport not found or wrong type")
		return 0, 0
	}
	width := state.IntValue(raw, "width")
	height := state.IntValue(raw, "height")
	logrus.WithFields(logrus.Fields{
		"raw":    raw,
		"width":  width,
		"height": height,
	}).Info("extractViewport: extracted viewport dimensions")
	return width, height
}

// extractFakeMicrophoneWav extracts the compiler-resolved fake microphone WAV
// path from plan metadata. Empty when the workflow does not request fake media.
func extractFakeMicrophoneWav(metadata map[string]any) string {
	if v, ok := metadata["fakeMediaMicrophoneWav"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// extractElectronValidation reads the target seam from execution metadata.
// Plans are persisted as JSON-shaped metadata, so decode through JSON rather
// than relying on map type assertions that only work for in-process callers.
// A target without its run-bound context is rejected before session creation.
func extractElectronValidation(metadata map[string]any) (*driver.AppTarget, *driver.ValidationContext, error) {
	if metadata == nil {
		return nil, nil, nil
	}
	rawTarget, targetOK := metadata["app_target"]
	if !targetOK {
		rawTarget, targetOK = metadata["electronTarget"]
	}
	if !targetOK || rawTarget == nil {
		return nil, nil, nil
	}
	rawContext, contextOK := metadata["validation_context"]
	if !contextOK {
		rawContext, contextOK = metadata["validationContext"]
	}
	if !contextOK || rawContext == nil {
		return nil, nil, fmt.Errorf("electron target requires a validation context")
	}

	var target driver.AppTarget
	if err := decodeExecutionMetadata(rawTarget, &target); err != nil {
		return nil, nil, fmt.Errorf("decode electron target: %w", err)
	}
	var validationContext driver.ValidationContext
	if err := decodeExecutionMetadata(rawContext, &validationContext); err != nil {
		return nil, nil, fmt.Errorf("decode Electron validation context: %w", err)
	}
	if strings.TrimSpace(validationContext.IsolationLeaseID) == "" {
		return nil, nil, fmt.Errorf("electron validation context requires an isolation lease")
	}
	return &target, &validationContext, nil
}

func decodeExecutionMetadata(raw any, dst any) error {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, dst)
}

// extractFrameStreamingConfig extracts frame streaming configuration from plan metadata.
// Returns nil if frame streaming is not enabled or not configured.
// Frame streaming enables live preview during workflow execution.
func extractFrameStreamingConfig(metadata map[string]any, executionID uuid.UUID) *engine.FrameStreamingConfig {
	raw, ok := metadata["frameStreaming"].(map[string]any)
	if !ok || raw == nil {
		return nil
	}

	// Check if explicitly enabled
	enabled, _ := raw["enabled"].(bool)
	if !enabled {
		return nil
	}

	// Build callback URL for this execution
	apiHost := os.Getenv("API_HOST")
	if apiHost == "" {
		apiHost = "127.0.0.1"
	}
	apiPort := os.Getenv("API_PORT")
	if apiPort == "" {
		apiPort = "8080"
	}

	// Extract quality, fps, scale with defaults
	quality := state.IntValue(raw, "quality")
	if quality <= 0 {
		quality = 55 // Default JPEG quality
	}
	fps := state.IntValue(raw, "fps")
	if fps <= 0 {
		fps = 30 // Default FPS
	}
	scale := "css"
	if s, ok := raw["scale"].(string); ok && s != "" {
		scale = s
	}

	config := &engine.FrameStreamingConfig{
		URL:     fmt.Sprintf("ws://%s:%s/ws/frames", apiHost, apiPort),
		Quality: quality,
		FPS:     fps,
		Scale:   scale,
	}

	logrus.WithFields(logrus.Fields{
		"execution_id": executionID,
		"stream_url":   config.URL,
		"quality":      quality,
		"fps":          fps,
		"scale":        scale,
	}).Info("extractFrameStreamingConfig: enabled live frame streaming")

	return config
}

// telemetryCollector returns the configured collector, defaulting to the
// inert NoOpCollector so a zero-value executor never panics.
func (e *SimpleExecutor) telemetryCollector() driver.TelemetryCollector {
	if e.telemetry == nil {
		return driver.NoOpCollector{}
	}
	return e.telemetry
}

func (e *SimpleExecutor) runWithRetries(ctx context.Context, req Request, session engine.EngineSession, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	instruction.InvocationID = uuid.NewString()
	cfg := retryConfigFromInstruction(instruction)
	var lastOutcome contracts.StepOutcome
	var lastErr error
	delay := cfg.Delay
	timeout := instructionTimeout(req.Plan, instruction)

	// Apply execution-level navigation wait default if applicable
	instruction = applyNavigationWaitDefault(instruction, req.NavigationWaitUntil)

	// Tell the driver whether this step's screenshot is worth capturing. The
	// API owns the policy so the driver stays a mechanism, and so a validation
	// suite can stop paying for imagery that a replay audience would want.
	instruction = applyTelemetryDirective(instruction, req.ArtifactConfig)

	for attempt := 1; attempt <= cfg.MaxAttempts; attempt++ {
		instruction.Attempt = attempt
		attemptStart := time.Now().UTC()

		attemptCtx := ctx
		var cancel context.CancelFunc
		if timeout > 0 {
			// Add 2 seconds of buffer time to account for HTTP overhead, network latency,
			// and playwright-driver internal polling logic. The driver needs the full timeout
			// duration to poll for element presence/absence, but the HTTP context deadline
			// would otherwise cut it off before polling completes.
			httpBufferTime := 2 * time.Second
			attemptCtx, cancel = context.WithTimeout(ctx, timeout+httpBufferTime)
		}

		collector := e.telemetryCollector()
		attemptCtx = collector.BeforeStep(attemptCtx, instruction)
		outcome, err := session.Run(attemptCtx, instruction)
		collector.AfterStep(attemptCtx, instruction, outcome, err)
		if cancel != nil {
			cancel()
		}

		outcome.Attempt = attempt
		outcome = e.normalizeOutcome(req.Plan, instruction, attempt, attemptStart, outcome, err)

		if req.Recorder != nil && outcome.Failure != nil {
			_ = req.Recorder.RecordTelemetry(ctx, req.recordingPlan(), contracts.StepTelemetry{
				SchemaVersion:  contracts.TelemetrySchemaVersion,
				PayloadVersion: contracts.PayloadVersion,
				ExecutionID:    req.Plan.ExecutionID,
				StepIndex:      instruction.Index,
				Attempt:        attempt,
				Kind:           contracts.TelemetryKindRetry,
				Sequence:       e.nextTelemetrySequence(req.Plan.ExecutionID, instruction.Index, attempt),
				Timestamp:      time.Now().UTC(),
				Retry: &contracts.RetryTelemetry{
					Attempt:     attempt,
					MaxAttempts: cfg.MaxAttempts,
					Reason:      outcome.Failure,
				},
			})
		}

		lastOutcome, lastErr = outcome, err
		if err == nil && outcome.Success {
			return outcome, nil
		}
		if attempt >= cfg.MaxAttempts || (outcome.Failure != nil && !outcome.Failure.Retryable) {
			return outcome, err
		}

		select {
		case <-ctx.Done():
			return outcome, ctx.Err()
		case <-time.After(delay):
		}
		delay = time.Duration(float64(delay) * cfg.BackoffFactor)
	}

	return lastOutcome, lastErr
}

type retryConfig struct {
	MaxAttempts   int
	Delay         time.Duration
	BackoffFactor float64
}

func retryConfigFromInstruction(instruction contracts.CompiledInstruction) retryConfig {
	cfg := retryConfig{
		MaxAttempts:   1,
		Delay:         750 * time.Millisecond,
		BackoffFactor: 1.5,
	}
	resilience, ok := instruction.Context["resilience"].(map[string]any)
	if !ok {
		return cfg
	}
	if maxAttempts, ok := contextInt(resilience["maxAttempts"]); ok && maxAttempts > 0 {
		cfg.MaxAttempts = maxAttempts
	}
	if delayMs, ok := contextInt(resilience["delayMs"]); ok && delayMs >= 0 {
		cfg.Delay = time.Duration(delayMs) * time.Millisecond
	}
	if backoffFactor, ok := contextFloat(resilience["backoffFactor"]); ok && backoffFactor >= 1 {
		cfg.BackoffFactor = backoffFactor
	}
	if cfg.MaxAttempts < 1 {
		cfg.MaxAttempts = 1
	}
	if cfg.BackoffFactor < 1 {
		cfg.BackoffFactor = 1
	}
	return cfg
}

func contextInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), float64(int(typed)) == typed
	default:
		return 0, false
	}
}

func contextFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}

// instructionTimeout returns a step-level timeout derived from instruction params or plan metadata.
// timeoutMs is expected to be milliseconds; zero disables executor-side deadline enforcement.
func instructionTimeout(plan contracts.ExecutionPlan, instruction contracts.CompiledInstruction) time.Duration {
	ms := 0
	ms = actionTimeoutMs(instruction.Action)
	if ms <= 0 {
		if v, ok := plan.Metadata["defaultTimeoutMs"]; ok {
			switch t := v.(type) {
			case int:
				ms = t
			case int64:
				ms = int(t)
			case float64:
				ms = int(t)
			}
		}
	}
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// Timeout configuration defaults for dynamic timeout calculation.
// Values are overridden by config.Execution when present.
const (
	// baseExecutionTimeout is the minimum overhead for session setup, network round-trips, etc.
	baseExecutionTimeout = 30 * time.Second
	// perStepTimeout is the additional time allocated per instruction in a simple workflow.
	perStepTimeout = 10 * time.Second
	// perStepTimeoutWithSubflows increases per-step allocation for workflows with nested execution.
	perStepTimeoutWithSubflows = 15 * time.Second
	// minExecutionTimeout prevents unreasonably short timeouts for small workflows.
	minExecutionTimeout = 90 * time.Second
	// maxExecutionTimeout is the conservative default. Long-form callers can
	// opt into the separately bounded explicit timeout; the driver/API HTTP
	// ceilings are sized for that two-hour qualification upper bound.
	maxExecutionTimeout = 270 * time.Second // 4.5 minutes
)

// executionTimeout reads the execution-level timeout (ms) from plan metadata.
// If not explicitly set, it calculates a dynamic timeout based on step count.
func executionTimeout(plan contracts.ExecutionPlan) time.Duration {
	// Check for explicit timeout in metadata (takes precedence)
	if plan.Metadata != nil {
		if requestedMs := readInt(plan.Metadata, "executionTimeoutMs", "execution_timeout_ms"); requestedMs > 0 {
			maxExplicit := config.Load().Execution.ExplicitMaxTimeout
			if maxExplicit <= 0 {
				maxExplicit = 2 * time.Hour
			}
			requested := time.Duration(requestedMs) * time.Millisecond
			if requested > maxExplicit {
				return maxExplicit
			}
			return requested
		}
	}

	// Calculate dynamic timeout based on step count and complexity
	return computeDynamicTimeout(plan)
}

// computeDynamicTimeout calculates execution timeout based on the number and type of instructions.
// Formula: base + (stepCount * perStepTimeout), clamped to [min, max]
// This ensures complex workflows get proportionally more time while preventing unbounded timeouts.
func computeDynamicTimeout(plan contracts.ExecutionPlan) time.Duration {
	execCfg := config.Load().Execution

	base := execCfg.BaseTimeout
	if base <= 0 {
		base = baseExecutionTimeout
	}
	perStep := execCfg.PerStepTimeout
	if perStep <= 0 {
		perStep = perStepTimeout
	}
	perStepSubflow := execCfg.PerStepSubflowTimeout
	if perStepSubflow <= 0 {
		perStepSubflow = perStepTimeoutWithSubflows
	}
	minTimeout := execCfg.MinTimeout
	if minTimeout <= 0 {
		minTimeout = minExecutionTimeout
	}
	maxTimeout := execCfg.MaxTimeout
	if maxTimeout <= 0 {
		maxTimeout = maxExecutionTimeout
	}
	// Hardening: misconfigured clamp windows (max < min) can silently create
	// extremely short execution timeouts and cause spurious DeadlineExceeded.
	// Prefer the safer interpretation: treat max as at least min.
	if maxTimeout < minTimeout {
		maxTimeout = minTimeout
	}

	stepCount := len(plan.Instructions)
	if stepCount == 0 {
		return minTimeout
	}

	// Determine if workflow has subflows (which need more time per step)
	hasSubflows := false
	for _, instr := range plan.Instructions {
		if isSubflowInstruction(instr) {
			hasSubflows = true
			break
		}
	}

	// Calculate timeout based on step count
	if hasSubflows {
		perStep = perStepSubflow
	}

	// Dynamic timeout: base + (stepCount * perStep)
	timeout := base + time.Duration(stepCount)*perStep

	// Clamp to valid range
	if timeout < minTimeout {
		return minTimeout
	}
	if timeout > maxTimeout {
		return maxTimeout
	}
	return timeout
}

func (req Request) recordingPlan() contracts.ExecutionPlan {
	if req.rootRecordingPlan != nil {
		return *req.rootRecordingPlan
	}
	return req.Plan
}

// recordOutcome owns the bounded persistence and completion-event boundary for
// every execution shape. Cancellation stops actions, not their audit trail.
func (e *SimpleExecutor) recordOutcome(ctx context.Context, req Request, outcome contracts.StepOutcome, execState *state.ExecutionState) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	result, err := req.Recorder.RecordStepOutcome(persistCtx, req.recordingPlan(), outcome)
	if err != nil {
		return fmt.Errorf("record step outcome: %w", err)
	}

	totalSteps := len(req.Plan.Instructions)
	if req.Plan.Graph != nil && len(req.Plan.Graph.Steps) > 0 {
		totalSteps = len(req.Plan.Graph.Steps)
	}
	// Only the parent plan can resume a root execution. Its subflow step
	// checkpoints after the child returns and merges the store.
	if outcome.Success && req.rootRecordingPlan == nil {
		checkpoint := executionwriter.Checkpoint{SchemaVersion: executionwriter.CheckpointVersion, ExecutionID: req.Plan.ExecutionID, WorkflowID: req.Plan.WorkflowID, LastStepIndex: outcome.StepIndex, NodeID: outcome.NodeID, TotalSteps: totalSteps, Store: execState.GetNamespace(state.NamespaceStore)}
		if err := req.Recorder.RecordCheckpoint(persistCtx, checkpoint); err != nil {
			return fmt.Errorf("record execution checkpoint: %w", err)
		}
	}

	payload := map[string]any{
		"outcome":   outcome,
		"artifacts": result.ArtifactIDs,
		"progress":  calculateProgress(outcome.StepIndex, totalSteps),
	}
	if result.TimelineArtifactID != nil {
		payload["timeline_artifact_id"] = *result.TimelineArtifactID
	}
	kind := contracts.EventKindStepCompleted
	if !outcome.Success {
		kind = contracts.EventKindStepFailed
	}
	e.emitEvent(persistCtx, req, kind, &outcome.StepIndex, &outcome.Attempt, payload)

	return nil
}

// recordTerminatedStep records an action that was canceled before dispatch.
func (e *SimpleExecutor) recordTerminatedStep(ctx context.Context, req Request, instruction contracts.CompiledInstruction, cause error) (contracts.StepOutcome, error) {
	if cause == nil {
		cause = context.Canceled
	}
	outcome := e.normalizeOutcome(req.Plan, instruction, 1, time.Now().UTC(), contracts.StepOutcome{}, cause)
	return outcome, errors.Join(cause, e.recordOutcome(ctx, req, outcome, nil))
}

// screenshotEvidenceActions are the steps whose screenshot is diagnostic rather
// than incidental. An assert is where a validation run proves its claim, and a
// navigate marks the page transition that makes a storyboard readable. A
// screenshot step is listed for intent; its handler supplies the image anyway.
var screenshotEvidenceActions = map[basactions.ActionType]bool{
	basactions.ActionType_ACTION_TYPE_ASSERT:     true,
	basactions.ActionType_ACTION_TYPE_NAVIGATE:   true,
	basactions.ActionType_ACTION_TYPE_SCREENSHOT: true,
}

// resolveStepScreenshotPolicy decides the per-step capture policy from the
// execution-wide setting and the step's action type.
//
// Kept pure and separate from instruction mutation so the policy can be tested
// without building a plan or a browser.
func resolveStepScreenshotPolicy(
	settings config.ArtifactCollectionSettings,
	action *basactions.ActionDefinition,
) basexecution.ScreenshotCapturePolicy {
	switch settings.ScreenshotPolicy {
	case basexecution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_NEVER:
		return basexecution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_NEVER
	case basexecution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_ON_FAILURE:
		if settings.CaptureValidationCheckpoints && action != nil && screenshotEvidenceActions[action.Type] {
			return basexecution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_ALWAYS
		}
		return basexecution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_ON_FAILURE
	default:
		// UNSPECIFIED and ALWAYS both mean "capture everything", which is the
		// behavior every execution had before this directive existed.
		return basexecution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_ALWAYS
	}
}

// applyTelemetryDirective stamps the resolved per-step collection intent onto
// an instruction before it is dispatched to the driver.
func applyTelemetryDirective(
	instruction contracts.CompiledInstruction,
	settings *config.ArtifactCollectionSettings,
) contracts.CompiledInstruction {
	if settings == nil {
		return instruction
	}
	instruction.Telemetry = &basexecution.StepTelemetryDirective{
		Screenshot: resolveStepScreenshotPolicy(*settings, instruction.Action),
	}
	return instruction
}

// applyNavigationWaitDefault applies the execution-level navigation wait default to a navigate instruction
// if the instruction doesn't already have an explicit wait_until value.
// This modifies the instruction in place and returns it for convenience.
func applyNavigationWaitDefault(instruction contracts.CompiledInstruction, defaultWaitUntil string) contracts.CompiledInstruction {
	if defaultWaitUntil == "" {
		return instruction
	}
	if instruction.Action == nil || instruction.Action.Type != basactions.ActionType_ACTION_TYPE_NAVIGATE {
		return instruction
	}
	navigate := instruction.Action.GetNavigate()
	if navigate == nil {
		return instruction
	}
	// Only apply default if action doesn't have an explicit wait_until
	if navigate.WaitUntil != nil && *navigate.WaitUntil != basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_UNSPECIFIED {
		return instruction
	}
	// Apply the execution-level default
	waitEvent := stringToNavigateWaitEvent(defaultWaitUntil)
	if waitEvent != basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_UNSPECIFIED {
		navigate.WaitUntil = &waitEvent
	}
	return instruction
}

// stringToNavigateWaitEvent converts a string to NavigateWaitEvent enum.
func stringToNavigateWaitEvent(s string) basactions.NavigateWaitEvent {
	switch strings.ToLower(s) {
	case "load":
		return basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_LOAD
	case "domcontentloaded":
		return basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_DOMCONTENTLOADED
	case "networkidle":
		return basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_NETWORKIDLE
	default:
		return basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_UNSPECIFIED
	}
}

// shouldContinueOnError determines if execution should continue after an error or failure.
// Priority: instruction context > request default > false (stop on error)
func shouldContinueOnError(instruction contracts.CompiledInstruction, requestDefault *bool) bool {
	if value, explicitlySet := nodeContinueOnError(instruction); explicitlySet {
		return value
	}
	// Fall back to request-level default
	if requestDefault != nil {
		return *requestDefault
	}
	// Default: stop on error
	return false
}

func nodeContinueOnError(instruction contracts.CompiledInstruction) (bool, bool) {
	if instruction.Context == nil {
		return false, false
	}
	// Compiler-produced plans use camelCase. Persisted JSON imported through
	// compatibility paths can retain the proto field spelling instead.
	for _, key := range []string{"continueOnError", "continue_on_error"} {
		if value, ok := instruction.Context[key].(bool); ok {
			return value, true
		}
	}
	return false, false
}
