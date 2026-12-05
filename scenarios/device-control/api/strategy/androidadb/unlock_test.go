package androidadb

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"device-control/strategy"

	"github.com/stretchr/testify/require"
)

type unlockRunner struct {
	lockedAfterAttempt bool
	unlockedAfterWake  bool
	lockProbes         int
	power              []string
	powerReads         int
	submitted          bool
	digitErr           error
	calls              []string
}

const readyUnlockPower = "mWakefulness=Awake\nmWakefulnessChanging=false\nDisplay Power: state=ON\nmDisplayReady=true\nmHalInteractiveModeEnabled=true"
const dozingWithDisplayOn = "mWakefulness=Dozing\nmWakefulnessChanging=false\nDisplay Power: state=ON\nmDisplayReady=true\nmHalInteractiveModeEnabled=false"

type restorationRunner struct {
	locked          bool
	lockProbeCount  int
	lockAfterProbes int
	calls           []string
}

type screenRestoreRunner struct {
	screenOn        bool
	locked          bool
	delaySleepReads int
	powerReads      int
	sleepPending    bool
	calls           []string
}

func (r *screenRestoreRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	switch {
	case strings.Contains(call, "KEYCODE_SLEEP"):
		if r.delaySleepReads > 0 {
			r.sleepPending = true
		} else {
			r.screenOn = false
		}
	case strings.Contains(call, "KEYCODE_WAKEUP"):
		r.screenOn = true
	case strings.Contains(call, "KEYCODE_POWER"):
		r.screenOn = !r.screenOn
		r.locked = true
	case strings.Contains(call, "shell dumpsys power"):
		if r.sleepPending {
			r.powerReads++
			if r.powerReads >= r.delaySleepReads {
				r.screenOn = false
				r.sleepPending = false
			}
		}
		if r.screenOn {
			return []byte("mWakefulness=Awake"), nil
		}
		return []byte("mWakefulness=Asleep"), nil
	case strings.Contains(call, "shell dumpsys window"):
		return []byte("mShowingLockscreen=" + strconv.FormatBool(r.locked)), nil
	case strings.Contains(call, "getprop ro.build.version.sdk"):
		return []byte("29"), nil
	case strings.Contains(call, "getprop service.adb.tcp.port"):
		return []byte("5555"), nil
	case strings.Contains(call, "dumpsys"):
		return []byte(""), nil
	}
	return nil, nil
}

type failingUnlockRunner struct {
	err error
}

func (r failingUnlockRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	if r.err != nil {
		return nil, r.err
	}
	return nil, ctx.Err()
}

func (r *restorationRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if strings.Contains(call, "KEYCODE_POWER") {
		r.locked = true
	}
	if strings.Contains(call, "dumpsys window") {
		r.lockProbeCount++
		locked := r.locked && r.lockProbeCount > r.lockAfterProbes
		return []byte("mShowingLockscreen=" + strconv.FormatBool(locked)), nil
	}
	return nil, nil
}

func (r *unlockRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	switch {
	case strings.HasSuffix(call, "shell dumpsys window"):
		r.lockProbes++
		locked := r.lockProbes == 1 || !r.unlockedAfterWake && (!r.submitted || r.lockedAfterAttempt)
		return []byte("mShowingLockscreen=" + strconv.FormatBool(locked)), nil
	case strings.HasSuffix(call, "shell dumpsys power"):
		r.powerReads++
		if len(r.power) > 0 {
			return []byte(r.power[min(r.powerReads-1, len(r.power)-1)]), nil
		}
		return []byte(readyUnlockPower), nil
	case strings.HasSuffix(call, "KEYCODE_ENTER"):
		r.submitted = true
	case strings.HasSuffix(call, "KEYCODE_1"):
		return nil, r.digitErr
	}
	return nil, nil
}

func TestUnlockUsesNonSecretKeyEventsAndFreshVerification(t *testing.T) {
	runner := &unlockRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	secret := []byte{'1', '2', '3'}
	original := string(secret)
	result, err := adapter.Unlock(context.Background(), strategy.UnlockRequest{Method: "pin", Secret: secret, MaxAttempts: 1, AttemptLimit: time.Second, Settle: time.Millisecond})
	require.NoError(t, err)
	require.Equal(t, "unlocked", result.Outcome)
	require.Equal(t, 1, result.Attempts)
	for _, call := range runner.calls {
		require.NotContains(t, call, original)
	}
	require.Contains(t, strings.Join(runner.calls, "\n"), "KEYCODE_1")
	require.Contains(t, strings.Join(runner.calls, "\n"), "KEYCODE_ENTER")
	require.Equal(t, []byte{0, 0, 0}, secret)
}

