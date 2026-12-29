package handlers

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	capacityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"google.golang.org/protobuf/proto"
)

type comparisonBridge interface {
	nodeReader
	CallScenario(context.Context, nodereach.ScenarioRequest) ([]byte, error)
}

// CheckRemoteJobFit sends only incremental demand. Bridge owns dispatch and
// authorization. A revoked or replaced node must never yield a usable result.
func (h *CapacityHandler) CheckRemoteJobFit(ctx context.Context, req *connect.Request[capacitypb.CheckRemoteJobFitRequest]) (*connect.Response[capacitypb.CheckJobFitResponse], error) {
	in := req.Msg
	id := in.NodeId
	if id == "" || id != strings.TrimSpace(id) || strings.ContainsAny(id, "/\\") || id == "." || id == ".." || in.Demand == nil || in.Binding == "" {
		return nil, connectError(apierrors.Validation("target", "select a registered machine and supply job requirements"))
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	unavailable := connectError(apierrors.Unavailable("remote capacity check"))
	if !currentTarget(ctx, h.bridge, id, in.Binding) {
		return nil, unavailable
	}
	// Drop any unknown future fields at the cross-machine boundary.
	demand := &capacitypb.CheckJobFitRequest{CpuMillis: in.Demand.CpuMillis, MemoryMib: in.Demand.MemoryMib, GpuIndex: in.Demand.GpuIndex, GpuMemoryMib: in.Demand.GpuMemoryMib, DurationMinutes: in.Demand.DurationMinutes}
	body, err := proto.Marshal(demand)
	if err != nil {
		return nil, unavailable
	}
	raw, err := h.bridge.CallScenario(ctx, nodereach.ScenarioRequest{
		NodeID: id, Scenario: "system-monitor", Procedure: capacityconnect.CapacityServiceCheckJobFitProcedure,
		Authorization: req.Header().Get("Authorization"), Body: body, Timeout: 8 * time.Second, MaxResponse: 128 << 10,
	})
	if err != nil {
		return nil, unavailable
	}
	out := new(capacitypb.CheckJobFitResponse)
	if proto.Unmarshal(raw, out) != nil || out.NodeId != "" || !proto.Equal(out.Demand, demand) || !completePreview(out) || !currentTarget(ctx, h.bridge, id, in.Binding) {
		return nil, unavailable
	}
	out.NodeId = id
	return connect.NewResponse(out), nil
}

// A partial reply cannot certify a multi-pool fit.
func completePreview(out *capacitypb.CheckJobFitResponse) bool {
	if _, err := time.Parse(time.RFC3339Nano, out.ObservedAt); err != nil {
		return false
	}
	pending := map[string]bool{"cpu": true, "ram": true}
	if out.Demand.GpuMemoryMib > 0 {
		pending["vram"] = true
	}
	for _, d := range out.Decisions {
		if !pending[d.GetResourceKind()] || d.GetVerdict() == "" || (out.Fits && (d.Verdict != "grant" || len(d.Warnings) > 0)) {
			return false
		}
		delete(pending, d.ResourceKind)
	}
	return len(pending) == 0
}
