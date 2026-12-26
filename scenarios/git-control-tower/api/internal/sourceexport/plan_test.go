package sourceexport

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildDestinationPlanClassifiesWithoutWriting(t *testing.T) {
	repo := t.TempDir()
	source := t.TempDir()
	content := []byte("source bytes")
	file := writeVerifiedSource(t, source, "api/main.go", content, 0o644)
	if err := os.MkdirAll(filepath.Join(repo, "packages"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildDestinationPlan("repo-1/worktree-1", repo, "packages/demo", source, []ExtractedFile{file})
	if err != nil {
		t.Fatal(err)
	}
	if plan.AddCount != 1 || plan.SameCount != 0 || plan.ConflictCount != 0 || plan.Files[0].Kind != ChangeAdd || plan.Files[0].Path != "packages/demo/api/main.go" {
		t.Fatalf("new destination plan = %+v", plan)
	}
	if _, err := os.Lstat(filepath.Join(repo, "packages", "demo")); !os.IsNotExist(err) {
		t.Fatalf("planning wrote to destination: %v", err)
	}

	target := filepath.Join(repo, "packages", "demo", "api", "main.go")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o644); err != nil {
		t.Fatal(err)
	}
	identical, err := BuildDestinationPlan("repo-1/worktree-1", repo, "packages/demo", source, []ExtractedFile{file})
	if err != nil {
		t.Fatal(err)
	}
	if identical.SameCount != 1 || identical.Files[0].Kind != ChangeIdentical {
		t.Fatalf("identical destination plan = %+v", identical)
	}
	if identical.Digest == plan.Digest {
		t.Fatal("plan digest did not bind the destination preimage")
	}

	if err := os.WriteFile(target, []byte("other bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflict, err := BuildDestinationPlan("repo-1/worktree-1", repo, "packages/demo", source, []ExtractedFile{file})
	if err != nil {
		t.Fatal(err)
	}
	if conflict.ConflictCount != 1 || conflict.Files[0].Kind != ChangeConflict || conflict.Files[0].PreimageSHA256 == "" {
		t.Fatalf("diverged destination plan = %+v", conflict)
	}
}

func TestBuildDestinationPlanRejectsSymlinkTraversal(t *testing.T) {
	repo := t.TempDir()
	source := t.TempDir()
	outside := t.TempDir()
	file := writeVerifiedSource(t, source, "api/main.go", []byte("source"), 0o644)
	if err := os.Symlink(outside, filepath.Join(repo, "packages")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := BuildDestinationPlan("repo-1/worktree-1", repo, "packages/demo", source, []ExtractedFile{file}); err == nil {
		t.Fatal("symlink traversal was accepted")
	}
}

func TestBuildDestinationPlanRejectsUnsafePrefix(t *testing.T) {
	repo := t.TempDir()
	source := t.TempDir()
	file := writeVerifiedSource(t, source, "main.go", []byte("source"), 0o644)
	if _, err := BuildDestinationPlan("repo-1/worktree-1", repo, "../outside", source, []ExtractedFile{file}); err == nil {
		t.Fatal("parent traversal prefix was accepted")
	}
}

func writeVerifiedSource(t *testing.T, root, relative string, content []byte, mode uint32) ExtractedFile {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, os.FileMode(mode)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, os.FileMode(mode)); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	return ExtractedFile{Path: relative, SHA256: hex.EncodeToString(sum[:]), Mode: mode, SizeBytes: int64(len(content))}
}
