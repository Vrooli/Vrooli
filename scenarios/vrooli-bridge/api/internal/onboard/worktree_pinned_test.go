package onboard

import (
	"context"
	"errors"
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

	source, ok := NewWorkingTreeSource(repo, t.TempDir()).(PinnedTreeSource)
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
	_, _, err = source.Materialize(context.Background(), "-not-a-revision")
	require.ErrorContains(t, err, "must not start with '-'")
}

func TestGitWorkingTreeMaterializeFallsBackToRemoteRefspecFetch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for worktree materialization")
	}
	origin := t.TempDir()
	runGit := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
		return strings.TrimSpace(string(out))
	}
	runGit(origin, "init", "-q", "--bare")
	publisher := filepath.Join(t.TempDir(), "publisher")
	runGit(filepath.Dir(publisher), "clone", "-q", origin, publisher)
	runGit(publisher, "config", "user.email", "test@example.com")
	runGit(publisher, "config", "user.name", "Test")
	writeFile(t, publisher, "tracked.txt", "first\n")
	runGit(publisher, "add", "-A")
	runGit(publisher, "commit", "-qm", "first")
	runGit(publisher, "push", "-q", "origin", "HEAD")

	controlPlane := filepath.Join(t.TempDir(), "control-plane")
	runGit(filepath.Dir(controlPlane), "clone", "-q", origin, controlPlane)
	writeFile(t, publisher, "tracked.txt", "second\n")
	runGit(publisher, "add", "-A")
	runGit(publisher, "commit", "-qm", "second")
	second := runGit(publisher, "rev-parse", "HEAD")
	runGit(publisher, "push", "-q", "origin", "HEAD")

	source, ok := NewWorkingTreeSource(controlPlane, t.TempDir()).(PinnedTreeSource)
	require.True(t, ok)
	gitSource, ok := source.(*gitWorkingTreeSource)
	require.True(t, ok)
	original := gitSource.run
	gitSource.run = func(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
		if name == "git" && len(args) >= 5 && args[0] == "fetch" && args[len(args)-1] == second {
			return nil, errors.New("remote rejected fetch by arbitrary SHA")
		}
		return original(ctx, dir, name, args...)
	}
	dir, cleanup, err := source.Materialize(context.Background(), second)
	require.NoError(t, err)
	defer cleanup()
	content, err := os.ReadFile(filepath.Join(dir, "tracked.txt"))
	require.NoError(t, err)
	require.Equal(t, "second\n", string(content))
}

func TestGitWorkingTreeMaterializeFetchesCommitFromOrigin(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for worktree materialization")
	}
	origin := t.TempDir()
	runGit := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
		return strings.TrimSpace(string(out))
	}
	runGit(origin, "init", "-q", "--bare")
	publisher := filepath.Join(t.TempDir(), "publisher")
	runGit(filepath.Dir(publisher), "clone", "-q", origin, publisher)
	runGit(publisher, "config", "user.email", "test@example.com")
	runGit(publisher, "config", "user.name", "Test")
	writeFile(t, publisher, "tracked.txt", "first\n")
	runGit(publisher, "add", "-A")
	runGit(publisher, "commit", "-qm", "first")
	runGit(publisher, "push", "-q", "origin", "HEAD")

	controlPlane := filepath.Join(t.TempDir(), "control-plane")
	runGit(filepath.Dir(controlPlane), "clone", "-q", origin, controlPlane)
	writeFile(t, publisher, "tracked.txt", "second\n")
	runGit(publisher, "add", "-A")
	runGit(publisher, "commit", "-qm", "second")
	second := runGit(publisher, "rev-parse", "HEAD")
	runGit(publisher, "push", "-q", "origin", "HEAD")

	source, ok := NewWorkingTreeSource(controlPlane, t.TempDir()).(PinnedTreeSource)
	require.True(t, ok)
	dir, cleanup, err := source.Materialize(context.Background(), second)
	require.NoError(t, err)
	defer cleanup()
	content, err := os.ReadFile(filepath.Join(dir, "tracked.txt"))
	require.NoError(t, err)
	require.Equal(t, "second\n", string(content))
}
