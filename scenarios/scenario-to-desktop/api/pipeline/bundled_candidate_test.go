package pipeline

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateCheckoutUsesOnlyRequestedGitTree(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %s", args, data)
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "--quiet")
	file := filepath.Join(root, "app")
	if err := os.WriteFile(file, []byte("pinned"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "app")
	git("-c", "user.name=fixture", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "initial")
	hash := git("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("dirty"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "checkout")
	p := CandidateProject{RepoRoot: root}
	if err := p.Checkout(t.Context(), "HEAD", target); err == nil {
		t.Fatal("accepted a branch name")
	}
	if err := p.Checkout(t.Context(), hash, target); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(target, "app"))
	if err != nil || string(data) != "pinned" {
		t.Fatal("leaked working tree")
	}
}
