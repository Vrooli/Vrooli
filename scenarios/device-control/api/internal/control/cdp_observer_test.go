package control

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appstorage"
	devices "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// newFakeCDPServer speaks enough of the DevTools protocol to prove the observer:
// it accepts a WebSocket, waits for the first enable command, then pushes the
// supplied events and keeps the socket open until the client closes it.
func newFakeCDPServer(t *testing.T, events ...string) string {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"type":"page","webSocketDebuggerUrl":"ws://` + r.Host + `/ws"}]`))
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		for _, event := range events {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(event)); err != nil {
				return
			}
		}
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
}

func TestCDPEventsFromMessageProjectsConsoleAndNetwork(t *testing.T) {
	console := cdpEventsFromMessage([]byte(`{"method":"Runtime.consoleAPICalled","params":{"type":"error","args":[{"type":"string","value":"boom"},{"type":"number","value":42}]}}`))
	require.Len(t, console, 1)
	require.Equal(t, "console", console[0].Modality)
	require.Equal(t, cdpConsole, console[0].Kind)
	require.Contains(t, string(console[0].Data), "boom")
	require.Contains(t, string(console[0].Data), "42")

	exception := cdpEventsFromMessage([]byte(`{"method":"Runtime.exceptionThrown","params":{"exceptionDetails":{"text":"Uncaught","url":"https://a.test/x.js"}}}`))
	require.Len(t, exception, 1)
	require.Equal(t, cdpException, exception[0].Kind)
	require.Contains(t, string(exception[0].Data), "Uncaught")

	request := cdpEventsFromMessage([]byte(`{"method":"Network.requestWillBeSent","params":{"requestId":"7","type":"XHR","request":{"method":"POST","url":"https://a.test/api"}}}`))
	require.Len(t, request, 1)
	require.Equal(t, "network", request[0].Modality)
	require.Equal(t, cdpRequest, request[0].Kind)
	require.Contains(t, string(request[0].Data), "https://a.test/api")

	response := cdpEventsFromMessage([]byte(`{"method":"Network.responseReceived","params":{"requestId":"7","response":{"status":404,"url":"https://a.test/api","mimeType":"text/plain"}}}`))
	require.Len(t, response, 1)
	require.Equal(t, cdpResponse, response[0].Kind)
	require.Contains(t, string(response[0].Data), "404")

	failure := cdpEventsFromMessage([]byte(`{"method":"Network.loadingFailed","params":{"requestId":"7","errorText":"net::ERR_FAILED","type":"XHR"}}`))
	require.Len(t, failure, 1)
	require.Equal(t, cdpFailure, failure[0].Kind)
	require.Contains(t, string(failure[0].Data), "net::ERR_FAILED")

	// A command result and an unfamiliar method produce nothing.
	require.Empty(t, cdpEventsFromMessage([]byte(`{"id":1,"result":{}}`)))
	require.Empty(t, cdpEventsFromMessage([]byte(`{"method":"Page.frameNavigated","params":{}}`)))
}

func TestObserveCDPStreamsConsoleAndNetworkFromASession(t *testing.T) {
	wsURL := newFakeCDPServer(t,
		`{"method":"Runtime.consoleAPICalled","params":{"type":"log","args":[{"type":"string","value":"hello"}]}}`,
		`{"method":"Network.requestWillBeSent","params":{"requestId":"1","request":{"method":"GET","url":"https://example.test/"}}}`,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got []CDPObservation
	err := observeCDP(ctx, wsURL, []string{"Runtime.enable", "Network.enable"}, func(observation CDPObservation) error {
		got = append(got, observation)
		if len(got) == 2 {
			return errObservationStreamClosed
		}
		return nil
	})
	require.True(t, errors.Is(err, errObservationStreamClosed), "observer should stop when the consumer stops: %v", err)
	require.Len(t, got, 2)
	require.Equal(t, "console", got[0].Modality)
	require.Equal(t, cdpConsole, got[0].Kind)
	require.Contains(t, string(got[0].Data), "hello")
	require.Equal(t, "network", got[1].Modality)
	require.Equal(t, cdpRequest, got[1].Kind)
	require.Contains(t, string(got[1].Data), "example.test")
}

func TestLoopbackCDPEndpointRejectsRemoteHosts(t *testing.T) {
	for _, ok := range []string{"ws://127.0.0.1:9222/devtools/page/1", "http://localhost:9222", "ws://[::1]:9222/x"} {
		_, err := loopbackCDPEndpoint(ok)
		require.NoError(t, err, ok)
	}
	for _, bad := range []string{"ws://93.184.216.34:9222/x", "http://example.com:9222", "ftp://127.0.0.1/x", "not-a-url"} {
		_, err := loopbackCDPEndpoint(bad)
		require.Error(t, err, bad)
	}
}

func TestResolveCDPWebSocketURLFromTargetList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/json/list", r.URL.Path)
		_, _ = w.Write([]byte(`[{"type":"page","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/abc"},{"type":"service_worker","webSocketDebuggerUrl":"ws://127.0.0.1:9222/sw"}]`))
	}))
	t.Cleanup(server.Close)
	resolved, err := resolveCDPWebSocketURL(context.Background(), server.URL)
	require.NoError(t, err)
	require.Equal(t, "ws://127.0.0.1:9222/devtools/page/abc", resolved)
}

func TestStreamObservationsEmitsConsoleOverAnExplicitCDPEndpoint(t *testing.T) {
	service, _ := newObservationStreamService(t)
	wsURL := newFakeCDPServer(t, `{"method":"Runtime.consoleAPICalled","params":{"type":"log","args":[{"type":"string","value":"hi"}]}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"console"}, StreamOptions{CDPEndpoint: wsURL}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityConsole && event.Kind == ObservationKindChange {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, "cdp", got.Transport)
	require.Contains(t, string(got.Data), "hi")
}

