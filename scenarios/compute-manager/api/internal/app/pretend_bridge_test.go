//go:build compute_qualification

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	machines "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	onboard "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	"golang.org/x/crypto/ssh"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func publicLine(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}
func fingerprint(key ssh.PublicKey) string { return ssh.FingerprintSHA256(key) }

// records answers with Bridge's own machine records, in a process of its own.
type records func(online bool, request, reply proto.Message) error

// pretendBridge joins one server. Compute Manager writes to it with the
// owner's token, and Scenario to Cloud reads from it with another.
type pretendBridge struct {
	machinesconnect.UnimplementedMachineServiceHandler
	onboardconnect.UnimplementedOnboardServiceHandler
	key, fingerprint string
	creates, starts  atomic.Int32
	online           atomic.Bool

	mu       sync.Mutex
	id, host string
	real     records
	enrolled *machines.ReviewedEnrollment
	retired  bool
}

func (b *pretendBridge) serve(mux *http.ServeMux) {
	mux.Handle(machinesconnect.NewMachineServiceHandler(b))
	mux.Handle(onboardconnect.NewOnboardServiceHandler(b))
}

func (b *pretendBridge) machine() string { b.mu.Lock(); defer b.mu.Unlock(); return b.id }
func (b *pretendBridge) address() string { b.mu.Lock(); defer b.mu.Unlock(); return b.host }

func fromOwner(h http.Header) error {
	if h.Get("Authorization") != "Bearer owner" {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("not the owner"))
	}
	return nil
}

func (b *pretendBridge) GetOnboardingPublicKey(_ context.Context, req *connect.Request[onboard.GetOnboardingPublicKeyRequest]) (*connect.Response[onboard.GetOnboardingPublicKeyResponse], error) {
	return connect.NewResponse(&onboard.GetOnboardingPublicKeyResponse{PublicKey: b.key + " private-comment", Fingerprint: b.fingerprint, KeyType: "ssh-ed25519"}), fromOwner(req.Header())
}

func (b *pretendBridge) CreateMachine(_ context.Context, req *connect.Request[machines.CreateMachineRequest]) (*connect.Response[machines.CreateMachineResponse], error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := req.Msg.GetLocators()
	if err := fromOwner(req.Header()); err != nil || len(at) != 1 || at[0].GetKind() != "ip" {
		return nil, errors.Join(errors.New("not one server at an address"), err)
	}
	b.creates.Add(1)
	b.host = at[0].GetValue()
	reply := &machines.CreateMachineResponse{Machine: &machines.Machine{Id: b.id, Lifecycle: "active", CreatedAt: timestamppb.Now(), Locators: at}}
	if b.real != nil {
		reply = &machines.CreateMachineResponse{}
		if err := b.real(false, req.Msg, reply); err != nil {
			return nil, err
		}
		b.id = reply.GetMachine().GetId()
	}
	return connect.NewResponse(reply), nil
}

func (b *pretendBridge) StartOnboarding(_ context.Context, req *connect.Request[onboard.StartOnboardingRequest]) (*connect.Response[onboard.StartOnboardingResponse], error) {
	// Asked whether it could, before anything is bought: it changes nothing.
	if req.Header().Get("X-Dry-Run") == "true" {
		if err := fromOwner(req.Header()); err != nil {
			return nil, err
		}
		return connect.NewResponse(&onboard.StartOnboardingResponse{DryRun: true}), nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	m := req.Msg
	if err := fromOwner(req.Header()); err != nil || m.GetHost() != b.host || m.GetUser() != "root" || m.GetMachineId() != b.id || m.GetSshPassword() != "" {
		return nil, errors.Join(errors.New("not the server that was named"), err)
	}
	reply := &onboard.StartOnboardingResponse{OpId: "joining"}
	if b.real != nil {
		reply = &onboard.StartOnboardingResponse{}
		if err := b.real(false, m, reply); err != nil {
			return nil, err
		}
	}
	b.starts.Add(1)
	return connect.NewResponse(reply), nil
}

func (b *pretendBridge) ops() []*onboard.OnboardingOp {
	if b.starts.Load() == 0 {
		return nil
	}
	return []*onboard.OnboardingOp{{Id: "joining", MachineId: b.machine(), Host: b.address(), User: "root", State: onboard.OnboardingState_ONBOARDING_STATE_SUCCEEDED}}
}

func (b *pretendBridge) ListOnboardings(_ context.Context, req *connect.Request[onboard.ListOnboardingsRequest]) (*connect.Response[onboard.ListOnboardingsResponse], error) {
	return connect.NewResponse(&onboard.ListOnboardingsResponse{Ops: b.ops()}), fromOwner(req.Header())
}

func (b *pretendBridge) GetOnboarding(_ context.Context, req *connect.Request[onboard.GetOnboardingRequest]) (*connect.Response[onboard.GetOnboardingResponse], error) {
	ops := b.ops()
	if err := fromOwner(req.Header()); err != nil || len(ops) == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("nothing has started"))
	}
	ops[0].Id = req.Msg.GetId()
	return connect.NewResponse(&onboard.GetOnboardingResponse{Op: ops[0]}), nil
}