func TestUnlockStopsAfterOneWrongCredentialAttempt(t *testing.T) {
	runner := &unlockRunner{lockedAfterAttempt: true}
	adapter := NewWithRunner(runner, "serial-1")
	result, err := adapter.Unlock(context.Background(), strategy.UnlockRequest{Method: "numeric_passcode", Secret: []byte{'1', '2'}, MaxAttempts: 3, AttemptLimit: time.Second, Settle: time.Millisecond})
	require.NoError(t, err)
	require.Equal(t, "wrong_credential", result.Outcome)
	require.Equal(t, 1, result.Attempts)
	require.Equal(t, 1, strings.Count(strings.Join(runner.calls, "\n"), "KEYCODE_ENTER"))
}

func TestUnlockWaitsForStableWakeDespiteDozeReportingDisplayOn(t *testing.T) {
	runner := &unlockRunner{power: []string{dozingWithDisplayOn, readyUnlockPower, dozingWithDisplayOn, readyUnlockPower, readyUnlockPower}}
	result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{
		Method: "pin", Secret: []byte("12"), AttemptLimit: 3 * time.Second, Settle: time.Millisecond,
	})
	require.NoError(t, err)
	require.Equal(t, "unlocked", result.Outcome)
	require.Equal(t, 1, result.Attempts)
	require.Equal(t, 5, runner.powerReads)
	wake := "adb -s serial-1 shell input keyevent KEYCODE_WAKEUP"
	power := "adb -s serial-1 shell dumpsys power"
	window := "adb -s serial-1 shell dumpsys window"
	require.Equal(t, []string{window, wake, power, power, power, power, power, window}, runner.calls[:8])
	require.Equal(t, "adb -s serial-1 shell input keyevent KEYCODE_1", runner.calls[8])
}

func TestUnlockFailsClosedWhenWakeCannotBeVerified(t *testing.T) {
	for name, power := range map[string]string{
		"display on during Doze":           dozingWithDisplayOn,
		"screen state unavailable":         "",
		"wake still changing":              strings.Replace(readyUnlockPower, "Changing=false", "Changing=true", 1),
		"new wakefulness with display off": strings.Replace(readyUnlockPower, "state=ON", "state=OFF", 1),
	} {
		t.Run(name, func(t *testing.T) {
			runner := &unlockRunner{power: []string{power}}
			secret := []byte("12")
			result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{
				Method: "pin", Secret: secret, MaxAttempts: 3, AttemptLimit: 2 * unlockWakePollInterval,
			})
			require.NoError(t, err)
			require.Equal(t, strategy.UnlockWakeUnverified, result.Outcome)
			require.Zero(t, result.Attempts)
			calls := strings.Join(runner.calls, "\n")
			require.Equal(t, 1, strings.Count(calls, "keyevent"))
			require.Contains(t, calls, "KEYCODE_WAKEUP")
			require.Equal(t, []byte{0, 0}, secret)
		})
	}
}

func TestUnlockAvoidsPINEntryAfterKeyguardDisappearsDuringWake(t *testing.T) {
	runner := &unlockRunner{unlockedAfterWake: true}
	result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{
		Method: "pin", Secret: []byte("12"), AttemptLimit: time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, "already_unlocked", result.Outcome)
	require.Zero(t, result.Attempts)
	require.Equal(t, 1, strings.Count(strings.Join(runner.calls, "\n"), "keyevent"))
}

func TestUnlockDoesNotClassifyLostDisplayReadinessAsRejection(t *testing.T) {
	runner := &unlockRunner{lockedAfterAttempt: true, power: []string{readyUnlockPower, readyUnlockPower, dozingWithDisplayOn}}
	result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{
		Method: "pin", Secret: []byte("12"), AttemptLimit: time.Second, Settle: time.Millisecond,
	})
	require.NoError(t, err)
	require.Equal(t, "verification_failed", result.Outcome)
	require.Equal(t, 1, result.Attempts)
	require.Equal(t, 1, strings.Count(strings.Join(runner.calls, "\n"), "KEYCODE_ENTER"))
}

