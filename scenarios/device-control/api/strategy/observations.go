package strategy

import (
	"strings"
)

// Observation modality identifiers. Each names one way to read a target. They
// are the observation twins of the NativeOperation step kinds: a stable
// vocabulary a caller selects by name instead of hardcoding a transport or a
// capture kind. The catalog that follows is the single source of truth for the
// modality list, its gating capability, its executor interface, its acquisition
// shape and the exact CLI verb or endpoint that acquires it.
const (
	ModalitySemantics   = "semantics"
	ModalityState       = "state"
	ModalityScreenshot  = "screenshot"
	ModalityRecording   = "recording"
	ModalityLogs        = "logs"
	ModalityConsole     = "console"
	ModalityNetwork     = "network"
	ModalityProperty    = "property"
	ModalitySensor      = "sensor"
	ModalityPerformance = "performance"
)

// Observation acquisition shapes. A snapshot is one bounded read; a stream is a
// continuous channel an agent follows.
const (
	ObservationSnapshot = "snapshot"
	ObservationStream   = "stream"
)

// observation declares one modality in the catalog. It is deliberately data:
// the gating capability, the executor interface, the acquisition shape and the
// honest requirement live here, so the capture owner, the reference generator
// and any query can read one table instead of each re-encoding a switch over
// modality names. The unexported fields carry the executable checks that need an
// adapter; ObservationCatalog returns the exported ObservationView projection.
type observation struct {
	Modality string
	// Capability is the primary capability the modality needs. Empty means the
	// read is capability-free (state), available whenever the transport is.
	Capability string
	// Alternatives are capabilities that satisfy the modality in place of the
	// primary one when any is available (for example native-recording in place of
	// screen-recording).
	Alternatives []string
	// Acquirer is the executor interface(s) the declaration must also implement.
	Acquirer string
	// Supports tests the typed adapter method, not only the capability. A
	// capability declaration alone is never an executable permission.
	Supports func(Strategy) bool
	// StateClass distinguishes a persistent value from an occurrence-only event.
	StateClass string
	// Mode is the acquisition shape: ObservationSnapshot or ObservationStream.
	Mode string
	// FlowStep is the native flow step kind that reads this modality, if any.
	FlowStep string
	// Verb is the CLI acquisition, for example "device-control device semantics".
	Verb string
	// Endpoint is the API path template that acquires it. Empty when only a flow
	// step or a browser surface can read it.
	Endpoint string
	// Method is the HTTP method for Endpoint. Empty defaults to GET.
	Method string
	// Live is true when the modality also has a continuous (follow/SSE) channel.
	Live bool
	// Follow names the CLI acquisition for the live channel when Live is true.
	Follow string
	// Direct is false for a modality with no direct device acquisition. The
	// requirement then names the honest route instead of a transport method.
	Direct bool
	// Capture is true when the low-level capture verb may acquire this modality.
	Capture bool
	// Preparable is true when the acquisition can prepare the screen (wake or
	// home) and may be routed to the device's host node.
	Preparable bool
	// Requirement is the human-readable acquisition requirement. It is the single
	// source of that prose: the reference generator and the capture owner both
	// read it so the documented and the runtime requirement cannot drift.
	Requirement string
}