func (b *pretendBridge) GetMachine(_ context.Context, req *connect.Request[machines.GetMachineRequest]) (*connect.Response[machines.GetMachineResponse], error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if req.Header().Get("Authorization") != "Bearer fixture-cloud-owner" || req.Header().Get("X-Vrooli-Local-Session") != "" || req.Msg.GetId() != b.id {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("not the reader of this server"))
	}
	online := b.online.Load()
	if b.real == nil {
		return connect.NewResponse(&machines.GetMachineResponse{
			Machine: &machines.Machine{Id: b.id, Lifecycle: "active", EnrollmentGeneration: 1,
				Locators:    []*machines.ConnectionLocator{{Kind: "ip", Value: b.host}, {Kind: "ssh-host-key", Value: "SHA256:+xnpm5VjUOcN6iaLLxLwQNy49Q7ufxeCSeZthq5WvBw"}},
				NodeLineage: []*machines.NodeLineage{{NodeId: "fixture-node", Current: true, EnrollmentGeneration: 1}}},
			CurrentNode: &machines.CurrentNodeProjection{NodeId: "fixture-node", Online: online, EnrollmentGeneration: 1},
			Readiness:   &machines.MachineReadiness{Ready: online},
		}), nil
	}
	reply := &machines.GetMachineResponse{}
	if err := b.real(online, req.Msg, reply); err != nil {
		return nil, err
	}
	if online && reply.GetReadiness().GetReady() && b.enrolled == nil {
		b.enrolled = &machines.ReviewedEnrollment{MachineId: b.id, NodeId: reply.GetCurrentNode().GetNodeId(), EnrollmentGeneration: reply.GetCurrentNode().GetEnrollmentGeneration()}
	}
	return connect.NewResponse(reply), nil
}

// retire takes the server's access away, twice, as an operator does after a
// lost reply, and reads that it is gone. Compute Manager itself cannot do this.
func (b *pretendBridge) retire(t *testing.T) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.real == nil || b.retired || b.enrolled == nil {
		return
	}
	for range 2 {
		reply := &machines.RevokeMachineNodeResponse{}
		if err := b.real(false, &machines.RevokeMachineNodeRequest{ExpectedEnrollment: b.enrolled}, reply); err != nil || reply.GetRevokedNodeId() != b.enrolled.GetNodeId() {
			t.Fatalf("take access away: %v", err)
		}
	}
	check := &machines.GetMachineResponse{}
	if err := b.real(true, &machines.GetMachineRequest{Id: b.id}, check); err != nil || check.GetCurrentNode() != nil || check.GetReadiness().GetReady() {
		t.Fatalf("a server without access still counts as ready: %v", err)
	}
	b.retired = true
}

// useRealRecords answers from Bridge's own machine records, on a database that
// goes away with the test.
func (b *pretendBridge) useRealRecords(t *testing.T, ctx context.Context) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bridge.test")
	build := exec.CommandContext(ctx, "go", "test", "-p", "1", "-c", "-tags", "compute_qualification", "-o", bin, "./handlers/machines")
	build.Dir = filepath.Join("..", "..", "..", "..", "vrooli-bridge", "api")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Bridge's records: %v\n%s", err, out)
	}
	// It closes after the test, which ctx does not outlive.
	cmd := exec.Command(bin, "-test.run", "^TestVerificationEnrollmentPeer$", "-test.timeout", "9m")
	cmd.Env = []string{"VROOLI_VERIFICATION_PEER=isolated", "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir()}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	in, out := json.NewDecoder(output), json.NewEncoder(input)
	b.real = func(online bool, request, reply proto.Message) error {
		body, err := proto.Marshal(request)
		if err != nil {
			return err
		}
		if err := out.Encode(map[string]any{"method": request.ProtoReflect().Descriptor().Name(), "body": body, "online": online}); err != nil {
			return err
		}
		var result []byte
		if err := in.Decode(&result); err != nil {
			return err
		}
		return proto.Unmarshal(result, reply)
	}
	t.Cleanup(func() {
		input.Close()
		end, _ := io.ReadAll(io.MultiReader(in.Buffered(), output))
		if err := cmd.Wait(); err != nil || !bytes.Contains(end, []byte("PASS")) {
			t.Errorf("Bridge's records did not close: %v\n%s", err, end)
		}
	})
}
