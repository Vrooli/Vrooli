// Package strategy defines the deliberately small device-control adapter
// contract. Transport modalities are optional and capability-gated.
package strategy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	CapSemanticTree      = "semantic-tree"
	CapAppLifecycle      = "app-lifecycle"
	CapPermissions       = "permissions"
	CapInput             = "input"
	CapScreenControl     = "screen-control"
	CapScreenshot        = "screenshot"
	CapScreenRecording   = "screen-recording"
	CapRecordingAudio    = "recording-audio"
	CapNetworkControl    = "network-control"
	CapWirelessDebugging = "wireless-debugging"
	CapReverseTCP        = "reverse-tcp"
	CapDeviceRestart     = "device-restart"
	CapOrientation       = "orientation"
	CapClipboard         = "clipboard"
	CapFileTransfer      = "file-transfer"
	CapDeviceLogs        = "device-logs"
	CapWebViewAttach     = "webview-attach"
	CapNativeRecording   = "native-recording"
	CapMultiTouch        = "multi-touch"
	CapProperty          = "property"
	CapSensor            = "sensor"
	CapMedia             = "media"
	CapPairing           = "pairing"
	CapControllerState   = "controller-state"
	CapPerformance       = "performance"
)

// Capabilities returns every capability identifier a strategy may declare, in
// stable order. It is the canonical list that conformance, the reference and
// any catalog read instead of re-listing the constants, so a new capability is
// added in one place.
func Capabilities() []string {
	return slices.Clone([]string{
		CapScreenshot, CapInput, CapScreenControl, CapSemanticTree, CapAppLifecycle,
		CapPermissions, CapNetworkControl, CapOrientation, CapClipboard, CapFileTransfer,
		CapDeviceLogs, CapWebViewAttach, CapScreenRecording, CapNativeRecording,
		CapRecordingAudio, CapProperty, CapSensor, CapMedia, CapPairing,
		CapControllerState, CapDeviceRestart, CapWirelessDebugging, CapReverseTCP,
		CapMultiTouch, CapPerformance,
	})
}

func AllAgentStateFields() []string {
	return []string{
		AgentStateFieldForegroundPackage,
		AgentStateFieldScreenState,
		AgentStateFieldDisplayMetrics,
		AgentStateFieldOrientation,
		AgentStateFieldDreamState,
		AgentStateFieldLockState,
	}
}

const (
	StatusAvailable   = "available"
	StatusUnavailable = "unavailable"
	StatusUnsupported = "unsupported"
	StatusDegraded    = "degraded"
	// A transport is present but probing this capability requires an
	// explicit operation (for example capturing a user's screen).
	StatusUnverified   = "unverified"
	HealthUnreachable  = "unreachable"
	HealthUnauthorized = "unauthorized"
)

// ErrInputFrame means the recorded pointer's screen geometry did not match
// the target. Input was rejected before dispatch.
var ErrInputFrame = errors.New("recorded screen size does not match the target display")

// ErrTextMismatch means the asserted control was found, but its value
// differed. Keep both the observed and expected values out of reports.
var ErrTextMismatch = errors.New("the control was found but its value differed from the expected text")

