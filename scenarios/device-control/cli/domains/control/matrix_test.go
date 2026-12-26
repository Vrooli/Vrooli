package control

import "testing"

func TestCapabilityMatrixProjectsLiveDeclarations(t *testing.T) {
	raw := []byte(`{"strategies":[
		{"id":"android-adb","executable_step_kinds":["tap","install"],"capabilities":{"screenshot":{"status":"available"},"media":{"status":"unavailable"}}},
		{"id":"google-cast","executable_step_kinds":["media-volume"],"capabilities":{"media":{"status":"available"},"property":{"status":"available"}}}]}`)
	matrix, err := capabilityMatrixAt(raw)
	if err != nil {
		t.Fatalf("capabilityMatrixAt: %v", err)
	}
	if len(matrix.Strategies) != 2 || matrix.Strategies[0] != "android-adb" || matrix.Strategies[1] != "google-cast" {
		t.Fatalf("strategies = %v", matrix.Strategies)
	}
	if got := matrix.Available["screenshot"]; len(got) != 1 || got[0] != "android-adb" {
		t.Fatalf("screenshot -> %v, want [android-adb]", got)
	}
	// Only an available capability counts: media is unavailable on android-adb.
	if got := matrix.Available["media"]; len(got) != 1 || got[0] != "google-cast" {
		t.Fatalf("media -> %v, want [google-cast]", got)
	}
	if got := matrix.StepKinds["tap"]; len(got) != 1 || got[0] != "android-adb" {
		t.Fatalf("tap -> %v", got)
	}
	for i := 1; i < len(matrix.Capabilities); i++ {
		if matrix.Capabilities[i-1] >= matrix.Capabilities[i] {
			t.Fatalf("available_capabilities not sorted: %v", matrix.Capabilities)
		}
	}
}
