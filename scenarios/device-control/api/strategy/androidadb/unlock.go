package androidadb

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"device-control/strategy"
)

// Unlock performs the narrow Android PIN/numeric-passcode procedure. It does
// not use `input text`: every digit is translated to a non-secret Android key
// code before it reaches adb. The only success proof is a fresh keyguard probe
// after submission.
func (a *Adapter) Unlock(ctx context.Context, request strategy.UnlockRequest) (strategy.UnlockResult, error) {
	defer clear(request.Secret)

	if request.Method != "pin" && request.Method != "numeric_passcode" {
		if request.Method == "biometric" || request.Method == "human_gated" {
			return strategy.UnlockResult{Outcome: "human_required", Detail: "this authentication method requires an operator"}, nil
		}
		return strategy.UnlockResult{Outcome: "unsupported_method", Detail: "android adb supports only numeric PIN methods"}, nil
	}
	if len(request.Secret) == 0 {
		return strategy.UnlockResult{Outcome: "credential_unconfigured", Detail: "the resolved credential was empty"}, nil
	}
	for _, digit := range request.Secret {
		if digit < '0' || digit > '9' {
			return strategy.UnlockResult{Outcome: "invalid_credential", Detail: "numeric PIN contains a non-digit"}, nil
		}
	}
	if request.AttemptLimit <= 0 {
		request.AttemptLimit = 15 * time.Second
	}
	if request.Settle <= 0 {
		request.Settle = 750 * time.Millisecond
	}
	attemptCtx, cancel := context.WithTimeout(ctx, request.AttemptLimit)
	defer cancel()

	state, err := a.lockState(attemptCtx)
	if err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, "transport_error"), Detail: "unable to read Android keyguard state"}, err
	}
	if state == "unlocked" {
		return strategy.UnlockResult{Outcome: "already_unlocked"}, nil
	}
	if state != "locked" {
		return strategy.UnlockResult{Outcome: "unknown_device_state", Detail: "Android keyguard state was not classifiable"}, nil
	}
	if err := a.SetScreenState(attemptCtx, "on"); err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, "transport_error"), Detail: "unable to wake the Android display"}, err
	}
	if err := a.waitForUnlockWake(attemptCtx); err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, strategy.UnlockWakeUnverified), Detail: "Android did not prove the display was ready for PIN entry"}, nil
	}
	// An operator or Android trust agent can dismiss keyguard while the display
	// wakes. Check again so credential digits cannot reach the foreground app.
	state, err = a.lockState(attemptCtx)
	if err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, "transport_error"), Detail: "unable to recheck Android keyguard before PIN entry"}, err
	}
	if state == "unlocked" {
		return strategy.UnlockResult{Outcome: "already_unlocked"}, nil
	}
	if state != "locked" {
		return strategy.UnlockResult{Outcome: "unknown_device_state", Detail: "Android keyguard became unclassifiable before PIN entry"}, nil
	}
	if err := attemptCtx.Err(); err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, "timeout"), Detail: "PIN entry window expired"}, nil
	}

	// A request can submit the PIN only once. In particular, a lost or
	// ambiguous postcondition must not trigger a second submission.
	for _, digit := range request.Secret {
		if outcome, err := a.sendUnlockKey(attemptCtx, "KEYCODE_"+string(digit)); err != nil {
			return strategy.UnlockResult{Outcome: outcome, Attempts: 1, Detail: "Android PIN key delivery failed"}, err
		}
	}
	if outcome, err := a.sendUnlockKey(attemptCtx, "KEYCODE_ENTER"); err != nil {
		return strategy.UnlockResult{Outcome: outcome, Attempts: 1, Detail: "Android PIN submission failed"}, err
	}
	if err := waitForUnlockSettle(attemptCtx, request.Settle); err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, "timeout"), Attempts: 1, Detail: "unlock settle window expired"}, nil
	}
	state, err = a.lockState(attemptCtx)
	if err != nil {
		return strategy.UnlockResult{Outcome: unlockErrorOutcome(err, "transport_error"), Attempts: 1, Detail: "unable to verify Android keyguard state"}, err
	}
	if state == "unlocked" {
		return strategy.UnlockResult{Outcome: "unlocked", Attempts: 1}, nil
	}
	if state != "locked" {
		return strategy.UnlockResult{Outcome: "unknown_device_state", Attempts: 1, Detail: "Android keyguard state became unclassifiable"}, nil
	}
	if !a.unlockDisplayReady(attemptCtx) {
		return strategy.UnlockResult{Outcome: "verification_failed", Attempts: 1, Detail: "Android display readiness was lost before the PIN result could be verified"}, nil
	}
	return strategy.UnlockResult{Outcome: "wrong_credential", Attempts: 1, Detail: "keyguard remained locked on a verified awake display after PIN submission"}, nil
}

