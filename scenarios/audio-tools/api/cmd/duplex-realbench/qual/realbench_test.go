package qual

import "testing"

func TestInvalidResponderFailsBeforeContactingAnEngine(t *testing.T) {
	report := RunRealbench(t.Context(), RealbenchConfig{ResponderMode: "typo"})
	if report.Total != 1 || report.Failed != 1 || report.Passed != 0 || len(report.Scenarios) != 1 || len(report.Scenarios[0].Failures) == 0 {
		t.Fatalf("missing engine setup failure %+v", report)
	}
}
