package policy

import (
	"encoding/json"
	"testing"
)

func TestViewportRepeatabilityIgnoresCaptureIdentityAndDetectsChangedConditions(t *testing.T) {
	load := func(proof string) Receipt {
		t.Helper()
		wire, err := json.Marshal([]byte(proof))
		if err != nil {
			t.Fatal(err)
		}
		receipt := testReceipt()
		receipt.Phases[2].Findings = nil
		document, err := parseFindingsArtifact([]byte(
			`{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","findings":[]},{"name":"performance","findings":[]},{"name":"experience","findings":[{"code":"visual_pixel_blank","stable_id":"afid:shared","severity":3,"evidence":[{"kind":"ui_health_runtime_capture.v1","payload":`+
				string(wire)+`}]}]}]}`), "web-console", "run-142")
		if err != nil {
			t.Fatal(err)
		}
		if !applyFindings(&receipt, document) {
			t.Fatal("known viewport evidence was rejected")
		}
		return receipt
	}

	desktop := load(`{"profile":"desktop","requestedWidth":1440,"requestedHeight":900,"observedWidth":1440,"observedHeight":900,"executionId":"first","screenshotSha256":"first-image"}`)
	repeated := load(`{"profile":"desktop","requestedWidth":1440,"requestedHeight":900,"observedWidth":1440,"observedHeight":900,"executionId":"second","screenshotSha256":"second-image"}`)
	if diffs := compareFindingReferences(findingReferences(desktop), findingReferences(repeated)); len(diffs) != 0 {
		t.Fatalf("equivalent viewport observations differ: %+v", diffs)
	}
	mobile := load(`{"profile":"mobile","requestedWidth":390,"requestedHeight":844,"observedWidth":390,"observedHeight":844}`)
	diffs := compareFindingReferences(findingReferences(desktop), findingReferences(mobile))
	if len(diffs) != 2 || diffs[0].Viewport.Profile != "desktop" || diffs[0].LeftCount != 1 ||
		diffs[1].Viewport.Profile != "mobile" || diffs[1].RightCount != 1 {
		t.Fatalf("desktop-to-mobile change disappeared behind the same finding ID: %+v", diffs)
	}
	resized := load(`{"profile":"desktop","requestedWidth":1440,"requestedHeight":900,"observedWidth":1366,"observedHeight":768}`)
	if diffs := compareFindingReferences(findingReferences(desktop), findingReferences(resized)); len(diffs) != 2 {
		t.Fatalf("observed viewport drift was lost: %+v", diffs)
	}
}

func TestInvalidViewportEvidenceMakesArtifactProjectionIncomplete(t *testing.T) {
	receipt := testReceipt()
	receipt.Phases[2].Findings = nil
	document, err := parseFindingsArtifact([]byte(`{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","findings":[]},{"name":"performance","findings":[]},{"name":"experience","findings":[{"code":"visual_pixel_blank","severity":4,"evidence":[{"kind":"ui_health_runtime_capture.v1","payload":"invalid"}]}]}]}`), "web-console", "run-142")
	if err != nil {
		t.Fatal(err)
	}
	if applyFindings(&receipt, document) {
		t.Fatal("malformed viewport provenance counted as complete")
	}
	findings := receipt.Phases[2].Findings
	if len(findings) != 1 || !findings[0].Critical || findings[0].Viewport != nil {
		t.Fatalf("malformed viewport must leave the underlying blocker intact: %+v", findings)
	}
}
