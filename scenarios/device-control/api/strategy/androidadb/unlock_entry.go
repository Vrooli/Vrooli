package androidadb

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// unlockEntry enters one kind of saved secret on a locked, awake display and
// submits it once. It returns an outcome only when entry did not happen.
// Like the PIN keys, every argument it sends is one key, one character or one
// screen position. The whole secret never appears in a single argument, and
// transport errors are replaced so no caller can log a derived value.
type unlockEntry struct {
	valid func([]byte) bool // checked before the display is touched
	enter func(*Adapter, context.Context, []byte) (string, error)
}

// unlockEntries is the list of methods this adapter can enter by itself.
// Adding a method here is the only change the adapter needs.
var unlockEntries = map[string]unlockEntry{
	"pin":              {unlockDigits, (*Adapter).enterUnlockDigits},
	"numeric_passcode": {unlockDigits, (*Adapter).enterUnlockDigits},
	"password":         {unlockText, (*Adapter).enterUnlockText},
	"pattern":          {unlockPattern, (*Adapter).enterUnlockPattern},
}

func unlockDigits(secret []byte) bool {
	for _, digit := range secret {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func unlockText(secret []byte) bool {
	for _, c := range secret {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

func unlockPattern(secret []byte) bool {
	seen := map[byte]bool{}
	for _, dot := range secret {
		if dot < '1' || dot > '9' || seen[dot] {
			return false
		}
		seen[dot] = true
	}
	return len(secret) > 1
}

var errUnlockEntry = errors.New("Android could not deliver an unlock entry event")

func (a *Adapter) unlockShell(ctx context.Context, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return unlockErrorOutcome(err, "timeout"), err
	}
	if _, err := a.runner.Run(ctx, "adb", a.args(append([]string{"shell"}, args...)...)...); err != nil {
		if ctx.Err() != nil {
			return unlockErrorOutcome(ctx.Err(), "timeout"), ctx.Err()
		}
		// The runner error may include the command and its secret-derived part.
		return "transport_error", errUnlockEntry
	}
	return "", nil
}

func (a *Adapter) enterUnlockDigits(ctx context.Context, secret []byte) (string, error) {
	for _, digit := range secret {
		if outcome, err := a.sendUnlockKey(ctx, "KEYCODE_"+string(digit)); err != nil {
			return outcome, err
		}
	}
	return a.sendUnlockKey(ctx, "KEYCODE_ENTER")
}

// A password field exists only on the credential page, so open that page
// before typing. Each character is its own text event.
func (a *Adapter) enterUnlockText(ctx context.Context, secret []byte) (string, error) {
	if outcome, err := a.unlockShell(ctx, "wm", "dismiss-keyguard"); err != nil {
		return outcome, err
	}
	if _, found := a.waitForUnlockView(ctx, unlockPasswordView); !found {
		return "unsupported_method", nil
	}
	for _, c := range secret {
		args := []string{"input", "text", shellQuote(string(c))}
		if c == ' ' {
			args = []string{"input", "keyevent", "KEYCODE_SPACE"}
		}
		if outcome, err := a.unlockShell(ctx, args...); err != nil {
			return outcome, err
		}
	}
	return a.sendUnlockKey(ctx, "KEYCODE_ENTER")
}

// A pattern is the dots it visits, numbered 1 to 9 from the top left. The
// grid is located on the device, never assumed, and one continuous touch
// passes through each dot's center.
func (a *Adapter) enterUnlockPattern(ctx context.Context, secret []byte) (string, error) {
	verb := "motionevent"
	switch sdk := a.unlockSDK(ctx); {
	case sdk == 29:
		verb = "event" // Android 10 names the same command differently.
	case sdk < 29:
		return "unsupported_method", nil
	}
	if outcome, err := a.unlockShell(ctx, "wm", "dismiss-keyguard"); err != nil {
		return outcome, err
	}
	grid, found := a.waitForUnlockView(ctx, unlockPatternView)
	if !found {
		return "unsupported_method", nil
	}
	var script strings.Builder
	for i, dot := range secret {
		index := int(dot - '1')
		x := grid.left + (2*(index%3)+1)*(grid.right-grid.left)/6
		y := grid.top + (2*(index/3)+1)*(grid.bottom-grid.top)/6
		action := "MOVE"
		if i == 0 {
			action = "DOWN"
		}
		fmt.Fprintf(&script, "input %s %s %d %d && ", verb, action, x, y)
		if i == len(secret)-1 {
			fmt.Fprintf(&script, "input %s UP %d %d", verb, x, y)
		}
	}
	return a.unlockShell(ctx, script.String())
}

func (a *Adapter) unlockSDK(ctx context.Context) int {
	out, err := a.runner.Run(ctx, "adb", a.args("shell", "getprop", "ro.build.version.sdk")...)
	if err != nil {
		return 0
	}
	sdk, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return sdk
}

type unlockBounds struct{ left, top, right, bottom int }

// Resource names of the stock Android credential views. A vendor skin that
// renames them reports the method as unsupported instead of guessing.
var (
	unlockPatternView  = regexp.MustCompile(`resource-id="[^"]*:id/lockPatternView"[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"`)
	unlockPasswordView = regexp.MustCompile(`resource-id="[^"]*:id/passwordEntry"[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"`)
)

var unlockViewWait = 4 * time.Second

func (a *Adapter) waitForUnlockView(ctx context.Context, view *regexp.Regexp) (unlockBounds, bool) {
	deadline := time.Now().Add(unlockViewWait)
	for ctx.Err() == nil {
		tree, err := a.runner.Run(ctx, "adb", a.args("exec-out", "uiautomator", "dump", "/dev/stdout")...)
		if match := view.FindSubmatch(tree); err == nil && match != nil {
			var b unlockBounds
			for i, field := range []*int{&b.left, &b.top, &b.right, &b.bottom} {
				*field, _ = strconv.Atoi(string(match[i+1]))
			}
			if b.right > b.left && b.bottom > b.top {
				return b, true
			}
		}
		if time.Now().After(deadline) || waitForUnlockSettle(ctx, unlockWakePollInterval) != nil {
			break
		}
	}
	return unlockBounds{}, false
}
