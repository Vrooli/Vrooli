package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	recorded "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	autocompiler "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	autodriver "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	autoengine "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	autoevents "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/events"
	autoexecutor "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/readiness"
	sessionprofile "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile"
	sessionprofilepersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
	"google.golang.org/protobuf/proto"
)

// ExecuteWorkflow starts a workflow execution and returns the DB index record.
// Detailed execution results are written to disk by the artifact recorder.
func (s *WorkflowService) ExecuteWorkflow(ctx context.Context, workflowID uuid.UUID, parameters map[string]any) (*database.ExecutionIndex, error) {
	if err := sessionprofile.ValidateHeaderScope(ctx, nil); err != nil {
		return nil, err
	}
	releaseAdmission, releaseSlot, err := s.beginExecutionAdmission()
	if err != nil {
		return nil, err
	}
	defer releaseAdmission()
	slotTransferred := false
	defer func() {
		if !slotTransferred {
			releaseSlot()
		}
	}()
	getResp, err := s.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: workflowID.String()})
	if err != nil {
		return nil, err
	}
	if getResp == nil || getResp.Workflow == nil {
		return nil, fmt.Errorf("workflow %s not found", workflowID)
	}

	if recorded.HasRecordedInputs(getResp.Workflow.GetFlowDefinition()) {
		return nil, errors.New("recorded inputs need fresh typed parameters through ExecuteWorkflow")
	}
	store, err := autocontracts.EncodeJsonValue(parameters)
	if err != nil {
		return nil, fmt.Errorf("invalid initial store: %w", err)
	}
	inputs := &basexecution.ExecutionParameters{InitialStore: store.GetObjectValue().GetFields()}
	now := time.Now().UTC()
	exec := &database.ExecutionIndex{
		ID:          uuid.New(),
		WorkflowID:  workflowID,
		Status:      database.ExecutionStatusPending,
		TriggerType: "manual",
		StartedAt:   now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.createExecution(ctx, exec, &basexecution.Execution{
		WorkflowVersion: getResp.Workflow.Version,
		TriggerType:     basbase.TriggerType_TRIGGER_TYPE_MANUAL,
		Parameters:      inputs,
	}); err != nil {
		return nil, err
	}

	// Manual flat parameters remain in @store/; other execution options use defaults.
	s.startExecutionRunnerWithOptions(ctx, getResp.Workflow, exec.ID, parameters, nil, nil, nil, nil, nil, "", nil, "", "", "", false, nil, "", nil, releaseSlot)
	slotTransferred = true
	return exec, nil
}

// ExecuteOptions contains optional settings for workflow execution.
type ExecuteOptions struct {
	// Request is committed atomically with the index, before any runner starts.
	Request *database.ExecutionRequest `json:"-"`
	// ScheduleID links the actual browser evidence to one Workbench schedule.
	// Only a reserved fresh occurrence can supply it. It grants no authority.
	ScheduleID uuid.UUID `json:"-"`
	// EphemeralInputs is for fresh, non-resumable runs with reviewed inputs. Runtime
	// variables must never become a recovery snapshot or transcript content.
	EphemeralInputs bool                              `json:"-"`
	Journey         *autocontracts.JourneyReview      `json:"-"`
	ManagedSession  *sessionpermission.ManagedSession `json:"-"`
	// ReviewedWorkflow binds delegated execution to the exact revision and
	// content authorized by Agent Manager before any session can be opened.
	ReviewedWorkflow *basapi.WorkflowSummary
	// ExecutionID is reserved by an idempotent operation owner before dispatch.
	// A nil value preserves the ordinary random-ID behavior.
	ExecutionID *uuid.UUID
	// Resume uses the ordinary admission and runner while preserving its origin.
	ResumeAfterStep *int
	ResumedFromID   *uuid.UUID
	// EnableFrameStreaming enables live frame streaming during execution.
	// When true, the execution will stream browser frames to connected WebSocket clients.
	EnableFrameStreaming bool
	// FrameStreamingQuality sets the JPEG quality (1-100). Default: 55.
	FrameStreamingQuality int
	// FrameStreamingFPS sets the target frames per second. Default: 6.
	FrameStreamingFPS int
	// RequiresVideo forces video capture capability on the execution plan metadata.
	RequiresVideo bool
	// RequiresTrace forces trace capture capability on the execution plan metadata.
	RequiresTrace bool
	// RequiresHAR forces HAR capture capability on the execution plan metadata.
	RequiresHAR bool
	// RequiresPerfTrace forces CDP performance-trace + web-vitals capture
	// capability on the execution plan metadata. The driver attaches a
	// PerformanceTracer to the session and emits performance.json +
	// performance.web-vitals.json into the execution's artifact root.
	RequiresPerfTrace bool
	// RequiresAccessibility forces a CDP accessibility-tree snapshot on the
	// execution plan metadata. The driver walks the AX tree after the page
	// settles and writes the normalized accessibility.json
	// (bas-accessibility-snapshot/v1) into the execution's artifact root.
	RequiresAccessibility bool
	// AppTarget attaches the workflow to a target-owned Electron
	// renderer. ValidationContext must be provided with it; the context binds
	// the workflow to its artifact, target, and leased test storage.
	AppTarget         *autodriver.AppTarget
	ValidationContext *autodriver.ValidationContext
}

