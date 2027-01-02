package pairingclient

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/pairingwords"
	"google.golang.org/protobuf/types/known/timestamppb"
	"vrooli-bridge/agent/internal/nodecred"

	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

func TestJoinDisplaysWordsAndWaitsForApproval(t *testing.T) {
	cred, err := nodecred.LoadOrCreate(t.TempDir() + "/node.key")
	if err != nil {
		t.Fatal(err)
	}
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
			if req.Msg.GetNodePublicKey() != cred.PublicKeyBase64() {
				t.Fatalf("node public key = %q, want generated credential", req.Msg.GetNodePublicKey())
			}
			if req.Msg.GetMachineArch() != "amd64" || req.Msg.GetBinaryArch() != "arm64" {
				t.Fatalf("architecture facts = %s/%s, want amd64/arm64", req.Msg.GetMachineArch(), req.Msg.GetBinaryArch())
			}
			submitted.Store(req.Msg)
			return connect.NewResponse(&pairingv1.RequestPairingResponse{RequestId: "req-1", Status: pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING, KeyFingerprint: fingerprint, ExpiresAt: until, ControlPlanePublicKey: cp, ConfirmationWords: words}), nil
		},
	))
	mux.Handle(pairingconnect.PairingServiceGetPairingRequestProcedure, connect.NewUnaryHandler(
		pairingconnect.PairingServiceGetPairingRequestProcedure,
		func(_ context.Context, req *connect.Request[pairingv1.GetPairingRequestRequest]) (*connect.Response[pairingv1.GetPairingRequestResponse], error) {
			status := pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING
			if polls.Add(1) > 1 {
				status = pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED
			}
			proof, err := pairingwords.ApprovalProof("req-1", "node-1", submitted.Load(), until.AsTime(), req.Msg.ApprovalChallenge)
			if err != nil {
				return nil, err
			}
			return connect.NewResponse(&pairingv1.GetPairingRequestResponse{
				ApprovalSignature:     ed25519.Sign(cpPrivate, proof),
				Request:               &pairingv1.PairingRequest{Id: "req-1", Status: status, NodeId: "node-1", KeyFingerprint: fingerprint, ExpiresAt: until, ConfirmationWords: words},
				ControlPlanePublicKey: cp,
			}), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()

	var displayed []string
	result, err := (Client{BaseURL: server.URL, PollEvery: time.Millisecond, Display: func(words []string) { displayed = append([]string(nil), words...) }}).Join(
		context.Background(), cred, Facts{Name: "scratch-mac", OS: "darwin", Arch: "arm64", MachineArch: "amd64", BinaryArch: "arm64"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.RequestID != "req-1" || result.NodeID != "node-1" || result.ControlPlaneKey != cp {
		t.Fatalf("join result = %+v", result)
	}
	if len(displayed) != 3 || displayed[0] != words[0] || polls.Load() < 2 {
		t.Fatalf("displayed=%v polls=%d, want three words and a pending poll", displayed, polls.Load())
	}
}

func TestJoinClassifiesConcreteEndpointFailures(t *testing.T) {
	cred, err := nodecred.LoadOrCreate(t.TempDir() + "/node.key")
	require.NoError(t, err)
	join := func(t *testing.T, client Client, baseURL string) error {
		t.Helper()
		client.BaseURL = baseURL
		_, err := client.Join(t.Context(), cred, Facts{})
		return err
	}
	t.Run("login html response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>Sign in</body></html>"))
		}))
		defer server.Close()
		require.ErrorIs(t, join(t, Client{}, server.URL), ErrLogin)
	})
	t.Run("login challenge", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("WWW-Authenticate", `Basic realm="login"`)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer server.Close()
		require.ErrorIs(t, join(t, Client{}, server.URL), ErrLogin)
	})
	t.Run("login redirect is refused without following", func(t *testing.T) {
		var reached atomic.Int32
		target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
		defer target.Close()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/login", http.StatusFound)
		}))
		defer server.Close()
		require.ErrorIs(t, join(t, Client{}, server.URL), ErrLogin)
		require.Zero(t, reached.Load())
	})
	t.Run("unrelated redirect is untrusted and not followed", func(t *testing.T) {
		var reached atomic.Int32
		target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
		defer target.Close()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/elsewhere", http.StatusFound)
		}))
		defer server.Close()
		require.ErrorIs(t, join(t, Client{}, server.URL), ErrUntrusted)
		require.Zero(t, reached.Load())
	})
	t.Run("tls untrusted route", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer server.Close()
		require.ErrorIs(t, join(t, Client{}, server.URL), ErrUntrusted)
	})
	t.Run("connection refused", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := server.URL
		server.Close()
		require.ErrorIs(t, join(t, Client{}, url), ErrRefused)
	})
	t.Run("timeout is unreachable", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(250 * time.Millisecond):
			}
		}))
		defer server.Close()
		hc := &http.Client{Timeout: 30 * time.Millisecond}
		require.ErrorIs(t, join(t, Client{HTTPClient: hc}, server.URL), ErrUnreachable)
	})
}

