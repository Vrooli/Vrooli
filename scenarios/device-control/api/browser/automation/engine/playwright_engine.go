package engine

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
)

// PlaywrightEngine talks to a local Playwright driver (Node) over HTTP/Unix
// sockets. The driver is responsible for translating CompiledInstructions into
// Playwright actions and returning contract StepOutcome payloads.
type PlaywrightEngine struct {
	sessions     *session.Manager
	webViewOwner WebViewOwner
	log          *logrus.Logger
}

// NewPlaywrightEngineWithSessionManager uses the API's shared session broker.
func NewPlaywrightEngineWithSessionManager(mgr *session.Manager, log *logrus.Logger) (*PlaywrightEngine, error) {
	if mgr == nil {
		return nil, errors.New("session manager is required")
	}
	return &PlaywrightEngine{sessions: mgr, log: log}, nil
}

// Name returns the engine identifier.
func (e *PlaywrightEngine) Name() string { return "playwright" }

// Capabilities advertises video only when the supervised encoder is usable.
func (e *PlaywrightEngine) Capabilities(ctx context.Context) (contracts.EngineCapabilities, error) {
	if e == nil {
		return contracts.EngineCapabilities{}, errors.New("engine not configured")
	}
	if err := e.sessions.Health(ctx); err != nil {
		return contracts.EngineCapabilities{}, err
	}
	caps := contracts.EngineCapabilities{
		SchemaVersion:         contracts.CapabilitiesSchemaVersion,
		Engine:                e.Name(),
		Version:               "v1",
		RequiresDocker:        false,
		RequiresXvfb:          false,
		MaxConcurrentSessions: driver.ResolveMaxConcurrentSessions(),
		AllowsParallelTabs:    true,
		SupportsHAR:           true,
		SupportsVideo:         true,
		SupportsIframes:       true, // Frame automation is independent of viewer transport.
		SupportsFileUploads:   true,
		SupportsDownloads:     true,
		SupportsTracing:       true,
		SupportsPerfTrace:     true,
		SupportsAccessibility: true,
		MaxViewportWidth:      1920,
		MaxViewportHeight:     1080,
	}
	if err := e.sessions.CheckVideo(); err != nil {
		caps.SupportsVideo = false
		caps.Notes = err.Error()
	}
	return caps, nil
}

// StartSession asks the driver to create a new browser/context/page tuple.
func (e *PlaywrightEngine) StartSession(ctx context.Context, spec SessionSpec) (EngineSession, error) {
	// Workflows can select the default engine even with an application
	// target. Android attachment always goes through the same owner.
	if spec.AppTarget != nil && strings.EqualFold(strings.TrimSpace(spec.AppTarget.TargetKind), driver.TargetKindAndroidWebView) {
		return (&AndroidWebViewEngine{playwright: e}).StartSession(ctx, spec)
	}
	return e.createSession(ctx, spec, e.sessions)
}
func (e *PlaywrightEngine) createSession(ctx context.Context, spec SessionSpec, broker *session.Manager) (EngineSession, error) {
	// Convert engine.SessionSpec to session.Spec
	sessionSpec := session.Spec{
		ExecutionID:           spec.ExecutionID,
		WorkflowID:            spec.WorkflowID,
		Mode:                  session.ModeExecution,
		ViewportWidth:         spec.ViewportWidth,
		ViewportHeight:        spec.ViewportHeight,
		ReuseMode:             string(spec.ReuseMode),
		SessionProfileVersion: spec.SessionProfileVersion,
		BaseURL:               spec.BaseURL,
		Labels:                spec.Labels,
		Capabilities: session.CapabilityRequirement{
			NeedsParallelTabs:  spec.Capabilities.NeedsParallelTabs,
			NeedsIframes:       spec.Capabilities.NeedsIframes,
			NeedsFileUploads:   spec.Capabilities.NeedsFileUploads,
			NeedsDownloads:     spec.Capabilities.NeedsDownloads,
			NeedsHAR:           spec.Capabilities.NeedsHAR,
			NeedsVideo:         spec.Capabilities.NeedsVideo,
			NeedsTracing:       spec.Capabilities.NeedsTracing,
			NeedsPerfTrace:     spec.Capabilities.NeedsPerfTrace,
			NeedsAccessibility: spec.Capabilities.NeedsAccessibility,
			MinViewportWidth:   spec.Capabilities.MinViewportWidth,
			MinViewportHeight:  spec.Capabilities.MinViewportHeight,
		},
		Journey:           spec.Journey,
		BrowserProfile:    spec.BrowserProfile,
		StorageState:      spec.StorageState,
		FakeMicrophoneWav: spec.FakeMicrophoneWav,
		AppTarget:         spec.AppTarget,
		ValidationContext: spec.ValidationContext,
	}

	if grant := spec.ManagedSession; grant != nil {
		if spec.AppTarget != nil || spec.ValidationContext != nil || spec.BrowserProfile != nil || len(spec.StorageState) != 0 || spec.FakeMicrophoneWav != "" || spec.SessionProfileVersion != "" {
			return nil, errors.New("managed workflow requires a fresh isolated browser")
		}
		sessionSpec.ReuseMode = string(ReuseModeFresh)
		sessionSpec.BrowserBackend = string(grant.Open.Backend)
		sessionSpec.Authorizer = grant.Authorizer
		sessionSpec.CallerResolver = grant.Caller
		sessionSpec.PermissionProfile = &grant.Profile
		sessionSpec.OpenAuthorizer = grant.OpenAuthorizer
		sessionSpec.OpenRequest = &grant.Open
	}

	// Add frame streaming config if enabled (for live execution preview)
	if spec.FrameStreaming != nil {
		sessionSpec.FrameStreaming = &session.FrameStreamingConfig{
			URL:     spec.FrameStreaming.URL,
			Quality: spec.FrameStreaming.Quality,
			FPS:     spec.FrameStreaming.FPS,
			Scale:   spec.FrameStreaming.Scale,
		}
	}

	logger := e.log
	if logger == nil {
		logger = logrus.StandardLogger()
	}
	logger.WithFields(logrus.Fields{
		"execution_id":    spec.ExecutionID,
		"viewport_width":  spec.ViewportWidth,
		"viewport_height": spec.ViewportHeight,
	}).Info("Starting playwright session with viewport")

	// Create session via Manager - the returned *session.Session satisfies EngineSession
	sess, err := broker.Create(ctx, sessionSpec)
	if err != nil {
		return nil, err
	}

	return sess, nil
}

