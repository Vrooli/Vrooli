package androidadb

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var ErrWorkspaceDisplayUnavailable = errors.New("Android workspace display is unavailable")
var ErrWorkspaceDisplayUnready = errors.New("Android workspace display is off or locked")

type WorkspaceDisplay struct {
	Width, Height int
	Rotation      string
}

const workspaceDisplaySeparator = "VROOLI_WORKSPACE_DISPLAY"

// Every field comes from the local default display and Android's keyguard
// policy. Filtering on-device avoids sending unrelated system diagnostics,
// especially over wireless ADB.
const workspaceDisplayProbe = `dumpsys power | grep -E 'Display Power|mWakefulness|mHalInteractiveModeEnabled|mDisplayReady'; printf '%s\n' VROOLI_WORKSPACE_DISPLAY
dumpsys window policy | grep -iE 'keyguard|showing'; printf '%s\n' VROOLI_WORKSPACE_DISPLAY
dumpsys window displays | grep -E 'Display: mDisplayId=| cur=|^[[:blank:]]*(mRotation|mCurrentRotation)='`

var workspaceDisplaySize = regexp.MustCompile(`\bcur=([0-9]+)x([0-9]+)\b`)

func (a *Adapter) ReadWorkspaceDisplay(ctx context.Context) (WorkspaceDisplay, error) {
	const probeLimit = 32 << 10
	args := a.args("shell", workspaceDisplayProbe)
	var output []byte
	var err error
	if bounded, ok := a.runner.(boundedRunner); ok {
		output, err = bounded.RunBounded(ctx, "adb", probeLimit, args...)
	} else {
		output, err = a.runner.Run(ctx, "adb", args...)
	}
	if err != nil || len(output) > probeLimit {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	return parseWorkspaceDisplay(string(output))
}

func parseWorkspaceDisplay(output string) (WorkspaceDisplay, error) {
	sections := strings.Split(output, workspaceDisplaySeparator)
	if len(sections) != 3 {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	power := screenState(sections[0])
	lock := lockState(sections[1])
	// Doze can keep Display Power ON while Android already reports a
	// non-interactive display. Treat contradictory power evidence as unready.
	for _, setting := range unlockPowerField.FindAllStringSubmatch(sections[0], -1) {
		switch setting[1] {
		case "mWakefulness":
			if setting[2] != "Awake" {
				return WorkspaceDisplay{}, ErrWorkspaceDisplayUnready
			}
		case "mWakefulnessChanging":
			if setting[2] == "true" {
				return WorkspaceDisplay{}, ErrWorkspaceDisplayUnready
			}
		case "mHalInteractiveModeEnabled", "mDisplayReady":
			if setting[2] == "false" {
				return WorkspaceDisplay{}, ErrWorkspaceDisplayUnready
			}
		case "Display Power: state":
			if setting[2] != "ON" {
				return WorkspaceDisplay{}, ErrWorkspaceDisplayUnready
			}
		}
	}
	if power == "off" || lock == "locked" {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnready
	}
	if power != "on" || lock != "unlocked" {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}

	display, err := defaultWindowDisplay(sections[2])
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
	if !ok {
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
