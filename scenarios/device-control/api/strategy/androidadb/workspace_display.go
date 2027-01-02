package androidadb

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var ErrWorkspaceDisplayUnavailable = strategy.ErrWorkspaceDisplayUnavailable
var ErrWorkspaceDisplayUnready = strategy.ErrWorkspaceDisplayUnready

// WorkspaceDisplay aliases the strategy contract type, so an Adapter satisfies
// strategy.DisplayReader/TVDisplayReader without exposing a second type.
type WorkspaceDisplay = strategy.WorkspaceDisplay

const (
	workspacePowerProbe  = "dumpsys power | grep -E 'Display Power|mWakefulness|mHalInteractiveModeEnabled|mDisplayReady'"
	workspacePolicyProbe = "dumpsys window policy | grep -iE 'keyguard|showing'"
	workspaceWindowProbe = "dumpsys window displays | grep -E 'Display: mDisplayId=| cur=|^[[:blank:]]*(mRotation|mCurrentRotation)='"

	// Markers delimit sections in the single bounded shell transaction. They
	// are echoed before each filtered dump so the parser can tell an empty
	// probe from a missing one without trusting exit codes from individual
	// greps (a grep with no matches exits nonzero on some firmware).
	workspaceDisplayMarkerPolicy = "__VROOLI_WORKSPACE_POLICY__"
	workspaceDisplayMarkerWindow = "__VROOLI_WORKSPACE_WINDOW__"
	workspaceDisplayMarkerPower  = "__VROOLI_WORKSPACE_POWER__"
	workspaceDisplayMarkerEngine = "__VROOLI_WORKSPACE_ENGINE__"

	workspaceDisplayProbeLimit = 128 << 10
)

var workspaceDisplaySize = regexp.MustCompile(`\bcur=([0-9]+)x([0-9]+)\b`)

type workspaceDisplayProbe struct {
	name    string
	marker  string
	command string
}

// workspaceDisplayProbes declares the read-only display probes one call needs.
// A TV reads the display engine's power state instead of the generic text
// power dump because its protobuf fast path plus engine rejection is enough
// to classify ready/unready; the text power dump stays a fallback.
func workspaceDisplayProbes(tv bool) []workspaceDisplayProbe {
	probes := []workspaceDisplayProbe{
		{name: "policy", marker: workspaceDisplayMarkerPolicy, command: workspacePolicyProbe},
		{name: "window", marker: workspaceDisplayMarkerWindow, command: workspaceWindowProbe},
	}
	if tv {
		return append(probes, workspaceDisplayProbe{name: "engine", marker: workspaceDisplayMarkerEngine, command: workspaceTVDisplayPowerProbe})
	}
	return append(probes, workspaceDisplayProbe{name: "power", marker: workspaceDisplayMarkerPower, command: workspacePowerProbe})
}

// workspaceDisplayScript compiles the declared probes into one shell command
// with explicit section markers and an always-zero final status. It replaces
// up to four separate wireless ADB shell transactions per display check.
func workspaceDisplayScript(tv bool) string {
	var script strings.Builder
	for _, probe := range workspaceDisplayProbes(tv) {
		script.WriteString("echo ")
		script.WriteString(probe.marker)
		script.WriteString("\n")
		script.WriteString(probe.command)
		script.WriteString("\n")
	}
	script.WriteString("true")
	return script.String()
}

// parseWorkspaceDisplayProbes splits a marker-delimited transaction output into
// named sections. Anything before the first marker is ignored, trailing CR
// from PTY devices is stripped, and a missing marker leaves its section empty
// so callers fail closed rather than reading an earlier probe's bytes.
func parseWorkspaceDisplayProbes(output string, tv bool) map[string]string {
	markers := make(map[string]string, 3)
	for _, probe := range workspaceDisplayProbes(tv) {
		markers[probe.marker] = probe.name
	}
	sections := make(map[string]string, len(markers))
	active := ""
	var lines []string
	flush := func() {
		if active == "" || len(lines) == 0 {
			lines = nil
			return
		}
		sections[active] = strings.Join(lines, "\n") + "\n"
		lines = nil
	}
	for _, raw := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if name, ok := markers[line]; ok {
			flush()
			active = name
			continue
		}
		if active == "" {
			continue
		}
		lines = append(lines, line)
	}
	flush()
	return sections
}

func (a *Adapter) ReadWorkspaceDisplay(ctx context.Context) (WorkspaceDisplay, error) {
	return a.readWorkspaceDisplay(ctx, false)
}

// ReadWorkspaceTVDisplay uses the Android TV fast power probes and retains
// the complete text guard as a fallback on firmware with different dumps.
func (a *Adapter) ReadWorkspaceTVDisplay(ctx context.Context) (WorkspaceDisplay, error) {
	return a.readWorkspaceDisplay(ctx, true)
}

