package components_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"react-component-library/internal/components"
	"react-component-library/internal/components/mocks"
)

type publishedPanel struct {
	root      string
	libraryID string
	authoring components.AuthoringService
	published components.AuthoringVersionResult
}

// publishPanel runs a real draft-begin and publish on a scratch library, so
// the retry cases below start from exactly the state a successful publish leaves.
func publishPanel(t *testing.T, beforePublish func(root, draft string)) publishedPanel {
	t.Helper()
	return publishPanelWith(t, beforePublish, nil)
}

// publishPanelWith is publishPanel with the service configured before any
// authoring operation runs.
func publishPanelWith(t *testing.T, beforePublish func(root, draft string), configure func(root string, svc components.Service)) publishedPanel {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	svc := components.NewServiceWithContent(mocks.NewFakeRepository(), components.NewFSContentStore(root))
	if configure != nil {
		configure(root, svc)
	}
	created, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
		LibraryID: "react-component-library:RetryPanel", Slug: "RetryPanel", DisplayName: "Retry Panel",
		InitialVersion: "1.0.0", InitialSource: `export function RetryPanel() { return <div />; }`, ScaffoldExamples: true,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "RetryPanel", "versions", "1.0.0", "usage-contract.json"), []byte(`{"componentId":"react-component-library:RetryPanel","version":"1.0.0"}`), 0o600))
	authoring := svc.(components.AuthoringService)
	draft, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
	require.NoError(t, err)
	if beforePublish != nil {
		beforePublish(root, draft.Version.Version)
	}
	published, err := authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.NoError(t, err)
	require.False(t, published.AlreadyPublished)
	return publishedPanel{root: root, libraryID: created.Component.LibraryID, authoring: authoring, published: published}
}

func (p publishedPanel) publish(in components.PublishComponentVersionInput) (components.AuthoringVersionResult, error) {
	in.Component = p.libraryID
	return p.authoring.PublishComponentVersion(context.Background(), in)
}

// A transport retry or a re-run command arrives after the draft became the
// release. That is the same outcome again, not the failure "no active draft".
func TestPublishRetryAfterSuccessReportsTheReleaseItAlreadyPublished(t *testing.T) {
	p := publishPanel(t, nil)
	for name, in := range map[string]components.PublishComponentVersionInput{
		"unnamed":               {},
		"names the release":     {Version: "1.0.1"},
		"names the draft":       {DraftVersion: "1.0.1-draft.1"},
		"names both":            {Version: "1.0.1", DraftVersion: "1.0.1-draft.1"},
		"carries a changelog":   {ChangelogMD: "ignored on a retry"},
		"waiver on a retry":     {AcknowledgeParityWaiver: true},
		"names the release too": {Version: "1.0.1", ChangelogMD: "x"},
	} {
		again, err := p.publish(in)
		require.NoError(t, err, name)
		require.True(t, again.AlreadyPublished, name)
		require.Equal(t, p.published.Version.Version, again.Version.Version, name)
		require.Equal(t, p.published.SourcePath, again.SourcePath, name)
		require.Equal(t, p.published.ArtifactPaths, again.ArtifactPaths, name)
	}
	ask, ok, err := p.authoring.AlreadyPublished(context.Background(), components.PublishComponentVersionInput{Component: p.libraryID})
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "1.0.1", ask.Version.Version)
}

// A request that contradicts the latest release is not a retry of it.
func TestPublishWithNoDraftStillFailsWhenItIsNotARetry(t *testing.T) {
	p := publishPanel(t, nil)
	_, err := p.publish(components.PublishComponentVersionInput{Version: "1.0.2"})
	require.ErrorContains(t, err, "an active prerelease draft is required", "another release")
	for name, in := range map[string]components.PublishComponentVersionInput{
		"another draft":        {DraftVersion: "1.0.2-draft.1"},
		"draft of the release": {DraftVersion: "1.0.0-draft.1"},
	} {
		_, err := p.publish(in)
		require.Error(t, err, name)
		_, already, askErr := p.authoring.AlreadyPublished(context.Background(), components.PublishComponentVersionInput{Component: p.libraryID, DraftVersion: in.DraftVersion})
		require.NoError(t, askErr, name)
		require.False(t, already, name)
	}
}

// An unnamed publish long after the last one is a request with nothing to
// publish, not a retry; a named one still matches exactly.
func TestUnnamedPublishRetryExpiresButANamedOneDoesNot(t *testing.T) {
	p := publishPanel(t, nil)
	ledger := filepath.Join(p.root, "release-provenance.json")
	raw, err := os.ReadFile(ledger)
	require.NoError(t, err)
	stamp := time.Now().UTC().Format("2006-01-02T15:04")
	old := time.Now().UTC().Add(-3 * time.Hour).Format("2006-01-02T15:04")
	require.Contains(t, string(raw), stamp[:13], "the publish stamped the ledger now")
	aged := strings.ReplaceAll(string(raw), stamp[:13], old[:13])
	require.NoError(t, os.WriteFile(ledger, []byte(aged), 0o600))

	_, err = p.publish(components.PublishComponentVersionInput{})
	require.ErrorContains(t, err, "an active prerelease draft is required")
	again, err := p.publish(components.PublishComponentVersionInput{Version: "1.0.1"})
	require.NoError(t, err)
	require.True(t, again.AlreadyPublished)
}

