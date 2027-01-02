package androidadb

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ReadScreenState reads the power and keyguard state without querying unrelated
// device, application, or network diagnostics. When the keyguard probe's
// window dump also names the focused window, the state keeps that foreground
// package as opportunistic evidence for post-navigation verification.
func (a *Adapter) ReadScreenState(ctx context.Context) (strategy.DeviceState, error) {
	if r, ok := a.runner.(avdRunner); ok && runnerGuest(r.Runner) != nil {
		if _, err := a.ReadWorkspaceDisplay(ctx); err == nil {
			return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
		}
	}
	power, err := a.runner.Run(ctx, "adb", a.args("shell", "dumpsys", "power")...)
	if err != nil {
		return strategy.DeviceState{}, err
	}
	state := strategy.DeviceState{ScreenState: screenState(string(power))}
	state.LockState = a.readLockState(ctx, &state)
	return state, nil
}

// ReadAgentState avoids the broad diagnostics used by ReadState. It reads the
// state fields needed by an active agent turn and reports each unavailable
// field explicitly. Callers that need battery, thermal, properties or exact
// rotation-restoration snapshots must use ReadState instead.
func (a *Adapter) ReadAgentState(ctx context.Context) (strategy.DeviceState, error) {
	return a.ReadAgentStateFields(ctx, strategy.AllAgentStateFields())
}

