package androidadb

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var adbLiteral = regexp.MustCompile("^[A-Za-z0-9_:@%+,./-]+$")

func shellArgument(value string) string {
	if adbLiteral.MatchString(value) {
		return value
	}
	return shellQuote(value)
}

func (a *Adapter) Actuate(ctx context.Context, event strategy.Actuation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if event.Pointer != nil {
		return a.pointer(ctx, *event.Pointer)
	}
	if event.Key != nil {
		if !strategy.ValidAndroidKey(event.Key.Key) {
			return fmt.Errorf("invalid Android key")
		}
		_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "keyevent", event.Key.Key)...)
		return err
	}
	if event.Text != "" {
		text := strings.NewReplacer("%", "%%", " ", "%s").Replace(event.Text)
		_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "text", shellArgument(text))...)
		return err
	}
	if event.Package != "" && (len(event.Package) > 256 || !applicationIdentityPattern.MatchString(event.Package)) {
		return fmt.Errorf("invalid Android package")
	}
	var args []string
	switch event.Action {
	case "swipe":
		parts := strings.Split(event.Value, ",")
		if len(parts) != 4 && len(parts) != 5 {
			return fmt.Errorf("swipe requires start x,y, end x,y, and optional duration")
		}
		for _, part := range parts {
			if _, err := strconv.ParseUint(part, 10, 31); err != nil {
				return fmt.Errorf("invalid swipe coordinate or duration")
			}
		}
		args = append([]string{"shell", "input", "swipe"}, parts...)
	case "scroll-to":
		startYFraction, endYFraction := .8, .2
		if event.Direction == "up" {
			startYFraction, endYFraction = endYFraction, startYFraction
		} else if event.Direction != "" && event.Direction != "down" {
			return fmt.Errorf("scroll direction must be up or down")
		}
		display, err := a.readInputDisplay(ctx)
		if err != nil {
			return err
		}
		startX, startY, _ := display.normalizedPixels(.5, startYFraction)
		endX, endY, _ := display.normalizedPixels(.5, endYFraction)
		args = append(args, "shell", "input", "swipe", strconv.Itoa(startX), strconv.Itoa(startY), strconv.Itoa(endX), strconv.Itoa(endY), "400")
	case "pinch":
		return &strategy.AvailabilityError{Reason: "multi-touch is unavailable on this ADB adapter", NextAction: "Use a strategy that declares multi-touch."}
	case "install":
		// Reinstall in place so update_migration preserves application data and
		// the same verb is safe when a prior chapter already installed the APK.
		args = append(args, "install", "-r", event.Value)
	case "launch":
		output, err := a.launchPackage(ctx, event.Package)
		if event.Output != nil {
			*event.Output = output
		}
		return err
	case "settings-open":
		action, ok := strategy.AndroidSettingsAction(event.Value)
		if !ok {
			return fmt.Errorf("settings-open requires a supported Android settings route")
		}
		args = append(args, "shell", "am", "start", "-a", action)
	case "stop":
		args = append(args, "shell", "am", "force-stop", event.Package)
	case "uninstall":
		args = append(args, "shell", "pm", "uninstall", event.Package)
	case "clear-data":
		args = append(args, "shell", "pm", "clear", event.Package)
	case "grant-permission", "revoke-permission":
		if len(event.Permission) > 256 || !applicationIdentityPattern.MatchString(event.Permission) {
			return fmt.Errorf("invalid Android permission")
		}
		verb := "grant"
		if event.Action == "revoke-permission" {
			verb = "revoke"
		}
		args = append(args, "shell", "pm", verb, event.Package, event.Permission)

	case "rotate":
		return a.rotate(ctx, event.Value)
	case "network":
		return a.network(ctx, event.Value)
	case "bluetooth", "airplane-mode":
		return a.radio(ctx, event)
	case "screen":
		switch strings.ToLower(strings.TrimSpace(event.Value)) {
		case "wake":
			return a.SetScreenState(ctx, "on")
		case "sleep":
			return a.SetScreenState(ctx, "off")
		case "unlock":
			_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "keyevent", "KEYCODE_WAKEUP")...)
			if err != nil {
				return err
			}
			_, err = a.runner.Run(ctx, "adb", a.args("shell", "input", "keyevent", "KEYCODE_MENU")...)
			return err
		default:
			return fmt.Errorf("screen action requires wake, sleep, or unlock")
		}
	case "deep-link":
		if strings.TrimSpace(event.Value) == "" {
			return fmt.Errorf("deep-link action requires a URI")
		}
		args = append(args, "shell", "am", "start", "-a", "android.intent.action.VIEW", "-d", shellArgument(event.Value))
		if event.Package != "" {
			args = append(args, "-p", event.Package)
		}
	case "share":
		if strings.TrimSpace(event.Value) == "" {
			return fmt.Errorf("share action requires text")
		}
		args = append(args, "shell", "am", "start", "-a", "android.intent.action.SEND", "-c", "android.intent.category.DEFAULT", "-t", "text/plain")
		if event.Package != "" {
			args = append(args, "-p", event.Package)
		}
		// Keep the package restriction before the string extra. Android's
		// ActivityTaskManager shell parser can otherwise consume the first
		// word of a multi-word extra as the package value.
		args = append(args, "--es", "android.intent.extra.TEXT", shellQuote(event.Value))
	case "semantic-target":
		return fmt.Errorf("semantic-target is resolver-scoped; execute it through the flow resolver")

	case "semantic-assert":
		return a.assertSemantic(ctx, event)
	case "package-state":
		return a.assertPackage(ctx, event)
	case "device-logs":
		if event.Value == "crash" {
			return a.crashLogs(ctx, event)
		}
		if event.Package != "" {
			output, err := a.ReadApplicationLogs(ctx, event.Package)
			if err == nil && event.Output != nil {
				*event.Output = output
			}
			return err
		}
		args = []string{"logcat", "-d", "-v", "epoch"}
	case "framework-logs":
		return a.frameworkLogs(ctx, event)
	case "logcat-start":
		args = append(args, "logcat", "-c")
	case "logcat-stop":
		args = append(args, "logcat", "-d", "-v", "epoch")
	case "clock-sample":
		args = append(args, "shell", "date", "+%s.%N")
	case "screenshot":
		args = append(args, "exec-out", "screencap", "-p")
	case "clipboard-read":
		args = append(args, "shell", "cmd", "clipboard", "get")
	case "clipboard-write":
		if event.Value == "" {
			return fmt.Errorf("clipboard-write requires text")
		}
		args = append(args, "shell", "cmd", "clipboard", "set", shellArgument(event.Value))
	case "screenrecord":
		return fmt.Errorf("screenrecord is session-scoped; use recording-start and recording-stop")
	default:
		return fmt.Errorf("unsupported adb action %q", event.Action)
	}

	out, err := a.runner.Run(ctx, "adb", a.args(args...)...)
	if err != nil {
		return fmt.Errorf("adb %s: %w", event.Action, err)
	}
	if event.Action == "screenshot" {
		var decodeErr error
		out, _, _, decodeErr = validateCapturedImage(out)
		if decodeErr != nil {
			return fmt.Errorf("decode adb screenshot: %w", decodeErr)
		}
	}
	if event.Output != nil && (event.Action == "device-logs" || event.Action == "logcat-stop" || event.Action == "clock-sample" || event.Action == "screenshot" || event.Action == "clipboard-read") {
		*event.Output = out
	}
	return nil
}