// observations is the declared modality vocabulary in stable order. It is the
// canonical list conformance, the reference and any catalog read.
var observations = [...]observation{
	{
		Modality: ModalitySemantics, Capability: CapSemanticTree,
		Acquirer: "SemanticObserver or SemanticResolver", Supports: implements[SemanticObserver],
		StateClass: StateBearing, Mode: ObservationSnapshot, FlowStep: "semantic-assert", Live: true,
		Verb: "device-control device semantics", Follow: "device-control device follow <id> --modality semantics", Endpoint: "/api/v1/devices/{id}/semantics",
		Direct: true, Requirement: "`semantic-tree` and `SemanticObserver` or `SemanticResolver`; `device follow --modality semantics` streams changed trees",
	},
	{
		Modality:   ModalityState,
		Acquirer:   "StateReader",
		StateClass: StateBearing, Mode: ObservationSnapshot, FlowStep: "assert-foreground", Live: true,
		Verb: "device-control device state", Follow: "device-control device follow <id> --modality state", Endpoint: "/api/v1/devices/{id}/state",
		Direct: true, Requirement: "an available transport with `StateReader`; `device watch` follows changes that the transport pushes",
	},
	{
		Modality: ModalityScreenshot, Capability: CapScreenshot,
		Acquirer: "Observer", Supports: implements[Observer],
		StateClass: StateBearing, Mode: ObservationSnapshot, FlowStep: "observe",
		Verb: "device-control device screenshot", Endpoint: "/api/v1/devices/{id}/capture",
		Direct: true, Capture: true, Preparable: true, Requirement: "`screenshot` and `Observer`",
	},
	{
		Modality: ModalityRecording, Capability: CapScreenRecording, Alternatives: []string{CapNativeRecording},
		Acquirer: "SessionRecorder", Supports: implements[SessionRecorder],
		StateClass: EventBearing, Mode: ObservationSnapshot, FlowStep: "recording-start",
		Verb: "device-control device record", Endpoint: "/api/v1/devices/{id}/capture",
		Direct: true, Capture: true, Preparable: true, Requirement: "`screen-recording` or `native-recording`, and `SessionRecorder`",
	},
	{
		Modality: ModalityLogs, Capability: CapDeviceLogs,
		Acquirer: "ApplicationLogReader", Supports: implements[ApplicationLogReader],
		StateClass: EventBearing, Mode: ObservationSnapshot, FlowStep: "device-logs", Live: true,
		Verb: "device-control device capture --kind logs", Follow: "device-control device follow <id> --modality logs --package <pkg>",
		Endpoint: "/api/v1/devices/{id}/capture",
		Direct:   true, Capture: true, Requirement: "`device-logs` and `ApplicationLogReader`, plus an exact package; `device follow --modality logs --package <pkg>` polls the bounded application log",
	},
	{
		Modality:   ModalityConsole,
		Acquirer:   "a CDP session (an attached debug-enabled WebView, or a browser started with remote debugging)",
		StateClass: EventBearing, Mode: ObservationStream, Live: true,
		Verb: "device-control browser events", Follow: "device-control device follow <id> --modality console [--cdp <loopback ws-url>]",
		Endpoint: "/api/v1/devices/{id}/stream", Method: "GET", Direct: false, Capture: true,
		Requirement: "An attached debug-enabled WebView, a managed browser session, a consented selected tab whose Vrooli Chrome extension is 1.9 or later, or a browser started with remote debugging; `browser events <session>` follows a managed session's console, exceptions and browser log read-only through the driver's own CDP session, and relays a selected tab through the extension's lease-scoped debugger attachment, while `device follow --modality console` reads a WebView attachment, a discovered local desktop browser, or an explicit loopback `--cdp` endpoint",
	},
	{
		Modality:   ModalityNetwork,
		Acquirer:   "a CDP session (an attached debug-enabled WebView, or a browser started with remote debugging)",
		StateClass: EventBearing, Mode: ObservationStream, Live: true,
		Verb: "device-control browser events", Follow: "device-control device follow <id> --modality network [--cdp <loopback ws-url>]",
		Endpoint: "/api/v1/devices/{id}/stream", Method: "GET", Direct: false, Capture: true,
		Requirement: "An attached debug-enabled WebView, a managed browser session, a consented selected tab whose Vrooli Chrome extension is 1.9 or later, or a browser started with remote debugging; `browser events <session>` follows a managed session's requests, responses and load failures read-only through the driver's own CDP session, and relays a selected tab through the extension's lease-scoped debugger attachment, while `device follow --modality network` reads a WebView attachment, a discovered local desktop browser, or an explicit loopback `--cdp` endpoint",
	},
	{
		Modality: ModalityProperty, Capability: CapProperty,
		Acquirer: "PropertyActuator", Supports: implements[PropertyActuator],
		StateClass: StateBearing, Mode: ObservationSnapshot, FlowStep: "property-get", Live: true,
		Verb: "device-control device actuate --property", Follow: "device-control device follow <id> --modality property",
		Endpoint: "/api/v1/devices/{id}/actuate", Method: "POST", Direct: true,
		Requirement: "`property` with access to the named property; `device follow --modality property` polls every declared property",
	},
	{
		Modality: ModalitySensor, Capability: CapSensor,
		Acquirer: "SensorReader", Supports: implements[SensorReader],
		StateClass: EventBearing, Mode: ObservationSnapshot, FlowStep: "sensor-read",
		Direct: true, Requirement: "`sensor` and `SensorReader`",
	},
	{
		Modality: ModalityPerformance, Capability: CapPerformance,
		Acquirer: "PerformanceObserver", Supports: implements[PerformanceObserver],
		StateClass: StateBearing, Mode: ObservationSnapshot,
		Verb: "device-control device performance", Endpoint: "/api/v1/devices/{id}/performance",
		Method: "POST", Direct: true, Requirement: "`performance` and `PerformanceObserver`",
	},
}

