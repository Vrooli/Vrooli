package companion

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/platform-go/managedservice"
	"google.golang.org/protobuf/types/known/timestamppb"

	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
)

type fakeCommandPusher struct {
	commands []*companionv1.CompanionCommand
}

type fakeArtifactDistributor struct {
	decision ArtifactDecision
	request  ArtifactRequest
}

func (d *fakeArtifactDistributor) Distribute(_ context.Context, request ArtifactRequest) (ArtifactDecision, error) {
	d.request = request
	return d.decision, nil
}

func (p *fakeCommandPusher) PushCompanionCommand(_ context.Context, _ string, command *companionv1.CompanionCommand) error {
	p.commands = append(p.commands, command)
	return nil
}

func TestManagerWaitsForArtifactReceiptBeforeLifecycleCommand(t *testing.T) {
	pusher := &fakeCommandPusher{}
	distributor := &fakeArtifactDistributor{decision: ArtifactDecision{DistributionID: "dist-1", Pending: true}}
	m := NewManager(func(node string) bool { return node == "node-1" }, pusher)
	m.SetArtifactDistributor(distributor)
	op, err := m.Do(context.Background(), Request{Node: "node-1", Kind: install, Version: "1.0.0", Display: "display-1", Artifact: &ArtifactRequest{NodeID: "node-1", SourceRef: "file:///companion", Name: "companion", DestinationPath: "/Users/alice/.vrooli/bin/device-control-companion"}})
	if err != nil || op.GetReasonCode() != "artifact_pending" || len(pusher.commands) != 0 {
		t.Fatalf("install=%+v err=%v commands=%v", op, err, len(pusher.commands))
	}
	if distributor.request.DestinationPath == "" || distributor.request.SourceRef == "" {
		t.Fatalf("artifact request=%+v", distributor.request)
	}
	if !m.DeliverArtifactReceipt(context.Background(), "dist-1", "node-1", true, "") || len(pusher.commands) != 1 {
		t.Fatalf("receipt did not release lifecycle command: %+v", pusher.commands)
	}
	if got := pusher.commands[0].GetOperationId(); got != op.GetOperationId() {
		t.Fatalf("command operation=%q want %q", got, op.GetOperationId())
	}
}

func TestManagerFailsPendingCompanionOnRejectedArtifact(t *testing.T) {
	pusher := &fakeCommandPusher{}
	m := NewManager(func(node string) bool { return node == "node-1" }, pusher)
	m.SetArtifactDistributor(&fakeArtifactDistributor{decision: ArtifactDecision{DistributionID: "dist-2", Pending: true}})
	op, err := m.Do(context.Background(), Request{Node: "node-1", Kind: install, Version: "1.0.0", Display: "", Artifact: &ArtifactRequest{NodeID: "node-1", SourceRef: "file:///companion", Name: "companion", DestinationPath: "/Users/alice/.vrooli/bin/device-control-companion"}})
	if err != nil || !m.DeliverArtifactReceipt(context.Background(), "dist-2", "node-1", false, "checksum mismatch") {
		t.Fatalf("setup failed op=%+v err=%v", op, err)
	}
	current, _ := m.Do(context.Background(), Request{Node: "node-1", Kind: inspect})
	if current.GetState() != companionv1.CompanionState_COMPANION_STATE_FAILED || current.GetReasonCode() != "artifact_placement_failed" {
		t.Fatalf("current=%+v", current)
	}
}

