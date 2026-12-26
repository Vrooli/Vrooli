package androidadb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type webViewLifecycleRunner struct {
	mu                sync.Mutex
	pids              string
	sockets           string
	forwardPort       string
	forwardSocket     string
	forwardErr        error
	createBeforeError bool
	calls             []string
}

func (r *webViewLifecycleRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	command := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, command)
	if strings.Contains(command, " shell pidof ") {
		return []byte(r.pids), nil
	}
	if strings.Contains(command, " shell cat /proc/net/unix") {
		return []byte(r.sockets), nil
	}
	if strings.HasSuffix(command, " forward --list") {
		if r.forwardPort == "" {
			return nil, nil
		}
		return []byte(fmt.Sprintf("serial-1 tcp:%s localabstract:%s\n", r.forwardPort, r.forwardSocket)), nil
	}
	if len(args) == 6 && args[2] == "forward" && args[3] == "--no-rebind" && strings.HasPrefix(args[4], "tcp:") {
		port := strings.TrimPrefix(args[4], "tcp:")
		socket := strings.TrimPrefix(args[5], "localabstract:")
		if r.forwardPort == port && r.forwardSocket != socket {
			return nil, fmt.Errorf("synthetic port already belongs to another socket")
		}
		if r.forwardErr != nil && !r.createBeforeError {
			return nil, r.forwardErr
		}
		r.forwardPort = port
		r.forwardSocket = socket
		if r.forwardErr != nil {
			return nil, r.forwardErr
		}
		return []byte(""), nil
	}
	if len(args) == 5 && args[2] == "forward" && args[3] == "--remove" {
		if strings.TrimPrefix(args[4], "tcp:") == r.forwardPort {
			r.forwardPort = ""
			r.forwardSocket = ""
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected synthetic command: %s", command)
}

func (r *webViewLifecycleRunner) count(fragment string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, call := range r.calls {
		if strings.Contains(call, fragment) {
			count++
		}
	}
	return count
}

func TestAttachWebViewMatchesPackageProcessAndAllocatesCDPForward(t *testing.T) {
	runner := &webViewLifecycleRunner{pids: "4321\n", sockets: "Num RefCount Protocol Flags Type St Inode Path\n0001 2 0 10000 1 01 7 @webview_devtools_remote_4321\n"}
	adapter := NewWithRunner(runner, "serial-1")
	adapter.rendererTarget = func(context.Context, string) (string, string, error) {
		return "renderer-1", "https://example.test", nil
	}
	endpoint, err := exerciseWebViewForward(t, adapter, "com.example.hello")
	require.NoError(t, err)
	require.Equal(t, "com.example.hello", endpoint.Package)
	require.Equal(t, "webview_devtools_remote_4321", endpoint.Socket)
	require.Regexp(t, `^http://127\.0\.0\.1:[1-9][0-9]*$`, endpoint.CDPEndpoint)
	require.Equal(t, "renderer-1", endpoint.RendererID)
	require.Equal(t, "adb-forward", endpoint.Transport)
	require.Equal(t, 1, runner.count("--no-rebind tcp:"))
}

func TestAttachWebViewClassifiesPortForwardFailure(t *testing.T) {
	forwardErr := errors.New("forward timed out with device transport details")
	runner := &webViewLifecycleRunner{pids: "4321\n", sockets: "Num RefCount Protocol Flags Type St Inode Path\n0001 2 0 10000 1 01 7 @webview_devtools_remote_4321\n", forwardErr: forwardErr}
	_, err := exerciseWebViewForward(t, NewWithRunner(runner, "serial-1"), "com.example.hello")
	var failure *strategy.WebViewAttachFailure
	require.ErrorAs(t, err, &failure)
	require.Equal(t, strategy.WebViewStageForwardReadback, failure.Stage)
	require.ErrorIs(t, err, forwardErr)
}

func TestPrepareWebViewAttachDoesNotCreateForward(t *testing.T) {
	runner := &webViewLifecycleRunner{pids: "4321\n", sockets: "Num RefCount Protocol Flags Type St Inode Path\n0001 2 0 10000 1 01 7 @webview_devtools_remote_4321\n"}
	endpoint, err := NewWithRunner(runner, "serial-1").PrepareWebViewAttach(context.Background(), "com.example.hello")
	require.NoError(t, err)
	require.Regexp(t, `^http://127\.0\.0\.1:[1-9][0-9]*$`, endpoint.CDPEndpoint)
	require.Equal(t, "webview_devtools_remote_4321", endpoint.Socket)
	require.Zero(t, runner.count(" forward tcp:"))
}

func TestActivateWebViewKeepsLostResponseExactMappingUnresolved(t *testing.T) {
	runner := &webViewLifecycleRunner{forwardErr: errors.New("synthetic response lost after command"), createBeforeError: true}
	adapter := NewWithRunner(runner, "serial-1")
	endpoint := strategy.WebViewEndpoint{Package: "com.example.hello", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43123", Transport: "adb-forward"}
	_, err := adapter.ActivateWebViewAttach(context.Background(), endpoint)
	var failure *strategy.WebViewAttachFailure
	require.ErrorAs(t, err, &failure)
	require.Equal(t, strategy.WebViewStageForwardReadback, failure.Stage)
	require.ErrorContains(t, err, "ownership is uncertain")
	require.Equal(t, 2, runner.count("forward --list"))
	require.Zero(t, runner.count("forward --remove"))
}

func TestActivateWebViewRefusesReusedPortWithoutRemovingOtherMapping(t *testing.T) {
	runner := &webViewLifecycleRunner{forwardPort: "43123", forwardSocket: "webview_devtools_remote_9999"}
	adapter := NewWithRunner(runner, "serial-1")
	endpoint := strategy.WebViewEndpoint{Package: "com.example.hello", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43123", Transport: "adb-forward"}
	_, err := adapter.ActivateWebViewAttach(context.Background(), endpoint)
	require.ErrorContains(t, err, "already owned by an existing mapping")
	require.Zero(t, runner.count("forward --remove"))
	require.Equal(t, "webview_devtools_remote_9999", runner.forwardSocket)
}

func TestInspectWebViewForwardIsReadOnlyAndDistinguishesExactMapping(t *testing.T) {
	endpoint := strategy.WebViewEndpoint{Package: "com.example.hello", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43123", Transport: "adb-forward"}
	runner := &webViewLifecycleRunner{forwardPort: "43123", forwardSocket: endpoint.Socket}
	adapter := NewWithRunner(runner, "serial-1")
	state, err := adapter.InspectWebViewForward(context.Background(), endpoint)
	require.NoError(t, err)
	require.Equal(t, strategy.WebViewForwardMatches, state)
	require.Zero(t, runner.count("forward --remove"))
	runner.forwardSocket = "webview_devtools_remote_9999"
	state, err = adapter.InspectWebViewForward(context.Background(), endpoint)
	require.NoError(t, err)
	require.Equal(t, strategy.WebViewForwardReused, state)
	runner.forwardPort = ""
	state, err = adapter.InspectWebViewForward(context.Background(), endpoint)
	require.NoError(t, err)
	require.Equal(t, strategy.WebViewForwardAbsent, state)
	require.Zero(t, runner.count("forward --remove"))
}

func TestWebViewSocketMatchingRejectsDifferentProcess(t *testing.T) {
	_, err := webViewSocketForPID([]byte("0001 2 0 10000 1 01 7 @webview_devtools_remote_9876\n"), "4321")
	require.ErrorContains(t, err, "matched process 4321")
}

func TestAttachWebViewMatchesAnyExactPIDFromPackageProcessSet(t *testing.T) {
	runner := &webViewLifecycleRunner{pids: "4321 9876\n", sockets: "Num RefCount Protocol Flags Type St Inode Path\n" +
		"0001 2 0 10000 1 01 7 @webview_devtools_remote_19876\n" +
		"0001 2 0 10000 1 01 7 @webview_devtools_remote_9876_child\n" +
		"0001 2 0 10000 1 01 7 @webview_devtools_remote_9876\n"}
	adapter := NewWithRunner(runner, "serial-1")
	adapter.rendererTarget = func(context.Context, string) (string, string, error) {
		return "renderer-1", "https://example.test", nil
	}
	endpoint, err := exerciseWebViewForward(t, adapter, "com.example.hello")
	require.NoError(t, err)
	require.Equal(t, "webview_devtools_remote_9876", endpoint.Socket)
}

func TestWebViewSocketMatchingRequiresExactPIDSuffix(t *testing.T) {
	data := []byte("0001 2 0 10000 1 01 7 @webview_devtools_remote_98765\n" +
		"0001 2 0 10000 1 01 7 @webview_devtools_remote_9876_child\n")
	_, err := webViewSocketForPID(data, "9876")
	require.ErrorContains(t, err, "matched process 9876")
}

func TestWebViewRendererFailureLeavesSingleDetachToJournal(t *testing.T) {
	runner := &webViewLifecycleRunner{pids: "4321\n", sockets: "Num RefCount Protocol Flags Type St Inode Path\n0001 2 0 10000 1 01 7 @webview_devtools_remote_4321\n"}
	adapter := NewWithRunner(runner, "serial-1")
	adapter.rendererTarget = func(context.Context, string) (string, string, error) {
		return "", "", errors.New("synthetic renderer discovery failure")
	}
	prepared, err := adapter.PrepareWebViewAttach(t.Context(), "com.example.hello")
	require.NoError(t, err)
	_, err = adapter.ActivateWebViewAttach(t.Context(), prepared)
	var failure *strategy.WebViewAttachFailure
	require.ErrorAs(t, err, &failure)
	require.Equal(t, strategy.WebViewStageRendererDiscovery, failure.Stage)
	require.Zero(t, runner.count("forward --remove tcp:"))
	require.NoError(t, adapter.DetachWebView(t.Context(), prepared))
	require.Equal(t, 1, runner.count("forward --remove tcp:"))
}

func exerciseWebViewForward(t *testing.T, controller strategy.WebViewController, pkg string) (strategy.WebViewEndpoint, error) {
	t.Helper()
	endpoint, err := controller.PrepareWebViewAttach(t.Context(), pkg)
	if err != nil {
		return strategy.WebViewEndpoint{}, err
	}
	return controller.ActivateWebViewAttach(t.Context(), endpoint)
}
