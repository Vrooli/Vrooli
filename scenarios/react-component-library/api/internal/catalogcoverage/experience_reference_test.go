package catalogcoverage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExperienceAssetIDResolvesLatestPublishedVersionAtReadTime(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "library", "components", "Widget", "component.json")
	experience := filepath.Join(root, "experience", "components", "widget.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(manifest), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(experience), 0o755))
	require.NoError(t, os.WriteFile(manifest, []byte(`{"libraryId":"react-component-library:Widget","latest":"1.0.0"}`), 0o644))
	require.NoError(t, os.WriteFile(experience, []byte(`{"component":{"storyRef":"react-component-library:Widget"},"claims":[{"id":"present","type":"element-present"}]}`), 0o644))

	implementations, err := LoadImplementations(filepath.Join(root, "library"))
	require.NoError(t, err)
	require.Len(t, implementations, 1)
	require.True(t, implementations[0].ExperienceRegistered)
	require.Equal(t, "1.0.0", implementations[0].Latest)

	// Publishing advances only the manifest. The stable experience asset id
	// follows the new latest version without an experience edit.
	require.NoError(t, os.WriteFile(manifest, []byte(`{"libraryId":"react-component-library:Widget","latest":"1.1.0"}`), 0o644))
	implementations, err = LoadImplementations(filepath.Join(root, "library"))
	require.NoError(t, err)
	require.Len(t, implementations, 1)
	require.True(t, implementations[0].ExperienceRegistered)
	require.Equal(t, "1.1.0", implementations[0].Latest)
}