// requiredVideoArtifactError turns the requires-video request flag into an
// evidence contract. Capture being enabled is not sufficient: callers asking
// for video need a durable artifact they can attach to a journey or release
// record, and a missing artifact must make the execution fail closed.
func requiredVideoArtifactError(required bool, videos []ExecutionVideoArtifact, lookupErr error) error {
	if !required {
		return nil
	}
	if lookupErr != nil {
		return fmt.Errorf("required video artifact could not be verified: %w", lookupErr)
	}
	if len(videos) == 0 {
		return errors.New("required video artifact was not produced")
	}
	return nil
}

// ExecuteWorkflowAPI starts a workflow execution using proto request/response types.
func (s *WorkflowService) ExecuteWorkflowAPI(ctx context.Context, req *basapi.ExecuteWorkflowRequest) (*basapi.ExecuteWorkflowResponse, error) {
	return s.ExecuteWorkflowAPIWithOptions(ctx, req, nil)
}

// ExecuteWorkflowAPIWithOptions starts a workflow execution with additional options.
func (s *WorkflowService) ExecuteWorkflowAPIWithOptions(ctx context.Context, req *basapi.ExecuteWorkflowRequest, opts *ExecuteOptions) (*basapi.ExecuteWorkflowResponse, error) {
	if req == nil {
		return nil, errors.New("request is nil")
	}
	workflowID, err := uuid.Parse(strings.TrimSpace(req.WorkflowId))
	if err != nil {
		return nil, fmt.Errorf("invalid workflow_id: %w", err)
	}
	version := int(req.GetWorkflowVersion())

	workflowSummary, err := s.resolveWorkflowForExecution(ctx, workflowID, version)
	if err != nil {
		return nil, err
	}
	if opts != nil && opts.Request != nil {
		// The operation digest pins one saved revision. The executor resolves
		// child workflows at run time, including transitive, mutable targets.
		// Reject these before any browser action or durable admission.
		for _, node := range workflowSummary.GetFlowDefinition().GetNodes() {
			if node.GetAction().GetSubflow() != nil {
				return nil, errors.New("keyed execution requires a self-contained workflow revision")
			}
		}
	}

	if opts != nil && opts.ReviewedWorkflow != nil {
		reviewed := opts.ReviewedWorkflow
		if workflowSummary.GetId() != reviewed.GetId() || workflowSummary.GetProjectId() != reviewed.GetProjectId() ||
			workflowSummary.GetVersion() != reviewed.GetVersion() || !proto.Equal(workflowSummary.GetFlowDefinition(), reviewed.GetFlowDefinition()) {
			return nil, errors.New("workflow changed after project authorization")
		}
	}

	parameters, opts, err := recordingPlayback(workflowSummary.GetFlowDefinition(), req.Parameters, opts)
	if err != nil {
		return nil, err
	}
	initialStore, initialParams, env, artifactCfg, execBrowserProfile, projectRoot, startURL, sessionProfileID, saveSessionProfileID, restoreTabs, navigationWaitUntil, continueOnError := executionParametersToMaps(parameters)
	if opts != nil && opts.Request != nil {
		if sessionProfileID != "" && s.sessionProfileService == nil {
			return nil, errors.New("requested session profile is unavailable")
		}
		// Keyed requests carry opaque operation inputs. No screenshots,
		// network bodies, browser checkpoints or automatic profile writes.
		settings := config.DefaultArtifactSettingsForProfile(config.ProfileNone)
		artifactCfg = &settings
	}
	if err := validateProjectRoot(projectRoot); err != nil {
		return nil, err
	}
	if projectRoot == "" {
		projectRoot, err = executionProjectRoot(ctx, s.repo, workflowID)
		if err != nil {
			return nil, fmt.Errorf("resolve workflow project root: %w", err)
		}
	}
	if err := validateSeedRequirements(workflowSummary.FlowDefinition, initialStore, initialParams, env); err != nil {
		return nil, err
	}

	// Settle the opening navigation on the target scenario's declared surfaces
	// before any authored step runs. Without this a run proceeds as soon as the
	// document has loaded, so the first click can land on a page whose content
	// has not arrived — which surfaces later as a selector timeout somewhere
	// unrelated. Falls back to generic navigation, and says why.
	settle := readiness.Settle(ctx, s.readinessResolver, workflowSummary.FlowDefinition)
	if s.log != nil {
		entry := s.log.WithFields(logrus.Fields{
			"workflow_id":        workflowID,
			"readiness_strategy": settle.Strategy,
		})
		if settle.Strategy == readiness.StrategyDeclaredSurface {
			entry.WithFields(logrus.Fields{
				"profile_version":   settle.ProfileVersion,
				"route":             settle.Route,
				"required_surfaces": settle.RequiredSurfaceIDs,
			}).Info("Execution settles on declared readiness surfaces")
		} else if settle.FallbackReason != "" {
			// Info, not Debug: a silent fallback is indistinguishable from a
			// fast pass, which is the failure mode this whole contract exists
			// to remove. Say which rung was used and why.
			entry.WithField("fallback_reason", settle.FallbackReason).
				Info("Execution uses generic navigation readiness")
		}
	}

	// Saved and ad-hoc executions resolve persisted state and browser-profile
	// precedence through one owner so authenticated sessions behave identically.
	sessionProfile, err := s.resolveExecutionSessionProfile(ctx, workflowSummary.FlowDefinition, sessionProfileID, saveSessionProfileID, restoreTabs, execBrowserProfile)
	if err != nil {
		return nil, fmt.Errorf("resolve execution session profile: %w", err)
	}
	releaseAdmission, releaseSlot, err := s.beginExecutionAdmission()
	if err != nil {
		return nil, err
	}
	defer releaseAdmission()
	slotTransferred := false
	defer func() {
		if !slotTransferred {
			releaseSlot()
		}
	}()

	now := time.Now().UTC()
	exec := &database.ExecutionIndex{
		ID:          uuid.New(),
		WorkflowID:  workflowID,
		Status:      database.ExecutionStatusPending,
		TriggerType: "api",
		StartedAt:   now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	trigger := basbase.TriggerType_TRIGGER_TYPE_API
	if opts != nil {
		exec.Request = opts.Request
	}
	if opts != nil && opts.ResumedFromID != nil {
		exec.TriggerType = "resume"
		exec.ResumedFromID = opts.ResumedFromID
		trigger = basbase.TriggerType_TRIGGER_TYPE_RESUME
	}
	if err := s.createExecution(ctx, exec, &basexecution.Execution{
		WorkflowVersion: workflowSummary.Version,
		TriggerType:     trigger,
		Parameters:      admissionParameters(parameters, opts),
	}); err != nil {
		return nil, err
	}

	completion := s.startExecutionRunnerWithOptions(ctx, workflowSummary, exec.ID, initialStore, initialParams, env, artifactCfg, sessionProfile.browserProfile, sessionProfile.storageState, sessionProfile.sessionProfileVersion, opts, projectRoot, startURL, saveSessionProfileID, restoreTabs, sessionProfile.openTabs, navigationWaitUntil, continueOnError, releaseSlot)
	slotTransferred = true
	releaseAdmission()

	if req.WaitForCompletion {
		latest, err := s.waitForExecutionCompletion(ctx, exec.ID, completion)
		if err != nil {
			return nil, err
		}
		resp := &basapi.ExecuteWorkflowResponse{
			ExecutionId: latest.ID.String(),
			Status:      enums.StringToExecutionStatus(latest.Status),
			CompletedAt: autocontracts.TimePtrToTimestamp(latest.CompletedAt),
		}
		if strings.TrimSpace(latest.ErrorMessage) != "" {
			msg := latest.ErrorMessage
			resp.Error = &msg
		}
		return resp, nil
	}

	return &basapi.ExecuteWorkflowResponse{
		ExecutionId: exec.ID.String(),
		Status:      enums.StringToExecutionStatus(exec.Status),
	}, nil
}

func (s *WorkflowService) resolveWorkflowForExecution(ctx context.Context, workflowID uuid.UUID, version int) (*basapi.WorkflowSummary, error) {
	if version > 0 {
		return s.GetWorkflowVersion(ctx, workflowID, version)
	}
	getResp, err := s.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: workflowID.String()})
	if err != nil {
		return nil, err
	}
	if getResp == nil || getResp.Workflow == nil {
		return nil, fmt.Errorf("workflow %s not found", workflowID)
	}
	return getResp.Workflow, nil
}

