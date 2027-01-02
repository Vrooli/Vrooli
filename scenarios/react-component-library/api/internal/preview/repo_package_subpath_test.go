package preview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeRepoPackage(t *testing.T, repo string) string {
	t.Helper()
	pkg := filepath.Join(repo, "packages", "api-base")
	write := func(path, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(pkg, path)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(pkg, path), []byte(content), 0o644))
	}
	write("package.json", `{"name":"@vrooli/api-base","exports":{".":{"import":"./dist/index.js"},"./notifications":{"import":"./dist/client/notification-preferences.js"},"./types":{"import":"./dist/shared/types.js"},"./schemas/*":"./schemas/*","./built-only":"./vendor/x.js"}}`)
	write("src/index.ts", "export const root = 1")
	write("src/client/notification-preferences.ts", "export const prefs = 2")
	write("src/shared/types.ts", "export type T = 1")
	return pkg
}

// An `@vrooli/<package>/<subpath>` import means the file the package's exports
// name, bundled from its source like the package root. Without this the bare
// subpath stayed external and no importmap entry existed for it, so the story
// mounted under jsdom and failed in a browser.
func TestRepoPackageSubpathsResolveThroughExportsToSource(t *testing.T) {
	repo := t.TempDir()
	pkg := writeRepoPackage(t, repo)
	start := filepath.Join(repo, "scenarios", "react-component-library", "library", "components", "X", "versions", "1.0.0")
	require.NoError(t, os.MkdirAll(start, 0o755))

	for specifier, want := range map[string]string{
		"@vrooli/api-base":               filepath.Join(pkg, "src", "index.ts"),
		"@vrooli/api-base/notifications": filepath.Join(pkg, "src", "client", "notification-preferences.ts"),
		"@vrooli/api-base/types":         filepath.Join(pkg, "src", "shared", "types.ts"),
	} {
		got, ok := resolveLocalVrooliPackage(specifier, start)
		require.True(t, ok, specifier)
		require.Equal(t, want, got, specifier)
	}
	for _, specifier := range []string{
		"@vrooli/api-base/server",         // not exported
		"@vrooli/api-base/built-only",     // exported, but not a build of src/
		"@vrooli/api-base/schemas/x.json", // exported, but not source
		"@vrooli/api-base/../secret",
		"@vrooli/missing/notifications",
	} {
		_, ok := resolveLocalVrooliPackage(specifier, start)
		require.False(t, ok, specifier)
	}
}

// The release that exposed it, bundled for real: its subpath imports are
// resolved into the bundle, none is left as a bare specifier for the browser.
func TestAppNotificationSettingsBundlesItsRepoPackageSubpaths(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	require.NoError(t, err)
	version := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "AppNotificationSettings", "versions", "1.0.6")
	if _, err := os.Stat(filepath.Join(root, "packages", "api-base", "src", "client", "notification-preferences.ts")); err != nil {
		t.Skip("repository packages are not present")
	}
	source, err := os.ReadFile(filepath.Join(version, "AppNotificationSettings.tsx"))
	if err != nil {
		t.Skip("AppNotificationSettings 1.0.6 is not materialized")
	}
	js, _, err := NewEsbuilderWithRoot(filepath.Join(root, "scenarios", "react-component-library", "library")).BuildBundle(context.Background(), string(source), filepath.Join("components", "AppNotificationSettings", "versions", "1.0.6", "AppNotificationSettings.tsx"))
	require.NoError(t, err)
	for _, line := range strings.Split(js, "\n") {
		require.NotContains(t, line, `"@vrooli/api-base`, "an api-base import was left bare: %s", line)
	}
}
