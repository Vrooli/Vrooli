package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSourceDesktopAndRetainedSettings(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	t.Setenv("VROOLI_SCENARIO_DIR", root)
	t.Setenv("VROOLI_DESKTOP_MODE", "")
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "")
	config, err := Load()
	require.NoError(t, err)
	require.Equal(t, false, config["verification_require_lease"])
	require.Equal(t, 2.0, config["verification_local_slots"])
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	config, err = Load()
	require.NoError(t, err)
	require.Nil(t, config)

	// A deployment config belongs to the retained payload. Neither
	// desktop defaults nor a mutable checkout can repair a missing file.
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "fixture")
	_, err = Load()
	require.Error(t, err)
	dir := t.TempDir()
	schema, err := os.ReadFile(filepath.Join(root, ".vrooli/config.schema.json"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.schema.json"), schema, 0o600))
	_, err = loadRetained(dir)
	require.Error(t, err)
	file := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"settings":{"verification_require_lease":true}}`), 0o600))
	config, err = loadRetained(dir)
	require.NoError(t, err)
	require.Equal(t, true, config["verification_require_lease"])
	require.NoError(t, os.WriteFile(file, []byte(`{"settings":{"verification_local_slots":"1"}}`), 0o600))
	_, err = loadRetained(dir)
	require.Error(t, err)
}
