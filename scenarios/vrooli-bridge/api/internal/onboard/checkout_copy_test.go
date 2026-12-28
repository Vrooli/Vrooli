package onboard

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTheCopyBecomesExactlyTheFilesAskedFor(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeShipFile(t, filepath.Join(from, "cmd", "main.go"), "one", 0o644)
	writeShipFile(t, filepath.Join(from, "run.sh"), "go", 0o755)
	writeShipFile(t, filepath.Join(from, "old", "deep", "gone.go"), "x", 0o644)
	require.NoError(t, os.Symlink("run.sh", filepath.Join(from, "link")))
	require.NoError(t, copyCheckout(t.Context(), from, to, []string{"cmd/main.go", "run.sh", "link", "old/deep/gone.go"}))

	// The next ship: one file has another content of the same length and date,
	// one is no longer executable, a folder is a file now, one was deleted.
	date := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(to, "cmd", "main.go"), date, date))
	writeShipFile(t, filepath.Join(from, "cmd", "main.go"), "two", 0o644)
	require.NoError(t, os.Chtimes(filepath.Join(from, "cmd", "main.go"), date, date))
	require.NoError(t, os.Chmod(filepath.Join(from, "run.sh"), 0o644))
	require.NoError(t, os.RemoveAll(filepath.Join(from, "old")))
	writeShipFile(t, filepath.Join(from, "old"), "a file now", 0o644)
	require.NoError(t, os.Remove(filepath.Join(from, "link")))
	writeShipFile(t, filepath.Join(from, "private.txt"), "not asked for", 0o644)
	files := []string{"cmd/main.go", "run.sh", "link", "old"}
	require.NoError(t, copyCheckout(t.Context(), from, to, files))

	want, _, err := digestFileEntries(from, files)
	require.NoError(t, err)
	got, _, err := digestFileEntries(to, files)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.NoFileExists(t, filepath.Join(to, "private.txt"))
	_, err = os.Lstat(filepath.Join(to, "link"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

// Writing only what changed is what keeps a further ship and its build short.
func TestAFileThatIsTheSameIsNotWrittenAgain(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeShipFile(t, filepath.Join(from, "a.go"), "same", 0o644)
	require.NoError(t, copyCheckout(t.Context(), from, to, []string{"a.go"}))
	before, err := os.Stat(filepath.Join(to, "a.go"))
	require.NoError(t, err)
	require.NoError(t, os.Chtimes(filepath.Join(from, "a.go"), time.Now(), time.Now().Add(time.Hour)))
	require.NoError(t, copyCheckout(t.Context(), from, to, []string{"a.go"}))
	after, err := os.Stat(filepath.Join(to, "a.go"))
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after))
	require.Equal(t, before.ModTime(), after.ModTime())
}

func TestTwoShipsNeverShareACopy(t *testing.T) {
	copies := checkoutCopies{dir: t.TempDir()}
	first, releaseFirst, err := copies.take()
	require.NoError(t, err)
	second, releaseSecond, err := copies.take()
	require.NoError(t, err)
	require.NotEqual(t, first, second)

	releaseSecond()
	require.NoDirExists(t, second, "one copy is enough when nothing else is sent")
	releaseFirst()
	releaseFirst() // twice does no harm
	again, _, err := copies.take()
	require.NoError(t, err)
	require.Equal(t, first, again, "the kept copy is used again")
}

// The fault this ends: somebody changed the checkout while it was sent, and the
// computer got programs that did not belong to its files.
func TestAChangeAfterTheSnapshotReachesNeitherFilesNorPrograms(t *testing.T) {
	repo := t.TempDir()
	writeShipFile(t, filepath.Join(repo, "main.go"), "before", 0o644)
	src := &gitWorkingTreeSource{repoDir: repo, copies: checkoutCopies{dir: t.TempDir()}, run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		switch {
		case args[0] == "rev-parse" && args[1] == "--show-toplevel":
			return []byte(repo), nil
		case args[0] == "ls-files" && args[len(args)-1] == "-c":
			return []byte("main.go\x00.vrooli/repo-contract.json\x00"), nil
		}
		return nil, nil
	}}
	contract, err := os.ReadFile("../../../../../.vrooli/repo-contract.json")
	require.NoError(t, err)
	writeShipFile(t, filepath.Join(repo, ".vrooli", "repo-contract.json"), string(contract), 0o644)
	snap, release, err := src.Snapshot(t.Context(), nil)
	require.NoError(t, err)
	defer release()

	writeShipFile(t, filepath.Join(repo, "main.go"), "after", 0o644)
	sent, err := os.ReadFile(filepath.Join(snap.RepoDir, "main.go"))
	require.NoError(t, err)
	require.Equal(t, "before", string(sent))
	digest, err := digestFiles(snap.RepoDir, snap.Files)
	require.NoError(t, err)
	require.Equal(t, snap.Digest, digest)
}
