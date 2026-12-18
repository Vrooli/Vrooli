package maintenance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const hostRebootAuthority = "host-reboot"

// LifecycleService implements the scenario-owned admission fence and executor
// inventory. The control plane reads this receipt without inspecting Run rows.
type LifecycleService struct {
	commonconnect.UnimplementedLifecycleMaintenanceServiceHandler
	gate                         *Gate
	observe                      func(context.Context) (Inventory, error)
	provider, scenario, instance string
	operations                   operationStore
	authority                    string
}

func NewLifecycleService(gate *Gate, observe func(context.Context) (Inventory, error), provider, scenario, instance string) (*LifecycleService, error) {
	if gate == nil || observe == nil {
		return nil, fmt.Errorf("lifecycle: gate and inventory observer are required")
	}
	if provider == "" || scenario == "" || instance == "" {
		return nil, fmt.Errorf("lifecycle: provider, scenario, and instance identity are required")
	}
	operations, ok := gate.store.(operationStore)
	if !ok {
		return nil, fmt.Errorf("lifecycle: durable operation store is required")
	}
	return &LifecycleService{authority: "control-plane", gate: gate, operations: operations, observe: observe, provider: provider, scenario: scenario, instance: instance}, nil
}

// NewHostLifecycleService is mounted exclusively on the control plane's
// verified root-peer transport. It does not share operation authority with TCP.
func NewHostLifecycleService(gate *Gate, observe func(context.Context) (Inventory, error), instance string) (*LifecycleService, error) {
	service, err := NewLifecycleService(gate, observe, "agent-manager", "agent-manager", instance)
	if err != nil {
		return nil, err
	}
	service.authority = hostRebootAuthority
	return service, nil
}

func (s *LifecycleService) Prepare(ctx context.Context, req *connect.Request[commonv1.LifecyclePrepareRequest]) (*connect.Response[commonv1.LifecyclePrepareResponse], error) {
	id, reason := req.Msg.GetOperationId(), req.Msg.GetReason()
	if strings.TrimSpace(id) == "" || len(id) > 256 || strings.TrimSpace(reason) == "" || len(reason) > 512 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("bounded operation_id and reason are required"))
	}
	if req.Msg.GetEmergencyOverride() && s.authority == hostRebootAuthority {
		return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("host checkpoint requires an exact ordinary drain"))
	}
	if req.Msg.GetEmergencyOverride() && strings.TrimSpace(req.Msg.GetOverrideReason()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("override_reason is required for emergency override"))
	}
	receipt, err := s.gate.prepareOperation(ctx, s.operations, id, reason, s.authority, req.Msg.GetEmergencyOverride())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	standing, err := s.observeOperation(ctx, receipt)
	if err != nil {
		// The exact operation already owns the durable fence. Status can
		// recover its receipt even when inventory is unavailable.
		return nil, err
	}
	if standing.GetDrained() {
		if err := s.operations.checkpointOperation(ctx, receipt); err != nil {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
	}
	return connect.NewResponse(&commonv1.LifecyclePrepareResponse{Standing: standing}), nil
}

