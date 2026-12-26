package preview

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	internaldeps "react-component-library/internal/deps"
	internalpreview "react-component-library/internal/preview"
)

func withInstalledExports(t *testing.T, table map[string]string) {
	t.Helper()
	prev := installedPackageExports
	installedPackageExports = func(name, _ string) json.RawMessage { return json.RawMessage(table[name]) }
	t.Cleanup(func() { installedPackageExports = prev })
}

// A bundle that imports `pkg/sub` needs an import-map entry for `pkg/sub`: the
// package-name entry does not cover it, and a missing entry fails only in a real
// browser (jsdom resolves through node_modules and passes).
func TestImportMapMapsImportedPackageSubpathsThroughExports(t *testing.T) {
	withPackageRuntimeCandidates(t, func(name string) []string {
		switch name {
		case "shiki", "@scope/kit":
			return []string{"4.5.0"}
		}
		return nil
	})
	withInstalledExports(t, map[string]string{
		"shiki":      `{".":"./dist/index.js","./themes":{"import":"./dist/themes/index.js"},"./langs/*":"./dist/langs/*.js"}`,
		"@scope/kit": `{".":"./index.js","./icons":"./lib/icons.js"}`,
	})
	raw, warnings := buildImportMapJSON(internalpreview.Bundle{
		JS:           `import { a } from "shiki"; import t from "shiki/themes"; import("shiki/langs/css"); import "react";`,
		HarnessJS:    `import { Icon } from "@scope/kit/icons"; import x from "./relative.js";`,
		Dependencies: []internaldeps.Declaration{{DepName: "shiki", VersionRange: "^4.0.0"}, {DepName: "@scope/kit", VersionRange: "^4.0.0"}},
	})
	require.Empty(t, warnings)
	var parsed struct{ Imports map[string]string }
	require.NoError(t, json.Unmarshal([]byte(raw), &parsed))
	require.Equal(t, "/preview/runtime/npm/shiki@4.5.0/index.js", parsed.Imports["shiki"], "the package entry is unchanged")
	require.Equal(t, "/preview/runtime/npm/shiki@4.5.0/dist/themes/index.js", parsed.Imports["shiki/themes"])
	require.Equal(t, "/preview/runtime/npm/shiki@4.5.0/dist/langs/css.js", parsed.Imports["shiki/langs/css"], "a wildcard export is expanded")
	require.Equal(t, "/preview/runtime/npm/@scope/kit@4.5.0/lib/icons.js", parsed.Imports["@scope/kit/icons"], "a scoped package maps too")
	require.Contains(t, parsed.Imports, "react", "the vendored React entries are not touched by subpath mapping")
	require.NotContains(t, parsed.Imports, "./relative.js", "a relative import is not a package")
}

func TestImportMapAddsNothingWithoutSubpathImportsAndWarnsOnUnexportedOnes(t *testing.T) {
	withPackageRuntimeCandidates(t, func(name string) []string {
		if name == "shiki" {
			return []string{"4.5.0"}
		}
		return nil
	})
	withInstalledExports(t, map[string]string{"shiki": `{".":"./dist/index.js"}`})
	deps := []internaldeps.Declaration{{DepName: "shiki", VersionRange: "^4.0.0"}}
	without, warnings := buildImportMapJSON(internalpreview.Bundle{JS: `import { a } from "shiki";`, Dependencies: deps})
	require.Empty(t, warnings)
	require.NotContains(t, without, `"shiki/`)

	raw, warnings := buildImportMapJSON(internalpreview.Bundle{JS: `import t from "shiki/themes";`, Dependencies: deps})
	require.Len(t, warnings, 1)
	require.Contains(t, warnings[0], `shiki/themes is imported but shiki@4.5.0 does not export "./themes"`)
	require.NotContains(t, raw, `"shiki/themes"`, "an unexported subpath is reported, not guessed")
}
