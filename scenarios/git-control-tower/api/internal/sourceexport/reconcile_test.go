package sourceexport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReconcileDestinationPlanRecognizesPartialAndCompleteApply(t *testing.T) {
	repo, source := t.TempDir(), t.TempDir()
	a := writeVerifiedSource(t, source, "a.go", []byte("a"), 0o644)
	b := writeVerifiedSource(t, source, "nested/b.go", []byte("b"), 0o600)
	plan, err := BuildDestinationPlan("repo-a/worktree-a", repo, "", source, []ExtractedFile{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	partial, err := ReconcileDestinationPlan(repo, plan)
	if err != nil {
		t.Fatal(err)
	}
	if partial.State != "unknown" || len(partial.Receipt.AppliedPaths) != 1 {
		t.Fatalf("partial result = %+v", partial)
	}
	if err := os.WriteFile(filepath.Join(repo, "nested", "b.go"), []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	complete, err := ReconcileDestinationPlan(repo, plan)
	if err != nil {
		t.Fatal(err)
	}
	if complete.State != "applied" || complete.Receipt.ManifestDigest == "" || len(complete.Receipt.AppliedPaths) != 2 {
		t.Fatalf("complete result = %+v", complete)
	}
	if err := os.WriteFile(filepath.Join(repo, "nested", "b.go"), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	drift, err := ReconcileDestinationPlan(repo, plan)
	if err == nil || drift.State != "unknown" {
		t.Fatalf("drift result = %+v, %v", drift, err)
	}
}
