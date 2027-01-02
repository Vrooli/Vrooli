package components_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"react-component-library/internal/components"
	"react-component-library/internal/components/mocks"
)

func TestService_UpsertRejectsBlankLibraryID(t *testing.T) {
	repo := mocks.NewFakeRepository()
	svc := components.NewService(repo)

	_, err := svc.Upsert(context.Background(), components.UpsertInput{LibraryID: "   "})
	var bad components.ErrInvalidHeader
	require.True(t, errors.As(err, &bad))
	require.Equal(t, int64(0), repo.UpsertCalls.Load())
}

func TestVersionCheckFailureReportsActionableFindings(t *testing.T) {
	err := components.ErrVersionCheckFailed{LibraryID: "react-component-library:Composer", Version: "1.0.0-draft.1", Checks: []components.ComponentVersionCheck{
		{Stage: "source", Verdict: "passed", Message: "source is present"},
		{Stage: "story", Verdict: "failed", Message: "/args/fields/0/kind: unsupported field kind", Remediation: "repair story.json before publishing"},
	}}
	message := components.ToConnectError(err).Error()
	require.Contains(t, message, "/args/fields/0/kind")
	require.Contains(t, message, "repair story.json before publishing")
	require.NotContains(t, message, "source is present")
}

func TestToConnectErrorMapsTypedServiceErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code connect.Code
	}{
		{name: "not found", err: components.ErrComponentNotFound{IDOrLibraryID: "missing"}, code: connect.CodeNotFound},
		{name: "invalid header", err: components.ErrInvalidHeader{Field: "slot"}, code: connect.CodeInvalidArgument},
		{name: "already exists", err: components.ErrComponentAlreadyExists{LibraryID: "duplicate"}, code: connect.CodeAlreadyExists},
		{name: "path escape", err: components.ErrPathEscape{SourcePath: "../outside"}, code: connect.CodeInvalidArgument},
		{name: "content conflict", err: components.ErrContentConflict{Got: "current", Expected: "stale"}, code: connect.CodeFailedPrecondition},
		{name: "released mutation", err: components.ErrReleasedVersionMutated{ComponentID: "button", Version: "1.0.0"}, code: connect.CodeFailedPrecondition},
		{name: "parity waiver", err: components.ErrParityWaiverRequired{ComponentID: "button", Version: "1.0.0"}, code: connect.CodeFailedPrecondition},
		{name: "behavior loss", err: components.ErrHarvestBehaviorLoss{Scenario: "demo", SourceFile: "Button.tsx"}, code: connect.CodeFailedPrecondition},
		{name: "version checks", err: components.ErrVersionCheckFailed{LibraryID: "button", Version: "1.0.0"}, code: connect.CodeFailedPrecondition},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapped := components.ToConnectError(tc.err)
			require.Equal(t, tc.code, connect.CodeOf(mapped))
			require.Contains(t, mapped.Error(), tc.err.Error())
		})
	}

	require.Equal(t, connect.CodeInternal, connect.CodeOf(components.ToConnectError(fmt.Errorf("unknown failure"))))
}

func TestPublishFreezesBareLibrarySpecifierAndDependencyLock(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	for _, asset := range []string{"Stack", "Panel"} {
		_, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
			LibraryID: "react-component-library:" + asset, Slug: asset, DisplayName: asset,
			InitialVersion: "1.0.0", InitialSource: "export function " + asset + "() { return null; }", ScaffoldExamples: true,
		})
		require.NoError(t, err)
	}
	authoring := svc.(components.AuthoringService)
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "Panel", "react-component-library:Panel", draft.Version.Version)
	writer := svc.(interface {
		UpdateVersionContentAt(context.Context, string, string, string, components.WriteContentInput) (components.Content, error)
	})
	_, err = writer.UpdateVersionContentAt(context.Background(), "react-component-library:Panel", draft.Version.Version, "Panel.tsx", components.WriteContentInput{
		Body: `import { Stack } from "@vrooli/react-component-library/Stack"; export function Panel() { return <Stack />; }`,
	})
	require.NoError(t, err)
	released, err := authoring.PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: "react-component-library:Panel"})
	require.NoError(t, err)

	source, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", released.Version.Version, "Panel.tsx"))
	require.NoError(t, err)
	require.Contains(t, string(source), "@vrooli/react-component-library/Stack/1")
	lock, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", released.Version.Version, "dependencies.json"))
	require.NoError(t, err)
	require.JSONEq(t, `{"schemaVersion":2,"libraryId":"react-component-library:Panel","version":"1.0.1","resolvedAt":"`+extractResolvedAt(t, lock)+`","dependencies":[{"libraryId":"react-component-library:Stack","major":1,"observed":"1.0.0","rank":4}]}`, string(lock))
	ledger, err := os.ReadFile(filepath.Join(root, "released-version-hashes.json"))
	require.NoError(t, err)
	require.Contains(t, string(ledger), "components/Panel/versions/1.0.1/Panel.tsx")
}

func TestPublishPreservesExplicitLibraryPinAndOlderReleaseBytes(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	for _, asset := range []string{"Stack", "Panel"} {
		_, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
			LibraryID: "react-component-library:" + asset, Slug: asset, DisplayName: asset,
			InitialVersion: "1.0.0", InitialSource: "export function " + asset + "() { return null; }", ScaffoldExamples: true,
		})
		require.NoError(t, err)
	}
	authoring := svc.(components.AuthoringService)
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "Panel", "react-component-library:Panel", draft.Version.Version)
	writer := svc.(interface {
		UpdateVersionContentAt(context.Context, string, string, string, components.WriteContentInput) (components.Content, error)
	})
	_, err = writer.UpdateVersionContentAt(context.Background(), "react-component-library:Panel", draft.Version.Version, "Panel.tsx", components.WriteContentInput{
		Body: `import { Stack } from "@vrooli/react-component-library/Stack/1.0.0"; export function Panel() { return <Stack />; }`,
	})
	require.NoError(t, err)
	_, err = authoring.PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: "react-component-library:Panel"})
	require.NoError(t, err)
	panelBefore, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", "1.0.1", "Panel.tsx"))
	require.NoError(t, err)
	require.Contains(t, string(panelBefore), "Stack/1")

	stackDraft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: "react-component-library:Stack", Bump: "patch"})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "Stack", "react-component-library:Stack", stackDraft.Version.Version)
	_, err = authoring.PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: "react-component-library:Stack", DraftVersion: stackDraft.Version.Version})
	require.NoError(t, err)
	panelAfter, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", "1.0.1", "Panel.tsx"))
	require.NoError(t, err)
	require.Equal(t, panelBefore, panelAfter)
}

func extractResolvedAt(t *testing.T, raw []byte) string {
	t.Helper()
	var value struct {
		ResolvedAt string `json:"resolvedAt"`
	}
	require.NoError(t, json.Unmarshal(raw, &value))
	return value.ResolvedAt
}

func TestInitializeComponentCreatesDependencyLockBeforeIndexing(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))

	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:ViewportEnvironment",
		Slug:      "ViewportEnvironment", DisplayName: "Viewport Environment",
		InitialVersion: "1.0.0", InitialSource: "export function useViewportEnvironment() { return null; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)

	lock, err := os.ReadFile(filepath.Join(root, "components", "ViewportEnvironment", "versions", "1.0.0", "dependencies.json"))
	require.NoError(t, err)
	require.JSONEq(t, `{"schemaVersion":2,"libraryId":"react-component-library:ViewportEnvironment","version":"1.0.0","resolvedAt":"`+extractResolvedAt(t, lock)+`","dependencies":[]}`, string(lock))
	require.Equal(t, "1.0.0", created.Component.LatestVersion)
}

func TestService_UpdateVersionContentAtFormatsDraftJSONWithoutMutatingRelease(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	_, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:Button", Slug: "Button", DisplayName: "Button",
		InitialVersion: "1.0.0", InitialSource: "export function Button() { return <button />; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	authoring := svc.(components.AuthoringService)
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: "react-component-library:Button", Bump: "patch",
	})
	require.NoError(t, err)
	writer := svc.(interface {
		UpdateVersionContentAt(context.Context, string, string, string, components.WriteContentInput) (components.Content, error)
	})
	written, err := writer.UpdateVersionContentAt(context.Background(), "react-component-library:Button", draft.Version.Version, "story.json", components.WriteContentInput{
		Body: `{"schemaVersion": 5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[]}`,
	})
	require.NoError(t, err)
	require.Contains(t, written.Body, "\n  \"schemaVersion\": 5")

	released, err := os.ReadFile(filepath.Join(root, "components", "Button", "versions", "1.0.0", "story.json"))
	require.NoError(t, err)
	require.Contains(t, string(released), "\"schemaVersion\": 5")
	draftStory, err := os.ReadFile(filepath.Join(root, "components", "Button", "versions", draft.Version.Version, "story.json"))
	require.NoError(t, err)
	require.Equal(t, written.Body, string(draftStory))
}

