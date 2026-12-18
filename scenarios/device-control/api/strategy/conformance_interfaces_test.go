package strategy

import (
	"context"
	"testing"
)

type declaredOnlyStrategy struct{ declaration Declaration }

func (s declaredOnlyStrategy) ID() string { return "declared-only" }
func (s declaredOnlyStrategy) Describe(context.Context) (Declaration, error) {
	return s.declaration, nil
}

func TestVerifyRejectsAvailableCapabilitiesWithoutExecutionInterfaces(t *testing.T) {
	for _, capability := range []string{
		CapAppLifecycle,
		CapPermissions,
		CapSemanticTree,
		CapDeviceRestart,
		CapWirelessDebugging,
		CapWebViewAttach,
		CapScreenRecording,
		CapNativeRecording,
		CapRecordingAudio,
		CapControllerState,
		CapReverseTCP,
		CapDeviceLogs,
	} {
		t.Run(capability, func(t *testing.T) {
			strategy := declaredOnlyStrategy{declaration: Declaration{
				StrategyID: "declared-only", Status: StatusAvailable,
				Capabilities: map[string]Capability{capability: {Name: capability, Status: StatusAvailable}},
			}}
			report := Verify(context.Background(), strategy)
			if report.Status != StatusDegraded || len(report.Failed) == 0 {
				t.Fatalf("Verify accepted %q without its execution interface: %+v", capability, report)
			}
			if len(report.ExecutableStepKinds) != 0 {
				t.Fatalf("Verify advertised executable steps for a structurally degraded strategy: %+v", report.ExecutableStepKinds)
			}
		})
	}
}

func TestVerifyReportsUnavailableStepKinds(t *testing.T) {
	strategy := declaredOnlyStrategy{declaration: Declaration{
		StrategyID:   "declared-only",
		Status:       StatusAvailable,
		Capabilities: map[string]Capability{CapInput: {Name: CapInput, Status: StatusAvailable}},
	}}
	report := Verify(context.Background(), strategy)
	if report.UnavailableStepKinds["tap"] != "InputActuator" {
		t.Fatalf("UnavailableStepKinds[tap] = %q, want InputActuator: %+v", report.UnavailableStepKinds["tap"], report.UnavailableStepKinds)
	}
}

func TestExecutableStepKindsFailsClosedOnMissingExecutor(t *testing.T) {
	for _, capability := range []string{CapInput, CapClipboard, CapOrientation, CapNetworkControl} {
		t.Run(capability, func(t *testing.T) {
			declaration := Declaration{
				StrategyID: "declared-only", Status: StatusAvailable,
				Capabilities: map[string]Capability{
					capability: {Name: capability, Status: StatusAvailable},
				},
			}
			got := ExecutableStepKinds(declaredOnlyStrategy{declaration: declaration}, declaration)
			if len(got) != 0 {
				t.Fatalf("structurally unavailable adapter exposed agent routes: %v", got)
			}
		})
	}
}
