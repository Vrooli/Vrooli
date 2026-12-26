package hostreboot

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	apilifecycle "github.com/vrooli/api-core/lifecycle"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"google.golang.org/protobuf/proto"
)

type hostOwnerRPC struct {
	commonconnect.UnimplementedLifecycleMaintenanceServiceHandler
	checkpoint *commonv1.LifecycleStanding
	drainCalls int
}

func (s *hostOwnerRPC) Prepare(_ context.Context, req *connect.Request[commonv1.LifecyclePrepareRequest]) (*connect.Response[commonv1.LifecyclePrepareResponse], error) {
	if req.Msg.GetEmergencyOverride() || req.Msg.GetOperationId() != s.checkpoint.GetOperationId() ||
		req.Msg.GetReason() != "coordinated host reboot on boot old-boot" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unexpected prepare request"))
	}
	return connect.NewResponse(&commonv1.LifecyclePrepareResponse{Standing: s.checkpoint}), nil
}

func (s *hostOwnerRPC) Drain(_ context.Context, req *connect.Request[commonv1.LifecycleDrainRequest]) (*connect.Response[commonv1.LifecycleDrainResponse], error) {
	s.drainCalls++
	if req.Msg.GetOperationId() != s.checkpoint.GetOperationId() || req.Msg.GetFenceToken() != s.checkpoint.GetFenceToken() ||
		req.Msg.GetRevision() != s.checkpoint.GetRevision() || req.Msg.GetTimeout().AsDuration() <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unexpected drain request"))
	}
	return connect.NewResponse(&commonv1.LifecycleDrainResponse{Standing: s.checkpoint}), nil
}

func (s *hostOwnerRPC) Status(_ context.Context, req *connect.Request[commonv1.LifecycleStatusRequest]) (*connect.Response[commonv1.LifecycleStatusResponse], error) {
	if req.Msg.GetOperationId() != s.checkpoint.GetOperationId() {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no exact operation"))
	}
	return connect.NewResponse(&commonv1.LifecycleStatusResponse{Standing: s.checkpoint}), nil
}

func (s *hostOwnerRPC) Resume(_ context.Context, req *connect.Request[commonv1.LifecycleResumeRequest]) (*connect.Response[commonv1.LifecycleResumeResponse], error) {
	if req.Msg.GetOperationId() != s.checkpoint.GetOperationId() || req.Msg.GetFenceToken() != s.checkpoint.GetFenceToken() ||
		req.Msg.GetRevision() != s.checkpoint.GetRevision() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unexpected release request"))
	}
	released := proto.CloneOf(s.checkpoint)
	released.AdmissionClosed = false
	released.Drained = false
	released.Revision++
	released.Phase = commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_OPEN
	s.checkpoint = released
	return connect.NewResponse(&commonv1.LifecycleResumeResponse{Standing: released}), nil
}

type localLifecycleTransport struct{ handler http.Handler }

func (l localLifecycleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	l.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func TestScenarioOwnerRequiresAndRevalidatesExactDurableReceipt(t *testing.T) {
	ctx := context.Background()
	intent := Intent{ID: "op", BootID: "old-boot"}
	rpc := &hostOwnerRPC{checkpoint: &commonv1.LifecycleStanding{
		Provider: "owner", Scenario: "owner", ProviderInstanceId: "instance", InstanceId: "instance",
		OperationId: "op", FenceToken: "exact-token", Revision: 1, Interlock: "owner-lock",
		FencePersistence: commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_PROCESS_LOCAL,
		AdmissionClosed:  true, Drained: true, InventoryComplete: true,
		Phase: commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_DRAINED,
	}}
	_, handler := commonconnect.NewLifecycleMaintenanceServiceHandler(rpc)
	client, err := apilifecycle.NewClient(&http.Client{Transport: localLifecycleTransport{handler}}, "http://owner")
	if err != nil {
		t.Fatal(err)
	}
	o := scenarioOwner{scenario: "owner", connect: func(context.Context) (scenarioEndpoint, error) {
		return scenarioEndpoint{instance: "instance", client: client, close: func() {}}, nil
	}}
	if err := o.check(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := o.prepare(ctx, intent); err == nil || rpc.drainCalls != 0 {
		t.Fatalf("process-local status qualified: prepare=%v drain=%d", err, rpc.drainCalls)
	}
	rpc.checkpoint.FencePersistence = commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE
	receipt, err := o.prepare(ctx, intent)
	if err != nil || rpc.drainCalls != 1 {
		t.Fatalf("durable checkpoint = %+v, %v, %d drains", receipt, err, rpc.drainCalls)
	}
	if err := o.verify(ctx, intent, receipt); err != nil {
		t.Fatal(err)
	}
	rpc.checkpoint.Revision++
	if err := o.verify(ctx, intent, receipt); err == nil {
		t.Fatal("accepted a replaced revision")
	}
	if err := o.release(ctx, intent, &receipt); err == nil {
		t.Fatal("released a replaced fence revision")
	}
	rpc.checkpoint.Revision--
	if err := o.release(ctx, intent, &receipt); err != nil {
		t.Fatal(err)
	}
	if err := o.release(ctx, intent, &receipt); err != nil {
		t.Fatalf("release retry = %v", err)
	}
	if err := o.release(ctx, Intent{ID: "missing"}, nil); err != nil {
		t.Fatalf("exact missing operation = %v", err)
	}
}
