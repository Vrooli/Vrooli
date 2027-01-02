package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	basrecording "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/recording"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	autodriver "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	autoengine "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	autoexecutor "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	autosession "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	aihandlers "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/ai"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/performance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/ai"
	livecapture "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/live-capture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/readiness"
	unifiedrecording "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording"
	sessionprofile "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile"
	sessionprofilepersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/testgenie"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/vision"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	wsHub "github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
	workflowvalidator "github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
)

// Handler contains all HTTP handlers

// RecordModeService defines the interface for live recording session management.
// This interface allows for testing with mock implementations.
type RecordModeService interface {
	// Session lifecycle
	CreateSession(ctx context.Context, cfg *livecapture.SessionConfig) (*livecapture.SessionResult, error)
	CloseSession(ctx context.Context, sessionID string) error
	GetStorageState(ctx context.Context, sessionID string) (json.RawMessage, error)
	GetRecordingStatus(ctx context.Context, sessionID string) (*autodriver.RecordingStatusResponse, error)
	GetRecordedActions(ctx context.Context, sessionID string) (*basrecording.GetActionsResponse, error)
	CaptureScreenshot(ctx context.Context, sessionID string, req *autodriver.CaptureScreenshotRequest) (*autodriver.CaptureScreenshotResponse, error)
	UpdateStreamSettings(ctx context.Context, sessionID string, req *autodriver.UpdateStreamSettingsRequest) (*autodriver.UpdateStreamSettingsResponse, error)
	GetFrame(ctx context.Context, sessionID, query string) (*autodriver.GetFrameResponse, error)
	ValidateSelector(ctx context.Context, sessionID string, req *autodriver.ValidateSelectorRequest) (*basrecording.SelectorValidation, error)
	GetRecordingDebug(ctx context.Context, sessionID string) (*http.Response, error)

	// Recording lifecycle carries the owned session lease and constructs callbacks.
	StartRecording(ctx context.Context, sessionID string, cfg *livecapture.RecordingConfig) (*autodriver.StartRecordingResponse, error)
	StopRecording(ctx context.Context, sessionID string) (*autodriver.StopRecordingResponse, error)
	ForwardInput(ctx context.Context, sessionID string, input []byte) (*autodriver.ForwardInputResponse, error)

	// Workflow generation (has business logic for action conversion)
	GenerateWorkflow(ctx context.Context, req *basrecording.GenerateWorkflowRequest) (*livecapture.GenerateWorkflowResult, error)

	// Multi-page support (has business logic for page tracking)
	GetSession(sessionID string) (*autosession.Session, bool)
	GetPages(sessionID string) (*livecapture.PageListResult, error)
	GetOpenPages(sessionID string) ([]*domain.Page, uuid.UUID, error)
	ActivatePage(ctx context.Context, sessionID string, pageID uuid.UUID) error
	CreatePage(ctx context.Context, sessionID string, url string) (*domain.Page, error)
	ClosePage(ctx context.Context, sessionID string, pageID uuid.UUID) (*livecapture.PageCloseResult, error)
	RestoreTabs(ctx context.Context, sessionID string, tabs []sessionprofilepersistence.TabState) (*livecapture.TabRestorationResult, error)

	// Timeline support (has business logic for timeline management)
	AddTimelineEntry(ctx context.Context, sessionID string, entry *bastimeline.TimelineEntry, pageID uuid.UUID) error
	AddTimelinePageEvent(ctx context.Context, sessionID string, event *domain.PageEvent) error
	GetTimeline(ctx context.Context, sessionID string, pageID *uuid.UUID, limit, offset int) (*domain.TimelineResponse, error)

	// Service worker management (requires session lookup)
	GetServiceWorkers(ctx context.Context, sessionID string) (*autodriver.GetServiceWorkersResponse, error)
	UnregisterAllServiceWorkers(ctx context.Context, sessionID string) (*autodriver.UnregisterServiceWorkersResponse, error)
	UnregisterServiceWorker(ctx context.Context, sessionID, scopeURL string) (*autodriver.UnregisterServiceWorkerResponse, error)
}

