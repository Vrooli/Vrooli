package handlers

// DOC: docs/reference/api-endpoints.md#capacity

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	platformgo "github.com/vrooli/platform-go"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/convert"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
)

// CapacityHandler exposes the platform capacity ledger + policy levers as the
// system-monitor governance surface. Reads are advisory observability; the only
// mutation is policy (claim mutation flows through the broker, not here).
type CapacityHandler struct {
	bridge   comparisonBridge
	log      logx.Logger
	capacity CapacityProvider
}

// NewCapacityHandler creates a capacity handler.
func NewCapacityHandler(capacity CapacityProvider, log logx.Logger) *CapacityHandler {
	return &CapacityHandler{log: log, capacity: capacity}
}

// WithMachineAccess shares the same registry and authenticated transport as machine discovery.
func (h *CapacityHandler) WithMachineAccess(m *MetricsHandler) *CapacityHandler {
	h.bridge = m.bridge
	return h
}

// GetCapacityOverview handles the typed Connect-RPC capacity overview contract.
func (h *CapacityHandler) GetCapacityOverview(ctx context.Context, _ *connect.Request[capacitypb.GetCapacityOverviewRequest]) (*connect.Response[capacitypb.GetCapacityOverviewResponse], error) {
	overview, err := h.capacity.Overview(ctx)
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to read capacity overview", err))
	}

	return connect.NewResponse(&capacitypb.GetCapacityOverviewResponse{
		Success:          true,
		Gpus:             convert.GpuContentionsToProto(overview.GPUs),
		Claims:           convert.CapacityClaimsToProto(overview.Claims),
		SensingAvailable: overview.SensingAvailable,
		Warnings:         overview.Warnings,
	}), nil
}

// ListCapacityClaims handles the typed Connect-RPC capacity claim listing contract.
func (h *CapacityHandler) ListCapacityClaims(ctx context.Context, req *connect.Request[capacitypb.ListCapacityClaimsRequest]) (*connect.Response[capacitypb.ListCapacityClaimsResponse], error) {
	claims, err := h.capacity.ListClaims(ctx, req.Msg.GetOwnerId(), req.Msg.GetActiveOnly())
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to list capacity claims", err))
	}

	return connect.NewResponse(&capacitypb.ListCapacityClaimsResponse{
		Success: true,
		Claims:  convert.CapacityClaimsToProto(claims),
	}), nil
}

// ReconcileCapacity handles the typed Connect-RPC reconciliation contract.
func (h *CapacityHandler) ReconcileCapacity(ctx context.Context, _ *connect.Request[capacitypb.ReconcileCapacityRequest]) (*connect.Response[capacitypb.ReconcileCapacityResponse], error) {
	findings, err := h.capacity.Reconcile(ctx)
	if err != nil {
		return nil, connectError(apierrors.Unavailable("capacity reconciliation (host sensing)"))
	}

	return connect.NewResponse(&capacitypb.ReconcileCapacityResponse{
		Success:  true,
		Findings: convert.CapacityFindingsToProto(findings),
	}), nil
}

// maxUsageDays bounds the history a usage read may ask for: one year.
const maxUsageDays = 366

// GetCapacityUsage handles the typed Connect-RPC usage-record contract: each
// pool now, by hour of the week, the next 24 hours, and admission answers.
func (h *CapacityHandler) GetCapacityUsage(ctx context.Context, req *connect.Request[capacitypb.GetCapacityUsageRequest]) (*connect.Response[capacitypb.GetCapacityUsageResponse], error) {
	switch req.Msg.GetPool() {
	case "", "vram", "ram", "cpu":
	default:
		return nil, connectError(apierrors.Validation("pool", "must be vram, ram, cpu or empty"))
	}
	if days := req.Msg.GetDays(); days < 0 || days > maxUsageDays {
		return nil, connectError(apierrors.Validation("days", "must be 0 (all retained history) to 366"))
	}
	usage, err := h.capacity.Usage(ctx, req.Msg.GetPool(), int(req.Msg.GetDays()))
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to read capacity usage", err))
	}
	return connect.NewResponse(convert.CapacityUsageToProto(usage, req.Msg.IncludeRecent)), nil
}

// GetCapacityQueue handles the typed Connect-RPC deferred-queue contract.
func (h *CapacityHandler) GetCapacityQueue(ctx context.Context, _ *connect.Request[capacitypb.GetCapacityQueueRequest]) (*connect.Response[capacitypb.GetCapacityQueueResponse], error) {
	queue, err := h.capacity.Queue(ctx)
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to read the deferred-work queue", err))
	}
	return connect.NewResponse(convert.CapacityQueueToProto(queue)), nil
}

// GetCapacityFootprints handles the typed Connect-RPC sizing-evidence contract.
func (h *CapacityHandler) GetCapacityFootprints(ctx context.Context, req *connect.Request[capacitypb.GetCapacityFootprintsRequest]) (*connect.Response[capacitypb.GetCapacityFootprintsResponse], error) {
	views, err := h.capacity.Footprints(ctx, req.Msg.GetResource())
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to read capacity footprints", err))
	}
	return connect.NewResponse(convert.CapacityFootprintsToProto(views)), nil
}

