package driver

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/browser-automation-studio/automation/contracts"
	"github.com/vrooli/browser-automation-studio/internal/sessionpermission"
	sessionprofilepersistence "github.com/vrooli/browser-automation-studio/services/session-profile/persistence"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
)

// Viewport defines browser viewport dimensions.
type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ObservedSession is the non-sensitive session inventory exposed by the
// driver observability endpoint. It is intentionally distinct from the
// lease-protected command surface: the API uses it only to recover sessions
// whose owning execution is already terminal.
type ObservedSession struct {
	ID               string `json:"id"`
	OwnerExecutionID string `json:"owner_execution_id"`
	LeaseID          string `json:"lease_id"`
	WorkflowID       string `json:"workflow_id"`
	CreatedAt        string `json:"created_at"`
	LastUsedAt       string `json:"last_used_at"`
}

// ObservedSessionsResponse is returned by GET /observability/sessions.
type ObservedSessionsResponse struct {
	Sessions []ObservedSession `json:"sessions"`
}

// ViewportSource describes what determined the actual viewport dimensions.
// This attribution helps users understand why dimensions may differ from requested.
type ViewportSource string

const (
	// ViewportSourceRequested means the UI-requested dimensions were used
	ViewportSourceRequested ViewportSource = "requested"
	// ViewportSourceFingerprint means browser profile fingerprint override was applied
	ViewportSourceFingerprint ViewportSource = "fingerprint"
	// ViewportSourceFingerprintPartial means fingerprint set one dimension, requested used for other
	ViewportSourceFingerprintPartial ViewportSource = "fingerprint_partial"
	// ViewportSourceDefault means fallback defaults were used
	ViewportSourceDefault ViewportSource = "default"
)

// ActualViewport contains viewport dimensions with source attribution.
// Includes the dimensions and explanation of what determined them.
type ActualViewport struct {
	Width  int            `json:"width"`
	Height int            `json:"height"`
	Source ViewportSource `json:"source"`
	Reason string         `json:"reason"`
}

// IdentityDimensionEvidence keeps the run-scoped request, page-visible
// observation, and verified effective value separate. Effective is present
// only when the owner observed a value consistent with its configuration.
type IdentityDimensionEvidence struct {
	Configured any    `json:"configured,omitempty"`
	Observed   any    `json:"observed,omitempty"`
	Effective  any    `json:"effective,omitempty"`
	Status     string `json:"status"`
	Source     string `json:"source"`
	Reason     string `json:"reason,omitempty"`
}

// IdentityEvidence is captured by Playwright's existing session owner before
// target navigation. Engine and version come directly from the owner; page
// properties come from the blank page in the exact admitted context.
type IdentityEvidence struct {
	Engine            string                    `json:"engine"`
	EngineVersion     string                    `json:"engine_version"`
	EngineSource      string                    `json:"engine_source"`
	UserAgent         IdentityDimensionEvidence `json:"user_agent"`
	Locale            IdentityDimensionEvidence `json:"locale"`
	Timezone          IdentityDimensionEvidence `json:"timezone"`
	ColorScheme       IdentityDimensionEvidence `json:"color_scheme"`
	DeviceScaleFactor IdentityDimensionEvidence `json:"device_scale_factor"`
	Viewport          IdentityDimensionEvidence `json:"viewport"`
}

// FrameStreamingConfig configures live frame streaming for recording mode.
type FrameStreamingConfig struct {
	StreamKind string `json:"stream_kind,omitempty"`
	URL        string `json:"url"`
	Quality    int    `json:"quality"`
	FPS        int    `json:"fps"`
}

