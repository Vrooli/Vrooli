package strategy

import (
	"context"
	"errors"
	"time"
)

// WorkspaceDisplay is the verified geometry of a workspace capture route.
// Adapters that can confirm display readiness and geometry implement
// DisplayReader/TVDisplayReader; control never asserts a concrete adapter type.
type WorkspaceDisplay struct {
	Width, Height int
	Rotation      string
}

// WorkspaceH264Picture is one assembled H.264 picture from a live workspace
// capture. ReceivedAt is host receipt time, not an Android presentation
// timestamp or a latency measure.
type WorkspaceH264Picture struct {
	AnnexB        []byte
	Keyframe      bool
	Heartbeat     bool
	ReceivedAt    time.Time
	Width, Height int
}

var (
	// ErrWorkspaceDisplayUnavailable means the route could not establish a
	// complete, ready display state.
	ErrWorkspaceDisplayUnavailable = errors.New("Android workspace display is unavailable")
	// ErrWorkspaceDisplayUnready means the display is explicitly off or locked.
	ErrWorkspaceDisplayUnready = errors.New("Android workspace display is off or locked")
	// ErrWorkspaceLiveCaptureUnavailable means no live encoder can run.
	ErrWorkspaceLiveCaptureUnavailable = errors.New("Android live encoder is unavailable")
)

// WorkspaceScoper confines every capture/probe in an operation to one verified
// connection. It returns a strategy with the same optional interfaces scoped to
// that route; callers never need the concrete adapter type.
type WorkspaceScoper interface {
	ScopeWorkspace(context.Context) (Strategy, error)
}

// DisplayReader reads the workspace display geometry and readiness.
type DisplayReader interface {
	ReadWorkspaceDisplay(context.Context) (WorkspaceDisplay, error)
}

// TVDisplayReader reads the Android TV fast display/power guard.
type TVDisplayReader interface {
	ReadWorkspaceTVDisplay(context.Context) (WorkspaceDisplay, error)
}

// WorkspaceH264Capturer streams raw H.264 pictures for the given display.
type WorkspaceH264Capturer interface {
	CaptureWorkspaceH264Pictures(context.Context, WorkspaceDisplay, func(WorkspaceH264Picture) error) error
}

// WorkspaceLiveCapturer streams JPEG frames for the given display.
type WorkspaceLiveCapturer interface {
	CaptureWorkspaceLive(context.Context, WorkspaceDisplay, bool, func(Frame)) error
}

// WorkspaceIdentityVerifier revalidates the identity of a workspace wireless
// route before mutating device state.
type WorkspaceIdentityVerifier interface {
	VerifyWorkspaceIdentity(context.Context) error
}

// InventoryEndpointScoper narrows a discovery scan to one verified network
// endpoint (for example the TV's elected ADB address).
type InventoryEndpointScoper interface {
	ScopeInventoryEndpoint(endpoint, expectedSerial string) Strategy
}

// ObservedDeviceScoper binds a transport to the exact observed identity and
// endpoint for one effect route, rather than trusting a later lookup.
type ObservedDeviceScoper interface {
	ScopeObservedDevice(serial, endpoint string) Strategy
}

// LeaseEffectPreparer opens a connection-backed effect strategy for one lease
// and returns the reuse key that identifies the negotiated peer/certificate.
type LeaseEffectPreparer interface {
	PrepareLeaseEffect(context.Context) (Strategy, string, error)
}
