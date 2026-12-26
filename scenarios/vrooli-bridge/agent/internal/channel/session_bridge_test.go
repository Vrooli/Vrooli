package channel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"vrooli-bridge/agent/internal/config"

	connectrpc "connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/bridgemedia"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	"google.golang.org/protobuf/proto"
)

func TestOpenNodeSessionUsesNativePTYAndResizes(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "creack/pty reports unsupported on Windows; the agent uses the documented pipe fallback")
	}

	c := NewClient(config.Config{}, WithLogger(log.Default()))
	c.openNodeSession("session-pty", &sessionv1.Open{Shell: "/bin/sh"})
	t.Cleanup(func() { c.closeNodeSession("session-pty", "test_done") })

	var current *nodeSession
	require.Eventually(t, func() bool {
		c.mu.Lock()
		current = c.sessions["session-pty"]
		c.mu.Unlock()
		return current != nil
	}, time.Second, time.Millisecond)
	require.NotNil(t, current.terminal, "supported Unix targets must allocate a native PTY")

	c.resizeNodeSession("session-pty", &sessionv1.Resize{Columns: 120, Rows: 40})
}

func TestInteractiveShellDefaultsBeforeCleaningEmptyInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "default shell selection is platform-specific on Windows")
	}
	t.Setenv("SHELL", "")
	require.Equal(t, "/bin/sh", interactiveShell(""))
	require.Equal(t, "/bin/sh", interactiveShell("   "))
}

func TestInteractiveShellFallsBackWhenDefaultIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "POSIX fallback shell selection is platform-specific on Windows")
	}
	t.Setenv("SHELL", "/does/not/exist/zsh")
	require.Equal(t, "/bin/sh", interactiveShell(""))
}

func TestInteractiveCommandEnvMakesConfiguredVrooliBinDiscoverable(t *testing.T) {
	env := interactiveCommandEnv("/Users/test/.vrooli/bin/vrooli", []string{"PATH=/usr/bin:/bin", "HOME=/Users/test"})
	require.Contains(t, env, "HOME=/Users/test")
	var pathValue string
	for _, value := range env {
		if strings.HasPrefix(value, "PATH=") {
			pathValue = strings.TrimPrefix(value, "PATH=")
		}
	}
	require.Equal(t, "/Users/test/.vrooli/bin:/usr/bin:/bin", pathValue)
}

// TestTerminalSessionEnvDescribesTheBrowserTerminal pins the remote backspace
// defect: a launchd-started agent passed its shells no TERM, so zsh drew each
// backspace as trailing spaces instead of erasing.
func TestTerminalSessionEnvDescribesTheBrowserTerminal(t *testing.T) {
	env := terminalSessionEnv([]string{"PATH=/usr/bin:/bin", "HOME=/Users/test"})
	require.Contains(t, env, "TERM=xterm-256color")
	require.Contains(t, env, "COLORTERM=truecolor")
	require.Contains(t, env, "LANG=en_US.UTF-8")
	require.Contains(t, env, "HOME=/Users/test")

	dumb := terminalSessionEnv([]string{"TERM=dumb"})
	require.Contains(t, dumb, "TERM=xterm-256color")
	require.NotContains(t, dumb, "TERM=dumb")
}

func TestTerminalSessionEnvKeepsWhatTheHostChose(t *testing.T) {
	env := terminalSessionEnv([]string{"TERM=screen-256color", "COLORTERM=24bit", "LC_ALL=de_DE.UTF-8"})
	require.Contains(t, env, "TERM=screen-256color")
	require.Contains(t, env, "COLORTERM=24bit")
	for _, entry := range env {
		require.False(t, strings.HasPrefix(entry, "LANG="), "must not add LANG over the host's LC_ALL: %v", env)
	}
}

type desktopOwnerFixture struct {
	desktopv1connect.UnimplementedDesktopOwnerServiceHandler
	observedSession string
	actedCommand    string
}

type recordingDesktopAdapter struct {
	commands []*sessionv1.DesktopCommand
	stopped  bool
}

func (a *recordingDesktopAdapter) Execute(_ context.Context, _ *sessionv1.Binding, command *sessionv1.DesktopCommand) (*sessionv1.DesktopResult, error) {
	a.commands = append(a.commands, command)
	return &sessionv1.DesktopResult{CommandId: command.GetCommandId()}, nil
}

func (a *recordingDesktopAdapter) Stop(context.Context, *sessionv1.Binding) error {
	a.stopped = true
	return nil
}

func (f *desktopOwnerFixture) Observe(_ context.Context, req *connectrpc.Request[desktopv1.OwnerObserveRequest]) (*connectrpc.Response[desktopv1.ObserveResponse], error) {
	f.observedSession = req.Msg.Session.GetSessionId()
	return connectrpc.NewResponse(&desktopv1.ObserveResponse{DisplayId: "display", GeometryRevision: "geometry", Width: 1, Height: 1}), nil
}