func TestActiveWebViewCDPEndpointFollowsTheAttachedWebView(t *testing.T) {
	svc := New(strategyregistry.New())
	svc.webViewAttachments["att-1"] = ownedWebViewAttachment{deviceID: "dev", endpoint: strategy.WebViewEndpoint{CDPEndpoint: "http://127.0.0.1:9222"}}
	svc.webViewAttachments["att-2"] = ownedWebViewAttachment{deviceID: "other", endpoint: strategy.WebViewEndpoint{CDPEndpoint: "http://127.0.0.1:9223"}}
	endpoint, ok := svc.activeWebViewCDPEndpoint("dev")
	require.True(t, ok)
	require.Equal(t, "http://127.0.0.1:9222", endpoint)
	_, ok = svc.activeWebViewCDPEndpoint("absent")
	require.False(t, ok)
}

func writeChromeDevToolsPort(t *testing.T, home, wsURL string) string {
	t.Helper()
	parsed, err := url.Parse(wsURL)
	require.NoError(t, err)
	require.NotEmpty(t, parsed.Port())
	directory := filepath.Join(home, ".config", "google-chrome")
	require.NoError(t, os.MkdirAll(directory, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "DevToolsActivePort"), []byte(parsed.Port()+"\n/devtools/browser/test\n"), 0o600))
	return "http://127.0.0.1:" + parsed.Port()
}

func TestDiscoverLocalCDPFromDeclaredBrowserProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wsURL := newFakeCDPServer(t)
	endpoint := writeChromeDevToolsPort(t, home, wsURL)
	resolver, err := appstorage.LoadResolver("")
	require.NoError(t, err)
	candidates := discoverLocalCDPFromProfiles(resolver)
	require.Len(t, candidates, 1)
	require.Equal(t, endpoint, candidates[0].endpoint)

	require.NoError(t, os.WriteFile(filepath.Join(home, ".config", "google-chrome", "DevToolsActivePort"), []byte("not-a-port\n"), 0o600))
	require.Empty(t, discoverLocalCDPFromProfiles(resolver), "an invalid port file is ignored")
}

