package strategy

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Route operation identifiers. They are the server-owned vocabulary a caller
// asks about when it needs to know which transport can serve an operation on
// one device. Flow steps, observation modalities, semantic media operations and
// typed properties all appear here through one table, so the UI and any agent
// read a route plan instead of re-implementing transport policy.
const (
	RouteOpFrame        = "frame"
	RouteOpRecord       = "record"
	RouteOpKey          = "key"
	RouteOpText         = "text"
	RouteOpTap          = "tap"
	RouteOpSwipe        = "swipe"
	RouteOpNavigate     = "navigate"
	RouteOpMedia        = "media"
	RouteOpProperty     = "property"
	RouteOpVolume       = "volume"
	RouteOpScreen       = "screen"
	RouteOpAppLifecycle = "app-lifecycle"
	RouteOpSemantics    = "semantics"
	RouteOpLogs         = "logs"
	RouteOpController   = "controller"
	RouteOpPairing      = "pairing"
)

// RouteCandidate status values. An available candidate can be selected; an
// unavailable one keeps its reason and next action so the plan answers "why
// not this transport?" without a second read.
const (
	RouteAvailable   = "available"
	RouteUnavailable = "unavailable"
)

// routeOperation describes one operation's routing requirement. The catalog is
// deliberately data: adding an operation is a row, not a branch in control.
type routeOperation struct {
	Name         string
	Capability   string
	Alternatives []string
	// Step is the native flow step whose declaration/interface gap applies.
	Step string
	// InputStep, when set, is the exact Capability.InputSteps entry required.
	InputStep string
	// Requirement is the human-readable requirement. It is the single source of
	// that prose for the queryable catalog and the reference generator.
	Requirement string
}

var routeOperations = [...]routeOperation{
	{Name: RouteOpFrame, Capability: CapScreenshot, Step: "observe", Requirement: "`screenshot` and `Observer`"},
	{Name: RouteOpRecord, Capability: CapScreenRecording, Alternatives: []string{CapNativeRecording}, Step: "recording-start", Requirement: "`screen-recording` or `native-recording`, and `SessionRecorder`"},
	{Name: RouteOpKey, Capability: CapInput, Step: "key", InputStep: "key", Requirement: "`input` accepting `key`"},
	{Name: RouteOpText, Capability: CapInput, Step: "text", InputStep: "text", Requirement: "`input` accepting `text`"},
	{Name: RouteOpTap, Capability: CapInput, Step: "tap", InputStep: "tap", Requirement: "`input` accepting pointer `tap`"},
	{Name: RouteOpSwipe, Capability: CapInput, Step: "swipe", InputStep: "swipe", Requirement: "`input` accepting pointer `swipe`"},
	{Name: RouteOpNavigate, Capability: CapInput, Step: "navigate", InputStep: "navigate", Requirement: "`input` accepting `navigate`"},
	{Name: RouteOpMedia, Capability: CapMedia, Requirement: "`media` and a declared media command"},
	{Name: RouteOpProperty, Capability: CapProperty, Requirement: "`property` with a declared matching descriptor"},
	{Name: RouteOpVolume, Capability: CapMedia, Requirement: "a declared volume operation or writable volume property in the requested state domain"},
	{Name: RouteOpScreen, Capability: CapScreenControl, Step: "screen", Requirement: "`screen-control` and `ScreenController`"},
	{Name: RouteOpAppLifecycle, Capability: CapAppLifecycle, Step: "launch", Requirement: "`app-lifecycle` and the selected lifecycle operation"},
	{Name: RouteOpSemantics, Capability: CapSemanticTree, Step: "semantic-assert", Requirement: "`semantic-tree` and `SemanticObserver` or `SemanticResolver`"},
	{Name: RouteOpLogs, Capability: CapDeviceLogs, Step: "device-logs", Requirement: "`device-logs` and `ApplicationLogReader`"},
	{Name: RouteOpController, Capability: CapControllerState, Step: "controller", Requirement: "`controller-state` and a published controller profile"},
	{Name: RouteOpPairing, Capability: CapPairing, Requirement: "`pairing` and `Pairer`"},
}