func (f *desktopOwnerFixture) Act(_ context.Context, req *connectrpc.Request[desktopv1.OwnerActRequest]) (*connectrpc.Response[desktopv1.ActResponse], error) {
	f.actedCommand = req.Msg.CommandId
	return connectrpc.NewResponse(&desktopv1.ActResponse{Receipt: &desktopv1.Receipt{CommandId: req.Msg.CommandId, Outcome: "accepted"}}), nil
}

func (f *desktopOwnerFixture) Stop(context.Context, *connectrpc.Request[desktopv1.OwnerStopRequest]) (*connectrpc.Response[desktopv1.StopResponse], error) {
	return connectrpc.NewResponse(&desktopv1.StopResponse{}), nil
}

func TestUnixDesktopAdapterUsesLeaseScopedOwnerRPC(t *testing.T) {
	dir := socketDir(t)
	socket := filepath.Join(dir, "desktop-owner.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	fixture := &desktopOwnerFixture{}
	_, handler := desktopv1connect.NewDesktopOwnerServiceHandler(fixture)
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close(); <-done })

	adapter := NewUnixDesktopAdapter(socket)
	binding := &sessionv1.Binding{
		Surface:   &commonv1.SurfaceRef{Target: &commonv1.TargetRef{OwnerScenario: "vrooli-bridge", ResourceId: "node-1", HostNodeId: "node-1"}, OwnerScenario: "device-control", SurfaceId: "desktop"},
		Transport: "desktop", LeaseId: "lease-42", LeaseEpoch: 7, OwnerId: "owner-1", PolicyRevision: "policy-3",
	}
	result, err := adapter.Execute(context.Background(), binding, &sessionv1.DesktopCommand{CommandId: "cmd-1", Operation: sessionv1.DesktopCommandOperation_DESKTOP_COMMAND_OPERATION_OBSERVE})
	require.NoError(t, err)
	require.Equal(t, "lease-42", fixture.observedSession)
	require.Equal(t, "cmd-1", result.GetCommandId())
	require.NotNil(t, result.GetObservation())

	result, err = adapter.Execute(context.Background(), binding, &sessionv1.DesktopCommand{CommandId: "cmd-2", Operation: sessionv1.DesktopCommandOperation_DESKTOP_COMMAND_OPERATION_ACT, Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_MOVE, DisplayId: "display", X: 1, Y: 1}}}})
	require.NoError(t, err)
	require.Equal(t, "cmd-2", fixture.actedCommand)
	require.Equal(t, "accepted", result.GetAct().GetReceipt().GetOutcome())

	_, err = adapter.Execute(context.Background(), binding, &sessionv1.DesktopCommand{CommandId: "cmd-3", Operation: sessionv1.DesktopCommandOperation_DESKTOP_COMMAND_OPERATION_ACT})
	require.ErrorContains(t, err, "requires an action")
	_, err = proto.Marshal(result)
	require.NoError(t, err)
}

func TestDesktopBoundSessionUsesTypedAdapterAndStopsOnClose(t *testing.T) {
	adapter := &recordingDesktopAdapter{}
	c := NewClient(config.Config{}, WithDesktopAdapter(adapter), WithLogger(log.Default()))
	binding := &sessionv1.Binding{
		Surface:   &commonv1.SurfaceRef{Target: &commonv1.TargetRef{OwnerScenario: "vrooli-bridge", ResourceId: "node-1", HostNodeId: "node-1"}, OwnerScenario: "device-control", SurfaceId: "desktop"},
		Transport: "desktop", LeaseId: "lease-42", LeaseEpoch: 7, OwnerId: "owner-1", PolicyRevision: "policy-3",
	}
	c.openNodeSession("desktop-session", &sessionv1.Open{Binding: binding, MaxFrameBytes: 1024})
	command := &sessionv1.DesktopCommand{CommandId: "cmd-1", Operation: sessionv1.DesktopCommandOperation_DESKTOP_COMMAND_OPERATION_OBSERVE}
	raw, err := proto.Marshal(command)
	require.NoError(t, err)
	c.writeNodeSession("desktop-session", &sessionv1.Data{CommandId: "cmd-1", Data: raw})
	require.Len(t, adapter.commands, 1)
	require.Equal(t, "cmd-1", adapter.commands[0].GetCommandId())
	c.closeNodeSession("desktop-session", "revoked")
	require.True(t, adapter.stopped)
}

type recordingDeviceMediaAdapter struct {
	mu     sync.Mutex
	opened *bridgemedia.Open
	stream io.ReadCloser
	err    error
}

func (a *recordingDeviceMediaAdapter) Open(_ context.Context, open *bridgemedia.Open) (io.ReadCloser, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	copy := *open
	a.opened = &copy
	if a.err != nil {
		return nil, a.err
	}
	return a.stream, nil
}

type sessionFrameCollector struct {
	presence_v1connect.PresenceServiceClient
	mu     sync.Mutex
	frames []*sessionv1.Frame
	closed chan struct{}
	once   sync.Once
}

