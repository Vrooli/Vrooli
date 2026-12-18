package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/nodecred"
	"vrooli-bridge/agent/internal/pairingclient"

	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

func TestRunPairRequestSurfacesApprovalDetailsAndPersistsIdentity(t *testing.T) {
	stateDir := t.TempDir()
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node_credential.key"))
	require.NoError(t, err)

	var polls atomic.Int32
	mux := http.NewServeMux()
	mux.Handle(pairingconnect.PairingServiceRequestPairingProcedure, connect.NewUnaryHandler(
		pairingconnect.PairingServiceRequestPairingProcedure,
		func(_ context.Context, req *connect.Request[pairingv1.RequestPairingRequest]) (*connect.Response[pairingv1.RequestPairingResponse], error) {
			require.Equal(t, cred.PublicKeyBase64(), req.Msg.GetNodePublicKey())
			require.Equal(t, "win-node", req.Msg.GetName())
			require.Equal(t, "192.168.1.50", req.Msg.GetEndpoint())
			return connect.NewResponse(&pairingv1.RequestPairingResponse{
				RequestId:         "req-42",
				ConfirmationWords: []string{"amber", "orbit", "cedar"},
				KeyFingerprint:    "fp-42",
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
			return connect.NewResponse(&pairingv1.GetPairingRequestResponse{
				Request: &pairingv1.PairingRequest{
					Id:                "req-42",
					Status:            status,
					NodeId:            "node-42",
					ConfirmationWords: []string{"amber", "orbit", "cedar"},
				},
				ControlPlanePublicKey: "CPKEY=",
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
		"Key fingerprint: fp-42",
		"Confirmation words: amber orbit cedar",
		"vrooli-bridge pair approve req-42 --preset read-only --confirm amber --confirm orbit --confirm cedar",
		"Paired as node node-42",
	} {
		require.Contains(t, output, expected)
	}
	nodeID, err := os.ReadFile(filepath.Join(stateDir, "node_id"))
	require.NoError(t, err)
	require.Equal(t, "node-42", string(nodeID))
	pin, err := os.ReadFile(filepath.Join(stateDir, "control_plane.pub"))
	require.NoError(t, err)
	require.Equal(t, "CPKEY=", string(pin))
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

func TestPairApprovalCommandNamesPresetAndConfirmationWords(t *testing.T) {
	got := pairApprovalCommand(pairingclient.Result{RequestID: "req-1", ConfirmationWords: []string{"one", "two", "three"}})
	require.Contains(t, got, "vrooli-bridge pair approve req-1 --preset read-only")
	require.Contains(t, got, "--confirm one --confirm two --confirm three")
}
