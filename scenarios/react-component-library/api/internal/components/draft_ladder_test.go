package components_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"react-component-library/internal/catalogbuild"
	"react-component-library/internal/components"
	"react-component-library/internal/components/mocks"
)

func panelAssets(t *testing.T) (checkout, root string, svc components.Service, authoring components.AuthoringService) {
	t.Helper()
	checkout, root = catalogRepo(t)
	svc = components.NewServiceWithContent(mocks.NewFakeRepository(), components.NewFSContentStore(root))
	authoring = svc.(components.AuthoringService)
	for _, slug := range []string{"Panel", "Badge"} {
		_, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
			LibraryID: "react-component-library:" + slug, Slug: slug, DisplayName: slug,
			InitialVersion: "1.0.0", InitialSource: "export function " + slug + "() { return <div />; }", ScaffoldExamples: true,
		})
		require.NoError(t, err)
	}
	_, err := catalogbuild.Build(checkout, catalogbuild.Options{})
	require.NoError(t, err)
	return checkout, root, svc, authoring
}

// A draft inherits its release's files. Legacy artifacts the version-shape rule
// rejects must not come along (they would block the draft's own check), unless
// the version still imports them; a component draft that never had a usage
// contract starts with the minimal one instead of failing at publish.
func TestDraftBeginDropsUnshapedLegacyFilesAndScaffoldsTheUsageContract(t *testing.T) {
	checkout, root, _, authoring := panelAssets(t)
	released := filepath.Join(root, "components", "Panel", "versions", "1.0.0")
	panel := "import { rows } from \"./rows\";\nexport function Panel() { return <div>{rows.length}</div>; }\n"
	for name, body := range map[string]string{
		"Panel.tsx":        panel,
		"rows.ts":          "import { label } from \"./label\";\nexport const rows = [label];\n",
		"label.ts":         "export const label = \"row\";\n",
		"selectors.json":   "{}\n",
		"Panel.test.ts":    "import { Panel } from \"./Panel\";\nvoid Panel;\n",
		"unused-helper.ts": "export const unused = 1;\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(released, name), []byte(body), 0o600))
	}
	require.NoFileExists(t, filepath.Join(released, "usage-contract.json"), "the release under test has no usage contract")
	// The shape rule governs only a library with the repository's policy.
	policy, err := os.ReadFile(filepath.Join(liveRepoRoot(t), "scenarios", "react-component-library", "catalog", "version-shape.json"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(checkout, "scenarios", "react-component-library", "catalog"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "scenarios", "react-component-library", "catalog", "version-shape.json"), policy, 0o644))

	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	drafted := filepath.Join(root, "components", "Panel", "versions", draft.Version.Version)
	for _, kept := range []string{"Panel.tsx", "rows.ts", "label.ts", "story.json", "dependencies.json"} {
		require.FileExists(t, filepath.Join(drafted, kept), "an imported module and canonical files are inherited")
	}
	for _, dropped := range []string{"selectors.json", "Panel.test.ts", "unused-helper.ts"} {
		require.NoFileExists(t, filepath.Join(drafted, dropped), "a legacy file nothing imports starts the draft invalid")
	}
	require.FileExists(t, filepath.Join(released, "selectors.json"), "the release itself is immutable")
	contract, err := os.ReadFile(filepath.Join(drafted, "usage-contract.json"))
	require.NoError(t, err)
	require.JSONEq(t, `{"componentId":"react-component-library:Panel","version":"`+draft.Version.Version+`"}`, string(contract))

	// The draft passes the authoring check's usage-contract step as begun.
	checked, err := authoring.CheckComponentVersion(context.Background(), draft.Component.ID, draft.Version.Version)
	require.NoError(t, err)
	seen := false
	for _, check := range checked.Checks {
		if check.Stage == "usage-contract" {
			seen = true
			require.Equal(t, "passed", check.Verdict, check.Message)
		}
	}
	require.True(t, seen, "the check must evaluate the usage contract")
}