// executionProjectCatalog is the narrow persistence seam needed to locate the
// selector manifest root for a persisted workflow execution.
type executionProjectCatalog interface {
	GetWorkflow(ctx context.Context, id uuid.UUID) (*database.WorkflowIndex, error)
	GetProject(ctx context.Context, id uuid.UUID) (*database.ProjectIndex, error)
}

// executionProjectRoot returns the persisted workflow's project directory.
// Explicit execution parameters still win; this is the safe default for
// ordinary project-backed workflow runs, including CLI executions.
func executionProjectRoot(ctx context.Context, catalog executionProjectCatalog, workflowID uuid.UUID) (string, error) {
	index, err := catalog.GetWorkflow(ctx, workflowID)
	if err != nil {
		return "", err
	}
	if index == nil || index.ProjectID == nil {
		return "", nil
	}
	project, err := catalog.GetProject(ctx, *index.ProjectID)
	if err != nil {
		return "", err
	}
	if project == nil {
		return "", nil
	}
	return strings.TrimSpace(project.FolderPath), nil
}

// validateProjectRoot rejects relative project_root values. A relative path
// would be resolved against the BAS server's working directory rather than the
// caller's, silently selecting the wrong selector manifest and scenario root.
func validateProjectRoot(projectRoot string) error {
	if projectRoot != "" && !filepath.IsAbs(projectRoot) {
		return fmt.Errorf("execution parameter project_root must be an absolute path, got %q (relative paths resolve against the BAS server working directory, not the caller's)", projectRoot)
	}
	return nil
}