type PointerEvent struct {
	Kind       string  `json:"kind"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Button     string  `json:"button,omitempty"`
	Normalized bool    `json:"normalized,omitempty"`
	// Both dimensions are required for a frame-bound gesture. Omitting them
	// keeps authored coordinates scalable.
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	DurationMS int     `json:"duration_ms,omitempty"`
	Velocity   float64 `json:"velocity,omitempty"`
}

type KeyEvent struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

type Actuation struct {
	Pointer *PointerEvent `json:"pointer,omitempty"`
	Key     *KeyEvent     `json:"key,omitempty"`
	Text    string        `json:"text,omitempty"`
	Action  string        `json:"action,omitempty"`
	// Direction is used by directional input actions such as scroll-to. Empty
	// preserves the adapter's default direction for existing callers.
	Direction   string `json:"direction,omitempty"`
	Package     string `json:"package,omitempty"`
	Component   string `json:"component,omitempty"`
	LogTag      string `json:"log_tag,omitempty"`
	LogPriority string `json:"log_priority,omitempty"`
	Permission  string `json:"permission,omitempty"`
	Value       string `json:"value,omitempty"`
	Expected    string `json:"expected,omitempty"`
	// CausationID links an operator request, the transport actuation, and any
	// state transition it produces. It is generated at the control boundary
	// when a caller does not provide one.
	CausationID string `json:"causation_id,omitempty"`
	// Output receives bytes produced by output-bearing actions. It is an
	// in-process sink and is never serialized across the strategy boundary.
	Output *[]byte `json:"-"`
}

// ClaimClass describes the visual claim a recording is expected to support.
// It is deliberately part of the strategy contract so a recorder cannot
// silently treat a low-rate transition recording as equivalent to a still.
type ClaimClass string

const (
	ClaimStatic     ClaimClass = "static"
	ClaimTransition ClaimClass = "transition"
	ClaimAnimation  ClaimClass = "animation"
)

type RecordingHandle struct {
	ID         string     `json:"id"`
	ClaimClass ClaimClass `json:"claim_class"`
	StartedAt  time.Time  `json:"started_at"`
}

type RecordingArtifact struct {
	Bytes        []byte        `json:"-"`
	Method       string        `json:"recording_method"`
	ClaimClass   ClaimClass    `json:"claim_class"`
	FrameCount   int           `json:"frame_count"`
	Duration     time.Duration `json:"duration"`
	EffectiveFPS float64       `json:"effective_fps"`
	// AudioPreRollMS measures how far the audio's first sample precedes video
	// start. Nil means the producer did not measure an audio/video alignment.
	AudioPreRollMS *int64 `json:"audio_pre_roll_ms,omitempty"`
	// AudioMetricsStatus describes source-measured PCM level telemetry. Nil
	// values mean the producer did not expose the measurement.
	AudioMetricsStatus string   `json:"audio_metrics_status,omitempty"`
	AudioMetricsReason string   `json:"audio_metrics_reason,omitempty"`
	AudioRMSDBFS       *float64 `json:"audio_rms_dbfs,omitempty"`
	AudioPeakSample    *int     `json:"audio_peak_sample,omitempty"`
	// PrimaryDropCounterSource and Scope identify a producer-measured count
	// from the primary video path. SourceFrames counts frames submitted at that
	// primary path's input boundary; DroppedFrames counts those source frames
	// omitted before final encoded output. The fields must never be populated
	// from encoded PTS intervals or the separate auxiliary screenshot sampler.
	PrimaryDropCounterSource string `json:"primary_drop_counter_source,omitempty"`
	PrimaryDropCounterScope  string `json:"primary_drop_counter_scope,omitempty"`
	SourceFrames             *int   `json:"source_frames,omitempty"`
	DroppedFrames            *int   `json:"dropped_frames,omitempty"`
	// AuxiliarySamplerCounters describe a separate capture sampler, not frames
	// delivered by the primary video encoder. Nil means unsupported/unmeasured.
	AuxiliarySamplerCounters *SamplerCounters `json:"auxiliary_sampler_counters,omitempty"`
}

// SamplerCounters account for one bounded auxiliary frame-sampling window.
// Source identifies the producer and Scope prevents confusing sampler drops
// with primary video encoder/source-frame drops.
type SamplerCounters struct {
	Source          string    `json:"source"`
	Scope           string    `json:"scope"`
	WindowStartedAt time.Time `json:"window_started_at"`
	WindowEndedAt   time.Time `json:"window_ended_at"`
	Attempts        int       `json:"attempts"`
	CommandFailures int       `json:"command_failures"`
	RejectedFrames  int       `json:"rejected_frames"`
	AcceptedFrames  int       `json:"accepted_frames"`
	ThinnedFrames   int       `json:"thinned_frames"`
	RetainedFrames  int       `json:"retained_frames"`
}

// SessionRecorder is optional: strategies that cannot record declare that
// capability unavailable. Keeping it optional prevents a fake or a platform
// stub from claiming a recorder it cannot actually operate.
type SessionRecorder interface {
	StartRecording(context.Context, ClaimClass) (RecordingHandle, error)
	StopRecording(context.Context, RecordingHandle) (RecordingArtifact, error)
}

// RecordingInspection is a read-only snapshot of the native resources owned
// by one recording handle. It does not stop a process or clear owner state.
type RecordingInspection struct {
	State             string    `json:"state"`
	ArtifactAvailable bool      `json:"artifact_available"`
	ObservedAt        time.Time `json:"observed_at"`
	Reason            string    `json:"reason,omitempty"`
}

// RecordingInspector is optional. Implementations must not signal or otherwise
// mutate the recording while inspecting it.
type RecordingInspector interface {
	InspectRecording(context.Context, RecordingHandle) (RecordingInspection, error)
}

// AudioSessionRecorder explicitly opts into capturing playback audio. A
// declared audio capability alone is not an executable implementation.
type AudioSessionRecorder interface {
	SessionRecorder
	StartRecordingWithAudio(context.Context, ClaimClass) (RecordingHandle, error)
}

type PairResult struct {
	Outcome   string `json:"outcome"`
	Transport string `json:"transport"`
	Detail    string `json:"detail,omitempty"`
}

// Pairer starts a prompt on a selected target. Only the session that opened
// the prompt can accept the code or cancel it.
type Pairer interface {
	BeginPairing(context.Context) (PairingSession, error)
}

type PairingSession interface {
	// Complete consumes and clears the code. Only the transport's credential
	// store receives the resulting certificate.
	Complete(context.Context, []byte) (PairResult, error)
	Close() error
}

type Frame struct {
	Revision  string    `json:"-"` // Opaque session and display geometry for input, when required.
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Scale     float64   `json:"scale"`
	Timestamp time.Time `json:"timestamp"`
	MediaType string    `json:"media_type"`
	Bytes     []byte    `json:"-"`
}

// Observer is an optional visual modality. Strategies without a screen do not
// implement it and must declare CapScreenshot unavailable with a reason.
type Observer interface {
	Observe(context.Context) (Frame, error)
}

// CaptureDescriber probes just the modality required for a simple capture.
// Strategies without this optimization retain the full Describe preflight.
type CaptureDescriber interface {
	DescribeCapture(context.Context, string) (Declaration, error)
}

// InputActuator is an optional input modality. It is intentionally separate
// from the strategy floor so property-only and sensor-only devices are valid.
type InputActuator interface {
	Actuate(context.Context, Actuation) error
}

// ControllerState replaces the complete controller state. Buttons may be
// held simultaneously; axes are normalized to [-1, 1]. An empty state releases
// every button and returns every axis to neutral.
type ControllerState struct {
	Buttons []string         `json:"buttons,omitempty"`
	Axes    []ControllerAxis `json:"axes,omitempty"`
}

type ControllerAxis struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// ControllerProfile publishes adapter-specific controls before actuation.
// Button aliases map caller labels to one canonical transport button; axes
// declare their accepted range. An absent axis is unsupported, not inferred.
type ControllerProfile struct {
	Buttons                []ControllerButtonProfile `json:"buttons,omitempty"`
	Axes                   []ControllerAxisProfile   `json:"axes,omitempty"`
	SimultaneousButtons    bool                      `json:"simultaneous_buttons"`
	MaxSimultaneousButtons int                       `json:"max_simultaneous_buttons,omitempty"`
}

type ControllerButtonProfile struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
}

type ControllerAxisProfile struct {
	Name    string  `json:"name"`
	Minimum float64 `json:"minimum"`
	Maximum float64 `json:"maximum"`
}

// ControllerProfileProvider lets a stateful strategy publish its exact
// supported controls to clients and lets the owner reject unsupported state
// before dispatch.
type ControllerProfileProvider interface {
	ControllerProfile() ControllerProfile
}

// StatefulController must treat every call as a complete state replacement.
// Calling SetControllerState with an empty state must be idempotent.
type StatefulController interface {
	SetControllerState(context.Context, ControllerState) error
}

// ControllerDisconnectWatcher is optional. Wait returns when the transport
// disconnects; implementations must honor context cancellation.
type ControllerDisconnectWatcher interface {
	WaitControllerDisconnect(context.Context) error
}

// DeviceRestarter requests one restart of the exact bound device. Acceptance
// does not prove that a boot completed; reconnect and inspect independently.
type DeviceRestarter interface {
	RestartDevice(context.Context) error
}

// AppLifecycleRequest is the typed lifecycle boundary. Package is the only
// identity accepted by the built-in mobile lifecycle adapters; Executable is
// reserved for adapters that provide their own allowlist and must never be
// interpreted as a shell command.
type AppLifecycleRequest struct {
	Operation     string   `json:"operation"`
	Package       string   `json:"package,omitempty"`
	Executable    string   `json:"executable,omitempty"`
	Arguments     []string `json:"arguments,omitempty"`
	Permission    string   `json:"permission,omitempty"`
	Value         string   `json:"value,omitempty"`
	ExpectedValue string   `json:"expected_value,omitempty"`
}

type AppLifecycleResult struct {
	Operation string `json:"operation"`
	Package   string `json:"package,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	// Installed is the verified package-presence result for a package-state
	// query. Status reports whether the operation itself succeeded; Installed
	// reports the live on-device fact.
	Installed                bool          `json:"installed"`
	Version                  string        `json:"version,omitempty"`
	VersionCode              int64         `json:"version_code,omitempty"`
	SigningCertificateSHA256 string        `json:"signing_certificate_sha256,omitempty"`
	InstalledBaseAPKSHA256   string        `json:"installed_base_apk_sha256,omitempty"`
	NetworkState             *NetworkState `json:"network_state,omitempty"`
	// Outcome separates a command acknowledgement from a live foreground
	// observation. Neither proves a rendered frame or application readiness.
	Outcome                string            `json:"outcome,omitempty"`
	ForegroundPackage      string            `json:"foreground_package,omitempty"`
	ObservedAt             time.Time         `json:"observed_at,omitempty"`
	Diagnostic             string            `json:"diagnostic,omitempty"`
	HomeComponent          string            `json:"home_component,omitempty"`
	PreviousHomeComponent  string            `json:"previous_home_component,omitempty"`
	AndroidUser            string            `json:"android_user,omitempty"`
	HomeCandidates         []HomeCandidate   `json:"home_candidates,omitempty"`
	HomeRoleHolders        *[]string         `json:"home_role_holders,omitempty"`
	HomeUnavailable        map[string]string `json:"home_unavailable,omitempty"`
	EnabledSetting         string            `json:"enabled_setting,omitempty"`
	PreviousEnabledSetting string            `json:"previous_enabled_setting,omitempty"`
	ServiceComponent       string            `json:"service_component,omitempty"`
	ServiceConfigured      *bool             `json:"service_configured,omitempty"`
	ServiceEnabled         *bool             `json:"service_enabled,omitempty"`
	ServiceBound           *bool             `json:"service_bound,omitempty"`
	ServiceCrashed         *bool             `json:"service_crashed,omitempty"`
	ServiceBinding         *bool             `json:"service_binding,omitempty"`
	UIAutomationActive     *bool             `json:"ui_automation_active,omitempty"`
	ResumedActivity        string            `json:"resumed_activity,omitempty"`
	ResumedActivitySource  string            `json:"resumed_activity_source,omitempty"`
	FocusedWindowActivity  string            `json:"focused_window_activity,omitempty"`
	BootCount              string            `json:"boot_count,omitempty"`
	UptimeSeconds          *float64          `json:"uptime_seconds,omitempty"`
	ProcessExits           []ProcessExit     `json:"process_exits,omitempty"`
	ApplicationStatus      map[string]string `json:"application_status,omitempty"`
	Performance            *AppPerformance   `json:"performance,omitempty"`
}

