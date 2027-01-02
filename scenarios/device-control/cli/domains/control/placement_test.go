package control

import "testing"

func TestPlacementPlanAtProjectsCandidatesAndFilters(t *testing.T) {
	raw := []byte(`{"local_node":{"id":"local","os":"linux","substrates":["host-native"]},"host_tools":[{"name":"adb","source":"path","available":true},{"name":"ffmpeg","source":"missing","available":false}],"strategies":[
		{"id":"android-adb","status":"available","placement":{"status":"available","candidates":[{"node_id":"local","substrate":"host-native","transport":"local","evidence":"release-grade"}]}},
		{"id":"ios-simctl","status":"unavailable","placement":{"status":"unsupported","gap":"requires macOS toolchain host; no known machine offers the required substrate"}}]}`)

	plan, err := placementPlanAt(raw, "")
	if err != nil {
		t.Fatalf("placementPlanAt: %v", err)
	}
	if len(plan.Strategies) != 2 {
		t.Fatalf("rows = %d, want 2", len(plan.Strategies))
	}
	first := plan.Strategies[0]
	if first.Placement != "available" || len(first.Candidates) != 1 || first.Candidates[0] != "local/host-native/local/release-grade" {
		t.Fatalf("row0 = %+v, want an available local candidate", first)
	}
	if second := plan.Strategies[1]; second.Placement != "unsupported" || second.Gap == "" {
		t.Fatalf("row1 = %+v, want an unsupported verdict with a gap", second)
	}
	if plan.Local["os"] != "linux" {
		t.Fatalf("local node = %+v, want it carried through", plan.Local)
	}
	if len(plan.HostTools) != 2 || plan.HostTools[0]["name"] != "adb" || plan.HostTools[1]["source"] != "missing" {
		t.Fatalf("host tools = %+v, want the readiness carried through", plan.HostTools)
	}

	one, err := placementPlanAt(raw, "ios-simctl")
	if err != nil || len(one.Strategies) != 1 || one.Strategies[0].ID != "ios-simctl" {
		t.Fatalf("filtered plan = %+v, %v", one, err)
	}
	if _, err := placementPlanAt(raw, "does-not-exist"); err == nil {
		t.Fatal("an unknown id must fail rather than return an empty plan")
	}
}
