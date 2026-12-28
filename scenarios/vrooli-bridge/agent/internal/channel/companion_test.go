package channel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	desktopconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

type companionRunner struct {
	argv     [][]string
	inactive bool
	stopping int
}

func (r *companionRunner) Run(_ context.Context, argv []string, _ string, _ func(string)) (int, error) {
	r.argv = append(r.argv, append([]string(nil), argv...))
	if argv[1] == "print" && strings.HasSuffix(argv[2], "/"+companionLabel) {
		if r.stopping == 0 {
			return 113, errors.New("service absent")
		}
		r.stopping--
	}
	if r.inactive {
		return 1, errors.New("service absent")
	}
	return 0, nil
}

func TestValidCompanionCommandRejectsUnknownOperations(t *testing.T) {
	base := &companionv1.CompanionCommand{OperationId: "op-1", NodeId: "node-1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT}
	if !validCompanionCommand(base) {
		t.Fatal("expected valid inspect command")
	}
	for _, candidate := range []*companionv1.CompanionCommand{
		{NodeId: "node-1", Kind: base.GetKind()},
		{OperationId: "op-1", Kind: base.GetKind()},
		{OperationId: "op-1", NodeId: "node-1"},
		{OperationId: "op-1", NodeId: "node-1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UNSPECIFIED},
	} {
		if validCompanionCommand(candidate) {
			t.Fatalf("accepted invalid command: %+v", candidate)
		}
	}
}

func TestLocalCompanionAdapterNeverClaimsInstallReadyWithoutArtifact(t *testing.T) {
	response, err := (localCompanionLifecycleAdapter{homeDir: t.TempDir()}).HandleCompanionCommand(context.Background(), &companionv1.CompanionCommand{OperationId: "op-1", NodeId: "node-1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL})
	expectedReason := "artifact_not_installed"
	expectedState := companionv1.CompanionState_COMPANION_STATE_FAILED
	if runtime.GOOS == "linux" {
		expectedState = companionv1.CompanionState_COMPANION_STATE_ABSENT
	} else if runtime.GOOS != "darwin" {
		expectedReason = "unsupported_platform"
	}
	if err != nil || response.GetState() != expectedState || response.GetReasonCode() != expectedReason {
		t.Fatalf("response=%+v err=%v", response, err)
	}
}

func TestLocalCompanionAdapterInstallsAndRemovesUserScopedFiles(t *testing.T) {
	home := t.TempDir()
	paths := newCompanionPaths(home)
	if err := os.MkdirAll(filepath.Dir(paths.artifact), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.artifact, []byte("companion"), 0o750); err != nil {
		t.Fatal(err)
	}
	runner := &companionRunner{stopping: 1}
	adapter := localCompanionLifecycleAdapter{homeDir: home, runner: runner, desktop: fixtureCompanion(t, "display-1", desktopv1.ReadinessState_READINESS_STATE_READY)}
	response := adapter.install(context.Background(), &companionv1.CompanionResponse{}, paths, "display-1")
	if response.GetState() != companionv1.CompanionState_COMPANION_STATE_READY || !response.GetUserLaunchAgent() {
		t.Fatalf("install response=%+v", response)
	}
	if _, err := os.Stat(paths.config); err != nil {
		t.Fatalf("config missing: %v", err)
	}
	if _, err := os.Stat(paths.plist); err != nil {
		t.Fatalf("plist missing: %v", err)
	}
	if len(runner.argv) != 4 || runner.argv[0][1] != "bootout" || runner.argv[1][1] != "print" ||
		runner.argv[2][1] != "print" || runner.argv[3][1] != "bootstrap" {
		t.Fatalf("launchctl calls=%v", runner.argv)
	}
	runner.inactive = true
	if failed := adapter.revoke(t.Context(), &companionv1.CompanionResponse{}, paths, true); failed.GetReasonCode() != "launch_agent_revoke_failed" {
		t.Fatalf("removed installed companion without a revoke: %v", failed)
	}
	runner.inactive = false
	response = adapter.revoke(t.Context(), response, paths, false)
	if _, err := os.Stat(paths.plist); !errors.Is(err, os.ErrNotExist) || response.GetState() != companionv1.CompanionState_COMPANION_STATE_REVOKED {
		t.Fatalf("revoke must prevent startup at subsequent login: stat %v, response %v", err, response)
	}
	runner.inactive = true
	response = adapter.revoke(context.Background(), response, paths, true)
	if response.GetState() != companionv1.CompanionState_COMPANION_STATE_REMOVED {
		t.Fatalf("remove response=%+v", response)
	}
	for _, path := range []string{paths.artifact, paths.config, paths.plist} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists, err=%v", path, err)
		}
	}
}

func TestRenderLaunchAgentEscapesUserPaths(t *testing.T) {
	plist := renderLaunchAgent("/Users/A&B/bin/companion", "/Users/A&B/Library/Application Support/Vrooli/desktop.json")
	for _, forbidden := range []string{"DEVICE_CONTROL_COMPANION_PORT", "UserName", "sudo", "ssh", "Authorization", "private_key", "BRIDGE_CONTROL_PLANE_URL"} {
		if strings.Contains(plist, forbidden) {
			t.Fatalf("user LaunchAgent includes %q", forbidden)
		}
	}
	for _, required := range []string{companionLabel, "--config", "RunAtLoad", "KeepAlive", "/opt/homebrew/bin", "/usr/local/bin"} {
		if !strings.Contains(plist, required) {
			t.Fatalf("user LaunchAgent missing %q", required)
		}
	}
	paths := newCompanionPaths("/Users/alice")
	if paths.plist != "/Users/alice/Library/LaunchAgents/com.vrooli.device-control.desktop.plist" {
		t.Fatalf("unexpected path %q", paths.plist)
	}
	if !strings.Contains(plist, "A&amp;B") || strings.Contains(plist, "<string>/Users/A&B/") {
		t.Fatalf("plist paths were not XML escaped: %s", plist)
	}
}

func fixtureCompanion(t *testing.T, display string, state desktopv1.ReadinessState) localDeviceControlInteractiveAdapter {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("requires native owner HTTP sockets")
	}
	ns := fmt.Sprintf("companion-qualification-%d-%s", os.Getpid(), t.Name())
	listener, err := localhttp.Listen(ns)
	if err != nil {
		t.Fatal(err)
	}
	rpc := connect.NewUnaryHandler(desktopconnect.DesktopSessionServiceGetReadinessProcedure,
		func(ctx context.Context, req *connect.Request[desktopv1.GetReadinessRequest]) (*connect.Response[desktopv1.DesktopReadiness], error) {
			if !localhttp.IsOwner(ctx) || req.Msg.GetDisplayId() != display {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("wrong peer or display"))
			}
			return connect.NewResponse(&desktopv1.DesktopReadiness{State: state, ReasonCode: "fixture", Recovery: "owner_action", CompanionVersion: "test-version"}), nil
		})
	server := &http.Server{Handler: rpc}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	client := &http.Client{Transport: localhttp.NewTransport(ns, false)}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		server.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("companion shutdown: %v", err)
		}
	})
	return localDeviceControlInteractiveAdapter{base: localhttp.BaseURL, httpClient: client}
}

