package onboard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGitWorkingTreeMaterializesExactRevisionInCleanWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for worktree materialization")
	}
	repo := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	writeFile(t, repo, "tracked.txt", "first\n")
	writeFile(t, repo, "sub/second.txt", "second\n")
	require.NoError(t, os.Symlink("tracked.txt", filepath.Join(repo, "link")))
	run("add", "-A")
	run("commit", "-qm", "first")
	first := run("rev-parse", "HEAD")

	writeFile(t, repo, "tracked.txt", "later\n")
	run("add", "-A")
	run("commit", "-qm", "later")

	source, ok := NewWorkingTreeSource(repo).(PinnedTreeSource)
	require.True(t, ok)
	dir, cleanup, err := source.Materialize(context.Background(), first)
	require.NoError(t, err)
	require.NotEqual(t, repo, dir)

	content, err := os.ReadFile(filepath.Join(dir, "tracked.txt"))
	require.NoError(t, err)
	require.Equal(t, "first\n", string(content))
	linkInfo, err := os.Lstat(filepath.Join(dir, "link"))
	require.NoError(t, err)
	require.NotZero(t, linkInfo.Mode()&os.ModeSymlink)

	mainContent, err := os.ReadFile(filepath.Join(repo, "tracked.txt"))
	require.NoError(t, err)
	require.Equal(t, "later\n", string(mainContent), "materialization must not mutate the control-plane checkout")

	cleanup()
	_, err = os.Stat(dir)
	require.True(t, os.IsNotExist(err))

	_, _, err = source.Materialize(context.Background(), "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef")
	require.ErrorContains(t, err, "not available in the control-plane checkout")
}
