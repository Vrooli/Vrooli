package strategy

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// NativeOperation describes one public flow step. Routes name typed handlers,
// never adapter commands supplied by the caller. The zero value admits nothing.
type NativeOperation struct {
	Kind       string
	Capability string
	Route      NativeRoute
	Agent      AgentRoute
	Risk       string
	Coordinate bool   // needs pointer coordinates; excluded from coordinate-free sessions and skills
	Confirm    bool   // one-shot approval outside the serialized flow
	Preview    bool   // safe during suppress_actuation
	Retry      bool   // no native effects
	Visible    bool   // check screen and lock state when the device reports them
	Assertion  bool   // can close a promoted flow
	Readback   string // lifecycle observation after a dispatch, including a lost acknowledgement
}

// Operation risk categories are the wire values used by AgentPolicy.
const (
	RiskCredential   = "credential"
	RiskPermission   = "permission"
	RiskExternal     = "external"
	RiskDestructive  = "destructive"
	RiskIrreversible = "irreversible"
)

type NativeRoute uint8

const (
	RouteInput NativeRoute = iota + 1
	RouteNavigate
	RouteController
	RouteObserve
	RouteWait
	RouteFrameDifference
	RouteSemanticTarget
	RouteSemanticAssert
	RouteForeground
	RouteLifecycle
	RouteInstall
	RouteArtifact
	RouteCommand
	RouteSettings
	RouteRotate
	RouteScreen
	RouteLogs
	RouteClipboard
	RouteRecording
	RouteRestart
	RouteWireless
	RouteWirelessAssert
	RouteReverseTCP
	RouteProperty
	RouteSensor
	RouteMedia
	RouteWebView
)

// An agent can propose a subset of executable operations. It still needs
// the active grant, policy, turn and any applicable confirmation.
type AgentRoute uint8

const (
	AgentNone AgentRoute = iota
	AgentObservation
	AgentDirect
	AgentFlow
)