// CapabilityRequest specifies required browser capabilities for execution.
type CapabilityRequest struct {
	Tabs      bool `json:"tabs,omitempty"`
	Iframes   bool `json:"iframes,omitempty"`
	Uploads   bool `json:"uploads,omitempty"`
	Downloads bool `json:"downloads,omitempty"`
	HAR       bool `json:"har,omitempty"`
	Video     bool `json:"video,omitempty"`
	Tracing   bool `json:"tracing,omitempty"`
	// PerfTrace requests a CDP performance trace (devtools.timeline + CPU
	// profiler + blink.user_timing) plus an injected web-vitals observer
	// for the session. The driver streams the trace + web-vitals JSON into
	// ArtifactPaths.PerfDir on close.
	PerfTrace bool `json:"performance_trace,omitempty"`
	// Accessibility requests a CDP accessibility-tree snapshot
	// (Accessibility.getFullAXTree joined with per-node geometry +
	// data-testid). The driver writes the normalized snapshot JSON into
	// ArtifactPaths.AccessibilityDir on close.
	Accessibility bool `json:"accessibility,omitempty"`
	ViewportW     int  `json:"viewport_width,omitempty"`
	ViewportH     int  `json:"viewport_height,omitempty"`
	MaxTimeout    int  `json:"max_timeout_ms,omitempty"`
}

// ArtifactPaths controls where the driver should store execution-level artifacts.
type ArtifactPaths struct {
	Root      string `json:"root,omitempty"`
	VideoDir  string `json:"video_dir,omitempty"`
	HARPath   string `json:"har_path,omitempty"`
	TracePath string `json:"trace_path,omitempty"`
	// PerfDir is the directory the driver writes performance.json (the CDP
	// trace) and performance.web-vitals.json into when PerfTrace is set.
	PerfDir string `json:"perf_dir,omitempty"`
	// AccessibilityDir is the directory the driver writes accessibility.json
	// (the normalized AX-tree snapshot) into when Accessibility is set.
	AccessibilityDir string `json:"accessibility_dir,omitempty"`
}

// AppTarget is an already-running, target-owned renderer that the
// Playwright driver may attach to during a validation run. The target owns
// process launch and cleanup; BAS only owns workflow execution.
type AppTarget struct {
	TargetKind       string `json:"target_kind,omitempty"`
	TargetID         string `json:"target_id"`
	CDPEndpoint      string `json:"cdp_endpoint"`
	RendererID       string `json:"renderer_id"`
	RendererURL      string `json:"renderer_url"`
	RendererTitle    string `json:"renderer_title,omitempty"`
	ScenarioName     string `json:"scenario_name"`
	ArtifactDigest   string `json:"artifact_digest"`
	ContextID        string `json:"context_id"`
	CDPTransport     string `json:"cdp_transport"`
	DownloadPath     string `json:"download_path,omitempty"`
	TestDatabaseRoot string `json:"test_database_root,omitempty"`
}

// ValidationContext binds a BAS session to one immutable validation cell and
// its leased test storage. Electron execution must carry this context so a
// target cannot be reused as an unscoped browser session.
type ValidationContext struct {
	ContextID        string `json:"context_id"`
	ScenarioName     string `json:"scenario_name"`
	ArtifactDigest   string `json:"artifact_digest"`
	TargetID         string `json:"target_id"`
	WorkflowID       string `json:"workflow_id"`
	ProfileID        string `json:"profile_id"`
	IsolationLeaseID string `json:"isolation_lease_id"`
}

// CreateSessionRequest is the unified request to create a browser session.
// Used by both recording and execution modes.
type CreateSessionRequest struct {
	// Identity remains separate from configuration so the driver can bind one
	// resolved options snapshot to the lease created for this execution.
	ExecutionID string         `json:"execution_id"`
	WorkflowID  string         `json:"workflow_id"`
	Options     SessionOptions `json:"session_options"`
}

