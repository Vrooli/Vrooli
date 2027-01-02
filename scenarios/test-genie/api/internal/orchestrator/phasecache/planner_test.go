package phasecache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"test-genie/internal/orchestrator/phases"

	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
)

func TestRecheckTypecheckPlannerCoverageAfterRecovery(t *testing.T) {
	store := New(t.TempDir())
	result := phases.ExecutionResult{
		Name:     "quality",
		Status:   "failed",
		Findings: []*architecturev1.ArchitectureFinding{{Code: "TYPECHECK_PLANNER_COVERAGE", Severity: architecturev1.FindingSeverity_FINDING_SEVERITY_ERROR}},
	}
	// A prior release persisted a failed plan lookup during a Unit Health outage.
	const key = "pc:prior-quality"
	data, err := json.Marshal(Entry{Key: key, RunID: "prior", Phase: result})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(store.root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(store.root, safeName(key)+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := store.Load(key); err != nil || hit {
		t.Fatalf("cached outage reused: hit=%v err=%v", hit, err)
	}
	if Reusable(result) {
		t.Fatal("an unavailable live plan cannot establish durable typecheck coverage")
	}
}
