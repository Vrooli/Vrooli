package livecapture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/browser-automation-studio/automation/contracts"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/automation/session"
	"github.com/vrooli/browser-automation-studio/automation/telemetry"
	"github.com/vrooli/browser-automation-studio/config"
	"github.com/vrooli/browser-automation-studio/domain"
	unifiedrecording "github.com/vrooli/browser-automation-studio/services/recording"
	"github.com/vrooli/browser-automation-studio/services/recording/persistence"
	sessionprofilepersistence "github.com/vrooli/browser-automation-studio/services/session-profile/persistence"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/encoding/protojson"
)

// Service provides high-level operations for live capture mode.
// It orchestrates the session manager and workflow generator.
//
// DOC: docs/architecture/recording.md#service-layer
type Service struct {
	sessions  *session.Manager
	generator *WorkflowGenerator
	log       *logrus.Logger

	// Unified recording service for action and page event persistence.
	// All recorded actions (manual and AI) flow through this service.
	// DOC: docs/architecture/recording.md#unified-recording
	unifiedRecordingSvc *unifiedrecording.Service
}

// NewServiceWithManager creates the capture service around its canonical session manager.
func NewServiceWithManager(mgr *session.Manager, log *logrus.Logger, unifiedRecordingSvc *unifiedrecording.Service) *Service {
	return &Service{
		sessions:            mgr,
		generator:           NewWorkflowGenerator(),
		log:                 log,
		unifiedRecordingSvc: unifiedRecordingSvc,
	}
}

// UnifiedRecordingService returns the unified recording service.
// DOC: docs/architecture/recording.md#unified-recording
func (s *Service) UnifiedRecordingService() *unifiedrecording.Service {
	return s.unifiedRecordingSvc
}

// SessionConfig configures a new capture session.
type SessionConfig struct {
	ProfileID      string
	ViewportWidth  int
	ViewportHeight int
	InitialURL     string
	StreamQuality  int
	StreamFPS      int
	StreamScale    string
	StorageState   json.RawMessage
	APIHost        string
	APIPort        string
	BrowserProfile *sessionprofilepersistence.BrowserProfile // Anti-detection and behavior settings
}

// SessionResult is the result of creating a session.
type SessionResult struct {
	// Close releases this exact admission, even if its public ID is later reused.
	Close          func(context.Context) error
	SessionID      string
	ExecutionID    string
	LeaseID        string
	CreatedAt      time.Time
	ActualViewport *ViewportDimensions // Actual viewport from Playwright (may differ due to profile)
	// InitialNavigation contains info about the initial URL navigation, if one occurred.
	// Used for capturing history entries in the handler.
	InitialNavigation *HistoryEntryInfo
}

// ViewportDimensions preserves the service result name while using the driver's
// canonical source-attributed viewport contract.
type ViewportDimensions = driver.ActualViewport

// CreateSession creates a new browser session for live capture.
func (s *Service) CreateSession(ctx context.Context, cfg *SessionConfig) (result *SessionResult, err error) {
	if s.sessions == nil {
		return nil, fmt.Errorf("session manager not initialized")
	}
	if s.unifiedRecordingSvc == nil {
		return nil, unifiedrecording.ErrRepositoryUnavailable
	}

	// Get defaults from config - this is the single source of truth for defaults
	appCfg := config.Load()

	// Set defaults for frame streaming, using config values
	quality := cfg.StreamQuality
	if quality <= 0 || quality > 100 {
		quality = appCfg.Recording.DefaultStreamQuality
		if quality <= 0 || quality > 100 {
			quality = 55 // Ultimate fallback
		}
	}
	fps := cfg.StreamFPS
	if fps <= 0 || fps > 60 {
		fps = appCfg.Recording.DefaultStreamFPS
		if fps <= 0 || fps > 60 {
			fps = 30 // Ultimate fallback
		}
	}
	scale := cfg.StreamScale
	if scale != "device" {
		scale = "css"
	}

	// Build session spec for recording mode
	spec := session.Spec{
		ExecutionID:    uuid.New(),
		WorkflowID:     uuid.New(),
		Mode:           session.ModeRecording,
		ViewportWidth:  cfg.ViewportWidth,
		ViewportHeight: cfg.ViewportHeight,
		ReuseMode:      "fresh",
		StorageState:   cfg.StorageState,
		FrameStreaming: &session.FrameStreamingConfig{
			Quality: quality,
			FPS:     fps,
			Scale:   scale,
		},
		Labels: map[string]string{
			"purpose": "record-mode",
		},
		BrowserProfile: cfg.BrowserProfile,
	}

	// Inject recording callbacks that route to the unified recording service.
	// This ensures all browser actions (manual, AI, or playback) are captured
	// through a single recording pipeline.
	// DOC: docs/architecture/recording.md#unified-recording
	spec.Recording = s.buildRecordingCallbacks()

	sess, err := s.sessions.Create(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	// Every failure after browser admission releases that exact Session. A failed
	// cleanup remains joined to the original error and retains retry ownership.
	defer func() {
		if err == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, sess.Close(cleanupCtx))
	}()

	// Register session with unified recording service for timeline persistence.
	// This ensures the recording_sessions table entry exists before any actions
	// are recorded, satisfying the foreign key constraint on timeline_entries.
	regCfg := unifiedrecording.SessionConfig{
		ProfileID:      cfg.ProfileID,
		ViewportWidth:  cfg.ViewportWidth,
		ViewportHeight: cfg.ViewportHeight,
	}
	if err := s.unifiedRecordingSvc.RegisterSession(ctx, sess.ID(), regCfg); err != nil {
		return nil, fmt.Errorf("register recording journal: %w", err)
	}

	// Initialize page tracking for multi-tab support
	sess.InitializePageTracking(cfg.InitialURL)

	var initialNavigation *HistoryEntryInfo
	if cfg.InitialURL != "" {
		initialNavigation, err = s.navigateInitialPage(ctx, sess, cfg.InitialURL)
		if err != nil {
			return nil, fmt.Errorf("navigate initial page: %w", err)
		}
	}

	// Get actual viewport from Playwright (may differ from requested due to profile)
	var actualViewport *ViewportDimensions
	if av := sess.ActualViewport(); av != nil {
		actualViewport = &ViewportDimensions{
			Width:  av.Width,
			Height: av.Height,
			Source: av.Source,
			Reason: av.Reason,
		}
	}

	executionID, leaseID := sess.OwnerIdentity()
	return &SessionResult{
		Close:             sess.Close,
		SessionID:         sess.ID(),
		ExecutionID:       executionID,
		LeaseID:           leaseID,
		CreatedAt:         time.Now().UTC(),
		ActualViewport:    actualViewport,
		InitialNavigation: initialNavigation,
	}, nil
}