// PlaywrightDriverError provides structured error information for driver issues.
// This is an alias for driver.Error for backward compatibility.
type PlaywrightDriverError = driver.Error

// Compile-time interface check.
var _ AutomationEngine = (*PlaywrightEngine)(nil)

// Legacy type definitions kept for backward compatibility with tests.

type startSessionRequest struct {
	ExecutionID uuid.UUID         `json:"execution_id"`
	WorkflowID  uuid.UUID         `json:"workflow_id"`
	Viewport    viewport          `json:"viewport"`
	ReuseMode   string            `json:"reuse_mode"`
	BaseURL     string            `json:"base_url,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`

	RequiredCapabilities capabilityRequest `json:"required_capabilities"`
	ArtifactPaths        *artifactPaths    `json:"artifact_paths,omitempty"`
}

type artifactPaths struct {
	Root      string `json:"root,omitempty"`
	VideoDir  string `json:"video_dir,omitempty"`
	HARPath   string `json:"har_path,omitempty"`
	TracePath string `json:"trace_path,omitempty"`
}

type capabilityRequest struct {
	Tabs       bool `json:"tabs,omitempty"`
	Iframes    bool `json:"iframes,omitempty"`
	Uploads    bool `json:"uploads,omitempty"`
	Downloads  bool `json:"downloads,omitempty"`
	HAR        bool `json:"har,omitempty"`
	Video      bool `json:"video,omitempty"`
	Tracing    bool `json:"tracing,omitempty"`
	ViewportW  int  `json:"viewport_width,omitempty"`
	ViewportH  int  `json:"viewport_height,omitempty"`
	MaxTimeout int  `json:"max_timeout_ms,omitempty"`
}

type viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type startSessionResponse struct {
	SessionID string `json:"session_id"`
}

type runRequest struct {
	Instruction contracts.CompiledInstruction `json:"instruction"`
}

type driverOutcome struct {
	contracts.StepOutcome

	ScreenshotBase64    string `json:"screenshot_base64,omitempty"`
	ScreenshotMediaType string `json:"screenshot_media_type,omitempty"`
	ScreenshotWidth     int    `json:"screenshot_width,omitempty"`
	ScreenshotHeight    int    `json:"screenshot_height,omitempty"`

	DOMHTML    string `json:"dom_html,omitempty"`
	DOMPreview string `json:"dom_preview,omitempty"`

	VideoPath string `json:"video_path,omitempty"`
	TracePath string `json:"trace_path,omitempty"`
}