func (c *sessionFrameCollector) ReportSessionFrame(_ context.Context, req *connectrpc.Request[presencev1.ReportSessionFrameRequest]) (*connectrpc.Response[presencev1.ReportSessionFrameResponse], error) {
	frame := req.Msg.GetFrame().GetFrame()
	c.mu.Lock()
	c.frames = append(c.frames, frame)
	c.mu.Unlock()
	if frame.GetClose() != nil {
		c.once.Do(func() { close(c.closed) })
	}
	return connectrpc.NewResponse(&presencev1.ReportSessionFrameResponse{Accepted: true}), nil
}

func (c *sessionFrameCollector) snapshot() []*sessionv1.Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*sessionv1.Frame(nil), c.frames...)
}

func TestDeviceMediaBoundSessionStreamsFramedBytesAndEvidence(t *testing.T) {
	payload := []byte("first-chunk-second-chunk")
	adapter := &recordingDeviceMediaAdapter{stream: io.NopCloser(bytes.NewReader(payload))}
	c := NewClient(config.Config{}, WithDeviceMediaAdapter(adapter), WithLogger(log.Default()))
	collector := &sessionFrameCollector{closed: make(chan struct{})}
	c.rpc = collector
	binding := &sessionv1.Binding{
		Surface:   &commonv1.SurfaceRef{Target: &commonv1.TargetRef{OwnerScenario: "vrooli-bridge", ResourceId: "node-1", HostNodeId: "node-1"}, OwnerScenario: "device-control", SurfaceId: "device-1"},
		Transport: "device-media", LeaseId: "lease-42", LeaseEpoch: 7, OwnerId: "owner-1", PolicyRevision: "policy-3",
	}
	c.openNodeSession("media-session", &sessionv1.Open{Binding: binding, MaxFrameBytes: 8})
	raw, err := json.Marshal(bridgemedia.Open{DeviceID: "SERIAL1234", Actor: "viewer@node", LeaseToken: "lease-token", Mode: "frames"})
	require.NoError(t, err)
	c.writeNodeSession("media-session", &sessionv1.Data{CommandId: "cmd-1", Data: raw})
	select {
	case <-collector.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("device media session did not close")
	}
	adapter.mu.Lock()
	opened := adapter.opened
	adapter.mu.Unlock()
	require.NotNil(t, opened)
	require.Equal(t, "SERIAL1234", opened.DeviceID)
	require.Equal(t, "frames", opened.Mode)

	var assembled []byte
	var evidence *sessionv1.Evidence
	var closeFrame *sessionv1.Close
	lastSequence := uint64(0)
	for _, frame := range collector.snapshot() {
		switch p := frame.Payload.(type) {
		case *sessionv1.Frame_Data:
			require.Equal(t, lastSequence, p.Data.GetSequence())
			lastSequence++
			assembled = append(assembled, p.Data.GetData()...)
		case *sessionv1.Frame_Evidence:
			evidence = p.Evidence
		case *sessionv1.Frame_Close:
			closeFrame = p.Close
		}
	}
	require.Equal(t, payload, assembled, "stream bytes must survive chunking unchanged")
	require.NotNil(t, evidence)
	require.Equal(t, "device-media-stream", evidence.GetKind())
	sum := sha256.Sum256(payload)
	require.Equal(t, hex.EncodeToString(sum[:]), evidence.GetDigest())
	require.NotNil(t, closeFrame)
	require.Equal(t, "process_exit", closeFrame.GetCode())
}

func TestDeviceMediaBoundSessionReportsAdapterUnavailable(t *testing.T) {
	adapter := &recordingDeviceMediaAdapter{err: io.ErrUnexpectedEOF}
	c := NewClient(config.Config{}, WithDeviceMediaAdapter(adapter), WithLogger(log.Default()))
	collector := &sessionFrameCollector{closed: make(chan struct{})}
	c.rpc = collector
	binding := &sessionv1.Binding{
		Surface:   &commonv1.SurfaceRef{Target: &commonv1.TargetRef{OwnerScenario: "vrooli-bridge", ResourceId: "node-1", HostNodeId: "node-1"}, OwnerScenario: "device-control", SurfaceId: "device-1"},
		Transport: "device-media", LeaseId: "lease-42", LeaseEpoch: 7, OwnerId: "owner-1", PolicyRevision: "policy-3",
	}
	c.openNodeSession("media-session", &sessionv1.Open{Binding: binding, MaxFrameBytes: 8})
	raw, err := json.Marshal(bridgemedia.Open{DeviceID: "SERIAL1234", Actor: "viewer@node", LeaseToken: "lease-token", Mode: "frames"})
	require.NoError(t, err)
	c.writeNodeSession("media-session", &sessionv1.Data{CommandId: "cmd-1", Data: raw})
	select {
	case <-collector.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("device media failure did not close the session")
	}
	var closeFrame *sessionv1.Close
	for _, frame := range collector.snapshot() {
		if p, ok := frame.Payload.(*sessionv1.Frame_Close); ok {
			closeFrame = p.Close
		}
	}
	require.NotNil(t, closeFrame)
	require.Equal(t, "device_media_unavailable", closeFrame.GetCode())
}

// socketDir returns a short private directory for Unix sockets. A socket
// address is limited to about 104-108 bytes, and t.TempDir() follows GOTMPDIR,
// which lifecycle-managed shells place deep under the runtime home.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "vb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}