// navigateInitialPage gives fresh admission and saved-tab restoration one receipt policy.
func (s *Service) navigateInitialPage(ctx context.Context, owner *session.Session, url string) (*HistoryEntryInfo, error) {
	pages := owner.Pages()
	if pages == nil {
		return nil, fmt.Errorf("initial page tracking unavailable: %s", owner.ID())
	}
	initialID := pages.GetInitialPageID()
	resp, err := owner.Navigate(ctx, url)
	if err != nil {
		return nil, err
	}
	current, ok := s.sessions.Get(owner.ID())
	if !ok || current != owner || owner.Pages() != pages {
		return nil, fmt.Errorf("session ownership changed during initial navigation: %s", owner.ID())
	}
	pageID := pages.GetPageIDByDriverID(resp.DriverPageID)
	if pageID == nil || *pageID != initialID {
		return nil, fmt.Errorf("initial navigation returned a different page: %s", resp.DriverPageID)
	}
	if err := pages.UpdatePageInfoAt(initialID, resp.URL, resp.Title, resp.FaviconURL, time.Now(), func(event *domain.PageEvent) error {
		return s.AddTimelinePageEvent(ctx, owner.ID(), event)
	}); err != nil {
		return nil, fmt.Errorf("persist initial page metadata: %w", err)
	}
	return &HistoryEntryInfo{URL: resp.URL, Title: resp.Title}, nil
}

// CloseSession closes a capture session.
func (s *Service) CloseSession(ctx context.Context, sessionID string) error {
	_, hadLiveOwner := s.sessions.Get(sessionID)
	closeErr := s.sessions.Close(ctx, sessionID)
	if closeErr != nil && hadLiveOwner && !isGoneBrokerSessionError(closeErr) {
		return closeErr
	}
	if s.unifiedRecordingSvc != nil {
		if journalErr := s.unifiedRecordingSvc.CloseSession(ctx, sessionID); journalErr != nil {
			return errors.Join(closeErr, journalErr)
		}
	}
	return closeErr
}

func isGoneBrokerSessionError(err error) bool {
	if err == nil {
		return false
	}
	var driverErr *driver.Error
	if errors.As(err, &driverErr) && (driverErr.Status == http.StatusNotFound || strings.Contains(strings.ToUpper(driverErr.Message), "SESSION_NOT_FOUND")) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "session closed") || strings.Contains(message, "session not found")
}

// GetStorageState retrieves storage state before closing (for session profiles).
func (s *Service) GetStorageState(ctx context.Context, sessionID string) (json.RawMessage, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	return sess.GetStorageState(ctx)
}

func (s *Service) ownedSession(sessionID string) (*session.Session, error) {
	if s.sessions == nil {
		return nil, fmt.Errorf("session broker unavailable")
	}
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, &driver.Error{Status: http.StatusNotFound, Message: "Session is not owned by this API"}
	}
	return sess, nil
}