// executionParametersToMaps extracts namespace maps, artifact config, browser profile, project root, start URL, session profile IDs, and execution defaults from ExecutionParameters.
// Returns: store (@store/ namespace), params (@params/ namespace), env (environment), artifact config, browser profile, projectRoot, startURL, sessionProfileID, saveSessionProfileID, restoreTabs, navigationWaitUntil, continueOnError.
// projectRoot is used for filesystem-based subflow resolution when the calling workflow has no database project.
// sessionProfileID references a stored session profile for authenticated execution.
// saveSessionProfileID specifies where to save storage state after execution.
// restoreTabs indicates whether to restore tabs from the session profile before execution.
// navigationWaitUntil and continueOnError are execution-level defaults that override workflow settings.
func executionParametersToMaps(p *basexecution.ExecutionParameters) (store map[string]any, params map[string]any, env map[string]any, artifactCfg *config.ArtifactCollectionSettings, browserProfile *sessionprofilepersistence.BrowserProfile, projectRoot string, startURL string, sessionProfileID string, saveSessionProfileID string, restoreTabs bool, navigationWaitUntil string, continueOnError *bool) {
	store = map[string]any{}
	params = map[string]any{}
	env = map[string]any{}
	if p == nil {
		return store, params, env, nil, nil, "", "", "", "", false, "", nil
	}

	for k, v := range p.InitialStore {
		store[k] = jsonValueToAny(v)
	}
	for k, v := range p.InitialParams {
		params[k] = jsonValueToAny(v)
	}
	for k, v := range p.Env {
		env[k] = jsonValueToAny(v)
	}
	// Backward compatibility: variables map<string,string> feeds @store/ as strings.
	for k, v := range p.Variables {
		if _, exists := store[k]; !exists {
			store[k] = v
		}
	}

	// Resolve artifact collection config, applying the operator-configured global
	// default profile (DEVICE_CONTROL_BROWSER_ARTIFACT_DEFAULT_PROFILE, "standard" by default) when
	// no per-execution config is supplied. An explicit per-execution profile wins.
	settings := config.ResolveArtifactSettingsWithDefault(p.ArtifactConfig, config.Load().DefaultArtifactProfile)
	artifactCfg = &settings

	// Extract the requested browser profile settings if provided. These settings
	// do not establish a site-specific detection or access outcome.
	if p.BrowserProfile != nil {
		browserProfile = sessionprofilepersistence.BrowserProfileFromProto(p.BrowserProfile)
	}

	// Extract project_root for filesystem-based subflow resolution.
	// Used by adhoc workflows that need to resolve workflowPath references.
	if p.ProjectRoot != nil {
		projectRoot = strings.TrimSpace(*p.ProjectRoot)
	}

	startURL = strings.TrimSpace(p.GetStartUrl())

	// Extract session profile ID for authenticated execution.
	// When set, the profile's storage state (cookies, localStorage) will be loaded into the browser context.
	if p.SessionProfileId != nil {
		sessionProfileID = strings.TrimSpace(*p.SessionProfileId)
	}

	// Extract save session profile ID for post-execution state capture.
	// When set, the browser's storage state will be saved to this profile after execution.
	if p.SaveSessionProfileId != nil {
		saveSessionProfileID = strings.TrimSpace(*p.SaveSessionProfileId)
	}

	// Extract tab restoration flag for session profile.
	// When true, restores the profile's saved tabs before execution.
	if p.RestoreTabs != nil {
		restoreTabs = *p.RestoreTabs
	}

	// Extract execution-level defaults for navigation and error handling.
	// These override workflow defaults but can be further overridden by per-node settings.
	if p.NavigationWaitUntil != nil {
		navigationWaitUntil = navigateWaitEventToString(*p.NavigationWaitUntil)
	}
	continueOnError = p.ContinueOnError

	return store, params, env, artifactCfg, browserProfile, projectRoot, startURL, sessionProfileID, saveSessionProfileID, restoreTabs, navigationWaitUntil, continueOnError
}

