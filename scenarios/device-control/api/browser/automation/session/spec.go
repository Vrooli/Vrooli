// Package session provides unified session management for browser automation.
// It supports recording mode, execution mode, and hybrid mode sessions.
package session

import (
	"encoding/json"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	sessionprofilepersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

// Mode determines what capabilities the session needs.
type Mode int

const (
	// ModeExecution is for programmatic instruction execution.
	ModeExecution Mode = iota
	// ModeRecording is for human input forwarding and event capture.
	ModeRecording
	// ModeHybrid combines execution with recording-quality telemetry.
	ModeHybrid
)

// String returns the mode name.
func (m Mode) String() string {
	switch m {
	case ModeExecution:
		return "execution"
	case ModeRecording:
		return "recording"
	case ModeHybrid:
		return "hybrid"
	default:
		return "unknown"
	}
}

// Spec is the unified session specification.
type Spec struct {
	WorkspaceExtensions WorkspaceExtensions
	Journey             *contracts.JourneyCapture
	// Identity
	ExecutionID uuid.UUID
	WorkflowID  uuid.UUID

	// Mode determines capabilities
	Mode Mode

	// Display
	ViewportWidth  int
	ViewportHeight int

	// Session reuse policy: "fresh", "clean", or "reuse"
	ReuseMode string
	// BrowserBackend selects the already configured BAS browser executable owner.
	// Agent Access supplies this only from its trusted backend admission.
	BrowserBackend string
	HostedEndpoint string `json:"-"`
	// SessionProfileVersion identifies the selected profile and saved revision for safe pooling.
	SessionProfileVersion string

	// Recording-specific fields
	StorageState   json.RawMessage       // Restore auth state from session profile
	FrameStreaming *FrameStreamingConfig // Live preview config

	// Execution-specific fields
	BaseURL      string                // Base URL for relative navigation
	Capabilities CapabilityRequirement // HAR, video, tracing needs
	// Absolute WAV path served as a deterministic fake microphone.
	// The driver launches a dedicated browser instance per distinct value.
	FakeMicrophoneWav         string
	AudioMode                 sessionpermission.AudioMode
	AudioDeviceEvidence       bool
	AudioPlaybackPauseMS      int
	AudioPlaybackStartDelayMS int
	AudioPlaybackDeferStart   bool

	// Labels for debugging/filtering
	Labels map[string]string

	// Legacy signal-adjustment and interaction-timing settings; no site-specific
	// detection or access outcome is implied.
	BrowserProfile *sessionprofilepersistence.BrowserProfile

	// AppTarget and ValidationContext are required together for an
	// Electron validation session. The driver attaches to the target; it does
	// not own the desktop process.
	AppTarget         *driver.AppTarget
	ValidationContext *driver.ValidationContext

	// Authorizer is supplied by the existing grant/consent authority. It is
	// carried by the broker-owned session and checked before user or agent
	// mutations. Nil preserves legacy internal workflows; agent access callers
	// must provide it.
	Authorizer sessionpermission.Authorizer
	// OpenAuthorizer and OpenRequest admit the session before browser creation.
	// If an action authorizer is supplied, this admission contract is mandatory.
	OpenAuthorizer sessionpermission.OpenAuthorizer
	OpenRequest    *sessionpermission.OpenRequest
	CallerResolver sessionpermission.CallerResolver
	// PermissionProfile is copied to the driver for a second URL/effect check.
	// It is metadata admitted by this API, never supplied by the remote caller.
	PermissionProfile *sessionpermission.Profile
}

// FrameStreamingConfig configures live preview frame streaming.
type FrameStreamingConfig struct {
	// URL is the shared source-bearing WebSocket ingress. Auto-generated if empty.
	URL string
	// Quality is JPEG quality 1-100, default 55.
	Quality int
	// FPS is frames per second, default 6.
	FPS int
	// Scale is "css" or "device".
	Scale string
}

// CapabilityRequirement specifies execution capabilities needed.
type CapabilityRequirement struct {
	NeedsParallelTabs  bool
	NeedsIframes       bool
	NeedsFileUploads   bool
	NeedsDownloads     bool
	NeedsHAR           bool
	NeedsVideo         bool
	NeedsTracing       bool
	NeedsPerfTrace     bool
	NeedsAccessibility bool
	MinViewportWidth   int
	MinViewportHeight  int
}

// IsEmpty returns true if no capabilities are required.
func (c CapabilityRequirement) IsEmpty() bool {
	return c == CapabilityRequirement{}
}
