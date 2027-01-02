package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	sessionprofilepersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

// SessionReuseMode controls how engines treat state between instructions.
type SessionReuseMode string

const (
	ReuseModeFresh SessionReuseMode = "fresh" // Always start a new session.
	ReuseModeClean SessionReuseMode = "clean" // Reuse browser process, reset storage.
	ReuseModeReuse SessionReuseMode = "reuse" // Reuse session as-is when possible.
)

// FrameStreamingConfig configures live frame streaming during execution.
// When enabled, the playwright-driver will push frames to the callback URL,
// allowing the UI to display a live preview of the execution.
type FrameStreamingConfig struct {
	URL     string // Shared driver-frame WebSocket ingress URL
	Quality int    // JPEG quality 1-100 (default: 55)
	FPS     int    // Target frames per second (default: 6)
	Scale   string // "css" or "device" (default: "css")
}

// SessionSpec describes the session needed for an execution.
type SessionSpec struct {
	Journey               *contracts.JourneyCapture
	ManagedSession        *sessionpermission.ManagedSession `json:"-"`
	ExecutionID           uuid.UUID
	WorkflowID            uuid.UUID
	ViewportWidth         int
	ViewportHeight        int
	ReuseMode             SessionReuseMode
	SessionProfileVersion string
	BaseURL               string
	Labels                map[string]string
	Capabilities          contracts.CapabilityRequirement           // Required capabilities derived from plan.
	FrameStreaming        *FrameStreamingConfig                     // Optional: enables live frame streaming during execution.
	BrowserProfile        *sessionprofilepersistence.BrowserProfile // Optional requested signal and interaction settings; no site-specific detection outcome is implied.
	StorageState          json.RawMessage                           // Optional: session profile's storage state (cookies, localStorage) for authenticated execution.
	// FakeMicrophoneWav is an absolute WAV path served as a deterministic fake
	// microphone. Requires a dedicated browser instance (Chromium launch flag).
	FakeMicrophoneWav string

	WebViewOwner      WebViewOwner `json:"-"`
	AppTarget         *driver.AppTarget
	ValidationContext *driver.ValidationContext
	// RecordingStartAt and RecordingID are supplied by the target ramp. Device Control
	// annotates each WebView step with an offset but never owns the recording.
	RecordingStartAt *time.Time
	RecordingID      string
}

// AutomationEngine exposes engine capabilities and produces engine sessions.
type AutomationEngine interface {
	Name() string
	Capabilities(ctx context.Context) (contracts.EngineCapabilities, error)
	StartSession(ctx context.Context, spec SessionSpec) (EngineSession, error)
}

// EngineSession executes compiled instructions in a single browser context.
type EngineSession interface {
	Run(ctx context.Context, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error)
	Reset(ctx context.Context) error
	Close(ctx context.Context) error
	// GetStorageState retrieves the current browser storage state (cookies, localStorage).
	// Returns the storage state as JSON or an error if capture fails.
	GetStorageState(ctx context.Context) (json.RawMessage, error)
}

// Factory resolves engine implementations by name/config.
type Factory interface {
	Resolve(ctx context.Context, name string) (AutomationEngine, error)
}