func (s *LifecycleService) Status(ctx context.Context, req *connect.Request[commonv1.LifecycleStatusRequest]) (*connect.Response[commonv1.LifecycleStatusResponse], error) {
	v, receipt, err := s.gate.readOperation(ctx, s.operations, req.Msg.GetOperationId(), s.authority)
	revision := req.Msg.GetRevision()
	if revision != 0 {
		matches := revision == v.Revision
		if receipt.ID != "" {
			matches = revision == receipt.Revision || revision == receipt.ReleasedRevision
		}
		if !matches {
			return nil, connect.NewError(connect.CodeAborted, ErrConflict)
		}
	}
	if err != nil {
		code := connect.CodeAborted
		if errors.Is(err, errOperationNotFound) {
			code = connect.CodeNotFound
		}
		return nil, connect.NewError(code, err)
	}
	if receipt.ReleasedRevision != 0 {
		return connect.NewResponse(&commonv1.LifecycleStatusResponse{Standing: s.releasedStanding(receipt)}), nil
	}
	standing, err := s.standingFrom(ctx, v, receipt.ID, v.Revision)
	if err != nil {
		if receipt.ID == "" || connect.CodeOf(err) == connect.CodeAborted {
			return nil, err
		}
		// A partial prepare still has a real matching fence that the
		// authorized control plane must be able to release.
		after, current, verifyErr := s.gate.readOperation(ctx, s.operations, receipt.ID, s.authority)
		if verifyErr != nil || !after.Closed || current.Revision != receipt.Revision || current.Token != receipt.Token || current.ReleasedRevision != 0 {
			return nil, connect.NewError(connect.CodeAborted, ErrConflict)
		}
		standing = s.unknownStanding(receipt.ID, receipt.Token, receipt.Revision, true)
		standing.Admitting = int32(after.Admitting)
	}
	if receipt.ID != "" {
		standing.FenceToken = receipt.Token
		standing.FencePersistence = commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE
		// Status can confirm a checkpoint, but only Prepare or Drain can
		// record one. A fresh inventory still has to agree.
		if standing.GetDrained() && !receipt.Checkpointed {
			standing.Drained = false
			standing.Phase = commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_CLOSING
		}
	}
	return connect.NewResponse(&commonv1.LifecycleStatusResponse{Standing: standing}), nil
}

func (s *LifecycleService) Drain(ctx context.Context, req *connect.Request[commonv1.LifecycleDrainRequest]) (*connect.Response[commonv1.LifecycleDrainResponse], error) {
	if s.authority == hostRebootAuthority && (req.Msg.GetQuiesceComponents() || len(req.Msg.GetComponentExits()) != 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("host checkpoint uses owner-observed executor evidence"))
	}
	id, token, revision := req.Msg.GetOperationId(), req.Msg.GetFenceToken(), req.Msg.GetRevision()
	if err := validateOperationTuple(id, token, revision); err != nil {
		return nil, err
	}
	_, receipt, err := s.gate.readOperation(ctx, s.operations, id, s.authority)
	if err != nil || receipt.Token != token || receipt.Revision != revision || receipt.ReleasedRevision != 0 {
		return nil, connect.NewError(connect.CodeAborted, ErrConflict)
	}
	timeout := 120 * time.Second
	if req.Msg.GetTimeout() != nil && req.Msg.GetTimeout().AsDuration() > 0 {
		timeout = req.Msg.GetTimeout().AsDuration()
	}
	drainCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	standing, err := s.gate.Wait(drainCtx, s.gateRemaining, time.Second)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	converted, err := s.standingFrom(drainCtx, standing, id, revision)
	if err != nil {
		return nil, err
	}
	converted.FenceToken = receipt.Token
	converted.FencePersistence = commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE
	if converted.GetDrained() {
		if err := s.operations.checkpointOperation(drainCtx, receipt); err != nil {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
	}
	return connect.NewResponse(&commonv1.LifecycleDrainResponse{Standing: converted}), nil
}

func (s *LifecycleService) Resume(ctx context.Context, req *connect.Request[commonv1.LifecycleResumeRequest]) (*connect.Response[commonv1.LifecycleResumeResponse], error) {
	id, token, revision := req.Msg.GetOperationId(), req.Msg.GetFenceToken(), req.Msg.GetRevision()
	if err := validateOperationTuple(id, token, revision); err != nil {
		return nil, err
	}
	receipt, err := s.gate.releaseOperation(ctx, s.operations, id, token, s.authority, revision)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewResponse(&commonv1.LifecycleResumeResponse{Standing: s.releasedStanding(receipt)}), nil
}

func validateOperationTuple(id, token string, revision int64) error {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(token) == "" || revision <= 0 {
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation_id, fence_token and revision are required"))
	}
	return nil
}

