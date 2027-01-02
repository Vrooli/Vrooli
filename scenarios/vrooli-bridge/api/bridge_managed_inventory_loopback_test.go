package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/scopecatalog"
	nodestate "github.com/vrooli/platform-go/nodestate"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	presenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	_ "modernc.org/sqlite"

	accessH "vrooli-bridge/handlers/access"
	channelH "vrooli-bridge/handlers/channel"
	dispatchH "vrooli-bridge/handlers/dispatch"
	pairingH "vrooli-bridge/handlers/pairing"
	queueH "vrooli-bridge/handlers/queue"
	registryH "vrooli-bridge/handlers/registry"
	"vrooli-bridge/handlers/runaccess"
	runsH "vrooli-bridge/handlers/runs"
	internalaccess "vrooli-bridge/internal/access"
	internalaudit "vrooli-bridge/internal/audit"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/channelsign"
	"vrooli-bridge/internal/cpkeys"
	"vrooli-bridge/internal/modules"
	"vrooli-bridge/internal/nodeauth"
	internalpairing "vrooli-bridge/internal/pairing"
	"vrooli-bridge/internal/presence"
	internalqueue "vrooli-bridge/internal/queue"
	internalregistry "vrooli-bridge/internal/registry"
	internalruns "vrooli-bridge/internal/runs"
	"vrooli-bridge/internal/server"
)

// managedLoopbackProcess is the compiled agent test binary running the real
// managed inventory channel client against the loopback controller.
type managedLoopbackProcess struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	log   *syncBuffer
	done  chan struct{}
}

func startManagedLoopbackProcess(t *testing.T, binary, controlURL, stateDir, nodeID, workDir, vrooliBin string) *managedLoopbackProcess {
	t.Helper()
	home := t.TempDir()
	logs := &syncBuffer{}
	cmd := exec.Command(binary, "-test.run=^TestManagedInventoryLoopbackAgent$", "-test.v")
	cmd.Dir = home
	cmd.Env = []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"TMPDIR=" + home,
		"TEMP=" + home,
		"TMP=" + home,
		"BRIDGE_LOOPBACK_CONTROL_URL=" + controlURL,
		"BRIDGE_LOOPBACK_STATE_DIR=" + stateDir,
		"BRIDGE_LOOPBACK_NODE_ID=" + nodeID,
		"BRIDGE_LOOPBACK_WORK_DIR=" + workDir,
		"BRIDGE_LOOPBACK_VROOLI_BIN=" + vrooliBin,
	}
	cmd.Stdout, cmd.Stderr = logs, logs
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	p := &managedLoopbackProcess{cmd: cmd, stdin: stdin, log: logs, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(p.stop)
	return p
}

func (p *managedLoopbackProcess) stop() {
	_ = p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

func managedOwnerOptions() []connect.ClientOption {
	return []connect.ClientOption{connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+ownerToken)
			return next(ctx, req)
		}
	}))}
}

const managedInventoryFixtureProgram = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
)

