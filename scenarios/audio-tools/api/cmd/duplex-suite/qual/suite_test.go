package qual

import (
	"context"
	"testing"
)

func TestSimulatedCallerSuiteAllScenariosPass(t *testing.T) {
	if testing.Short() {
		t.Skip("simulated caller suite runs real-time audio for ~35s")
	}
	report := RunSimulatedCallerSuite(context.Background())
	if report.Total != 19 {
		t.Fatalf("suite total = %d, want 19", report.Total)
	}
	if report.Failed != 0 {
		for _, sc := range report.Scenarios {
			for _, f := range sc.Failures {
				t.Errorf("%s: %s", sc.Name, f)
			}
		}
		t.Fatalf("suite passed %d/%d", report.Passed, report.Total)
	}
	if report.DirectComparison == nil {
		t.Fatal("suite did not produce a blind comparison")
	}
	if report.DirectComparison.LocalPassed == 0 || report.DirectComparison.HostedPassed == 0 {
		t.Fatalf("blind comparison empty: %+v", report.DirectComparison)
	}
}

func TestCanceledQualificationCannotPass(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report := RunSimulatedCallerSuite(ctx)
	if report.Failed == 0 || report.Passed > 0 || len(report.Scenarios) != 1 || report.Scenarios[0].Name != "incomplete-suite" {
		t.Fatal("missing failure record for canceled suite")
	}
}