// SessionOptions is the API-resolved, session-scoped configuration admitted
// with a browser lease. Process/server settings remain in driver config.
type SessionOptions struct {
	Viewport       Viewport          `json:"viewport"`
	BrowserBackend string            `json:"browser_backend,omitempty"`
	ReuseMode      string            `json:"reuse_mode"`
	FrameScale     string            `json:"frame_scale"`
	Labels         map[string]string `json:"labels,omitempty"`
	// SessionProfileVersion binds label-pooled contexts to a profile identity and revision.
	SessionProfileVersion string `json:"session_profile_version,omitempty"`

	// Recording mode - storage state as raw JSON
	StorageState json.RawMessage `json:"storage_state,omitempty"`

	// Recording mode - frame streaming configuration
	FrameStreaming *FrameStreamingConfig `json:"frame_streaming,omitempty"`

	// Execution mode - base URL for relative navigation
	BaseURL string `json:"base_url,omitempty"`

	// Execution mode - required capabilities
	RequiredCapabilities *CapabilityRequest `json:"required_capabilities,omitempty"`

	// Execution mode - artifact storage paths
	ArtifactPaths *ArtifactPaths `json:"artifact_paths,omitempty"`

	// Browser profile carrying requested signal and interaction settings; it
	// does not establish site-specific detection or access outcomes.
	BrowserProfile *sessionprofilepersistence.BrowserProfile `json:"browser_profile,omitempty"`

	// Execution mode - deterministic fake media devices
	FakeMedia *FakeMediaConfig `json:"fake_media,omitempty"`

	// Electron validation mode attaches to an existing target instead of
	// launching a second browser.
	AppTarget                 *AppTarget                 `json:"app_target,omitempty"`
	ValidationContext         *ValidationContext         `json:"validation_context,omitempty"`
	PermissionProfile         *sessionpermission.Profile `json:"permission_profile,omitempty"`
	Permissions               []string                   `json:"permissions,omitempty"`
	AudioDeviceEvidence       bool                       `json:"audio_device_evidence,omitempty"`
	AudioPlaybackPauseMS      int                        `json:"audio_playback_pause_ms,omitempty"`
	AudioPlaybackStartDelayMS int                        `json:"audio_playback_start_delay_ms,omitempty"`
	AudioPlaybackDeferStart   bool                       `json:"audio_playback_defer_start,omitempty"`
}

// FakeMediaConfig requests deterministic fake capture devices for a session.
// Chromium serves fake media process-wide, so the driver pools a dedicated
// browser instance per distinct microphone WAV.
type FakeMediaConfig struct {
	// Absolute WAV path used as the fake microphone capture source.
	MicrophoneWav string `json:"microphone_wav,omitempty"`
}

// CreateSessionRequestFromUUID creates a session request using uuid.UUID types.
// This is a convenience constructor for execution mode which uses UUIDs internally.
func CreateSessionRequestFromUUID(executionID, workflowID uuid.UUID) *CreateSessionRequest {
	return &CreateSessionRequest{
		ExecutionID: executionID.String(),
		WorkflowID:  workflowID.String(),
		Options: SessionOptions{
			Viewport:   Viewport{Width: 1280, Height: 720},
			ReuseMode:  "fresh",
			FrameScale: "css",
		},
	}
}

// CreateSessionResponse is the response from creating a session.
type CreateSessionResponse struct {
	ActivePageID            string               `json:"active_page_id"`
	Reused                  bool                 `json:"reused,omitempty"`
	LastInstructionSequence uint64               `json:"last_instruction_sequence"`
	SessionID               string               `json:"session_id"`
	LeaseID                 string               `json:"lease_id"`
	ActualViewport          *ActualViewport      `json:"actual_viewport,omitempty"`
	IdentityEvidence        *IdentityEvidence    `json:"identity_evidence,omitempty"`
	AudioDeviceEvidence     *AudioDeviceEvidence `json:"audio_device_evidence,omitempty"`
}

// AudioDeviceEvidence is metadata observed by the BAS driver when the
// Agent-Manager-granted PipeWire qualification mode is requested.
type AudioDeviceEvidence struct {
	Enumerated    bool   `json:"enumerated"`
	SelectedLabel string `json:"selectedLabel"`
	SampleRate    int    `json:"sampleRate"`
	ChannelCount  int    `json:"channelCount"`
}

