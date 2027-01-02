package components_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"react-component-library/internal/catalogbuild"
	"react-component-library/internal/components"
	"react-component-library/internal/components/mocks"
)

// catalogRepo builds a small repository that carries the real catalog
// generator, so authoring operations run against the same derivation the
// whole-library build and `asset check` use. The library holds only what the
// test authors; nothing depends on the state of the live library.
func catalogRepo(t *testing.T) (repo, libraryRoot string) {
	t.Helper()
	live := liveRepoRoot(t)
	repo = t.TempDir()
	tooling := filepath.Join("packages", "react-component-library", "tooling")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, filepath.Dir(tooling)), 0o755))
	for _, source := range []string{tooling, filepath.Join("packages", "react-component-library", "package.json")} {
		out, err := exec.Command("cp", "-r", filepath.Join(live, source), filepath.Join(repo, filepath.Dir(source))).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	require.NoError(t, os.Symlink(filepath.Join(live, "packages", "react-component-library", "node_modules"), filepath.Join(repo, "packages", "react-component-library", "node_modules")))
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "templates", "design", "_base"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "templates", "design", "_base", "tokens.css"), []byte(":root {}"), 0o644))
	libraryRoot = filepath.Join(repo, "scenarios", "react-component-library", "library")
	require.NoError(t, os.MkdirAll(libraryRoot, 0o755))
	return repo, libraryRoot
}

func liveRepoRoot(t *testing.T) string {
	t.Helper()
	cwd, err := os.Getwd()
	require.NoError(t, err)
	marker := filepath.Join("packages", "react-component-library", "tooling", "catalog-build.mjs")
	for dir := cwd; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return dir
		}
	}
	t.Skip("the catalog generator is not available above the test directory")
	return ""
}

func requireCatalogCurrent(t *testing.T, repo, when string) {
	t.Helper()
	report, err := catalogbuild.Build(repo, catalogbuild.Options{Check: true})
	require.NoError(t, err, "the catalog must be current %s:\n%s", when, report.Output)
}

// TestDraftOperationsLeaveTheCatalogCurrent runs the authoring operations that
// change an asset's derived artifacts and asks the same check `asset check`
// starts with. A draft that needed a separate `catalog build` before it could
// be checked made every authoring loop pay for a whole-library derivation.
func TestDraftOperationsLeaveTheCatalogCurrent(t *testing.T) {
	checkout, root := catalogRepo(t)
	ctx := context.Background()
	repo := mocks.NewFakeRepository()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)
	for _, slug := range []string{"Badge", "Panel"} {
		_, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
			LibraryID: "react-component-library:" + slug, Slug: slug, DisplayName: slug,
			InitialVersion: "1.0.0", InitialSource: "export function " + slug + "() { return <div />; }", ScaffoldExamples: true,
		})
		require.NoError(t, err)
	}
	// The authored baseline: build once, as a maintainer would, then prove it.
	_, err := catalogbuild.Build(checkout, catalogbuild.Options{})
	require.NoError(t, err)
	requireCatalogCurrent(t, checkout, "before any draft")

	draft, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	require.Equal(t, "1.0.1-draft.1", draft.Version.Version)
	requireCatalogCurrent(t, checkout, "after draft-begin")

	// A source edit that imports another asset changes the draft's dependency lock.
	source := "import { Badge } from \"@vrooli/react-component-library/Badge/1\";\nexport function Panel() { return <Badge />; }\n"
	_, err = svc.UpdateContent(ctx, "react-component-library:Panel", components.WriteContentInput{Body: source})
	require.NoError(t, err)
	requireCatalogCurrent(t, checkout, "after content-set of the entry source")
	entry, err := repo.GetVersion(ctx, panelID(t, ctx, svc), "1.0.1-draft.1")
	require.NoError(t, err)
	require.Contains(t, entry.Content, "<Badge />", "the indexed draft source must be the one just written")
	lock, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", "1.0.1-draft.1", "dependencies.json"))
	require.NoError(t, err)
	require.True(t, strings.Contains(string(lock), "react-component-library:Badge"), "the draft lock must name its new dependency:\n%s", lock)

	// A story edit must reach the index the component-test runner reads.
	story := `{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"default","name":"Default","args":{},"expect":[]},{"id":"edited-by-content-set","name":"Edited","args":{},"expect":[]}]}`
	_, err = svc.UpdateContentAt(ctx, "react-component-library:Panel", "story.json", components.WriteContentInput{Body: story})
	require.NoError(t, err)
	requireCatalogCurrent(t, checkout, "after content-set of story.json")
	indexed, err := repo.ListStories(ctx, components.StoryQuery{ComponentID: panelID(t, ctx, svc), Version: "1.0.1-draft.1", Limit: 5})
	require.NoError(t, err)
	require.Len(t, indexed, 1)
	require.Contains(t, indexed[0].ContractJSON, "edited-by-content-set", "the indexed story row must be the one just written")
}

