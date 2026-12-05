package exec

import "testing"

func TestCurrentDisposableLaunchContractNamesEveryMissingBoundary(t *testing.T) {
	contract := CurrentDisposableLaunchContract()
	if contract.Supported || contract.ErrorCode != "DISPOSABLE_SCENARIO_LAUNCH_UNAVAILABLE" {
		t.Fatalf("unexpected disposable admission contract: %+v", contract)
	}
	want := []string{
		"instance_state_and_build_output_roots",
		"total_retained_output_limit",
		"loopback_only_egress",
		"durable_child_incarnation_and_reaper",
	}
	if len(contract.Missing) != len(want) {
		t.Fatalf("missing capability list = %+v, want %v", contract.Missing, want)
	}
	for i, capability := range want {
		if contract.Missing[i].Capability != capability || contract.Missing[i].Reason == "" {
			t.Fatalf("capability[%d] = %+v, want %q with an owner explanation", i, contract.Missing[i], capability)
		}
	}
}