// StartRecordingRequest is the request to start recording user actions.
type StartRecordingRequest struct {
	CallbackURL     string `json:"callback_url"`
	FrameStreamURL  string `json:"frame_stream_url"`
	PageCallbackURL string `json:"page_callback_url"`
	RoutedTestMode  bool   `json:"routed_test_mode,omitempty"`
	FrameQuality    int    `json:"frame_quality"`
	FrameFPS        int    `json:"frame_fps"`
}

// StartRecordingResponse is the response from starting recording.
type StartRecordingResponse struct {
	RecordingID string `json:"recording_id"`
	SessionID   string `json:"session_id"`
	StartedAt   string `json:"started_at"`
}

// StopRecordingResponse is the response from stopping recording.
type StopRecordingResponse struct {
	RecordingID string `json:"recording_id"`
	SessionID   string `json:"session_id"`
	ActionCount int    `json:"action_count"`
	StoppedAt   string `json:"stopped_at"`
}

// RecordingStatusResponse is the response from getting recording status.
type RecordingStatusResponse struct {
	RecordingID string `json:"recording_id"`
	SessionID   string `json:"session_id"`
	IsRecording bool   `json:"is_recording"`
	ActionCount int    `json:"action_count"`
	StartedAt   string `json:"started_at,omitempty"`
	FrameCount  int    `json:"frame_count"`
}

// RecordedAction represents an action captured during recording.
// This mirrors the JSON structure sent from playwright-driver.
type RecordedAction struct {
	ID          string                 `json:"id"`
	SessionID   string                 `json:"sessionId"`
	SequenceNum int                    `json:"sequenceNum"`
	Timestamp   string                 `json:"timestamp"`
	DurationMs  int                    `json:"durationMs,omitempty"`
	ActionType  string                 `json:"actionType"`
	Confidence  float64                `json:"confidence"`
	Selector    *SelectorSet           `json:"selector,omitempty"`
	ElementMeta *ElementMeta           `json:"elementMeta,omitempty"`
	BoundingBox *contracts.BoundingBox `json:"boundingBox,omitempty"`
	Payload     map[string]interface{} `json:"payload,omitempty"`
	URL         string                 `json:"url"`
	FrameID     string                 `json:"frameId,omitempty"`
	FramePath   []string               `json:"framePath,omitempty"`
	CursorPos   *contracts.Point       `json:"cursorPos,omitempty"`

	// Multi-page support fields
	PageID       string `json:"pageId,omitempty"`       // Vrooli's UUID for the page
	DriverPageID string `json:"driverPageId,omitempty"` // Playwright's internal page ID
	PageTitle    string `json:"pageTitle,omitempty"`    // Page title at action time
}

// SelectorSet contains multiple selector strategies for resilience.
type SelectorSet struct {
	Primary    string              `json:"primary"`
	Candidates []SelectorCandidate `json:"candidates"`
}

// SelectorCandidate is a single selector with metadata.
type SelectorCandidate struct {
	Type        string  `json:"type"`
	Value       string  `json:"value"`
	Confidence  float64 `json:"confidence"`
	Specificity int     `json:"specificity"`
}