// Handler contains all HTTP handlers
type Handler struct {
	// Service interfaces - clearly separated responsibilities
	catalogService   workflow.CatalogService   // Workflow/project CRUD, versioning, sync
	executionService workflow.ExecutionService // Execution lifecycle, timeline

	workflowValidator     *workflowvalidator.Validator
	repo                  database.Repository
	wsHub                 wsHub.HubInterface
	storage               storage.StorageInterface
	recordModeService     RecordModeService // Live recording session management (interface for testability)
	sessionBroker         *autosession.Manager
	recordingsRoot        storage.RootProvider
	sessionProfileService *sessionprofile.Service
	log                   *logrus.Logger
	upgrader              websocket.Upgrader
	wsAllowedOrigins      []string

	// Performance monitoring
	perfRegistry       *performance.CollectorRegistry
	seedCleanupManager *testgenie.SeedCleanupManager

	// AI subhandlers
	screenshotHandler       *aihandlers.ScreenshotHandler
	domHandler              *aihandlers.DOMHandler
	elementAnalysisHandler  *aihandlers.ElementAnalysisHandler
	aiAnalysisHandler       *aihandlers.AIAnalysisHandler
	visionNavigationHandler *aihandlers.VisionNavigationHandler

	// AI browser helpers share the canonical API session broker through one runner.
	aiHelperRunner aihandlers.AutomationRunner
}

// HandlerDeps holds all dependencies for the Handler.
// This struct separates dependency wiring from handler construction.
type HandlerDeps struct {
	WebViews *autoengine.AndroidWebViewEngine
	// Service interfaces - now using proper interface types
	CatalogService   workflow.CatalogService   // Workflow/project CRUD, versioning, sync
	ExecutionService workflow.ExecutionService // Execution lifecycle, timeline

	WorkflowValidator     *workflowvalidator.Validator
	Storage               storage.StorageInterface
	RecordModeService     RecordModeService // Live recording session management (interface for testability)
	SessionBroker         *autosession.Manager
	RecordingsRoot        storage.RootProvider
	SessionProfileService *sessionprofile.Service
	NavigatorRegistry     *vision.NavigatorRegistry         // Optional: enables vision navigator selection
	PlaywrightNavigator   *vision.PlaywrightVisionNavigator // Optional: direct reference to playwright navigator
}

// DepsOptions holds optional dependencies for handler initialization.
type DepsOptions struct {
	Storage                 storage.StorageInterface
	DriverClient            *autodriver.Client                    // One supervised transport. Nil disables browser sessions.
	NavigatorRegistry       *vision.NavigatorRegistry             // Vision navigator selection
	UnifiedRecordingService *unifiedrecording.Service             // Timeline persistence for recorded actions
	RecordingsRoot          storage.RootProvider                  // Request-aware execution artifact storage
	ProjectRoot             func(context.Context) (string, error) // Request-aware project filesystem storage
}