func (a *Adapter) pointer(ctx context.Context, point strategy.PointerEvent) error {
	// Empty kind is the native default tap. Never degrade unknown gestures into an accidental press.
	switch point.Kind {
	case "", "tap", "semantic-target", "double-tap", "long-press", "drag", "fling", "swipe":
	default:
		return &strategy.UnsupportedCapabilityError{Capability: strategy.CapInput, Operation: point.Kind}
	}
	if !point.Normalized && !validPixel(point.X, point.Y) {
		return fmt.Errorf("invalid pointer position")
	}
	x, y := int(point.X), int(point.Y)
	var display inputDisplay
	var err error
	if point.Width != 0 || point.Height != 0 {
		// Use the same transport for the fresh visible-display check and
		// dispatch. wm size alone does not reflect current rotation.
		a, err = a.ForWorkspaceOperation(ctx)
		if err != nil {
			return err
		}
		visible, err := a.ReadWorkspaceDisplay(ctx)
		if err != nil {
			return err
		}
		if visible.Width != point.Width || visible.Height != point.Height {
			return fmt.Errorf("%w: recorded %dx%d, current %dx%d", strategy.ErrInputFrame, point.Width, point.Height, visible.Width, visible.Height)
		}
		display = inputDisplay{visible.Width, visible.Height}
		if !point.Normalized && (x < 0 || y < 0 || x >= display.width || y >= display.height) {
			return fmt.Errorf("recorded pointer coordinates exceed the screen")
		}
	} else if point.Normalized {
		display, err = a.readInputDisplay(ctx)
		if err != nil {
			return err
		}
	}
	if point.Normalized {
		x, y, err = display.normalizedPixels(point.X, point.Y)
		if err != nil {
			return err
		}
	}
	args := []string{"shell", "input", "tap", strconv.Itoa(x), strconv.Itoa(y)}
	switch point.Kind {
	case "long-press":
		args = []string{"shell", "input", "swipe", strconv.Itoa(x), strconv.Itoa(y), strconv.Itoa(x), strconv.Itoa(y), strconv.Itoa(maxInt(point.DurationMS, 800))}
	case "drag", "fling", "swipe":
		endX, endY, parseErr := parsePointerEnd(point.Button)
		if parseErr != nil {
			return parseErr
		}
		if !point.Normalized && (!validPixel(endX, endY) || point.Width != 0 && (endX >= float64(point.Width) || endY >= float64(point.Height))) {
			return fmt.Errorf("invalid swipe endpoint")
		}
		finalEndX, finalEndY := int(endX), int(endY)
		if point.Normalized {
			finalEndX, finalEndY, parseErr = display.normalizedPixels(endX, endY)
			if parseErr != nil {
				return parseErr
			}
		}
		args = []string{"shell", "input", "swipe", strconv.Itoa(x), strconv.Itoa(y), strconv.Itoa(finalEndX), strconv.Itoa(finalEndY), strconv.Itoa(maxInt(point.DurationMS, 300))}
	}
	if point.Kind == "double-tap" {
		if _, err = a.runner.Run(ctx, "adb", a.args(args...)...); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	_, err = a.runner.Run(ctx, "adb", a.args(args...)...)
	return err
}

func validPixel(x, y float64) bool { return x >= 0 && x < math.MaxInt32 && y >= 0 && y < math.MaxInt32 }

func (a *Adapter) rotate(ctx context.Context, value string) error {
	// Refuse mutation if exact recovery cannot be captured. Normalized
	// orientation alone cannot distinguish an absent setting from zero.
	baseline, err := a.ReadState(ctx)
	if err != nil || len(baseline.RotationSettings) != 2 {
		return fmt.Errorf("rotation requires exact raw settings for recovery")
	}
	rotation, ok := strategy.AndroidRotation(value)
	if !ok {
		return fmt.Errorf("rotation must be portrait, landscape, 180, or 270")
	}
	_, err = a.runner.Run(ctx, "adb", a.args("shell", "settings", "put", "system", "accelerometer_rotation", "0")...)
	if err != nil {
		return err
	}
	_, err = a.runner.Run(ctx, "adb", a.args("shell", "settings", "put", "system", "user_rotation", rotation)...)
	return err
}

func (a *Adapter) network(ctx context.Context, value string) error {
	var service, airplane string
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "online":
		service, airplane = "enable", "disable"
	case "offline":
		service, airplane = "disable", "enable"
	default:
		return fmt.Errorf("network action requires offline or online")
	}
	for _, radio := range []string{"wifi", "data"} {
		if _, err := a.runner.Run(ctx, "adb", a.args("shell", "svc", radio, service)...); err != nil {
			// Images without svc use the inverse airplane-mode setting.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if _, fallback := a.runner.Run(ctx, "adb", a.args("shell", "cmd", "connectivity", "airplane-mode", airplane)...); fallback != nil {
				return fmt.Errorf("network control unavailable: adb svc %s: %v; adb cmd connectivity airplane-mode: %w", radio, err, fallback)
			}
			return nil
		}
	}
	return nil
}

