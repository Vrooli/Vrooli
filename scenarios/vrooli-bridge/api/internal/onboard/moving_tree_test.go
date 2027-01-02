package onboard

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Files change all day on a computer where agents work. One that changes while
// it is packed must not break the ship: each file is read once, and that is
// what is sent. A file of /proc stands for it, whose size on disk is not the
// size of what a read of it gives.
func TestAFileThatGrowsWhileItIsPackedStillShips(t *testing.T) {
	want, err := os.ReadFile("/proc/version")
	if err != nil {
		t.Skip("needs /proc")
	}
	var buf bytes.Buffer
	_, err = writeTarStream(&buf, "/proc", []string{"version"})
	require.NoError(t, err)
	reader := tar.NewReader(&buf)
	_, err = reader.Next()
	require.NoError(t, err)
	got, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

// What is remembered as delivered is what was sent, not what was there when the
// files were listed. Otherwise the next ship takes it for somebody's work on
// that computer and says it was changed there.
func TestAFileChangedSinceItWasListedIsRememberedAsSent(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	file := filepath.Join(repo, "scenarios", "app", "main.ts")
	writeShipFile(t, file, "one", 0o644)
	d := &sshDriver{stream: localShellStream(home), shipRecords: memShipRecords{}}
	files := repoFiles(t, repo)
	_, listed, err := digestFileEntries(repo, files)
	require.NoError(t, err)
	writeShipFile(t, file, "one, rewritten", 0o644)
	_, err = d.SyncTree(context.Background(), SyncParams{
		Conn: Conn{Host: "node", Port: 22, User: "owner"}, Platform: NodePlatform{OS: "linux", Arch: "amd64"},
		RepoDir: repo, Files: files, Entries: listed,
	})
	require.NoError(t, err)
	writeShipFile(t, file, "two", 0o644)
	res := shipOnce(t, d, repo)
	require.Equal(t, 1, res.FilesTransferred)
	require.Empty(t, res.Replaced)
}