var operations = [...]NativeOperation{
	{Kind: "observe", Capability: CapScreenshot, Route: RouteObserve, Visible: true, Preview: true, Agent: AgentObservation},
	{Kind: "screenshot", Capability: CapScreenshot, Route: RouteObserve, Visible: true},
	{Kind: "wait", Route: RouteWait, Preview: true, Retry: true, Agent: AgentFlow},
	{Kind: "assert-frame-different", Capability: CapScreenshot, Route: RouteFrameDifference, Preview: true, Assertion: true},
	{Kind: "assert-foreground", Route: RouteForeground, Visible: true, Preview: true, Retry: true, Assertion: true},
	{Kind: "semantic-target", Capability: CapInput, Route: RouteSemanticTarget, Visible: true, Agent: AgentFlow},
	{Kind: "semantic-assert", Capability: CapSemanticTree, Route: RouteSemanticAssert, Visible: true, Retry: true, Assertion: true},

	{Kind: "tap", Capability: CapInput, Route: RouteInput, Coordinate: true, Agent: AgentFlow},
	{Kind: "key", Capability: CapInput, Route: RouteInput, Agent: AgentDirect},
	{Kind: "swipe", Capability: CapInput, Route: RouteInput, Coordinate: true},
	{Kind: "long-press", Capability: CapInput, Route: RouteInput, Coordinate: true},
	{Kind: "double-tap", Capability: CapInput, Route: RouteInput, Coordinate: true},
	{Kind: "drag", Capability: CapInput, Route: RouteInput, Coordinate: true},
	{Kind: "fling", Capability: CapInput, Route: RouteInput, Coordinate: true},
	{Kind: "scroll-to", Capability: CapInput, Route: RouteInput, Agent: AgentFlow},
	{Kind: "text", Capability: CapInput, Route: RouteInput, Agent: AgentFlow},
	{Kind: "navigate", Capability: CapInput, Route: RouteNavigate, Risk: RiskExternal},
	{Kind: "webview-visible", Capability: CapWebViewAttach, Route: RouteWebView, Confirm: true, Visible: true, Assertion: true},
	{Kind: "webview-click", Capability: CapWebViewAttach, Route: RouteWebView, Confirm: true, Visible: true, Risk: RiskExternal},
	{Kind: "controller", Capability: CapControllerState, Route: RouteController},
	{Kind: "controller-clear", Capability: CapControllerState, Route: RouteController},

	{Kind: "home-set", Capability: CapAppLifecycle, Route: RouteLifecycle, Readback: "home-state", Risk: RiskIrreversible},
	{Kind: "install", Capability: CapAppLifecycle, Route: RouteInstall, Readback: "package-state", Risk: RiskIrreversible},
	{Kind: "install-artifact", Capability: CapAppLifecycle, Route: RouteArtifact, Confirm: true, Risk: RiskIrreversible},
	{Kind: "launch", Capability: CapAppLifecycle, Route: RouteLifecycle, Readback: "foreground-state", Agent: AgentFlow},
	{Kind: "focus", Capability: CapAppLifecycle, Route: RouteLifecycle, Readback: "foreground-state", Agent: AgentFlow},
	{Kind: "restore", Capability: CapAppLifecycle, Route: RouteLifecycle, Readback: "foreground-state", Agent: AgentFlow},
	{Kind: "minimize", Capability: CapAppLifecycle, Route: RouteLifecycle, Agent: AgentFlow},
	{Kind: "close", Capability: CapAppLifecycle, Route: RouteLifecycle, Agent: AgentFlow, Risk: RiskDestructive},
	{Kind: "stop", Capability: CapAppLifecycle, Route: RouteLifecycle, Agent: AgentFlow, Risk: RiskDestructive},
	{Kind: "uninstall", Capability: CapAppLifecycle, Route: RouteLifecycle, Agent: AgentFlow, Risk: RiskDestructive},
	{Kind: "clear-data", Capability: CapAppLifecycle, Route: RouteLifecycle, Agent: AgentFlow, Risk: RiskDestructive},
	{Kind: "package-state", Capability: CapAppLifecycle, Route: RouteLifecycle, Agent: AgentFlow, Risk: RiskIrreversible},
	{Kind: "grant-permission", Capability: CapPermissions, Route: RouteLifecycle, Risk: RiskPermission},
	{Kind: "revoke-permission", Capability: CapPermissions, Route: RouteLifecycle, Risk: RiskPermission},
	{Kind: "settings-open", Capability: CapAppLifecycle, Route: RouteSettings, Agent: AgentFlow},
	{Kind: "deep-link", Capability: CapAppLifecycle, Route: RouteCommand, Risk: RiskExternal},
	{Kind: "share", Capability: CapAppLifecycle, Route: RouteCommand, Risk: RiskExternal},

	{Kind: "screen", Capability: CapScreenControl, Route: RouteScreen},
	{Kind: "rotate", Capability: CapOrientation, Route: RouteRotate, Risk: RiskIrreversible},
	{Kind: "network", Capability: CapNetworkControl, Route: RouteCommand, Risk: RiskExternal},
	{Kind: "restart-device", Capability: CapDeviceRestart, Route: RouteRestart, Risk: RiskIrreversible},
	{Kind: "wireless-debugging", Capability: CapWirelessDebugging, Route: RouteWireless, Risk: RiskPermission},
	{Kind: "wireless-debugging-assert", Capability: CapWirelessDebugging, Route: RouteWirelessAssert, Assertion: true, Preview: true, Retry: true},
	{Kind: "reverse-tcp", Capability: CapReverseTCP, Route: RouteReverseTCP, Risk: RiskExternal},
	{Kind: "reverse-tcp-remove", Capability: CapReverseTCP, Route: RouteReverseTCP, Risk: RiskExternal},
	{Kind: "clipboard-read", Capability: CapClipboard, Route: RouteClipboard, Risk: RiskCredential},
	{Kind: "clipboard-write", Capability: CapClipboard, Route: RouteCommand, Risk: RiskCredential},
	{Kind: "device-logs", Capability: CapDeviceLogs, Route: RouteLogs},
	{Kind: "framework-logs", Capability: CapDeviceLogs, Route: RouteLogs},
	{Kind: "logcat-start", Capability: CapDeviceLogs, Route: RouteCommand, Risk: RiskDestructive},
	{Kind: "logcat-stop", Capability: CapDeviceLogs, Route: RouteLogs},
	{Kind: "clock-sample", Capability: CapDeviceLogs, Route: RouteLogs},
	{Kind: "recording-start", Capability: CapScreenRecording, Route: RouteRecording, Visible: true},
	{Kind: "recording-stop", Capability: CapScreenRecording, Route: RouteRecording},

	{Kind: "property-get", Capability: CapProperty, Route: RouteProperty, Agent: AgentObservation, Preview: true, Retry: true},
	{Kind: "property-set", Capability: CapProperty, Route: RouteProperty, Agent: AgentDirect},
	{Kind: "property-assert", Capability: CapProperty, Route: RouteProperty, Preview: true, Retry: true, Assertion: true},
	{Kind: "sensor-read", Capability: CapSensor, Route: RouteSensor, Preview: true, Retry: true},
	{Kind: "media-play", Capability: CapMedia, Route: RouteMedia, Agent: AgentDirect},
	{Kind: "media-pause", Capability: CapMedia, Route: RouteMedia, Agent: AgentDirect},
	{Kind: "media-stop", Capability: CapMedia, Route: RouteMedia, Agent: AgentDirect},
	{Kind: "media-next", Capability: CapMedia, Route: RouteMedia, Agent: AgentDirect},
	{Kind: "media-previous", Capability: CapMedia, Route: RouteMedia, Agent: AgentDirect},
	{Kind: "media-volume", Capability: CapMedia, Route: RouteMedia, Agent: AgentDirect},
}

