package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/scopecatalog"
	nodestate "github.com/vrooli/platform-go/nodestate"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	_ "modernc.org/sqlite"

	pairingH "vrooli-bridge/handlers/pairing"
	registryH "vrooli-bridge/handlers/registry"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/cpkeys"
	"vrooli-bridge/internal/modules"
	"vrooli-bridge/internal/nodeauth"
	internalpairing "vrooli-bridge/internal/pairing"
	"vrooli-bridge/internal/presence"
	internalregistry "vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/server"
)

type invitationAgentEvent struct {
	Event                 string   `json:"event"`
	Code                  string   `json:"code"`
	RequestID             string   `json:"request_id"`
	KeyFingerprint        string   `json:"key_fingerprint"`
	ConfirmationWords     []string `json:"confirmation_words"`
	ExpiresAt             string   `json:"expires_at"`
	ControlPlanePublicKey string   `json:"control_plane_public_key"`
	NodeID                string   `json:"node_id"`
}

type invitationAgentProcess struct {
	first    chan invitationAgentEvent
	done     chan struct{}
	final    invitationAgentEvent
	waitErr  error
	complete bool
}

func startInvitationAgentProcess(t *testing.T, binary, controllerURL, expectedControllerKey, stateDir, nodeName string) *invitationAgentProcess {
	t.Helper()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	cmd := exec.CommandContext(ctx, binary,
		"--control-plane-url", controllerURL,
		"--state-dir", stateDir,
		"--node-name", nodeName,
		"--node-endpoint", "127.0.0.1",
		"--pair-request",
		"--pair-request-events",
		"--expected-controller-key", expectedControllerKey,
	)
	cmd.Dir = home
	cmd.Env = []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"TMPDIR=" + home,
		"TEMP=" + home,
		"TMP=" + home,
	}
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	p := &invitationAgentProcess{first: make(chan invitationAgentEvent, 1), done: make(chan struct{})}
	// The public protocol emits two JSON lines. Reject malformed output, extra
	// records and a missing terminal event. Never log raw agent output.
	go func() {
		defer close(p.done)
		lines := bufio.NewScanner(stdout)
		var first invitationAgentEvent
		if lines.Scan() && json.Unmarshal(lines.Bytes(), &first) == nil {
			p.first <- first
			p.complete = lines.Scan() && json.Unmarshal(lines.Bytes(), &p.final) == nil && !lines.Scan() && lines.Err() == nil
		}
		if !p.complete {
			cancel()
		}
		p.waitErr = cmd.Wait()
	}()
	t.Cleanup(func() { cancel(); <-p.done })
	return p
}

func (p *invitationAgentProcess) request(t *testing.T) invitationAgentEvent {
	t.Helper()
	select {
	case event := <-p.first:
		require.Equal(t, "requested", event.Event)
		return event
	case <-p.done:
		t.Fatal("agent exited without a pending request")
	case <-time.After(10 * time.Second):
		t.Fatal("agent did not submit a pairing request")
	}
	return invitationAgentEvent{}
}

func (p *invitationAgentProcess) assertPending(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
		t.Fatal("agent exited without an owner decision")
	default:
	}
}