func (s *Service) GetRecordingStatus(ctx context.Context, id string) (*driver.RecordingStatusResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.GetRecordingStatus(ctx)
}

func (s *Service) GetRecordedActions(ctx context.Context, id string) (*driver.GetActionsResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.GetRecordedActionsResponse(ctx)
}

func (s *Service) CaptureScreenshot(ctx context.Context, id string, req *driver.CaptureScreenshotRequest) (*driver.CaptureScreenshotResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.CaptureScreenshotWithOptions(ctx, req)
}

func (s *Service) UpdateStreamSettings(ctx context.Context, id string, req *driver.UpdateStreamSettingsRequest) (*driver.UpdateStreamSettingsResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.UpdateStreamSettingsWithOptions(ctx, req)
}

func (s *Service) GetFrame(ctx context.Context, id, query string) (*driver.GetFrameResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.GetFrame(ctx, query)
}

func (s *Service) ValidateSelector(ctx context.Context, id string, req *driver.ValidateSelectorRequest) (*driver.ValidateSelectorResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.ValidateSelector(ctx, req.Selector)
}

func (s *Service) ReplayPreview(ctx context.Context, id string, req *driver.ReplayPreviewRequest) (*driver.ReplayPreviewResponse, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.ReplayPreview(ctx, req)
}

func (s *Service) GetRecordingDebug(ctx context.Context, id string) (*http.Response, error) {
	owned, err := s.ownedSession(id)
	if err != nil {
		return nil, err
	}
	return owned.RouteRequest(ctx, http.MethodGet, "/record/debug", nil, nil)
}

// GetServiceWorkers retrieves service workers for a session.
func (s *Service) GetServiceWorkers(ctx context.Context, sessionID string) (*driver.GetServiceWorkersResponse, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	return sess.GetServiceWorkers(ctx)
}

// UnregisterAllServiceWorkers unregisters all service workers for a session.
func (s *Service) UnregisterAllServiceWorkers(ctx context.Context, sessionID string) (*driver.UnregisterServiceWorkersResponse, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	return sess.UnregisterAllServiceWorkers(ctx)
}

// UnregisterServiceWorker unregisters a specific service worker by scope URL.
func (s *Service) UnregisterServiceWorker(ctx context.Context, sessionID, scopeURL string) (*driver.UnregisterServiceWorkerResponse, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	return sess.UnregisterServiceWorker(ctx, scopeURL)
}

// RecordingConfig configures recording start.
type RecordingConfig struct {
	APIHost string
	APIPort string
	// FrameQuality is the JPEG quality for frame streaming (1-100).
	// Default: uses BAS_RECORDING_DEFAULT_STREAM_QUALITY from config (default 55).
	FrameQuality int
	// FrameFPS is the target frames per second for frame streaming.
	// Default: uses BAS_RECORDING_DEFAULT_STREAM_FPS from config (default 30).
	// Note: For CDP screencast (Chromium), Chrome controls actual FPS.
	// For polling strategy (Firefox/WebKit), this controls capture interval.
	FrameFPS int
}

// StartRecording starts recording user actions.
func (s *Service) StartRecording(ctx context.Context, sessionID string, cfg *RecordingConfig) (*driver.StartRecordingResponse, error) {
	owned, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, &driver.Error{Status: http.StatusNotFound, Message: "Recording session is not owned by this API"}
	}

	apiHost := cfg.APIHost
	if apiHost == "" {
		apiHost = "127.0.0.1"
	}
	apiPort := cfg.APIPort
	if apiPort == "" {
		apiPort = "8080"
	}

	// Get defaults from config - single source of truth
	appCfg := config.Load()

	// Apply defaults for optional config values, using config system
	frameQuality := cfg.FrameQuality
	if frameQuality <= 0 {
		frameQuality = appCfg.Recording.DefaultStreamQuality
		if frameQuality <= 0 {
			frameQuality = 55 // Ultimate fallback
		}
	}
	frameFPS := cfg.FrameFPS
	if frameFPS <= 0 {
		frameFPS = appCfg.Recording.DefaultStreamFPS
		if frameFPS <= 0 {
			frameFPS = 30 // Ultimate fallback
		}
	}

	req := &driver.StartRecordingRequest{
		CallbackURL:     fmt.Sprintf("http://%s:%s/api/v1/recordings/live/%s/action", apiHost, apiPort, sessionID),
		FrameStreamURL:  fmt.Sprintf("ws://%s:%s/ws/frames", apiHost, apiPort),
		PageCallbackURL: fmt.Sprintf("http://%s:%s/api/v1/recordings/live/%s/page-event", apiHost, apiPort, sessionID),
		RoutedTestMode:  coredb.IsTestMode(ctx),
		FrameQuality:    frameQuality,
		FrameFPS:        frameFPS,
	}

	return owned.StartRecording(ctx, req)
}

