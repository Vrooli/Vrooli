package preview

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"react-component-library/internal/components"
	"react-component-library/internal/deps"
)

func TestBundleRuntimeDeclarationsFollowsRelativeImports(t *testing.T) {
	root := t.TempDir()
	entryDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Root", "versions", "1.0.0")
	dependencyPath := filepath.Join(root, "scenarios", "react-component-library", "library", "foundations", "Runtime", "versions", "1.0.0", "Runtime.tsx")
	require.NoError(t, os.MkdirAll(entryDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(dependencyPath), 0o755))
	require.NoError(t, os.WriteFile(dependencyPath, []byte("/**\n * @deps {\"clsx\": \"^2.1.0\"}\n */\nexport const runtime = true;\n"), 0o644))

	svc := &service{repoRoot: root, bundler: NewEsbuilderWithRoot(filepath.Join(root, "scenarios", "react-component-library", "library")), deps: compositionRuntimeDeps{}}
	fields, err := previewEntryDeclarations(svc, "import { runtime } from \"../../../../foundations/Runtime/versions/1.0.0/Runtime\";\nexport { runtime };", "components/Root/versions/1.0.0/Root.tsx")
	require.NoError(t, err)
	require.Len(t, fields, 1)
	require.Equal(t, "clsx", fields[0].DepName)
	require.Equal(t, "^2.1.0", fields[0].VersionRange)
}

func TestBundleRuntimeDeclarationsFollowsVersionPinnedCatalogImports(t *testing.T) {
	root := t.TempDir()
	entryDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Root", "versions", "1.0.0")
	dependencyPath := filepath.Join(root, "scenarios", "react-component-library", "library", "foundations", "ClassMerge", "versions", "1.0.2", "ClassMerge.tsx")
	require.NoError(t, os.MkdirAll(entryDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(dependencyPath), 0o755))
	require.NoError(t, os.WriteFile(dependencyPath, []byte("/**\n * @deps {\"clsx\": \"^2.1.0\", \"tailwind-merge\": \"^2.2.0\"}\n */\nexport const cn = true;\n"), 0o644))

	svc := &service{repoRoot: root, bundler: NewEsbuilderWithRoot(filepath.Join(root, "scenarios", "react-component-library", "library")), deps: compositionRuntimeDeps{}}
	fields, err := previewEntryDeclarations(svc, "import { cn } from \"@vrooli/react-component-library/ClassMerge/1.0.2\";\nexport { cn };", "components/Root/versions/1.0.0/Root.tsx")
	require.NoError(t, err)
	require.Len(t, fields, 2)
	sort.Slice(fields, func(i, j int) bool { return fields[i].DepName < fields[j].DepName })
	require.Equal(t, "clsx", fields[0].DepName)
	require.Equal(t, "tailwind-merge", fields[1].DepName)
}

func TestBundleRuntimeDeclarationsUsesImporterLedger(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "scenarios", "react-component-library", "library")
	entry := filepath.Join(library, "components", "Root", "versions", "1.0.0")
	require.NoError(t, os.MkdirAll(entry, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(entry, "dependencies.json"), []byte(`{"dependencies":[{"libraryId":"react-component-library:Child","major":1,"observed":"1.0.0"}]}`), 0o600))
	for version, dep := range map[string]string{"1.0.0": "recorded-external", "1.9.0": "newer-external"} {
		path := filepath.Join(library, "components", "Child", "versions", version, "Child.ts")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("/**\n * @deps {\""+dep+"\":\"^1.0.0\"}\n */\nexport const value=true;"), 0o600))
	}
	svc := &service{repoRoot: root, bundler: NewEsbuilderWithRoot(filepath.Join(root, "scenarios", "react-component-library", "library")), deps: compositionRuntimeDeps{}}
	fields, err := previewEntryDeclarations(svc, `import {value} from "@vrooli/react-component-library/Child/1"; export {value};`, "components/Root/versions/1.0.0/Root.tsx")
	require.NoError(t, err)
	require.Len(t, fields, 1)
	require.Equal(t, "recorded-external", fields[0].DepName)
}

func TestBundleRuntimeDeclarationsIgnoresTypeOnlyCatalogImports(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Root", "versions", "1.0.0")
	require.NoError(t, os.MkdirAll(entry, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(entry, "dependencies.json"), []byte(`{"dependencies":[]}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(entry, "style.css"), []byte(".root { display: grid; }"), 0o600))
	svc := &service{repoRoot: root, bundler: NewEsbuilderWithRoot(filepath.Join(root, "scenarios", "react-component-library", "library")), deps: compositionRuntimeDeps{}}
	fields, err := previewEntryDeclarations(svc, `import "./style.css"; import type {Shape} from "@vrooli/react-component-library/Unavailable/1"; export const item: Shape = {};`, "components/Root/versions/1.0.0/Root.tsx")
	require.NoError(t, err)
	require.Empty(t, fields)
}

func previewEntryDeclarations(svc *service, source, path string) ([]deps.Declaration, error) {
	files := []components.ComponentVersionFile{{Path: filepath.Base(path), Content: source}}
	fields, err := svc.previewDeclarations(context.Background(), "Root", "1.0.0", files, path)
	if err != nil {
		return nil, err
	}
	_, _, err = svc.bundler.BuildBundle(context.Background(), source, path)
	return fields, err
}