func TestService_UpdateContentTargetsActiveDraftAndPreservesRelease(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	_, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:Button", Slug: "Button", DisplayName: "Button",
		InitialVersion: "1.0.0", InitialSource: "export function Button() { return <button>released</button>; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	draft, err := svc.(components.AuthoringService).BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: "react-component-library:Button", Bump: "patch",
	})
	require.NoError(t, err)

	written, err := svc.UpdateContent(context.Background(), "react-component-library:Button", components.WriteContentInput{
		Body: "export function Button() { return <button>draft</button>; }",
	})
	require.NoError(t, err)
	require.Contains(t, written.SourcePath, draft.Version.Version)

	released, err := os.ReadFile(filepath.Join(root, "components", "Button", "versions", "1.0.0", "Button.tsx"))
	require.NoError(t, err)
	require.Contains(t, string(released), "released")
	draftSource, err := os.ReadFile(filepath.Join(root, "components", "Button", "versions", draft.Version.Version, "Button.tsx"))
	require.NoError(t, err)
	require.Contains(t, string(draftSource), "draft")
}

func TestService_CanonicalDraftEntryCanReplaceAndRetireLegacySource(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:PageSection", Slug: "page-section", DisplayName: "Page Section",
		InitialVersion: "0.1.0", FileName: "PageSectionDraftSource.tsx",
		InitialSource: "export const PageSection = () => 'released';", ScaffoldExamples: true,
	})
	require.NoError(t, err)
	draft, err := svc.(components.AuthoringService).BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: created.Component.LibraryID, Bump: "patch",
	})
	require.NoError(t, err)
	writer := svc.(interface {
		UpdateContentAt(context.Context, string, string, components.WriteContentInput) (components.Content, error)
		DeleteContentAt(context.Context, string, string, string) (components.Content, error)
	})

	first, err := writer.UpdateContentAt(context.Background(), created.Component.LibraryID, "page-section.tsx", components.WriteContentInput{
		Body: "export const PageSection = () => 'first';",
	})
	require.NoError(t, err)
	require.Contains(t, first.SourcePath, draft.Version.Version+"/page-section.tsx")
	second, err := writer.UpdateContentAt(context.Background(), created.Component.LibraryID, "page-section.tsx", components.WriteContentInput{
		Body: "export const PageSection = () => 'replacement';", ExpectedSHA256: first.SHA256,
	})
	require.NoError(t, err)
	require.Equal(t, "export const PageSection = () => 'replacement';", second.Body)

	legacyPath := filepath.Join(root, "components", "page-section", "versions", draft.Version.Version, "PageSectionDraftSource.tsx")
	legacyBytes, err := os.ReadFile(legacyPath)
	require.NoError(t, err)
	legacyHash := sha256.Sum256(legacyBytes)
	_, err = writer.DeleteContentAt(context.Background(), created.Component.LibraryID, "PageSectionDraftSource.tsx", hex.EncodeToString(legacyHash[:]))
	require.NoError(t, err, "once the canonical file is selected, the inherited draft entry is an ordinary removable source")
	_, err = os.Stat(legacyPath)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = writer.DeleteContentAt(context.Background(), created.Component.LibraryID, "page-section.tsx", second.SHA256)
	require.ErrorContains(t, err, "entry source is the component itself")

	manifestPath := filepath.Join(root, "components", "page-section", "component.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	var manifest struct {
		Entry          string            `json:"entry"`
		VersionEntries map[string]string `json:"versionEntries"`
	}
	require.NoError(t, json.Unmarshal(manifestBytes, &manifest))
	require.Equal(t, "PageSectionDraftSource.tsx", manifest.Entry, "legacy global identity remains unchanged")
	require.Equal(t, "page-section.tsx", manifest.VersionEntries[draft.Version.Version])

	releasedPath := filepath.Join(root, "components", "page-section", "versions", "0.1.0", "PageSectionDraftSource.tsx")
	releasedBytes, err := os.ReadFile(releasedPath)
	require.NoError(t, err)
	require.Contains(t, string(releasedBytes), "released")
	released, err := repo.GetVersion(context.Background(), created.Component.ID, "0.1.0")
	require.NoError(t, err)
	require.Equal(t, "PageSectionDraftSource.tsx", filepath.Base(released.SourcePath))
}

func TestService_UpdateContentAtReindexesActiveDraftStoryContract(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:Button", Slug: "Button", DisplayName: "Button",
		InitialVersion: "1.0.0", InitialSource: "export function Button() { return <button />; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	authoring := svc.(components.AuthoringService)
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: "react-component-library:Button", Bump: "patch",
	})
	require.NoError(t, err)

	releaseBefore, err := repo.GetVersion(context.Background(), created.Component.ID, "1.0.0")
	require.NoError(t, err)
	releaseStoryPath := filepath.Join(root, "components", "Button", "versions", "1.0.0", "story.json")
	releaseStoryBefore, err := os.ReadFile(releaseStoryPath)
	require.NoError(t, err)
	writer := svc.(interface {
		UpdateContentAt(context.Context, string, string, components.WriteContentInput) (components.Content, error)
	})
	written, err := writer.UpdateContentAt(context.Background(), "react-component-library:Button", "story.json", components.WriteContentInput{
		Body: `{"schemaVersion":5,"kind":"component","stories":[{"id":"rendered","name":"Rendered"},{"id":"empty-state","name":"Empty state"}]}`,
	})
	require.NoError(t, err)
	require.Contains(t, written.SourcePath, draft.Version.Version)

	stories, err := svc.ListStories(context.Background(), components.StoryQuery{
		ComponentID: created.Component.ID,
		Version:     draft.Version.Version,
	})
	require.NoError(t, err)
	require.Len(t, stories, 1)
	contract, diagnostics := components.ParseStoryContract([]byte(stories[0].ContractJSON))
	require.Empty(t, components.StoryContractErrors(diagnostics))
	var gotIDs []string
	for _, story := range contract.Stories {
		gotIDs = append(gotIDs, story.ID)
	}
	require.Equal(t, []string{"rendered", "empty-state"}, gotIDs, "story-list projection must match the active draft contract written by content-set")

	releaseAfter, err := repo.GetVersion(context.Background(), created.Component.ID, "1.0.0")
	require.NoError(t, err)
	releaseStoryAfter, err := os.ReadFile(releaseStoryPath)
	require.NoError(t, err)
	require.Equal(t, releaseBefore.Files, releaseAfter.Files, "refreshing a draft story must leave released file records unchanged")
	require.Equal(t, releaseStoryBefore, releaseStoryAfter, "refreshing a draft story must leave released story.json bytes unchanged")
	require.Equal(t, "1.0.0", releaseAfter.Version)
}

