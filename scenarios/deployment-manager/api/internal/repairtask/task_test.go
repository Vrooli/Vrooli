package repairtask

import (
	"strings"
	"testing"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestDraftIdentifiesFaultWithoutCopyingGuestData(t *testing.T) {
	walk := &ramp.JourneyResult{ScenarioName: "aquila", Platform: "linux", Walk: &ramp.WalkEvidence{ID: "walk-1", Shop: "website", Version: "1.2.3+test", CandidateSHA256: strings.Repeat("c", 64)}}
	step := ramp.JourneyStep{ID: "opens", Disposition: ramp.StepFailed, Decision: &ramp.WalkDecision{Verdict: "turned_back", Reason: "The app did not show the expected result."}, ObservedState: "private words", ExpectedState: "private input", Evidence: []ramp.EvidenceReference{
		{ID: "private frame", URI: "device-control://before?token=private", Redacted: true, Checksum: strings.Repeat("a", 64)},
		{ID: "private after", URI: "device-control://after", Redacted: true, Checksum: "sha256:" + strings.Repeat("b", 64)},
	}}
	task, err := draft(walk, step)
	if err != nil {
		t.Fatal(err)
	}
	if task.ScopePath != "scenarios/aquila" || strings.Contains(task.String(), "private") {
		t.Fatalf("unsafe draft %v", task)
	}
	for _, want := range []string{"version=1.2.3%2Btest", "shop=website", "walk-1", "opens", step.Decision.Reason, "Picture 1 SHA-256 " + strings.Repeat("a", 64), "Picture 2 SHA-256 " + strings.Repeat("b", 64)} {
		if !strings.Contains(task.Description, want) {
			t.Errorf("missing %q", want)
		}
	}
	again, err := draft(walk, step)
	if err != nil || again.Id != task.Id {
		t.Fatal("retry changed the task ID")
	}
	walk.Walk.ID = "walk-2"
	next, err := draft(walk, step)
	if err != nil || next.Id == task.Id {
		t.Fatal("different walk reused task ID")
	}
	walk.ScenarioName = "../unsafe"
	if _, err := draft(walk, step); err == nil {
		t.Fatal("accepted unsafe scope")
	}
	walk.ScenarioName = "aquila"
	step.Evidence[0].Redacted = false
	if _, err := draft(walk, step); err == nil {
		t.Fatal("accepted unredacted picture")
	}
}
