package androidadb

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"device-control/strategy"
)

// ReadScreenState reads the power and keyguard state without querying unrelated
// device, application, or network diagnostics.
func (a *Adapter) ReadScreenState(ctx context.Context) (strategy.DeviceState, error) {
	power, err := a.runner.Run(ctx, "adb", a.args("shell", "dumpsys", "power")...)
	if err != nil {
		return strategy.DeviceState{}, err
	}
	return strategy.DeviceState{ScreenState: screenState(string(power)), LockState: a.readLockState(ctx, nil)}, nil
}

var displayRotationLine = regexp.MustCompile(`(?m)^[\t ]*(mRotation|mCurrentRotation)=([^\s]+)`)

// ReadDisplayRotation reads default-display rotation from Window Manager.
// Older Android versions only report mCurrentRotation in the display section.
func (a *Adapter) ReadDisplayRotation(ctx context.Context) (string, error) {
	output, err := a.readWindowDump(ctx, "displays")
	if err != nil {
		return "", err
	}
	display, err := defaultWindowDisplay(output)
	if err != nil {
		return "", err
	}
	return windowDisplayRotation(display)
}

func defaultWindowDisplay(output string) (string, error) {
	headers := unlockDisplayHeader.FindAllStringSubmatchIndex(output, -1)
	var display string
	for i, header := range headers {
		if output[header[2]:header[3]] != "0" {
			continue
		}
		end := len(output)
		if i+1 < len(headers) {
			end = headers[i+1][0]
		}
		if display != "" {
			return "", fmt.Errorf("default Android display rotation is ambiguous")
		}
		display = output[header[1]:end]
	}
	if display == "" {
		return "", fmt.Errorf("default Android display is unavailable")
	}
	return display, nil
}

func windowDisplayRotation(display string) (string, error) {
	readings := map[string][]string{}
	for _, match := range displayRotationLine.FindAllStringSubmatch(display, -1) {
		readings[match[1]] = append(readings[match[1]], match[2])
	}
	rotation := readings["mRotation"]
	if len(rotation) == 0 {
		rotation = readings["mCurrentRotation"]
	}
	if len(rotation) == 1 {
		switch rotation[0] {
		case "0", "ROTATION_0":
			return "0", nil
		case "1", "ROTATION_90":
			return "1", nil
		case "2", "ROTATION_180":
			return "2", nil
		case "3", "ROTATION_270":
			return "3", nil
		}
	}
	return "", fmt.Errorf("default Android display rotation is unavailable")
}