// NetworkState is a read-only snapshot of the radio settings that the
// Android network verb changes. Unknown fields remain nil so callers can fail
// closed before starting a connectivity-perturbation journey.
type NetworkState struct {
	WifiEnabled         *bool `json:"wifi_enabled,omitempty"`
	MobileDataEnabled   *bool `json:"mobile_data_enabled,omitempty"`
	AirplaneModeEnabled *bool `json:"airplane_mode_enabled,omitempty"`
}

// AppPerformance is a point-in-time diagnostic, not a claim about physical
// output. Surface statistics describe the recent Android presentation ring.
type AppPerformance struct {
	GraphicsFrames  *int64   `json:"graphics_frames,omitempty"`
	JankyFrames     *int64   `json:"janky_frames,omitempty"`
	MissedVsync     *int64   `json:"missed_vsync,omitempty"`
	GraphicsSinceNS *int64   `json:"graphics_since_ns,omitempty"`
	SurfaceFrames   int      `json:"surface_frames,omitempty"`
	SurfaceWindowMS float64  `json:"surface_window_ms,omitempty"`
	SurfaceAgeMS    *float64 `json:"surface_age_ms,omitempty"`
	SurfaceFPS      *float64 `json:"surface_fps,omitempty"`
	SlowIntervals   int      `json:"slow_intervals,omitempty"`
	SurfaceP95MS    *float64 `json:"surface_p95_ms,omitempty"`
	SurfaceReason   string   `json:"surface_reason,omitempty"`
}

type ProcessExit struct {
	Process    string `json:"process"`
	ReasonCode int    `json:"reason_code"`
	Reason     string `json:"reason"`
	Timestamp  string `json:"timestamp,omitempty"`
}

type HomeCandidate struct {
	Component      string `json:"component"`
	Priority       *int   `json:"priority,omitempty"`
	EnabledSetting *int   `json:"enabled_setting,omitempty"`
}

func (r AppLifecycleResult) MarshalJSON() ([]byte, error) {
	type alias AppLifecycleResult
	var installed *bool
	if r.Operation == "package-state" || r.Operation == "package-signing-state" {
		value := r.Installed
		installed = &value
	}
	var observedAt *time.Time
	if !r.ObservedAt.IsZero() {
		value := r.ObservedAt
		observedAt = &value
	}
	// Absence of a package-state query is unknown, not installed=false.
	return json.Marshal(struct {
		alias
		Installed  *bool      `json:"installed,omitempty"`
		ObservedAt *time.Time `json:"observed_at,omitempty"`
	}{alias: alias(r), Installed: installed, ObservedAt: observedAt})
}