func (a *Adapter) radio(ctx context.Context, event strategy.Actuation) error {
	state := strings.ToLower(strings.TrimSpace(event.Value))
	if state != "online" && state != "offline" && state != "enable" && state != "disable" {
		return fmt.Errorf("%s action requires online, offline, enable, or disable", event.Action)
	}
	if event.Action == "bluetooth" {
		enabled := "enable"
		if state == "offline" || state == "disable" {
			enabled = "disable"
		}
		_, err := a.runner.Run(ctx, "adb", a.args("shell", "svc", "bluetooth", enabled)...)
		if err != nil {
			_, fallbackErr := a.runner.Run(ctx, "adb", a.args("shell", "cmd", "bluetooth_manager", enabled)...)
			if fallbackErr != nil {
				return fmt.Errorf("bluetooth unavailable: adb svc bluetooth: %v; adb cmd bluetooth_manager: %w", err, fallbackErr)
			}
		}
		return nil
	}
	value := "1"
	if state == "online" || state == "disable" {
		value = "0"
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "settings", "put", "global", "airplane_mode_on", value)...); err != nil {
		return err
	}
	broadcastState := "false"
	if value == "1" {
		broadcastState = "true"
	}
	_, err := a.runner.Run(ctx, "adb", a.args("shell", "am", "broadcast", "-a", "android.intent.action.AIRPLANE_MODE", "--ez", "state", broadcastState)...)
	return err
}