func TestService_UpdateVersionContentAtRefusesReleasedVersion(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	_, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:Button", Slug: "Button", DisplayName: "Button",
		InitialVersion: "1.0.0", InitialSource: "export function Button() { return <button />; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)

	writer := svc.(interface {
		UpdateVersionContentAt(context.Context, string, string, string, components.WriteContentInput) (components.Content, error)
	})
	_, err = writer.UpdateVersionContentAt(context.Background(), "react-component-library:Button", "1.0.0", "story.json", components.WriteContentInput{
		Body: `{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[]}`,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "released component versions are immutable; create a draft first")
}

func TestService_ListAppliesDefaultLimit(t *testing.T) {
	repo := mocks.NewFakeRepository()
	svc := components.NewService(repo)
	ctx := context.Background()

	_, err := svc.Upsert(ctx, components.UpsertInput{LibraryID: "a"})
	require.NoError(t, err)
	_, err = svc.Upsert(ctx, components.UpsertInput{LibraryID: "b"})
	require.NoError(t, err)

	got, err := svc.List(ctx, components.SearchQuery{Limit: 0})
	require.NoError(t, err)
	require.Len(t, got, 2, "default limit should fetch all seeded rows")
}

func TestService_GetByLibraryIDPropagatesNotFound(t *testing.T) {
	repo := mocks.NewFakeRepository()
	svc := components.NewService(repo)
	_, err := svc.GetByLibraryID(context.Background(), "missing")
	var nf components.ErrComponentNotFound
	require.True(t, errors.As(err, &nf))
}

func TestService_GetAcceptsLibraryIDOrInternalID(t *testing.T) {
	repo := mocks.NewFakeRepository()
	svc := components.NewService(repo)

	created, err := svc.Upsert(context.Background(), components.UpsertInput{LibraryID: "react-component-library:Button"})
	require.NoError(t, err)

	byID, err := svc.Get(context.Background(), created.ID)
	require.NoError(t, err)
	byLibraryID, err := svc.Get(context.Background(), created.LibraryID)
	require.NoError(t, err)
	require.Equal(t, byID.ID, byLibraryID.ID)
}

func TestService_GetAcceptsCatalogID(t *testing.T) {
	repo := mocks.NewFakeRepository()
	svc := components.NewService(repo)

	created, err := svc.Upsert(context.Background(), components.UpsertInput{
		LibraryID: "react-component-library:Slider",
		CatalogID: "controls.slider",
	})
	require.NoError(t, err)

	byCatalogID, err := svc.Get(context.Background(), "controls.slider")
	require.NoError(t, err)
	require.Equal(t, created.ID, byCatalogID.ID)
}

func TestService_ReadsCurrentAndVersionedComponentEntries(t *testing.T) {
	ctx := context.Background()
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
		LibraryID: "react-component-library:ReadSurface", Slug: "ReadSurface", DisplayName: "Read Surface",
		InitialVersion: "1.0.0", InitialSource: "export function ReadSurface() { return <button>ready</button>; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)

	current, err := svc.GetContent(ctx, created.Component.ID)
	require.NoError(t, err)
	require.Contains(t, current.Body, "<button>ready</button>")
	require.NotEmpty(t, current.SHA256)

	story, err := svc.GetContentAt(ctx, "react-component-library:ReadSurface", "story.json")
	require.NoError(t, err)
	require.Contains(t, story.Body, `"schemaVersion"`)
	require.Equal(t, "story.json", filepath.Base(story.SourcePath))

	versions, err := svc.ListVersions(ctx, "react-component-library:ReadSurface", 10)
	require.NoError(t, err)
	require.Len(t, versions, 1)
	require.Equal(t, "1.0.0", versions[0].Version)

	version, err := svc.GetVersion(ctx, created.Component.ID, "1.0.0")
	require.NoError(t, err)
	require.Equal(t, versions[0].ID, version.ID)

	versionContent, err := svc.GetVersionContent(ctx, "react-component-library:ReadSurface", "1.0.0")
	require.NoError(t, err)
	require.Equal(t, current.Body, versionContent.Body)

	versionStory, err := svc.(interface {
		GetVersionContentAt(context.Context, string, string, string) (components.Content, error)
	}).GetVersionContentAt(ctx, created.Component.ID, "1.0.0", "story.json")
	require.NoError(t, err)
	require.Equal(t, story.Body, versionStory.Body)

	stories, err := svc.ListStories(ctx, components.StoryQuery{ComponentID: "react-component-library:ReadSurface", Version: "1.0.0"})
	require.NoError(t, err)
	require.NotEmpty(t, stories)
	require.Equal(t, created.Component.ID, stories[0].ComponentID)
}

func TestService_ReadOperationsReportMissingContentAndVersions(t *testing.T) {
	ctx := context.Background()
	repo := mocks.NewFakeRepository()
	withoutContent := components.NewService(repo)
	_, err := withoutContent.GetContent(ctx, "missing")
	require.ErrorContains(t, err, "ContentStore")

	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
		LibraryID: "react-component-library:MissingRead", Slug: "MissingRead", DisplayName: "Missing Read",
		InitialVersion: "1.0.0", InitialSource: "export function MissingRead() { return null; }",
		ScaffoldExamples: true,
	})
	require.NoError(t, err)

	_, err = svc.GetContentAt(ctx, created.Component.ID, "../outside.tsx")
	require.Error(t, err)
	var pathEscape components.ErrPathEscape
	require.ErrorAs(t, err, &pathEscape)

	_, err = svc.GetVersion(ctx, created.Component.ID, "9.9.9")
	require.Error(t, err)
	_, err = svc.GetVersionContent(ctx, created.Component.ID, "9.9.9")
	require.Error(t, err)
}

func TestService_UpdateManifestRepairsAuthoredComponentMissingFromIndex(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	assetRoot := filepath.Join(root, "components", "ControlBase")
	require.NoError(t, os.MkdirAll(filepath.Join(assetRoot, "versions", "1.0.0"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(assetRoot, "versions", "1.1.0"), 0o755))
	manifest := `{
  "libraryId": "react-component-library:ControlBase",
  "displayName": "Control Base",
  "description": "Shared control primitive.",
  "kind": "control",
  "latest": "1.1.0",
  "draft": "",
  "deprecatedVersions": ["1.0.0"],
  "tags": ["control"]
}
`
	require.NoError(t, os.WriteFile(filepath.Join(assetRoot, "component.json"), []byte(manifest), 0o600))
	for _, version := range []string{"1.0.0", "1.1.0"} {
		source := fmt.Sprintf(`/**
 * @libraryId react-component-library:ControlBase
 * @displayName Control Base
 * @description Shared control primitive.
 * @version %s
 * @tags ["control"]
 */
export function ControlBase() { return null; }
`, version)
		require.NoError(t, os.WriteFile(filepath.Join(assetRoot, "versions", version, "ControlBase.tsx"), []byte(source), 0o600))
	}

	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	updated, err := svc.UpdateComponentManifest(context.Background(), components.UpdateComponentManifestInput{
		ComponentID: "react-component-library:ControlBase",
		Entry:       "ControlBase.tsx",
	})
	require.NoError(t, err)
	require.Equal(t, "1.1.0", updated.LatestVersion)
	indexed, err := svc.Get(context.Background(), "react-component-library:ControlBase")
	require.NoError(t, err)
	require.Equal(t, "ControlBase.tsx", filepath.Base(indexed.SourcePath))

	raw, err := os.ReadFile(filepath.Join(assetRoot, "component.json"))
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Equal(t, "ControlBase.tsx", got["entry"])
	require.Equal(t, "1.1.0", got["latest"])
}

func TestAuthoringWorkflowBeginsChecksAndPublishesByLibraryID(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)

	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID:        "react-component-library:Button",
		Slug:             "Button",
		DisplayName:      "Button",
		InitialVersion:   "1.0.0",
		InitialSource:    `export function Button() { return <button>Save</button>; }`,
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	baselineDir := filepath.Join(root, "components", "Button", "versions", "1.0.0")
	companions := map[string][]byte{
		"story.tsx":                []byte("export function ButtonStory() { return null; }\n"),
		"experience-contract.json": []byte("{\"kind\":\"experience-component\"}\n"),
		"styles.css":               []byte(".button { display: inline-flex; }\n"),
		"focus-ring.svg":           []byte("<svg><circle r=\"2\" /></svg>\n"),
		"LICENSE":                  []byte("Button fixture license\n"),
	}
	for name, body := range companions {
		require.NoError(t, os.WriteFile(filepath.Join(baselineDir, name), body, 0o600))
	}

	baselineStory, err := os.ReadFile(filepath.Join(baselineDir, "story.json"))
	require.NoError(t, err)
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: created.Component.LibraryID,
		Bump:      "minor",
	})
	require.NoError(t, err)
	require.Equal(t, "1.1.0-draft.1", draft.Version.Version)
	require.Equal(t, "1.1.0-draft.1", draft.Component.DraftVersion)
	draftStoryPath := filepath.Join(root, "components", "Button", "versions", draft.Version.Version, "story.json")
	draftStory, err := os.ReadFile(draftStoryPath)
	require.NoError(t, err)
	require.Equal(t, baselineStory, draftStory, "begin must preserve authored companion artifacts")
	for name, body := range companions {
		copied, readErr := os.ReadFile(filepath.Join(root, "components", "Button", "versions", draft.Version.Version, name))
		require.NoError(t, readErr)
		if name == "experience-contract.json" {
			require.JSONEq(t, string(body), string(copied), "begin must preserve %s semantics", name)
			require.Equal(t, "\n", string(copied[len(copied)-1:]), "formatted contracts end with a newline")
		} else {
			require.Equal(t, body, copied, "begin must preserve %s byte-for-byte", name)
		}
	}
	writeValidDraftContract(t, root, "Button", created.Component.LibraryID, draft.Version.Version)

	authoredStory := []byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "args": {"fields": []},
  "environment": {"fixtures": []},
  "stories": [{"id":"primary","name":"Primary","args":{},"expect":[]}]
}
`)
	require.NoError(t, os.WriteFile(draftStoryPath, authoredStory, 0o600))
	checked, err := authoring.CheckComponentVersion(context.Background(), created.Component.LibraryID, draft.Version.Version)
	require.NoError(t, err)
	require.True(t, checked.Passed, checked.Checks)

	released, err := authoring.PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.NoError(t, err)
	require.Equal(t, "1.1.0", released.Version.Version)
	require.Equal(t, "1.1.0", released.Component.LatestVersion)
	require.Empty(t, released.Component.DraftVersion)
	require.NoDirExists(t, filepath.Join(root, "components", "Button", "versions", draft.Version.Version))
	releaseStory, err := os.ReadFile(filepath.Join(root, "components", "Button", "versions", "1.1.0", "story.json"))
	require.NoError(t, err)
	require.Equal(t, authoredStory, releaseStory, "publish must preserve the exact checked story contract")
	for name, body := range companions {
		copied, readErr := os.ReadFile(filepath.Join(root, "components", "Button", "versions", "1.1.0", name))
		require.NoError(t, readErr)
		if name == "experience-contract.json" {
			require.JSONEq(t, string(body), string(copied), "publish must preserve %s semantics", name)
		} else {
			require.Equal(t, body, copied, "publish must preserve %s byte-for-byte", name)
		}
	}
}

func TestAuthoringCheckRefreshesSelectedManifestBeforeResolvingDependencies(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)

	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID:        "react-component-library:EmptyState",
		Slug:             "EmptyState",
		DisplayName:      "Empty State",
		InitialVersion:   "1.0.0",
		InitialSource:    `export function EmptyState() { return <section />; }`,
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: created.Component.LibraryID,
		Bump:      "patch",
	})
	require.NoError(t, err)

	// Simulate an editor adding a version-local dependency after the draft was
	// indexed. Without the focused refresh, the stale registry row still
	// reports an empty dependency closure and the check incorrectly passes.
	lockPath := filepath.Join(root, "components", "EmptyState", "versions", draft.Version.Version, "dependencies.json")
	require.NoError(t, os.WriteFile(lockPath, []byte(`{"schemaVersion":1,"libraryId":"react-component-library:EmptyState","version":"`+draft.Version.Version+`","resolvedAt":"2026-08-27T00:00:00Z","dependencies":[{"libraryId":"react-component-library:MissingPrimitive","version":"1.0.0","rank":3}]}
