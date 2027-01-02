package androidadb

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func webViewTestEndpoint() strategy.WebViewEndpoint {
	return strategy.WebViewEndpoint{
		Package: "com.example.safe", Socket: "webview_devtools_remote_4321",
		CDPEndpoint: "http://127.0.0.1:43123", RendererID: "renderer-1", Transport: "adb-forward",
	}
}

func TestDetachWebViewRemovesOnlyVerifiedOwnedForward(t *testing.T) {
	endpoint := webViewTestEndpoint()
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 forward --list": []byte("serial-1 tcp:43123 localabstract:webview_devtools_remote_4321\n"),
	}}
	err := NewWithRunner(runner, "serial-1").DetachWebView(context.Background(), endpoint)
	require.NoError(t, err)
	require.Equal(t, 1, countCalls(runner, "adb -s serial-1 forward --remove tcp:43123"))
	require.Equal(t, 1, countCalls(runner, "adb -s serial-1 forward --list"))
}

func TestDetachWebViewIsIdempotentWhenForwardIsAlreadyGone(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{"adb -s serial-1 forward --list": []byte("serial-1 tcp:4040 localabstract:other\n")}}
	err := NewWithRunner(runner, "serial-1").DetachWebView(context.Background(), webViewTestEndpoint())
	require.NoError(t, err)
	require.Zero(t, countCalls(runner, "adb -s serial-1 forward --remove tcp:43123"))
}

func TestDetachWebViewRefusesReusedPortWithoutRemovingIt(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{"adb -s serial-1 forward --list": []byte("serial-1 tcp:43123 localabstract:other\n")}}
	err := NewWithRunner(runner, "serial-1").DetachWebView(context.Background(), webViewTestEndpoint())
	require.ErrorContains(t, err, "different mapping")
	require.Zero(t, countCalls(runner, "adb -s serial-1 forward --remove tcp:43123"))
}

func TestDetachWebViewRejectsNonLocalEndpointBeforeADB(t *testing.T) {
	runner := &scriptedRunner{}
	endpoint := webViewTestEndpoint()
	endpoint.CDPEndpoint = "http://127.0.0.1.evil.test:43123"
	err := NewWithRunner(runner, "serial-1").DetachWebView(context.Background(), endpoint)
	require.ErrorContains(t, err, "not a local forwarded CDP endpoint")
	require.Empty(t, runner.calls)
}

func TestDetachWebViewReadbackConfirmsTimedOutRemove(t *testing.T) {
	remove := "adb -s serial-1 forward --remove tcp:43123"
	list := "adb -s serial-1 forward --list"
	runner := &scriptedRunner{
		responses: map[string][]byte{list: []byte("serial-1 tcp:43123 localabstract:webview_devtools_remote_4321\n")},
		errors:    map[string]error{remove: errors.New("synthetic remove timeout")},
	}
	err := NewWithRunner(runner, "serial-1").DetachWebView(context.Background(), webViewTestEndpoint())
	require.ErrorContains(t, err, "synthetic remove timeout")
	require.Equal(t, 2, countCalls(runner, list))
	require.Equal(t, 1, countCalls(runner, remove))
}

func TestDetachWebViewTreatsTimedOutRemoveAsSuccessAfterAbsentReadback(t *testing.T) {
	remove := "adb -s serial-1 forward --remove tcp:43123"
	list := "adb -s serial-1 forward --list"
	runner := &sequentialListRunner{
		initial:        []byte("serial-1 tcp:43123 localabstract:webview_devtools_remote_4321\n"),
		after:          []byte(""),
		scriptedRunner: &scriptedRunner{errors: map[string]error{remove: errors.New("synthetic response lost after remove")}},
	}
	err := NewWithRunner(runner, "serial-1").DetachWebView(context.Background(), webViewTestEndpoint())
	require.NoError(t, err)
	require.Equal(t, 2, countCalls(runner.scriptedRunner, list))
}

type sequentialListRunner struct {
	*scriptedRunner
	initial []byte
	after   []byte
}

func (r *sequentialListRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := "adb -s serial-1 forward --list"
	if len(args) == 4 && args[0] == "-s" && args[1] == "serial-1" && args[2] == "forward" && args[3] == "--list" {
		r.scriptedRunner.mu.Lock()
		defer r.scriptedRunner.mu.Unlock()
		r.scriptedRunner.calls = append(r.scriptedRunner.calls, command)
		if len(r.scriptedRunner.callsFor(command)) == 1 {
			return r.initial, nil
		}
		return r.after, nil
	}
	return r.scriptedRunner.Run(ctx, name, args...)
}

func (r *scriptedRunner) callsFor(command string) []string {
	var calls []string
	for _, call := range r.calls {
		if call == command {
			calls = append(calls, call)
		}
	}
	return calls
}

func TestWebViewDetachRefusesAnotherSerialWithSamePIDAndPort(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{"adb -s serial-1 forward --list": []byte("serial-2 tcp:43123 localabstract:webview_devtools_remote_4321\n")}}
	a := NewWithRunner(runner, "serial-1")
	state, err := a.InspectWebViewForward(t.Context(), webViewTestEndpoint())
	require.NoError(t, err)
	require.Equal(t, strategy.WebViewForwardReused, state)
	require.Error(t, a.DetachWebView(t.Context(), webViewTestEndpoint()))
	require.Zero(t, countCalls(runner, "adb -s serial-1 forward --remove tcp:43123"))
}
