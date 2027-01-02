package watch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPackagedCopyHasOnlyTheWatchersItCameWith(t *testing.T) {
	for name, folder := range map[string]string{"on its own": "watchers", "inside another app": "peers/compute-manager/watchers"} {
		t.Run(name, func(t *testing.T) {
			app := t.TempDir()
			b := &Builder{App: app, Source: t.TempDir(), Cache: t.TempDir()}
			require.False(t, b.Has("windows", "amd64"))
			_, err := b.Program(ctx, "windows", "amd64")
			require.ErrorIs(t, err, ErrNoProgram)

			path := filepath.Join(app, filepath.FromSlash(folder), "windows-amd64", "vrooli-compute-watcher.exe")
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			require.NoError(t, os.WriteFile(path, []byte("program"), 0o600))
			require.True(t, b.Has("windows", "amd64"))
			require.False(t, b.Has("linux", "amd64"))
			made, err := b.Program(ctx, "windows", "amd64")
			require.NoError(t, err)
			require.Equal(t, path, made.Path)
		})
	}
}