func TestDiscoverLocalCDPFromDeclaredChromiumAndEdgeProfiles(t *testing.T) {
	for _, directory := range []string{".config/chromium", ".config/microsoft-edge", ".config/BraveSoftware/Brave-Browser"} {
		t.Run(directory, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			wsURL := newFakeCDPServer(t)
			parsed, err := url.Parse(wsURL)
			require.NoError(t, err)
			profile := filepath.Join(home, directory)
			require.NoError(t, os.MkdirAll(profile, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(profile, "DevToolsActivePort"), []byte(parsed.Port()+"\n/devtools/browser/test\n"), 0o600))
			resolver, err := appstorage.LoadResolver("")
			require.NoError(t, err)
			candidates := discoverLocalCDPFromProfiles(resolver)
			require.Len(t, candidates, 1)
			require.Equal(t, "http://127.0.0.1:"+parsed.Port(), candidates[0].endpoint)
		})
	}
}

func TestDiscoverLocalCDPFromProcessTreeResolvesUserDataDirAndIgnoresChildProcesses(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wsURL := newFakeCDPServer(t)
	parsed, err := url.Parse(wsURL)
	require.NoError(t, err)
	profile := filepath.Join(t.TempDir(), "profile")
	require.NoError(t, os.MkdirAll(profile, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(profile, "DevToolsActivePort"), []byte(parsed.Port()+"\n/devtools/browser/test\n"), 0o600))

	procRoot := t.TempDir()
	writeCmdline := func(pid string, args ...string) {
		directory := filepath.Join(procRoot, pid)
		require.NoError(t, os.MkdirAll(directory, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(directory, "cmdline"), []byte(strings.Join(args, "\x00")+"\x00"), 0o600))
	}
	writeCmdline("101", "/opt/google/chrome/chrome", "--remote-debugging-port=0", "--user-data-dir="+profile)
	writeCmdline("102", "/opt/google/chrome/chrome", "--type=renderer", "--remote-debugging-port=9333")
	writeCmdline("103", "/opt/google/chrome/chrome", "--type=gpu-process", "--remote-debugging-port=9444")
	writeCmdline("not-a-pid", "/opt/google/chrome/chrome", "--remote-debugging-port=9555")
	writeCmdline("104", "/usr/bin/unrelated-tool", "--remote-debugging-port=9666")

	resolver, err := appstorage.LoadResolver("")
	require.NoError(t, err)
	candidates := discoverLocalCDPFromProcessRoot(procRoot, resolver)
	require.Len(t, candidates, 1)
	require.Equal(t, "http://127.0.0.1:"+parsed.Port(), candidates[0].endpoint)
}

func TestReadDevToolsActivePortRejectsUnsafeFilesAndPorts(t *testing.T) {
	target := filepath.Join(t.TempDir(), "real")
	require.NoError(t, os.WriteFile(target, []byte("9222\n/devtools/browser/test\n"), 0o600))

	dir := t.TempDir()
	path := filepath.Join(dir, "DevToolsActivePort")
	require.NoError(t, os.Symlink(target, path))
	_, ok := readDevToolsActivePort(dir)
	require.False(t, ok, "a symlinked port file is ignored")

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("9", maxDevToolsActivePort+1)), 0o600))
	_, ok = readDevToolsActivePort(dir)
	require.False(t, ok, "an oversized port file is ignored")

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(path, []byte("0\n/devtools/browser/test\n"), 0o600))
	_, ok = readDevToolsActivePort(dir)
	require.False(t, ok, "port zero is not a connectable endpoint")

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(path, []byte("9222\n/devtools/browser/test\n"), 0o600))
	candidate, ok := readDevToolsActivePort(dir)
	require.True(t, ok)
	require.Equal(t, "http://127.0.0.1:9222", candidate.endpoint)
}

