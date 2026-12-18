package lifecycle

import (
	"errors"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

func TestColdStartInheritedAdmission(t *testing.T) {
	for _, name := range []string{"failed", "abandoned", "already-open", "already-running", "unrelated", "different-variant", "successful-start", "incomplete", "work", "quiescing", "unlinked", "process-local", "link-failed"} {
		t.Run(name, func(t *testing.T) {
			prior := &scenarioruntime.StartOperation{OperationID: "prior", FenceOperationID: "restart-1", Scenario: "device-control", Variant: "convergence", Operation: lifecycleOperationRestart, Status: scenarioruntime.StartOperationStatusFailed}
			standing := &commonv1.LifecycleStanding{Provider: prior.Scenario, Scenario: prior.Scenario, ProviderInstanceId: "replacement", OperationId: prior.FenceOperationID, FenceToken: "private", Revision: 7, Interlock: "dc-owner", AdmissionClosed: true, InventoryComplete: true, Drained: true, FencePersistence: commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE}
			var wantErr, wantResume bool
			switch name {
			case "failed":
				wantResume = true
			case "abandoned":
				prior.Status = scenarioruntime.StartOperationStatusAbandoned
				wantResume = true
			case "already-open":
				standing.AdmissionClosed = false
				standing.OperationId = ""
				standing.FenceToken = ""
			case "different-variant":
				prior.Variant = "live"
			case "successful-start":
				prior.Status = scenarioruntime.StartOperationStatusSucceeded
			case "unrelated":
				standing.OperationId = "user-maintenance"
				wantErr = true
			case "unlinked":
				prior.FenceOperationID = ""
			case "incomplete":
				standing.InventoryComplete = false
				wantErr = true
			case "work":
				standing.Admitting = 1
				wantErr = true
			case "quiescing":
				standing.QuiescencePending = true
				wantErr = true
			case "process-local":
				standing.FencePersistence = commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_PROCESS_LOCAL
				wantErr = true
			case "link-failed":
				wantErr = true
			}
			service := &durableFenceService{standing: standing}
			_, handler := commonconnect.NewLifecycleMaintenanceServiceHandler(service)
			server := httptest.NewServer(handler)
			defer server.Close()
			target := Result{AlreadyRunning: name == "already-running", AllocatedPorts: map[string]int{"api": server.Listener.Addr().(*net.TCPAddr).Port},
				Scenario: scenario.Scenario{Slug: "device-control", Variant: "convergence", Manifest: scenario.ServiceManifest{Ports: map[string]scenario.Port{"api": {EnvVar: "API_PORT"}}}}}
			var linked string
			err := recoverColdAdmission(t.Context(), target, prior, func(operation string) error {
				if name == "link-failed" {
					return errors.New("could not record ownership")
				}
				linked = operation
				return nil
			})
			if (err != nil) != wantErr || wantResume != (service.resumes.Load() == 1) || wantResume != (linked == "restart-1") {
				t.Fatalf("linked=%q resume count=%d error=%v", linked, service.resumes.Load(), err)
			}
		})
	}
}
