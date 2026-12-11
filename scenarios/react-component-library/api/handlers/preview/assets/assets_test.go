package assets

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// writeAxe installs a stand-in axe-core engine under a throwaway repository root.
func writeAxe(t *testing.T, contents string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "react-component-library", "ui", "node_modules", "axe-core")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "axe.min.js"), []byte(contents), 0o644))
	return root
}

func TestEveryEmbeddedAssetIsFingerprinted(t *testing.T) {
	entries, err := files.ReadDir(".")
	require.NoError(t, err)
	var embedded []string
	for _, entry := range entries {
		embedded = append(embedded, entry.Name())
	}
	fingerprinted := append([]string(nil), measuringAssets...)
	sort.Strings(embedded)
	sort.Strings(fingerprinted)
	require.Equal(t, embedded, fingerprinted, "every file the harness serves decides what a report measured; a new asset must join measuringAssets")
}

func TestTheSubjectMarkTheBundlerWritesIsTheOneTheChecksRead(t *testing.T) {
	require.Contains(t, Must("fixture-checks.js"), `export const OWNED_ATTRIBUTE = "data-rcl-owned";`)
	require.Contains(t, Must("fixture-checks.js"), `const OWNED_PROPS_REGISTRY = "__rclOwnedProps";`)
	for _, name := range []string{"owned-jsx-runtime.js", "owned-react.js"} {
		require.Contains(t, Must(name), `"data-rcl-owned": ""`, name)
		require.Contains(t, Must(name), "globalThis.__rclOwnedProps", name)
	}
}

func TestMeasurementDigestFollowsTheAxeEngine(t *testing.T) {
	none := MeasurementDigest(t.TempDir())
	first := MeasurementDigest(writeAxe(t, "axe 4.10.0"))
	second := MeasurementDigest(writeAxe(t, "axe 4.11.0"))
	require.Len(t, none, 64)
	require.NotEqual(t, none, first, "installing the engine changes what a story is measured with")
	require.NotEqual(t, first, second, "so does upgrading it")
	require.Equal(t, first, MeasurementDigest(writeAxe(t, "axe 4.10.0")), "the digest is a function of the content, not the location")
}

func TestAxeCoreUsesTheInstalledRCLDependencyAndFailsClosed(t *testing.T) {
	require.Equal(t, "window.axe = { version: 'test' };", AxeCore(writeAxe(t, "window.axe = { version: 'test' };")))
	require.Empty(t, AxeCore(t.TempDir()))
}

func TestMustServesEmbeddedAssets(t *testing.T) {
	require.Contains(t, Must("fixture-checks.js"), "rcl-fixture-checks/v2")
	require.Contains(t, Must("harness.css"), "rcl-preview-specimen")
	require.Panics(t, func() { Must("missing.js") })
}
