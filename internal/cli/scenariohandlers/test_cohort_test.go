package scenariohandlers

import (
	"context"
	"errors"
	"testing"
)

func TestExperienceCohortThreeTargetsRequiresEveryCanonicalVerdictToPass(t *testing.T) {
	statuses := map[string]string{"brand-manager": "not_evaluated", "nutrition-planner": "fail", "web-console": "pass"}
	r := runExperienceCohort(context.Background(), []string{"brand-manager", "nutrition-planner", "web-console"}, func(_ context.Context, scenario string) (CohortRun, error) {
		return CohortRun{Status: statuses[scenario], RunID: "run-" + scenario, BuildID: "build-" + scenario, Evidence: []string{"evidence/" + scenario}}, nil
	})
	if r.SchemaVersion != 1 || r.Phase != "experience" || r.Status != "failed" || len(r.Runs) != 3 {
		t.Fatalf("receipt = %+v", r)
	}
	want := []string{"not_evaluated", "fail", "pass"}
	for i, status := range want {
		if r.Runs[i].Status != status {
			t.Fatalf("run[%d] status = %q, want %q", i, r.Runs[i].Status, status)
		}
		if r.Runs[i].RunID == "" || r.Runs[i].BuildID == "" || len(r.Runs[i].Evidence) == 0 {
			t.Fatalf("run[%d] missing provenance refs: %+v", i, r.Runs[i])
		}
	}
}

func TestExperienceCohortCancellationAndPartialFailureAreExplicit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r := runExperienceCohort(ctx, []string{"one", "two", "three"}, func(_ context.Context, scenario string) (CohortRun, error) {
		if scenario == "one" {
			cancel()
			return CohortRun{Status: "fail"}, errors.New("provider failed")
		}
		t.Fatal("cancelled cohort should not start later target")
		return CohortRun{}, nil
	})
	if r.Status != "cancelled" || len(r.Runs) != 3 || r.Runs[0].Status != "cancelled" || r.Runs[1].Status != "cancelled" || r.Runs[2].Status != "cancelled" {
		t.Fatalf("cancellation receipt = %+v", r)
	}
}

func TestParseCohortResponseDoesNotTreatNotEvaluatedAsPass(t *testing.T) {
	got, err := parseCohortResponse("demo", []byte(`{"success":true,"verdict":"NOT_EVALUATED","executionId":"run-1","metadata":{"buildId":"build-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "not_evaluated" || got.RunID != "run-1" || got.BuildID != "build-1" {
		t.Fatalf("parsed result = %+v", got)
	}
}

func TestParseCohortResponseSuppressesUnsafeBuildIdentity(t *testing.T) {
	got, err := parseCohortResponse("demo", []byte(`{"success":false,"verdict":"FAIL","metadata":{"buildId":"https://private.example/token=secret"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.BuildID != "" {
		t.Fatalf("unsafe build identity was retained: %q", got.BuildID)
	}
}