// StopRecording uses the same owned session as recording start.
func (s *Service) StopRecording(ctx context.Context, sessionID string) (*driver.StopRecordingResponse, error) {
	owned, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, &driver.Error{Status: http.StatusNotFound, Message: "Recording session is not owned by this API"}
	}
	return owned.StopRecording(ctx)
}

// ForwardInput shares session ownership across HTTP and WebSocket transports.
func (s *Service) ForwardInput(ctx context.Context, sessionID string, input []byte) (*driver.ForwardInputResponse, error) {
	owned, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, &driver.Error{Status: http.StatusNotFound, Message: "Recording session is not owned by this API"}
	}
	return owned.ForwardInput(ctx, input)
}

// GenerateWorkflowConfig configures workflow generation.
type GenerateWorkflowConfig struct {
	Name        string
	Actions     []driver.RecordedAction
	ActionRange *ActionRange
}

// ActionRange specifies a subset of actions to use.
type ActionRange struct {
	Start int
	End   int
}

// GenerateWorkflowResult is the result of workflow generation.
type GenerateWorkflowResult struct {
	FlowDefinition *basworkflows.WorkflowDefinitionV2
	NodeCount      int
	ActionCount    int
}

// GenerateWorkflow converts recorded actions to a workflow definition.
func (s *Service) GenerateWorkflow(ctx context.Context, sessionID string, cfg *GenerateWorkflowConfig) (*GenerateWorkflowResult, error) {
	var actions []driver.RecordedAction
	var entries []*bastimeline.TimelineEntry

	// Use provided actions or fetch from session
	if len(cfg.Actions) > 0 {
		actions = cfg.Actions
	} else {
		owned, ok := s.sessions.Get(sessionID)
		if !ok {
			return nil, &driver.Error{Status: http.StatusNotFound, Message: "Recording session is not owned by this API"}
		}
		resp, err := owned.GetRecordedActionsResponse(ctx)
		if err != nil {
			return nil, fmt.Errorf("get actions: %w", err)
		}
		if len(resp.TimelineEntries) > 0 {
			entries = resp.TimelineEntries
		} else {
			actions = resp.Actions
		}
	}

	// Apply action range if specified
	if cfg.ActionRange != nil {
		if len(entries) > 0 {
			entries = ApplyTimelineEntryRange(entries, cfg.ActionRange.Start, cfg.ActionRange.End)
		} else {
			actions = ApplyActionRange(actions, cfg.ActionRange.Start, cfg.ActionRange.End)
		}
	}

	if len(actions) == 0 && len(entries) == 0 {
		return nil, fmt.Errorf("no actions to convert")
	}

	// Resolve logical targets from the session's existing tracker. Generator
	// callers without an owned session remain single-page and fail closed for
	// ambiguous multi-page action input.
	var pages []*domain.Page
	if s.sessions != nil {
		if sess, ok := s.sessions.Get(sessionID); ok && sess.Pages() != nil {
			pages, _ = sess.Pages().Snapshot(false)
		}
	}

	// Generate workflow
	var flowDef *basworkflows.WorkflowDefinitionV2
	var err error
	if len(entries) > 0 {
		flowDef, err = s.generator.GenerateWorkflowFromTimelineEntries(entries, pages)
	} else {
		flowDef, err = s.generator.GenerateWorkflowWithPages(actions, pages)
	}
	if err != nil {
		return nil, fmt.Errorf("generate workflow: %w", err)
	}

	return &GenerateWorkflowResult{
		FlowDefinition: flowDef,
		NodeCount:      len(flowDef.Nodes),
		ActionCount:    max(len(actions), len(entries)),
	}, nil
}

// GetSession returns the session by ID.
func (s *Service) GetSession(sessionID string) (*session.Session, bool) {
	return s.sessions.Get(sessionID)
}

// GetPages returns all pages for a session.
func (s *Service) GetPages(sessionID string) (*PageListResult, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	pages := sess.Pages()
	if pages == nil {
		return nil, fmt.Errorf("page tracking not initialized for session: %s", sessionID)
	}

	list, active := pages.Snapshot(false)
	result := &PageListResult{Pages: list}
	if active != uuid.Nil {
		result.ActivePageID = active.String()
	}
	return result, nil
}

// PageListResult contains the list of pages and active page ID.
type PageListResult struct {
	Pages        []*domain.Page
	ActivePageID string
}

// GetOpenPages returns only the open (non-closed) pages for a session.
// This is used for capturing tab state before session close.
func (s *Service) GetOpenPages(sessionID string) ([]*domain.Page, uuid.UUID, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, uuid.Nil, fmt.Errorf("session not found: %s", sessionID)
	}

	pages := sess.Pages()
	if pages == nil {
		return nil, uuid.Nil, fmt.Errorf("page tracking not initialized for session: %s", sessionID)
	}

	list, active := pages.Snapshot(true)
	return list, active, nil
}