// ObservationView is the queryable form of one modality: what it reads, how it
// is acquired, and the exact requirement. It is the machine-readable twin of
// the generated observation reference, so a caller can select a modality and its
// acquisition without parsing documentation or branching on a transport.
type ObservationView struct {
	Modality     string   `json:"modality"`
	Capability   string   `json:"capability,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
	Acquirer     string   `json:"acquirer"`
	StateClass   string   `json:"state_class,omitempty"`
	Mode         string   `json:"mode"`
	FlowStep     string   `json:"flow_step,omitempty"`
	Verb         string   `json:"verb,omitempty"`
	Endpoint     string   `json:"endpoint,omitempty"`
	Method       string   `json:"method,omitempty"`
	Live         bool     `json:"live,omitempty"`
	Follow       string   `json:"follow,omitempty"`
	Direct       bool     `json:"direct"`
	Capture      bool     `json:"capture,omitempty"`
	Preparable   bool     `json:"preparable,omitempty"`
	Requirement  string   `json:"requirement"`
}

func (o observation) view() ObservationView {
	return ObservationView{
		Modality: o.Modality, Capability: o.Capability, Alternatives: append([]string(nil), o.Alternatives...),
		Acquirer: o.Acquirer, StateClass: o.StateClass, Mode: o.Mode, FlowStep: o.FlowStep,
		Verb: o.Verb, Endpoint: o.Endpoint, Method: o.Method, Live: o.Live, Follow: o.Follow, Direct: o.Direct,
		Capture: o.Capture, Preparable: o.Preparable, Requirement: o.Requirement,
	}
}

// ObservationCatalog returns every declared modality in order, each with its
// acquisition and requirement. It never probes a device.
func ObservationCatalog() []ObservationView {
	out := make([]ObservationView, 0, len(observations))
	for _, o := range observations {
		out = append(out, o.view())
	}
	return out
}

// Observation returns one modality by name, case-insensitively. The boolean is
// false for an unknown modality; callers fail closed rather than guess.
func Observation(modality string) (ObservationView, bool) {
	o, ok := observationFor(modality)
	if !ok {
		return ObservationView{}, false
	}
	return o.view(), true
}

// ObservationModalities returns every modality name in catalog order.
func ObservationModalities() []string {
	out := make([]string, 0, len(observations))
	for _, o := range observations {
		out = append(out, o.Modality)
	}
	return out
}

// CaptureKinds returns the modalities the low-level capture verb may acquire.
// It is the data-driven replacement for a hardcoded accepted-kind switch.
func CaptureKinds() []string {
	out := make([]string, 0, len(observations))
	for _, o := range observations {
		if o.Capture {
			out = append(out, o.Modality)
		}
	}
	return out
}

// IsCaptureKind reports whether the capture verb accepts this modality.
func IsCaptureKind(modality string) bool {
	o, ok := observationFor(modality)
	return ok && o.Capture
}

func observationFor(modality string) (observation, bool) {
	name := strings.ToLower(strings.TrimSpace(modality))
	for _, o := range observations {
		if o.Modality == name {
			return o, true
		}
	}
	return observation{}, false
}

// ObservationStatus is one modality projected against a specific declaration.
// It is the observation twin of StepGaps: "can I read this here, and if not,
// why" is a data query rather than something a caller re-derives.
type ObservationStatus struct {
	ObservationView
	Available  bool   `json:"available"`
	Reason     string `json:"reason,omitempty"`
	NextAction string `json:"next_action,omitempty"`
}

// ObservationStatusesFor projects the catalog against one declaration. It never
// probes a device. A modality that needs an executor interface is reported
// available from the declaration alone; a caller with the adapter should also
// check the typed method (CaptureSupport does this for capture).
func ObservationStatusesFor(d Declaration) []ObservationStatus {
	out := make([]ObservationStatus, 0, len(observations))
	for _, o := range observations {
		out = append(out, o.status(d))
	}
	return out
}

// ObservationStatusFor is ObservationStatusesFor keyed by modality.
func ObservationStatusFor(d Declaration) map[string]ObservationStatus {
	out := make(map[string]ObservationStatus, len(observations))
	for _, o := range observations {
		out[o.Modality] = o.status(d)
	}
	return out
}

func (o observation) status(d Declaration) ObservationStatus {
	status := ObservationStatus{ObservationView: o.view()}
	// A modality with no direct device acquisition names the honest route.
	if !o.Direct {
		status.Reason = o.Requirement
		status.NextAction = "Open a browser session or attach to a debug-enabled WebView."
		return status
	}
	if d.Status != StatusAvailable {
		status.Reason = observationFirstNonEmpty(d.Reason, "transport is unavailable")
		return status
	}
	// Prefer the declaration's own state class when the capability declares one.
	if cap, ok := d.Capabilities[o.Capability]; ok && cap.StateClass != "" {
		status.StateClass = cap.StateClass
	}
	caps := observationCapabilities(o)
	if len(caps) == 0 {
		// A capability-free read (state) is available whenever the transport is.
		status.Available = true
		return status
	}
	for _, name := range caps {
		capability := d.Capabilities[name]
		if capability.Status == StatusAvailable {
			status.Available = true
			return status
		}
	}
	for _, name := range caps {
		capability := d.Capabilities[name]
		if reason := observationFirstNonEmpty(capability.Reason, name+" is unavailable"); reason != "" {
			status.Reason = reason
			status.NextAction = capability.NextAction
			break
		}
	}
	return status
}

// CaptureSupport reports whether adapter s can acquire the named capture
// modality under this declaration, and the exact requirement when it cannot. It
// checks the gating capability and the typed adapter method together and reads
// the modality table, so the capture owner needs no switch over capture kinds.
func CaptureSupport(s Strategy, d Declaration, modality string, requireAudio bool) (bool, string) {
	o, ok := observationFor(modality)
	if !ok || !o.Capture {
		return false, "unknown capture kind " + strings.TrimSpace(modality)
	}
	if !o.Direct {
		return false, o.Requirement
	}
	if d.Status != StatusAvailable {
		return false, "transport is unavailable or its declaration does not match"
	}
	caps := observationCapabilities(o)
	if len(caps) > 0 {
		available := false
		for _, name := range caps {
			if d.Capabilities[name].Status == StatusAvailable {
				available = true
				break
			}
		}
		if !available {
			return false, observationFirstNonEmpty(d.Capabilities[caps[0]].Reason, o.Requirement)
		}
	}
	if o.Supports != nil && !o.Supports(s) {
		return false, o.Requirement
	}
	if requireAudio {
		if d.Capabilities[CapRecordingAudio].Status != StatusAvailable || !implements[AudioSessionRecorder](s) {
			return false, "`recording-audio` and `AudioSessionRecorder`"
		}
	}
	return true, ""
}

func observationCapabilities(o observation) []string {
	out := make([]string, 0, 1+len(o.Alternatives))
	if o.Capability != "" {
		out = append(out, o.Capability)
	}
	for _, name := range o.Alternatives {
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func observationFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