func jsonValueToAny(v *commonv1.JsonValue) any {
	return autocontracts.JsonValueToAny(v)
}

// navigateWaitEventToString converts the NavigateWaitEvent enum to a string value.
func navigateWaitEventToString(e basactions.NavigateWaitEvent) string {
	switch e {
	case basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_LOAD:
		return "load"
	case basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_DOMCONTENTLOADED:
		return "domcontentloaded"
	case basactions.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_NETWORKIDLE:
		return "networkidle"
	default:
		return ""
	}
}

func (s *WorkflowService) startExecutionRunnerWithOptions(parent context.Context, workflow *basapi.WorkflowSummary, executionID uuid.UUID, store map[string]any, params map[string]any, env map[string]any, artifactCfg *config.ArtifactCollectionSettings, browserProfile *sessionprofilepersistence.BrowserProfile, storageState json.RawMessage, sessionProfileVersion string, opts *ExecuteOptions, projectRoot string, startURL string, saveSessionProfileID string, restoreTabs bool, openTabs []sessionprofilepersistence.TabState, navigationWaitUntil string, continueOnError *bool, releaseSlot func()) <-chan struct{} {
	// Ordinary async work outlives its request. A reserved run is valid
	// only while its caller holds the two-surface lease. Keep the owner's
	// deadline and cancellation through the last action in that case.
	runner := detachedExecutionContext(parent)
	if reservationFrom(parent) != nil {
		runner = parent
	}
	ctx, cancel := context.WithCancel(runner)
	completion := make(chan struct{})
	s.storeExecutionCancel(executionID, cancel, completion)
	go func() {
		defer func() {
			if releaseSlot != nil {
				releaseSlot()
			}
			close(completion)
		}()
		if err := s.executeWorkflowAsyncWithOptions(ctx, workflow, executionID, store, params, env, artifactCfg, browserProfile, storageState, sessionProfileVersion, opts, projectRoot, startURL, saveSessionProfileID, restoreTabs, openTabs, navigationWaitUntil, continueOnError); err != nil && s.log != nil {
			s.log.WithError(err).WithField("execution_id", executionID).Warn("Execution did not complete successfully")
		}
	}()
	return completion
}

// waitForExecutionCompletion joins the owned runner, including deferred cleanup,
// then checks its persisted receipt. A request ending does not stop execution.
func (s *WorkflowService) waitForExecutionCompletion(ctx context.Context, executionID uuid.UUID, completion <-chan struct{}) (*database.ExecutionIndex, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-completion:
	}
	latest, err := s.repo.GetExecution(ctx, executionID)
	if err != nil {
		return nil, err
	}
	if latest == nil || latest.CompletedAt == nil {
		return nil, fmt.Errorf("execution %s runner exited without a persisted terminal result", executionID)
	}
	return latest, nil
}

func detachedExecutionContext(parent context.Context) context.Context {
	// Preserve the durable execution metadata (including routed test isolation)
	// while explicitly dropping the request's cancellation and deadline. The
	// caller owns this context's lifecycle through storeExecutionCancel.
	return context.WithoutCancel(parent)
}

