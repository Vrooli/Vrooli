package handlers

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	capacityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	registry "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type previewBridge struct {
	node *registry.Node
	call func(nodereach.ScenarioRequest) ([]byte, error)
}

func (b previewBridge) GetNode(context.Context, string, time.Duration) (*registry.Node, error) {
	return b.node, nil
}
func (b previewBridge) CallScenario(_ context.Context, r nodereach.ScenarioRequest) ([]byte, error) {
	return b.call(r)
}

func TestRemoteJobFitBinding(t *testing.T) {
	for _, scenario := range []string{"allowed", "wrong machine", "stale", "relinked", "owner changed", "revoked", "unrelated scope", "no transport", "changed demand", "empty response"} {
		t.Run(scenario, func(t *testing.T) {
			node := &registry.Node{Id: "mini", RegistryRecordPresent: true, HeartbeatFresh: true, Dispatchable: true, EnrollmentGeneration: 2, OwnerRevision: 3, Scopes: []string{"system-monitor:read", "vrooli-bridge:read"}}
			demand := &capacitypb.CheckJobFitRequest{CpuMillis: 1000, MemoryMib: 8192}
			in := &capacitypb.CheckRemoteJobFitRequest{NodeId: node.Id, Binding: comparisonBinding(node), Demand: demand}
			send := true
			switch scenario {
			case "wrong machine":
				in.NodeId = "other"
				send = false
			case "stale":
				node.HeartbeatFresh = false
				send = false
			case "unrelated scope":
				node.Scopes = []string{"other:*", "vrooli-bridge:read"}
				send = false
			case "no transport":
				node.Scopes = []string{"system-monitor:read"}
				send = false
			}
			called := false
			h := &CapacityHandler{bridge: previewBridge{node: node, call: func(req nodereach.ScenarioRequest) ([]byte, error) {
				called = true
				got := new(capacitypb.CheckJobFitRequest)
				if req.NodeID != node.Id || req.Scenario != "system-monitor" || req.Procedure != capacityconnect.CapacityServiceCheckJobFitProcedure || proto.Unmarshal(req.Body, got) != nil || !proto.Equal(got, demand) {
					t.Fatal("wrong remote dispatch")
				}
				switch scenario {
				case "relinked":
					node.EnrollmentGeneration++
				case "owner changed":
					node.OwnerRevision++
				case "revoked":
					node.RevokedAt = timestamppb.Now()
				case "changed demand":
					got.MemoryMib++
				case "empty response":
					return nil, nil
				}
				return proto.Marshal(&capacitypb.CheckJobFitResponse{ObservedAt: "2026-12-14T20:00:00Z", Demand: got, Fits: true, Decisions: []*capacitypb.JobPoolDecision{{ResourceKind: "cpu", Verdict: "grant"}, {ResourceKind: "ram", Verdict: "grant"}}})
			}}}
			result, err := h.CheckRemoteJobFit(context.Background(), connect.NewRequest(in))
			if called != send {
				t.Fatalf("dispatch=%t want %t", called, send)
			}
			if scenario == "allowed" {
				if err != nil || result.Msg.NodeId != node.Id || !result.Msg.Fits {
					t.Fatalf("missing validated result: %v %v", result, err)
				}
			} else if err == nil || result != nil {
				t.Fatalf("unsafe comparison: %v", result)
			}
		})
	}
}

func TestVegaGrantSummary(t *testing.T) {
	for _, tc := range []struct {
		scopes []string
		want   string
	}{
		{[]string{"other:*", "vrooli-bridge:*"}, "none"},
		{[]string{"system-monitor:read"}, "none"},
		{[]string{"*:read", "other:write"}, "read"},
		{[]string{"*:read", "*:write"}, "operate"},
		{[]string{"*"}, "full"},
	} {
		if got, _ := grantSummary(tc.scopes); got != tc.want {
			t.Errorf("%v got %s want %s", tc.scopes, got, tc.want)
		}
	}
}
