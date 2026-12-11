package process

import (
	"runtime"
	"testing"

	"workspace-sandbox/internal/types"
)

func TestInspectDisposableChildRequiresExactIdentityAndTreatsMissingGroupAsAbsent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("durable process-group inspection is Linux-only")
	}
	if got := InspectDisposableChild(types.DisposableScenarioChild{}); got != ChildGroupUnknown {
		t.Fatalf("incomplete identity state = %v, want unknown", got)
	}
	bootID, err := currentLinuxBootID()
	if err != nil || bootID == "" {
		t.Fatalf("read current boot ID: %q %v", bootID, err)
	}
	child := types.DisposableScenarioChild{PID: 2147483647, ProcessGroup: 2147483647, StartTicks: 1, BootID: bootID}
	if got := InspectDisposableChild(child); got != ChildGroupAbsent {
		t.Fatalf("unallocated process group state = %v, want absent", got)
	}
}
