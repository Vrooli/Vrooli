package control

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var androidArtifactRef = regexp.MustCompile(`^android-(debug|release):[0-9a-f]{64}$`)

func (s *Service) Validate(ctx context.Context, flow Flow, strategyID string) GapReport {
	// A device id may be supplied for preflight so validation sees the same
	// promoted, endpoint-scoped adapter that execution will use. This matters
	// for wireless devices: the registry's generic android-adb strategy has no
	// live capabilities until it is bound to the device's restored transport.
	if strat, ok := s.strategyForFlow(strategyID, flow.Transport); ok {
		_, _, report := s.preflight(ctx, flow, strategyID, strat, flow.Transport)
		return report.GapReport
	}
	if record, exists := s.devices.Get(strategyID); exists {
		requested := strings.TrimSpace(flow.Transport)
		if requested == "" {
			requested = strings.TrimSpace(record.Transport)
		}
		if requested != "" {
			if profile, found := transportProfile(record, requested); found && profile.Health == strategy.StatusUnavailable {
				return GapReport{Runnable: false, Gaps: []string{fmt.Sprintf("transport %s is unavailable: %s", requested, profile.HealthReason)}}
			}
		}
	}
	d, ok := s.strategyForDevice(strategyID)
	if !ok {
		return GapReport{Gaps: []string{"unknown strategy " + strategyID}}
	}
	return s.validateServiceRouteDependencies(flow, validateAgainstDeclaration(ctx, flow, d).GapReport)
}

// Validation and execution select the same typed route. A named transport
// never falls back. No reconnect or fallback is attempted after dispatch.
func (s *Service) preflight(ctx context.Context, flow Flow, device string, adapter strategy.Strategy, transport string) (strategy.Strategy, string, flowAdmission) {
	requested := flow
	flow.Transport = transport
	report := validateAgainstDeclaration(ctx, flow, adapter)
	if usb, gaps, ok := s.preflightUSBForImplicitWireless(ctx, device, requested, report); ok {
		adapter, transport, report = usb, "usb", gaps
	} else if report.unavailable && strings.TrimSpace(requested.Transport) == "" && s.recoverWirelessBeforeUse(ctx, device) {
		if wireless, ok := s.strategyForFlow(device, "wireless"); ok {
			flow.Transport = "wireless"
			adapter, transport, report = wireless, "wireless", validateAgainstDeclaration(ctx, flow, wireless)
		}
	}
	report.GapReport = s.validateServiceRouteDependencies(flow, report.GapReport)
	return adapter, transport, report
}

func (s *Service) validateServiceRouteDependencies(flow Flow, report GapReport) GapReport {
	if !report.Runnable {
		return report
	}
	for _, step := range flow.Steps {
		if strategy.Operation(step.Kind).Route == strategy.RouteWebView && s.webViews == nil {
			report.Runnable = false
			report.Gaps = append(report.Gaps, fmt.Sprintf("step %s needs the Android WebView driver", step.ID))
		}
		if strategy.Operation(step.Kind).Route == strategy.RouteArtifact && !s.hasArtifactResolver() {
			report.Runnable = false
			report.Gaps = append(report.Gaps, fmt.Sprintf("step %s verified Android artifact producer is unavailable", step.ID))
		}
	}
	return report
}

// preflightUSBForImplicitWireless only selects the serial-bound USB strategy
// before execution starts. A requested transport is never silently replaced.
func (s *Service) preflightUSBForImplicitWireless(ctx context.Context, deviceID string, flow Flow, report flowAdmission) (strategy.Strategy, flowAdmission, bool) {
	if report.Runnable || strings.TrimSpace(flow.Transport) != "" {
		return nil, report, false
	}
	candidate, ok := s.knownSerialAndroidUSB(deviceID)
	if !ok {
		return nil, report, false
	}
	usbFlow := flow
	usbFlow.Transport = "usb"
	if usbReport := validateAgainstDeclaration(ctx, usbFlow, candidate); usbReport.Runnable {
		return candidate, usbReport, true
	}
	return nil, report, false
}

func (s *Service) knownSerialAndroidUSB(deviceID string) (strategy.Strategy, bool) {
	record, found := s.devices.Get(deviceID)
	if !found || !strings.EqualFold(record.Transport, "wireless") || record.StrategyID != "android-adb" || record.Serial == "" {
		return nil, false
	}
	base, baseOK := s.registry.Get(record.StrategyID)
	if _, scoped := base.(strategy.DeviceScoped); !baseOK || !scoped {
		return nil, false
	}
	for _, profile := range record.Transports {
		if profile.Name == "usb" && profile.StrategyID == record.StrategyID {
			return s.strategyForFlow(deviceID, "usb")
		}
	}
	return nil, false
}

