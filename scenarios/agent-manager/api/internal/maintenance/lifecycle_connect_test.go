package maintenance

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	apilifecycle "github.com/vrooli/api-core/lifecycle"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestLifecycleConnectFenceDrainResumeAndStaleResume(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/lifecycle.db")
	release, err := gate.Admit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	remaining := 1
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
		return Inventory{Remaining: &remaining}, nil
	}, "agent-manager", "agent-manager", "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	client := lifecycleConnectTestClient(t, service)
	operation := "operation-1"
	prepared, err := client.Prepare(t.Context(), &commonv1.LifecyclePrepareRequest{OperationId: operation, Reason: "test replacement"})
	if err != nil {
		t.Fatal(err)
	}
	if !prepared.GetStanding().GetAdmissionClosed() || prepared.GetStanding().GetDrained() {
		t.Fatalf("prepare standing = %+v", prepared.GetStanding())
	}
	// The transport must outlive the server's drain timeout so this checks the
	// typed busy-work refusal rather than racing client cancellation against it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := client.Drain(ctx, &commonv1.LifecycleDrainRequest{OperationId: operation, FenceToken: prepared.GetStanding().GetFenceToken(), Revision: prepared.GetStanding().GetRevision(), Timeout: durationpb.New(20 * time.Millisecond)}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("blocked drain error = %v", err)
	}
	remaining = 0
	release()
	drained, err := client.Drain(t.Context(), &commonv1.LifecycleDrainRequest{OperationId: operation, FenceToken: prepared.GetStanding().GetFenceToken(), Revision: prepared.GetStanding().GetRevision()})
	if err != nil || !drained.GetStanding().GetDrained() {
		t.Fatalf("drain standing = %+v err=%v", drained.GetStanding(), err)
	}
	resumed, err := client.Resume(t.Context(), &commonv1.LifecycleResumeRequest{OperationId: operation, FenceToken: drained.GetStanding().GetFenceToken(), Revision: drained.GetStanding().GetRevision()})
	if err != nil || resumed.GetStanding().GetAdmissionClosed() {
		t.Fatalf("resume standing = %+v err=%v", resumed.GetStanding(), err)
	}
	replay, err := client.Resume(t.Context(), &commonv1.LifecycleResumeRequest{OperationId: operation, FenceToken: drained.GetStanding().GetFenceToken(), Revision: drained.GetStanding().GetRevision()})
	if err != nil || replay.GetStanding().GetRevision() != resumed.GetStanding().GetRevision() || replay.GetStanding().GetOperationId() != operation {
		t.Fatalf("release retry lost exact receipt: %+v %v", replay, err)
	}
}

func TestLifecycleConnectRequiresExactFenceTokenForDrainAndResume(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/lifecycle-token.db")
	remaining := 0
	observations := 0
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
		observations++
		return Inventory{Remaining: &remaining}, nil
	}, "agent-manager", "agent-manager", "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	client := lifecycleConnectTestClient(t, service)
	prepared, err := client.Prepare(t.Context(), &commonv1.LifecyclePrepareRequest{OperationId: "operation-token", Reason: "verify caller fence"})
	if err != nil {
		t.Fatal(err)
	}
	standing := prepared.GetStanding()
	if standing.GetFenceToken() == "" || standing.GetRevision() <= 0 {
		t.Fatalf("prepare returned incomplete fence identity: %+v", standing)
	}

	for _, tc := range []struct {
		name, token string
		code        connect.Code
	}{{"missing", "", connect.CodeInvalidArgument}, {"forged", "forged-token", connect.CodeAborted}} {
		t.Run("drain/"+tc.name, func(t *testing.T) {
			_, err := client.Drain(t.Context(), &commonv1.LifecycleDrainRequest{OperationId: standing.GetOperationId(), FenceToken: tc.token, Revision: standing.GetRevision()})
			if got := connect.CodeOf(err); got != tc.code {
				t.Fatalf("drain fence error code = %s, want %s (err=%v)", got, tc.code, err)
			}
		})
	}
	if observations != 1 { // Prepare observes once; rejected drain must not inspect lifecycle state.
		t.Fatalf("rejected drain observed inventory: calls=%d, want prepare-only call", observations)
	}

	for _, tc := range []struct {
		name, token string
		code        connect.Code
	}{{"missing", "", connect.CodeInvalidArgument}, {"forged", "forged-token", connect.CodeAborted}} {
		t.Run("resume/"+tc.name, func(t *testing.T) {
			_, err := client.Resume(t.Context(), &commonv1.LifecycleResumeRequest{OperationId: standing.GetOperationId(), FenceToken: tc.token, Revision: standing.GetRevision()})
			if got := connect.CodeOf(err); got != tc.code {
				t.Fatalf("resume fence error code = %s, want %s (err=%v)", got, tc.code, err)
			}
		})
	}
	state, err := gate.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !state.Closed || state.Revision != standing.GetRevision() {
		t.Fatalf("rejected resume changed gate: closed=%t revision=%d, want closed revision %d", state.Closed, state.Revision, standing.GetRevision())
	}

	drained, err := client.Drain(t.Context(), &commonv1.LifecycleDrainRequest{OperationId: standing.GetOperationId(), FenceToken: standing.GetFenceToken(), Revision: standing.GetRevision()})
	if err != nil || !drained.GetStanding().GetDrained() {
		t.Fatalf("exact-token drain = %+v, err=%v", drained.GetStanding(), err)
	}
	resumed, err := client.Resume(t.Context(), &commonv1.LifecycleResumeRequest{OperationId: standing.GetOperationId(), FenceToken: standing.GetFenceToken(), Revision: standing.GetRevision()})
	if err != nil || resumed.GetStanding().GetAdmissionClosed() {
		t.Fatalf("exact-token resume = %+v, err=%v", resumed.GetStanding(), err)
	}
}