func (a *Adapter) assertSemantic(ctx context.Context, event strategy.Actuation) error {
	tree, err := a.runner.Run(ctx, "adb", a.args("exec-out", "uiautomator", "dump", "/dev/stdout")...)
	if err != nil {
		return err
	}
	values, resolveErr := findSemanticNode(tree, event.Value)
	if resolveErr != nil {
		return resolveErr
	}
	if strings.TrimSpace(event.Expected) == "" {
		return fmt.Errorf("semantic assertion for %q requires expected text", event.Value)
	}
	for _, key := range []string{"text", "content-desc", "hint-text"} {
		if values[key] == event.Expected {
			return nil
		}
	}
	return strategy.ErrTextMismatch
}

func (a *Adapter) assertPackage(ctx context.Context, event strategy.Actuation) error {
	if event.Value != "present" && event.Value != "absent" {
		return fmt.Errorf("package-state action requires expected present or absent")
	}
	state, err := a.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: "package-state", Package: event.Package})
	if err != nil {
		return err
	}
	if state.Status != strategy.StatusAvailable {
		return fmt.Errorf("package %q state does not match %s", event.Package, event.Value)
	}
	switch {
	case event.Value == "absent" && state.Installed:
		return fmt.Errorf("package %q is still installed", event.Package)
	case event.Value == "present" && !state.Installed:
		return fmt.Errorf("package %q is not installed", event.Package)
	}
	return nil
}