func TestStreamObservationsDiscoversLocalDesktopBrowserCDPWithoutExplicitEndpoint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wsURL := newFakeCDPServer(t, `{"method":"Runtime.consoleAPICalled","params":{"type":"log","args":[{"type":"string","value":"auto-hi"}]}}`)
	endpoint := writeChromeDevToolsPort(t, home, wsURL)
	service := New(strategyregistry.New())
	service.localCDPDiscovery = func() (string, bool) {
		resolver, err := appstorage.LoadResolver("")
		if err != nil {
			return "", false
		}
		candidates := discoverLocalCDPFromProfiles(resolver)
		if len(candidates) == 0 {
			return "", false
		}
		return candidates[0].endpoint, true
	}
	service.devices.Upsert(devices.Record{
		ID: "host-desktop", StrategyID: "host-desktop", Transport: "local",
		TransportKind: strategy.TransportKindDesktop, Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got ObservationEvent
	err := service.StreamObservations(ctx, "host-desktop", []string{"console"}, StreamOptions{}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityConsole && event.Kind == ObservationKindChange {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, "cdp", got.Transport)
	require.Contains(t, string(got.Data), "auto-hi")
	surface, err := service.DeviceSurface(context.Background(), "host-desktop", false)
	require.NoError(t, err)
	require.Equal(t, endpoint, surface.LiveCDPEndpoint)
	require.Contains(t, surface.NextActions, "device-control device follow host-desktop --modality console --modality network")
}

func TestRemoteDeviceDoesNotInheritLocalBrowserCDP(t *testing.T) {
	service, _ := newObservationStreamService(t)
	service.localCDPDiscovery = func() (string, bool) { return "http://127.0.0.1:9222", true }
	endpoint, ok, err := service.cdpEndpointForObservation("stream-device", "")
	require.NoError(t, err)
	require.False(t, ok)
	require.Empty(t, endpoint)
}

func TestSplitCommandLineHandlesChromiumSpaceRewrittenTitle(t *testing.T) {
	args := splitCommandLine([]byte("/opt/google/chrome/chrome --headless=new --remote-debugging-port=0 --user-data-dir=/tmp/profile\x00"))
	require.Equal(t, []string{"/opt/google/chrome/chrome", "--headless=new", "--remote-debugging-port=0", "--user-data-dir=/tmp/profile"}, args)
	args = splitCommandLine([]byte("/bin/app\x00--flag\x00"))
	require.Equal(t, []string{"/bin/app", "--flag"}, args)
}

func TestRemoteDebuggingProcessArgsRequireOwningBrowserProcess(t *testing.T) {
	port, userDataDir, hasFlag, child := remoteDebuggingArgs([]string{"/opt/google/chrome/chrome", "--user-data-dir=/tmp/profile", "--remote-debugging-port=9222", "--no-first-run"})
	require.Equal(t, 9222, port)
	require.Equal(t, "/tmp/profile", userDataDir)
	require.True(t, hasFlag)
	require.False(t, child)

	port, userDataDir, hasFlag, child = remoteDebuggingArgs([]string{"/opt/google/chrome/chrome", "--type=renderer", "--remote-debugging-port=9222"})
	require.Zero(t, port)
	require.Empty(t, userDataDir)
	require.False(t, hasFlag)
	require.True(t, child)
}

func TestStreamObservationsGapsConsoleWithoutASurface(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"console"}, StreamOptions{}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityConsole && event.Kind == ObservationKindGap {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF))
	require.Contains(t, got.Reason, "no debug-enabled WebView")
	require.NotEmpty(t, got.NextAction)
}

func TestStreamObservationsRejectsRemoteCDPEndpoint(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"console"}, StreamOptions{CDPEndpoint: "ws://93.184.216.34:9222/devtools/page/1"}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityConsole && event.Kind == ObservationKindGap {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF))
	require.Contains(t, got.Reason, "loopback")
}