// executeWorkflowAsyncWithOptions runs a workflow asynchronously with optional settings.
// projectRoot is the absolute path to the project root for filesystem-based subflow resolution.
// browserProfile carries requested signal and interaction settings for the execution.
// storageState contains cookies/localStorage from a session profile for authenticated execution.
// saveSessionProfileID specifies where to save storage state after successful execution.
// restoreTabs indicates whether to restore tabs from the session profile before execution.
// openTabs contains the saved tab states to restore (only used when restoreTabs is true).
// navigationWaitUntil and continueOnError are execution-level defaults that override workflow settings.
func (s *WorkflowService) executeWorkflowAsyncWithOptions(ctx context.Context, workflow *basapi.WorkflowSummary, executionID uuid.UUID, store map[string]any, params map[string]any, env map[string]any, artifactCfg *config.ArtifactCollectionSettings, browserProfile *sessionprofilepersistence.BrowserProfile, storageState json.RawMessage, sessionProfileVersion string, opts *ExecuteOptions, projectRoot string, startURL string, saveSessionProfileID string, restoreTabs bool, openTabs []sessionprofilepersistence.TabState, navigationWaitUntil string, continueOnError *bool) (runErr error) {
	defer s.cancelExecutionByID(executionID)
	// Keep the same cancellation owner and join barrier for follow-up checks.
	// Their verdict is independent of the persisted workflow result.
	if opts != nil && opts.Journey != nil && opts.Journey.Complete != nil {
		review := opts.Journey
		defer func() {
			if err := review.Complete(ctx, executionID, review.Observation, runErr == nil && ctx.Err() == nil); err != nil && s.log != nil {
				s.log.WithField("execution_id", executionID.String()).Warn("Browser validation evidence could not be finalized")
			}
		}()
	}

	// Execution cancellation must stop the runner, but it must not cancel the
	// persistence context used to publish the terminal status and evidence.
	// Otherwise StopExecution leaves the durable record stuck in `running` and
	// callers cannot distinguish a cancelled execution from a hung one.
	persistenceCtx := context.WithoutCancel(ctx)
	execIndex, err := s.repo.GetExecution(persistenceCtx, executionID)
	if err != nil {
		return fmt.Errorf("read execution before starting: %w", err)
	}
	if execIndex == nil {
		return fmt.Errorf("execution %s missing before starting", executionID)
	}

	engineName := autoengine.FromEnv().Resolve("")
	eventSink := s.newEventSink()
	if eventSink != nil {
		defer eventSink.CloseExecution(executionID)
	}
	// An unwinding panic must not acquire a successful terminal receipt.
	runErr = errors.New("execution interrupted before producing a result")
	defer func() {
		// Executor errors can quote typed inputs, even when artifact capture
		// is disabled. Sanitize before the durable index, event and runner log.
		if opts != nil && opts.Request != nil && runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				runErr = context.Canceled
			} else {
				runErr = errors.New("private workflow interrupted or failed, verify the original outcome before taking further action")
			}
		}
		runErr = errors.Join(runErr, s.finalizeExecution(ctx, execIndex, eventSink, runErr))
	}()
	if err := s.persistExecutionStatus(persistenceCtx, executionID, database.ExecutionStatusRunning, nil, nil, time.Now().UTC()); err != nil {
		return fmt.Errorf("persist running execution before effects: %w", err)
	}

	// Resolve the artifact config for this execution. Legacy callers
	// (ExecuteWorkflow with flat params) pass nil; fall back to the operator-
	// configured default profile rather than the "collect everything" default.
	if artifactCfg == nil {
		settings := config.ResolveArtifactSettingsWithDefault(nil, config.Load().DefaultArtifactProfile)
		artifactCfg = &settings
	}

	// Configure artifact collection settings scoped to this execution before it
	// starts. Per-execution scoping prevents concurrent executions from leaking
	// each other's profile through the shared recorder.
	if s.artifactRecorder != nil {
		s.artifactRecorder.SetArtifactConfigForExecution(executionID, artifactCfg)
		defer s.artifactRecorder.ForgetExecution(executionID)
	}

	plan, err := autocompiler.Compile(ctx, workflow, autocompiler.Options{
		ExecutionID: executionID, ProjectRoot: projectRoot,
		DeferScenarioURLResolution: opts != nil && opts.AppTarget != nil,
	})
	if err != nil {
		return err
	}

	if opts != nil && opts.RequiresVideo {
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		plan.Metadata["requiresVideo"] = true
	}
	if opts != nil && opts.RequiresTrace {
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		plan.Metadata["requiresTracing"] = true
	}
	if opts != nil && opts.RequiresHAR {
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		plan.Metadata["requiresHar"] = true
	}
	if opts != nil && opts.RequiresPerfTrace {
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		plan.Metadata["requiresPerformanceTrace"] = true
	}
	if opts != nil && opts.RequiresAccessibility {
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		plan.Metadata["requiresAccessibility"] = true
	}
	if opts != nil && opts.AppTarget != nil {
		if opts.ValidationContext == nil || strings.TrimSpace(opts.ValidationContext.IsolationLeaseID) == "" {
			return errors.New("Electron target requires a lease-bound validation context")
		}
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		plan.Metadata["app_target"] = opts.AppTarget
		plan.Metadata["validation_context"] = opts.ValidationContext
	}

	// Inject frame streaming config into plan metadata if enabled.
	// The SimpleExecutor reads this from plan.Metadata["frameStreaming"] to configure
	// the driver session with frame streaming callbacks.
	if opts != nil && opts.EnableFrameStreaming {
		if plan.Metadata == nil {
			plan.Metadata = make(map[string]any)
		}
		fsConfig := map[string]any{
			"enabled": true,
		}
		// Apply custom quality if specified, otherwise use default (55)
		if opts.FrameStreamingQuality > 0 {
			fsConfig["quality"] = opts.FrameStreamingQuality
		}
		// Apply custom FPS if specified, otherwise use default (6)
		if opts.FrameStreamingFPS > 0 {
			fsConfig["fps"] = opts.FrameStreamingFPS
		}
		plan.Metadata["frameStreaming"] = fsConfig
	}

	req := autoexecutor.Request{
		Plan:              plan,
		EngineName:        engineName,
		EngineFactory:     s.engineFactory,
		Recorder:          s.artifactRecorder,
		EventSink:         eventSink,
		HeartbeatInterval: 2 * time.Second,
		// Leave this unset so the executor resolves the workflow's declared
		// sessionReuseMode metadata. The historical explicit "reuse" value
		// silently overrode an adhoc caller's isolation policy.
		ReuseMode:             "",
		SessionProfileVersion: sessionProfileVersion,
		WorkflowResolver:      s,

		MaxSubflowDepth:     5,
		ProjectRoot:         projectRoot,
		InitialStore:        store,
		InitialParams:       params,
		Env:                 env,
		StartURL:            strings.TrimSpace(startURL),
		ArtifactConfig:      artifactCfg,
		BrowserProfile:      browserProfile,
		StorageState:        storageState,
		RestoreTabs:         restoreTabs,
		OpenTabs:            openTabs,
		NavigationWaitUntil: navigationWaitUntil,
		ContinueOnError:     continueOnError,
	}
	if opts != nil {
		req.Journey = opts.Journey
		req.EphemeralInputs = opts.EphemeralInputs
		req.ManagedSession = opts.ManagedSession
		req.ResumeAfterStep = opts.ResumeAfterStep
		req.ResumedFromID = opts.ResumedFromID
	}
	// A release check always needs a new review and both leases. Even a
	// check without typed input cannot become a resumable browser run.
	if req.EphemeralInputs || reservationFrom(ctx) != nil {
		req.ReuseMode = autoengine.ReuseModeFresh
		req.DisableCheckpoints = true
	}

	// Set up callback to save storage state after successful execution
	if saveSessionProfileID != "" && s.sessionProfileService != nil {
		if s.log != nil {
			s.log.WithFields(logrus.Fields{
				"execution_id":            executionID.String(),
				"save_session_profile_id": saveSessionProfileID,
			}).Info("Setting up storage state save callback")
		}
		profileID := saveSessionProfileID // capture for closure
		req.SaveStorageStateCallback = func(storageState json.RawMessage) error {
			if s.log != nil {
				s.log.WithFields(logrus.Fields{
					"execution_id":            executionID.String(),
					"save_session_profile_id": profileID,
					"storage_state_size":      len(storageState),
				}).Info("Saving storage state to session profile")
			}
			_, err := s.sessionProfileService.SaveStorageState(sessionprofilepersistence.ProfileID(profileID), storageState)
			if err != nil && s.log != nil {
				s.log.WithError(err).WithFields(logrus.Fields{
					"execution_id":            executionID.String(),
					"save_session_profile_id": profileID,
				}).Error("Failed to save storage state to session profile")
			}
			return err
		}
	} else if saveSessionProfileID != "" && s.sessionProfileService == nil {
		if s.log != nil {
			s.log.WithFields(logrus.Fields{
				"execution_id":            executionID.String(),
				"save_session_profile_id": saveSessionProfileID,
			}).Warn("Cannot save session state: session profiles service not available")
		}
	}

	executor := s.executor
	if executor == nil {
		executor = autoexecutor.NewSimpleExecutor(nil)
	}
	executionErr := executor.Execute(ctx, req)
	if executionErr == nil && opts != nil && opts.RequiresVideo {
		videos, artifactErr := s.GetExecutionVideoArtifacts(persistenceCtx, executionID)
		executionErr = requiredVideoArtifactError(true, videos, artifactErr)
	}

	return executionErr
}