// PageCloseResult carries the browser closure observation and resulting selection.
type PageCloseResult struct {
	Event        *domain.PageEvent
	ActivePageID string
}

// ClosePage closes the admitted browser tab before committing the API observation.
func (s *Service) ClosePage(ctx context.Context, sessionID string, pageID uuid.UUID) (*PageCloseResult, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	pages := sess.Pages()
	if pages == nil {
		return nil, fmt.Errorf("page tracking not initialized for session: %s", sessionID)
	}
	page, ok := pages.GetPage(pageID)
	if !ok {
		return nil, fmt.Errorf("page %s not found", pageID)
	}
	var selected *uuid.UUID
	if page.Status != domain.PageStatusClosed {
		receipt, err := sess.ClosePage(ctx, page.DriverPageID)
		if err != nil {
			return nil, err
		}
		current, ok := s.sessions.Get(sessionID)
		if !ok || current != sess || sess.Pages() != pages {
			return nil, errors.New("session ownership changed while closing page")
		}
		if receipt.ActivePageID != "" {
			selected = pages.GetPageIDByDriverID(receipt.ActivePageID)
			if selected == nil {
				return nil, errors.New("browser close receipt selected an unknown page")
			}
		} else {
			open, _ := pages.Snapshot(true)
			for _, remaining := range open {
				if remaining.ID != pageID {
					return nil, errors.New("browser close receipt omitted the remaining selection")
				}
			}
		}
	}
	event, err := pages.ClosePageAtPersist(pageID, time.Now(), func(event *domain.PageEvent) error {
		return s.AddTimelinePageEvent(ctx, sessionID, event)
	})
	if err != nil {
		return nil, err
	}
	if selected != nil {
		if err := pages.SetActivePageAt(*selected, time.Now(), func(event *domain.PageEvent) error {
			return s.AddTimelinePageEvent(ctx, sessionID, event)
		}); err != nil {
			return nil, err
		}
	}
	result := &PageCloseResult{Event: event}
	if active := pages.GetActivePageID(); active != uuid.Nil {
		result.ActivePageID = active.String()
	}
	return result, nil
}

// ActivatePage switches the active page for a session.
func (s *Service) ActivatePage(ctx context.Context, sessionID string, pageID uuid.UUID) error {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return fmt.Errorf("session not found: %s", sessionID)
	}

	return s.activatePage(ctx, sess, pageID)
}

// activatePage retains the transaction's original owner across the driver await.
func (s *Service) activatePage(ctx context.Context, sess *session.Session, pageID uuid.UUID) error {
	sessionID := sess.ID()
	pages := sess.Pages()
	if pages == nil {
		return fmt.Errorf("page tracking not initialized for session: %s", sessionID)
	}

	// Verify page exists and is open
	page, ok := pages.GetPage(pageID)
	if !ok {
		return fmt.Errorf("page not found: %s", pageID)
	}
	if page.Status != domain.PageStatusActive {
		return fmt.Errorf("page is closed: %s", pageID)
	}

	// Get driver page ID for switching
	driverPageID := pages.GetDriverPageID(pageID)
	if driverPageID == "" {
		return fmt.Errorf("page not registered with driver: %s", pageID)
	}

	// Tell driver to switch active page
	if err := sess.SetActivePage(ctx, driverPageID); err != nil {
		return fmt.Errorf("failed to switch page in driver: %w", err)
	}

	current, ok := s.sessions.Get(sessionID)
	if !ok || current != sess {
		return fmt.Errorf("browser page switched but session ownership changed: %s", sessionID)
	}
	return pages.SetActivePageAt(pageID, time.Now(), func(event *domain.PageEvent) error {
		return s.AddTimelinePageEvent(ctx, sessionID, event)
	})
}

// CreatePage creates a new page (tab) in the browser session.
func (s *Service) CreatePage(ctx context.Context, sessionID string, url string) (*domain.Page, error) {
	owner, ok := s.sessions.Get(sessionID)
	if !ok || owner.Pages() == nil {
		return nil, fmt.Errorf("recording session unavailable: %s", sessionID)
	}
	return s.createPage(ctx, owner, url)
}

