package inputfile

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenPreservesExplicitSymlinkInput(t *testing.T) {
	target := filepath.Join(t.TempDir(), "backup.json")
	require.NoError(t, os.WriteFile(target, []byte("{}"), 0600))
	link := filepath.Join(t.TempDir(), "backup-link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create a symbolic link: %v", err)
	}
	file, size, err := Open(link)
	require.NoError(t, err)
	t.Cleanup(func() { _ = file.Close() })
	require.EqualValues(t, 2, size)
	raw, err := io.ReadAll(file)
	require.NoError(t, err)
	require.Equal(t, "{}", string(raw))
}
