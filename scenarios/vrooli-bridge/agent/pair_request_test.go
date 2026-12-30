package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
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

func TestPairRequestJSONEventsBindControllerAndSurfaceRefusal(t *testing.T) {
	stateDir := t.TempDir()
	cpPublic, cpPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	cp := base64.StdEncoding.EncodeToString(cpPublic)
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node_credential.key"))
	require.NoError(t, err)
	words, err := pairingwords.Derive(cp, cred.PublicKeyBase64())
	require.NoError(t, err)
	until := timestamppb.New(time.Now().UTC().Add(15 * time.Minute))
	var status pairingv1.PairingRequestStatus = pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED
	var submitted atomic.Pointer[pairingv1.RequestPairingRequest]
	mux := http.NewServeMux()
	mux.Handle(pairingconnect.PairingServiceRequestPairingProcedure, connect.NewUnaryHandler(
		pairingconnect.PairingServiceRequestPairingProcedure,
		func(_ context.Context, req *connect.Request[pairingv1.RequestPairingRequest]) (*connect.Response[pairingv1.RequestPairingResponse], error) {
			submitted.Store(req.Msg)
			return connect.NewResponse(&pairingv1.RequestPairingResponse{
				RequestId: "req-json", ConfirmationWords: words, KeyFingerprint: pairingwords.Fingerprint(cred.PublicKeyBase64()),
				ExpiresAt: until, ControlPlanePublicKey: cp, Status: pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING,
			}), nil
		},
	))
	mux.Handle(pairingconnect.PairingServiceGetPairingRequestProcedure, connect.NewUnaryHandler(
		pairingconnect.PairingServiceGetPairingRequestProcedure,
		func(_ context.Context, req *connect.Request[pairingv1.GetPairingRequestRequest]) (*connect.Response[pairingv1.GetPairingRequestResponse], error) {
			request := &pairingv1.PairingRequest{
				Id: "req-json", Status: status, KeyFingerprint: pairingwords.Fingerprint(cred.PublicKeyBase64()),
				ExpiresAt: until, ConfirmationWords: words,
			}
			response := &pairingv1.GetPairingRequestResponse{Request: request, ControlPlanePublicKey: cp}
			if status == pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED {
				request.NodeId = "node-json"
				proof, err := pairingwords.ApprovalProof("req-json", "node-json", submitted.Load(), until.AsTime(), req.Msg.ApprovalChallenge)
				require.NoError(t, err)
				response.ApprovalSignature = ed25519.Sign(cpPrivate, proof)
			}
			return connect.NewResponse(response), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()

	cfg := config.Config{
		ControlPlaneURL: server.URL, NodeName: "json-node", StateDir: stateDir,
		ControlPlaneKeyPath: filepath.Join(stateDir, "control_plane.pub"), PairRequestEvents: true, ExpectedControllerKey: cp,
	}
	var stdout bytes.Buffer
	require.NoError(t, runPairRequest(context.Background(), cfg, cred, log.New(io.Discard, "", 0), &stdout))
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event), line)
		events = append(events, event)
	}
	require.Len(t, events, 2)
	require.Equal(t, "requested", events[0]["event"])
	require.Equal(t, toStrings(anyOf(words)), toStrings(events[0]["confirmation_words"]))
	require.Equal(t, cp, events[0]["control_plane_public_key"])
	require.Equal(t, "approved", events[1]["event"])
	require.Equal(t, "node-json", events[1]["node_id"])
	require.NotContains(t, stdout.String(), "Pairing request:")
}

func TestPairRequestReportsTypedLoginWithoutRawEndpointDetails(t *testing.T) {
	stateDir := t.TempDir()
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node_credential.key"))
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>Sign in</html>"))
	}))
	defer server.Close()
	cfg := config.Config{
		ControlPlaneURL: server.URL, NodeName: "json-node", StateDir: stateDir,
		ControlPlaneKeyPath: filepath.Join(stateDir, "control_plane.pub"), PairRequestEvents: true,
	}
	var stdout bytes.Buffer
	require.Error(t, runPairRequest(t.Context(), cfg, cred, log.New(io.Discard, "", 0), &stdout))
	var event map[string]any
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &event))
	require.Equal(t, "failed", event["event"])
	require.Equal(t, "login", event["code"])
	require.NotContains(t, event["detail"], server.URL)
	require.NotContains(t, event["detail"], "Sign in")
}

func TestPairRequestRefusesRedirectsWithoutContactingTarget(t *testing.T) {
	stateDir := t.TempDir()
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node_credential.key"))
	require.NoError(t, err)
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/elsewhere", http.StatusFound)
	}))
	defer server.Close()
	cfg := config.Config{
		ControlPlaneURL: server.URL, NodeName: "json-node", StateDir: stateDir,
		ControlPlaneKeyPath: filepath.Join(stateDir, "control_plane.pub"), PairRequestEvents: true,
	}
	var stdout bytes.Buffer
	require.Error(t, runPairRequest(t.Context(), cfg, cred, log.New(io.Discard, "", 0), &stdout))
	var event map[string]any
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &event))
	require.Equal(t, "failed", event["event"])
	require.Equal(t, "untrusted", event["code"])
	require.Zero(t, reached.Load())
	require.NotContains(t, event["detail"], target.URL)
}

func toStrings(value any) []any {
	raw, _ := value.([]any)
	return raw
}

func anyOf(words []string) []any {
	out := make([]any, len(words))
	for i, word := range words {
		out[i] = word
	}
	return out
}