func lifecycleConnectTestClient(t *testing.T, service *LifecycleService) *apilifecycle.Client {
	t.Helper()
	_, handler := commonconnect.NewLifecycleMaintenanceServiceHandler(service)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := apilifecycle.NewClient(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestLifecycleConnectEmergencyOverrideRequiresReasonAndDoesNotDrain(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/lifecycle-emergency.db")
	remaining := 1
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
		return Inventory{Remaining: &remaining}, nil
	}, "agent-manager", "agent-manager", "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "operation-2", Reason: "emergency", EmergencyOverride: true})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing override reason code = %v", connect.CodeOf(err))
	}
	prepared, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "operation-2", Reason: "emergency: operator decision", EmergencyOverride: true, OverrideReason: "operator decision"}))
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Msg.GetStanding().GetDrained() || !prepared.Msg.GetStanding().GetAdmissionClosed() {
		t.Fatalf("emergency prepare incorrectly drained: %+v", prepared.Msg.GetStanding())
	}
}

func TestLifecycleConnectEmergencyOverrideAdoptsStaleClosedFence(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/lifecycle-stale-fence.db")
	if _, err := gate.Enter(t.Context(), "control-plane", "abandoned operation"); err != nil {
		t.Fatal(err)
	}
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
		return Inventory{Unknown: []string{"startup recovery degraded"}}, nil
	}, "agent-manager", "agent-manager", "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	withoutOverride, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{
		OperationId: "replacement-operation", Reason: "recover abandoned lifecycle fence",
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || withoutOverride != nil {
		t.Fatalf("unauthorized stale-fence adoption = %+v err=%v, want failed precondition", withoutOverride, err)
	}
	standing, err := gate.Status(t.Context())
	if err != nil || !standing.Closed || standing.Revision != 1 {
		t.Fatalf("rejected adoption changed durable fence: %+v err=%v", standing, err)
	}
	prepared, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{
		OperationId: "replacement-operation", Reason: "recovery-first replacement", EmergencyOverride: true, OverrideReason: "recover abandoned lifecycle fence",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Msg.GetStanding().GetRevision() != 2 || !prepared.Msg.GetStanding().GetAdmissionClosed() || prepared.Msg.GetStanding().GetInventoryComplete() {
		t.Fatalf("stale fence adoption standing = %+v", prepared.Msg.GetStanding())
	}
}

