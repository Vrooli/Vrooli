package androidadb

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/stretchr/testify/require"
)

func TestUnlockReportsHumanAndUnsupportedMethodsWithoutActuation(t *testing.T) {
	runner := &unlockRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	for method, want := range map[string]string{"biometric": "human_required", "swipe": "unsupported_method", "face": "unsupported_method"} {
		result, err := adapter.Unlock(context.Background(), strategy.UnlockRequest{Method: method, Secret: []byte("not-used")})
		require.NoError(t, err)
		require.Equal(t, want, result.Outcome)
	}
	// A value the method cannot enter is refused before the display is touched.
	for method, secret := range map[string]string{"pin": "12a4", "pattern": "1223", "password": "café"} {
		result, err := adapter.Unlock(context.Background(), strategy.UnlockRequest{Method: method, Secret: []byte(secret)})
		require.NoError(t, err)
		require.Equal(t, "invalid_credential", result.Outcome, method)
	}
	require.Empty(t, runner.calls)
}

// The grid is read from the device. One touch goes down on the first dot,
// moves through the center of each next dot and lifts on the last.
func TestUnlockDrawsASavedPatternThroughTheDotsOnTheDevice(t *testing.T) {
	for sdk, verb := range map[string]string{"36": "motionevent", "29": "event"} {
		runner := &unlockRunner{sdk: sdk, tree: `<node resource-id="com.android.systemui:id/lockPatternView" class="android.view.View" bounds="[0,174][320,494]" />`}
		secret := []byte("1236")
		result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{Method: "pattern", Secret: secret, AttemptLimit: 2 * time.Second, Settle: time.Millisecond})
		require.NoError(t, err)
		require.Equal(t, strategy.UnlockResult{Outcome: "unlocked", Attempts: 1}, result)
		calls := strings.Join(runner.calls, "\n")
		require.Contains(t, calls, "shell wm dismiss-keyguard")
		require.Contains(t, calls, "input "+verb+" DOWN 53 227 && input "+verb+" MOVE 160 227 && input "+verb+" MOVE 266 227 && input "+verb+" MOVE 266 334 && input "+verb+" UP 266 334")
		require.NotContains(t, calls, "1236")
		require.Equal(t, []byte{0, 0, 0, 0}, secret)
	}
}

func TestUnlockTypesASavedPasswordOneCharacterAtATime(t *testing.T) {
	runner := &unlockRunner{tree: `<node resource-id="com.android.systemui:id/passwordEntry" class="android.widget.EditText" bounds="[40,200][280,248]" />`}
	result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{Method: "password", Secret: []byte("a b'9"), AttemptLimit: 2 * time.Second, Settle: time.Millisecond})
	require.NoError(t, err)
	require.Equal(t, "unlocked", result.Outcome)
	calls := strings.Join(runner.calls, "\n") + "\n"
	require.NotContains(t, calls, "a b'9")
	for _, part := range []string{"shell input text 'a'\n", "KEYCODE_SPACE", "shell input text 'b'\n", `shell input text ''\'''`, "shell input text '9'\n", "KEYCODE_ENTER"} {
		require.Contains(t, calls, part)
	}
}

// A vendor lock screen without the stock credential view is not guessed at,
// and a device too old to hold a touch is refused before any touch.
func TestUnlockDoesNotGuessWhereAnUnknownLockScreenTakesItsCode(t *testing.T) {
	old := unlockViewWait
	unlockViewWait = 0
	defer func() { unlockViewWait = old }()
	for method, runner := range map[string]*unlockRunner{"pattern": {sdk: "36"}, "password": {}, "pattern ": {sdk: "28"}} {
		result, err := NewWithRunner(runner, "serial-1").Unlock(context.Background(), strategy.UnlockRequest{Method: strings.TrimSpace(method), Secret: []byte("1236"), AttemptLimit: 2 * time.Second, Settle: time.Millisecond})
		require.NoError(t, err)
		require.Equal(t, strategy.UnlockResult{Outcome: "unsupported_method", Detail: "the saved unlock method could not be entered on this lock screen"}, result)
		require.NotContains(t, strings.Join(runner.calls, "\n"), "input text")
		require.NotContains(t, strings.Join(runner.calls, "\n"), "DOWN")
	}
}

// Opt-in proof on attached equipment. It enters the given method on a locked
// device and requires a verified unlock. Run it against a disposable emulator
// whose lock was set with Android's locksettings tool.
func TestUnlockProofOnAttachedEquipment(t *testing.T) {
	serial, method, secret := os.Getenv("DEVICE_CONTROL_UNLOCK_PROOF_SERIAL"), os.Getenv("DEVICE_CONTROL_UNLOCK_PROOF_METHOD"), os.Getenv("DEVICE_CONTROL_UNLOCK_PROOF_SECRET")
	if serial == "" || method == "" {
		t.Skip("set DEVICE_CONTROL_UNLOCK_PROOF_SERIAL, _METHOD and _SECRET to enter a lock on attached equipment")
	}
	want := os.Getenv("DEVICE_CONTROL_UNLOCK_PROOF_EXPECT")
	if want == "" {
		want = "unlocked"
	}
	started := time.Now()
	result, err := NewWithConfig(Config{Serial: serial}).Unlock(context.Background(), strategy.UnlockRequest{Method: method, Secret: []byte(secret), MaxAttempts: 1})
	require.NoError(t, err)
	t.Logf("%s on %s: %s in %s", method, serial, result.Outcome, time.Since(started).Round(100*time.Millisecond))
	require.Equal(t, want, result.Outcome, result.Detail)
}