// recoverWirelessBeforeUse reconnects only an existing Android wireless
// identity. The reconnect owner verifies its serial before changing the saved
// endpoint; callers must invoke this before any device effect.
func (s *Service) recoverWirelessBeforeUse(ctx context.Context, deviceID string) bool {
	record, ok := s.devices.Get(deviceID)
	if !ok || record.StrategyID != "android-adb" || !strings.EqualFold(record.Transport, "wireless") {
		return false
	}
	reconnectCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, err := s.ReconnectWireless(reconnectCtx, deviceID)
	return err == nil
}

// Keep the admitted declaration for this run. Receipt and media routing
// must refer to the same transport profile checked before the first effect.
type flowAdmission struct {
	GapReport
	declaration strategy.Declaration
	unavailable bool // only transport failures permit reconnect
}

func validateAgainstDeclaration(ctx context.Context, flow Flow, d strategy.Strategy) flowAdmission {
	g := flowAdmission{GapReport: GapReport{Runnable: true, Gaps: []string{}, Warnings: []string{}}}
	reject := func(reason string) { g.Runnable = false; g.Gaps = append(g.Gaps, reason) }
	if err := validateFlowContract(flow); err != nil {
		reject(err.Error())
		return g
	}
	var decl strategy.Declaration
	var err error
	if prober, ok := d.(strategy.CaptureDescriber); ok && simpleCaptureKind(flow) != "" {
		decl, err = prober.DescribeCapture(ctx, simpleCaptureKind(flow))
	} else {
		decl, err = d.Describe(ctx)
	}
	if err != nil || decl.Status != strategy.StatusAvailable {
		reject("transport unavailable: " + firstNonEmpty(decl.Reason, strings.Join(decl.NextActions, " "), "cannot verify this transport"))
		g.unavailable = true
		return g
	}
	g.declaration = decl
	for _, step := range flow.Steps {
		op := strategy.Operation(step.Kind)
		if gap := op.Gap(d, decl); gap != "" {
			reject(fmt.Sprintf("step %s requires %s", step.ID, gap))
		} else if err := validateStepRoute(op, step, d, decl); err != nil {
			reject(fmt.Sprintf("step %s: %s", step.ID, err))
		}
		for _, cap := range step.RequiredCapabilities {
			if decl.Capabilities[cap].Status != strategy.StatusAvailable {
				reject(fmt.Sprintf("step %s requires %s (%s)", step.ID, cap, decl.Capabilities[cap].NextAction))
			}
		}
	}
	return g
}