// createPage shares receipt registration without re-admitting a restored transaction by ID.
func (s *Service) createPage(ctx context.Context, owner *session.Session, url string) (*domain.Page, error) {
	sessionID := owner.ID()
	pages := owner.Pages()
	current, ok := s.sessions.Get(sessionID)
	if !ok || current != owner || pages == nil || owner.Pages() != pages {
		return nil, fmt.Errorf("session ownership changed before page creation: %s", sessionID)
	}
	result, err := owner.CreatePage(ctx, url)
	if err != nil {
		return nil, err
	}
	current, ok = s.sessions.Get(sessionID)
	if !ok || current != owner || owner.Pages() != pages {
		return nil, fmt.Errorf("browser page created but session ownership changed: %s", sessionID)
	}
	faviconURL := ""
	if result.FaviconURL != nil {
		faviconURL = *result.FaviconURL
	}
	page, err := pages.AddPageAt(&domain.Page{DriverPageID: result.DriverPageID, URL: result.URL, Title: result.Title, FaviconURL: faviconURL}, time.Now(), func(event *domain.PageEvent) error {
		return s.AddTimelinePageEvent(ctx, sessionID, event)
	})
	if err != nil {
		return nil, err
	}
	if err := pages.UpdatePageInfoAt(page.ID, result.URL, result.Title, result.FaviconURL, time.Now(), func(event *domain.PageEvent) error {
		return s.AddTimelinePageEvent(ctx, sessionID, event)
	}); err != nil {
		return nil, err
	}
	if err := pages.SetActivePageAt(page.ID, time.Now(), func(event *domain.PageEvent) error {
		return s.AddTimelinePageEvent(ctx, sessionID, event)
	}); err != nil {
		return nil, err
	}
	page, _ = pages.GetPage(page.ID)
	return page, nil
}

// RestoredTab contains info about a tab that was restored.
type RestoredTab struct {
	PageID   string
	URL      string
	Title    string
	IsActive bool
}

// HistoryEntryInfo contains minimal info needed to create a history entry.
// This is returned from service methods so handlers can add entries to session profiles.
type HistoryEntryInfo struct {
	URL   string
	Title string
}

// TabRestorationResult contains the results of tab restoration.
type TabRestorationResult struct {
	// InitialURL is the URL the initial tab was navigated to (first tab in the list).
	// Empty if no navigation was performed (e.g., first tab was about:blank).
	InitialURL string
	// InitialTitle is the page title from the initial navigation.
	InitialTitle string
	// Tabs contains info about additional tabs that were created (not including the initial tab).
	Tabs []RestoredTab
	// HistoryEntries contains all navigations for history capture.
	// This includes the initial navigation and all restored tabs.
	HistoryEntries []HistoryEntryInfo
}

// RestoreTabs creates tabs from saved tab state.
// Returns info about the tabs that were restored, including the initial URL.
func (s *Service) RestoreTabs(ctx context.Context, sessionID string, tabs []sessionprofilepersistence.TabState) (*TabRestorationResult, error) {
	sess, ok := s.sessions.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	if len(tabs) == 0 {
		return nil, nil
	}

	pages := sess.Pages()
	if pages == nil {
		return nil, fmt.Errorf("page tracking not initialized for session: %s", sessionID)
	}
	result := &TabRestorationResult{
		Tabs:           make([]RestoredTab, 0, len(tabs)),
		HistoryEntries: make([]HistoryEntryInfo, 0, len(tabs)),
	}
	var activePageID uuid.UUID
	initialID := pages.GetInitialPageID()
	if tabs[0].IsActive {
		activePageID = initialID
	}

	if url := tabs[0].URL; url != "" && url != "about:blank" {
		initial, err := s.navigateInitialPage(ctx, sess, url)
		if err != nil {
			return result, fmt.Errorf("failed to restore initial tab: %w", err)
		}
		result.InitialURL, result.InitialTitle = initial.URL, initial.Title
		result.HistoryEntries = append(result.HistoryEntries, *initial)
	}

	for _, tab := range tabs[1:] {
		// Keep the existing policy of omitting additional empty tabs.
		if tab.URL == "" || tab.URL == "about:blank" {
			continue
		}
		resp, err := s.createPage(ctx, sess, tab.URL)
		if err != nil {
			return result, fmt.Errorf("failed to restore tab at order %d: %w", tab.Order, err)
		}
		result.Tabs = append(result.Tabs, RestoredTab{
			PageID: resp.DriverPageID, URL: resp.URL, Title: resp.Title, IsActive: tab.IsActive,
		})
		result.HistoryEntries = append(result.HistoryEntries, HistoryEntryInfo{URL: resp.URL, Title: resp.Title})
		if tab.IsActive {
			activePageID = resp.ID
		}
	}

	// Every new page becomes selected. Restore the saved selection only after
	// creation, through the same owner that updates browser and API state.
	if activePageID != uuid.Nil && activePageID != pages.GetActivePageID() {
		if err := s.activatePage(ctx, sess, activePageID); err != nil {
			return result, fmt.Errorf("failed to switch to restored active page: %w", err)
		}
	}

	return result, nil
}