func (a *Adapter) sendUnlockKey(ctx context.Context, key string) (string, error) {
	if err := ctx.Err(); err != nil {
		return unlockErrorOutcome(err, "timeout"), err
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "keyevent", key)...); err != nil {
		if ctx.Err() != nil {
			return unlockErrorOutcome(ctx.Err(), "timeout"), ctx.Err()
		}
		// The runner error may include the command and its PIN-derived key.
		return "transport_error", errors.New("Android could not deliver a PIN key event")
	}
	return "", nil
}

const unlockWakePollInterval = 200 * time.Millisecond

var errUnlockWakeUnverified = errors.New("Android wake was not verified")

func (a *Adapter) waitForUnlockWake(ctx context.Context) error {
	previousReady := false
	for ctx.Err() == nil {
		ready := a.unlockDisplayReady(ctx)
		if ready && previousReady && ctx.Err() == nil {
			return nil
		}
		previousReady = ready
		if err := waitForUnlockSettle(ctx, unlockWakePollInterval); err != nil {
			break
		}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	return errUnlockWakeUnverified
}

func (a *Adapter) lockState(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "unknown", err
	}
	state := strategy.DeviceState{Unavailable: map[string]string{}}
	lock := a.readLockState(ctx, &state)
	if lock == "" {
		if err := ctx.Err(); err != nil {
			return "unknown", err
		}
		return "unknown", errors.New("Android keyguard state unavailable")
	}
	return lock, nil
}

func unlockErrorOutcome(err error, fallback string) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return fallback
	}
}

// readLockState prefers the broad window dump but falls back to the smaller
// policy dump. Samsung builds can truncate or reject the broad dump over a
// wireless ADB transport while still exposing the keyguard policy state.
func (a *Adapter) readLockState(ctx context.Context, state *strategy.DeviceState) string {
	for _, command := range [][]string{
		{"shell", "dumpsys", "window"},
		{"shell", "dumpsys", "window", "policy"},
		{"shell", "dumpsys", "keyguard"},
		{"shell", "dumpsys", "window", "displays"},
		{"shell", "cmd", "statusbar", "is-keyguard-showing"},
	} {
		out, err := a.runner.Run(ctx, "adb", a.args(command[:]...)...)
		if err == nil {
			if state != nil {
				if focused := focusedPackage(string(out)); focused != "" && state.ForegroundPackage == "" {
					state.ForegroundPackage = focused
				}
			}
			if lock := lockState(string(out)); lock != "" {
				return lock
			}
			if lock := exactBooleanLockState(string(out)); lock != "" {
				return lock
			}
		}
	}
	if state != nil {
		state.Unavailable["lock_state"] = "Android keyguard probe failed"
	}
	return ""
}