// The catalog checks adapter-wide support. These checks depend on a
// particular step, surface, or named property and do not actuate the target.
func validateStepRoute(op strategy.NativeOperation, step Step, d strategy.Strategy, decl strategy.Declaration) error {
	switch op.Route {
	case strategy.RouteController:
		if step.Kind == "controller-clear" {
			if step.Target != "" || len(step.Arguments) != 0 || step.RetryBudget != 0 {
				return fmt.Errorf("a controller-clear step cannot specify a target, arguments or retries")
			}
			return nil
		}
		state, _, err := parseControllerStep(step)
		if err != nil {
			return err
		}
		profile := d.(strategy.ControllerProfileProvider).ControllerProfile()
		_, err = normalizeControllerStateForProfile(state, profile)
		return err
	case strategy.RouteInput:
		if d.ID() == "android-adb" && step.Kind == "key" && !strategy.ValidAndroidKey(step.Target) {
			return fmt.Errorf("invalid Android key")
		}
		event, err := inputEvent(step)
		if err != nil {
			return err
		}
		if event.Pointer != nil && event.Pointer.Width != 0 && d.ID() != "android-adb" {
			return fmt.Errorf("the selected adapter cannot check a recorded Android frame")
		}
	case strategy.RouteProperty:
		name := stepProperty(step)
		index := slices.IndexFunc(decl.Properties, func(p strategy.PropertyDescriptor) bool {
			return name != "" && p.Name == name && (step.Kind != "property-set" || p.Writable)
		})
		if index < 0 {
			return fmt.Errorf("no declared property %q with matching access", name)
		}
		if _, ok := step.Arguments["equals"]; step.Kind == "property-assert" && !ok {
			return fmt.Errorf("property assertion requires name and equals")
		}
		if step.Kind == "property-set" {
			value := stepValue(step)
			if value == nil {
				return fmt.Errorf("property-set requires a value")
			}
			return strategy.ValidatePropertyValue(decl.Properties[index], value)
		}
	case strategy.RouteMedia:
		_, err := decl.MediaCommandFor(step.Kind, stepValue(step))
		return err
	case strategy.RouteSettings:
		if _, ok := strategy.AndroidSettingsAction(step.Target); !ok {
			return fmt.Errorf("unknown Android settings route")
		}
	case strategy.RouteRecording:
		if audio, _ := step.Arguments["require_audio"].(bool); audio {
			if _, ok := d.(strategy.AudioSessionRecorder); !ok || decl.Capabilities[strategy.CapRecordingAudio].Status != strategy.StatusAvailable {
				return fmt.Errorf("requires recording with audio")
			}
		}
	case strategy.RouteWireless, strategy.RouteWirelessAssert:
		if step.Target != "enable" && step.Target != "disable" {
			return fmt.Errorf("requires target enable or disable")
		}
	case strategy.RouteScreen:
		if step.Target != "wake" && step.Target != "sleep" {
			return fmt.Errorf("screen requires wake or sleep")
		}
	case strategy.RouteWait:
		if raw, present := step.Arguments["settle_ms"]; present {
			ms, ok := number(raw)
			if !ok || ms != math.Trunc(ms) || !(ms >= 0 && ms <= float64(maxStepTimeoutMS)) {
				return fmt.Errorf("invalid settle_ms")
			}
		}
	case strategy.RouteRotate:
		if _, valid := strategy.AndroidRotation(step.Target); !valid && d.ID() == "android-adb" {
			return fmt.Errorf("invalid Android rotation")
		}
	case strategy.RouteCommand:
		switch step.Kind {
		case "network":
			value := strings.ToLower(strings.TrimSpace(step.Target))
			if value != "offline" && value != "online" {
				return fmt.Errorf("network requires offline or online")
			}
		case "deep-link", "share", "clipboard-write":
			if strings.TrimSpace(step.Target) == "" {
				return fmt.Errorf("%s requires a target", step.Kind)
			}
		}
	case strategy.RouteLogs:
		pkg, _ := step.Arguments["package"].(string)
		_, canRead := d.(strategy.ApplicationLogReader)
		if step.Kind == "device-logs" && (step.Target != "" && step.Target != "crash" || step.Target == "crash" && pkg == "") {
			return fmt.Errorf("device logs require an optional package or the crash target with a package")
		}
		if _, ok := d.(strategy.InputActuator); !ok && (!canRead || step.Kind != "device-logs" || pkg == "" || step.Target != "") {
			return fmt.Errorf("this log request requires InputActuator")
		}
	case strategy.RouteLifecycle, strategy.RouteInstall:
		pkg := stepString(step, "package")
		if strings.TrimSpace(pkg) == "" || len(pkg) > 256 || d.ID() == "android-adb" && !androidPackageName.MatchString(pkg) {
			return fmt.Errorf("an exact application identity is required")
		}
		if op.Capability == strategy.CapPermissions {
			permission := stepString(step, "permission")
			if permission == pkg || len(permission) > 256 || !androidPackageName.MatchString(permission) {
				return fmt.Errorf("an exact permission name is required")
			}
		}
		if step.Kind == "package-state" {
			if expected, ok := step.Arguments["expected"]; ok && expected != "present" && expected != "absent" {
				return fmt.Errorf("package-state expects present or absent")
			}
		}
	case strategy.RouteSemanticTarget:
		if strings.TrimSpace(step.Target) == "" {
			return fmt.Errorf("semantic target is required")
		}
	case strategy.RouteSemanticAssert:
		if selected, present := step.Arguments["selected"]; present {
			_, observer := d.(strategy.SemanticObserver)
			if selected != true || len(step.Arguments) != 1 || strings.TrimSpace(step.Target) == "" || !observer {
				return fmt.Errorf("a selected-control assertion requires a target, selected=true and SemanticObserver")
			}
			return nil
		}
		if _, ok := d.(strategy.InputActuator); !ok {
			return fmt.Errorf("semantic text assertion requires InputActuator")
		}
		if text, _ := step.Arguments["expected"].(string); strings.TrimSpace(text) == "" || strings.TrimSpace(step.Target) == "" {
			return fmt.Errorf("semantic assertion requires a target and expected text")
		}
	}
	return nil
}

func stepValue(step Step) any {
	if value, ok := step.Arguments["value"]; ok {
		return value
	}
	if step.Target != "" && (step.Kind != "property-set" || step.Arguments["name"] != nil) {
		return step.Target
	}
	return nil
}