func TestCompanionReportsLiveReadinessOnlyOverOwnerIPC(t *testing.T) {
	a := localCompanionLifecycleAdapter{desktop: fixtureCompanion(t, "display-1", desktopv1.ReadinessState_READINESS_STATE_UNSPECIFIED)}
	r := a.probe(t.Context(), &companionv1.CompanionResponse{}, "display-1", "inspect_user_launch_agent", false)
	if r.GetState() != companionv1.CompanionState_COMPANION_STATE_DEGRADED || r.GetVersion() != "test-version" || r.GetReasonCode() != "fixture" || r.GetRecovery() != "owner_action" {
		t.Fatalf("false ready: %v", r)
	}
	r = a.probe(t.Context(), &companionv1.CompanionResponse{}, "wrong", "inspect_user_launch_agent", false)
	if r.GetState() != companionv1.CompanionState_COMPANION_STATE_DEGRADED || r.GetReasonCode() != "companion_probe_failed" {
		t.Fatalf("wrong display: %v", r)
	}
	for _, home := range []string{"/", "/Users/..", "relative"} {
		if _, err := companionHome(home); err == nil {
			t.Fatalf("accepted home %q", home)
		}
	}
}

func TestCompanionArtifactIsBoundToCurrentAccount(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a native companion platform")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if !isApprovedCompanionArtifactPath(newCompanionPaths(home).artifact) {
		t.Fatal("rejected the user's fixed destination")
	}
	for _, path := range []string{newCompanionPaths(t.TempDir()).artifact, companionArtifactRel, home + "/../" + filepath.Base(home) + "/" + companionArtifactRel, home + "/.vrooli/other/device-control-companion"} {
		if isApprovedCompanionArtifactPath(path) {
			t.Errorf("accepted other destination %q", path)
		}
	}
}