// maxConsumersLimit bounds how many units one read may ask for.
const maxConsumersLimit = 1000

// GetCapacityConsumers handles the typed Connect-RPC contract for who is using
// the machine. The read measures CPU over a short window, so it takes about
// a second.
func (h *CapacityHandler) GetCapacityConsumers(ctx context.Context, req *connect.Request[capacitypb.GetCapacityConsumersRequest]) (*connect.Response[capacitypb.GetCapacityConsumersResponse], error) {
	switch req.Msg.GetSort() {
	case "", capacityapp.ConsumersByMemory, capacityapp.ConsumersByCPU, capacityapp.ConsumersByTasks:
	default:
		return nil, connectError(apierrors.Validation("sort", "must be memory, cpu, tasks or empty"))
	}
	if limit := req.Msg.GetLimit(); limit < 0 || limit > maxConsumersLimit {
		return nil, connectError(apierrors.Validation("limit", "must be 0 (all units) to 1000"))
	}
	if req.Msg.GetIncludeRankings() && req.Msg.GetLimit() == 0 {
		return nil, connectError(apierrors.Validation("limit", "additional rankings require a positive limit"))
	}
	consumers, err := h.capacity.Consumers(ctx, capacityapp.ConsumersRequest{Sort: req.Msg.GetSort(), Limit: int(req.Msg.GetLimit()), IncludeRankings: req.Msg.GetIncludeRankings()})
	if err != nil {
		if errors.Is(err, platformgo.ErrUnsupported) {
			return nil, connect.NewError(connect.CodeUnimplemented, errors.New("Who is using this machine is not available on this platform: host unit accounting requires Linux cgroup v2"))
		}
		return nil, connectError(apierrors.Internal("failed to read who is using the machine", err))
	}
	return connect.NewResponse(convert.CapacityConsumersToProto(consumers)), nil
}

// GetCapacityPolicy handles the typed Connect-RPC policy listing contract.
func (h *CapacityHandler) GetCapacityPolicy(ctx context.Context, _ *connect.Request[capacitypb.GetCapacityPolicyRequest]) (*connect.Response[capacitypb.GetCapacityPolicyResponse], error) {
	entries, err := h.capacity.Policy(ctx)
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to read capacity policy", err))
	}

	return connect.NewResponse(&capacitypb.GetCapacityPolicyResponse{
		Success: true,
		Levers:  convert.PolicyLeversToProto(entries),
	}), nil
}

// SetCapacityPolicy handles the typed Connect-RPC policy mutation contract.
func (h *CapacityHandler) SetCapacityPolicy(ctx context.Context, req *connect.Request[capacitypb.SetCapacityPolicyRequest]) (*connect.Response[capacitypb.SetCapacityPolicyResponse], error) {
	if req.Msg.GetKey() == "" {
		return nil, connectError(apierrors.Validation("key", "is required"))
	}

	entries, err := h.capacity.SetPolicy(ctx, req.Msg.GetKey(), req.Msg.GetValue())
	if err != nil {
		if errors.Is(err, engine.ErrInvalidClaim) {
			return nil, connectError(apierrors.Validation("value", err.Error()))
		}
		return nil, connectError(apierrors.Internal("failed to update capacity policy", err))
	}

	return connect.NewResponse(&capacitypb.SetCapacityPolicyResponse{
		Success: true,
		Levers:  convert.PolicyLeversToProto(entries),
	}), nil
}

func (h *CapacityHandler) CheckJobFit(ctx context.Context, req *connect.Request[capacitypb.CheckJobFitRequest]) (*connect.Response[capacitypb.CheckJobFitResponse], error) {
	input := req.Msg
	fit, err := h.capacity.CheckJobFit(ctx, capacityapp.JobDemand{
		DurationMinutes: input.DurationMinutes, CPUMillis: input.CpuMillis, MemoryMiB: input.MemoryMib, GPUMemoryMiB: input.GpuMemoryMib, GPUIndex: input.GpuIndex,
	})
	if err != nil {
		if errors.Is(err, engine.ErrInvalidClaim) {
			return nil, connectError(apierrors.Validation("demand", err.Error()))
		}
		return nil, connectError(apierrors.Internal("could not check job fit", err))
	}
	result := &capacitypb.CheckJobFitResponse{Demand: input, Fits: fit.Fits, ObservedAt: fit.ObservedAt.UTC().Format(time.RFC3339Nano)}
	result.ForecastWarning = fit.ForecastWarning
	for _, w := range fit.Windows {
		result.Windows = append(result.Windows, &capacitypb.JobWindow{Start: w.Start.Format(time.RFC3339), End: w.End.Format(time.RFC3339), Outlook: w.Outlook, LimitingPools: w.LimitingPools, MissingPools: w.MissingPools})
	}
	for _, part := range fit.Decisions {
		v := part.Verdict
		result.Decisions = append(result.Decisions, &capacitypb.JobPoolDecision{ResourceKind: part.ResourceKind, Verdict: v.Kind, Refusal: v.Refusal, Reason: v.Reason, Warnings: v.Warnings})
	}
	return connect.NewResponse(result), nil
}