// ReadAgentStateFields samples only the requested agent fields. Unlike
// ReadState, it never probes battery, thermal, wireless, window metrics, or
// any transport other than this adapter's exact ADB serial.
func (a *Adapter) ReadAgentStateFields(ctx context.Context, fields []string) (strategy.DeviceState, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state := strategy.DeviceState{Unavailable: map[string]string{}}
	requested := make(map[string]bool, len(fields))
	valid := map[string]bool{
		strategy.AgentStateFieldForegroundPackage: true,
		strategy.AgentStateFieldScreenState:       true,
		strategy.AgentStateFieldDisplayMetrics:    true,
		strategy.AgentStateFieldOrientation:       true,
		strategy.AgentStateFieldDreamState:        true,
		strategy.AgentStateFieldLockState:         true,
	}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		if !valid[field] {
			state.Unavailable[field] = "unsupported agent state field"
			continue
		}
		requested[field] = true
	}
	if len(requested) == 0 {
		if len(state.Unavailable) == 0 {
			state.Unavailable = nil
		}
		return state, nil
	}
	type request struct {
		field string
		args  []string
	}
	type result struct {
		request
		output []byte
		err    error
	}
	run := func(probeCtx context.Context, args ...string) ([]byte, error) {
		var output []byte
		var err error
		if bounded, ok := a.runner.(boundedRunner); ok {
			output, err = bounded.RunBounded(probeCtx, "adb", 2*1024*1024, a.args(args...)...)
		} else {
			output, err = a.runner.Run(probeCtx, "adb", a.args(args...)...)
		}
		return output, err
	}
	allCore := []request{
		{field: "foreground_package", args: []string{"shell", "dumpsys", "activity", "activities"}},
		{field: "screen_state", args: []string{"shell", "dumpsys", "power"}},
		{field: "display_metrics", args: []string{"shell", "wm", "size"}},
		{field: "orientation", args: []string{"shell", "dumpsys", "input"}},
		{field: "dream_state", args: []string{"shell", "dumpsys", "dreams"}},
		{field: "lock_state", args: []string{"shell", "dumpsys", "window", "policy"}},
	}
	core := make([]request, 0, len(allCore))
	for _, item := range allCore {
		if requested[item.field] {
			core = append(core, item)
		}
	}
	results := make(chan result, len(core))
	var workers sync.WaitGroup
	for _, item := range core {
		item := item
		workers.Add(1)
		go func() {
			defer workers.Done()
			probeCtx := ctx
			cancelProbe := func() {}
			if item.field == "dream_state" {
				probeCtx, cancelProbe = context.WithTimeout(ctx, 500*time.Millisecond)
			}
			defer cancelProbe()
			output, err := run(probeCtx, item.args...)
			results <- result{request: item, output: output, err: err}
		}()
	}
	workers.Wait()
	close(results)
	outputs := make(map[string][]byte, len(core))
	for item := range results {
		if item.err != nil {
			state.Unavailable[item.field] = "adb " + strings.Join(a.args(item.args...), " ")
			continue
		}
		outputs[item.field] = item.output
	}
	if requested[strategy.AgentStateFieldForegroundPackage] {
		activity := string(outputs[strategy.AgentStateFieldForegroundPackage])
		state.ForegroundPackage = foregroundPackage(activity)
		if state.ForegroundPackage == "" && activity != "" {
			state.Unavailable[strategy.AgentStateFieldForegroundPackage] = "Android foreground activity was not recognized"
		}
	}
	if requested[strategy.AgentStateFieldScreenState] {
		power := string(outputs[strategy.AgentStateFieldScreenState])
		state.ScreenState = screenState(power)
		if state.ScreenState == "" && power != "" {
			state.Unavailable[strategy.AgentStateFieldScreenState] = "Android display power state was not recognized"
		}
	}
	if requested[strategy.AgentStateFieldDisplayMetrics] {
		state.DisplayWidth, state.DisplayHeight = displaySize(string(outputs[strategy.AgentStateFieldDisplayMetrics]))
		if state.DisplayWidth <= 0 || state.DisplayHeight <= 0 {
			state.Unavailable[strategy.AgentStateFieldDisplayMetrics] = "Android display dimensions were not recognized"
		}
	}
	if requested[strategy.AgentStateFieldOrientation] {
		state.Orientation = orientation(string(outputs[strategy.AgentStateFieldOrientation]))
		if state.Orientation == "" {
			rotation, err := run(ctx, "shell", "settings", "get", "system", "user_rotation")
			if err != nil {
				state.Unavailable[strategy.AgentStateFieldOrientation] = "adb " + strings.Join(a.args("shell", "settings", "get", "system", "user_rotation"), " ")
			} else {
				state.Orientation = orientationValue(strings.TrimSpace(string(rotation)))
			}
		}
		if state.Orientation == "" {
			state.Unavailable[strategy.AgentStateFieldOrientation] = "Android display orientation was not recognized"
		} else {
			delete(state.Unavailable, strategy.AgentStateFieldOrientation)
		}
	}
	if dreamOutput, found := outputs[strategy.AgentStateFieldDreamState]; requested[strategy.AgentStateFieldDreamState] && found {
		state.DreamState, state.DreamComponent = dreamState(string(dreamOutput))
		if state.DreamState == "unknown" {
			state.Unavailable[strategy.AgentStateFieldDreamState] = "unrecognized adb dumpsys dreams output"
		} else {
			delete(state.Unavailable, strategy.AgentStateFieldDreamState)
		}
	}
	if lockOutput, found := outputs[strategy.AgentStateFieldLockState]; requested[strategy.AgentStateFieldLockState] && found {
		state.LockState = lockState(string(lockOutput))
		if state.LockState == "" {
			state.LockState = exactBooleanLockState(string(lockOutput))
		}
		if state.LockState != "" {
			delete(state.Unavailable, "lock_state")
		} else {
			state.Unavailable[strategy.AgentStateFieldLockState] = "Android keyguard state was not recognized"
		}
	}
	if requested[strategy.AgentStateFieldLockState] && state.LockState == "" && ctx.Err() == nil {
		for _, command := range [][]string{
			{"shell", "dumpsys", "keyguard"},
			{"shell", "cmd", "statusbar", "is-keyguard-showing"},
			{"shell", "dumpsys", "window"},
		} {
			output, err := run(ctx, command...)
			if err != nil {
				state.Unavailable[strategy.AgentStateFieldLockState] = "adb " + strings.Join(a.args(command...), " ")
				if ctx.Err() != nil {
					break
				}
				continue
			}
			state.LockState = lockState(string(output))
			if state.LockState == "" {
				state.LockState = exactBooleanLockState(string(output))
			}
			if state.LockState != "" {
				delete(state.Unavailable, "lock_state")
				break
			}
			state.Unavailable[strategy.AgentStateFieldLockState] = "Android keyguard state was not recognized"
		}
	}
	if requested[strategy.AgentStateFieldOrientation] {
		if state.Orientation == "" {
			state.Unavailable[strategy.AgentStateFieldOrientation] = "Android display orientation was not recognized"
		} else {
			delete(state.Unavailable, strategy.AgentStateFieldOrientation)
		}
	}
	if len(state.Unavailable) == 0 {
		state.Unavailable = nil
	}
	if err := ctx.Err(); err != nil {
		return state, fmt.Errorf("bounded Android agent-state observation: %w", err)
	}
	return state, nil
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
		enabled := strings.TrimSpace(autoRotate) == "1"
		state.AutoRotate = &enabled
	}
	battery := probe("battery", "shell", "dumpsys", "battery")
	level, charging := batteryState(battery)
	if level < 0 {
		if battery != "" {
			state.Unavailable["battery"] = "adb " + strings.Join(a.args("shell", "dumpsys", "battery"), " ")
		}
	} else {
		state.BatteryLevel = &level
		state.Charging = &charging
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
			state.Properties[name] = strategy.PropertyValue{Value: value, Status: strategy.StatusAvailable, Transport: "android-adb", SourceTransport: a.transport, StateDomain: "android_window." + name, ObservedAt: strategy.TimePtr(observedAt), Confidence: 1}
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

var (
	screenWakefulnessPattern  = regexp.MustCompile(`(?im)^[\t ]*mWakefulness=([A-Za-z]+)[\t \r]*$`)
	screenDisplayPowerPattern = regexp.MustCompile(`(?im)Display Power:\s*state=([A-Za-z]+)`)
	screenInteractivePattern  = regexp.MustCompile(`(?im)^[\t ]*mHalInteractiveModeEnabled=(true|false)[\t \r]*$`)
)

// screenState reports the interactive screen state. Wakefulness is
// authoritative: a sleeping/dozing/dreaming device is off for interaction even
// when Android keeps reporting Display Power: state=ON for ambient/doze
// display, and a not-yet-ready display stays off until it reports ON. Devices
// that omit wakefulness (for example some TV power dumps) fall back to the
// display power state.
func screenState(output string) string {
	wakefulness := ""
	for _, match := range screenWakefulnessPattern.FindAllStringSubmatch(output, -1) {
		value := strings.ToLower(match[1])
		if wakefulness != "" && wakefulness != value {
			return ""
		}
		wakefulness = value
	}
	display := ""
	for _, match := range screenDisplayPowerPattern.FindAllStringSubmatch(output, -1) {
		value := strings.ToUpper(match[1])
		if display != "" && display != value {
			return ""
		}
		display = value
	}
	switch wakefulness {
	case "awake":
		if display == "OFF" {
			return "off"
		}
		return "on"
	case "dreaming":
		// Android TV ambient mode can keep an awake, interactive display while
		// power reports Dreaming. Claim on only with positive interactive
		// evidence; phone/tablet doze states without it remain off.
		interactive := false
		for _, match := range screenInteractivePattern.FindAllStringSubmatch(output, -1) {
			interactive = strings.EqualFold(match[1], "true")
		}
		if display == "ON" && interactive {
			return "on"
		}
		return "off"
	case "asleep", "dozing", "quiescent":
		return "off"
	case "":
		switch display {
		case "ON":
			return "on"
		case "OFF":
			return "off"
		}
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