`), 0o600))

	checked, err := authoring.CheckComponentVersion(context.Background(), created.Component.LibraryID, draft.Version.Version)
	require.NoError(t, err)
	require.False(t, checked.Passed)
	var dependencyFailure *components.ComponentVersionCheck
	for index := range checked.Checks {
		if checked.Checks[index].Stage == "dependencies" {
			dependencyFailure = &checked.Checks[index]
			break
		}
	}
	require.NotNil(t, dependencyFailure)
	require.Equal(t, "failed", dependencyFailure.Verdict)
}

func TestAuthoringCheckAddsTypeScriptForExactActiveDraftAndPreservesDiagnostics(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:TypecheckFixture", Slug: "TypecheckFixture", DisplayName: "Typecheck Fixture",
		InitialVersion: "1.0.0", InitialSource: `export function TypecheckFixture() { return <div />; }`, ScaffoldExamples: true,
	})
	require.NoError(t, err)
	draft, err := svc.(components.AuthoringService).BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
	require.NoError(t, err)

	var gotManifest, gotSource, gotComponent, gotVersion string
	components.SetTypeScriptChecker(svc, components.TypeScriptCheckerFunc(func(_ context.Context, manifest, source, component, version string) components.TypeScriptCheckResult {
		gotManifest, gotSource, gotComponent, gotVersion = manifest, source, component, version
		return components.TypeScriptCheckResult{Message: "error TS2322: Type 'string' is not assignable to type 'number'.", Remediation: "repair the reported compiler error"}
	}))
	checked, err := svc.(components.AuthoringService).CheckComponentVersion(context.Background(), created.Component.LibraryID, draft.Version.Version)
	require.NoError(t, err)
	require.False(t, checked.Passed)
	require.Equal(t, filepath.Join(root, "components", "TypecheckFixture", "component.json"), gotManifest)
	require.Equal(t, filepath.Join(root, "components", "TypecheckFixture", "versions", draft.Version.Version, "TypecheckFixture.tsx"), gotSource)
	require.Equal(t, "TypecheckFixture", gotComponent)
	require.Equal(t, draft.Version.Version, gotVersion)
	typeScript := checkByStage(t, checked.Checks, "typescript")
	require.Equal(t, "failed", typeScript.Verdict)
	require.Contains(t, typeScript.Message, "TS2322")
	require.Contains(t, typeScript.Remediation, "compiler error")

	released, err := svc.(components.AuthoringService).CheckComponentVersion(context.Background(), created.Component.LibraryID, "1.0.0")
	require.NoError(t, err)
	require.NotContains(t, stagesOf(released.Checks), "typescript", "released-version behavior keeps the existing stage list")
}

func TestAuthoringCheckTreatsTypeScriptRunnerFaultsAsNonPassing(t *testing.T) {
	for _, message := range []string{"TypeScript runner unavailable: node was not found", "TypeScript runner timed out after 3m"} {
		t.Run(message, func(t *testing.T) {
			repo := mocks.NewFakeRepository()
			root := t.TempDir()
			svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
			created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
				LibraryID: "react-component-library:RunnerFault", Slug: "RunnerFault", DisplayName: "Runner Fault",
				InitialVersion: "1.0.0", InitialSource: `export function RunnerFault() { return <div />; }`, ScaffoldExamples: true,
			})
			require.NoError(t, err)
			draft, err := svc.(components.AuthoringService).BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
			require.NoError(t, err)
			components.SetTypeScriptChecker(svc, components.TypeScriptCheckerFunc(func(context.Context, string, string, string, string) components.TypeScriptCheckResult {
				return components.TypeScriptCheckResult{Message: message, Remediation: "retry after restoring the runner"}
			}))
			checked, err := svc.(components.AuthoringService).CheckComponentVersion(context.Background(), created.Component.LibraryID, draft.Version.Version)
			require.NoError(t, err)
			require.False(t, checked.Passed)
			require.Equal(t, "failed", checkByStage(t, checked.Checks, "typescript").Verdict)
		})
	}
}

func checkByStage(t *testing.T, checks []components.ComponentVersionCheck, stage string) components.ComponentVersionCheck {
	t.Helper()
	for _, check := range checks {
		if check.Stage == stage {
			return check
		}
	}
	t.Fatalf("stage %q was not returned: %#v", stage, checks)
	return components.ComponentVersionCheck{}
}

func stagesOf(checks []components.ComponentVersionCheck) []string {
	stages := make([]string, 0, len(checks))
	for _, check := range checks {
		stages = append(stages, check.Stage)
	}
	return stages
}

func TestAuthoringDraftRewritesInheritedDependencyLockIdentity(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID:        "react-component-library:Stack",
		Slug:             "Stack",
		DisplayName:      "Stack",
		InitialVersion:   "1.0.0",
		InitialSource:    `export function Stack() { return <div />; }`,
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "Stack", "versions", "1.0.0", "dependencies.json"), []byte(`{
  "schemaVersion": 1,
  "libraryId": "react-component-library:Stack",
  "version": "1.0.0",
  "resolvedAt": "2026-08-27T00:00:00Z",
  "dependencies": []
}

