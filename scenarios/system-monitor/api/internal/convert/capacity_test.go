package convert

import (
	"reflect"
	"testing"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestCapacityFindingToProtoPreservesAggregateWorkerPIDsOnWire(t *testing.T) {
	gpu := 1
	finding := engine.Finding{
		Class: "over_claim", OwnerID: "music", OwnerKind: "resource",
		ResourceKind: "vram", GPUIndex: &gpu, PID: 0, PIDs: []int{231, 587},
		ProcessName: "workers", ObservedBytes: 900, ClaimedBytes: 800,
		ClaimID: "claim-1", Severity: "warn", Message: "aggregate workers exceed claim",
	}
	got := CapacityFindingToProto(finding)
	wire, err := protojson.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded capacitypb.CapacityFinding
	if err := protojson.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.GetPids(), []int32{231, 587}) {
		t.Fatalf("wire worker PIDs = %v, want both workers; JSON=%s", decoded.GetPids(), wire)
	}
	if decoded.GetPid() != 0 || decoded.GpuIndex == nil || decoded.GetGpuIndex() != 1 {
		t.Fatalf("aggregate identity lost: pid=%d gpu=%v", decoded.GetPid(), decoded.GpuIndex)
	}
	if decoded.GetClaimId() != finding.ClaimID || decoded.GetObservedBytes() != 900 || decoded.GetClaimedBytes() != 800 {
		t.Fatalf("aggregate claim/amounts lost: %v", &decoded)
	}
	finding.PIDs[0] = 999
	if got.GetPids()[0] != 231 {
		t.Fatal("converted worker list must remain an independent snapshot")
	}
}

func TestCapacityFindingToProtoRetainsSingleAndLegacyProcessIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		pids []int
	}{
		{name: "single worker", pids: []int{991}},
		{name: "legacy singular only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CapacityFindingToProto(engine.Finding{PID: 991, PIDs: tc.pids, ProcessName: "worker"})
			if got.GetPid() != 991 || got.GetProcessName() != "worker" || got.GpuIndex != nil {
				t.Fatalf("single/legacy identity changed: %v", got)
			}
			if len(got.GetPids()) != len(tc.pids) || len(tc.pids) > 0 && got.GetPids()[0] != 991 {
				t.Fatalf("worker PIDs = %v, want %v", got.GetPids(), tc.pids)
			}
		})
	}
}

// An unread figure is -1 on the engine and must stay -1 on the wire: proto3
// omits zero, so a mapping that lost the sign would read as "uses nothing".
func TestCapacityConsumersToProtoKeepsUnreadFiguresOnTheWire(t *testing.T) {
	busy := engine.Consumer{
		Scope: "/vrooli/service-a", Kind: "scenario", Name: "service-a", Instance: "0123456789ab",
		Tasks: 40, MemoryBytes: 2048, CacheBytes: 512, SwapBytes: engine.Unread, CPUMillis: 1500,
		Claims: 1, Claimed: map[string]int64{"ram": 4096},
	}
	blind := engine.Consumer{Scope: "/other", Kind: "other", Name: "other", Tasks: engine.Unread, MemoryBytes: engine.Unread, CacheBytes: engine.Unread, SwapBytes: engine.Unread, CPUMillis: engine.Unread}
	out := capacityapp.ConsumersOutput{
		ObservedAt: "2026-12-10T10:00:00Z", WindowSeconds: 1.01, Sort: "memory", Units: 9, Claiming: 2,
		MostCPU: &busy, MostTasks: &busy, TotalMemory: 2048, TotalCPU: 1500, TotalTasks: 40,
		Consumers: []engine.Consumer{busy, blind},
	}
	wire, err := protojson.Marshal(CapacityConsumersToProto(out))
	if err != nil {
		t.Fatal(err)
	}
	var decoded capacitypb.GetCapacityConsumersResponse
	if err := protojson.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.GetSuccess() || decoded.GetUnits() != 9 || decoded.GetClaiming() != 2 || decoded.GetSort() != "memory" || decoded.GetObservedAt() != out.ObservedAt {
		t.Fatalf("summary altered: %s", wire)
	}
	if decoded.GetTotalMemoryBytes() != 2048 || decoded.GetTotalCpuMillis() != 1500 || decoded.GetTotalTasks() != 40 {
		t.Fatalf("totals altered: %s", wire)
	}
	if decoded.GetMostCpu().GetName() != "service-a" || decoded.GetMostTasks().GetName() != "service-a" {
		t.Fatalf("leaders altered: %s", wire)
	}
	rows := decoded.GetConsumers()
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].GetInstance() != "0123456789ab" || rows[0].GetSwapBytes() != -1 || rows[0].GetClaimed()["ram"] != 4096 || rows[0].GetClaims() != 1 {
		t.Fatalf("busy row altered: %v", rows[0])
	}
	unread := rows[1]
	if unread.GetTasks() != -1 || unread.GetMemoryBytes() != -1 || unread.GetCacheBytes() != -1 || unread.GetSwapBytes() != -1 || unread.GetCpuMillis() != -1 {
		t.Fatalf("unread figures must stay -1: %v", unread)
	}
}

func TestCapacityConsumersToProtoWithNoLeadersOrUnits(t *testing.T) {
	got := CapacityConsumersToProto(capacityapp.ConsumersOutput{})
	if got.GetMostCpu() != nil || got.GetMostTasks() != nil || got.GetConsumers() == nil || len(got.GetConsumers()) != 0 {
		t.Fatalf("empty view = %v, want no leaders and an empty list", got)
	}
}