func main() {
	if len(os.Args) != 4 || os.Args[1] != "host" || os.Args[2] != "inventory" || os.Args[3] != "--json" {
		fmt.Fprintln(os.Stderr, "unexpected inventory fixture argv")
		os.Exit(2)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"schema":           "vrooli-host-inventory/v1",
		"os":               runtime.GOOS,
		"arch":             runtime.GOARCH,
		"hostname":         "loopback-inventory-fixture",
		"loopback_fixture": true,
	})
}
`

// prepareManagedInventoryFixture builds a temporary, isolated fixture tree:
// a minimal governed catalog admitting only `host inventory` as a read, and a
// small executable that answers exactly `host inventory --json`. Nothing reads
// the real host or the repository's live CLI.
func prepareManagedInventoryFixture(t *testing.T, repoRoot string) (workDir, binary string) {
	t.Helper()
	workDir = t.TempDir()
	schemas := filepath.Join(workDir, ".vrooli", "schemas")
	require.NoError(t, os.MkdirAll(schemas, 0o755))
	schema, err := os.ReadFile(filepath.Join(repoRoot, ".vrooli", "schemas", "cli-manifest.schema.json"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(schemas, "cli-manifest.schema.json"), schema, 0o644))
	manifest, err := json.Marshal(map[string]any{
		"name": "vrooli", "description": "loopback inventory fixture",
		"groups": []any{map[string]any{
			"name": "host", "description": "host",
			"commands": []any{map[string]any{
				"name": "inventory", "description": "Read-only host inventory",
				"binding":    map[string]any{"kind": "connect-rpc", "service": "FixtureService", "method": "Inventory"},
				"governance": map[string]any{"effect": "read", "run_eligible": true, "permissions": []string{}},
			}},
		}},
	})
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, "cli"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, "scenarios"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "cli", "manifest.json"), manifest, 0o644))

	source := filepath.Join(t.TempDir(), "main.go")
	require.NoError(t, os.WriteFile(source, []byte(managedInventoryFixtureProgram), 0o600))
	binary = filepath.Join(t.TempDir(), "vrooli-fixture")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, source)
	build.Dir = filepath.Dir(source)
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	return workDir, binary
}

func signedNodeHeartbeatRequest(nodeID string, priv ed25519.PrivateKey) *connect.Request[presencev1.ReportHeartbeatRequest] {
	req := connect.NewRequest(&presencev1.ReportHeartbeatRequest{Heartbeat: &sharedv1.Heartbeat{
		NodeId: nodeID, Sequence: 1, SentAt: timestamppb.Now(),
		Health: &sharedv1.HealthSnapshot{ToolchainPresent: true, ReportedAt: timestamppb.Now()},
	}})
	now := time.Now().UTC()
	req.Header().Set(nodeauth.HeaderNode, nodeID)
	req.Header().Set(nodeauth.HeaderTS, strconv.FormatInt(now.Unix(), 10))
	req.Header().Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, nodeauth.SigningPayload(nodeID, now))))
	return req
}

// TestManagedInventoryAuthenticatedLoopbackLifecycle joins the real managed
// inventory agent process to the real controller modules over loopback. It
// proves an authentic signed connection, observed presence, heartbeat updates,
// refusal of desktop authorization and control, disconnect, and atomic revoke.
func TestManagedInventoryAuthenticatedLoopbackLifecycle(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "bridge.db")+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, apidb.EnsureSchemas(ctx, db, modules.AllSchemas()...))

	clock := schedule.System()
	logger := log.New(io.Discard, "", 0)
	hub := presence.NewHub(clock)
	keypair, err := cpkeys.LoadOrCreate(filepath.Join(t.TempDir(), "keys"))
	require.NoError(t, err)
	nodes := internalregistry.NewSQLiteRepository(db, clock)
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	catalog, err := scopecatalog.BuildResilient(repoRoot)
	require.NoError(t, err)
	grants := internalregistry.NewCatalogGrantValidator(catalog)
	pairingRepo := internalpairing.NewSQLiteRepository(db, clock)
	registrySvc := internalregistry.NewService(nodes,
		internalregistry.WithEnrollmentKeys(pairingRepo), internalregistry.WithGrantValidator(grants))
	pairingSvc := internalpairing.NewService(pairingRepo, registrarAdapter{svc: registrySvc}, clock, internalpairing.WithGrantValidator(grants))
	verifier := nodeauth.NewVerifier(pairingRepo)
	accessSvc := internalaccess.NewService(internalaccess.Config{
		Store: internalaccess.NewStore(db), Nodes: registrySvc, Send: accessH.NewSender(hub, keypair),
		Logger: logger, Now: clock.Now, Health: hub.Health,
	})
	accessCtx, stopAccess := context.WithCancel(context.Background())
	t.Cleanup(stopAccess)
	go accessSvc.Run(accessCtx)

	auditStore := internalaudit.NewSQLiteStore(db, clock)
	var scheduler *internalqueue.Scheduler
	runsSvc := internalruns.NewService(internalruns.NewSQLiteRepository(db, clock), clock,
		internalruns.WithCanceller(queueH.NewChannelCanceller(hub, keypair)),
		internalruns.WithTerminalHook(func(ctx context.Context, run internalruns.Run) {
			if scheduler != nil {
				scheduler.Complete(ctx, run.NodeID, run.ID)
			}
		}))
	queuePusher := queueH.NewChannelPusher(hub, keypair, dispatchH.NodeReader(registrySvc))
	scheduler, err = internalqueue.NewSchedulerWithStore(queuePusher, queueH.NewAborter(runsSvc), clock, 0, queueH.NewDurableStore(runsSvc))
	require.NoError(t, err)
	hub.SetWorkReadyHook(func(nodeID string) { scheduler.Promote(context.Background(), nodeID) })
	access := &runaccess.Access{Runs: runsSvc, Nodes: dispatchH.NodeReader(registrySvc), Audit: auditStore}
	dispatchSvc := dispatchH.NewService(registrySvc, runsSvc, auditStore, hub, scheduler)

	srv := server.New(server.Deps{Clock: clock, Logger: logger},
		pairingH.Module(pairingSvc, keypair, "", nil, verifier, logger),
		channelH.Module(hub, nodes, verifier, logger, channelH.WithDeliveryAckRecorder(runsSvc)),
		registryH.Module(registrySvc, hub, pairingSvc, hub, presence.DefaultHeartbeatStaleAfter, logger),
		accessH.Module(accessH.Deps{Service: accessSvc, Proofs: verifier, StateDir: t.TempDir(), ThisComputer: "controller", Logger: logger, Now: clock.Now}),
		dispatchH.Module(dispatchSvc, logger),
		runsH.Module(runsSvc, verifier, logger, access),
	)
	controller := httptest.NewServer(auth.Middleware(onlyOwner{}, logger)(srv.Handler()))
	t.Cleanup(controller.Close)

	pairingClient := pairingconnect.NewPairingServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)
	registryClient := registryconnect.NewNodeRegistryServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)
	accessClient := accessconnect.NewAccessServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)
	presenceClient := presenceconnect.NewPresenceServiceClient(controller.Client(), controller.URL)
	dispatchClient := dispatchconnect.NewDispatchServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)
	runsClient := runsconnect.NewRunsServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)

	stateDir := filepath.Join(t.TempDir(), "agent-state")
	require.NoError(t, os.MkdirAll(stateDir, 0o700))
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	credentialPath := nodestate.CredentialPath(stateDir)
	require.NoError(t, os.MkdirAll(filepath.Dir(credentialPath), 0o700))
	require.NoError(t, os.WriteFile(credentialPath, priv.Seed(), 0o600))

	issued, err := pairingClient.IssuePairingCode(ctx, connect.NewRequest(&pairingv1.IssuePairingCodeRequest{
		Name: "inventory-loopback", Scopes: []string{"vrooli:read", "vrooli-bridge:read"},
	}))
	require.NoError(t, err)
	redeemed, err := pairingClient.RedeemPairingCode(ctx, connect.NewRequest(&pairingv1.RedeemPairingCodeRequest{
		Code: issued.Msg.GetCode(), NodePublicKey: base64.StdEncoding.EncodeToString(pub), Os: runtime.GOOS, Arch: runtime.GOARCH,
	}))
	require.NoError(t, err)
	nodeID := redeemed.Msg.GetNodeId()
	require.NotEmpty(t, nodeID)
	require.NoError(t, os.WriteFile(nodestate.NodeIDPath(stateDir), []byte(nodeID), 0o600))
	require.NoError(t, os.WriteFile(nodestate.ControlPlaneKeyPath(stateDir), []byte(redeemed.Msg.GetControlPlanePublicKey()), 0o600))

	agentDir, err := filepath.Abs(filepath.Join("..", "agent"))
	require.NoError(t, err)
	agentBinary := filepath.Join(t.TempDir(), "agent-channel.test")
	if runtime.GOOS == "windows" {
		agentBinary += ".exe"
	}
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", agentBinary, "./internal/channel")
	build.Dir = agentDir
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))

	workDir, fixtureBin := prepareManagedInventoryFixture(t, repoRoot)
	readNode := func() (*registryv1.Node, error) {
		reply, err := registryClient.GetNode(ctx, connect.NewRequest(&registryv1.GetNodeRequest{Id: nodeID}))
		if err != nil {
			return nil, err
		}
		return reply.Msg.GetNode(), nil
	}
	agent := startManagedLoopbackProcess(t, agentBinary, controller.URL, stateDir, nodeID, workDir, fixtureBin)

	// Authentic signed connection and observed presence.
	require.Eventually(t, func() bool {
		node, err := readNode()
		return err == nil && node.GetOnline() && node.GetDispatchable() && node.GetHeartbeatFresh() &&
			node.GetChannelHeld() && node.GetOwnLimit() == nodestate.LevelLook
	}, 20*time.Second, 50*time.Millisecond, "signed managed inventory agent never became present")
	health, ok := hub.Health(nodeID)
	require.True(t, ok)
	require.Equal(t, jobcase.InventoryProfile, health.Details[jobcase.ManagedProfile])
	require.Equal(t, nodestate.LevelLook, health.OwnLimit)
	require.True(t, health.ReadingsOnly)
	node, err := readNode()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"vrooli:read", "vrooli-bridge:read"}, node.GetScopes())

	// A local attempt to raise the limit does not change the managed ceiling;
	// the next heartbeat keeps reporting look-only inventory.
	first, err := readNode()
	require.NoError(t, err)
	require.NotNil(t, first.GetLastSeenAt())
	firstSeen := first.GetLastSeenAt().AsTime()
	require.NoError(t, nodestate.LimitAccess(stateDir, nodestate.LevelOperate, "loopback test", time.Now()))
	require.Eventually(t, func() bool {
		node, err := readNode()
		return err == nil && node.GetLastSeenAt() != nil && node.GetLastSeenAt().AsTime().After(firstSeen) &&
			node.GetOwnLimit() == nodestate.LevelLook && node.GetOnline()
	}, 10*time.Second, 50*time.Millisecond, "managed inventory heartbeat did not preserve look-only")

	// The documented managed profile admits exactly one read-only inventory
	// command. Dispatch it through the production owner path and observe the
	// real agent execute the isolated fixture and report its JSON.
	before, err := runsClient.ListRuns(ctx, connect.NewRequest(&runsv1.ListRunsRequest{NodeId: nodeID}))
	require.NoError(t, err)
	require.Empty(t, before.Msg.GetRuns())
	dispatched, err := dispatchClient.DispatchJob(ctx, connect.NewRequest(&dispatchv1.DispatchJobRequest{
		NodeId: nodeID, Scenario: "vrooli", Verb: "host inventory", Args: []string{"--json"},
		TimeoutSeconds: 30, RequestId: "loopback-inventory-1",
	}))
	require.NoError(t, err)
	inventoryRunID := dispatched.Msg.GetRunId()
	require.NotEmpty(t, inventoryRunID)

	var observedInventory struct {
		Schema  string `json:"schema"`
		OS      string `json:"os"`
		Arch    string `json:"arch"`
		Host    string `json:"hostname"`
		Fixture bool   `json:"loopback_fixture"`
	}
	require.Eventually(t, func() bool {
		reply, err := runsClient.GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: inventoryRunID}))
		if err != nil || reply.Msg.GetRun().GetStatus() != runsv1.RunStatus_RUN_STATUS_PASSED {
			return false
		}
		var logs strings.Builder
		exitZero := false
		for _, event := range reply.Msg.GetEvents() {
			if event.GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_LOG {
				logs.WriteString(event.GetLogChunk())
			}
			if event.GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT && event.GetExitCode() == 0 {
				exitZero = true
			}
		}
		if !exitZero || strings.TrimSpace(logs.String()) == "" {
			return false
		}
		return json.Unmarshal([]byte(strings.TrimSpace(logs.String())), &observedInventory) == nil
	}, 20*time.Second, 100*time.Millisecond, "managed inventory run did not complete with fixture inventory")
	completed, err := runsClient.GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: inventoryRunID}))
	require.NoError(t, err)
	run := completed.Msg.GetRun()
	require.Equal(t, nodeID, run.GetNodeId())
	require.Equal(t, "vrooli", run.GetScenario())
	require.Equal(t, "host inventory", run.GetVerb())
	require.Equal(t, []string{"--json"}, run.GetArgs())
	require.Equal(t, runsv1.RunStatus_RUN_STATUS_PASSED, run.GetStatus())
	require.Equal(t, int32(0), run.GetExitCode())
	require.NotNil(t, run.GetFinishedAt())
	require.Empty(t, run.GetArtifactRefs())
	require.Equal(t, "vrooli-host-inventory/v1", observedInventory.Schema)
	require.Equal(t, runtime.GOOS, observedInventory.OS)
	require.Equal(t, runtime.GOARCH, observedInventory.Arch)
	require.Equal(t, "loopback-inventory-fixture", observedInventory.Host)
	require.True(t, observedInventory.Fixture)

	// The same production dispatcher refuses broader read work for the managed
	// profile without creating a run.
	_, err = dispatchClient.DispatchJob(ctx, connect.NewRequest(&dispatchv1.DispatchJobRequest{
		NodeId: nodeID, Scenario: "vrooli", Verb: "scenario status",
		TimeoutSeconds: 30, RequestId: "loopback-broader-refused",
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "managed inventory dispatcher admitted broader work")
	require.ErrorContains(t, err, "managed inventory connection requires")
	afterRefusal, err := runsClient.ListRuns(ctx, connect.NewRequest(&runsv1.ListRunsRequest{NodeId: nodeID}))
	require.NoError(t, err)
	require.Len(t, afterRefusal.Msg.GetRuns(), 1)
	require.Equal(t, inventoryRunID, afterRefusal.Msg.GetRuns()[0].GetId())

	// A real AccessAsk for desktop/full control is signed and pushed by the
	// controller, then refused by the inventory-only agent without being kept.
	asked, err := accessClient.AskForMore(ctx, connect.NewRequest(&accessv1.AskForMoreRequest{
		NodeId: nodeID, Level: nodestate.LevelFull, Reason: "desktop control", AskedBy: "loopback test",
	}))
	require.NoError(t, err)
	askID := asked.Msg.GetAsk().GetId()
	require.NotEmpty(t, askID)
	require.Eventually(t, func() bool {
		return strings.Contains(agent.log.String(), "managed inventory connection declined") &&
			strings.Contains(agent.log.String(), "ServerFrame_AccessAsk")
	}, 10*time.Second, 50*time.Millisecond, "inventory agent did not refuse access ask")
	asks, err := nodestate.AccessAsks(stateDir)
	require.NoError(t, err)
	require.Empty(t, asks, "inventory-only agent kept an authorization question")
	stillWaiting, err := accessClient.GetAsk(ctx, connect.NewRequest(&accessv1.GetAskRequest{Id: askID}))
	require.NoError(t, err)
	require.Equal(t, accessv1.AskState_ASK_STATE_WAITING, stillWaiting.Msg.GetAsk().GetState())

	// Signed desktop interactive control is also refused before any handler.
	interactive := &channelv1.ServerFrame{FrameId: "desktop-refused", Payload: &channelv1.ServerFrame_InteractiveSignal{
		InteractiveSignal: &channelv1.InteractiveSignal{ChannelId: "desktop-1", NodeId: nodeID},
	}}
	payload, err := channelsign.Marshal(keypair, interactive)
	require.NoError(t, err)
	require.Greater(t, hub.PushFrame(nodeID, interactive.GetFrameId(), payload), 0)
	require.Eventually(t, func() bool {
		return strings.Contains(agent.log.String(), "ServerFrame_InteractiveSignal")
	}, 10*time.Second, 50*time.Millisecond, "inventory agent did not refuse desktop control")

	// Disconnect is observed through the controller's presence overlay.
	agent.stop()
	require.Eventually(t, func() bool {
		node, err := readNode()
		return err == nil && !node.GetOnline() && !node.GetChannelHeld() && !node.GetDispatchable() &&
			node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_OFFLINE
	}, 10*time.Second, 50*time.Millisecond, "disconnect not observed")
	require.False(t, hub.IsOnline(nodeID))

	// The same authenticated identity reconnects, then the owner revokes it.
	agent = startManagedLoopbackProcess(t, agentBinary, controller.URL, stateDir, nodeID, workDir, fixtureBin)
	require.Eventually(t, func() bool {
		node, err := readNode()
		return err == nil && node.GetOnline() && node.GetDispatchable()
	}, 20*time.Second, 50*time.Millisecond, "agent did not reconnect before revoke")

	revoked, err := registryClient.RevokeNode(ctx, connect.NewRequest(&registryv1.RevokeNodeRequest{Id: nodeID}))
	require.NoError(t, err)
	require.Equal(t, registryv1.NodeStatus_NODE_STATUS_REVOKED, revoked.Msg.GetNode().GetStatus())
	require.NotNil(t, revoked.Msg.GetNode().GetRevokedAt())
	require.Eventually(t, func() bool {
		node, err := readNode()
		return err == nil && node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_REVOKED &&
			!node.GetOnline() && !node.GetChannelHeld()
	}, 10*time.Second, 50*time.Millisecond, "revoke not reflected")
	require.Eventually(t, func() bool {
		return strings.Contains(agent.log.String(), "status 401")
	}, 10*time.Second, 50*time.Millisecond, "revoked agent was not rejected on reconnect")

	// The production dispatcher refuses to queue new work for the revoked node.
	_, err = dispatchClient.DispatchJob(ctx, connect.NewRequest(&dispatchv1.DispatchJobRequest{
		NodeId: nodeID, Scenario: "vrooli", Verb: "host inventory", Args: []string{"--json"},
		TimeoutSeconds: 30, RequestId: "loopback-after-revoke",
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "revoked node was still dispatchable")

	_, err = presenceClient.ReportHeartbeat(ctx, signedNodeHeartbeatRequest(nodeID, priv))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "revoked credential was still accepted")
	require.False(t, hub.IsOnline(nodeID))
}