var routeAliases = map[string]string{
	"screenshot": RouteOpFrame,
	"recording":  RouteOpRecord,
	"pair":       RouteOpPairing,
}

// RouteOperationView is the queryable projection of one route operation.
type RouteOperationView struct {
	Operation    string   `json:"operation"`
	Capability   string   `json:"capability,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
	Step         string   `json:"step,omitempty"`
	InputStep    string   `json:"input_step,omitempty"`
	Requirement  string   `json:"requirement"`
}

// RouteOperations returns the route operation catalog in stable declaration order.
func RouteOperations() []RouteOperationView {
	out := make([]RouteOperationView, 0, len(routeOperations))
	for _, op := range routeOperations {
		out = append(out, RouteOperationView{
			Operation: op.Name, Capability: op.Capability, Alternatives: append([]string(nil), op.Alternatives...),
			Step: op.Step, InputStep: op.InputStep, Requirement: op.Requirement,
		})
	}
	return out
}

// RouteOperationNames returns every canonical route operation identifier.
func RouteOperationNames() []string {
	out := make([]string, 0, len(routeOperations))
	for _, op := range routeOperations {
		out = append(out, op.Name)
	}
	return out
}

// NormalizeRouteOperation maps aliases and trim/case variants onto the closed
// operation vocabulary. Unknown values are refused rather than guessed.
func NormalizeRouteOperation(operation string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(operation))
	if alias, ok := routeAliases[name]; ok {
		name = alias
	}
	for _, op := range routeOperations {
		if op.Name == name {
			return name, true
		}
	}
	return "", false
}

func routeOperationByName(name string) (routeOperation, bool) {
	name, ok := NormalizeRouteOperation(name)
	if !ok {
		return routeOperation{}, false
	}
	for _, op := range routeOperations {
		if op.Name == name {
			return op, true
		}
	}
	return routeOperation{}, false
}

// RouteRequest asks which transport should serve one operation on a device.
// Transport pins one route explicitly; a pin is never substituted with another
// transport when it is unavailable.
type RouteRequest struct {
	Operation   string `json:"operation"`
	Transport   string `json:"transport,omitempty"`
	Key         string `json:"key,omitempty"`
	Property    string `json:"property,omitempty"`
	StateDomain string `json:"state_domain,omitempty"`
	Writable    bool   `json:"writable,omitempty"`
	MediaAction string `json:"media_action,omitempty"`
}

// RouteTransport is one attached transport's declaration and observed health.
// StepGaps and ExecutableSteps are populated when the adapter is bound, so a
// missing executor interface is reported exactly; leaving StepGaps nil checks
// the declaration alone. Profile is optional static topology metadata.
type RouteTransport struct {
	Name            string
	StrategyID      string
	Health          string
	Reason          string
	Declaration     Declaration
	Profile         Profile
	StepGaps        map[string]string
	ExecutableSteps []string
}

// RouteCandidate is one transport considered for an operation. Available
// candidates are ordered best-first; unavailable candidates retain the exact
// reason and next action. StateClass and Basis make the ranking observable.
type RouteCandidate struct {
	Transport  string `json:"transport"`
	StrategyID string `json:"strategy_id,omitempty"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	NextAction string `json:"next_action,omitempty"`
	Basis      string `json:"basis,omitempty"`
	StateClass string `json:"state_class,omitempty"`
}

// RoutePlan is the ordered answer for one operation on one device.
type RoutePlan struct {
	Operation   string           `json:"operation"`
	Transport   string           `json:"transport,omitempty"`
	Selected    string           `json:"selected,omitempty"`
	Candidates  []RouteCandidate `json:"candidates"`
	NextActions []string         `json:"next_actions,omitempty"`
}