func waitForUnlockSettle(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

const screenStateRestorationTimeout = 15 * time.Second

func (a *Adapter) RestoreState(ctx context.Context, state strategy.DeviceState) error {
	if state.Orientation != "" {
		if len(state.RotationSettings) != 2 {
			return fmt.Errorf("cannot restore rotation without exact raw settings")
		}
		for _, name := range []string{"accelerometer_rotation", "user_rotation"} {
			value, known := state.RotationSettings[name]
			if !known || (value != "null" && value != "0" && value != "1" && value != "2" && value != "3") {
				return fmt.Errorf("cannot restore unknown rotation setting %s", name)
			}
			args := []string{"shell", "settings", "put", "system", name, value}
			if value == "null" {
				args = []string{"shell", "settings", "delete", "system", name}
			}
			if _, err := a.runner.Run(ctx, "adb", a.args(args...)...); err != nil {
				return fmt.Errorf("restore %s: %w", name, err)
			}
		}
	}
	if state.LockState == "locked" {
		current, err := a.lockState(ctx)
		if err != nil {
			return fmt.Errorf("verify keyguard before restore: %w", err)
		}
		if current == "unlocked" {
			if _, err := a.runner.Run(ctx, "adb", a.args("shell", "input", "keyevent", "KEYCODE_POWER")...); err != nil {
				return fmt.Errorf("restore locked keyguard: %w", err)
			}
			current, err = a.waitForLockState(ctx, "locked", 5*time.Second)
			if err != nil {
				return fmt.Errorf("verify restored keyguard: %w", err)
			}
		}
		if current != "locked" {
			return fmt.Errorf("restored keyguard state is %q, want locked", current)
		}
	}
	// Screen restoration is the final state change: re-locking can wake the
	// display on some Android builds, so doing it afterward could undo an
	// originally-off screen. Verify both requested postconditions together.
	if state.ScreenState == "on" || state.ScreenState == "off" {
		return a.restoreScreenState(ctx, state.ScreenState, state.LockState)
	}
	return nil
}

func (a *Adapter) restoreScreenState(ctx context.Context, wantScreen, wantLock string) error {
	current, err := a.ReadState(ctx)
	if err != nil {
		return fmt.Errorf("read screen state before restore: %w", err)
	}
	if current.ScreenState == "" {
		return fmt.Errorf("cannot restore screen state: current state is unknown")
	}
	if current.ScreenState != wantScreen {
		if err := a.SetScreenState(ctx, wantScreen); err != nil {
			return fmt.Errorf("restore screen state: %w", err)
		}
	}
	deadline := time.Now().Add(screenStateRestorationTimeout)
	for {
		current, err = a.ReadState(ctx)
		if err == nil && current.ScreenState == wantScreen && (wantLock != "locked" || current.LockState == "locked") {
			return nil
		}
		if time.Now().After(deadline) {
			if wantLock == "locked" && (err != nil || current.LockState != "locked") {
				return fmt.Errorf("screen restored to %q but keyguard was not verified locked", current.ScreenState)
			}
			return fmt.Errorf("screen state did not restore to %q", wantScreen)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// waitForLockState accounts for the asynchronous transition after a power
// key. Android can report the old keyguard state for several probes while the
// display and policy services settle. The deadline keeps teardown fail-closed
// without turning a transient vendor delay into a false run failure.
func (a *Adapter) waitForLockState(ctx context.Context, want string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		return "unknown", errors.New("keyguard confirmation timeout must be positive")
	}
	deadline := time.Now().Add(timeout)
	var last string
	var lastErr error
	for {
		current, err := a.lockState(ctx)
		if err == nil {
			last = current
			lastErr = nil
			if current == want {
				return current, nil
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return last, fmt.Errorf("keyguard remained unconfirmed: %w", lastErr)
			}
			return last, fmt.Errorf("restored keyguard state is %q, want %q", last, want)
		}
		timer := time.NewTimer(150 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return last, ctx.Err()
		}
	}
}

func lockState(output string) string {
	// Android's window/keyguard dump format is not stable across vendors and
	// releases. Samsung Android 13 commonly reports the delegate state as
	// `showing=true` or `mShowingState=SHOWING`, while older builds expose one
	// of the explicit m* fields. Keep this parser deliberately scoped to
	// keyguard/window terms so unrelated boolean fields cannot unlock a flow.
	if regexp.MustCompile(`(?i)(mShowingLockscreen|isStatusBarKeyguard|mKeyguardShowing|isKeyguardShowing)\s*[:=]\s*true`).MatchString(output) {
		return "locked"
	}
	if regexp.MustCompile(`(?i)(mShowingLockscreen|isStatusBarKeyguard|mKeyguardShowing|isKeyguardShowing)\s*[:=]\s*false`).MatchString(output) {
		return "unlocked"
	}
	if regexp.MustCompile(`(?i)\bmShowingState\s*[:=]\s*(?:SHOWING|LOCKED)\b`).MatchString(output) {
		return "locked"
	}
	if regexp.MustCompile(`(?i)\bmShowingState\s*[:=]\s*(?:NOT_SHOWING|UNLOCKED)\b`).MatchString(output) {
		return "unlocked"
	}
	if regexp.MustCompile(`(?i)\b(?:keyguard\s+)?showing\s*[:=]\s*true`).MatchString(output) {
		return "locked"
	}
	if regexp.MustCompile(`(?i)\b(?:keyguard\s+)?showing\s*[:=]\s*false`).MatchString(output) {
		return "unlocked"
	}
	return ""
}

func exactBooleanLockState(output string) string {
	switch strings.ToLower(strings.TrimSpace(output)) {
	case "true":
		return "locked"
	case "false":
		return "unlocked"
	default:
		return ""
	}
}