`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "Stack", "versions", "1.0.0", "usage-contract.json"), []byte(`{
  "componentId": "react-component-library:Stack",
  "version": "1.0.0",
  "children": {"typicalCount": 1, "maximumCount": 1, "allowedChildComponents": []}
}
`), 0o600))

	draft, err := svc.(components.AuthoringService).BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: created.Component.LibraryID,
		Bump:      "patch",
	})
	require.NoError(t, err)
	lockBytes, err := os.ReadFile(filepath.Join(root, "components", "Stack", "versions", draft.Version.Version, "dependencies.json"))
	require.NoError(t, err)
	var lock struct {
		LibraryID string `json:"libraryId"`
		Version   string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(lockBytes, &lock))
	require.Equal(t, created.Component.LibraryID, lock.LibraryID)
	require.Equal(t, draft.Version.Version, lock.Version)
	contractBytes, err := os.ReadFile(filepath.Join(root, "components", "Stack", "versions", draft.Version.Version, "usage-contract.json"))
	require.NoError(t, err)
	var contract struct {
		ComponentID string `json:"componentId"`
		Version     string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(contractBytes, &contract))
	require.Equal(t, created.Component.LibraryID, contract.ComponentID)
	require.Equal(t, draft.Version.Version, contract.Version)
}

func TestDraftPublishRejectsMissingOrStaleUsageContractIdentity(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(string, string) string
		remove bool
		valid  bool
	}{
		{name: "stale component id", mutate: func(_, version string) string {
			return `{"componentId":"react-component-library:Other","version":"` + version + `"}`
		}},
		{name: "stale version", mutate: func(id, _ string) string { return `{"componentId":"` + id + `","version":"1.0.0"}` }},
		{name: "missing contract", remove: true},
		{name: "current identity", mutate: func(id, version string) string { return `{"componentId":"` + id + `","version":"` + version + `"}` }, valid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := mocks.NewFakeRepository()
			root := t.TempDir()
			svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
			created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
				LibraryID: "react-component-library:Stack", Slug: "Stack", DisplayName: "Stack",
				InitialVersion: "1.0.0", InitialSource: `export function Stack() { return <div />; }`, ScaffoldExamples: true,
			})
			require.NoError(t, err)
			latestContract := filepath.Join(root, "components", "Stack", "versions", "1.0.0", "usage-contract.json")
			require.NoError(t, os.WriteFile(latestContract, []byte(`{"componentId":"react-component-library:Stack","version":"1.0.0"}`), 0o600))
			authoring := svc.(components.AuthoringService)
			draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
			require.NoError(t, err)
			contractPath := filepath.Join(root, "components", "Stack", "versions", draft.Version.Version, "usage-contract.json")
			if test.remove {
				require.NoError(t, os.Remove(contractPath))
			} else {
				require.NoError(t, os.WriteFile(contractPath, []byte(test.mutate(created.Component.LibraryID, draft.Version.Version)), 0o600))
			}
			checked, err := authoring.CheckComponentVersion(context.Background(), created.Component.LibraryID, draft.Version.Version)
			require.NoError(t, err)
			_, err = authoring.PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: created.Component.LibraryID})
			if test.valid {
				require.True(t, checked.Passed, checked.Checks)
				require.NoError(t, err)
			} else {
				require.False(t, checked.Passed)
				require.Equal(t, "failed", checkByStage(t, checked.Checks, "usage-contract").Verdict)
				var failed components.ErrVersionCheckFailed
				require.ErrorAs(t, err, &failed)
			}
		})
	}
}

func TestAuthoringVersionCopiesRewriteExperienceStoryRef(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)

	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID:        "react-component-library:Panel",
		Slug:             "Panel",
		DisplayName:      "Panel",
		InitialVersion:   "1.0.0",
		InitialSource:    `export function Panel() { return <section />; }`,
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	baselineContract := filepath.Join(root, "components", "Panel", "versions", "1.0.0", "experience-contract.json")
	require.NoError(t, os.WriteFile(baselineContract, []byte(`{
  "kind": "experience-component",
  "component": {"storyRef": "../../library/components/Panel/versions/1.0.0/story.json"}
}
`), 0o600))

	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{
		Component: created.Component.LibraryID,
		Bump:      "patch",
	})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "Panel", created.Component.LibraryID, draft.Version.Version)
	draftContract, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", draft.Version.Version, "experience-contract.json"))
	require.NoError(t, err)
	require.Contains(t, string(draftContract), "/versions/1.0.1-draft.1/story.json")
	require.NotContains(t, string(draftContract), "/versions/1.0.0/story.json")

	released, err := authoring.PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: created.Component.LibraryID})
	require.NoError(t, err)
	releaseContract, err := os.ReadFile(filepath.Join(root, "components", "Panel", "versions", released.Version.Version, "experience-contract.json"))
	require.NoError(t, err)
	require.Contains(t, string(releaseContract), "/versions/1.0.1/story.json")
	require.NotContains(t, string(releaseContract), "/versions/1.0.1-draft.1/story.json")
}

// realLibraryRoot lays out a library inside a repository that owns the
// scenario-level experience tree, the shape of the production library, so a
// test exercises the real write path rather than the isolated-fixture one.
func realLibraryRoot(t *testing.T) string {
	t.Helper()
	repoRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repoRoot, "templates", "design", "_base"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, "templates", "design", "_base", "tokens.css"), []byte(":root {}"), 0o644))
	root := filepath.Join(repoRoot, "scenarios", "react-component-library", "library")
	require.NoError(t, os.MkdirAll(root, 0o755))
	return root
}

func TestIngestInTheRealLibraryRejectsCarryingAVersionLocalExperienceContract(t *testing.T) {
	root := realLibraryRoot(t)
	svc := components.NewServiceWithContent(mocks.NewFakeRepository(), components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(_ context.Context, _, sourceFile string) ([]byte, error) {
		if sourceFile == "ui/src/components/Panel.tsx" {
			return []byte(`export default function Panel() { return <div>Panel</div>; }`), nil
		}
		return []byte(`{"kind":"experience-component"}`), nil
	}))
	input := components.IngestComponentInput{Scenario: "demo", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", DisplayName: "Panel"}

	input.ExperienceContractPath = "experience/components/panel.json"
	_, err := svc.IngestComponent(context.Background(), input)
	require.ErrorContains(t, err, "experience/components/panel.json", "the harvest must say where the contract belongs instead of dropping it")
	require.NoDirExists(t, filepath.Join(root, "components", "panel"), "a rejected harvest writes nothing")

	input.ExperienceContractPath = ""
	ingested, err := svc.IngestComponent(context.Background(), input)
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(root, "components", "panel", "versions", ingested.DraftVersion, "experience-contract.json"))
}

func TestAuthoringDraftInTheRealLibraryDoesNotCopyAVersionLocalExperienceContract(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := realLibraryRoot(t)
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)

	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:Panel", Slug: "Panel", DisplayName: "Panel", InitialVersion: "1.0.0",
		InitialSource: `export function Panel() { return <section />; }`, ScaffoldExamples: true,
	})
	require.NoError(t, err)
	released := filepath.Join(root, "components", "Panel", "versions", "1.0.0", "experience-contract.json")
	require.NoError(t, os.WriteFile(released, []byte(`{"kind":"experience-component"}`), 0o600), "a released version may still carry a legacy copy")

	draft, err := authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "patch"})
	require.NoError(t, err)

	require.NoFileExists(t, filepath.Join(root, "components", "Panel", "versions", draft.Version.Version, "experience-contract.json"))
	require.FileExists(t, released, "releases are immutable; the existing copy is left alone")
}

func TestAuthoringBeginRollsBackFilesystemAndManifestWhenIndexingFails(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)
	created, err := svc.InitializeComponent(context.Background(), components.InitializeComponentInput{
		LibraryID: "react-component-library:Button", Slug: "Button", DisplayName: "Button", InitialVersion: "1.0.0", ScaffoldExamples: true,
	})
	require.NoError(t, err)

	repo.UpsertErr = errors.New("injected index failure")
	_, err = authoring.BeginComponentVersion(context.Background(), components.BeginComponentVersionInput{Component: created.Component.LibraryID, Bump: "minor"})
	require.ErrorContains(t, err, "injected index failure")
	require.NoDirExists(t, filepath.Join(root, "components", "Button", "versions", "1.1.0-draft.1"))
	manifest, readErr := os.ReadFile(filepath.Join(root, "components", "Button", "component.json"))
	require.NoError(t, readErr)
	require.Contains(t, string(manifest), `"latest": "1.0.0"`)
	require.NotContains(t, string(manifest), `1.1.0-draft.1`)
}

func TestService_ValidateStyleFitFoldsAffinityVerdicts(t *testing.T) {
	tests := []struct {
		name     string
		style    string
		wantKind components.StyleFitVerdictKind
		wantAff  components.DesignAffinity
		wantText string
	}{
		{
			name:     "native is ok",
			style:    "vrooli-default",
			wantKind: components.StyleFitVerdictOK,
			wantAff:  components.DesignAffinityNative,
			wantText: "token-native baseline",
		},
		{
			name:     "compatible is ok with info detail",
			style:    "vrooli-conversion-landing",
			wantKind: components.StyleFitVerdictOK,
			wantAff:  components.DesignAffinityCompatible,
			wantText: "compatible",
		},
		{
			name:     "discouraged is warn",
			style:    "vrooli-data-dense",
			wantKind: components.StyleFitVerdictWarn,
			wantAff:  components.DesignAffinityDiscouraged,
			wantText: "too sparse",
		},
		{
			name:     "undeclared style is info",
			style:    "vrooli-editorial",
			wantKind: components.StyleFitVerdictInfo,
			wantText: "declares no affinity",
		},
		{
			name:     "missing scenario style is warn",
			style:    "",
			wantKind: components.StyleFitVerdictWarn,
			wantText: "does not declare generation.design.id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := mocks.NewFakeRepository()
			c := seedStyleFitComponent(t, repo)
			svc := components.NewServiceWithScenarioReader(repo, serviceJSONReaderFunc(func(context.Context, string) ([]byte, error) {
				if tt.style == "" {
					return []byte(`{"generation":{"design":{}}}`), nil
				}
				return []byte(`{"generation":{"design":{"id":"` + tt.style + `"}}}`), nil
			}))

			got, err := svc.ValidateStyleFit(context.Background(), c.ID, "1.0.0", "demo")
			require.NoError(t, err)
			require.Equal(t, tt.wantKind, got.Kind)
			require.Equal(t, tt.wantAff, got.Affinity)
			require.Equal(t, c.ID, got.ComponentID)
			require.Equal(t, "1.0.0", got.Version)
			require.Equal(t, "demo", got.Scenario)
			require.Equal(t, tt.style, got.ScenarioStyle)
			require.Contains(t, got.Detail, tt.wantText)
		})
	}
}

func TestService_ValidateStyleFitRequiresScenarioReader(t *testing.T) {
	repo := mocks.NewFakeRepository()
	c := seedStyleFitComponent(t, repo)
	svc := components.NewService(repo)

	_, err := svc.ValidateStyleFit(context.Background(), c.ID, "1.0.0", "demo")
	require.ErrorContains(t, err, "service.json reader not configured")
}

func TestFSServiceJSONReaderGuardsTraversal(t *testing.T) {
	reader := components.NewFSServiceJSONReader(t.TempDir())
	_, err := reader.Read(context.Background(), "../demo")
	require.ErrorContains(t, err, "invalid scenario name")
}

// TestFSServiceJSONReaderResolvesTemplateScenarioKey covers the template
// adoption key form "../templates/scenarios/<id>": it must resolve next to
// the scenarios root (so reapply against a vendored template copy can run
// style-fit) while still rejecting traversal inside the template id.
func TestFSServiceJSONReaderResolvesTemplateScenarioKey(t *testing.T) {
	repoRoot := t.TempDir()
	scenariosRoot := filepath.Join(repoRoot, "scenarios")
	serviceDir := filepath.Join(repoRoot, "templates", "scenarios", "react-vite", ".vrooli")
	require.NoError(t, os.MkdirAll(scenariosRoot, 0o755))
	require.NoError(t, os.MkdirAll(serviceDir, 0o755))
	payload := []byte(`{"generation":{"design":{"id":"vrooli-default"}}}`)
	require.NoError(t, os.WriteFile(filepath.Join(serviceDir, "service.json"), payload, 0o600))

	reader := components.NewFSServiceJSONReader(scenariosRoot)

	got, err := reader.Read(context.Background(), "../templates/scenarios/react-vite")
	require.NoError(t, err)
	require.Equal(t, payload, got)

	_, err = reader.Read(context.Background(), "../templates/scenarios/../../secrets")
	require.ErrorContains(t, err, "invalid scenario name")
	_, err = reader.Read(context.Background(), "../templates/scenarios/react-vite/nested")
	require.ErrorContains(t, err, "invalid scenario name")
}

func TestService_IngestComponentCreatesIndexedDraftAndReportsFindings(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(_ context.Context, scenario, sourceFile string) ([]byte, error) {
		require.Equal(t, "web-console", scenario)
		require.Equal(t, "ui/src/components/DrawerShell.tsx", sourceFile)
		return []byte(`import { useNavigate } from "react-router-dom";