var operationByKind = func() map[string]NativeOperation {
	index := make(map[string]NativeOperation, len(operations))
	for _, op := range operations {
		index[op.Kind] = op
	}
	return index
}()

func NativeOperations() []NativeOperation   { return slices.Clone(operations[:]) }
func Operation(kind string) NativeOperation { return operationByKind[kind] }

// Requirement is the human-readable requirement for one step, derived from the
// operation's declared capability and route. It is the single source of that
// prose: the reference generator and any queryable catalog both read it, so the
// documented requirement and the machine-readable one cannot drift.
func (op NativeOperation) Requirement() string {
	required := "`" + op.Capability + "`"
	switch op.Route {
	case RouteWait:
		required = "Bounded `settle_ms`"
	case RouteForeground:
		required = "`StateReader` and package name"
	case RouteFrameDifference:
		required += " and two captures"
	case RouteInput:
		required += " offering this step"
	case RouteWebView:
		required += " on one foreground Android app with a debug-enabled WebView, exact HTTP(S) origin and element ID or test ID"
	case RouteNavigate:
		required += " on the selected iOS Simulator"
	case RouteSemanticTarget:
		required += " with `tap` and either `semantic-tree` or `screenshot`"
	case RouteController:
		required += " and a matching controller profile"
	case RouteInstall:
		required += " and the APK input adapter"
	case RouteArtifact:
		required += " with the Android artifact resolver and installer"
	case RouteSettings:
		required += " on Android ADB"
	case RouteScreen:
		required += " or explicit `screen` input, plus `StateReader`"
	case RouteRecording:
		required += " or `" + CapNativeRecording + "`, plus `SessionRecorder`"
	case RouteMedia:
		required += " offering this command"
	case RouteProperty:
		required += " with access to the named property"
	case RouteLifecycle:
		if op.Capability != CapAppLifecycle {
			required += " and `" + CapAppLifecycle + "`"
		}
	}
	return required
}

// TouchInputSteps is the pointer, keyboard and text vocabulary of the Android
// input adapter. A different adapter must publish its exact subset.
func TouchInputSteps() []string {
	var kinds []string
	for _, op := range operations {
		if op.Route == RouteInput {
			kinds = append(kinds, op.Kind)
		}
	}
	return kinds
}

