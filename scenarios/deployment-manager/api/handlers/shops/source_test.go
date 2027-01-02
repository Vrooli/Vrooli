package shops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceAtHeadIgnoresUncommittedEdits(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v %s", args[0], err, data)
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "-q")
	if _, err := sourceAtHead(root); err == nil {
		t.Fatal("empty checkout returned a commit")
	}
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--no-gpg-sign", "--allow-empty", "-m", "source")
	want := git("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(root, "work.txt"), []byte("not committed"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "work.txt")
	actual, err := sourceAtHead(root)
	if err != nil || actual != want {
		t.Fatalf("wanted %s, got %s (%v)", want, actual, err)
	}
}