export default function DrawerShell({ className }) { const navigate = useNavigate(); return <div className={className} onClick={() => navigate("/")} />; }`), nil
	}))

	got, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/DrawerShell.tsx", Slug: "drawer-shell",
		DisplayName: "Drawer Shell", Tags: []string{"overlay"},
	})
	require.NoError(t, err)
	require.Equal(t, "0.1.0-draft.1", got.DraftVersion)
	require.Equal(t, "react-component-library:drawer-shell", got.Component.LibraryID)
	require.Equal(t, got.DraftVersion, got.Component.DraftVersion)
	require.FileExists(t, filepath.Join(root, got.ManifestPath))
	require.FileExists(t, filepath.Join(root, got.SourcePath))
	require.Contains(t, got.ChecklistPath, "de-scenario-ification")
	require.Len(t, got.Findings, 1)
}

func TestService_IngestComponentRefusesUtilityClasses(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	source := `export default function Panel() { return <div className="z-wc-drawer" />; }`
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(context.Context, string, string) ([]byte, error) {
		return []byte(source), nil
	}))

	_, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel",
	})
	require.ErrorContains(t, err, "z-wc-drawer")
	require.ErrorContains(t, err, "DrawerShell/1.1.2")

	source = `export default function Panel({ className }) { return <div className={className} style={{ zIndex: "var(--layer-drawer)" }} />; }`
	_, err = svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel",
	})
	require.NoError(t, err)
}

// TestService_IngestScaffoldsCatalogMetadataContract asserts a fresh harvest
// lands catalog-complete: the manifest carries slot, category, and tags (slot
// and category defaulted when the harvester omits them), and every created
// version folder ships a story.json stub. This is the contract that keeps
// harvested drafts indistinguishable from authored components at ingest time.
func TestService_IngestScaffoldsCatalogMetadataContract(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(_ context.Context, _, _ string) ([]byte, error) {
		return []byte(`export default function Panel({ className }) { return <div className={className}>Panel</div>; }`), nil
	}))

	got, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel",
		DisplayName: "Panel", Tags: []string{"surface"},
		// Slot and Category deliberately omitted: the scaffold must default them.
	})
	require.NoError(t, err)

	manifestRaw, err := os.ReadFile(filepath.Join(root, got.ManifestPath))
	require.NoError(t, err)
	var mf struct {
		Slot     string   `json:"slot"`
		Category string   `json:"category"`
		Tags     []string `json:"tags"`
	}
	require.NoError(t, json.Unmarshal(manifestRaw, &mf))
	require.Equal(t, "ui-pattern", mf.Slot)
	require.Equal(t, "uncategorized", mf.Category)
	require.Equal(t, []string{"surface"}, mf.Tags)

	// A new asset is a draft only; the draft carries the story stub.
	storyRaw, err := os.ReadFile(filepath.Join(root, "components", "panel", "versions", got.DraftVersion, "story.json"))
	require.NoError(t, err, "story.json missing for version %s", got.DraftVersion)
	require.Contains(t, string(storyRaw), `"role": "anatomy"`)
	require.Contains(t, string(storyRaw), `"id": "anatomy"`)
}

// TestService_IngestNewComponentPublishesItsDraftAsTheFirstRelease is the
// regression for ingest writing a baseline release beside its draft: the
// draft then mapped onto the existing release and could never publish, and
// the baseline had no provenance record. A new asset must start as a draft
// only, publish to the version ingest named, and record that publish.
func TestService_IngestNewComponentPublishesItsDraftAsTheFirstRelease(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(context.Context, string, string) ([]byte, error) {
		return []byte(`export default function Panel({ className }) { return <div className={className}>Panel</div>; }`), nil
	}))

	got, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", Version: "1.0.0", Slot: "ui-primitive",
	})
	require.NoError(t, err)
	require.Equal(t, "1.0.0-draft.1", got.DraftVersion)
	writeValidDraftContract(t, root, "panel", got.Component.LibraryID, got.DraftVersion)
	require.Empty(t, got.Component.LatestVersion)
	require.Equal(t, got.DraftVersion, got.Component.DraftVersion)
	entries, err := os.ReadDir(filepath.Join(root, "components", "panel", "versions"))
	require.NoError(t, err)
	require.Len(t, entries, 1, "a new asset must not get a release before its draft is published")

	published, err := svc.(components.AuthoringService).PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: got.Component.LibraryID})
	require.NoError(t, err)
	require.Equal(t, "1.0.0", published.Version.Version)
	require.Equal(t, "1.0.0", published.Component.LatestVersion)
	require.Empty(t, published.Component.DraftVersion)
	ledger, err := os.ReadFile(filepath.Join(root, "release-provenance.json"))
	require.NoError(t, err)
	require.Contains(t, string(ledger), `"draftVersion": "1.0.0-draft.1"`)

	// A re-harvest defaults to the next patch, and refuses a version that is
	// not newer than the release, since that draft could never publish.
	reharvested, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", Slot: "ui-primitive",
	})
	require.NoError(t, err)
	require.Equal(t, "1.0.1-draft.1", reharvested.DraftVersion)
}

func TestService_IngestRefusesStaleVersionAndUnknownSlotWithoutWriting(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(context.Context, string, string) ([]byte, error) {
		return []byte(`export default function Panel({ className }) { return <div className={className}>Panel</div>; }`), nil
	}))

	_, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", Slot: "data-display.panel",
	})
	require.ErrorContains(t, err, "ui-primitive")
	require.NoDirExists(t, filepath.Join(root, "components", "panel"))

	got, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", Version: "1.0.0",
	})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "panel", got.Component.LibraryID, got.DraftVersion)
	_, err = svc.(components.AuthoringService).PublishComponentVersion(context.Background(), components.PublishComponentVersionInput{Component: got.Component.LibraryID})
	require.NoError(t, err)
	_, err = svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", Version: "1.0.0",
	})
	require.ErrorContains(t, err, "must be newer")
}

func TestService_IngestTransfersExplicitExperienceContractIntoReleasedVersion(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	contract := `{"kind":"experience-component","component":{"id":"panel"},"states":[]}`
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(_ context.Context, _, sourceFile string) ([]byte, error) {
		switch sourceFile {
		case "ui/src/components/Panel.tsx":
			return []byte(`export default function Panel() { return <div>Panel</div>; }`), nil
		case "experience/components/panel.json":
			return []byte(contract), nil
		default:
			return nil, os.ErrNotExist
		}
	}))

	ingested, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "demo", SourceFile: "ui/src/components/Panel.tsx", Slug: "panel", DisplayName: "Panel",
		ExperienceContractPath: "experience/components/panel.json",
	})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "panel", ingested.Component.LibraryID, ingested.DraftVersion)
	draftPath := filepath.Join(root, "components", "panel", "versions", ingested.DraftVersion, "experience-contract.json")
	require.FileExists(t, draftPath)
	draftContract, err := os.ReadFile(draftPath)
	require.NoError(t, err)
	require.JSONEq(t, contract, string(draftContract))
	require.Equal(t, "\n", string(draftContract[len(draftContract)-1:]))

	component, err := svc.GetByLibraryID(context.Background(), ingested.Component.LibraryID)
	require.NoError(t, err)
	_, err = svc.CreateComponentVersion(context.Background(), components.CreateComponentVersionInput{ComponentID: component.ID, Version: "1.0.0", FromVersion: ingested.DraftVersion, Intent: components.VersionIntentRelease})
	require.NoError(t, err)
	releasePath := filepath.Join(root, "components", "panel", "versions", "1.0.0", "experience-contract.json")
	releaseContract, err := os.ReadFile(releasePath)
	require.NoError(t, err)
	require.JSONEq(t, contract, string(releaseContract))
	require.Equal(t, "\n", string(releaseContract[len(releaseContract)-1:]))
}

func TestService_IngestComponentCopiesRelativeImportClosureAsOneVersionUnit(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	sources := map[string]string{
		"ui/src/components/DrawerShell.tsx": `import { useFocusTrap } from "../hooks/useFocusTrap";