func (a *Adapter) readWorkspaceDisplay(ctx context.Context, tv bool) (WorkspaceDisplay, error) {
	scoped, err := a.ForWorkspaceOperation(ctx)
	if err != nil {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	if guest := scoped.pinnedGuest(); guest != nil {
		display, err := guest.display.read(ctx, scoped)
		if err != ErrWorkspaceDisplayUnavailable || ctx.Err() != nil {
			return display, err
		}
	}

	// Read fresh evidence for each operation. The text probes share one
	// bounded shell transaction. A TV additionally runs the protobuf power
	// probe concurrently so the fast path needs two shell calls rather than
	// four; the text power fallback runs only when both fast sources are
	// inconclusive.
	script := workspaceDisplayScript(tv)
	var combined []byte
	var powerDump []byte
	if tv {
		transaction := make(chan []byte, 1)
		go func() {
			transaction <- scoped.readWorkspaceDisplayProbeLimited(ctx, workspaceDisplayProbeLimit, "shell", script)
		}()
		powerDump = scoped.readWorkspaceDisplayProbe(ctx, "shell", "-T", "dumpsys", "power", "--proto")
		combined = <-transaction
	} else {
		combined = scoped.readWorkspaceDisplayProbeLimited(ctx, workspaceDisplayProbeLimit, "shell", script)
	}
	sections := parseWorkspaceDisplayProbes(string(combined), tv)
	powerErr := workspacePowerReady(sections["power"])
	if tv {
		powerErr = scoped.readWorkspaceTVPower(ctx, powerDump, sections["engine"])
	}
	// Classify positive evidence of a locked or sleeping display even if
	// the vendor's display dump is incomplete.
	if err := workspaceScreenReady(powerErr, sections["policy"]); err != nil {
		return WorkspaceDisplay{}, err
	}
	return parseWorkspaceDisplayGeometry(sections["window"])
}

func (a *Adapter) readWorkspaceDisplayProbe(ctx context.Context, args ...string) []byte {
	return a.readWorkspaceDisplayProbeLimited(ctx, 32<<10, args...)
}

func (a *Adapter) readWorkspaceDisplayProbeLimited(ctx context.Context, probeLimit int, args ...string) []byte {
	args = a.args(args...)
	var output []byte
	var err error
	if bounded, ok := a.runner.(boundedRunner); ok {
		output, err = bounded.RunBounded(ctx, "adb", probeLimit, args...)
	} else {
		output, err = a.runner.Run(ctx, "adb", args...)
	}
	if err != nil || len(output) > probeLimit {
		return nil
	}
	return output
}

func workspaceScreenReady(powerErr error, policyDump string) error {
	lock := lockState(policyDump)
	if powerErr == ErrWorkspaceDisplayUnready || lock == "locked" {
		return ErrWorkspaceDisplayUnready
	}
	if powerErr != nil || lock != "unlocked" {
		return ErrWorkspaceDisplayUnavailable
	}
	return nil
}

func workspacePowerReady(powerDump string) error {
	power := screenState(powerDump)
	var dreaming, displayOn, interactive, displayReady, settled bool
	// Doze can keep Display Power ON while Android already reports a
	// non-interactive display. Treat contradictory power evidence as unready.
	for _, setting := range unlockPowerField.FindAllStringSubmatch(powerDump, -1) {
		switch setting[1] {
		case "mWakefulness":
			if setting[2] == "Dreaming" {
				dreaming = true
			} else if setting[2] != "Awake" {
				return ErrWorkspaceDisplayUnready
			}
		case "mWakefulnessChanging":
			if setting[2] == "true" {
				return ErrWorkspaceDisplayUnready
			}
			settled = setting[2] == "false"
		case "mHalInteractiveModeEnabled":
			if setting[2] == "false" {
				return ErrWorkspaceDisplayUnready
			}
			interactive = setting[2] == "true"
		case "mDisplayReady":
			if setting[2] == "false" {
				return ErrWorkspaceDisplayUnready
			}
			displayReady = setting[2] == "true"
		case "Display Power: state":
			if setting[2] != "ON" {
				return ErrWorkspaceDisplayUnready
			}
			displayOn = true
		}
	}
	// Android TV ambient mode can use the awake, interactive display while
	// power reports Dreaming. Require positive evidence for that transition.
	if dreaming && !(displayOn && interactive && displayReady && settled) {
		return ErrWorkspaceDisplayUnready
	}
	if power == "off" {
		return ErrWorkspaceDisplayUnready
	}
	if power != "on" {
		return ErrWorkspaceDisplayUnavailable
	}
	return nil
}

func parseWorkspaceDisplayGeometry(output string) (WorkspaceDisplay, error) {
	display, err := defaultWindowDisplay(output)
	if err != nil {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	sizes := workspaceDisplaySize.FindAllStringSubmatch(display, -1)
	if len(sizes) != 1 {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	width, _ := strconv.Atoi(sizes[0][1])
	height, _ := strconv.Atoi(sizes[0][2])
	rotation, err := windowDisplayRotation(display)
	if err != nil || width <= 0 || height <= 0 {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	return WorkspaceDisplay{Width: width, Height: height, Rotation: rotation}, nil
}

// ForWorkspaceOperation resolves the durable AVD identity once, then confines
// every probe and command in this operation to that ADB connection.
// ScopeWorkspace implements strategy.WorkspaceScoper with the interface return
// type, keeping the concrete ForWorkspaceOperation available to the adapter's
// own implementation and tests.
func (a *Adapter) ScopeWorkspace(ctx context.Context) (strategy.Strategy, error) {
	return a.ForWorkspaceOperation(ctx)
}

func (a *Adapter) ForWorkspaceOperation(ctx context.Context) (*Adapter, error) {
	runner, ok := a.runner.(avdRunner)
	if !ok || runner.pinnedTransport != "" {
		return a, nil
	}
	transport, err := runner.transport(ctx)
	if err != nil {
		return nil, err
	}
	scoped := a.ForDevice(a.serial).(*Adapter)
	runner.pinnedTransport = transport
	scoped.runner = runner
	return scoped, nil
}