// ElementMeta captures information about the target element.
type ElementMeta struct {
	TagName    string            `json:"tagName"`
	ID         string            `json:"id,omitempty"`
	ClassName  string            `json:"className,omitempty"`
	InnerText  string            `json:"innerText,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
	IsVisible  bool              `json:"isVisible"`
	IsEnabled  bool              `json:"isEnabled"`
	Role       string            `json:"role,omitempty"`
	AriaLabel  string            `json:"ariaLabel,omitempty"`
}

// GetActionsResponse is the response from getting recorded actions.
type GetActionsResponse struct {
	SessionID       string                       `json:"session_id"`
	IsRecording     bool                         `json:"is_recording"`
	Actions         []RecordedAction             `json:"actions"`
	Entries         []json.RawMessage            `json:"entries,omitempty"`
	TimelineEntries []*bastimeline.TimelineEntry `json:"-"`
}

// NavigateRequest is the request to navigate the session.
type NavigateRequest struct {
	ExpectedPageID string `json:"expected_page_id,omitempty"`
	URL            string `json:"url"`
	WaitUntil      string `json:"wait_until,omitempty"`
	TimeoutMs      int    `json:"timeout_ms,omitempty"`
	Capture        bool   `json:"capture,omitempty"`
}

// NavigateResponse is the response from navigation.
type NavigateResponse struct {
	SessionID    string  `json:"session_id,omitempty"`
	DriverPageID string  `json:"driver_page_id"`
	URL          string  `json:"url"`
	Title        string  `json:"title"`
	CanGoBack    bool    `json:"can_go_back"`
	CanGoForward bool    `json:"can_go_forward"`
	StatusCode   int     `json:"status_code,omitempty"`
	Screenshot   string  `json:"screenshot,omitempty"`
	FaviconURL   *string `json:"favicon_url,omitempty"`
}

// HistoryNavigation identifies a supported browser history operation.
type HistoryNavigation string

const (
	HistoryReload  HistoryNavigation = "reload"
	HistoryBack    HistoryNavigation = "go-back"
	HistoryForward HistoryNavigation = "go-forward"
)

// HistoryNavigationRequest carries options shared by reload, back and forward.
type HistoryNavigationRequest struct {
	ExpectedPageID string `json:"expected_page_id,omitempty"`
	WaitUntil      string `json:"wait_until,omitempty"`
	TimeoutMs      int    `json:"timeout_ms,omitempty"`
}

// HistoryNavigationResponse is the resulting browser location and history state.
type HistoryNavigationResponse struct {
	DriverPageID string  `json:"driver_page_id"`
	SessionID    string  `json:"session_id"`
	URL          string  `json:"url"`
	Title        string  `json:"title"`
	CanGoBack    bool    `json:"can_go_back"`
	CanGoForward bool    `json:"can_go_forward"`
	FaviconURL   *string `json:"favicon_url,omitempty"`
}

// NavigationStateResponse is the response containing current navigation state.
type NavigationStateResponse struct {
	SessionID    string `json:"session_id"`
	URL          string `json:"url"`
	Title        string `json:"title"`
	CanGoBack    bool   `json:"can_go_back"`
	CanGoForward bool   `json:"can_go_forward"`
}

// NavigationStackEntry represents a single entry in the navigation history stack.
type NavigationStackEntry struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Timestamp string `json:"timestamp,omitempty"`
}

// NavigationStackResponse is the response containing the navigation history stack.
type NavigationStackResponse struct {
	SessionID    string                 `json:"session_id"`
	BackStack    []NavigationStackEntry `json:"back_stack"`
	Current      *NavigationStackEntry  `json:"current"`
	ForwardStack []NavigationStackEntry `json:"forward_stack"`
}

// UpdateViewportRequest is the request to update viewport.
type UpdateViewportRequest struct {
	ExpectedPageID string `json:"expected_page_id"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
}