func (s *LifecycleService) observeOperation(ctx context.Context, receipt operationReceipt) (*commonv1.LifecycleStanding, error) {
	v, err := s.gate.Status(ctx)
	if err != nil {
		return nil, err
	}
	standing, err := s.standingFrom(ctx, v, receipt.ID, receipt.Revision)
	if err != nil {
		return nil, err
	}
	standing.FenceToken = receipt.Token
	standing.FencePersistence = commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE
	return standing, nil
}

func (s *LifecycleService) releasedStanding(receipt operationReceipt) *commonv1.LifecycleStanding {
	return s.unknownStanding(receipt.ID, receipt.Token, receipt.ReleasedRevision, false)
}

func (s *LifecycleService) unknownStanding(operation, token string, revision int64, closed bool) *commonv1.LifecycleStanding {
	phase := commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_OPEN
	if closed {
		phase = commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_CLOSING
	}
	return &commonv1.LifecycleStanding{
		Provider: s.provider, ProviderInstanceId: s.instance, Scenario: s.scenario, InstanceId: s.instance,
		OperationId: operation, FenceToken: token, Revision: revision, Phase: phase, AdmissionClosed: closed,
		Remaining: -1, ObservedAt: timestamppb.Now(), Interlock: ScenarioLockV1,
		FencePersistence: commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE,
		Blockers: []*commonv1.LifecycleBlocker{{
			Code: "INVENTORY_INCOMPLETE", Message: "current executor inventory is unverified",
			Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN,
		}},
	}
}

func (s *LifecycleService) gateRemaining(ctx context.Context) (int, error) {
	inv, err := s.observe(ctx)
	if err != nil || inv.Remaining == nil {
		if err == nil {
			err = fmt.Errorf("inventory is incomplete")
		}
		return -1, err
	}
	return *inv.Remaining, nil
}

func (s *LifecycleService) standingFrom(ctx context.Context, v Standing, operation string, revision int64) (*commonv1.LifecycleStanding, error) {
	// The supplied revision identifies the durable fence, never a caller-selected
	// proof label. Bracket inventory with the shared gate just as HTTP status does.
	if revision != v.Revision {
		return nil, connect.NewError(connect.CodeAborted, ErrConflict)
	}
	inv, err := s.observe(ctx)
	if err != nil {
		return nil, err
	}
	after, err := s.gate.Status(ctx)
	if err != nil {
		return nil, err
	}
	if after.Revision != v.Revision || after.Closed != v.Closed {
		return nil, connect.NewError(connect.CodeAborted, ErrConflict)
	}
	admissionsSettled := v.Admitting == 0 && after.Admitting == 0
	v = after
	complete := inv.Remaining != nil && *inv.Remaining >= 0 && len(inv.Unknown) == 0
	remaining := int32(-1)
	if inv.Remaining != nil {
		remaining = int32(*inv.Remaining)
	}
	phase := commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_OPEN
	if v.Closed {
		phase = commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_CLOSING
	}
	if v.Closed && admissionsSettled && complete && remaining == 0 && len(inv.Work) == 0 && len(inv.Executors) == 0 {
		phase = commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_DRAINED
	}
	standing := &commonv1.LifecycleStanding{Provider: s.provider, ProviderInstanceId: s.instance, Scenario: s.scenario, InstanceId: s.instance, OperationId: operation, FenceToken: fmt.Sprintf("%d", revision), Revision: revision, Phase: phase, AdmissionClosed: v.Closed, Admitting: int32(v.Admitting), Remaining: remaining, InventoryComplete: complete, Drained: phase == commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_DRAINED, ObservedAt: timestamppb.Now(), Interlock: ScenarioLockV1}
	for _, w := range inv.Work {
		standing.Work = append(standing.Work, &commonv1.LifecycleWorkItem{Id: w.ID, Kind: w.Kind, Status: w.Status})
	}
	if !complete {
		standing.Blockers = append(standing.Blockers, &commonv1.LifecycleBlocker{Code: "INVENTORY_INCOMPLETE", Message: "durable or physical executor inventory is incomplete", Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN})
	}
	return standing, nil
}

var _ commonconnect.LifecycleMaintenanceServiceHandler = (*LifecycleService)(nil)