// OperationView is the queryable form of one native operation: what it is, what
// it needs, and how a program may use it. It is the machine-readable twin of
// the generated capabilities reference, so a caller can enumerate step kinds
// and their requirements without parsing documentation.
type OperationView struct {
	Kind        string `json:"kind"`
	Capability  string `json:"capability,omitempty"`
	Requirement string `json:"requirement"`
	Agent       string `json:"agent"`
	Risk        string `json:"risk,omitempty"`
	Coordinate  bool   `json:"coordinate,omitempty"`
	Confirm     bool   `json:"confirm,omitempty"`
	Preview     bool   `json:"preview,omitempty"`
	Retry       bool   `json:"retry,omitempty"`
	Visible     bool   `json:"visible,omitempty"`
	Assertion   bool   `json:"assertion,omitempty"`
	Readback    string `json:"readback,omitempty"`
}

// AgentName is the planner-facing label for an agent route. An unset route is
// excluded from planning, which the dash records.
func (a AgentRoute) AgentName() string {
	switch a {
	case AgentDirect:
		return "Direct"
	case AgentFlow:
		return "Flow"
	case AgentObservation:
		return "Observe"
	default:
		return "—"
	}
}

// OperationCatalog returns every step kind in declared order, each with its
// requirement and execution rules. It never probes a device.
func OperationCatalog() []OperationView {
	out := make([]OperationView, 0, len(operations))
	for _, op := range operations {
		out = append(out, OperationView{
			Kind:        op.Kind,
			Capability:  op.Capability,
			Requirement: op.Requirement(),
			Agent:       op.Agent.AgentName(),
			Risk:        op.Risk,
			Coordinate:  op.Coordinate,
			Confirm:     op.Confirm,
			Preview:     op.Preview,
			Retry:       op.Retry,
			Visible:     op.Visible,
			Assertion:   op.Assertion,
			Readback:    op.Readback,
		})
	}
	return out
}

type SemanticSnapshotResolver interface {
	ResolveSemanticSnapshot(context.Context, string, SemanticSnapshot) ([4]int, error)
}

// Gap never probes a device. Passing a nil adapter checks the declaration only.
// The runtime also checks the typed adapter method, not just the capability.
func (op NativeOperation) Gap(s Strategy, d Declaration) string {
	if op.Route == 0 {
		return "unsupported step kind"
	}
	if d.Status != StatusAvailable || s != nil && d.StrategyID != s.ID() {
		return "transport is unavailable or its declaration does not match"
	}
	has := func(name string) bool { return d.Capabilities[name].Status == StatusAvailable }
	if op.Capability != "" && !has(op.Capability) && !(op.Route == RouteRecording && has(CapNativeRecording)) && !(op.Route == RouteScreen && d.SupportsInputStep("screen")) {
		cap := d.Capabilities[op.Capability]
		detail := cap.Reason
		if detail == "" {
			detail = cap.NextAction
		}
		if detail != "" {
			return op.Capability + " (" + detail + ")"
		}
		return op.Capability
	}
	if s != nil && op.Capability != "" {
		contract, ok := contractFor[op.Capability]
		if !ok {
			return "unknown capability " + op.Capability
		}
		if !contract.supports(s) {
			return contract.required
		}
	}
	switch op.Route {
	case RouteInput, RouteNavigate:
		if !d.SupportsInputStep(op.Kind) {
			return op.Kind + ", unavailable on this transport"
		}
	case RouteSemanticTarget:
		tree := has(CapSemanticTree) && (s == nil || implements[SemanticObserver](s) && (implements[SemanticSnapshotResolver](s) || implements[SemanticRefActuator](s)))
		frame := has(CapScreenshot) && (s == nil || implements[Observer](s))
		if !d.SupportsInputStep("tap") || !tree && !frame {
			return "tap input and either semantic-tree or screenshot"
		}
	case RouteWebView:
		if s != nil && (!implements[WebViewValidator](s) || !implements[StateReader](s)) {
			return "a visible debug-enabled Android WebView with a verifiable renderer"
		}
	case RouteForeground, RouteWirelessAssert:
		if s != nil && !implements[StateReader](s) {
			return "StateReader"
		}
	case RouteController:
		if d.Capabilities[CapControllerState].ControllerProfile == nil {
			return "a published controller profile"
		}
	case RouteLifecycle, RouteInstall, RouteArtifact:
		if op.Route == RouteArtifact && d.StrategyID != "android-adb" {
			return "verified Android artifact install requires android-adb"
		}
		if !has(CapAppLifecycle) {
			return CapAppLifecycle
		}
		if op.Route != RouteLifecycle && s != nil && !implements[InputActuator](s) {
			return "InputActuator"
		}
	case RouteSettings, RouteCommand:
		if op.Route == RouteSettings && d.StrategyID != "android-adb" {
			return "Android settings on android-adb"
		}
		if s != nil && !implements[InputActuator](s) {
			return "InputActuator"
		}
	case RouteProperty:
		if !slices.ContainsFunc(d.Properties, func(p PropertyDescriptor) bool { return p.Name != "" && (op.Kind != "property-set" || p.Writable) }) {
			return "a declared property with matching access"
		}
	case RouteMedia:
		if !d.SupportsMediaStep(op.Kind) {
			return op.Kind + ", unavailable on this transport"
		}
	case RouteSemanticAssert:
		if s != nil && !implements[SemanticObserver](s) && !implements[InputActuator](s) {
			return "SemanticObserver or InputActuator"
		}
	case RouteLogs:
		if op.Kind != "device-logs" && s != nil && !implements[InputActuator](s) {
			return "InputActuator"
		}
	}
	return ""
}