func TestJoinRejectsMissingCredential(t *testing.T) {
	if _, err := (Client{BaseURL: "http://bridge.test"}).Join(context.Background(), nil, Facts{}); err == nil {
		t.Fatal("missing credential was accepted")
	}
}

func TestJoinRefusesChangedApprovalOrExpiredRequest(t *testing.T) {
	cred, err := nodecred.LoadOrCreate(t.TempDir() + "/node.key")
	require.NoError(t, err)
	cpPublic, cpPrivate, err := ed25519.GenerateKey(rand.Reader)
	cp := base64.StdEncoding.EncodeToString(cpPublic)
	require.NoError(t, err)
	words, err := pairingwords.Derive(cp, cred.PublicKeyBase64())
	require.NoError(t, err)
	fp := pairingwords.Fingerprint(cred.PublicKeyBase64())
	for _, fault := range []string{"initial words", "initial fingerprint", "initial deadline", "controller", "request", "fingerprint", "words", "deadline", "expired", "rejected", "other node", "other device", "stale receipt", "unsigned"} {
		t.Run(fault, func(t *testing.T) {
			until := timestamppb.New(time.Now().UTC().Add(15 * time.Minute))
			ask := &pairingv1.RequestPairingResponse{RequestId: "ask", Status: pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING, ConfirmationWords: words, KeyFingerprint: fp, ControlPlanePublicKey: cp, ExpiresAt: until}
			status := &pairingv1.PairingRequest{Id: "ask", Status: pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED, NodeId: "node", ConfirmationWords: words, KeyFingerprint: fp, ExpiresAt: until}
			decision := &pairingv1.GetPairingRequestResponse{Request: status, ControlPlanePublicKey: cp}
			switch fault {
			case "initial words":
				ask.ConfirmationWords = []string{"different"}
			case "initial fingerprint":
				ask.KeyFingerprint = "different"
			case "initial deadline":
				ask.ExpiresAt = nil
			case "other node":
				status.NodeId = "different"
			case "controller":
				decision.ControlPlanePublicKey = cred.PublicKeyBase64()
			case "request":
				status.Id = "other-request"
			case "fingerprint":
				status.KeyFingerprint = "different"
			case "words":
				status.ConfirmationWords = []string{"different"}
			case "deadline":
				status.ExpiresAt = timestamppb.New(until.AsTime().Add(time.Minute))
			case "expired":
				status.Status = pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_EXPIRED
			case "rejected":
				status.Status = pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_REJECTED
			}
			mux := http.NewServeMux()
			mux.Handle(pairingconnect.PairingServiceRequestPairingProcedure, connect.NewUnaryHandler(pairingconnect.PairingServiceRequestPairingProcedure, func(context.Context, *connect.Request[pairingv1.RequestPairingRequest]) (*connect.Response[pairingv1.RequestPairingResponse], error) {
				return connect.NewResponse(ask), nil
			}))
			mux.Handle(pairingconnect.PairingServiceGetPairingRequestProcedure, connect.NewUnaryHandler(pairingconnect.PairingServiceGetPairingRequestProcedure, func(_ context.Context, poll *connect.Request[pairingv1.GetPairingRequestRequest]) (*connect.Response[pairingv1.GetPairingRequestResponse], error) {
				submitted := &pairingv1.RequestPairingRequest{NodePublicKey: cred.PublicKeyBase64()}
				challenge := poll.Msg.GetApprovalChallenge()
				switch fault {
				case "other device":
					submitted.MachineId = "changed"
				case "stale receipt":
					challenge = make([]byte, pairingwords.ChallengeSize)
				}
				if fault != "unsigned" && len(challenge) > 0 {
					proof, err := pairingwords.ApprovalProof("ask", "node", submitted, until.AsTime(), challenge)
					if err != nil {
						return nil, err
					}
					decision.ApprovalSignature = ed25519.Sign(cpPrivate, proof)
				}
				return connect.NewResponse(decision), nil
			}))
			server := httptest.NewServer(mux)
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			displays := 0
			got, err := (Client{BaseURL: server.URL, PollEvery: time.Millisecond, Display: func([]string) { displays++ }}).Join(ctx, cred, Facts{})
			require.Error(t, err)
			require.Empty(t, got.NodeID)
			require.Empty(t, got.ControlPlaneKey)
			if fault == "rejected" || fault == "expired" {
				require.ErrorContains(t, err, fault)
			}
			if strings.HasPrefix(fault, "initial") {
				require.Zero(t, displays)
			} else {
				require.Equal(t, 1, displays)
			}
		})
	}
}