func stepProperty(step Step) string {
	name, _ := step.Arguments["name"].(string)
	return firstNonEmpty(name, step.Target)
}

// Only the exact simple capture shapes use targeted preflight. Complex flows
// retain the full declaration, including every explicitly required capability.
func simpleCaptureKind(flow Flow) string {
	if len(flow.Steps) == 1 {
		step := flow.Steps[0]
		kind, cap := "", ""
		switch step.Kind {
		case "observe", "screenshot":
			kind, cap = "screenshot", strategy.CapScreenshot
		case "device-logs":
			kind, cap = "logs", strategy.CapDeviceLogs
		}
		if kind == "" {
			return ""
		}
		for _, required := range step.RequiredCapabilities {
			if required != cap {
				return ""
			}
		}
		return kind
	}
	if len(flow.Steps) == 3 && flow.Steps[0].Kind == "recording-start" && flow.Steps[1].Kind == "wait" && flow.Steps[2].Kind == "recording-stop" {
		for _, step := range flow.Steps {
			for _, required := range step.RequiredCapabilities {
				if required != strategy.CapScreenRecording && required != strategy.CapNativeRecording {
					return ""
				}
			}
		}
		return "recording"
	}
	return ""
}

const (
	maxFlowSteps      = 64
	maxFlowDurationMS = int64(5 * time.Minute / time.Millisecond)
	maxStepTimeoutMS  = int64(2 * time.Minute / time.Millisecond)
	maxRetryBudget    = 3
)

// FlowHTTPWriteTimeout leaves time to serialize evidence after the bounded
// flow execution window. The API server must not close a response while a
// valid maximum-duration flow is still producing its result.
func FlowHTTPWriteTimeout() time.Duration {
	return time.Duration(maxFlowDurationMS)*time.Millisecond + time.Minute
}