func routeTransportName(transport RouteTransport) string {
	if name := strings.TrimSpace(transport.Name); name != "" {
		return name
	}
	return strings.TrimSpace(transport.StrategyID)
}

func routeTransportMatchesPin(transport RouteTransport, pin string) bool {
	pin = strings.TrimSpace(pin)
	if pin == "" {
		return true
	}
	return strings.EqualFold(routeTransportName(transport), pin) || strings.EqualFold(strings.TrimSpace(transport.StrategyID), pin)
}

func routeTransportHealthy(transport RouteTransport) bool {
	switch strings.ToLower(strings.TrimSpace(transport.Health)) {
	case "", StatusAvailable, "reachable", "healthy":
		return true
	default:
		return false
	}
}

func routeDeclaration(transport RouteTransport) Declaration {
	declaration := transport.Declaration
	if declaration.StrategyID == "" {
		declaration.StrategyID = transport.StrategyID
	}
	if declaration.Status == "" {
		declaration.Status = StatusAvailable
	}
	return declaration
}

func routeCapabilityGap(declaration Declaration, name string, alternatives []string) (string, string) {
	if declaration.Status != StatusAvailable {
		return firstRouteOpText(declaration.Reason, "transport is unavailable"), "Refresh the device's transport inventory (`device-control device discover`, then retry)"
	}
	names := append([]string{name}, alternatives...)
	for _, candidate := range names {
		if candidate == "" {
			continue
		}
		capability, ok := declaration.Capabilities[candidate]
		if ok && capability.Status == StatusAvailable {
			return "", ""
		}
	}
	for _, candidate := range names {
		capability := declaration.Capabilities[candidate]
		reason := firstRouteOpText(capability.Reason, candidate+" is unavailable")
		next := capability.NextAction
		if next == "" {
			next = "Use a transport that declares " + candidate
		}
		return reason, next
	}
	return name + " is unavailable", "Use a transport that declares " + name
}

