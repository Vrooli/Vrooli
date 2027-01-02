//go:build !windows

package exec

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnixExecutableResolutionRequiresExecutePermission(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "vrooli")
	require.NoError(t, os.WriteFile(binary, []byte("fixture"), 0o644))
	env := []string{"PATH=" + dir}
	for _, name := range []string{dir, binary, "vrooli"} {
		_, err := resolveExecutable(name, env)
		require.Error(t, err, "binary %q", name)
	}
	require.NoError(t, os.Chmod(binary, 0o755))
	resolved, err := resolveExecutable("vrooli", env)
	require.NoError(t, err)
	require.Equal(t, binary, resolved)
}