func TestManagerLifecycleIsTargetGatedAndReversible(t *testing.T) {
	pusher := &fakeCommandPusher{}
	m := NewManager(func(node string) bool { return node == "node-1" }, pusher)
	if _, err := m.Do(context.Background(), Request{Node: "revoked", Kind: install, Version: "1.0.0", Display: "display-1"}); err != ErrTargetUnavailable {
		t.Fatalf("revoked target error = %v", err)
	}
	installed, err := m.Do(context.Background(), Request{Node: "node-1", Kind: install, Version: "1.0.0", Display: "display-1"})
	if err != nil || installed.GetState() != companionv1.CompanionState_COMPANION_STATE_INSTALLING || len(pusher.commands) != 1 {
		t.Fatalf("install = %+v, err=%v", installed, err)
	}
	if !m.Deliver(&companionv1.CompanionResponse{OperationId: installed.GetOperationId(), NodeId: "node-1", Version: "1.0.0", State: companionv1.CompanionState_COMPANION_STATE_READY, ReasonCode: "ready", UserLaunchAgent: true}) {
		t.Fatal("expected lifecycle response to update operation")
	}
	upgraded, err := m.Do(context.Background(), Request{Node: "node-1", Kind: upgrade, Version: "1.1.0"})
	if err != nil || upgraded.GetVersion() != "1.1.0" || upgraded.GetState() != companionv1.CompanionState_COMPANION_STATE_INSTALLING || len(pusher.commands) != 2 {
		t.Fatalf("upgrade = %+v, err=%v", upgraded, err)
	}
	revoked, err := m.Do(context.Background(), Request{Node: "node-1", Kind: revoke, Reason: "operator_request"})
	if err != nil || revoked.GetState() != companionv1.CompanionState_COMPANION_STATE_INSTALLING || len(pusher.commands) != 3 {
		t.Fatalf("revoke = %+v, err=%v", revoked, err)
	}
	removed, err := m.Do(context.Background(), Request{Node: "node-1", Kind: remove})
	if err != nil || removed.GetState() != companionv1.CompanionState_COMPANION_STATE_INSTALLING || len(pusher.commands) != 4 {
		t.Fatalf("remove = %+v, err=%v", removed, err)
	}
}