// AppLifecycle is optional. A strategy must implement the interface before a
// lifecycle operation is admitted; a capability declaration alone is not an
// executable permission.
type AppLifecycle interface {
	AppLifecycle(context.Context, AppLifecycleRequest) (AppLifecycleResult, error)
}

// Device is a discovered target. Its identity is separate from the strategy
// implementation so reconnects do not reattribute audit history.
type Device struct {
	ID     string
	Name   string
	Serial string
	// Endpoint is the current transport address (for example an mDNS wireless
	// ADB endpoint). It is mutable and is never part of durable identity.
	Endpoint   string
	Model      string
	OSVersion  string
	StrategyID string
	Transport  string
	// Kind classifies the target ("emulator", "physical", "desktop") so the
	// control plane never has to branch on a strategy id. An adapter that
	// enumerates non-serial-classifiable targets sets it; an empty value falls
	// back to the Android serial heuristic.
	Kind string
	// DeviceClass is the declared target class (phone, tablet, tv, speaker,
	// desktop, simulator, appliance) when the adapter can establish it.
	DeviceClass  string
	Health       string
	HealthReason string
	ObservedAt   time.Time
	// IdentityKey is the durable reconciliation key. Serial remains populated
	// for compatibility with existing adapters and is the preferred identity
	// evidence when present.
	IdentityKey string `json:"identity_key,omitempty"`
	// IdentityKind identifies the hardware-grade claim represented by
	// IdentityKey. It is deliberately not inferred from an address or name.
	IdentityKind string            `json:"identity_kind,omitempty"`
	Transports   []DeviceTransport `json:"transports,omitempty"`
}

// DeviceTransport describes one independently reachable path to a device.
// Capability profiles belong here because the same device can expose a
// different operation set through each transport.
type DeviceTransport struct {
	// CastPeerSHA256 identifies the receiver signing key across ephemeral
	// TLS certificate rotations and network changes. Public digest only.
	CastPeerSHA256 string `json:"cast_peer_sha256,omitempty"`
	StrategyID     string `json:"strategy_id"`
	Name           string `json:"name"`
	Role           string `json:"role,omitempty"`
	// TransportKind and DeviceClass are declared topology persisted with the
	// transport so routing/presentation does not have to re-derive them.
	TransportKind string                `json:"transport_kind,omitempty"`
	DeviceClass   string                `json:"device_class,omitempty"`
	Endpoint      string                `json:"endpoint,omitempty"`
	Health        string                `json:"health"`
	HealthReason  string                `json:"health_reason,omitempty"`
	Capabilities  map[string]Capability `json:"capabilities"`
	// Operations are semantic operations this transport explicitly supports.
	// They let higher-level programs select a transport by declared behavior
	// instead of knowing a concrete strategy or device class.
	Operations []string `json:"operations,omitempty"`
	// LiveCapture declares the live workspace channels this transport's bound
	// adapter implements (for example "frame-stream" or "h264-stream"), so a
	// remote surface offers only channels the node can actually serve.
	LiveCapture []string             `json:"live_capture,omitempty"`
	Endpoints   []string             `json:"endpoints,omitempty"`
	Properties  []PropertyDescriptor `json:"properties,omitempty"`
	// ObservedAt is a pointer so an unobserved transport omits the field rather
	// than publishing the zero time, which a freshness check would read as a
	// very old but real observation.
	ObservedAt *time.Time `json:"observed_at,omitempty"`
}

// Enumerator is optional so non-enumerating strategies remain compatible.
type Enumerator interface {
	Enumerate(context.Context) ([]Device, error)
}

// SemanticResolver is the deterministic view-hierarchy seam. Adapters own
// transport-specific tree capture, but the flow executor owns rung ordering,
// anchor fallback, and evidence. Bounds are normalized to the observed frame.
type SemanticResolver interface {
	ResolveSemantic(context.Context, string) (SemanticResult, error)
}

// SemanticObserver returns a bounded snapshot of available accessibility nodes.
// Snapshot contents are device data and are not durable action selectors.
type SemanticObserver interface {
	ObserveSemantics(context.Context) (SemanticSnapshot, error)
}

// SemanticRefActuator activates one opaque provider reference from a current
// semantic snapshot without coordinates. The reference is validated by the
// adapter and expires with the observed page or application state.
type SemanticRefActuator interface {
	ActuateSemanticRef(context.Context, string) error
}

// ControlBatch lets a strategy hold one exclusive control turn across the
// steps of an agent-session batch. The returned context carries the held turn
// for adapter operations, and release must be called once the batch ends.
// Strategies without this interface keep per-operation claims.
type ControlBatch interface {
	BeginControlBatch(context.Context) (context.Context, func(), error)
}

type SemanticElement struct {
	ResourceID   string `json:"resource_id,omitempty"`
	Text         string `json:"text,omitempty"`
	Description  string `json:"description,omitempty"`
	Class        string `json:"class,omitempty"`
	Bounds       [4]int `json:"bounds"`
	Clickable    bool   `json:"clickable"`
	Focusable    bool   `json:"focusable"`
	Focused      bool   `json:"focused"`
	Selected     *bool  `json:"selected,omitempty"`
	Checked      *bool  `json:"checked,omitempty"`
	Scrollable   bool   `json:"scrollable"`
	Enabled      bool   `json:"enabled"`
	Editable     bool   `json:"editable"`
	TextRedacted bool   `json:"text_redacted,omitempty"`
	// Ref is an opaque, provider-scoped element reference when the observation
	// source supports reference-based activation (for example a browser
	// accessibility tree). Coordinates may be absent for reference-only
	// elements; the reference expires with the observed page state.
	Ref string `json:"ref,omitempty"`
}

type SemanticSnapshot struct {
	Elements    []SemanticElement `json:"elements"`
	Truncated   bool              `json:"truncated"`
	ObservedAt  time.Time         `json:"observed_at"`
	Source      string            `json:"source,omitempty"`
	FreshnessMS int64             `json:"freshness_ms,omitempty"`
}

// WebViewController performs the device operations for a single grant.
// Preparation never exposes a socket. The owner journals the exact endpoint
// before activation and detaches once, including on renderer discovery failure.
type WebViewController interface {
	Strategy
	WebViewForwardInspector
	WebViewDetacher
	PrepareWebViewAttach(context.Context, string) (WebViewEndpoint, error)
	ActivateWebViewAttach(context.Context, WebViewEndpoint) (WebViewEndpoint, error)
}