import { useEscapeKey } from "../hooks/useEscapeKey";
export function DrawerShell() { useFocusTrap(); useEscapeKey(); return <div role="dialog" aria-modal="true" />; }`,
		"ui/src/hooks/useFocusTrap.ts": `export function useFocusTrap() { window.addEventListener("keydown", () => {}); }`,
		"ui/src/hooks/useEscapeKey.ts": `export function useEscapeKey() { return undefined; }`,
	}
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(_ context.Context, scenario, sourceFile string) ([]byte, error) {
		require.Equal(t, "web-console", scenario)
		body, ok := sources[sourceFile]
		if !ok {
			return nil, errors.New("not found")
		}
		return []byte(body), nil
	}))

	got, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/DrawerShell.tsx", Slug: "drawer-shell", DisplayName: "DrawerShell",
	})
	require.NoError(t, err)
	draft, err := svc.GetVersion(context.Background(), got.Component.ID, got.DraftVersion)
	require.NoError(t, err)
	// story.json is a Preview contract and is exposed in the Files tab, but it
	// is not part of the production source/adoption closure. The parity report
	// remains limited to the three source files copied from the origin.
	require.Len(t, draft.Files, 4)
	require.NotNil(t, draft.ParityReport)
	require.Empty(t, draft.ParityReport.Findings)
	require.Equal(t, []string{"DrawerShell.tsx", "useEscapeKey.ts", "useFocusTrap.ts"}, draft.ParityReport.OriginFiles)
	require.Equal(t, []string{"DrawerShell.tsx", "useEscapeKey.ts", "useFocusTrap.ts", "story.json"}, []string{draft.Files[0].Path, draft.Files[1].Path, draft.Files[2].Path, draft.Files[3].Path})
	require.True(t, draft.Files[0].IsEntry)
	require.Contains(t, draft.Files[0].Content, `from "./useFocusTrap"`)
	require.FileExists(t, filepath.Join(root, "components", "drawer-shell", "versions", got.DraftVersion, "useFocusTrap.ts"))
	require.FileExists(t, filepath.Join(root, "components", "drawer-shell", "versions", got.DraftVersion, "useEscapeKey.ts"))

	reharvested, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{
		Scenario: "web-console", SourceFile: "ui/src/components/DrawerShell.tsx", Slug: "drawer-shell", DisplayName: "DrawerShell", Version: "1.0.0",
	})
	require.NoError(t, err)
	require.Equal(t, "1.0.0-draft.1", reharvested.DraftVersion)
	require.Equal(t, got.Component.ID, reharvested.Component.ID)
	require.FileExists(t, filepath.Join(root, "components", "drawer-shell", "versions", reharvested.DraftVersion, "useFocusTrap.ts"))
}

func TestIngestBehaviorInventoryFlagsHistoricalFocusTrapLoss(t *testing.T) {
	origin := `import { useFocusTrap } from "../hooks/useFocusTrap";
export function Drawer() { return <div role="dialog" aria-modal="true" onKeyDown={() => {}} /> }`
	harvested := `export function Drawer() { return <div role="dialog" /> }`
	findings := components.BehaviorLossFindings(origin, harvested, "Drawer.tsx")
	require.Len(t, findings, 3)
	require.Contains(t, findings[0].Code, "behavior-lost")
}

// TestService_IngestBlocksBehaviorLossUnlessAccepted is the permanent
// planted-error calibration for the origin-parity gate. It reconstructs the
// historical DrawerShell failure: a focus-trap hook reachable only through an
// app-alias import the harvest cannot carry, so the listener behavior is
// dropped. The gate must fail the harvest naming the dropped listener, and
// must only proceed when the caller explicitly accepts the loss — recording
// the named losses as an acknowledged parity report.
func TestService_IngestBlocksBehaviorLossUnlessAccepted(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	sources := map[string]string{
		"ui/src/components/DrawerShell.tsx": `import { useFocusTrap } from "@/hooks/useFocusTrap";