func firstRouteOpText(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func routeStepGap(transport RouteTransport, declaration Declaration, step string) (string, string) {
	if step == "" {
		return "", ""
	}
	if transport.StepGaps != nil {
		// StepGapsFor is the complete negative image of the executable steps;
		// absence from the gap map is the interface check. ExecutableSteps is
		// retained for callers that need the positive list but fails closed on
		// unrelated structural conformance failures, which must not mask a
		// real executor interface the direct path can use.
		if gap := strings.TrimSpace(transport.StepGaps[step]); gap != "" {
			return gap, ""
		}
		return "", ""
	}
	if gap := Operation(step).Gap(nil, declaration); gap != "" {
		return gap, ""
	}
	return "", ""
}

func routeMediaSupported(declaration Declaration, action string) (bool, string) {
	action = strings.ToLower(strings.TrimSpace(action))
	if action == "" {
		return true, ""
	}
	if slices.ContainsFunc(declaration.Operations, func(declared string) bool {
		return strings.EqualFold(strings.TrimSpace(declared), action)
	}) {
		return true, ""
	}
	if action == "volume" && declaration.SupportsMediaStep("media-volume") {
		return true, ""
	}
	if declaration.SupportsMediaStep("media-" + action) {
		return true, ""
	}
	return false, "does not declare media operation " + action
}

func routePropertyDescriptor(declaration Declaration, name string) (PropertyDescriptor, bool) {
	for _, descriptor := range declaration.Properties {
		if strings.EqualFold(strings.TrimSpace(descriptor.Name), strings.TrimSpace(name)) {
			return descriptor, true
		}
	}
	return PropertyDescriptor{}, false
}

func routeEvaluate(req RouteRequest, op routeOperation, transport RouteTransport) RouteCandidate {
	candidate := RouteCandidate{Transport: routeTransportName(transport), StrategyID: strings.TrimSpace(transport.StrategyID)}
	if !routeTransportHealthy(transport) {
		candidate.Status = RouteUnavailable
		candidate.Reason = firstRouteOpText(transport.Reason, "transport is unavailable")
		candidate.NextAction = "Refresh the device's transport inventory (`device-control device discover`, then retry)"
		return candidate
	}
	declaration := routeDeclaration(transport)
	if declaration.Status != StatusAvailable {
		candidate.Status = RouteUnavailable
		candidate.Reason = firstRouteOpText(declaration.Reason, "transport is unavailable")
		candidate.NextAction = "Refresh the device's transport inventory (`device-control device discover`, then retry)"
		return candidate
	}

	// Volume can be served by either a writable property or a declared media
	// operation, so evaluate its own support rather than a single capability.
	if req.Operation != RouteOpVolume && (op.Capability != "" || len(op.Alternatives) > 0) {
		if reason, next := routeCapabilityGap(declaration, op.Capability, op.Alternatives); reason != "" {
			candidate.Status = RouteUnavailable
			candidate.Reason = reason
			candidate.NextAction = next
			return candidate
		}
	}

	switch req.Operation {
	case RouteOpKey:
		capability := declaration.Capabilities[CapInput]
		if !declaration.SupportsInputStep("key") {
			candidate.Status = RouteUnavailable
			candidate.Reason = firstRouteOpText(capability.Reason, "key input is unavailable")
			candidate.NextAction = firstRouteOpText(capability.NextAction, "Use a transport that accepts key input")
			return candidate
		}
		if key := strings.TrimSpace(req.Key); key != "" {
			if ok, reason := capability.AcceptsKey(key); !ok {
				candidate.Status = RouteUnavailable
				candidate.Reason = reason
				candidate.NextAction = "Use a transport that accepts this key"
				return candidate
			}
		}
		candidate.Basis = "declared input step key"
	case RouteOpText, RouteOpTap, RouteOpSwipe, RouteOpNavigate:
		step := op.InputStep
		if step == "" {
			step = op.Name
		}
		if !declaration.SupportsInputStep(step) {
			capability := declaration.Capabilities[CapInput]
			candidate.Status = RouteUnavailable
			candidate.Reason = firstRouteOpText(capability.Reason, step+" input is unavailable")
			candidate.NextAction = firstRouteOpText(capability.NextAction, "Use a transport that accepts "+step+" input")
			return candidate
		}
		candidate.Basis = "declared input step " + step
	case RouteOpMedia:
		if ok, reason := routeMediaSupported(declaration, req.MediaAction); !ok {
			candidate.Status = RouteUnavailable
			candidate.Reason = reason
			candidate.NextAction = firstRouteOpText(declaration.Capabilities[CapMedia].NextAction, "Use a transport that declares this media command")
			return candidate
		}
		candidate.Basis = "declared media operation"
		if req.MediaAction != "" {
			candidate.Basis = "declared operation " + strings.ToLower(strings.TrimSpace(req.MediaAction))
		}
	case RouteOpProperty:
		if req.Property != "" {
			descriptor, ok := routePropertyDescriptor(declaration, req.Property)
			if !ok {
				candidate.Status = RouteUnavailable
				candidate.Reason = "does not declare property " + req.Property
				candidate.NextAction = "Use a transport that declares " + req.Property
				return candidate
			}
			if req.Writable && !descriptor.Writable {
				candidate.Status = RouteUnavailable
				candidate.Reason = "property " + req.Property + " is read-only on this transport"
				candidate.NextAction = "Use a transport that declares writable " + req.Property
				return candidate
			}
			if domain := strings.TrimSpace(req.StateDomain); domain != "" && !strings.EqualFold(domain, strings.TrimSpace(descriptor.StateDomain)) {
				candidate.Status = RouteUnavailable
				candidate.Reason = fmt.Sprintf("property %s is in state domain %q, not %q", req.Property, descriptor.StateDomain, domain)
				candidate.NextAction = "Use a transport whose property declares state domain " + domain
				return candidate
			}
			candidate.Basis = fmt.Sprintf("property %s", descriptor.Name)
			if descriptor.StateDomain != "" {
				candidate.Basis += " (" + descriptor.StateDomain + ")"
			}
		} else if len(declaration.Properties) == 0 {
			candidate.Status = RouteUnavailable
			candidate.Reason = "declares no properties"
			candidate.NextAction = "Use a transport that declares properties"
			return candidate
		} else {
			candidate.Basis = "declared properties"
		}
		stepName := "property-get"
		if req.Writable {
			stepName = "property-set"
		}
		if gap, _ := routeStepGap(transport, declaration, stepName); gap != "" {
			candidate.Status = RouteUnavailable
			candidate.Reason = gap
			return candidate
		}
	case RouteOpVolume:
		ok, reason, basis := routeVolumeSupport(req, declaration)
		if !ok {
			candidate.Status = RouteUnavailable
			candidate.Reason = reason
			candidate.NextAction = "Use a transport that declares volume control in the requested state domain"
			return candidate
		}
		candidate.Basis = basis
	}

	if req.Operation != RouteOpProperty && req.Operation != RouteOpVolume && op.Step != "" {
		if gap, _ := routeStepGap(transport, declaration, op.Step); gap != "" {
			candidate.Status = RouteUnavailable
			candidate.Reason = gap
			return candidate
		}
	}
	if req.Operation == RouteOpVolume && req.MediaAction != "" && req.MediaAction != "mute" && !strings.Contains(req.MediaAction, "volume-set") {
		if gap, _ := routeStepGap(transport, declaration, "media-volume"); gap != "" {
			// Volume may still be served by a writable property; only reject when
			// this transport has no property route either.
			if !routeHasWritableVolume(declaration, req.StateDomain) {
				candidate.Status = RouteUnavailable
				candidate.Reason = gap
				return candidate
			}
		}
	}
	candidate.Status = RouteAvailable
	if capability, ok := declaration.Capabilities[op.Capability]; ok {
		candidate.StateClass = capability.StateClass
	}
	if candidate.StateClass == "" {
		switch req.Operation {
		case RouteOpProperty, RouteOpVolume:
			if descriptor, ok := routePropertyDescriptor(declaration, "volume"); ok {
				candidate.StateClass = descriptor.StateClass
			}
		}
	}
	return candidate
}

func routeHasWritableVolume(declaration Declaration, domain string) bool {
	for _, descriptor := range declaration.Properties {
		name := strings.ToLower(strings.TrimSpace(descriptor.Name))
		if name != "volume" && name != "muted" {
			continue
		}
		if !descriptor.Writable {
			continue
		}
		if domain != "" && !strings.EqualFold(strings.TrimSpace(descriptor.StateDomain), strings.TrimSpace(domain)) {
			continue
		}
		return true
	}
	return false
}

func routeVolumeSupport(req RouteRequest, declaration Declaration) (bool, string, string) {
	action := strings.ToLower(strings.TrimSpace(req.MediaAction))
	domain := strings.TrimSpace(req.StateDomain)
	propertyNames := []string{"volume", "muted"}
	switch action {
	case "volume-set":
		propertyNames = []string{"volume"}
	case "mute":
		propertyNames = []string{"muted"}
	case "volume-up", "volume-down":
		propertyNames = nil
	}
	if len(propertyNames) > 0 {
		for _, name := range propertyNames {
			if descriptor, ok := routePropertyDescriptor(declaration, name); ok && descriptor.Writable {
				if domain == "" || strings.EqualFold(strings.TrimSpace(descriptor.StateDomain), domain) {
					return true, "", fmt.Sprintf("writable property %s (%s)", descriptor.Name, firstRouteOpText(descriptor.StateDomain, "unknown domain"))
				}
			}
		}
	}
	if action == "" || action == "volume" || action == "volume-set" || action == "volume-up" || action == "volume-down" || action == "mute" {
		operations := []string{action}
		if action == "" || action == "volume" {
			operations = []string{"volume-set", "volume-up", "volume-down", "mute"}
		}
		for _, operation := range operations {
			if slices.ContainsFunc(declaration.Operations, func(declared string) bool {
				return strings.EqualFold(strings.TrimSpace(declared), operation)
			}) {
				note := ""
				if domain != "" {
					// A relative key transport does not map a state domain by
					// itself; domain matching belongs to a property. Report the
					// operation honestly rather than claiming physical mapping.
					note = " (state domain " + domain + " is not established by this operation)"
					if domain == "physical_output" {
						return true, "", "declared operation " + operation + note
					}
				}
				return true, "", "declared operation " + operation + note
			}
		}
		if action == "" {
			if declaration.SupportsMediaStep("media-volume") {
				return true, "", "declared media-volume step"
			}
		} else if action == "volume" && declaration.SupportsMediaStep("media-volume") {
			return true, "", "declared media-volume step"
		}
	}
	return false, "does not declare writable volume in state domain " + firstRouteOpText(domain, "any"), ""
}

// PlanRoute resolves one operation against a device's transports. It is a pure
// function of declared profiles/declarations and observed health: no probe, no
// lease and no transport-specific branch. Candidates are ordered best-first;
// the first available candidate is Selected. A transport pin filters the plan
// to that transport so an unavailable pin is never silently substituted.
func PlanRoute(request RouteRequest, transports []RouteTransport) (RoutePlan, error) {
	name, ok := NormalizeRouteOperation(request.Operation)
	if !ok {
		return RoutePlan{}, fmt.Errorf("unknown route operation %q", request.Operation)
	}
	request.Operation = name
	op, _ := routeOperationByName(name)
	plan := RoutePlan{Operation: name, Transport: strings.TrimSpace(request.Transport)}

	var candidates []RouteCandidate
	for _, transport := range transports {
		if !routeTransportMatchesPin(transport, request.Transport) {
			continue
		}
		candidates = append(candidates, routeEvaluate(request, op, transport))
	}
	if plan.Transport != "" && len(candidates) == 0 {
		available := make([]string, 0, len(transports))
		for _, transport := range transports {
			if name := routeTransportName(transport); name != "" {
				available = append(available, name)
			}
		}
		plan.NextActions = append(plan.NextActions, fmt.Sprintf("Pinned transport %q is not attached to this device; available transports: %s", plan.Transport, strings.Join(available, ", ")))
		return plan, nil
	}

	// State-bearing routes win for stateful operations (the same rule direct
	// media actuation already follows), then declaration order is preserved.
	stateful := name == RouteOpMedia || name == RouteOpProperty || name == RouteOpVolume
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if (left.Status == RouteAvailable) != (right.Status == RouteAvailable) {
			return left.Status == RouteAvailable
		}
		if stateful {
			leftState := strings.EqualFold(left.StateClass, StateBearing)
			rightState := strings.EqualFold(right.StateClass, StateBearing)
			if leftState != rightState {
				return leftState
			}
		}
		return false
	})
	plan.Candidates = candidates
	seen := map[string]bool{}
	for i := range candidates {
		candidate := &candidates[i]
		if candidate.Status == RouteAvailable && plan.Selected == "" {
			plan.Selected = candidate.Transport
		}
		if candidate.NextAction != "" && !seen[candidate.NextAction] {
			seen[candidate.NextAction] = true
			plan.NextActions = append(plan.NextActions, candidate.NextAction)
		}
	}
	if plan.Selected != "" {
		// The selected route needs no recovery action; keep only actions that
		// explain why an alternative was rejected? Callers want the route plan
		// itself, not a recovery menu after success. Clear next actions when a
		// usable route exists.
		plan.NextActions = nil
	}
	return plan, nil
}