// WebViewValidator checks the currently visible app, forward and exact renderer.
type WebViewValidator interface {
	ValidateWebView(context.Context, WebViewEndpoint) error
}

// WebViewDetacher releases the exact forward created for an attachment.
type WebViewDetacher interface {
	DetachWebView(context.Context, WebViewEndpoint) error
}

// WebViewForwardInspector performs a read-only check used to reconcile a
// journal left at the activation boundary after a process restart.
type WebViewForwardInspector interface {
	InspectWebViewForward(context.Context, WebViewEndpoint) (WebViewForwardInspection, error)
}

type WebViewForwardInspection string

const (
	WebViewForwardAbsent  WebViewForwardInspection = "absent"
	WebViewForwardMatches WebViewForwardInspection = "matches"
	WebViewForwardReused  WebViewForwardInspection = "reused"
)

const (
	WebViewStageRequestValidation = "request_validation"
	WebViewStageProcessLookup     = "process_lookup"
	WebViewStageSocketTableRead   = "socket_table_read"
	WebViewStageSocketDiscovery   = "socket_discovery"
	WebViewStagePortForward       = "port_forward"
	WebViewStageForwardPreflight  = "forward_preflight"
	WebViewStageForwardReadback   = "forward_readback"
	WebViewStageRendererDiscovery = "renderer_discovery"
	WebViewStageRendererIdentity  = "renderer_identity"
)

// WebViewAttachFailure carries a bounded owner-defined stage across strategy
// boundaries without requiring callers to parse adapter error text.
type WebViewAttachFailure struct {
	Stage string
	Err   error
}

func (e *WebViewAttachFailure) Error() string {
	if e == nil || e.Err == nil {
		return "WebView attach failed"
	}
	return e.Err.Error()
}

func (e *WebViewAttachFailure) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type WebViewEndpoint struct {
	AttachmentID string `json:"attachment_id,omitempty"`
	Package      string `json:"package"`
	Socket       string `json:"socket"`
	CDPEndpoint  string `json:"cdp_endpoint"`
	RendererID   string `json:"renderer_id"`
	RendererURL  string `json:"renderer_url"`
	Transport    string `json:"transport"`
}

type SemanticResult struct {
	Bounds     []float64 `json:"bounds"`
	Confidence float64   `json:"confidence"`
}

// WirelessDebuggingState distinguishes Android's paired Wi-Fi debugging from
// legacy ADB-over-TCP. Nil values mean that mode could not be determined.
type WirelessDebuggingState struct {
	NativeSupported  *bool  `json:"native_supported,omitempty"`
	NativeEnabled    *bool  `json:"native_enabled,omitempty"`
	LegacyTCPEnabled *bool  `json:"legacy_tcp_enabled,omitempty"`
	LegacyTCPPort    int    `json:"legacy_tcp_port,omitempty"`
	Transport        string `json:"transport,omitempty"`
}

// WirelessDebuggingController changes Android's native paired Wi-Fi debugging
// setting. Implementations must verify the observed state after a change.
type WirelessDebuggingController interface {
	SetWirelessDebugging(context.Context, bool) error
}

// A mobile boolean or number is published only when its producer observed it.
// The idiomatic spelling of "unknown vs false vs zero" is a pointer field with
// omitempty: a nil AutoRotate is unavailable, while a non-nil false is a real
// observation. This replaces an earlier Known-flag plus hand-written
// MarshalJSON, which re-implemented the same rule in two ways.
type DeviceState struct {
	ForegroundPackage string `json:"foreground_package,omitempty"`
	ScreenState       string `json:"screen_state,omitempty"`
	LockState         string `json:"lock_state,omitempty"`
	DreamState        string `json:"dream_state,omitempty"`
	DreamComponent    string `json:"dream_component,omitempty"`
	Orientation       string `json:"orientation,omitempty"`
	AutoRotate        *bool  `json:"auto_rotate,omitempty"`
	// RotationSettings retains raw adapter settings for exact cleanup. Missing
	// entries are unknown; the literal "null" represents an absent Android key.
	// This private snapshot must never become an API or evidence payload.
	RotationSettings  map[string]string        `json:"-"`
	BatteryLevel      *int                     `json:"battery_level,omitempty"`
	Charging          *bool                    `json:"charging,omitempty"`
	ThermalStatus     string                   `json:"thermal_status,omitempty"`
	DisplayWidth      int                      `json:"display_width,omitempty"`
	DisplayHeight     int                      `json:"display_height,omitempty"`
	DisplayDensity    int                      `json:"display_density,omitempty"`
	WirelessDebugging *WirelessDebuggingState  `json:"wireless_debugging,omitempty"`
	Unavailable       map[string]string        `json:"unavailable,omitempty"`
	Properties        map[string]PropertyValue `json:"properties,omitempty"`
	Conflicts         map[string]string        `json:"conflicts,omitempty"`
}

type PropertyValue struct {
	Value           any    `json:"value,omitempty"`
	Status          string `json:"status"`
	Reason          string `json:"reason,omitempty"`
	Transport       string `json:"transport,omitempty"`
	SourceTransport string `json:"source_transport,omitempty"`
	StateDomain     string `json:"state_domain,omitempty"`
	// ObservedAt is a pointer so an unobserved value omits the field rather than
	// publishing the zero time. An explicit zero or false Value is a real
	// observation and survives; only a missing observation is unavailable.
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	Confidence float64    `json:"confidence,omitempty"`
}

// ScreenStateReader is an optional narrow observation contract for transports
// that can sample display power and lock state without running the broader
// ReadState diagnostics. Screen verification prefers it when available.
type ScreenStateReader interface {
	ReadScreenState(context.Context) (DeviceState, error)
}

type StateReader interface {
	ReadState(context.Context) (DeviceState, error)
}

// AgentStateReader reports only the bounded fields needed to plan and verify
// an active device-control turn. Diagnostic callers must continue using
// StateReader so specialized fields remain available.
type AgentStateReader interface {
	ReadAgentState(context.Context) (DeviceState, error)
}