// UpdateViewportResponse is the response from updating viewport.
type UpdateViewportResponse struct {
	SessionID    string `json:"session_id"`
	DriverPageID string `json:"driver_page_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
}

// ValidateSelectorRequest is the request to validate a selector.
type ValidateSelectorRequest struct {
	Selector    string `json:"selector"`
	ExecutionID string `json:"execution_id,omitempty"`
	LeaseID     string `json:"lease_id,omitempty"`
}

// ValidateSelectorResponse is the response from selector validation.
type ValidateSelectorResponse struct {
	Valid      bool   `json:"valid"`
	MatchCount int    `json:"match_count"`
	Selector   string `json:"selector"`
	Error      string `json:"error,omitempty"`
}

// ReplayPreviewRequest is the request to replay actions.
type ReplayPreviewRequest struct {
	Actions       []RecordedAction `json:"actions"`
	Limit         *int             `json:"limit,omitempty"`
	StopOnFailure *bool            `json:"stop_on_failure,omitempty"`
	ActionTimeout *int             `json:"action_timeout,omitempty"`
	ExecutionID   string           `json:"execution_id,omitempty"`
	LeaseID       string           `json:"lease_id,omitempty"`
}

// ActionResult represents the result of a single replayed action.
type ActionResult struct {
	Index      int    `json:"index"`
	ActionType string `json:"action_type"`
	Success    bool   `json:"success"`
	Error      string `json:"error,omitempty"`
	DurationMs int    `json:"duration_ms"`
}

// ReplayPreviewResponse is the response from replay preview.
type ReplayPreviewResponse struct {
	Success         bool           `json:"success"`
	PassedActions   int            `json:"passed_actions"`
	FailedActions   int            `json:"failed_actions"`
	TotalDurationMs int            `json:"total_duration_ms"`
	Results         []ActionResult `json:"results"`
}

// UpdateStreamSettingsRequest is the request to update stream settings.
type UpdateStreamSettingsRequest struct {
	Quality     *int   `json:"quality,omitempty"`
	FPS         *int   `json:"fps,omitempty"`
	Scale       string `json:"scale,omitempty"`
	PerfMode    *bool  `json:"perfMode,omitempty"`
	ExecutionID string `json:"execution_id,omitempty"`
	LeaseID     string `json:"lease_id,omitempty"`
}

// UpdateStreamSettingsResponse is the response from updating stream settings.
type UpdateStreamSettingsResponse struct {
	SessionID    string  `json:"session_id"`
	Quality      int     `json:"quality"`
	FPS          int     `json:"fps"`
	CurrentFPS   float64 `json:"current_fps"`
	Scale        string  `json:"scale"`
	IsStreaming  bool    `json:"is_streaming"`
	Updated      bool    `json:"updated"`
	ScaleWarning string  `json:"scale_warning,omitempty"`
	PerfMode     bool    `json:"perf_mode"`
}

// CaptureScreenshotRequest is the request to capture a screenshot.
type CaptureScreenshotRequest struct {
	ExecutionID      string `json:"execution_id,omitempty"`
	LeaseID          string `json:"lease_id,omitempty"`
	Format           string `json:"format,omitempty"`
	Quality          int    `json:"quality,omitempty"`
	TestID           string `json:"test_id,omitempty"`
	WaitUntil        string `json:"wait_until,omitempty"`
	SettleMs         int    `json:"settle_ms,omitempty"`
	HistoryRedaction bool   `json:"history_redaction,omitempty"`
}

// CaptureScreenshotResponse is the response from capturing a screenshot.
type CaptureScreenshotResponse struct {
	Data            string `json:"data"`
	MediaType       string `json:"media_type"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	CapturedAt      string `json:"captured_at"`
	HistoryRedacted bool   `json:"history_redacted,omitempty"`
}