func profileVersionForReuse(profile *sessionprofilepersistence.SessionProfile) string {
	if profile == nil || profile.ID == "" {
		return ""
	}
	browserProfile, err := json.Marshal(profile.BrowserProfile)
	if err != nil {
		return ""
	}
	contextVersion := make([]byte, 0, len(profile.ID)+len(profile.StorageState)+len(browserProfile)+2)
	contextVersion = append(contextVersion, string(profile.ID)...)
	contextVersion = append(contextVersion, 0)
	contextVersion = append(contextVersion, profile.StorageState...)
	contextVersion = append(contextVersion, 0)
	contextVersion = append(contextVersion, browserProfile...)
	sum := sha256.Sum256(contextVersion)
	return hex.EncodeToString(sum[:])
}

// finalizeExecution is the sole terminal index and notification owner.
// A notification describes a committed status, never an attempted write.
func (s *WorkflowService) finalizeExecution(ctx context.Context, execIndex *database.ExecutionIndex, eventSink autoevents.Sink, runErr error) error {
	persistenceCtx := context.WithoutCancel(ctx)
	status, errMsg := executionOutcome(ctx, runErr)
	now := time.Now().UTC()
	var errPtr *string
	if errMsg != "" {
		errPtr = &errMsg
	}
	if err := s.persistExecutionStatus(persistenceCtx, execIndex.ID, status, errPtr, &now, now); err != nil {
		return fmt.Errorf("persist terminal execution status %s: %w", status, err)
	}

	// Emit execution completion event via WebSocket so UI gets notified of the final status
	if eventSink != nil {
		eventKind := autocontracts.EventKindExecutionCompleted
		if status == database.ExecutionStatusFailed {
			eventKind = autocontracts.EventKindExecutionFailed
		} else if status == database.ExecutionStatusCancelled {
			eventKind = autocontracts.EventKindExecutionCancelled
		}
		payload := map[string]any{
			"status": status,
		}
		if errMsg != "" {
			payload["error"] = errMsg
		}
		return eventSink.Publish(persistenceCtx, autocontracts.EventEnvelope{
			SchemaVersion:  autocontracts.EventEnvelopeSchemaVersion,
			PayloadVersion: autocontracts.PayloadVersion,
			Kind:           eventKind,
			ExecutionID:    execIndex.ID,
			WorkflowID:     execIndex.WorkflowID,
			Timestamp:      now,
			Payload:        payload,
		})
	}
	return nil
}