const (
	AgentStateFieldForegroundPackage = "foreground_package"
	AgentStateFieldScreenState       = "screen_state"
	AgentStateFieldDisplayMetrics    = "display_metrics"
	AgentStateFieldOrientation       = "orientation"
	AgentStateFieldDreamState        = "dream_state"
	AgentStateFieldLockState         = "lock_state"
)

// AgentStateFieldsReader is an optional narrower hot-path contract. It lets
// an agent request only the fields needed for a typed terminal or direct route
// while diagnostic StateReader callers retain the full observation.
type AgentStateFieldsReader interface {
	ReadAgentStateFields(context.Context, []string) (DeviceState, error)
}

// ScreenController changes the display's requested state without toggling it.
// StateReader is separately required to verify the result.
type ScreenController interface {
	SetScreenState(context.Context, string) error
}

// KeyguardDismisser requests dismissal without supplying credentials. The
// caller must verify the lock state and may not infer that a secure lock opened.
type KeyguardDismisser interface {
	DismissKeyguard(context.Context) error
}

// ApplicationLogReader returns a bounded snapshot for one exact application.
// It does not claim to capture console messages or network requests generally.
type ApplicationLogReader interface {
	ReadApplicationLogs(context.Context, string) ([]byte, error)
}

// HomeNavigator requests the device's normal Home action. Verification of the
// resulting foreground remains separate because user-defined overrides exist.
type HomeNavigator interface {
	GoHome(context.Context) error
}

type VoiceInspection struct {
	MicrophoneFeature                             *bool
	AssistantRoleHolders                          []string
	AssistantComponent, VoiceInteractionComponent *string
	VoiceInteractionServices, PolicyInputTypes    []string
	Unavailable                                   map[string]string
}

type DeviceInspection struct {
	Voice                                                *VoiceInspection
	VideoEncoders                                        []VideoEncoder
	ObservedAt                                           time.Time
	ABIs                                                 []string
	MemoryTotalBytes, DataTotalBytes, DataAvailableBytes *uint64
	WebViewPackage, WebViewVersion, HomeComponent        string
	LowRAM                                               *bool
	Unavailable                                          map[string]string
}

// SystemInventory contains bounded, parsed Android system facts. It excludes
// raw command output and caps installed package identifiers at the adapter.
type SystemInventory struct {
	ObservedAt                             time.Time
	CPULogicalCores                        uint32
	Load1, Load5, Load15                   *float64
	MemoryTotalBytes, MemoryAvailableBytes *uint64
	DataTotalBytes, DataAvailableBytes     *uint64
	InstalledPackages                      []string
	PackagesTruncated                      bool
	Unavailable                            map[string]string
}

type SystemInventoryInspector interface {
	InspectSystemInventory(context.Context) (SystemInventory, error)
}

type VideoEncoder struct {
	MIMEType, Name                    string
	SoftwareOnly, HardwareAccelerated *bool
}

type Inspector interface {
	Inspect(context.Context) (DeviceInspection, error)
}

// StateObserver runs until ctx is cancelled and publishes one event for each
// changed attribute. It is the producer-side contract for world-originated
// state changes; polling is a declared fallback for transports without push.
type StateObserver interface {
	ObserveState(context.Context, StateChangeSink) error
}

// ConformanceTarget lets a transport provide a deterministic, non-network
// fixture for structural verification. Implementations must avoid reading
// private content or dispatching device input; live paths continue to use the
// real scoped adapter.
type ConformanceTarget interface {
	ConformanceTarget() Strategy
}

// UnlockRequest is deliberately not serializable. Secret is populated only
// after the credential authority resolves a profile reference and is consumed
// synchronously by the strategy adapter. Adapters must never place it in
// command arguments, logs, audit records, or evidence.
type UnlockRequest struct {
	Method       string
	Secret       []byte
	MaxAttempts  int
	AttemptLimit time.Duration
	Settle       time.Duration
}

type UnlockResult struct {
	Outcome  string `json:"outcome"`
	Attempts int    `json:"attempts"`
	Detail   string `json:"detail,omitempty"`
}

// UnlockWakeUnverified means the display could not be proven ready and no
// credential input was attempted.
const UnlockWakeUnverified = "wake_unverified"

// Unlocker is the strategy boundary for device authentication. A strategy
// reports transport and postcondition facts; the control service owns profile
// policy, credential resolution, leases, and audit metadata.
type Unlocker interface {
	Unlock(context.Context, UnlockRequest) (UnlockResult, error)
}

type StateRestorer interface {
	RestoreState(context.Context, DeviceState) error
}

// DeviceScoped lets one strategy implementation bind commands to a specific
// physical target when several devices share the same transport adapter.
type DeviceScoped interface {
	ForDevice(serial string) Strategy
}

// WirelessReconnector re-establishes a previously promoted wireless
// transport, including endpoint discovery when Android rotates its wireless
// debugging address or port.
type WirelessReconnector interface {
	ReconnectWireless(context.Context) error
}

