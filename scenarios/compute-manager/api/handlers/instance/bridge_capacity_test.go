package instance

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/integration"
	"connectrpc.com/connect"
	machines "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machineapi "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	onboarding "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardapi "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	"golang.org/x/crypto/ssh"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type enrollmentPeer func(online bool, request, reply proto.Message) error

// Only this private simulator accepts the fixture credentials. The two
// consumers exercise their actual generated Bridge transports and never share
// the operator's desktop credential or an infrastructure credential.
type verificationBridge struct {
	machineapi.UnimplementedMachineServiceHandler
	onboardapi.UnimplementedOnboardServiceHandler
	key, fingerprint             string
	keys, creates, starts, reads atomic.Int32
	online                       atomic.Bool
	mu                           sync.Mutex
	retired                      bool
	peer                         enrollmentPeer
	machineID                    string
	enrolled                     *machines.ReviewedEnrollment
}

func fixtureBridge(t *testing.T, svc *service, peer enrollmentPeer) (*verificationBridge, *integration.BridgeClient) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	b := &verificationBridge{key: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), fingerprint: ssh.FingerprintSHA256(key), peer: peer, machineID: "fixture-machine"}
	mux := http.NewServeMux()
	mux.Handle(machineapi.NewMachineServiceHandler(b))
	mux.Handle(onboardapi.NewOnboardServiceHandler(b))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := &integration.BridgeClient{BaseURL: server.URL, Client: server.Client(), Token: func(context.Context) (string, error) { return "fixture-compute-owner", nil }}
	svc.enroller = client
	svc.provisioner.Bootstrap = func(ctx context.Context, deadline time.Time) (string, error) {
		key, fp, err := client.GetOnboardingPublicKey(ctx)
		if err != nil {
			return "", err
		}
		return enroll.RenderFirstBoot(key, fp, deadline)
	}
	return b, client
}

func (b *verificationBridge) GetOnboardingPublicKey(_ context.Context, req *connect.Request[onboarding.GetOnboardingPublicKeyRequest]) (*connect.Response[onboarding.GetOnboardingPublicKeyResponse], error) {
	if req.Header().Get("Authorization") != "Bearer fixture-compute-owner" {
		return nil, errors.New("missing compute authority")
	}
	b.keys.Add(1)
	return connect.NewResponse(&onboarding.GetOnboardingPublicKeyResponse{PublicKey: b.key + " private-comment", Fingerprint: b.fingerprint, KeyType: "ssh-ed25519"}), nil
}
func (b *verificationBridge) CreateMachine(_ context.Context, req *connect.Request[machines.CreateMachineRequest]) (*connect.Response[machines.CreateMachineResponse], error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	locators := req.Msg.GetLocators()
	if req.Header().Get("Authorization") != "Bearer fixture-compute-owner" || len(locators) != 1 || locators[0].Value != "192.0.2.4" || locators[0].Kind != "ip" {
		return nil, errors.New("unexpected simulated host")
	}
	b.creates.Add(1)
	if b.peer != nil {
		reply := &machines.CreateMachineResponse{}
		if err := b.peer(false, req.Msg, reply); err != nil {
			return nil, err
		}
		b.machineID = reply.Machine.Id
		return connect.NewResponse(reply), nil
	}
	return connect.NewResponse(&machines.CreateMachineResponse{Machine: &machines.Machine{Id: "fixture-machine", Lifecycle: "active", CreatedAt: timestamppb.Now(), Locators: locators}}), nil
}
func (b *verificationBridge) StartOnboarding(_ context.Context, req *connect.Request[onboarding.StartOnboardingRequest]) (*connect.Response[onboarding.StartOnboardingResponse], error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if req.Header().Get("Authorization") != "Bearer fixture-compute-owner" || req.Msg.Host != "192.0.2.4" || req.Msg.User != "root" || req.Msg.MachineId != b.machineID || req.Msg.SshPassword != "" {
		return nil, errors.New("unexpected simulated machine")
	}
	b.starts.Add(1)
	if b.peer != nil {
		reply := &onboarding.StartOnboardingResponse{}
		if err := b.peer(false, req.Msg, reply); err != nil {
			return nil, err
		}
		return connect.NewResponse(reply), nil
	}
	return connect.NewResponse(&onboarding.StartOnboardingResponse{OpId: "fixture-onboarding"}), nil
}
func (b *verificationBridge) GetMachine(_ context.Context, req *connect.Request[machines.GetMachineRequest]) (*connect.Response[machines.GetMachineResponse], error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if req.Header().Get("Authorization") != "Bearer fixture-cloud-owner" || req.Header().Get("X-Vrooli-Local-Session") != "" || req.Msg.Id != b.machineID || b.creates.Load() != 1 || b.starts.Load() != 1 {
		return nil, errors.New("unexpected machine review")
	}
	b.reads.Add(1)
	active := b.online.Load()
	if b.peer != nil {
		reply := &machines.GetMachineResponse{}
		if err := b.peer(active, req.Msg, reply); err != nil {
			return nil, err
		}
		if active && reply.GetReadiness().GetReady() && b.enrolled == nil {
			b.enrolled = &machines.ReviewedEnrollment{MachineId: b.machineID, NodeId: reply.CurrentNode.NodeId, EnrollmentGeneration: reply.CurrentNode.EnrollmentGeneration}
		}
		return connect.NewResponse(reply), nil
	}
	return connect.NewResponse(&machines.GetMachineResponse{
		Machine:     &machines.Machine{Id: req.Msg.Id, Lifecycle: "active", EnrollmentGeneration: 1, Locators: []*machines.ConnectionLocator{{Kind: "ip", Value: "192.0.2.4"}, {Kind: "ssh-host-key", Value: "SHA256:+xnpm5VjUOcN6iaLLxLwQNy49Q7ufxeCSeZthq5WvBw"}}, NodeLineage: []*machines.NodeLineage{{NodeId: "fixture-node", Current: true, EnrollmentGeneration: 1}}},
		CurrentNode: &machines.CurrentNodeProjection{NodeId: "fixture-node", Online: active, EnrollmentGeneration: 1},
		Readiness:   &machines.MachineReadiness{Ready: active},
	}), nil
}

// Exercise the operator's scoped request and an identical retry after a
// lost reply. Compute Manager itself gets no peer-revocation authority.
func (b *verificationBridge) retirePeer(t *testing.T) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.peer == nil || b.retired {
		return
	}
	if b.enrolled == nil || b.enrolled.NodeId == "" || b.enrolled.EnrollmentGeneration < 1 {
		t.Fatal("no exact active enrollment recorded")
	}
	req := &machines.RevokeMachineNodeRequest{ExpectedEnrollment: b.enrolled}
	for range 2 {
		reply := &machines.RevokeMachineNodeResponse{}
		if err := b.peer(false, req, reply); err != nil || reply.RevokedNodeId != b.enrolled.NodeId {
			t.Fatalf("scoped retirement failed: %v", err)
		}
	}
	check := &machines.GetMachineResponse{}
	if err := b.peer(true, &machines.GetMachineRequest{Id: b.enrolled.MachineId}, check); err != nil || check.CurrentNode != nil || check.GetReadiness().GetReady() {
		t.Fatalf("revoked enrollment remained eligible: %v", err)
	}
	b.retired = true
	t.Log("Bridge registry enrollment revoked and read back. An identical retry preserved the revocation and left no presence.")
}
