package androidadb

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"sync"
)

var ErrWorkspaceDisplayUnavailable = errors.New("Android workspace display is unavailable")
var ErrWorkspaceDisplayUnready = errors.New("Android workspace display is off or locked")

type WorkspaceDisplay struct {
	Width, Height int
	Rotation      string
}

const (
	workspacePowerProbe  = "dumpsys power | grep -E 'Display Power|mWakefulness|mHalInteractiveModeEnabled|mDisplayReady'"
	workspacePolicyProbe = "dumpsys window policy | grep -iE 'keyguard|showing'"
	workspaceWindowProbe = "dumpsys window displays | grep -E 'Display: mDisplayId=| cur=|^[[:blank:]]*(mRotation|mCurrentRotation)='"
)

var workspaceDisplaySize = regexp.MustCompile(`\bcur=([0-9]+)x([0-9]+)\b`)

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

	// Read fresh evidence for each operation. Run the independent filtered
	// probes together so neither input nor capture pays three serial dumps.
	probes := [...]string{workspacePolicyProbe, workspaceWindowProbe}
	var results [len(probes)]string
	var pending sync.WaitGroup
	for i, probe := range probes {
		pending.Go(func() {
			results[i] = string(scoped.readWorkspaceDisplayProbe(ctx, "shell", probe))
		})
	}
	powerErr := scoped.readWorkspacePower(ctx, tv)
	pending.Wait()
	// Classify positive evidence of a locked or sleeping display even if
	// the vendor's display dump is incomplete.
	if err := workspaceScreenReady(powerErr, results[0]); err != nil {
		return WorkspaceDisplay{}, err
	}
	return parseWorkspaceDisplayGeometry(results[1])
}

func (a *Adapter) readWorkspaceDisplayProbe(ctx context.Context, args ...string) []byte {
	const probeLimit = 32 << 10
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