type Capability struct {
	Name          string `json:"name"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
	Prerequisite  string `json:"prerequisite,omitempty"`
	NextAction    string `json:"next_action,omitempty"`
	ProbeEvidence string `json:"probe_evidence,omitempty"`
	// StateClass distinguishes persistent values from occurrence-only events.
	// It is optional for existing capabilities and required for new modality
	// declarations by the conformance helpers.
	StateClass string `json:"state_class,omitempty"`
	// InputSteps lists the commands accepted through InputActuator.
	// An interface alone cannot prove touch, key or navigation support.
	InputSteps []string `json:"input_steps,omitempty"`
	// ControllerProfile provides structured button/axis support when this is
	// the controller-state capability. Free-text reasons remain explanatory.
	ControllerProfile *ControllerProfile `json:"controller_profile,omitempty"`
	// KeySupport declares the key vocabulary when this is the input capability.
	// A transport with a restricted key set (such as a TV remote) publishes it
	// here instead of leaving callers to know its protocol. Nil preserves the
	// legacy declaration-only surface for adapters that have not adopted it.
	KeySupport *KeySupport `json:"key_support,omitempty"`
}

// KeySupport is the closed declaration of what keys a transport accepts. Mode
// "exact" lists the normalized Android key names (the KEYCODE_ prefix is
// optional); mode "any" accepts any valid key on the transport's own key path.
type KeySupport struct {
	Mode          string   `json:"mode"`
	Keys          []string `json:"keys,omitempty"`
	AllowsNumeric bool     `json:"allows_numeric,omitempty"`
	Note          string   `json:"note,omitempty"`
}

// AcceptsKey reports whether this input capability accepts the named key. A
// nil KeySupport keeps the legacy behavior (the adapter validates the key at
// execution); an exact declaration refuses an unlisted key before dispatch.
func (c Capability) AcceptsKey(key string) (bool, string) {
	if c.KeySupport == nil {
		return true, ""
	}
	normalized := strings.ToUpper(strings.TrimSpace(key))
	normalized = strings.TrimPrefix(normalized, "KEYCODE_")
	if normalized == "" {
		return false, "key is required"
	}
	switch strings.ToLower(strings.TrimSpace(c.KeySupport.Mode)) {
	case "any":
		return true, ""
	case "exact":
		for _, accepted := range c.KeySupport.Keys {
			if strings.EqualFold(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(accepted)), "KEYCODE_"), normalized) {
				return true, ""
			}
		}
		if c.KeySupport.AllowsNumeric {
			if _, err := strconv.ParseUint(normalized, 10, 32); err == nil {
				return true, ""
			}
		}
		reason := "key " + normalized + " is not accepted by this transport"
		if note := strings.TrimSpace(c.KeySupport.Note); note != "" {
			reason += ": " + note
		}
		return false, reason
	default:
		return false, "transport declares an invalid key support mode"
	}
}

const (
	StateBearing = "state-bearing"
	EventBearing = "event-bearing"
)

type PropertyDescriptor struct {
	Name        string   `json:"name"`
	ValueType   string   `json:"value_type"`
	Writable    bool     `json:"writable"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
	Enumeration []string `json:"enumeration,omitempty"`
	StateClass  string   `json:"state_class,omitempty"`
	// StateDomain identifies what a property measures, for example
	// receiver_volume or physical_output. A generic property name such as
	// volume is not sufficient to establish physical meaning.
	StateDomain string `json:"state_domain,omitempty"`
}

type PropertySet struct {
	Name        string `json:"name"`
	Value       any    `json:"value"`
	CausationID string `json:"causation_id,omitempty"`
}

type PropertyActuator interface {
	GetProperty(context.Context, string) (any, error)
	SetProperty(context.Context, PropertySet) error
}

// PropertyReader reads one declared property without write authority. A live
// property follow needs only the read half of PropertyActuator.
type PropertyReader interface {
	GetProperty(context.Context, string) (any, error)
}

type PropertyValidationError struct {
	Descriptor string
	Reason     string
}

func (e *PropertyValidationError) Error() string {
	return fmt.Sprintf("property %q value is invalid: %s", e.Descriptor, e.Reason)
}

func ValidatePropertyValue(descriptor PropertyDescriptor, value any) error {
	if descriptor.Name == "" {
		return &PropertyValidationError{Descriptor: "", Reason: "descriptor name is empty"}
	}
	if !descriptor.Writable {
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: "property is read-only"}
	}
	if len(descriptor.Enumeration) > 0 {
		text := fmt.Sprint(value)
		for _, candidate := range descriptor.Enumeration {
			if text == candidate {
				return nil
			}
		}
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: "value is outside the enumeration"}
	}
	if descriptor.Minimum == nil && descriptor.Maximum == nil {
		return nil
	}
	valueOf := reflect.ValueOf(value)
	if !valueOf.IsValid() || !valueOf.Type().ConvertibleTo(reflect.TypeOf(float64(0))) {
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: "value is not numeric"}
	}
	number := valueOf.Convert(reflect.TypeOf(float64(0))).Float()
	if descriptor.Minimum != nil && number < *descriptor.Minimum {
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: fmt.Sprintf("value is below minimum %v", *descriptor.Minimum)}
	}
	if descriptor.Maximum != nil && number > *descriptor.Maximum {
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: fmt.Sprintf("value is above maximum %v", *descriptor.Maximum)}
	}
	return nil
}

// ValidateObservedPropertyValue checks a value returned by a transport. It
// intentionally does not require Writable: read-only receiver state is valid
// state and must not be reported as unavailable merely because operators
// cannot set it.
func ValidateObservedPropertyValue(descriptor PropertyDescriptor, value any) error {
	if descriptor.Name == "" {
		return &PropertyValidationError{Descriptor: "", Reason: "descriptor name is empty"}
	}
	if len(descriptor.Enumeration) > 0 {
		text := fmt.Sprint(value)
		for _, candidate := range descriptor.Enumeration {
			if text == candidate {
				return nil
			}
		}
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: "value is outside the enumeration"}
	}
	if descriptor.ValueType != "" && !observedTypeMatches(descriptor.ValueType, value) {
		return &PropertyValidationError{Descriptor: descriptor.Name, Reason: "value does not match declared type " + descriptor.ValueType}
	}
	if descriptor.Minimum != nil || descriptor.Maximum != nil {
		valueOf := reflect.ValueOf(value)
		if !valueOf.IsValid() || !valueOf.Type().ConvertibleTo(reflect.TypeOf(float64(0))) {
			return &PropertyValidationError{Descriptor: descriptor.Name, Reason: "value is not numeric"}
		}
		number := valueOf.Convert(reflect.TypeOf(float64(0))).Float()
		if descriptor.Minimum != nil && number < *descriptor.Minimum {
			return &PropertyValidationError{Descriptor: descriptor.Name, Reason: fmt.Sprintf("value is below minimum %v", *descriptor.Minimum)}
		}
		if descriptor.Maximum != nil && number > *descriptor.Maximum {
			return &PropertyValidationError{Descriptor: descriptor.Name, Reason: fmt.Sprintf("value is above maximum %v", *descriptor.Maximum)}
		}
	}
	return nil
}

func observedTypeMatches(valueType string, value any) bool {
	switch strings.ToLower(strings.TrimSpace(valueType)) {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean", "bool":
		_, ok := value.(bool)
		return ok
	case "number", "float", "float64":
		kind := reflect.ValueOf(value)
		return kind.IsValid() && kind.Type().ConvertibleTo(reflect.TypeOf(float64(0)))
	case "integer", "int":
		kind := reflect.ValueOf(value)
		return kind.IsValid() && kind.Kind() >= reflect.Int && kind.Kind() <= reflect.Int64
	default:
		return true
	}
}

