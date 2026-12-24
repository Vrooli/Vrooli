package androidadb

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type streamingScriptedRunner struct{ *scriptedRunner }

func (r *streamingScriptedRunner) stream(context.Context, string, ...string) (*exec.Cmd, error) {
	return nil, errors.New("unexpected bridge start")
}

type recordingInputBridge struct {
	mu       sync.Mutex
	commands []androidinput.Command
	err      error
	closed   int
}

func (b *recordingInputBridge) Execute(_ context.Context, command androidinput.Command) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return b.err
	}
	b.commands = append(b.commands, command)
	return nil
}

func (b *recordingInputBridge) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed++
	return nil
}

func (b *recordingInputBridge) snapshot() []androidinput.Command {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]androidinput.Command(nil), b.commands...)
}

func bridgeFixture(t *testing.T, bridge workspaceInputExecutor) (*Adapter, *scriptedRunner) {
	t.Helper()
	runner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(&streamingScriptedRunner{scriptedRunner: runner}, "serial")
	state := adapter.workspaceInput
	<-state.gate
	state.bridge, state.selector = bridge, "serial"
	state.gate <- struct{}{}
	t.Cleanup(func() {
		<-state.gate
		if state.idle != nil {
			state.idle.Stop()
			state.idle = nil
		}
		if state.bridge != nil {
			_ = state.bridge.Close()
			state.bridge = nil
		}
		state.gate <- struct{}{}
	})
	return adapter, runner
}

func TestPersistentInputBridgeCarriesGeneralAndroidInput(t *testing.T) {
	bridge := &recordingInputBridge{}
	adapter, runner := bridgeFixture(t, bridge)
	ctx := context.Background()

	require.NoError(t, adapter.Actuate(ctx, strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: "KEYCODE_DPAD_DOWN"}}))
	require.NoError(t, adapter.Actuate(ctx, strategy.Actuation{Pointer: &strategy.PointerEvent{X: 120, Y: 340}}))
	require.NoError(t, adapter.Actuate(ctx, strategy.Actuation{Text: "hello world"}))
	require.NoError(t, adapter.Actuate(ctx, strategy.Actuation{Action: "swipe", Value: "1,2,3,4,250"}))
	require.NoError(t, adapter.Actuate(ctx, strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: "double-tap", X: 10, Y: 20}}))

	require.Empty(t, runner.calls, "bridge-backed input must not spawn adb shell input")
	require.Equal(t, []androidinput.Command{
		{Kind: "key", Key: "KEYCODE_DPAD_DOWN"},
		{Kind: "tap", X: 120, Y: 340},
		{Kind: "text", Text: "hello%sworld"},
		{Kind: "swipe", X: 1, Y: 2, EndX: 3, EndY: 4, DurationMS: 250},
		{Kind: "tap", X: 10, Y: 20},
		{Kind: "tap", X: 10, Y: 20},
	}, bridge.snapshot())
}

func TestPersistentInputBridgeFallsBackWhenTransportCannotHostIt(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(runner, "serial")
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: "KEYCODE_HOME"}}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{X: 1, Y: 2}}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Text: "a b"}))
	require.Equal(t, []string{
		"adb -s serial shell input keyevent KEYCODE_HOME",
		"adb -s serial shell input tap 1 2",
		"adb -s serial shell input text a%sb",
	}, runner.calls)
}

func TestPersistentInputBridgeStartFailureFallsBackToADBInput(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial shell getprop ro.build.version.sdk": []byte("25\n"),
	}}
	adapter := NewWithRunner(&streamingScriptedRunner{scriptedRunner: runner}, "serial")
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: "KEYCODE_HOME"}}))
	require.Equal(t, []string{
		"adb -s serial shell getprop ro.build.version.sdk",
		"adb -s serial shell input keyevent KEYCODE_HOME",
	}, runner.calls)
	state := adapter.workspaceInput
	require.False(t, state.retryAfter.IsZero(), "a failed start is cooled down instead of retried per action")
}

func TestPersistentInputBridgeDoesNotReplayUncertainDelivery(t *testing.T) {
	bridge := &recordingInputBridge{err: androidinput.ErrUncertainDelivery}
	adapter, runner := bridgeFixture(t, bridge)
	err := adapter.Actuate(context.Background(), strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: "KEYCODE_HOME"}})
	require.ErrorIs(t, err, androidinput.ErrUncertainDelivery)
	require.Empty(t, runner.calls, "an uncertain bridge delivery must never fall back to another input path")
	require.Equal(t, 1, bridge.closed)
}
