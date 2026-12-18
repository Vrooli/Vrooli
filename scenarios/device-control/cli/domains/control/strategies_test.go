package control

import "testing"

func TestCompactStrategiesSummarizesProbes(t *testing.T) {
	raw := []byte(`{"strategies":[{"id":"android-adb","status":"available","substrates":["host-native"],"placement":{"status":"available"},"executable_step_kinds":["tap","install"],"unavailable_step_kinds":{"observe":"screenshot"},"capabilities":{"screenshot":{"status":"available"},"media":{"status":"unavailable"}}}]}`)
	out, err := compactStrategiesAt(raw)
	if err != nil {
		t.Fatalf("compactStrategiesAt: %v", err)
	}
	rows, ok := out["strategies"].([]strategyRow)
	if !ok || len(rows) != 1 {
		t.Fatalf("rows = %#v, want one strategy row", out["strategies"])
	}
	row := rows[0]
	if row.ID != "android-adb" || row.Placement != "available" {
		t.Fatalf("row identity/placement = %+v", row)
	}
	if row.ExecutableSteps != 2 || row.UnavailableSteps != 1 {
		t.Fatalf("row step counts = %d/%d, want 2/1", row.ExecutableSteps, row.UnavailableSteps)
	}
	if len(row.Available) != 1 || row.Available[0] != "screenshot" {
		t.Fatalf("available = %v, want [screenshot] (only available counts)", row.Available)
	}
}