func TestCompanionSignedBridgeRequestRequiresOptInAndLiveOwner(t *testing.T) {
	adapter := fixtureCompanion(t, "display-1", desktopv1.ReadinessState_READINESS_STATE_READY)
	client, key := signedClient(t)
	client.cfg.NodeID = "test-peer"
	client.limit.StateDir = t.TempDir()
	if err := nodestate.LimitAccess(client.limit.StateDir, nodestate.LevelLook, "me", time.Now()); err != nil {
		t.Fatal(err)
	}
	client.baseCtx = t.Context()
	client.desktopEndpoint = adapter.endpoint
	replies := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 3)}
	client.scenarioRPC = replies
	frame := func(id string) *channelv1.ServerFrame {
		req := &channelv1.ScenarioRequest{CorrelationId: id, Scenario: desktopowner.Scenario, Service: desktopowner.Service, Method: "GetReadiness", HttpMethod: "POST", HttpPath: desktopowner.Service + "/GetReadiness", Request: []byte(`{"surface":{},"displayId":"display-1"}`), MaxResponseBytes: 4096}
		return &channelv1.ServerFrame{Payload: &channelv1.ServerFrame_ScenarioRequest{ScenarioRequest: req}}
	}
	other, _ := testCPKeys(t)
	t.Setenv(desktopowner.OptInEnvironment, "1")
	client.handleServerFrame(signFrame(t, other, frame("wrong-signer")))
	if client.rejectedFrames.Load() != 1 {
		t.Fatal("wrong signing authority accepted")
	}
	t.Setenv(desktopowner.OptInEnvironment, "")
	client.handleServerFrame(signFrame(t, key, frame("unapproved")))
	if reply := <-replies.response; reply.GetCorrelationId() != "unapproved" || !strings.HasPrefix(reply.GetError(), nodestate.LimitedHere) {
		t.Fatalf("a limited computer shows its screen: %v", reply)
	}
	t.Setenv(desktopowner.OptInEnvironment, "1")
	client.handleServerFrame(signFrame(t, key, frame("approved")))
	select {
	case reply := <-replies.response:
		var ready desktopv1.DesktopReadiness
		if reply.GetCorrelationId() != "approved" || reply.GetError() != "" || protojson.Unmarshal(reply.GetResponse(), &ready) != nil || ready.GetState() != desktopv1.ReadinessState_READINESS_STATE_READY || ready.GetCompanionVersion() != "test-version" {
			t.Fatalf("wrong reply %v", reply)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("signed request did not reach owner")
	}
}

type companionPlacementCollector struct {
	fakeControlPlane
	rejected chan *sharedv1.ArtifactReceipt
}

func (c *companionPlacementCollector) ReportArtifactReceipt(_ context.Context, req *connect.Request[presencev1.ReportArtifactReceiptRequest]) (*connect.Response[presencev1.ReportArtifactReceiptResponse], error) {
	c.rejected <- req.Msg.GetReceipt()
	return connect.NewResponse(&presencev1.ReportArtifactReceiptResponse{Accepted: true}), nil
}

func TestCompanionWrongAccountPlacementReturnsNegativeReceipt(t *testing.T) {
	c, key := signedClient(t)
	c.cfg.NodeID = "approved-node"
	c.now = time.Now
	c.limit.StateDir = t.TempDir()
	if err := nodestate.LimitAccess(c.limit.StateDir, nodestate.LevelLook, "me", time.Now()); err != nil {
		t.Fatal(err)
	}
	collector := &companionPlacementCollector{rejected: make(chan *sharedv1.ArtifactReceipt, 1)}
	c.rpc = collector
	d := &channelv1.ArtifactDelivery{DistributionId: "dist", ItemId: "fixture", DestinationPath: newCompanionPaths(t.TempDir()).artifact, CompanionArtifact: true, Executable: true}
	c.handleServerFrame(signFrame(t, key, &channelv1.ServerFrame{FrameId: "test-frame", Payload: &channelv1.ServerFrame_ArtifactDelivery{ArtifactDelivery: d}}))
	select {
	case r := <-collector.rejected:
		if r.GetAccepted() || r.GetDistributionId() != "dist" || r.GetReason() != "companion_destination_not_approved" || r.GetNodeId() != c.cfg.NodeID {
			t.Fatalf("wrong receipt: %v", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("rejected destination left companion install pending")
	}
}
