package providers

import (
	"context"
	"encoding/json"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"strings"
	"testing"
	"time"
)

type residencyRunner struct {
	command  Command
	response string
}

func TestDecisionCommandCarriesGatewayLeaseReferenceToOwner(t *testing.T) {
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local"}
	command, err := adapter.ollayaExecutionCommand(ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_DECISION, Role: "decide.local.accurate",
		ResidencyLeaseID: "opaque", ResidencyLeaseOwner: "device-control", Timeout: 30 * time.Second,
	}, "decide.local.accurate", `{"state":"x","questions":{}}`, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(command.Args, " ")
	if !strings.Contains(joined, "--residency-lease-id opaque") || !strings.Contains(joined, "--residency-lease-owner device-control") {
		t.Fatalf("lease reference absent from owner decision command: %s", joined)
	}
}

func TestDecisionBatchCommandCarriesGatewayLeaseReferenceToOwner(t *testing.T) {
	runner := &residencyRunner{response: `{"results":[{"result":{"answers":{"q":{"type":"noul","noul":0.9}},"model":"laya","latency_ms":1}}]}`}
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local", Family: FamilyDecision, Runner: runner}
	_, err := adapter.ExecuteDecisionBatch(context.Background(), ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_DECISION, Role: "decide.local.accurate",
		ResidencyLeaseID: "opaque", ResidencyLeaseOwner: "device-control", Timeout: time.Second,
	}, `{"q":{"type":"noul"}}`, []json.RawMessage{json.RawMessage(`"state"`)})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(runner.command.Args, " ")
	if !strings.Contains(joined, "gateway decide-batch") || !strings.Contains(joined, "--residency-lease-id opaque") || !strings.Contains(joined, "--residency-lease-owner device-control") {
		t.Fatalf("lease reference absent from owner batch command: %s", joined)
	}
}

func (r *residencyRunner) Run(_ context.Context, command Command) (Result, error) {
	r.command = command
	return Result{Stdout: r.response}, nil
}

func TestAcquireResidencyLeaseUsesOwnerCommandAndCallerCannotSupplyIdentity(t *testing.T) {
	runner := &residencyRunner{response: `{"status":"acquired","lease_id":"opaque","resource_role":"decide.local.accurate","model":"laya","digest":"sha256:abc","expires_at_unix_ms":2000,"declared_vram_bytes":4096,"resident_before_acquire":false,"memory_observed":true,"ensure_resident_ms":1350,"observed_vram_bytes":3072}`}
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local", Runner: runner}
	lease, err := adapter.AcquireResidencyLease(context.Background(), "device-control", "decide.local.accurate", 2*time.Minute, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if lease.LeaseID != "opaque" || lease.Model != "laya" || lease.Digest != "sha256:abc" || lease.ResidentBeforeAcquire || !lease.MemoryObserved || lease.EnsureResidentMS != 1350 || lease.ObservedVRAMBytes != 3072 {
		t.Fatalf("lease=%+v", lease)
	}
	if !strings.Contains(runner.command.String(), "gateway lease-acquire") || strings.Contains(runner.command.Stdin, "digest") || strings.Contains(runner.command.Stdin, "vram") || !strings.Contains(runner.command.Stdin, `"owner":"device-control"`) {
		t.Fatalf("command=%s stdin=%s", runner.command.String(), runner.command.Stdin)
	}
}

func TestAcquireResidencyLeasePreservesTypedOwnerRefusal(t *testing.T) {
	runner := &residencyRunner{response: `{"status":"refused","reason":"broker_refused"}`}
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local", Runner: runner}
	lease, err := adapter.AcquireResidencyLease(context.Background(), "device-control", "decide.local.accurate", time.Minute, time.Second)
	if err == nil || lease.Reason != "broker_refused" {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
}

func TestRemoteProviderCannotOwnLocalResidencyLease(t *testing.T) {
	runner := &residencyRunner{}
	adapter := Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: runner}
	if _, err := adapter.AcquireResidencyLease(context.Background(), "device-control", "decide.local", time.Minute, time.Second); err == nil || len(runner.command.Args) != 0 {
		t.Fatalf("remote adapter acquired lease or invoked owner: command=%v err=%v", runner.command, err)
	}
}