func (a *Adapter) ReadState(ctx context.Context) (strategy.DeviceState, error) {
	// A stale ADB transport can remain listed as connected while a shell
	// command blocks indefinitely. Bound the whole observation so another
	// transport can be tried and caller cancellation remains effective.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	state := strategy.DeviceState{Unavailable: map[string]string{}}
	probe := func(field string, args ...string) string {
		out, err := a.runner.Run(ctx, "adb", a.args(args...)...)
		if err != nil {
			state.Unavailable[field] = "adb " + strings.Join(a.args(args...), " ")
			return ""
		}
		return string(out)
	}
	state.WirelessDebugging = a.readWirelessDebuggingState(ctx)
	if state.WirelessDebugging == nil {
		state.Unavailable["wireless_debugging"] = "Android version and wireless debugging state could not be determined"
	}
	activity := probe("foreground_package", "shell", "dumpsys", "activity", "activities")
	state.ForegroundPackage = foregroundPackage(activity)
	if state.ForegroundPackage == "" && activity != "" {
		state.Unavailable["foreground_package"] = "adb " + strings.Join(a.args("shell", "dumpsys", "activity", "activities"), " ")
	}
	power := probe("screen_state", "shell", "dumpsys", "power")
	state.ScreenState = screenState(power)
	if state.ScreenState == "" && power != "" {
		state.Unavailable["screen_state"] = "adb " + strings.Join(a.args("shell", "dumpsys", "power"), " ")
	}
	state.LockState = a.readLockState(ctx, &state)
	input := probe("orientation", "shell", "dumpsys", "input")
	state.Orientation = orientation(input)
	if state.Orientation == "" && input != "" {
		state.Unavailable["orientation"] = "adb " + strings.Join(a.args("shell", "dumpsys", "input"), " ")
	}
	rotation := strings.TrimSpace(probe("rotation_setting", "shell", "settings", "get", "system", "user_rotation"))
	state.RotationSettings = map[string]string{}
	if rotation == "null" || rotation == "0" || rotation == "1" || rotation == "2" || rotation == "3" {
		state.RotationSettings["user_rotation"] = rotation
	}
	if state.Orientation == "" {
		state.Orientation = orientationValue(rotation)
		if state.Orientation != "" {
			delete(state.Unavailable, "orientation")
		}
	}
	autoRotate := probe("auto_rotate", "shell", "settings", "get", "system", "accelerometer_rotation")
	if value := strings.TrimSpace(autoRotate); value == "0" || value == "1" || value == "null" {
		state.RotationSettings["accelerometer_rotation"] = value
	}
	if strings.TrimSpace(autoRotate) == "0" || strings.TrimSpace(autoRotate) == "1" {
		state.AutoRotate = strings.TrimSpace(autoRotate) == "1"
		state.AutoRotateKnown = true
	}
	battery := probe("battery", "shell", "dumpsys", "battery")
	state.BatteryLevel, state.Charging = batteryState(battery)
	if state.BatteryLevel < 0 {
		if battery != "" {
			state.Unavailable["battery"] = "adb " + strings.Join(a.args("shell", "dumpsys", "battery"), " ")
		}
	} else {
		state.ChargingKnown = true
	}
	thermal := probe("thermal_status", "shell", "dumpsys", "thermalservice")
	state.ThermalStatus = thermalState(thermal)
	if state.ThermalStatus == "" && thermal != "" {
		state.Unavailable["thermal_status"] = "adb " + strings.Join(a.args("shell", "dumpsys", "thermalservice"), " ")
	}
	size := probe("display_metrics", "shell", "wm", "size")
	state.DisplayWidth, state.DisplayHeight = displaySize(size)
	density := probe("display_density", "shell", "wm", "density")
	state.DisplayDensity = displayDensity(density)
	if state.DisplayWidth <= 0 || state.DisplayHeight <= 0 {
		state.Unavailable["display_metrics"] = "adb " + strings.Join(a.args("shell", "wm", "size"), " ")
	}
	if state.DisplayDensity <= 0 {
		state.Unavailable["display_density"] = "adb " + strings.Join(a.args("shell", "wm", "density"), " ")
	}
	window, windowErr := a.readWindowMetrics(ctx)
	metrics, metricsAvailable := parseWindowMetrics(window, state.DisplayWidth, state.DisplayHeight)
	if windowErr != nil {
		state.Unavailable["android_window_metrics"] = windowErr.Error()
	} else if metricsAvailable {
		state.Properties = map[string]strategy.PropertyValue{}
		observedAt := time.Now().UTC()
		for name, value := range metrics.Values() {
			state.Properties[name] = strategy.PropertyValue{Value: value, Status: strategy.StatusAvailable, Transport: "android-adb", SourceTransport: a.transport, StateDomain: "android_window." + name, ObservedAt: observedAt, Confidence: 1}
		}
	} else {
		state.Unavailable["android_window_metrics"] = "Android window inset and IME sources were not found in the bounded dumpsys window output"
	}
	// Keep the bounded, additive dreams probe last so it cannot consume the
	// caller's remaining budget before any existing state fields are read.
	dreamStateValue, dreamComponent, unavailableDreamState := probeDreamState(ctx, a.runner, a.args("shell", "dumpsys", "dreams"), dreamStateProbeTimeout)
	state.DreamState, state.DreamComponent = dreamStateValue, dreamComponent
	if unavailableDreamState != "" {
		state.Unavailable["dream_state"] = unavailableDreamState
	}
	if len(state.Unavailable) == 0 {
		state.Unavailable = nil
	}
	if err := ctx.Err(); err != nil {
		return state, fmt.Errorf("android device state observation: %w", err)
	}
	return state, nil
}

func foregroundPackage(output string) string {
	if top := topResumedComponent(output); top != "" {
		return strings.SplitN(top, "/", 2)[0]
	}
	matches := regexp.MustCompile(`(?i)(?:mResumedActivity|ResumedActivity):.*?\s(?:u\d+\s+)?([A-Za-z0-9._]+)/(?:[A-Za-z0-9.$_]+)`).FindAllStringSubmatch(output, -1)
	pkg := ""
	for _, match := range matches {
		if pkg != "" && pkg != match[1] {
			return ""
		}
		pkg = match[1]
	}
	return pkg
}