func availableSteps(s Strategy, d Declaration) []string {
	steps := []string{}
	for _, op := range operations {
		if op.Gap(s, d) == "" {
			steps = append(steps, op.Kind)
		}
	}
	return steps
}

func StepKinds(d Declaration) []string { return availableSteps(nil, d) }

// StepGaps is the negative image of StepKinds: for every step kind the
// declaration alone cannot execute, the exact reason it cannot. It makes "why
// is install unavailable on this TV?" a data query — the same reason Gap
// returns during route selection — instead of something a caller re-derives
// from the capability map.
func StepGaps(d Declaration) map[string]string { return StepGapsFor(nil, d) }

// StepGapsFor is StepGaps bound to one adapter, so an interface gap (a missing
// InputActuator or StateReader) is named as precisely as a missing capability.
// A nil adapter degrades to the declaration-only StepGaps.
func StepGapsFor(s Strategy, d Declaration) map[string]string {
	gaps := make(map[string]string)
	for _, op := range operations {
		if reason := op.Gap(s, d); reason != "" {
			gaps[op.Kind] = reason
		}
	}
	return gaps
}

// MediaCommandFor resolves the exact command advertised by the selected adapter.
// Relative TV presses and absolute receiver levels are different effects.
func (d Declaration) MediaCommandFor(kind string, value any) (MediaCommand, error) {
	if Operation(kind).Route != RouteMedia || !d.SupportsMediaStep(kind) {
		return MediaCommand{}, fmt.Errorf("unsupported media step %q", kind)
	}
	action := strings.TrimPrefix(kind, "media-")
	if action == "volume" {
		if direction, ok := value.(string); ok {
			switch strings.ToLower(strings.TrimSpace(direction)) {
			case "up", "volume-up", "volume_up":
				action = "volume-up"
			case "down", "volume-down", "volume_down":
				action = "volume-down"
			case "mute", "volume-mute", "volume_mute":
				action = "mute"
			default:
				return MediaCommand{}, fmt.Errorf("unknown volume direction")
			}
			value = nil
		} else {
			if !ValidVolume(value) {
				return MediaCommand{}, fmt.Errorf("volume requires up, down, mute, or a level from 0 to 1")
			}
			if slices.Contains(d.Operations, "volume-set") {
				action = "volume-set"
			}
		}
	} else if value != nil {
		return MediaCommand{}, fmt.Errorf("%s does not take a value", kind)
	}
	if !slices.Contains(d.Operations, action) {
		return MediaCommand{}, fmt.Errorf("this transport does not support %s", action)
	}
	return MediaCommand{Action: action, Value: value}, nil
}

func ValidVolume(value any) bool {
	switch v := value.(type) {
	case int:
		return v == 0 || v == 1
	case float64:
		return v >= 0 && v <= 1
	case float32:
		return v >= 0 && v <= 1
	default:
		return false
	}
}