func (a *Adapter) crashLogs(ctx context.Context, event strategy.Actuation) error {
	if !applicationIdentityPattern.MatchString(event.Package) {
		return fmt.Errorf("crash logs require one exact package identity")
	}
	out, err := a.runner.Run(ctx, "adb", a.args("logcat", "-b", "crash", "-d", "-v", "brief", "-t", "500")...)
	if err != nil || len(out) > 1024*1024 {
		return fmt.Errorf("bounded crash buffer is unavailable")
	}
	filtered := packageJavaCrashes(string(out), event.Package)
	if len(filtered) == 0 {
		return fmt.Errorf("no matching Java crash in the bounded recent buffer; other crash types and older exits remain unknown")
	}
	if event.Output != nil {
		*event.Output = filtered
	}
	return nil

}

func (a *Adapter) frameworkLogs(ctx context.Context, event strategy.Actuation) error {
	if !validExactAndroidComponent(event.Component) {
		return fmt.Errorf("framework-logs requires an exact package/class component")
	}
	if event.LogTag != "ActivityManager" && event.LogTag != "AccessibilityManagerService" {
		return fmt.Errorf("framework-logs supports only ActivityManager or AccessibilityManagerService tags")
	}
	priority := event.LogPriority
	if priority == "" {
		priority = "W"
	}
	if priority != "W" && priority != "I" {
		return fmt.Errorf("framework-logs priority must be W or I")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	bounded, ok := a.runner.(boundedRunner)
	if !ok {
		return fmt.Errorf("bounded framework log output is unsupported by this runner")
	}
	// Android logcat treats the tag priority as a minimum: I includes
	// Info and higher. W remains the default and the only non-opt-in mode.
	out, err := bounded.RunBounded(probeCtx, "adb", 256*1024, a.args("logcat", "-d", "-v", "epoch", "-t", "250", "-s", event.LogTag+":"+priority)...)
	if err != nil {
		return fmt.Errorf("bounded framework log read failed: %w", err)
	}
	matched := filterExactComponentLogLines(string(out), event.Component)
	if event.Output != nil {
		*event.Output = summarizeFrameworkLogMatches(event.Component, event.LogTag, priority, matched)
	}
	return nil

}
func maxInt(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func parsePointerEnd(value string) (float64, float64, error) {
	parts := strings.Split(value, ",")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("pointer gesture requires end coordinates")
	}
	x, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0, 0, err
	}
	y, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return 0, 0, err
	}
	return x, y, nil
}

type inputDisplay struct {
	width, height int
}

var inputDisplaySize = regexp.MustCompile(`(?m)^[[:blank:]]*(Physical|Override) size: (\d+)x(\d+)`)

func (a *Adapter) readInputDisplay(ctx context.Context) (inputDisplay, error) {
	out, err := a.runner.Run(ctx, "adb", a.args("shell", "wm", "size")...)
	if err != nil {
		return inputDisplay{}, fmt.Errorf("read display metrics: %w", err)
	}
	var physical inputDisplay
	for _, match := range inputDisplaySize.FindAllStringSubmatch(string(out), -1) {
		width, widthErr := strconv.Atoi(match[2])
		height, heightErr := strconv.Atoi(match[3])
		if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
			return inputDisplay{}, fmt.Errorf("display metrics contained an invalid size")
		}
		if match[1] == "Override" {
			return inputDisplay{width, height}, nil
		}
		physical = inputDisplay{width, height}
	}
	if physical.width == 0 {
		return inputDisplay{}, fmt.Errorf("display metrics did not contain a size")
	}
	return physical, nil
}

func (d inputDisplay) normalizedPixels(x, y float64) (int, int, error) {
	if math.IsNaN(x) || math.IsNaN(y) || x < 0 || x > 1 || y < 0 || y > 1 {
		return 0, 0, fmt.Errorf("normalized pointer coordinates must be between 0 and 1")
	}
	return min(int(x*float64(d.width)), d.width-1), min(int(y*float64(d.height)), d.height-1), nil
}