// TimePtr returns nil for the zero time and a pointer otherwise. It exists for
// the optional observation-time fields on the wire contract: a zero time must
// be omitted, not published, because a freshness check would read it as a very
// old but real observation. Use it wherever an observation time may be unset.
func TimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

type SensorReading struct {
	Name       string     `json:"name"`
	Value      any        `json:"value"`
	Unit       string     `json:"unit,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	StateClass string     `json:"state_class,omitempty"`
}

type SensorReader interface {
	ReadSensors(context.Context) ([]SensorReading, error)
}

type MediaCommand struct {
	Action      string `json:"action"`
	Value       any    `json:"value,omitempty"`
	CausationID string `json:"causation_id,omitempty"`
}

type MediaController interface {
	ControlMedia(context.Context, MediaCommand) error
}

type Declaration struct {
	DeviceID     string                `json:"device_id,omitempty"`
	Transport    string                `json:"transport,omitempty"`
	StrategyID   string                `json:"strategy_id"`
	Description  string                `json:"description"`
	Reason       string                `json:"reason,omitempty"`
	Status       string                `json:"status"`
	Capabilities map[string]Capability `json:"capabilities"`
	// Operations are transport-neutral semantic operations advertised by the
	// strategy. They are optional so existing strategies can adopt them
	// incrementally.
	Operations []string `json:"operations,omitempty"`
	Tiers      []string `json:"tiers"`
	// Substrates are the execution substrates that can host this adapter, by
	// canonical placement.SubstrateKind value (for example "macos-host" for a
	// CoreSimulator host). They are a requirement the resolver matches against
	// a fleet inventory, not a probe result: Substrate A or B means either can
	// host it. This is the only host-capability declaration; an empty list
	// defaults to the native substrate.
	Substrates          []string             `json:"substrates,omitempty"`
	NextActions         []string             `json:"next_actions,omitempty"`
	Promotable          bool                 `json:"promotable"`
	EvidenceClass       string               `json:"evidence_class"`
	MinimumUsefulFPS    float64              `json:"minimum_useful_fps"`
	Properties          []PropertyDescriptor `json:"properties,omitempty"`
	ObservationMode     string               `json:"observation_mode,omitempty"`
	ObservationInterval time.Duration        `json:"observation_interval,omitempty"`
	StateObservation    StateObservation     `json:"state_observation,omitempty"`
}

type StateObservation struct {
	Mode     string        `json:"mode,omitempty"`
	Interval time.Duration `json:"interval,omitempty"`
}

// An adapter that branches on the local host operating system takes the value
// as configuration (its Config.HostOS, sourced once from the shared
// substrate.HostOS machine fact) rather than reading a package global. Host
// capability is declared as substrates, never as an OS list.

type Strategy interface {
	ID() string
	Describe(context.Context) (Declaration, error)
}

// DescribeInventory never requests an active capability probe when the
// adapter separates discovery from observation. Use Describe or a modality
// specific preflight inside the operation that needs active evidence.
func DescribeInventory(ctx context.Context, adapter Strategy) (Declaration, error) {
	if passive, ok := adapter.(interface {
		DescribeInventory(context.Context) (Declaration, error)
	}); ok {
		return passive.DescribeInventory(ctx)
	}
	return adapter.Describe(ctx)
}

var (
	ErrUnavailable = errors.New("strategy unavailable")
	ErrUnsupported = errors.New("strategy capability unsupported")
)

type AvailabilityError struct {
	Reason     string
	NextAction string
}

// EvidenceUnavailableError means the requested observation could not be
// established; it does not assert that the observed event did not occur.
type EvidenceUnavailableError struct{ Reason string }

func (e *EvidenceUnavailableError) Error() string { return e.Reason }

type UnsupportedCapabilityError struct {
	Capability string
	Operation  string
}

func (e *UnsupportedCapabilityError) Error() string {
	if e.Operation == "" {
		return fmt.Sprintf("strategy capability %q is unsupported", e.Capability)
	}
	return fmt.Sprintf("operation %q requires unsupported capability %q", e.Operation, e.Capability)
}

func (e *AvailabilityError) Error() string { return e.Reason }

func Tiers(d Declaration) []string {
	if d.Status != StatusAvailable {
		return []string{}
	}
	available := func(name string) bool { return d.Capabilities[name].Status == StatusAvailable }
	tiers := []string{"floor"}
	if available(CapProperty) {
		tiers = append(tiers, "property")
	}
	if available(CapSensor) {
		tiers = append(tiers, "sensor")
	}
	if available(CapMedia) {
		tiers = append(tiers, "media")
	}
	if available(CapSemanticTree) {
		tiers = append(tiers, "semantic")
	}
	if available(CapScreenshot) && available(CapInput) {
		tiers = append(tiers, "observer")
	}
	if available(CapAppLifecycle) && available(CapPermissions) && available(CapSemanticTree) {
		tiers = append(tiers, "full")
	}
	return tiers
}

// ReverseTCPForwarder creates an ephemeral device-loopback to host-loopback
// TCP route. The returned cleanup reconciles partial setup and verifies removal.
// Its caller must retain the device lease until cleanup has completed.
type ReverseTCPForwarder interface {
	OpenReverseTCP(context.Context, int, int) (func(context.Context) error, error)
}

type ReverseTCPRemover interface {
	RemoveReverseTCP(context.Context, int, int) error
}

func (d Declaration) SupportsInputStep(kind string) bool {
	input := d.Capabilities[CapInput]
	return input.Status == StatusAvailable && slices.Contains(input.InputSteps, kind)
}

func (d Declaration) SupportsMediaStep(kind string) bool {
	if d.Capabilities[CapMedia].Status != StatusAvailable {
		return false
	}
	action, ok := strings.CutPrefix(kind, "media-")
	if !ok {
		return false
	}
	if action == "volume" && (slices.Contains(d.Operations, "volume-set") || slices.Contains(d.Operations, "volume-up") && slices.Contains(d.Operations, "volume-down")) {
		return true
	}
	return slices.Contains(d.Operations, action)
}
