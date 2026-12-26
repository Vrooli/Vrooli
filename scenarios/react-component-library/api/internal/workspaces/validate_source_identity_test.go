package workspaces

import (
	"testing"

	"github.com/stretchr/testify/require"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
)

func TestWorkspacePageSourceIdentityAcceptsLegacyAndValidIdentity(t *testing.T) {
	legacy := sourceIdentityValidationWorkspace(nil)
	require.Empty(t, validationIssues(legacy), "legacy pages without source identity remain valid")

	identity := validWorkspacePageSourceIdentity()
	identity.SourceRevision = "git:abc123"
	identity.SourceBuildId = "build-2026-12"
	require.Empty(t, validationIssues(sourceIdentityValidationWorkspace(identity)))
	identity.MappedPageDigestSha256 = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	require.Empty(t, validationIssues(sourceIdentityValidationWorkspace(identity)))
}

func TestWorkspacePageSourceIdentityRejectsInvalidFields(t *testing.T) {
	tests := []struct {
		name string
		path string
		edit func(*workspacev1.WorkspacePageSourceIdentity)
	}{
		{name: "schema version", path: "schema_version", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.SchemaVersion = "v2" }},
		{name: "kind", path: "kind", edit: func(v *workspacev1.WorkspacePageSourceIdentity) {
			v.Kind = workspacev1.WorkspacePageSourceKind_WORKSPACE_PAGE_SOURCE_KIND_UNSPECIFIED
		}},
		{name: "relative URI", path: "source_uri", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.SourceUri = "/relative/path" }},
		{name: "unsupported URI scheme", path: "source_uri", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.SourceUri = "ftp://example.com/page" }},
		{name: "URI userinfo", path: "source_uri", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.SourceUri = "https://user:pass@example.com/page" }},
		{name: "source digest", path: "source_digest_sha256", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.SourceDigestSha256 = "abc" }},
		{name: "mapped page digest", path: "mapped_page_digest_sha256", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.MappedPageDigestSha256 = "abc" }},
		{name: "capture UUID", path: "capture_id", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.CaptureId = "not-a-uuid" }},
		{name: "capture manifest digest", path: "capture_manifest_sha256", edit: func(v *workspacev1.WorkspacePageSourceIdentity) {
			v.CaptureManifestSha256 = "g" + v.CaptureManifestSha256[1:]
		}},
		{name: "captured timestamp", path: "captured_at", edit: func(v *workspacev1.WorkspacePageSourceIdentity) { v.CapturedAt = "yesterday" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			identity := validWorkspacePageSourceIdentity()
			tt.edit(identity)
			issues := validationIssues(sourceIdentityValidationWorkspace(identity))
			require.Len(t, issues, 1)
			require.Equal(t, "pages[0].source_identity."+tt.path, issues[0].GetPath())
			require.NotEmpty(t, issues[0].GetMessage())
		})
	}
}

func sourceIdentityValidationWorkspace(identity *workspacev1.WorkspacePageSourceIdentity) *workspacev1.Workspace {
	return &workspacev1.Workspace{
		Name:       "Imported page",
		Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_AUTHORED,
		Pages: []*workspacev1.WorkspacePage{{
			SpecJson:       "{}",
			SourceIdentity: identity,
		}},
	}
}

func validWorkspacePageSourceIdentity() *workspacev1.WorkspacePageSourceIdentity {
	return &workspacev1.WorkspacePageSourceIdentity{
		SchemaVersion:         "rcl.workspace-page-source/v1",
		Kind:                  workspacev1.WorkspacePageSourceKind_WORKSPACE_PAGE_SOURCE_KIND_EXTERNAL_URL,
		SourceUri:             "https://example.com/page?mode=desktop",
		SourceDigestSha256:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		CaptureId:             "550e8400-e29b-41d4-a716-446655440000",
		CaptureManifestSha256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		CapturedAt:            "2026-12-08T12:34:56Z",
	}
}