func TestUnlockRedactsCredentialDerivedArgumentsFromTransportErrors(t *testing.T) {
	runner := &unlockRunner{digitErr: errors.New("input keyevent KEYCODE_1 failed")}
	result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{
		Method: "pin", Secret: []byte("12"), AttemptLimit: time.Second,
	})
	require.Error(t, err)
	require.Equal(t, "transport_error", result.Outcome)
	require.NotContains(t, err.Error(), "KEYCODE_1")
	require.False(t, runner.submitted)
}

func TestUnlockBoundsSettleTimeoutWithoutRetry(t *testing.T) {
	runner := &unlockRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	result, err := adapter.Unlock(context.Background(), strategy.UnlockRequest{
		Method: "pin", Secret: []byte{'1', '2'}, MaxAttempts: 3,
		AttemptLimit: time.Second, Settle: 2 * time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, "timeout", result.Outcome)
	require.Equal(t, 1, result.Attempts)
}

func TestUnlockMapsCancellationAndTransportFailures(t *testing.T) {
	t.Run("cancelled before probe", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		secret := []byte{'1'}
		result, err := NewWithRunner(failingUnlockRunner{}, "serial-1").Unlock(ctx, strategy.UnlockRequest{Method: "pin", Secret: secret})
		require.ErrorIs(t, err, context.Canceled)
		require.Equal(t, "cancelled", result.Outcome)
		require.Equal(t, []byte{0}, secret)
	})
	t.Run("transport", func(t *testing.T) {
		result, err := NewWithRunner(failingUnlockRunner{err: errors.New("transport unavailable")}, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{Method: "pin", Secret: []byte{'1'}})
		require.Error(t, err)
		require.Equal(t, "transport_error", result.Outcome)
	})
}

func TestUnlockReportsHumanAndUnsupportedMethodsWithoutActuation(t *testing.T) {
	runner := &unlockRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	for _, method := range []string{"biometric", "pattern", "password"} {
		result, err := adapter.Unlock(context.Background(), strategy.UnlockRequest{Method: method, Secret: []byte("not-used")})
		require.NoError(t, err)
		if method == "biometric" {
			require.Equal(t, "human_required", result.Outcome)
		} else {
			require.Equal(t, "unsupported_method", result.Outcome)
		}
	}
	require.Empty(t, runner.calls)
}

func TestRestoreStateReLocksDeviceThatStartedLocked(t *testing.T) {
	runner := &restorationRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	err := adapter.RestoreState(context.Background(), strategy.DeviceState{LockState: "locked"})
	require.NoError(t, err)
	require.True(t, runner.locked)
	require.Contains(t, strings.Join(runner.calls, "\n"), "KEYCODE_POWER")
}

func TestRestoreStateWaitsForAsynchronousKeyguardTransition(t *testing.T) {
	runner := &restorationRunner{lockAfterProbes: 2}
	adapter := NewWithRunner(runner, "serial-1")

	err := adapter.RestoreState(context.Background(), strategy.DeviceState{LockState: "locked"})

	require.NoError(t, err)
	require.GreaterOrEqual(t, runner.lockProbeCount, 3)
	require.Contains(t, strings.Join(runner.calls, "\n"), "KEYCODE_POWER")
}

func TestRestoreStateLeavesOriginallyOffScreenOffWhenRelocking(t *testing.T) {
	runner := &screenRestoreRunner{screenOn: true}
	adapter := NewWithRunner(runner, "serial-1")

	err := adapter.RestoreState(context.Background(), strategy.DeviceState{LockState: "locked", ScreenState: "off"})

	require.NoError(t, err)
	require.False(t, runner.screenOn)
	require.True(t, runner.locked)
	power := indexOfCall(runner.calls, "KEYCODE_POWER")
	sleep := indexOfCall(runner.calls, "KEYCODE_SLEEP")
	require.NotEqual(t, -1, power)
	require.NotEqual(t, -1, sleep)
	require.Less(t, power, sleep, "screen restoration must follow re-locking")
}

func TestRestoreStateWaitsForDelayedScreenPowerTransition(t *testing.T) {
	runner := &screenRestoreRunner{screenOn: false, delaySleepReads: 52}
	adapter := NewWithRunner(runner, "serial-1")

	err := adapter.RestoreState(context.Background(), strategy.DeviceState{LockState: "locked", ScreenState: "off"})

	require.NoError(t, err)
	require.False(t, runner.screenOn)
	require.GreaterOrEqual(t, runner.powerReads, 52)
}