func TestLifecycleConnectFailedPrepareRetainsMatchingFence(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/lifecycle-failed-prepare.db")
	observeErr := true
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
		if observeErr {
			return Inventory{}, errors.New("startup recovery is not ready")
		}
		remaining := 0
		return Inventory{Remaining: &remaining}, nil
	}, "agent-manager", "agent-manager", "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "failed-operation", Reason: "startup"})); err == nil {
		t.Fatal("failed inventory unexpectedly prepared")
	}
	if _, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "replacement-operation", Reason: "retry"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("unrelated prepare adopted partial fence: %v", err)
	}
	status, err := service.Status(t.Context(), connect.NewRequest(&commonv1.LifecycleStatusRequest{OperationId: "failed-operation"}))
	if err != nil || !status.Msg.GetStanding().GetAdmissionClosed() || status.Msg.GetStanding().GetInventoryComplete() {
		t.Fatalf("partial fence is not discoverable: %+v %v", status, err)
	}
	fence := status.Msg.GetStanding()
	if _, err := service.Resume(t.Context(), connect.NewRequest(&commonv1.LifecycleResumeRequest{OperationId: fence.GetOperationId(), FenceToken: fence.GetFenceToken(), Revision: fence.GetRevision()})); err != nil {
		t.Fatal(err)
	}
	observeErr = false
	if _, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "replacement-operation", Reason: "retry"})); err != nil {
		t.Fatal(err)
	}
}

func TestLifecycleConnectResumeKeepsSuccessfulOpenWhenObservationFails(t *testing.T) {
	gateway, _ := openGate(t, t.TempDir()+"/lifecycle-resume-observation.db")
	observations := 0
	service, err := NewLifecycleService(gateway, func(context.Context) (Inventory, error) {
		observations++
		if observations > 1 {
			return Inventory{}, errors.New("physical executor inventory is incomplete")
		}
		remaining := 0
		return Inventory{Remaining: &remaining}, nil
	}, "agent-manager", "agent-manager", "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "resume-observation", Reason: "test"}))
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := service.Resume(t.Context(), connect.NewRequest(&commonv1.LifecycleResumeRequest{OperationId: "resume-observation", FenceToken: prepared.Msg.GetStanding().GetFenceToken(), Revision: prepared.Msg.GetStanding().GetRevision()}))
	if err != nil {
		t.Fatalf("resume returned error after durable reopen: %v", err)
	}
	if resumed.Msg.GetStanding().GetAdmissionClosed() || resumed.Msg.GetStanding().GetInventoryComplete() {
		t.Fatalf("resume falsely reported closed/complete standing: %+v", resumed.Msg.GetStanding())
	}
	state, err := gateway.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if state.Closed {
		t.Fatal("resume observation failure left admission closed")
	}
}

func TestLifecycleStandingRequiresSettledAdmission(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/standing-admission.db")
	release, err := gate.Admit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	zero := 0
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) { return Inventory{Remaining: &zero}, nil }, "agent-manager", "agent-manager", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := service.Prepare(t.Context(), connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "fixture-op", Reason: "fixture"}))
	if err != nil {
		t.Fatal(err)
	}
	s := prepared.Msg.GetStanding()
	if s.GetDrained() || s.GetAdmitting() != 1 {
		t.Fatalf("unsettled admission reported safe: %+v", s)
	}
	release()
	settled, err := service.Drain(t.Context(), connect.NewRequest(&commonv1.LifecycleDrainRequest{OperationId: "fixture-op", FenceToken: s.GetFenceToken(), Revision: s.GetRevision()}))
	if err != nil || !settled.Msg.GetStanding().GetDrained() {
		t.Fatalf("settled admission not drained: %+v %v", settled, err)
	}
}