// UnmarshalJSON normalizes the Playwright driver's historical data-URI
// `screenshot` response to the typed Agent Access screenshot contract.
func (r *CaptureScreenshotResponse) UnmarshalJSON(data []byte) error {
	type wire CaptureScreenshotResponse
	var payload struct {
		wire
		Screenshot string `json:"screenshot"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}
	*r = CaptureScreenshotResponse(payload.wire)
	encoded := r.Data
	if encoded == "" {
		encoded = payload.Screenshot
	}
	if strings.HasPrefix(encoded, "data:") {
		header, body, ok := strings.Cut(encoded, ",")
		if !ok || !strings.Contains(header, ";base64") {
			return errors.New("driver screenshot data URI is invalid")
		}
		if r.MediaType == "" {
			mediaType := strings.TrimPrefix(header, "data:")
			r.MediaType, _, _ = strings.Cut(mediaType, ";")
		}
		encoded = body
	}
	if r.MediaType != "" && r.MediaType != "image/png" && r.MediaType != "image/jpeg" {
		return errors.New("driver screenshot media type is unsupported")
	}
	if encoded != "" {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return errors.New("driver screenshot payload is not base64")
		}
		if r.Width <= 0 || r.Height <= 0 {
			if config, _, err := image.DecodeConfig(bytes.NewReader(decoded)); err == nil {
				if r.Width <= 0 {
					r.Width = config.Width
				}
				if r.Height <= 0 {
					r.Height = config.Height
				}
			}
		}
	}
	r.Data = encoded
	return nil
}

// FrameSource is the immutable driver ownership receipt captured with a frame.
// LeaseID is private to the driver/API boundary and must not reach viewers.
type FrameSource struct {
	StreamKind  string `json:"stream_kind"`
	SessionID   string `json:"session_id"`
	ExecutionID string `json:"execution_id"`
	LeaseID     string `json:"lease_id"`
	PageID      string `json:"page_id"`
	InputSource string `json:"input_source,omitempty"`
}

// GetFrameResponse is the response from getting a frame.
type GetFrameResponse struct {
	Source      *FrameSource `json:"source,omitempty"`
	PageID      string       `json:"page_id,omitempty"`
	SessionID   string       `json:"session_id"`
	Image       string       `json:"image"`
	Mime        string       `json:"mime"`
	Width       int          `json:"width"`
	Height      int          `json:"height"`
	CapturedAt  string       `json:"captured_at"`
	ContentHash string       `json:"content_hash"`
	PageTitle   string       `json:"page_title,omitempty"`
	PageURL     string       `json:"page_url,omitempty"`
}

// StepOutcomeResponse extends StepOutcome with driver-specific fields for JSON decoding.
type StepOutcomeResponse struct {
	contracts.StepOutcome
	// Decode typed JsonValue fields through their protobuf owner, not into raw maps.
	ConditionWire json.RawMessage `json:"condition,omitempty"`

	ScreenshotBase64    string `json:"screenshot_base64,omitempty"`
	ScreenshotMediaType string `json:"screenshot_media_type,omitempty"`
	ScreenshotWidth     int    `json:"screenshot_width,omitempty"`
	ScreenshotHeight    int    `json:"screenshot_height,omitempty"`

	DOMHTML    string `json:"dom_html,omitempty"`
	DOMPreview string `json:"dom_preview,omitempty"`

	VideoPath string `json:"video_path,omitempty"`
	TracePath string `json:"trace_path,omitempty"`

	// ElementSnapshot contains target element metadata when captured by the driver.
	// The driver populates this when the action targets an element (click, input, etc.).
	// This enables execution debugging with the same element info available in recordings.
	// Uses contracts.ElementMeta (proto type) for type compatibility with StepOutcome.
	ElementSnapshot *contracts.ElementMeta `json:"element_snapshot,omitempty"`

	// Wire format fields for proto JSON compatibility.
	// The playwright-driver uses proto3 canonical JSON encoding which produces camelCase
	// field names, but the embedded contracts.StepOutcome expects snake_case. These fields
	// capture the camelCase wire format so we can convert them in decodeStepOutcome().
	ConsoleLogsWire   []ConsoleLogEntryWire `json:"consoleLogs,omitempty"`
	NetworkEventsWire []NetworkEventWire    `json:"networkEvents,omitempty"`
}

// CloseSessionResponse is returned when a session is closed.
type CloseSessionResponse struct {
	Success    bool     `json:"success,omitempty"`
	VideoPaths []string `json:"video_paths,omitempty"`
	TracePath  string   `json:"trace_path,omitempty"`
	HARPath    string   `json:"har_path,omitempty"`
}

// CloseSessionRequest proves that the caller still owns the execution lease.
type CloseSessionRequest struct {
	ExecutionID string `json:"execution_id"`
	LeaseID     string `json:"lease_id"`
}

// ReleaseSessionRequest proves that the caller owns the lease it releases.
type ReleaseSessionRequest struct {
	ExecutionID string `json:"execution_id"`
	LeaseID     string `json:"lease_id"`
}

// ReleaseSessionResponse confirms that the session is idle and reusable.
type ReleaseSessionResponse struct {
	Success bool `json:"success,omitempty"`
}

// ArtifactDownload captures a streamed artifact response from the driver.
type ArtifactDownload struct {
	Reader      io.ReadCloser
	ContentType string
	Size        int64
}

// =============================================================================
// WIRE FORMAT TYPES (Proto JSON Compatibility)
// =============================================================================
// The playwright-driver uses @bufbuild/protobuf's toJson() which produces camelCase
// field names per proto3 canonical JSON encoding. These wire types match that format
// so we can unmarshal from the driver and then convert to contracts types.

// ConsoleLogEntryWire matches the proto JSON format for DriverConsoleLogEntry.
type ConsoleLogEntryWire struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"` // RFC 3339 format from proto Timestamp
	Stack     string `json:"stack,omitempty"`
	Location  string `json:"location,omitempty"`
}

// NetworkEventWire matches the proto JSON format for DriverNetworkEvent.
type NetworkEventWire struct {
	Type                string            `json:"type"`
	URL                 string            `json:"url"`
	Method              string            `json:"method,omitempty"`
	ResourceType        string            `json:"resourceType,omitempty"` // camelCase from proto
	Status              int               `json:"status,omitempty"`
	OK                  bool              `json:"ok,omitempty"`
	Failure             string            `json:"failure,omitempty"`
	Timestamp           string            `json:"timestamp,omitempty"` // RFC 3339 format
	RequestHeaders      map[string]string `json:"requestHeaders,omitempty"`
	ResponseHeaders     map[string]string `json:"responseHeaders,omitempty"`
	RequestBodyPreview  string            `json:"requestBodyPreview,omitempty"`
	ResponseBodyPreview string            `json:"responseBodyPreview,omitempty"`
	Truncated           bool              `json:"truncated,omitempty"`
}

// =============================================================================
// SERVICE WORKER TYPES
// =============================================================================

// ServiceWorkerInfo represents a registered service worker.
type ServiceWorkerInfo struct {
	RegistrationID string `json:"registrationId"`
	ScopeURL       string `json:"scopeURL"`
	ScriptURL      string `json:"scriptURL"`
	Status         string `json:"status"` // stopped, running, activating, installed
	VersionID      string `json:"versionId,omitempty"`
}

// ServiceWorkerControl represents the service worker control settings for a session.
type ServiceWorkerControl struct {
	Mode              string                        `json:"mode"` // allow, block, block-on-domain, unregister-all
	DomainOverrides   []ServiceWorkerDomainOverride `json:"domainOverrides,omitempty"`
	BlockedDomains    []string                      `json:"blockedDomains,omitempty"`
	UnregisterOnStart bool                          `json:"unregisterOnStart,omitempty"`
}

// ServiceWorkerDomainOverride represents per-domain service worker control.
type ServiceWorkerDomainOverride struct {
	Domain string `json:"domain"`
	Mode   string `json:"mode"` // allow, block
}

// GetServiceWorkersResponse is the response from getting service workers.
type GetServiceWorkersResponse struct {
	SessionID string               `json:"session_id"`
	Workers   []ServiceWorkerInfo  `json:"workers"`
	Control   ServiceWorkerControl `json:"control"`
	Message   string               `json:"message,omitempty"`
}

// UnregisterServiceWorkersResponse is the response from unregistering service workers.
type UnregisterServiceWorkersResponse struct {
	SessionID         string `json:"session_id"`
	UnregisteredCount int    `json:"unregistered_count"`
	Message           string `json:"message,omitempty"`
}

// UnregisterServiceWorkerResponse is the response from unregistering a specific service worker.
type UnregisterServiceWorkerResponse struct {
	SessionID    string `json:"session_id"`
	Unregistered string `json:"unregistered,omitempty"`
	Error        string `json:"error,omitempty"`
}