func panelID(t *testing.T, ctx context.Context, svc components.Service) string {
	t.Helper()
	panel, err := svc.Get(ctx, "react-component-library:Panel")
	require.NoError(t, err)
	return panel.ID
}

// TestPublishLeavesTheCatalogCurrentAndJudgesOnlyItsOwnAsset publishes drafts
// the way workers do, one asset after another. Publication must leave the
// package export map current for the asset it released (otherwise every
// `asset check` stops at the generator until someone runs a whole-library
// build), and an asset's check must judge only that asset: a sibling whose
// exports are stale is the sibling's finding.
func TestPublishLeavesTheCatalogCurrentAndJudgesOnlyItsOwnAsset(t *testing.T) {
	checkout, root := catalogRepo(t)
	ctx := context.Background()
	svc := components.NewServiceWithContent(mocks.NewFakeRepository(), components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)
	for _, slug := range []string{"Badge", "Panel"} {
		_, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
			LibraryID: "react-component-library:" + slug, Slug: slug, DisplayName: slug,
			InitialVersion: "1.0.0", InitialSource: "export function " + slug + "() { return <div />; }", ScaffoldExamples: true,
		})
		require.NoError(t, err)
	}
	// A release's files are fixed before the first build records them.
	for _, slug := range []string{"Badge", "Panel"} {
		contract := filepath.Join(root, "components", slug, "versions", "1.0.0", "usage-contract.json")
		require.NoError(t, os.WriteFile(contract, []byte(`{"componentId":"react-component-library:`+slug+`","version":"1.0.0"}`), 0o600))
	}
	// The real library always has its release-hash ledger; without one the
	// generator has nothing to compare and a publication would start a ledger
	// that omits the releases that came before it.
	require.NoError(t, os.WriteFile(filepath.Join(root, "released-version-hashes.json"), []byte("{\"schemaVersion\": 1, \"entries\": []}\n"), 0o644))
	_, err := catalogbuild.Build(checkout, catalogbuild.Options{})
	require.NoError(t, err)
	requireCatalogCurrent(t, checkout, "before any publication")

	publish := func(slug string) {
		t.Helper()
		id := "react-component-library:" + slug
		_, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: id, Bump: "patch"})
		require.NoError(t, err)
		_, err = authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: id})
		require.NoError(t, err)
	}

	publish("Badge")
	requireCatalogCurrent(t, checkout, "after publishing Badge")
	exports, err := os.ReadFile(filepath.Join(checkout, "packages", "react-component-library", "package.json"))
	require.NoError(t, err)
	require.Contains(t, string(exports), `"./Badge/1.0.1"`, "the new release must be exported by the publication itself")

	// A sibling published by someone else, or by an older build, whose export
	// entries are missing: stale for Panel, not for Badge.
	// Drop one of Panel's entries textually so the generator's own formatting
	// of every other line is untouched.
	dropped := regexp.MustCompile(`,\n\s*"\./Panel/1\.0\.0": \{[^}]*\}`)
	require.True(t, dropped.Match(exports), "the fixture must actually drop one of Panel's entries")
	stale := dropped.ReplaceAll(exports, nil)
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "packages", "react-component-library", "package.json"), stale, 0o644))
	_, err = catalogbuild.Build(checkout, catalogbuild.Options{Check: true})
	require.Error(t, err, "the whole-library check still reports the sibling")
	report, err := catalogbuild.Build(checkout, catalogbuild.Options{Check: true, Assets: []string{"Badge"}})
	require.NoError(t, err, "Badge's own check must not be blocked by Panel's export: %s", report.Output)
	_, err = catalogbuild.Build(checkout, catalogbuild.Options{Check: true, Assets: []string{"Panel"}})
	require.Error(t, err, "Panel's own check reports its own missing export")

	// Publishing Badge again must not rewrite or depend on Panel's entries.
	publish("Badge")
	after, err := os.ReadFile(filepath.Join(checkout, "packages", "react-component-library", "package.json"))
	require.NoError(t, err)
	require.NotContains(t, string(after), `"./Panel/1.0.0"`, "a publication re-derives only its own asset's entries")
	require.Contains(t, string(after), `"./Badge/1.0.2"`)
}