func screenState(output string) string {
	if regexp.MustCompile(`(?i)(Display Power|mWakefulness).*?(ON|Awake)`).MatchString(output) {
		return "on"
	}
	if regexp.MustCompile(`(?i)(Display Power|mWakefulness).*?(OFF|Asleep|Dozing)`).MatchString(output) {
		return "off"
	}
	return ""
}

var (
	unlockPowerField    = regexp.MustCompile(`(?m)^[\t ]*(mWakefulness|mWakefulnessChanging|mDisplayReady|mHalInteractiveModeEnabled|Display Power: state)=([^\s]+)[\t \r]*$`)
	unlockDisplayHeader = regexp.MustCompile(`(?m)^[\t ]*Display: mDisplayId=([0-9]+)\b`)
	unlockDisplayPolicy = regexp.MustCompile(`(?m)^[\t ]*mAwake=true mScreenOnEarly=true mScreenOnFully=true[\t \r]*$`)
)

// unlockDisplayReady requires positive power evidence. A display can report
// ON during Doze, and wakefulness can switch to Awake before input is ready.
func (a *Adapter) unlockDisplayReady(ctx context.Context) bool {
	output, err := a.runner.Run(ctx, "adb", a.args("shell", "dumpsys", "power")...)
	if err != nil {
		return false
	}
	fields := make(map[string]string)
	for _, match := range unlockPowerField.FindAllStringSubmatch(string(output), -1) {
		if value, ok := fields[match[1]]; ok && value != match[2] {
			return false
		}
		fields[match[1]] = match[2]
	}
	if fields["mWakefulness"] != "Awake" || fields["mWakefulnessChanging"] != "false" ||
		fields["mHalInteractiveModeEnabled"] != "true" {
		return false
	}
	display, ready := fields["Display Power: state"], fields["mDisplayReady"]
	if display != "" && display != "ON" || ready != "" && ready != "true" {
		return false
	}
	if display == "ON" && ready == "true" {
		return true
	}

	// Android versions with per-display power groups can omit the legacy
	// display fields. Check the default display's independent draw state.
	output, err = a.runner.Run(ctx, "adb", a.args("shell", "dumpsys", "window", "displays")...)
	if err != nil {
		return false
	}
	headers := unlockDisplayHeader.FindAllSubmatchIndex(output, -1)
	for i, header := range headers {
		if string(output[header[2]:header[3]]) == "0" {
			end := len(output)
			if i+1 < len(headers) {
				end = headers[i+1][0]
			}
			return unlockDisplayPolicy.Match(output[header[1]:end])
		}
	}
	return false
}

func orientation(output string) string {
	match := regexp.MustCompile(`(?i)(?:mCurrentRotation|SurfaceOrientation)\s*[:=]\s*(\d)`).FindStringSubmatch(output)
	if len(match) != 2 {
		return ""
	}
	values := map[string]string{"0": "portrait", "1": "landscape", "2": "reverse-portrait", "3": "reverse-landscape"}
	return values[match[1]]
}

func orientationValue(output string) string {
	value := strings.TrimSpace(output)
	if match := regexp.MustCompile(`\d`).FindString(value); match != "" {
		return map[string]string{"0": "portrait", "1": "landscape", "2": "reverse-portrait", "3": "reverse-landscape"}[match]
	}
	return ""
}

func batteryState(output string) (int, bool) {
	level := -1
	if match := regexp.MustCompile(`(?m)^\s*level:\s*(\d+)`).FindStringSubmatch(output); len(match) == 2 {
		level, _ = strconv.Atoi(match[1])
	}
	charging := regexp.MustCompile(`(?mi)^\s*(?:AC powered|USB powered|Wireless powered):\s*true`).MatchString(output)
	return level, charging
}

func thermalState(output string) string {
	match := regexp.MustCompile(`(?i)(?:status|thermal status)\s*[:=]\s*([A-Za-z0-9_-]+)`).FindStringSubmatch(output)
	if len(match) == 2 {
		return strings.ToLower(match[1])
	}
	return ""
}

func displaySize(output string) (int, int) {
	match := regexp.MustCompile(`(\d+)x(\d+)`).FindStringSubmatch(output)
	if len(match) != 3 {
		return 0, 0
	}
	width, _ := strconv.Atoi(match[1])
	height, _ := strconv.Atoi(match[2])
	return width, height
}

func displayDensity(output string) int {
	match := regexp.MustCompile(`(\d+)`).FindStringSubmatch(output)
	if len(match) != 2 {
		return 0
	}
	density, _ := strconv.Atoi(match[1])
	return density
}