export function DrawerShell() { useFocusTrap(); return <div role="dialog" aria-modal="true" />; }`,
		"ui/src/hooks/useFocusTrap.ts": `export function useFocusTrap() { window.addEventListener("keydown", () => {}); }`,
	}
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(_ context.Context, _ string, sourceFile string) ([]byte, error) {
		body, ok := sources[sourceFile]
		if !ok {
			return nil, errors.New("not found: " + sourceFile)
		}
		return []byte(body), nil
	}))

	in := components.IngestComponentInput{Scenario: "web-console", SourceFile: "ui/src/components/DrawerShell.tsx", Slug: "drawer-shell", DisplayName: "Drawer Shell"}

	// (a) Without the override the harvest is blocked and names the loss.
	_, err := svc.IngestComponent(context.Background(), in)
	var loss components.ErrHarvestBehaviorLoss
	require.True(t, errors.As(err, &loss), "expected ErrHarvestBehaviorLoss, got %v", err)
	require.NotEmpty(t, loss.Findings)
	require.Contains(t, err.Error(), "addEventListener")
	require.Contains(t, err.Error(), "accept-behavior-loss")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(components.ToConnectError(err)))
	// A blocked harvest creates nothing.
	_, notFoundErr := svc.GetByLibraryID(context.Background(), "react-component-library:drawer-shell")
	require.True(t, errors.As(notFoundErr, &components.ErrComponentNotFound{}))

	// (b) With the override the harvest proceeds and records the losses.
	accepted := in
	accepted.AcceptBehaviorLoss = true
	got, err := svc.IngestComponent(context.Background(), accepted)
	require.NoError(t, err)
	require.NotEmpty(t, got.ParityReport.Findings)
	require.True(t, got.ParityReport.Acknowledged)

	draft, err := svc.GetVersion(context.Background(), got.Component.ID, got.DraftVersion)
	require.NoError(t, err)
	require.NotNil(t, draft.ParityReport)
	require.True(t, draft.ParityReport.Acknowledged)
	require.NotEmpty(t, draft.ParityReport.Findings)
	require.Contains(t, draft.ParityReport.Findings[0].Message, "addEventListener")

	// The acceptance is durable on the version's parity.json audit trail.
	raw, err := os.ReadFile(filepath.Join(root, "components", "drawer-shell", "versions", got.DraftVersion, "parity.json"))
	require.NoError(t, err)
	var onDisk components.IngestParityReport
	require.NoError(t, json.Unmarshal(raw, &onDisk))
	require.True(t, onDisk.Acknowledged)
	require.NotEmpty(t, onDisk.Findings)
}

func TestService_CreateComponentVersionRequiresExplicitParityWaiver(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(context.Context, string, string) ([]byte, error) {
		return []byte(`export function DrawerShell() { return <div /> }`), nil
	}))
	created, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{Scenario: "web-console", SourceFile: "ui/src/components/DrawerShell.tsx", Slug: "drawer-shell"})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "drawer-shell", created.Component.LibraryID, created.DraftVersion)
	report := components.IngestParityReport{Findings: []components.IngestFinding{{Code: "behavior-lost", Message: "fixture loss"}}}
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "drawer-shell", "versions", created.DraftVersion, "parity.json"), raw, 0o600))
	_, err = components.NewIndexer(repo, root, nil).Run(context.Background())
	require.NoError(t, err)
	c, err := svc.GetByLibraryID(context.Background(), created.Component.LibraryID)
	require.NoError(t, err)
	_, err = svc.CreateComponentVersion(context.Background(), components.CreateComponentVersionInput{ComponentID: c.ID, Version: "1.0.0", FromVersion: created.DraftVersion, Intent: components.VersionIntentRelease})
	var waiver components.ErrParityWaiverRequired
	require.True(t, errors.As(err, &waiver))
	got, err := svc.CreateComponentVersion(context.Background(), components.CreateComponentVersionInput{ComponentID: c.ID, Version: "1.0.0", FromVersion: created.DraftVersion, Intent: components.VersionIntentRelease, AcknowledgeParityWaiver: true})
	require.NoError(t, err)
	require.NotNil(t, got.Version.ParityReport)
	require.True(t, got.Version.ParityReport.Acknowledged)
}

func TestService_CreateComponentVersionPreservesOperatorParityReport(t *testing.T) {
	repo := mocks.NewFakeRepository()
	root := t.TempDir()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	components.SetScenarioSourceReader(svc, scenarioSourceReaderFunc(func(context.Context, string, string) ([]byte, error) {
		return []byte(`export function MarkdownRenderer() { return <div /> }`), nil
	}))
	created, err := svc.IngestComponent(context.Background(), components.IngestComponentInput{Scenario: "react-component-library", SourceFile: "ui/src/MarkdownRenderer.tsx", Slug: "markdown-renderer"})
	require.NoError(t, err)
	writeValidDraftContract(t, root, "markdown-renderer", created.Component.LibraryID, created.DraftVersion)
	want := &components.IngestParityReport{
		OriginFiles:    []string{"scenarios/web-console/ui/src/components/markdown/MarkdownRenderer.tsx"},
		HarvestedFiles: []string{"MarkdownRenderer.tsx"},
	}
	got, err := svc.CreateComponentVersion(context.Background(), components.CreateComponentVersionInput{
		ComponentID:  created.Component.ID,
		Version:      "1.0.0",
		FromVersion:  created.DraftVersion,
		Intent:       components.VersionIntentRelease,
		ParityReport: want,
	})
	require.NoError(t, err)
	require.Equal(t, want.OriginFiles, got.Version.ParityReport.OriginFiles)
	require.Equal(t, want.HarvestedFiles, got.Version.ParityReport.HarvestedFiles)
}

func seedStyleFitComponent(t *testing.T, repo *mocks.FakeRepository) components.Component {
	t.Helper()
	c, err := repo.UpsertManifest(context.Background(), components.IndexManifestInput{
		Manifest: components.ComponentManifest{
			LibraryID:     "react-component-library:Button",
			DisplayName:   "Button",
			LatestVersion: "1.0.0",
			DesignStyles: []components.ComponentDesignAffinity{
				{StyleID: "vrooli-default", Affinity: components.DesignAffinityNative, Reason: "token-native baseline"},
				{StyleID: "vrooli-conversion-landing", Affinity: components.DesignAffinityCompatible},
				{StyleID: "vrooli-data-dense", Affinity: components.DesignAffinityDiscouraged, Reason: "too sparse"},
			},
		},
		Versions: []components.ComponentVersion{{Version: "1.0.0"}},
	})
	require.NoError(t, err)
	return c
}

type serviceJSONReaderFunc func(context.Context, string) ([]byte, error)

func (f serviceJSONReaderFunc) Read(ctx context.Context, scenario string) ([]byte, error) {
	return f(ctx, scenario)
}

type scenarioSourceReaderFunc func(context.Context, string, string) ([]byte, error)

func (f scenarioSourceReaderFunc) Read(ctx context.Context, scenario, sourceFile string) ([]byte, error) {
	return f(ctx, scenario, sourceFile)
}

func TestAuthoringSuccessorPreservesAlteredHistoricalRelease(t *testing.T) {
	repo, _ := newComponentsDB(t)
	root := t.TempDir()
	ctx := context.Background()
	svc := components.NewServiceWithContent(repo, components.NewFSContentStore(root))
	authoring := svc.(components.AuthoringService)
	created, err := svc.InitializeComponent(ctx, components.InitializeComponentInput{
		LibraryID: "react-component-library:Button", Slug: "Button", DisplayName: "Button", InitialVersion: "1.0.0", ScaffoldExamples: true,
	})
	require.NoError(t, err)
	original, err := repo.GetVersion(ctx, created.Component.ID, "1.0.0")
	require.NoError(t, err)
	source := filepath.Join(root, original.SourcePath)
	changed := original.Content + "\n// Existing working-tree migration.\n"
	require.NoError(t, os.WriteFile(source, []byte(changed), 0o600))

	// A full refresh continues to refuse unrecorded changes to released bytes.
	_, err = components.NewIndexer(repo, root, nil).IndexManifest(ctx, created.Component.ManifestPath)
	require.ErrorContains(t, err, "immutable")
	draft, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: created.Component.ID, Bump: "patch"})
	require.NoError(t, err)
	require.Contains(t, draft.Version.Content, "Existing working-tree migration")
	writeValidDraftContract(t, root, "Button", "react-component-library:Button", draft.Version.Version)
	published, err := authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: created.Component.ID})
	require.NoError(t, err)
	require.Equal(t, "1.0.1", published.Version.Version)
	require.Contains(t, published.Version.Content, "Existing working-tree migration")
	preserved, err := repo.GetVersion(ctx, created.Component.ID, "1.0.0")
	require.NoError(t, err)
	require.Equal(t, original.Content, preserved.Content)
	require.Equal(t, original.ContentSHA256, preserved.ContentSHA256)
	actual, err := os.ReadFile(source)
	require.NoError(t, err)
	require.Equal(t, changed, string(actual), "authoring never rewrites the historical file")
	check, err := authoring.CheckComponentVersion(ctx, created.Component.ID, "1.0.0")
	require.NoError(t, err)
	require.False(t, check.Passed, "checking the altered historical release must still fail")
	_, err = components.NewIndexer(repo, root, nil).IndexManifest(ctx, created.Component.ManifestPath)
	require.ErrorContains(t, err, "immutable")
}