// InitDefaultDepsWithOptions initializes dependencies with all optional components.
// This enables proper integration of entitlement services for AI credits tracking.
func InitDefaultDepsWithOptions(repo database.Repository, wsHub *wsHub.Hub, log *logrus.Logger, opts DepsOptions) HandlerDeps {
	artifactRoot := opts.RecordingsRoot
	storageClient := opts.Storage

	// Create session profile service with file repository
	sessionProfileSvc := sessionprofile.NewServiceWithPath(paths.ResolveSessionProfilesRoot(log), log)
	var sessionBroker *autosession.Manager
	if opts.DriverClient != nil {
		sessionBroker = autosession.NewManagerWithClient(opts.DriverClient,
			autosession.WithLogger(log),
			autosession.WithExecutionArtifactsRoot(artifactRoot.Root),
			autosession.WithRecordingClosed(wsHub.RetireRecordingSession),
		)
	}

	// Wire automation stack
	autoExecutor := autoexecutor.NewSimpleExecutor(nil)
	var autoEngineFactory autoengine.Factory
	var engErr error
	if sessionBroker == nil {
		engErr = errors.New("session broker unavailable")
	} else {
		autoEngineFactory, engErr = autoengine.DefaultFactoryWithSessionManager(log, sessionBroker)
	}
	if engErr != nil {
		log.WithError(engErr).Warn("Failed to initialize automation engine; automation executor will be disabled")
	}
	autoRecorder := executionwriter.NewFileWriter(repo, storageClient, log, artifactRoot)

	// Create base AI client for workflow service
	// User-facing generation runs through the AI Gateway, which owns routing and metering.
	var aiClient ai.AIClient = aihandlers.NewGatewayRolePromptClient()

	// Create workflow service with dependencies
	workflowSvc := workflow.NewWorkflowServiceWithDeps(repo, wsHub, log, workflow.WorkflowServiceOptions{
		MaxConcurrentExecutions: config.Load().Execution.MaxConcurrentExecutions,
		Executor:                autoExecutor,
		EngineFactory:           autoEngineFactory,
		ArtifactRecorder:        autoRecorder,
		RecordingsRoot:          artifactRoot,
		ProjectRoot:             opts.ProjectRoot,
		AIClient:                aiClient,
		SessionProfileService:   sessionProfileSvc,
	})
	// Declared-readiness settling for the opening navigation. Optional by
	// design: if Experience Manager is unavailable every run falls back to
	// generic navigation with a stated reason.
	if workflowSvc != nil {
		workflowSvc.SetReadinessResolver(readiness.NewProfileResolver())
	}

	// Create record mode service for live recording session management
	// Inject unified recording service from options for timeline persistence
	// Without this, recorded actions won't be persisted
	recordModeSvc := livecapture.NewServiceWithManager(sessionBroker, log, opts.UnifiedRecordingService)
	if opts.UnifiedRecordingService != nil {
		log.Info("✅ Record mode service initialized with unified recording (timeline persistence enabled)")
	} else {
		log.Warn("⚠️ Record mode service initialized WITHOUT unified recording - actions won't be persisted to timeline")
	}

	var webViews *autoengine.AndroidWebViewEngine
	if autoEngineFactory != nil {
		web, _ := autoEngineFactory.Resolve(context.Background(), "android-webview")
		webViews, _ = web.(*autoengine.AndroidWebViewEngine)
	}
	return HandlerDeps{
		WebViews: webViews,
		// WorkflowService implements both CatalogService and ExecutionService interfaces
		CatalogService:        workflowSvc,
		ExecutionService:      workflowSvc,
		WorkflowValidator:     &workflowvalidator.Validator{},
		Storage:               storageClient,
		RecordModeService:     recordModeSvc,
		SessionBroker:         sessionBroker,
		RecordingsRoot:        artifactRoot,
		SessionProfileService: sessionProfileSvc,
		NavigatorRegistry:     opts.NavigatorRegistry,
	}
}

// NewHandlerWithDeps creates a handler with explicitly provided dependencies.
// This enables testing with mock dependencies and custom configurations.
func NewHandlerWithDeps(repo database.Repository, wsHub wsHub.HubInterface, log *logrus.Logger, allowedOrigins []string, deps HandlerDeps) *Handler {
	allowedCopy := append([]string(nil), allowedOrigins...)

	// Initialize performance registry from config
	cfg := config.Load()
	perfRegistry := performance.NewCollectorRegistry(
		cfg.Performance.LogSummaryInterval, // targetFps - used as broadcast interval
		cfg.Performance.BufferSize,
	)

	seedCleanupManager := testgenie.NewSeedCleanupManager(
		deps.ExecutionService,
		nil,
		log,
		cfg.Execution.CompletionPollInterval,
		cfg.Execution.SeedCleanupTimeout,
	)

	handler := &Handler{
		catalogService:        deps.CatalogService,
		executionService:      deps.ExecutionService,
		workflowValidator:     deps.WorkflowValidator,
		repo:                  repo,
		wsHub:                 wsHub,
		storage:               deps.Storage,
		recordModeService:     deps.RecordModeService,
		sessionBroker:         deps.SessionBroker,
		recordingsRoot:        deps.RecordingsRoot,
		sessionProfileService: deps.SessionProfileService,
		log:                   log,
		wsAllowedOrigins:      allowedCopy,
		upgrader:              websocket.Upgrader{},
		perfRegistry:          perfRegistry,
		seedCleanupManager:    seedCleanupManager,
	}
	handler.upgrader.CheckOrigin = handler.isOriginAllowed

	// These endpoints are ephemeral helpers, but their sessions still belong to
	// the same broker that owns workflow and recording sessions. Sharing one
	// runner avoids three private session managers while keeping each invocation
	// isolated by its own execution/workflow IDs and request context.
	aiHelpers, aiHelperRunner := newAIHelperHandlers(log, deps.SessionBroker)
	handler.aiHelperRunner = aiHelperRunner
	handler.domHandler = aiHelpers.DOM
	handler.screenshotHandler = aiHelpers.Screenshot

	// AI Gateway owns provider routing and metering for these user-facing paths.
	handler.elementAnalysisHandler = aiHelpers.ElementAnalysis
	handler.aiAnalysisHandler = aiHelpers.AIAnalysis

	// Initialize vision navigation callback handler. The user-facing
	// vision-navigation surface is served via Connect-RPC by
	// VisionNavigationService (see handlers/vision_navigation/); the
	// callback below is the playwright-driver webhook receiver and stays REST.
	visionNavOpts := []aihandlers.VisionNavigationHandlerOption{}
	if deps.PlaywrightNavigator != nil {
		visionNavOpts = append(visionNavOpts, aihandlers.WithPlaywrightNavigator(deps.PlaywrightNavigator))
	}
	handler.visionNavigationHandler = aihandlers.NewVisionNavigationHandler(log, visionNavOpts...)

	return handler
}