// The draft's own tests are written under the draft's name and import its
// version folder. Publishing moves them to the release and repoints them.
func TestPublishMovesTheDraftsOwnTestsToTheReleaseAndRepointsTheirImports(t *testing.T) {
	const testName = "RetryPanel.behavior.test.tsx"
	p := publishPanel(t, func(root, draft string) {
		dir := filepath.Join(root, "tests", "components", "RetryPanel", draft)
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "support"), 0o755))
		body := "import { RetryPanel } from \"../../../../components/RetryPanel/versions/" + draft + "/RetryPanel\";\n// versions/" + draft + "/ is the draft\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, testName), []byte(body), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "support", "fixture.json"), []byte(`{"version":"`+draft+`"}`), 0o644))
	})
	testsRoot := filepath.Join(p.root, "tests", "components", "RetryPanel")
	require.NoDirExists(t, filepath.Join(testsRoot, "1.0.1-draft.1"))
	moved, err := os.ReadFile(filepath.Join(testsRoot, "1.0.1", testName))
	require.NoError(t, err)
	require.Contains(t, string(moved), "versions/1.0.1/RetryPanel")
	require.NotContains(t, string(moved), "1.0.1-draft.1", "every import of the draft folder is repointed")
	fixture, err := os.ReadFile(filepath.Join(testsRoot, "1.0.1", "support", "fixture.json"))
	require.NoError(t, err)
	require.Contains(t, string(fixture), "1.0.1-draft.1", "only source files are rewritten; data is carried as written")
	require.FileExists(t, filepath.Join(p.root, "components", "RetryPanel", "versions", "1.0.1", "RetryPanel.tsx"))
}

// A release folder that already holds a test of the same name is not
// overwritten: the publish is refused and the draft stays whole.
func TestPublishRefusesToOverwriteTheReleasesExistingTests(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	svc := components.NewServiceWithContent(mocks.NewFakeRepository(), components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
		LibraryID: "react-component-library:CollidingPanel", Slug: "CollidingPanel", DisplayName: "Colliding Panel",
		InitialVersion: "1.0.0", InitialSource: `export function CollidingPanel() { return <div />; }`, ScaffoldExamples: true,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "CollidingPanel", "versions", "1.0.0", "usage-contract.json"), []byte(`{"componentId":"react-component-library:CollidingPanel","version":"1.0.0"}`), 0o600))
	authoring := svc.(components.AuthoringService)
	draft, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
	require.NoError(t, err)
	for _, version := range []string{draft.Version.Version, "1.0.1"} {
		dir := filepath.Join(root, "tests", "components", "CollidingPanel", version)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.test.tsx"), []byte(version), 0o644))
	}
	_, err = authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.ErrorContains(t, err, "already has a test file a.test.tsx")
	require.DirExists(t, filepath.Join(root, "components", "CollidingPanel", "versions", draft.Version.Version), "the draft is untouched")
	require.NoDirExists(t, filepath.Join(root, "components", "CollidingPanel", "versions", "1.0.1"), "no release was left behind")
	kept, err := os.ReadFile(filepath.Join(root, "tests", "components", "CollidingPanel", "1.0.1", "a.test.tsx"))
	require.NoError(t, err)
	require.Equal(t, "1.0.1", string(kept))
}

// A release retires the routed story-gate debt it pays in the step that writes
// it: after the release is on disk and indexed, once, for the component just
// released, and never for the draft operations around it.
func TestPublishRetiresTheDebtTheReleasePays(t *testing.T) {
	var released []components.Component
	var sawReleaseOnDisk bool
	publishPanelWith(t, nil, func(root string, svc components.Service) {
		components.SetReleaseDebtRetirer(svc, func(_ context.Context, c components.Component) error {
			released = append(released, c)
			_, err := os.Stat(filepath.Join(root, "components", "RetryPanel", "versions", c.LatestVersion, "RetryPanel.tsx"))
			sawReleaseOnDisk = err == nil
			return nil
		})
	})
	require.Len(t, released, 1, "one release retires once; initialize and draft-begin retire nothing")
	require.Equal(t, "react-component-library:RetryPanel", released[0].LibraryID)
	require.Equal(t, "1.0.1", released[0].LatestVersion, "the retirer sees the library as the release left it")
	require.True(t, sawReleaseOnDisk)
}

// The release is already written when retirement fails, so the publish says so
// and names the repair instead of pretending nothing happened.
func TestPublishReportsAFailedDebtRetirementWithItsRepair(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	svc := components.NewServiceWithContent(mocks.NewFakeRepository(), components.NewFSContentStore(root))
	failing, retired := true, 0
	components.SetReleaseDebtRetirer(svc, func(context.Context, components.Component) error {
		if failing {
			return os.ErrPermission
		}
		retired++
		return nil
	})
	created, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
		LibraryID: "react-component-library:RetryPanel", Slug: "RetryPanel", DisplayName: "Retry Panel",
		InitialVersion: "1.0.0", InitialSource: `export function RetryPanel() { return <div />; }`, ScaffoldExamples: true,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "RetryPanel", "versions", "1.0.0", "usage-contract.json"), []byte(`{"componentId":"react-component-library:RetryPanel","version":"1.0.0"}`), 0o600))
	authoring := svc.(components.AuthoringService)
	_, err = authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
	require.NoError(t, err)
	_, err = authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.ErrorContains(t, err, "was released, but its paid story-gate debt was not retired")
	require.ErrorContains(t, err, "prune-story-debt")
	require.ErrorIs(t, err, os.ErrPermission)
	_, statErr := os.Stat(filepath.Join(root, "components", "RetryPanel", "versions", "1.0.1", "RetryPanel.tsx"))
	require.NoError(t, statErr, "the release itself stands")

	// The retry reads as "already published" and still reports the retirement
	// that is outstanding, then finishes it once it can.
	_, err = authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.ErrorIs(t, err, os.ErrPermission, "a retry never reads an unretired release as a clean success")
	failing = false
	again, err := authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.NoError(t, err)
	require.True(t, again.AlreadyPublished)
	require.Equal(t, 1, retired, "the retry finished the retirement")
}