// The authoring check applies the repository's version-shape policy to the
// draft it checks (the policy lives under the repository root, not the
// library), so a stray file blocks the draft at `components check` and not only
// at publish.
func TestCheckComponentVersionAppliesTheRepositoryVersionShape(t *testing.T) {
	checkout, root, _, authoring := panelAssets(t)
	policy, err := os.ReadFile(filepath.Join(liveRepoRoot(t), "scenarios", "react-component-library", "catalog", "version-shape.json"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(checkout, "scenarios", "react-component-library", "catalog"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "scenarios", "react-component-library", "catalog", "version-shape.json"), policy, 0o644))
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	drafted := filepath.Join(root, "components", "Panel", "versions", draft.Version.Version)
	require.NoError(t, os.WriteFile(filepath.Join(drafted, "story.tsx"), []byte("export const Default = () => null;\n"), 0o600), "the authored story source a new version requires")
	stray := filepath.Join(drafted, "notes.txt")
	require.NoError(t, os.WriteFile(stray, []byte("scratch"), 0o600))

	shape := func() components.ComponentVersionCheck {
		checked, checkErr := authoring.CheckComponentVersion(context.Background(), draft.Component.ID, draft.Version.Version)
		require.NoError(t, checkErr)
		for _, check := range checked.Checks {
			if check.Stage == "version-shape" {
				return check
			}
		}
		t.Fatal("the check never evaluated the version shape")
		return components.ComponentVersionCheck{}
	}
	blocked := shape()
	require.Equal(t, "failed", blocked.Verdict)
	require.Contains(t, blocked.Message, "./notes.txt")

	require.NoError(t, os.Remove(stray))
	again := shape()
	require.Equal(t, "passed", again.Verdict, again.Message)
}

// Without the repository's shape policy (an isolated library) nothing is
// rejected, so nothing is dropped.
func TestDraftBeginKeepsEverythingWhenNoShapePolicyGoverns(t *testing.T) {
	_, root, _, authoring := panelAssets(t)
	released := filepath.Join(root, "components", "Panel", "versions", "1.0.0")
	require.NoError(t, os.WriteFile(filepath.Join(released, "selectors.json"), []byte("{}\n"), 0o600))
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(root, "components", "Panel", "versions", draft.Version.Version, "selectors.json"))
}

func TestDeleteContentAtRemovesADraftCompanionAndRefusesWhatItMust(t *testing.T) {
	checkout, root, svc, authoring := panelAssets(t)
	ctx := context.Background()

	// A released version is immutable: with no draft there is nothing to delete from.
	_, err := svc.DeleteContentAt(ctx, "react-component-library:Panel", "story.json", "")
	require.Error(t, err)
	var immutable components.ErrInvalidHeader
	require.True(t, errors.As(err, &immutable), "%v", err)

	draft, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	version := draft.Version.Version
	probe := `{"scratch":true}`
	_, err = svc.UpdateContentAt(ctx, "react-component-library:Panel", "story-probe.json", components.WriteContentInput{Body: probe})
	require.NoError(t, err)
	probePath := filepath.Join(root, "components", "Panel", "versions", version, "story-probe.json")
	require.FileExists(t, probePath)

	// A stale digest is refused and leaves the file.
	_, err = svc.DeleteContentAt(ctx, "react-component-library:Panel", "story-probe.json", "deadbeef")
	require.Error(t, err)
	var conflict components.ErrContentConflict
	require.True(t, errors.As(err, &conflict), "%v", err)
	require.FileExists(t, probePath)

	// The entry source is the component itself; paths cannot leave the version folder.
	_, err = svc.DeleteContentAt(ctx, "react-component-library:Panel", "Panel.tsx", "")
	require.Error(t, err)
	require.FileExists(t, filepath.Join(root, "components", "Panel", "versions", version, "Panel.tsx"))
	for _, escape := range []string{"../1.0.0/story.json", "sub/story.json", "preview.png", ""} {
		_, err = svc.DeleteContentAt(ctx, "react-component-library:Panel", escape, "")
		require.Error(t, err, "path %q must be refused", escape)
	}
	require.FileExists(t, filepath.Join(root, "components", "Panel", "versions", "1.0.0", "story.json"), "the release is untouched")
	_, err = svc.DeleteContentAt(ctx, "react-component-library:Panel", "absent.json", "")
	require.Error(t, err)

	onDisk, err := os.ReadFile(probePath)
	require.NoError(t, err)
	removed, err := svc.DeleteContentAt(ctx, "react-component-library:Panel", "story-probe.json", digestOf(string(onDisk)))
	require.NoError(t, err)
	require.Equal(t, digestOf(string(onDisk)), removed.SHA256)
	require.NoFileExists(t, probePath)
	requireCatalogCurrent(t, checkout, "after content-delete")
}

func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}
