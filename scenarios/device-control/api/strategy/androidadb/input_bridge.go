package androidadb

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
)

// The persistent Android input bridge accepts bounded coordinates and key
// names. Inputs outside those bounds keep the ordinary adb shell input path
// rather than being rejected.
const (
	maxBridgeCoordinate = 16383
	maxBridgeTextBytes  = 1024
)

var bridgeKeyPattern = regexp.MustCompile(`^KEYCODE_[A-Z0-9_]{1,56}$`)

// dispatchKey prefers the persistent bridge and falls back to one adb shell
// input invocation only when the bridge could not be established.
func (a *Adapter) dispatchKey(ctx context.Context, key string) error {
	if bridgeKeyPattern.MatchString(key) {
		if handled, err := a.runPersistentInput(ctx, []androidinput.Command{{Kind: "key", Key: key}}); handled || err != nil {
			return err
		}
	}
	_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "keyevent", key)...)
	return err
}

// dispatchText preserves the platform input command's escaping contract. The
// bridge receives the same escaped text as the shell route.
func (a *Adapter) dispatchText(ctx context.Context, text string) error {
	escaped := strings.NewReplacer("%", "%%", " ", "%s").Replace(text)
	if len(escaped) > 0 && len(escaped) <= maxBridgeTextBytes {
		if handled, err := a.runPersistentInput(ctx, []androidinput.Command{{Kind: "text", Text: escaped}}); handled || err != nil {
			return err
		}
	}
	_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "text", shellArgument(escaped))...)
	return err
}

func (a *Adapter) dispatchTap(ctx context.Context, x, y int) error {
	if x >= 0 && y >= 0 && x <= maxBridgeCoordinate && y <= maxBridgeCoordinate {
		if handled, err := a.runPersistentInput(ctx, []androidinput.Command{{Kind: "tap", X: x, Y: y}}); handled || err != nil {
			return err
		}
	}
	_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "tap", strconv.Itoa(x), strconv.Itoa(y))...)
	return err
}

func (a *Adapter) dispatchSwipe(ctx context.Context, x1, y1, x2, y2, durationMS int) error {
	if x1 >= 0 && y1 >= 0 && x2 >= 0 && y2 >= 0 &&
		x1 <= maxBridgeCoordinate && y1 <= maxBridgeCoordinate && x2 <= maxBridgeCoordinate && y2 <= maxBridgeCoordinate &&
		durationMS >= 0 && durationMS <= 10000 {
		if handled, err := a.runPersistentInput(ctx, []androidinput.Command{{Kind: "swipe", X: x1, Y: y1, EndX: x2, EndY: y2, DurationMS: durationMS}}); handled || err != nil {
			return err
		}
	}
	_, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "swipe",
		strconv.Itoa(x1), strconv.Itoa(y1), strconv.Itoa(x2), strconv.Itoa(y2), strconv.Itoa(durationMS))...)
	return err
}