// AddTimelineAction adds a recorded action to the timeline via the unified recording service.
// DOC: docs/architecture/recording.md#runtime-ownership
func (s *Service) AddTimelineAction(ctx context.Context, sessionID string, action *driver.RecordedAction, pageID uuid.UUID) error {
	if s.unifiedRecordingSvc == nil {
		return unifiedrecording.ErrRepositoryUnavailable
	}
	source := unifiedrecording.ActionSourceManual
	if action != nil && action.Payload != nil && action.Payload["source"] == "ai" {
		source = unifiedrecording.ActionSourceAI
	}
	return s.unifiedRecordingSvc.RecordAction(ctx, sessionID, action, pageID, source)
}

// AddTimelineEntry commits a canonical driver entry without reconstructing the RecordedAction DTO.
func (s *Service) AddTimelineEntry(ctx context.Context, sessionID string, entry *bastimeline.TimelineEntry, pageID uuid.UUID) error {
	if s.unifiedRecordingSvc == nil {
		return unifiedrecording.ErrRepositoryUnavailable
	}
	return s.unifiedRecordingSvc.RecordTimelineEntry(ctx, sessionID, entry, pageID)
}

func (s *Service) AddTimelinePageEvent(ctx context.Context, sessionID string, event *domain.PageEvent) error {
	if s.unifiedRecordingSvc == nil {
		return unifiedrecording.ErrRepositoryUnavailable
	}
	return s.unifiedRecordingSvc.RecordPageEvent(ctx, sessionID, event)
}

// GetTimeline returns the unified timeline for a session.
func (s *Service) GetTimeline(ctx context.Context, sessionID string, pageID *uuid.UUID, limit, offset int) (*domain.TimelineResponse, error) {
	if _, ok := s.sessions.Get(sessionID); !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	if s.unifiedRecordingSvc == nil {
		return nil, unifiedrecording.ErrRepositoryUnavailable
	}

	current, err := s.unifiedRecordingSvc.GetSession(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("resolve recording session owner: %w", err)
	}
	if current == nil || current.Status != domain.SessionStatusActive {
		return nil, fmt.Errorf("recording session is not active: %s", sessionID)
	}

	// A restored browser gets a new session ID. Resume only the immediately
	// preceding closed journal for the exact profile persisted on this active
	// recording row. A competing active session makes the owner ambiguous.
	var sessionIDs []string
	if current.ProfileID != "" {
		profileID := current.ProfileID
		sessions, listErr := s.unifiedRecordingSvc.ListSessions(ctx, &profileID, 1000, 0)
		if listErr != nil {
			return nil, fmt.Errorf("resolve profile journal owner: %w", listErr)
		}
		foundCurrent := false
		var previous *domain.RecordingSession
		for _, candidate := range sessions {
			if candidate.ID == sessionID {
				foundCurrent = candidate.Status == domain.SessionStatusActive
				continue
			}
			if candidate.Status == domain.SessionStatusActive {
				return nil, fmt.Errorf("profile journal owner is ambiguous: another session is active for profile %s", profileID)
			}
			if candidate.Status == domain.SessionStatusClosed && candidate.CreatedAt.Before(current.CreatedAt) &&
				(previous == nil || candidate.CreatedAt.After(previous.CreatedAt)) {
				previous = candidate
			}
		}
		if !foundCurrent {
			return nil, fmt.Errorf("current recording session is not linked to profile %s", profileID)
		}
		if previous != nil {
			sessionIDs = append(sessionIDs, previous.ID)
		}
	}
	// Build a journal query for the active session and, if profile-bound, its
	// immediately preceding closed continuation.
	query := persistence.TimelineQuery{
		SessionID: sessionID,
		PageID:    pageID,
		Limit:     limit,
		Offset:    offset,
	}
	if current.ProfileID != "" {
		sessionIDs = append(sessionIDs, sessionID)
		query.SessionIDs = sessionIDs
	}

	resp, err := s.unifiedRecordingSvc.GetTimeline(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("get timeline: %w", err)
	}

	// Actions leave the API as generated proto JSON. Page ID remains recording
	// ownership metadata because the stable TimelineEntry schema has no page ID;
	// page lifecycle events stay separate because that schema models actions.
	entries := make([]domain.TimelineEntry, 0, len(resp.Entries))
	for _, e := range resp.Entries {
		entry := domain.TimelineEntry{Type: string(e.Type), PageID: e.PageID}
		if e.Entry != nil {
			encoded, marshalErr := protojson.Marshal(e.Entry)
			if marshalErr != nil {
				return nil, fmt.Errorf("encode timeline entry %s: %w", e.Entry.GetId(), marshalErr)
			}
			entry.Entry = encoded
		} else if e.Action != nil {
			entry.Entry, err = recordingActionProtoJSON(e.Action)
			if err != nil {
				return nil, fmt.Errorf("encode timeline action %s: %w", e.Action.ID, err)
			}
		}
		if e.PageEvent != nil {
			entry.PageEvent = e.PageEvent
		}
		entries = append(entries, entry)
	}

	return &domain.TimelineResponse{
		Entries:      entries,
		HasMore:      resp.HasMore,
		TotalEntries: resp.TotalCount,
	}, nil
}

