package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/pairingwords"
	"google.golang.org/protobuf/types/known/timestamppb"

	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/nodecred"

	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

func TestRunPairRequestSurfacesApprovalDetailsAndPersistsIdentity(t *testing.T) {
	stateDir := t.TempDir()
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node_credential.key"))
	require.NoError(t, err)

	cpPublic, cpPrivate, err := ed25519.GenerateKey(rand.Reader)
	cp := base64.StdEncoding.EncodeToString(cpPublic)
	require.NoError(t, err)
	words, err := pairingwords.Derive(cp, cred.PublicKeyBase64())
	require.NoError(t, err)
	fingerprint := pairingwords.Fingerprint(cred.PublicKeyBase64())
	until := timestamppb.New(time.Now().UTC().Add(15 * time.Minute))
	var submitted atomic.Pointer[pairingv1.RequestPairingRequest]
	var polls atomic.Int32
	mux := http.NewServeMux()
	mux.Handle(pairingconnect.PairingServiceRequestPairingProcedure, connect.NewUnaryHandler(
		pairingconnect.PairingServiceRequestPairingProcedure,
		func(_ context.Context, req *connect.Request[pairingv1.RequestPairingRequest]) (*connect.Response[pairingv1.RequestPairingResponse], error) {
			require.Equal(t, cred.PublicKeyBase64(), req.Msg.GetNodePublicKey())
			require.Equal(t, "win-node", req.Msg.GetName())
			require.Equal(t, "192.168.1.50", req.Msg.GetEndpoint())
			submitted.Store(req.Msg)
			return connect.NewResponse(&pairingv1.RequestPairingResponse{
				RequestId:         "req-42",
				ConfirmationWords: words,
				KeyFingerprint:    fingerprint, ExpiresAt: until, ControlPlanePublicKey: cp, Status: pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING,
			}), nil
		},
	))
	mux.Handle(pairingconnect.PairingServiceGetPairingRequestProcedure, connect.NewUnaryHandler(
		pairingconnect.PairingServiceGetPairingRequestProcedure,
		func(_ context.Context, req *connect.Request[pairingv1.GetPairingRequestRequest]) (*connect.Response[pairingv1.GetPairingRequestResponse], error) {
			require.Equal(t, "req-42", req.Msg.GetRequestId())
			status := pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING
			if polls.Add(1) > 1 {
				status = pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED
			}
			proof, err := pairingwords.ApprovalProof("req-42", "node-42", submitted.Load(), until.AsTime(), req.Msg.ApprovalChallenge)
			if err != nil {
				return nil, err
			}
			return connect.NewResponse(&pairingv1.GetPairingRequestResponse{
				ApprovalSignature: ed25519.Sign(cpPrivate, proof),
				Request: &pairingv1.PairingRequest{
					Id:     "req-42",
					Status: status,
					NodeId: "node-42", KeyFingerprint: fingerprint, ExpiresAt: until,
					ConfirmationWords: words,
				},
				ControlPlanePublicKey: cp,
			}), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()

	cfg := config.Config{
		ControlPlaneURL:     server.URL,
		NodeName:            "win-node",
		NodeEndpoint:        "192.168.1.50",
		StateDir:            stateDir,
		ControlPlaneKeyPath: filepath.Join(stateDir, "control_plane.pub"),
	}
	var stdout bytes.Buffer
	require.NoError(t, runPairRequest(context.Background(), cfg, cred, log.New(io.Discard, "", 0), &stdout))

	output := stdout.String()
	for _, expected := range []string{
		"Pairing request: req-42",
		"Key fingerprint: " + fingerprint,
		"Confirmation words: " + strings.Join(words, " "), "Approve before: " + until.AsTime().UTC().Format(time.RFC3339),
		"vrooli-bridge pair list",
		"look-only inventory",
		"Paired as node node-42",
	} {
		require.Contains(t, output, expected)
	}
	require.NotContains(t, output, "pair approve", "the owner chooses the grant on the first computer")
	nodeID, err := os.ReadFile(filepath.Join(stateDir, "node_id"))
	require.NoError(t, err)
	require.Equal(t, "node-42", string(nodeID))
	pin, err := os.ReadFile(filepath.Join(stateDir, "control_plane.pub"))
	require.NoError(t, err)
	require.Equal(t, cp, string(pin))
	require.GreaterOrEqual(t, int(polls.Load()), 2)
	status, err := os.ReadFile(filepath.Join(stateDir, "node-status.json"))
	require.NoError(t, err)
	require.Contains(t, string(status), `"state":"starting"`)
	require.Contains(t, string(status), `"node_id":"node-42"`)
	require.Contains(t, string(status), "pairing approved")
}

func TestRunPairRequestRequiresControlPlaneURL(t *testing.T) {
	stateDir := t.TempDir()
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node_credential.key"))
	require.NoError(t, err)
	err = runPairRequest(context.Background(), config.Config{StateDir: stateDir}, cred, log.New(io.Discard, "", 0), io.Discard)
	require.ErrorContains(t, err, "--pair-request requires --control-plane-url")
}

func TestPersistNodeIdentityCannotReplaceAnExistingPairing(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, persistNodeIdentity(dir, "node-first", "controller-first"))
	require.NoError(t, persistNodeIdentity(dir, "node-first", "controller-first"))
	require.Error(t, persistNodeIdentity(dir, "node-next", "controller-first"))
	require.Error(t, persistNodeIdentity(dir, "node-next", "controller-next"))
	id, err := os.ReadFile(filepath.Join(dir, "node_id"))
	require.NoError(t, err)
	require.Equal(t, "node-first", string(id))
	pin, err := os.ReadFile(filepath.Join(dir, "control_plane.pub"))
	require.NoError(t, err)
	require.Equal(t, "controller-first", string(pin))
}
