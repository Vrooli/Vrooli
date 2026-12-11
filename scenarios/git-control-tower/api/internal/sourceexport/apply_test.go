package sourceexport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApplyDestinationPlanRequiresConfirmationAndWritesWithoutReplacement(t *testing.T) {
	repo, source := t.TempDir(), t.TempDir()
	content := []byte("scenario source")
	file := writeVerifiedSource(t, source, "api/main.go", content, 0o644)
	plan, err := BuildDestinationPlan("repo-17/worktree-2", repo, "scenarios/demo", source, []ExtractedFile{file})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	refused, err := ApplyDestinationPlan(repo, source, []ExtractedFile{file}, plan, func(identity, digest string) error {
		called = true
		if identity != plan.TargetIdentity || digest != plan.Digest {
			t.Fatalf("confirmation binding = %q %q", identity, digest)
		}
		return os.ErrPermission
	})
	if err == nil || !called || len(refused.AppliedPaths) != 0 {
		t.Fatalf("refused apply = %+v, %v, called=%v", refused, err, called)
	}
	if _, err := os.Lstat(filepath.Join(repo, "scenarios")); !os.IsNotExist(err) {
		t.Fatalf("refused apply changed destination: %v", err)
	}
	receipt, err := ApplyDestinationPlan(repo, source, []ExtractedFile{file}, plan, func(identity, digest string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.AppliedPaths) != 1 || receipt.ManifestDigest == "" || receipt.ReadBackAt.IsZero() {
		t.Fatalf("apply receipt = %+v", receipt)
	}
	path := filepath.Join(repo, "scenarios", "demo", "api", "main.go")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(content) {
		t.Fatalf("read applied file = %q, %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil || uint32(info.Mode().Perm()) != file.Mode {
		t.Fatalf("applied mode = %v, %v", info, err)
	}
	// Replaying the same confirmed plan is idempotent after exact read-back.
	replay, err := ApplyDestinationPlan(repo, source, []ExtractedFile{file}, plan, func(identity, digest string) error { return nil })
	if err != nil || len(replay.AppliedPaths) != 0 {
		t.Fatalf("idempotent replay = %+v, %v", replay, err)
	}
}

func TestApplyDestinationPlanRejectsStaleDestinationBeforeConfirmation(t *testing.T) {
	repo, source := t.TempDir(), t.TempDir()
	file := writeVerifiedSource(t, source, "main.go", []byte("source"), 0o644)
	plan, err := BuildDestinationPlan("repo-1/worktree-1", repo, "", source, []ExtractedFile{file})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("racer"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	if _, err := ApplyDestinationPlan(repo, source, []ExtractedFile{file}, plan, func(string, string) error { called = true; return nil }); err == nil || called {
		t.Fatalf("stale apply err=%v confirmation-called=%v", err, called)
	}
	got, _ := os.ReadFile(filepath.Join(repo, "main.go"))
	if string(got) != "racer" {
		t.Fatalf("competing destination was replaced: %q", got)
	}
}