func TestLifecycleStandingRefusesRevisionChangeDuringObservation(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/standing-race.db")
	state, err := gate.Enter(t.Context(), "fixture-owner", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	service, err := NewLifecycleService(gate, func(ctx context.Context) (Inventory, error) {
		if _, err := gate.Resume(ctx, "fixture-owner", state.Revision); err != nil {
			t.Fatal(err)
		}
		return Inventory{Remaining: &zero}, nil
	}, "agent-manager", "agent-manager", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Status(t.Context(), connect.NewRequest(&commonv1.LifecycleStatusRequest{Revision: state.Revision}))
	if connect.CodeOf(err) != connect.CodeAborted || result != nil {
		t.Fatalf("changed revision reported as old proof: %+v %v", result, err)
	}
}

func TestLifecycleStandingRefusesCallerRevision(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/standing-revision.db")
	state, err := gate.Enter(t.Context(), "fixture-owner", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	observed := false
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
		observed = true
		zero := 0
		return Inventory{Remaining: &zero}, nil
	}, "agent-manager", "agent-manager", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Status(t.Context(), connect.NewRequest(&commonv1.LifecycleStatusRequest{OperationId: "fixture-op", Revision: state.Revision + 1}))
	if connect.CodeOf(err) != connect.CodeAborted || result != nil || observed {
		t.Fatalf("caller-selected revision accepted: %+v %v observed=%t", result, err, observed)
	}
}

func TestLifecycleStandingStatusDiscoversDurableRevision(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/standing-discovery.db")
	state, err := gate.Enter(t.Context(), "fixture-owner", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) { return Inventory{Remaining: &zero}, nil }, "agent-manager", "agent-manager", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Status(t.Context(), connect.NewRequest(&commonv1.LifecycleStatusRequest{}))
	if err != nil || result.Msg.GetStanding().GetRevision() != state.Revision || !result.Msg.GetStanding().GetDrained() {
		t.Fatalf("current revision discovery failed: %+v %v", result, err)
	}
	zero = -1
	result, err = service.Status(t.Context(), connect.NewRequest(&commonv1.LifecycleStatusRequest{}))
	if err != nil || result.Msg.GetStanding().GetInventoryComplete() || result.Msg.GetStanding().GetDrained() {
		t.Fatalf("negative count became complete: %+v %v", result, err)
	}
}

func TestOperationCheckpointAndReleaseSurviveProcessRollover(t *testing.T) {
	path := t.TempDir() + "/operation.db"
	remaining := 1
	start := func(instance string) (*Gate, *LifecycleService) {
		t.Helper()
		gate, _ := openGate(t, path)
		service, err := NewLifecycleService(gate, func(context.Context) (Inventory, error) {
			return Inventory{Remaining: &remaining}, nil
		}, "agent-manager", "agent-manager", instance)
		if err != nil {
			t.Fatal(err)
		}
		return gate, service
	}
	ctx := t.Context()
	_, first := start("first")
	req := &commonv1.LifecyclePrepareRequest{OperationId: "reboot-1", Reason: "planned reboot"}
	prepared, err := first.Prepare(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	fence := prepared.Msg.GetStanding()
	if fence.GetDrained() || fence.GetFencePersistence() != commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE {
		t.Fatalf("prepare = %+v", fence)
	}
	gate, second := start("second")
	remaining = 0
	statusReq := &commonv1.LifecycleStatusRequest{OperationId: req.OperationId}
	status, err := second.Status(ctx, connect.NewRequest(statusReq))
	if err != nil || status.Msg.GetStanding().GetFenceToken() != fence.GetFenceToken() || status.Msg.GetStanding().GetDrained() {
		t.Fatalf("status invented or lost checkpoint: %+v %v", status, err)
	}
	drained, err := second.Drain(ctx, connect.NewRequest(&commonv1.LifecycleDrainRequest{OperationId: req.OperationId, FenceToken: fence.GetFenceToken(), Revision: fence.GetRevision()}))
	if err != nil || !drained.Msg.GetStanding().GetDrained() {
		t.Fatalf("drain failed: %+v %v", drained, err)
	}
	if _, err := gate.Resume(ctx, "operator", fence.GetRevision()); !errors.Is(err, ErrConflict) {
		t.Fatalf("operation-owned fence released without receipt: %v", err)
	}
	_, third := start("third")
	status, err = third.Status(ctx, connect.NewRequest(statusReq))
	if err != nil || !status.Msg.GetStanding().GetDrained() || status.Msg.GetStanding().GetFenceToken() != fence.GetFenceToken() {
		t.Fatalf("checkpoint not retained: %+v %v", status, err)
	}
	release := &commonv1.LifecycleResumeRequest{OperationId: req.OperationId, FenceToken: fence.GetFenceToken(), Revision: fence.GetRevision()}
	released, err := third.Resume(ctx, connect.NewRequest(release))
	if err != nil || released.Msg.GetStanding().GetAdmissionClosed() {
		t.Fatalf("release failed: %+v %v", released, err)
	}
	_, fourth := start("fourth")
	next, err := fourth.Prepare(ctx, connect.NewRequest(&commonv1.LifecyclePrepareRequest{OperationId: "reboot-2", Reason: "later reboot"}))
	if err != nil {
		t.Fatal(err)
	}
	retry, err := fourth.Resume(ctx, connect.NewRequest(release))
	if err != nil || retry.Msg.GetStanding().GetRevision() != released.Msg.GetStanding().GetRevision() {
		t.Fatalf("release retry failed: %+v %v", retry, err)
	}
	current, err := fourth.Status(ctx, connect.NewRequest(&commonv1.LifecycleStatusRequest{}))
	if err != nil || current.Msg.GetStanding().GetOperationId() != next.Msg.GetStanding().GetOperationId() || !current.Msg.GetStanding().GetAdmissionClosed() {
		t.Fatalf("release retry changed newer fence: %+v %v", current, err)
	}
}

func TestHostOperationAuthorityDoesNotCrossTCP(t *testing.T) {
	gate, _ := openGate(t, t.TempDir()+"/host.db")
	observe := func(context.Context) (Inventory, error) {
		zero := 0
		return Inventory{Remaining: &zero}, nil
	}
	host, err := NewHostLifecycleService(gate, observe, "registered-instance")
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := NewLifecycleService(gate, observe, "agent-manager", "agent-manager", "tcp-instance")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	req := &commonv1.LifecyclePrepareRequest{OperationId: "host-op", Reason: "planned reboot"}
	prepared, err := host.Prepare(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	fence := prepared.Msg.GetStanding()
	if !fence.GetDrained() || fence.GetProviderInstanceId() != "registered-instance" || fence.GetInstanceId() != "registered-instance" {
		t.Fatalf("host proof = %+v", fence)
	}
	_, err = tcp.Status(ctx, connect.NewRequest(&commonv1.LifecycleStatusRequest{OperationId: req.OperationId}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("TCP recovered host proof: %v", err)
	}
	_, err = tcp.Prepare(ctx, connect.NewRequest(&commonv1.LifecyclePrepareRequest{
		OperationId: "tcp-op", Reason: "replacement", EmergencyOverride: true, OverrideReason: "test",
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("TCP adopted host fence: %v", err)
	}
	release := &commonv1.LifecycleResumeRequest{OperationId: req.OperationId, FenceToken: fence.GetFenceToken(), Revision: fence.GetRevision()}
	if _, err := tcp.Resume(ctx, connect.NewRequest(release)); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("TCP released host fence: %v", err)
	}
	if _, err := host.Resume(ctx, connect.NewRequest(release)); err != nil {
		t.Fatal(err)
	}
}

func TestOperationReceiptFailureRollsBackGateTransition(t *testing.T) {
	gate, db := openGate(t, t.TempDir()+"/rollback.db")
	host, err := NewHostLifecycleService(gate, func(context.Context) (Inventory, error) {
		zero := 0
		return Inventory{Remaining: &zero}, nil
	}, "registered-instance")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER refuse_receipt BEFORE INSERT ON maintenance_operations BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
		t.Fatal(err)
	}
	req := &commonv1.LifecyclePrepareRequest{OperationId: "host-op", Reason: "planned reboot"}
	if _, err := host.Prepare(ctx, connect.NewRequest(req)); err == nil {
		t.Fatal("failed receipt write was reported as prepared")
	}
	state, err := gate.Status(ctx)
	if err != nil || state.Closed || state.Revision != 0 {
		t.Fatalf("receipt failure closed admission: %+v %v", state, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER refuse_receipt`); err != nil {
		t.Fatal(err)
	}
	prepared, err := host.Prepare(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	fence := prepared.Msg.GetStanding()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER refuse_release BEFORE UPDATE OF released_revision ON maintenance_operations BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
		t.Fatal(err)
	}
	_, err = host.Resume(ctx, connect.NewRequest(&commonv1.LifecycleResumeRequest{OperationId: fence.GetOperationId(), FenceToken: fence.GetFenceToken(), Revision: fence.GetRevision()}))
	if err == nil {
		t.Fatal("failed release receipt write was reported as open")
	}
	state, err = gate.Status(ctx)
	if err != nil || !state.Closed || state.Revision != fence.GetRevision() {
		t.Fatalf("receipt failure reopened admission: %+v %v", state, err)
	}
}
