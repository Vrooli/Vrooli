package lifecycle

import (
	"net"
	"net/http/httptest"
	"strconv"
	"testing"

	apilifecycle "github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/vrooli/internal/scenario"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

func TestProviderFenceResumeUsesReplacementPort(t *testing.T) {
	standing := &commonv1.LifecycleStanding{Provider: "source-ledger", Scenario: "source-ledger", ProviderInstanceId: "replacement", OperationId: "restart", FenceToken: "7", Revision: 7, Interlock: "scenario-lock-v1", AdmissionClosed: true, InventoryComplete: true, Drained: true, FencePersistence: commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE}
	oldService := &durableFenceService{standing: standing}
	_, oldHandler := commonconnect.NewLifecycleMaintenanceServiceHandler(oldService)
	oldServer := httptest.NewServer(oldHandler)
	defer oldServer.Close()
	replacement := &durableFenceService{standing: standing}
	_, handler := commonconnect.NewLifecycleMaintenanceServiceHandler(replacement)
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := apilifecycle.NewClient(oldServer.Client(), oldServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, portString, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portString)
	if err != nil {
		t.Fatal(err)
	}
	fence := &providerFence{client: client, scenario: "source-ledger", providerInstanceID: "prior", operationID: "restart", token: "7", revision: 7, interlock: "scenario-lock-v1", persistence: commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE, active: true}
	target := Result{
		AllocatedPorts: map[string]int{"control-api": port},
		Scenario: scenario.Scenario{Manifest: scenario.ServiceManifest{Ports: map[string]scenario.Port{
			"control-api": {EnvVar: "API_PORT"},
		}}},
	}
	if err := fence.resumeAtReplacement(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	if oldService.resumes.Load() != 0 || replacement.resumes.Load() != 1 || fence.active {
		t.Fatalf("old resumes=%d replacement resumes=%d active=%t", oldService.resumes.Load(), replacement.resumes.Load(), fence.active)
	}
}

func TestProviderFenceResumeRejectsMissingReplacementPort(t *testing.T) {
	fence := &providerFence{scenario: "source-ledger", active: true}
	if err := fence.resumeAtReplacement(t.Context(), Result{}); err == nil || !fence.active {
		t.Fatalf("error=%v active=%t", err, fence.active)
	}
}

func TestProviderFenceResumeRejectsConflictingReplacementPorts(t *testing.T) {
	fence := &providerFence{scenario: "source-ledger", active: true}
	target := Result{
		AllocatedPorts: map[string]int{"api": 12000, "API_PORT": 12001},
		Scenario: scenario.Scenario{Manifest: scenario.ServiceManifest{Ports: map[string]scenario.Port{
			"api": {EnvVar: "API_PORT"},
		}}},
	}
	if err := fence.resumeAtReplacement(t.Context(), target); err == nil || !fence.active {
		t.Fatalf("error=%v active=%t", err, fence.active)
	}
}