func (h *Handler) isOriginAllowed(r *http.Request) bool {
	if h == nil {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Non-browser clients may omit Origin; allow but log for audit trail
		if h.log != nil {
			h.log.Debug("Allowing websocket upgrade without Origin header")
		}
		return true
	}
	for _, allowed := range h.wsAllowedOrigins {
		if strings.EqualFold(allowed, origin) {
			return true
		}
	}
	if h.log != nil {
		h.log.WithField("origin", origin).Warn("Rejected websocket upgrade due to unauthorized origin")
	}
	return false
}

// GetPerfRegistry returns the performance collector registry for use by debug endpoints.
func (h *Handler) GetPerfRegistry() *performance.CollectorRegistry {
	return h.perfRegistry
}

// AI helper endpoints (preview-screenshot, link-preview, analyze-elements,
// element-at-coordinate, ai-analyze-elements, dom-tree) are served via
// Connect-RPC by AIService; see handlers/ai_service/. The user-facing
// vision-navigation surface (list/start/status/abort/resume) is served via
// Connect-RPC by VisionNavigationService; see handlers/vision_navigation/.

// AINavigateCallback delegates to the vision navigation callback handler.
// The corresponding chi route (/api/v1/browser/internal/ai-navigate/callback) is a
// RESTException (RESTReason=webhook_receiver): it is the playwright driver's
// fire-and-forget step/completion event sink, not part of the RPC surface.
func (h *Handler) AINavigateCallback(w http.ResponseWriter, r *http.Request) {
	h.visionNavigationHandler.HandleAINavigateCallback(w, r)
}

// SeedCleanupManager exposes the deferred seed-cleanup tracker so external
// Connect-RPC handlers can share the same in-process state.
func (h *Handler) SeedCleanupManager() *testgenie.SeedCleanupManager {
	if h == nil {
		return nil
	}
	return h.seedCleanupManager
}

// WorkflowValidator exposes the in-process workflow validator so external
// Connect-RPC handlers can reuse it.
func (h *Handler) WorkflowValidator() *workflowvalidator.Validator {
	if h == nil {
		return nil
	}
	return h.workflowValidator
}

// ExecutionService exposes the workflow ExecutionService seam for external
// Connect-RPC handlers (e.g. handlers/executions).
func (h *Handler) ExecutionService() workflow.ExecutionService {
	if h == nil {
		return nil
	}
	return h.executionService
}

// ScreenshotHandler exposes the in-process AI screenshot sub-handler so the
// AIService Connect handler can call its transport-agnostic methods.
func (h *Handler) ScreenshotHandler() *aihandlers.ScreenshotHandler {
	if h == nil {
		return nil
	}
	return h.screenshotHandler
}

// DOMHandler exposes the in-process AI DOM sub-handler.
func (h *Handler) DOMHandler() *aihandlers.DOMHandler {
	if h == nil {
		return nil
	}
	return h.domHandler
}

// ElementAnalysisHandler exposes the in-process element-analysis sub-handler.
func (h *Handler) ElementAnalysisHandler() *aihandlers.ElementAnalysisHandler {
	if h == nil {
		return nil
	}
	return h.elementAnalysisHandler
}

// AIAnalysisHandler exposes the in-process AI text-analysis sub-handler.
func (h *Handler) AIAnalysisHandler() *aihandlers.AIAnalysisHandler {
	if h == nil {
		return nil
	}
	return h.aiAnalysisHandler
}