func (p *invitationAgentProcess) finish(t *testing.T, approved bool) invitationAgentEvent {
	t.Helper()
	select {
	case <-p.done:
		require.True(t, p.complete, "expected a request and one terminal event")
		if approved {
			require.NoError(t, p.waitErr)
			require.Equal(t, "approved", p.final.Event)
		} else {
			require.IsType(t, (*exec.ExitError)(nil), p.waitErr)
			require.Equal(t, "failed", p.final.Event)
			require.Equal(t, "rejected", p.final.Code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("agent did not exit after the owner decision")
	}
	return p.final
}

// buildInvitationAgent compiles the real sibling agent module. No test-only
// build tag or switch is involved; the test exercises the production main.
func buildInvitationAgent(t *testing.T, agentDir string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	binary := filepath.Join(t.TempDir(), "vrooli-bridge-agent")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	build.Dir = agentDir
	build.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	out, err := build.CombinedOutput()
	require.NoError(t, err, "build agent binary: %s", strings.TrimSpace(string(out)))
	return binary
}

func invitationRowCount(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRowContext(ctx, query, args...).Scan(&count))
	return count
}

func invitationRequestState(t *testing.T, ctx context.Context, db *sql.DB, requestID string) (status, nodeID string) {
	t.Helper()
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT status, node_id FROM pairing_requests WHERE id = ?`, requestID).Scan(&status, &nodeID))
	return status, nodeID
}

// TestInvitationAgentLoopbackInventoryApprovalAndRefusal runs the real agent's
// no-code invitation path (--pair-request --pair-request-events
// --expected-controller-key) against the real controller modules over
// loopback and SQLite. It proves the controller key, request id, key
// fingerprint, deadline, and three confirmation words match on both sides;
// that a pending request enrolls nothing until owner approval; that the owner
// can approve inventory-only access through the authenticated owner endpoint
// with durable state; and that explicit refusal leaves no enrollment.
func TestInvitationAgentLoopbackInventoryApprovalAndRefusal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	t.Cleanup(cancel)

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "bridge.db")+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, apidb.EnsureSchemas(ctx, db, modules.AllSchemas()...))

	clock := schedule.System()
	logger := log.New(io.Discard, "", 0)
	hub := presence.NewHub(clock)
	keypair, err := cpkeys.LoadOrCreate(filepath.Join(t.TempDir(), "keys"))
	require.NoError(t, err)
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	catalog, err := scopecatalog.BuildResilient(repoRoot)
	require.NoError(t, err)
	grants := internalregistry.NewCatalogGrantValidator(catalog)
	pairingRepo := internalpairing.NewSQLiteRepository(db, clock)
	nodes := internalregistry.NewSQLiteRepository(db, clock)
	registrySvc := internalregistry.NewService(nodes,
		internalregistry.WithEnrollmentKeys(pairingRepo),
		internalregistry.WithGrantValidator(grants),
	)
	pairingSvc := internalpairing.NewService(pairingRepo, registrarAdapter{svc: registrySvc}, clock,
		internalpairing.WithGrantValidator(grants),
		internalpairing.WithConfirmationKey(keypair.PublicKeyBase64()),
		internalpairing.WithConnected(hub.IsOnline),
	)
	verifier := nodeauth.NewVerifier(pairingRepo)
	srv := server.New(server.Deps{Clock: clock, Logger: logger},
		pairingH.Module(pairingSvc, keypair, "", internalpairing.PermissionPresets(), verifier, logger),
		registryH.Module(registrySvc, hub, pairingSvc, hub, presence.DefaultHeartbeatStaleAfter, logger),
	)

	polls := make(chan struct{}, 2)
	protected := auth.Middleware(onlyOwner{}, logger)(srv.Handler())
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == pairingconnect.PairingServiceGetPairingRequestProcedure {
			select {
			case polls <- struct{}{}:
			default:
			}
		}
		protected.ServeHTTP(w, r)
	}))
	t.Cleanup(controller.Close)

	pairingClient := pairingconnect.NewPairingServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)
	openPairingClient := pairingconnect.NewPairingServiceClient(controller.Client(), controller.URL)
	registryClient := registryconnect.NewNodeRegistryServiceClient(controller.Client(), controller.URL, managedOwnerOptions()...)

	agentDir, err := filepath.Abs(filepath.Join("..", "agent"))
	require.NoError(t, err)
	agentBinary := buildInvitationAgent(t, agentDir)
	expectedControllerKey := keypair.PublicKeyBase64()
	inventoryScopes := nodejoin.InventoryScopes()
	require.ElementsMatch(t, []string{"vrooli:read", "vrooli-bridge:read"}, inventoryScopes)

	// First agent: stay pending, then receive inventory-only owner approval.
	stateDir := filepath.Join(t.TempDir(), "agent-state")
	const nodeName = "invitation-loopback-inventory"
	agent := startInvitationAgentProcess(t, agentBinary, controller.URL, expectedControllerKey, stateDir, nodeName)
	requested := agent.request(t)
	require.NotEmpty(t, requested.RequestID)
	require.Len(t, requested.ConfirmationWords, 3)
	require.Equal(t, expectedControllerKey, requested.ControlPlanePublicKey)
	require.NotEmpty(t, requested.KeyFingerprint)
	require.NotEmpty(t, requested.ExpiresAt)

	// The real agent keeps polling pending; no approval means no enrollment.
	deadline := time.After(8 * time.Second)
	for range 2 {
		select {
		case <-polls:
		case <-deadline:
			t.Fatal("agent stopped checking its pending request")
		}
	}
	agent.assertPending(t)
	require.Equal(t, 0, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM nodes`))
	require.Equal(t, 0, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM node_credentials`))
	require.Equal(t, 0, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM pairing_enrollment_sagas`))
	status, nodeID := invitationRequestState(t, ctx, db, requested.RequestID)
	require.Equal(t, "pending", status)
	require.Empty(t, nodeID)
	_, err = os.Stat(nodestate.NodeIDPath(stateDir))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(nodestate.ControlPlaneKeyPath(stateDir))
	require.ErrorIs(t, err, os.ErrNotExist)

	// The owner's pending view matches the worker's three words and identity.
	listed, err := pairingClient.ListPairingRequests(ctx, connect.NewRequest(&pairingv1.ListPairingRequestsRequest{}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetRequests(), 1)
	pending := listed.Msg.GetRequests()[0]
	require.Equal(t, requested.RequestID, pending.GetId())
	require.Equal(t, nodeName, pending.GetName())
	require.Equal(t, pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING, pending.GetStatus())
	require.Equal(t, requested.KeyFingerprint, pending.GetKeyFingerprint())
	require.Equal(t, requested.ConfirmationWords, pending.GetConfirmationWords())
	require.Equal(t, requested.ExpiresAt, pending.GetExpiresAt().AsTime().UTC().Format(time.RFC3339))

	workerView, err := openPairingClient.GetPairingRequest(ctx, connect.NewRequest(&pairingv1.GetPairingRequestRequest{RequestId: requested.RequestID}))
	require.NoError(t, err)
	require.Equal(t, requested.RequestID, workerView.Msg.GetRequest().GetId())
	require.Equal(t, pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING, workerView.Msg.GetRequest().GetStatus())
	require.Equal(t, requested.ConfirmationWords, workerView.Msg.GetRequest().GetConfirmationWords())
	require.Equal(t, requested.KeyFingerprint, workerView.Msg.GetRequest().GetKeyFingerprint())
	require.Equal(t, expectedControllerKey, workerView.Msg.GetControlPlanePublicKey())

	// Inventory is a distinct posture from a broader desktop/full grant:
	// interactive desktop sessions require the vrooli-bridge:write transport
	// grant and full control uses a wildcard.
	var inventoryPreset, fullPreset *pairingv1.PermissionPreset
	for _, preset := range listed.Msg.GetPresets() {
		switch preset.GetName() {
		case "inventory":
			inventoryPreset = preset
		case "full-control":
			fullPreset = preset
		}
	}
	require.NotNil(t, inventoryPreset)
	require.ElementsMatch(t, inventoryScopes, inventoryPreset.GetScopes())
	require.NotContains(t, inventoryPreset.GetScopes(), "vrooli-bridge:write")
	require.NotNil(t, fullPreset)
	require.Contains(t, fullPreset.GetScopes(), "*")

	// Mismatched words cannot approve or enroll; the request stays pending.
	// Correct words alone are not owner authentication.
	_, err = openPairingClient.ApprovePairing(ctx, connect.NewRequest(&pairingv1.ApprovePairingRequest{
		RequestId: requested.RequestID, Approve: true, Scopes: inventoryScopes, ConfirmationWords: pending.GetConfirmationWords(),
	}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	agent.assertPending(t)

	wrongWords := append([]string(nil), pending.GetConfirmationWords()...)
	wrongWords[0] += "-wrong"
	_, err = pairingClient.ApprovePairing(ctx, connect.NewRequest(&pairingv1.ApprovePairingRequest{
		RequestId: requested.RequestID, Approve: true, Scopes: inventoryScopes, ConfirmationWords: wrongWords,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.ErrorContains(t, err, "confirmation_words")
	agent.assertPending(t)
	require.Equal(t, 0, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM nodes`))
	status, nodeID = invitationRequestState(t, ctx, db, requested.RequestID)
	require.Equal(t, "pending", status)
	require.Empty(t, nodeID)

	approved, err := pairingClient.ApprovePairing(ctx, connect.NewRequest(&pairingv1.ApprovePairingRequest{
		RequestId: requested.RequestID, Approve: true, Scopes: inventoryPreset.GetScopes(),
		ConfirmationWords: pending.GetConfirmationWords(),
	}))
	require.NoError(t, err)
	require.Equal(t, pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED, approved.Msg.GetStatus())
	mintedNodeID := approved.Msg.GetNodeId()
	require.NotEmpty(t, mintedNodeID)

	event := agent.finish(t, true)
	require.Equal(t, mintedNodeID, event.NodeID)
	require.Equal(t, expectedControllerKey, event.ControlPlanePublicKey)

	persistedNodeID, err := os.ReadFile(nodestate.NodeIDPath(stateDir))
	require.NoError(t, err)
	require.Equal(t, mintedNodeID, string(persistedNodeID))
	persistedPin, err := os.ReadFile(nodestate.ControlPlaneKeyPath(stateDir))
	require.NoError(t, err)
	require.Equal(t, expectedControllerKey, string(persistedPin))
	statusBytes, err := os.ReadFile(filepath.Join(stateDir, nodestate.FileName))
	require.NoError(t, err)
	require.Contains(t, string(statusBytes), `"state":"starting"`)
	require.Contains(t, string(statusBytes), mintedNodeID)

	// The owner endpoint and SQLite both hold the approved inventory-only node.
	nodeReply, err := registryClient.GetNode(ctx, connect.NewRequest(&registryv1.GetNodeRequest{Id: mintedNodeID}))
	require.NoError(t, err)
	node := nodeReply.Msg.GetNode()
	require.Equal(t, nodeName, node.GetName())
	require.Equal(t, runtime.GOOS, node.GetOs())
	require.Equal(t, "127.0.0.1", node.GetEndpoint())
	require.Equal(t, registryv1.NodeKind_NODE_KIND_AGENT, node.GetKind())
	require.ElementsMatch(t, inventoryScopes, node.GetScopes())
	require.NotContains(t, node.GetScopes(), "vrooli-bridge:write",
		"inventory approval must not carry the interactive desktop transport grant")
	require.NotContains(t, node.GetScopes(), "*",
		"inventory approval must not be a broad desktop/full-control grant")

	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM nodes`))
	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM node_credentials WHERE node_id = ? AND revoked_at = ''`, mintedNodeID))
	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM pairing_enrollment_sagas WHERE request_id = ? AND state = 'completed'`, requested.RequestID))
	require.Equal(t, 1, invitationRowCount(t, ctx, db,
		`SELECT COUNT(*) FROM pairing_requests WHERE id = ? AND status = 'approved' AND node_id = ?`, requested.RequestID, mintedNodeID))
	status, nodeID = invitationRequestState(t, ctx, db, requested.RequestID)
	require.Equal(t, "approved", status)
	require.Equal(t, mintedNodeID, nodeID)

	decided, err := pairingClient.ListPairingRequests(ctx, connect.NewRequest(&pairingv1.ListPairingRequestsRequest{IncludeDecided: true}))
	require.NoError(t, err)
	require.Len(t, decided.Msg.GetRequests(), 1)
	require.Equal(t, pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED, decided.Msg.GetRequests()[0].GetStatus())
	require.Equal(t, mintedNodeID, decided.Msg.GetRequests()[0].GetNodeId())

	// Second agent: explicit owner refusal, no identity persisted, no enrollment.
	refusedStateDir := filepath.Join(t.TempDir(), "refused-agent-state")
	const refusedName = "invitation-loopback-refused"
	refusedAgent := startInvitationAgentProcess(t, agentBinary, controller.URL, expectedControllerKey, refusedStateDir, refusedName)
	refusedRequested := refusedAgent.request(t)
	require.NotEqual(t, requested.RequestID, refusedRequested.RequestID)
	require.Len(t, refusedRequested.ConfirmationWords, 3)
	require.Equal(t, expectedControllerKey, refusedRequested.ControlPlanePublicKey)

	againPending, err := pairingClient.ListPairingRequests(ctx, connect.NewRequest(&pairingv1.ListPairingRequestsRequest{}))
	require.NoError(t, err)
	require.Len(t, againPending.Msg.GetRequests(), 1)
	refusedPending := againPending.Msg.GetRequests()[0]
	require.Equal(t, refusedRequested.RequestID, refusedPending.GetId())
	require.Equal(t, refusedName, refusedPending.GetName())
	require.Equal(t, refusedRequested.ConfirmationWords, refusedPending.GetConfirmationWords())
	require.Equal(t, refusedRequested.KeyFingerprint, refusedPending.GetKeyFingerprint())
	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM nodes`))
	refusedAgent.assertPending(t)

	refused, err := pairingClient.ApprovePairing(ctx, connect.NewRequest(&pairingv1.ApprovePairingRequest{
		RequestId: refusedRequested.RequestID, Approve: false,
	}))
	require.NoError(t, err)
	require.Equal(t, pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_REJECTED, refused.Msg.GetStatus())
	require.Empty(t, refused.Msg.GetNodeId())

	refusedAgent.finish(t, false)
	_, err = os.Stat(nodestate.NodeIDPath(refusedStateDir))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(nodestate.ControlPlaneKeyPath(refusedStateDir))
	require.ErrorIs(t, err, os.ErrNotExist)
	status, nodeID = invitationRequestState(t, ctx, db, refusedRequested.RequestID)
	require.Equal(t, "rejected", status)
	require.Empty(t, nodeID)
	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM nodes`))
	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM node_credentials`))
	require.Equal(t, 1, invitationRowCount(t, ctx, db, `SELECT COUNT(*) FROM pairing_enrollment_sagas`))
	afterRefusal, err := registryClient.ListNodes(ctx, connect.NewRequest(&registryv1.ListNodesRequest{}))
	require.NoError(t, err)
	require.Len(t, afterRefusal.Msg.GetNodes(), 1)
	require.Equal(t, mintedNodeID, afterRefusal.Msg.GetNodes()[0].GetId())
}