func validateFlowContract(flow Flow) error {
	if len(flow.Steps) > maxFlowSteps {
		return fmt.Errorf("flow exceeds %d steps", maxFlowSteps)
	}
	if flow.MaxDurationMS < 0 || flow.MaxDurationMS > maxFlowDurationMS {
		return fmt.Errorf("flow max_duration_ms must be between 0 and %d", maxFlowDurationMS)
	}
	if flow.RetryBudget < 0 || flow.RetryBudget > maxRetryBudget {
		return fmt.Errorf("flow retry_budget must be between 0 and %d", maxRetryBudget)
	}
	if err := ValidateWebViewSteps(flow); err != nil {
		return err
	}
	ids := map[string]struct{}{}
	keys := map[string]string{}
	reversePorts := map[int]bool{}
	recordings := map[string]bool{}
	for _, step := range flow.Steps {
		op := strategy.Operation(step.Kind)
		if op.Route == 0 || nativeHandlers[op.Route] == nil {
			return fmt.Errorf("step %s uses unsupported kind %q", step.ID, step.Kind)
		}
		if op.Route == strategy.RouteController && flow.RetryBudget != 0 {
			return fmt.Errorf("step %s cannot replay a controller hold on retry", step.ID)
		}
		if step.Kind == "recording-start" {
			recordings[step.ID] = true
		}
		if step.Kind == "recording-stop" {
			if !recordings[step.Target] {
				return fmt.Errorf("step %q requires an active recording-start ID", step.ID)
			}
			delete(recordings, step.Target)
		}
		if v, ok := step.Arguments["require_audio"]; ok {
			if _, valid := v.(bool); !valid || step.Kind != "recording-start" {
				return fmt.Errorf("step %s requires a boolean require_audio on recording-start", step.ID)
			}
		}
		if step.Kind == "navigate" {
			if err := ValidateNavigationStep(step); err != nil {
				return err
			}
			if flow.RetryBudget != 0 {
				return fmt.Errorf("simulator navigation cannot inherit retries")
			}
		}
		if step.Kind == "install-artifact" {
			artifactRef, _ := step.Arguments["artifact_ref"].(string)
			packageName, _ := step.Arguments["package"].(string)
			versionName, hasVersion := step.Arguments["version_name"].(string)
			if step.Target != "" || !androidArtifactRef.MatchString(artifactRef) || !androidPackageName.MatchString(packageName) || len(step.Arguments) < 2 || len(step.Arguments) > 3 || (hasVersion && (strings.TrimSpace(versionName) != versionName || len(versionName) > 128)) || (!hasVersion && step.Arguments["version_name"] != nil) {
				return fmt.Errorf("step %q install-artifact requires an immutable Android ref, fully-qualified package, and optional version_name", step.ID)
			}
			if step.RetryBudget != 0 || flow.RetryBudget != 0 {
				return fmt.Errorf("step %q install-artifact cannot be retried automatically", step.ID)
			}
		}
		if step.Kind == "home-set" && (!flow.RequireUnlocked || step.RetryBudget != 0 || flow.RetryBudget != 0) {
			return fmt.Errorf("home-set requires an unlocked flow without retries")
		}
		if step.Kind == "home-set" {
			prior, _ := step.Arguments["value"].(string)
			if !androidPackageName.MatchString(step.Target) || len(step.Arguments) != 1 || prior == "" || len(prior) > 512 {
				return fmt.Errorf("home-set requires one package target and expected prior Home value")
			}
		}
		if step.Kind == "restart-device" && (len(flow.Steps) != 1 || !flow.RequireUnlocked || step.Target != "" || len(step.Arguments) != 0 || step.RetryBudget != 0 || flow.RetryBudget != 0) {
			return fmt.Errorf("restart-device requires one unlocked, argument-free step without retries")
		}
		if step.Kind == "assert-foreground" && (strings.TrimSpace(step.Target) == "" || len(step.Target) > 256) {
			return fmt.Errorf("step %q requires a bounded foreground application identity", step.ID)
		}
		if step.Kind == "reverse-tcp" || step.Kind == "reverse-tcp-remove" {
			devicePort, _, err := reverseTCPPorts(step)
			if err != nil {
				return fmt.Errorf("step %q: %w", step.ID, err)
			}
			if reversePorts[devicePort] || len(reversePorts) >= 4 {
				return fmt.Errorf("reverse-tcp requires at most four distinct device ports")
			}
			reversePorts[devicePort] = true
		}
		if strings.TrimSpace(step.ID) == "" {
			return fmt.Errorf("flow step id is required")
		}
		if _, exists := ids[step.ID]; exists {
			return fmt.Errorf("flow step id %q is duplicated", step.ID)
		}
		ids[step.ID] = struct{}{}
		if step.TimeoutMS < 0 || step.TimeoutMS > maxStepTimeoutMS {
			return fmt.Errorf("step %q timeout_ms must be between 0 and %d", step.ID, maxStepTimeoutMS)
		}
		if step.RetryBudget < 0 || step.RetryBudget > maxRetryBudget {
			return fmt.Errorf("step %q retry_budget must be between 0 and %d", step.ID, maxRetryBudget)
		}
		if key := strings.TrimSpace(step.IdempotencyKey); key != "" {
			if prior, seen := keys[key]; seen && prior != step.Kind {
				return fmt.Errorf("step %q cannot reuse a %s idempotency key for %s", step.ID, prior, step.Kind)
			}
			keys[key] = step.Kind
			if len(key) > 128 {
				return fmt.Errorf("step %q idempotency_key exceeds 128 bytes", step.ID)
			}
		}
		for _, condition := range append(append([]Condition{}, step.Preconditions...), step.Postconditions...) {
			if err := validateCondition(condition); err != nil {
				return fmt.Errorf("step %q: %w", step.ID, err)
			}
		}
	}
	return nil
}

// Numeric TCP endpoints only; no shell, privileged ports, or socket paths.
func reverseTCPPorts(step Step) (int, int, error) {
	devicePort, err := strconv.Atoi(step.Target)
	raw, ok := step.Arguments["host_port"].(float64)
	hostPort := int(raw)
	if err != nil || !ok || raw != float64(hostPort) || devicePort < 1024 || devicePort > 65535 || hostPort < 1024 || hostPort > 65535 {
		return 0, 0, fmt.Errorf("reverse-tcp requires integer device/host TCP ports from 1024 through 65535")
	}
	return devicePort, hostPort, nil
}

func validateCondition(condition Condition) error {
	kind := strings.ToLower(strings.TrimSpace(condition.Kind))
	switch kind {
	case "device-unlocked", "screen-on", "screen-off", "frame-different":
		return nil
	case "capability", "property-equals":
		if strings.TrimSpace(condition.Target) == "" {
			return fmt.Errorf("condition %q requires a target", condition.Kind)
		}
		if kind == "property-equals" && condition.Expected == nil {
			return fmt.Errorf("property-equals condition requires expected")
		}
		return nil
	default:
		return fmt.Errorf("unsupported condition kind %q", condition.Kind)
	}
}

func claimClassForStep(step Step) string {
	if value, ok := step.Arguments["claim_class"].(string); ok {
		switch value {
		case string(strategy.ClaimStatic), string(strategy.ClaimTransition), string(strategy.ClaimAnimation):
			return value
		}
	}
	return string(strategy.ClaimTransition)
}