func (s *WorkflowService) storeExecutionCancel(executionID uuid.UUID, cancel context.CancelFunc, done <-chan struct{}) {
	if s == nil {
		return
	}
	s.executionCancels.Store(executionID, executionControl{cancel: cancel, done: done})
}

func (s *WorkflowService) cancelExecutionByID(executionID uuid.UUID) {
	if s == nil {
		return
	}
	if value, ok := s.executionCancels.Load(executionID); ok {
		if control, ok := value.(executionControl); ok && control.cancel != nil {
			control.cancel()
		}
	}
	s.executionCancels.Delete(executionID)
}

func (s *WorkflowService) StopExecution(ctx context.Context, executionID uuid.UUID) error {
	if s == nil {
		return errors.New("workflow service not configured")
	}
	value, ok := s.executionCancels.Load(executionID)
	if !ok {
		if s.repo == nil {
			return fmt.Errorf("execution %s has no local cancellation owner", executionID)
		}
		execution, err := s.repo.GetExecution(ctx, executionID)
		if err != nil {
			return fmt.Errorf("check execution %s before acknowledging stop: %w", executionID, err)
		}
		if execution != nil && (execution.Status == database.ExecutionStatusPending || execution.Status == database.ExecutionStatusRunning) {
			return fmt.Errorf("execution %s is %s but this API process has no cancellation owner", executionID, execution.Status)
		}
		return nil
	}
	control, ok := value.(executionControl)
	if !ok {
		return errors.New("execution cancellation state is invalid")
	}
	return cancelAndJoinExecutionOwners(ctx, map[uuid.UUID]executionControl{executionID: control})
}

// executionOutcome preserves successful completion in a stop race and uses
// cancellation evidence instead of matching arbitrary error-message substrings.
func executionOutcome(ctx context.Context, runErr error) (string, string) {
	if runErr == nil {
		return database.ExecutionStatusCompleted, ""
	}
	// Expiry withdraws a reservation's authority in the same way as
	// cancellation. A step timeout under an active lease remains a failure.
	if errors.Is(runErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) || reservationFrom(ctx) != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		var finalizationErr *autoexecutor.ExecutionFinalizationError
		if errors.As(runErr, &finalizationErr) {
			return database.ExecutionStatusCancelled, fmt.Sprintf("execution cancelled; finalization failed: %s", finalizationErr)
		}
		return database.ExecutionStatusCancelled, "execution cancelled"
	}
	return database.ExecutionStatusFailed, runErr.Error()
}

func (s *WorkflowService) ListExecutions(ctx context.Context, query database.ExecutionQuery) ([]*database.ExecutionIndex, int, error) {
	if s == nil {
		return nil, 0, fmt.Errorf("workflow service not configured")
	}
	return s.repo.ListExecutions(ctx, query)
}