func TestInspectCoalescesChecksAndReprobesStaleMacState(t *testing.T) {
	now := time.Now()
	p := &fakeCommandPusher{}
	m := NewManager(func(string) bool { return true }, p)
	m.now = func() time.Time { return now }
	first, err := m.Do(context.Background(), Request{Node: "mac", Kind: inspect})
	if err != nil || first.GetReasonCode() != "probe_pending" {
		t.Fatal("missing initial check", err)
	}
	receipt := &companionv1.CompanionResponse{NodeId: "mac", OperationId: first.OperationId, State: companionv1.CompanionState_COMPANION_STATE_DEGRADED, ReasonCode: "launch_agent_not_running", ObservedAt: timestamppb.New(now.Add(-time.Hour))}
	if !m.Deliver(receipt) {
		t.Fatal("lost initial inspection")
	}
	receipt.ObservedAt.Seconds = 0
	current, _ := m.Do(context.Background(), Request{Node: "mac", Kind: inspect})
	if current.GetReasonCode() != "launch_agent_not_running" || current.ObservedAt.Seconds == 0 {
		t.Fatal("readback mutated with response or expired by client clock")
	}
	current.ObservedAt.Seconds = 0
	now = now.Add(observationTTL)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, err := m.Do(context.Background(), Request{Node: "mac", Kind: inspect})
			if err != nil || next.OperationId == first.OperationId || next.State != installing {
				t.Error("refresh returned stale status")
			}
		}()
	}
	wg.Wait()
	if len(p.commands) != 2 || m.Deliver(receipt) {
		t.Fatal("parallel requests started extra checks or accepted old status")
	}
	// Awaiting a node cannot pin the machine to an unresponsive probe.
	now = now.Add(receiptWait)
	next, _ := m.Do(context.Background(), Request{Node: "mac", Kind: inspect})
	if next.OperationId == p.commands[1].OperationId || len(p.commands) != 3 {
		t.Fatal("lost probe never retried")
	}
}
func TestArtifactAppliesOnlyToCurrentInstall(t *testing.T) {
	p := &fakeCommandPusher{}
	m := NewManager(func(string) bool { return true }, p)
	m.SetArtifactDistributor(&fakeArtifactDistributor{decision: ArtifactDecision{DistributionID: "artifact", Pending: true}})
	ctx := context.Background()
	op, err := m.Do(ctx, Request{Node: "mac", Kind: install, Version: "v1", Display: "main", Artifact: &ArtifactRequest{NodeID: "mac", SourceRef: "path", Name: "app", DestinationPath: "dest"}})
	if err != nil {
		t.Fatal(err)
	}
	if m.DeliverArtifactReceipt(ctx, "artifact", "other", true, "") || m.Deliver(&companionv1.CompanionResponse{NodeId: "mac", OperationId: op.OperationId, State: companionv1.CompanionState_COMPANION_STATE_READY}) {
		t.Fatal("unplaced artifact released")
	}
	if !m.DeliverArtifactReceipt(ctx, "artifact", "mac", true, "") || len(p.commands) != 1 {
		t.Fatal("other node consumed placement receipt")
	}
	if m.DeliverArtifactReceipt(ctx, "artifact", "mac", true, "") {
		t.Fatal("duplicate dispatch")
	}
	_, err = m.Do(ctx, Request{Node: "mac", Kind: install, Version: "v2", Display: "main", Artifact: &ArtifactRequest{NodeID: "mac", SourceRef: "path", Name: "app", DestinationPath: "dest"}})
	if err != nil {
		t.Fatal(err)
	}
	revocation, err := m.Do(context.Background(), Request{Node: "mac", Kind: revoke, Reason: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	if m.DeliverArtifactReceipt(ctx, "artifact", "mac", true, "") || len(p.commands) != 2 {
		t.Fatal("late placement started revoked service")
	}
	status, _ := m.Do(context.Background(), Request{Node: "mac", Kind: inspect})
	if status.OperationId != revocation.OperationId {
		t.Fatal("late receipt changed active operation")
	}
}

func TestAListedProgramIsReadOnlyByTheNodeItWasSentTo(t *testing.T) {
	p := &fakeCommandPusher{}
	m := NewManager(func(string) bool { return true }, p)
	path := filepath.Join(t.TempDir(), "watcher")
	body := bytes.Repeat([]byte("watcher "), 200_000)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := m.Do(ctx, Request{Node: "attic", Service: "anything-else", Kind: install, Source: path}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an unlisted program was accepted: %v", err)
	}
	desktop, err := m.Do(ctx, Request{Node: "attic", Kind: install, Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	op, err := m.Do(ctx, Request{Node: "attic", Service: managedservice.ComputeWatcher, Kind: install, Source: path})
	if err != nil {
		t.Fatal(err)
	}
	command := p.commands[1]
	if command.GetServiceId() != managedservice.ComputeWatcher || command.GetBinaryBytes() != int64(len(body)) || command.GetBinarySha256() != op.GetVersion() || len(op.GetVersion()) != 64 {
		t.Fatalf("command=%+v", command)
	}
	var got []byte
	for {
		part, err := m.ReadBinary("attic", op.GetOperationId(), int64(len(got)))
		if err != nil {
			t.Fatal(err)
		}
		if len(part) == 0 {
			break
		}
		got = append(got, part...)
	}
	if !bytes.Equal(got, body) {
		t.Fatal("the node got other bytes")
	}
	for _, ask := range []struct{ node, op string }{{"other", op.GetOperationId()}, {"attic", desktop.GetOperationId()}, {"attic", ""}} {
		if _, err := m.ReadBinary(ask.node, ask.op, 0); !errors.Is(err, ErrNoBinary) {
			t.Fatalf("%v read the program: %v", ask, err)
		}
	}
	// The desktop companion's receipt says nothing about the watcher.
	if !m.Deliver(&companionv1.CompanionResponse{NodeId: "attic", OperationId: desktop.GetOperationId(), State: companionv1.CompanionState_COMPANION_STATE_READY}) ||
		!m.Deliver(&companionv1.CompanionResponse{NodeId: "attic", ServiceId: managedservice.ComputeWatcher, OperationId: op.GetOperationId(), State: companionv1.CompanionState_COMPANION_STATE_FAILED}) {
		t.Fatal("a receipt was lost")
	}
	if _, err := m.ReadBinary("attic", op.GetOperationId(), 0); !errors.Is(err, ErrNoBinary) {
		t.Fatal("a finished operation still gives out the program")
	}
}