func recordingActionProtoJSON(action *domain.RecordingAction) (json.RawMessage, error) {
	if action == nil {
		return nil, errors.New("recording timeline action is required")
	}
	driverAction := &driver.RecordedAction{
		ID: action.ID.String(), SessionID: action.SessionID, PageID: action.PageID.String(),
		SequenceNum: action.SequenceNum, Timestamp: action.Timestamp.Format(time.RFC3339Nano),
		DurationMs: action.DurationMs, ActionType: action.ActionType, Confidence: action.Confidence,
		Payload: action.Payload, URL: action.URL, PageTitle: action.PageTitle,
	}
	if action.Selector != nil {
		driverAction.Selector = &driver.SelectorSet{Primary: action.Selector.Primary}
		for _, candidate := range action.Selector.Candidates {
			driverAction.Selector.Candidates = append(driverAction.Selector.Candidates, driver.SelectorCandidate{
				Type: candidate.Type, Value: candidate.Value, Confidence: candidate.Confidence, Specificity: candidate.Specificity,
			})
		}
	}
	if meta := action.ElementMeta; meta != nil {
		driverAction.ElementMeta = &driver.ElementMeta{
			TagName: meta.TagName, ID: meta.ID, ClassName: meta.ClassName, InnerText: meta.InnerText,
			Attributes: meta.Attributes, IsVisible: meta.IsVisible, IsEnabled: meta.IsEnabled,
			Role: meta.Role, AriaLabel: meta.AriaLabel,
		}
	}
	if box := action.BoundingBox; box != nil {
		driverAction.BoundingBox = &contracts.BoundingBox{X: box.X, Y: box.Y, Width: box.Width, Height: box.Height}
	}
	protoEntry := telemetry.BuildRecordingTimelineEntry(driverAction)
	if protoEntry == nil {
		return nil, fmt.Errorf("action %s produced no timeline entry", action.ID)
	}
	encoded, err := protojson.Marshal(protoEntry)
	return json.RawMessage(encoded), err
}

// buildRecordingCallbacks creates recording callbacks that route to the unified recording service.
// These callbacks are injected into the session spec during session creation.
// DOC: docs/architecture/recording.md#unified-recording
func (s *Service) buildRecordingCallbacks() *session.RecordingCallbacks {
	return &session.RecordingCallbacks{
		OnAction: func(sessionID string, action *session.RecordedActionInfo) {
			// Convert session action info to driver.RecordedAction
			driverAction := &driver.RecordedAction{
				ID:          action.ID,
				SessionID:   sessionID,
				SequenceNum: action.SequenceNum,
				Timestamp:   action.Timestamp,
				ActionType:  action.ActionType,
				URL:         action.URL,
				PageTitle:   action.PageTitle,
				Confidence:  action.Confidence,
				Payload:     action.Payload,
			}
			if action.Selector != "" {
				driverAction.Selector = &driver.SelectorSet{
					Primary: action.Selector,
				}
			}

			// Determine action source
			source := unifiedrecording.ActionSourceManual
			if action.Source == "ai" {
				source = unifiedrecording.ActionSourceAI
			} else if action.Source == "playback" {
				source = unifiedrecording.ActionSourceAuto
			}

			// Record to unified service
			ctx := context.Background()
			if err := s.unifiedRecordingSvc.RecordAction(ctx, sessionID, driverAction, action.PageID, source); err != nil {
				s.log.WithError(err).WithFields(logrus.Fields{
					"session_id":  sessionID,
					"action_type": action.ActionType,
					"source":      source,
				}).Warn("Failed to record action via callback")
			}
		},
		OnPageEvent: func(sessionID string, event *session.PageEventInfo) {
			// Parse timestamp
			ts, err := time.Parse(time.RFC3339Nano, event.Timestamp)
			if err != nil {
				ts = time.Now()
			}

			// Convert to domain.PageEvent
			domainEvent := &domain.PageEvent{
				ID:        domain.StablePageEventID(event.PageID, domain.PageEventType(event.Type), ts),
				Type:      domain.PageEventType(event.Type),
				PageID:    event.PageID,
				URL:       event.URL,
				Title:     event.Title,
				OpenerID:  event.OpenerID,
				Timestamp: ts,
			}

			// Record to unified service
			ctx := context.Background()
			if err := s.unifiedRecordingSvc.RecordPageEvent(ctx, sessionID, domainEvent); err != nil {
				s.log.WithError(err).WithFields(logrus.Fields{
					"session_id": sessionID,
					"event_type": event.Type,
					"page_id":    event.PageID,
				}).Warn("Failed to record page event via callback")
			}
		},
	}
}
