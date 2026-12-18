package preview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// renderingFixture is a throwaway repository root with every file the
// rendering digest reads. Each write moves the file's mtime forward so the
// preview server's mtime-validated stylesheet cache re-reads it even when two
// writes land within the filesystem's timestamp granularity.
type renderingFixture struct {
	t    *testing.T
	root string
	tick time.Time
}

func newRenderingFixture(t *testing.T) *renderingFixture {
	t.Helper()
	f := &renderingFixture{t: t, root: t.TempDir(), tick: time.Unix(1_700_000_000, 0)}
	adapter := filepath.Join(f.root, "templates", "design", defaultPreviewKit, "adapters", "react-vite-tailwind")
	require.NoError(t, os.MkdirAll(adapter, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(f.root, "templates", "design", "_base"), 0o755))
	f.write(filepath.Join("templates", "design", "_base", "tokens.css"), ":root{--shared:base}")
	f.write(filepath.Join("templates", "design", defaultPreviewKit, "adapters", "react-vite-tailwind", "tokens.css"), ":root{--tone:kit}")
	f.write(filepath.Join("templates", "design", defaultPreviewKit, "adapters", "react-vite-tailwind", "preview-utilities.css"), ".u{display:block}")
	f.installReact("react", "18.3.1")
	f.installReact("react-dom", "18.3.1")
	return f
}

func (f *renderingFixture) write(rel, contents string) {
	f.t.Helper()
	path := filepath.Join(f.root, rel)
	require.NoError(f.t, os.WriteFile(path, []byte(contents), 0o644))
	f.tick = f.tick.Add(time.Second)
	require.NoError(f.t, os.Chtimes(path, f.tick, f.tick))
}

func (f *renderingFixture) installReact(name, version string) {
	f.t.Helper()
	dir := filepath.Join(f.root, "scenarios", "react-component-library", "ui", "node_modules", name)
	require.NoError(f.t, os.MkdirAll(dir, 0o755))
	f.write(filepath.Join("scenarios", "react-component-library", "ui", "node_modules", name, "package.json"), `{"name":"`+name+`","version":"`+version+`"}`)
}

func (f *renderingFixture) digest() string { return RenderingDigest(f.root) }

func TestRenderingDigestMovesWithEachInputAlone(t *testing.T) {
	adapter := filepath.Join("templates", "design", defaultPreviewKit, "adapters", "react-vite-tailwind")
	changes := map[string]func(f *renderingFixture){
		"shared token vocabulary": func(f *renderingFixture) {
			f.write(filepath.Join("templates", "design", "_base", "tokens.css"), ":root{--shared:changed}")
		},
		"default kit tokens": func(f *renderingFixture) {
			f.write(filepath.Join(adapter, "tokens.css"), ":root{--tone:darker}")
		},
		"compiled preview utilities": func(f *renderingFixture) {
			f.write(filepath.Join(adapter, "preview-utilities.css"), ".u{display:flex}")
		},
		"installed react":     func(f *renderingFixture) { f.installReact("react", "18.3.2") },
		"installed react-dom": func(f *renderingFixture) { f.installReact("react-dom", "18.3.2") },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f := newRenderingFixture(t)
			before := f.digest()
			require.Equal(t, before, f.digest(), "the digest is stable while nothing changes")
			change(f)
			require.NotEqual(t, before, f.digest(), "changing %s alone must make stored verdicts stale", name)
		})
	}
}

func TestRenderingDigestMovesWithTheReactPinAndVendoredSet(t *testing.T) {
	f := newRenderingFixture(t)
	require.Equal(t, renderingDigest(f.root, defaultReactRuntimeVersion), f.digest())
	require.NotEqual(t, f.digest(), renderingDigest(f.root, "19.0.0"), "the pin is the runtime the importmap mounts")

	before := f.digest()
	original := vendoredReactRuntimeVersions
	t.Cleanup(func() { vendoredReactRuntimeVersions = original })
	vendoredReactRuntimeVersions = map[string]bool{defaultReactRuntimeVersion: true, "19.0.0": true}
	require.NotEqual(t, before, f.digest(), "vendoring another runtime changes which React a story can mount")
}

func TestRenderingDigestMarksAnUnavailableDesignSystem(t *testing.T) {
	f := newRenderingFixture(t)
	with := f.digest()
	missing := RenderingDigest(t.TempDir())
	require.NotEqual(t, with, missing, "a report taken without the design system never matches one taken with it")
	require.Len(t, missing, 64)
}

func TestRenderingDigestIsNotSharedAcrossRepositoryRoots(t *testing.T) {
	first, second := newRenderingFixture(t), newRenderingFixture(t)
	rel := filepath.Join("templates", "design", "_base", "tokens.css")
	second.write(rel, ":root{--shared:other}")
	// Same timestamps in both roots: only the root can tell the reads apart.
	info, err := os.Stat(filepath.Join(first.root, rel))
	require.NoError(t, err)
	require.NoError(t, os.Chtimes(filepath.Join(second.root, rel), info.ModTime(), info.ModTime()))
	first.digest()
	require.NotEqual(t, first.digest(), second.digest(), "the stylesheet cache must be keyed by the root it was read from")
}
