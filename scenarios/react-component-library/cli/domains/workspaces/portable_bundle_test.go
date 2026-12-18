package workspaces

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func bundleFixture(status workspacev1.WorkspaceAssetRightsStatus, uses ...string) (*workspacev1.Workspace, *workspacev1.WorkspaceAsset, []byte) {
	data := []byte("cleared source image bytes")
	asset := &workspacev1.WorkspaceAsset{
		Id: "asset-1", WorkspaceId: "ws-1", Name: "reference.png", Mime: "image/png", Fidelity: "reference",
		Bytes: int64(len(data)), Url: "/api/workspaces/ws-1/assets/asset-1", Sha256: digestHex(data), RightsRevision: 2,
		Rights: &workspacev1.WorkspaceAssetRights{
			Status: status, SourceLocator: "https://example.test/image.png", LicenseId: "CC-BY-4.0", LicenseUrl: "https://creativecommons.org/licenses/by/4.0/",
			Attribution: "Example photographer", AllowedUses: uses, RecordedBy: "designer", RecordedAt: "2026-12-08T12:00:00Z",
			SchemaVersion: "rcl.workspace-asset-rights/v1",
		},
	}
	workspace := &workspacev1.Workspace{
		Id: "ws-1", Name: "Example", Revision: 7, ThemeJson: `{"accent":"#2860e6","surface":"#ffffff"}`,
		Pages: []*workspacev1.WorkspacePage{{
			Id: "page-1", Name: "Home",
			SourceIdentity: &workspacev1.WorkspacePageSourceIdentity{
				SchemaVersion:          "rcl.workspace-page-source/v1",
				Kind:                   workspacev1.WorkspacePageSourceKind_WORKSPACE_PAGE_SOURCE_KIND_EXTERNAL_URL,
				SourceUri:              "https://example.test/",
				SourceRevision:         "release-2026-12",
				SourceDigestSha256:     strings.Repeat("a", 64),
				MappedPageDigestSha256: strings.Repeat("c", 64),
				CaptureId:              "123e4567-e89b-12d3-a456-426614174000",
				CaptureManifestSha256:  strings.Repeat("b", 64),
				CapturedAt:             "2026-12-08T12:00:00Z",
			},
			SpecJson: `{"id":"page-root","type":"page","props":{},"children":[]}`,
			Displays: []*workspacev1.WorkspaceDisplay{{Id: "desktop", States: []*workspacev1.WorkspaceState{{
				Id: "default", ArgsJson: `{"precision":9007199254740993,"spec":{"id":"page-root","type":"page","props":{},"children":[{"id":"hero-image","type":"image","props":{"src":"/api/workspaces/ws-1/assets/asset-1"}},{"id":"hero-title","type":"text","props":{"text":"A faithful title"}}]}}`,
			}}}},
		}},
	}
	return workspace, asset, data
}

func TestBuildWorkspaceBundleCarriesDigestsRightsAndRelativeMedia(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "workspace_preview", "scenario_runtime")
	unused := &workspacev1.WorkspaceAsset{Id: "unused", WorkspaceId: workspace.GetId(), Url: "/api/workspaces/ws-1/assets/unused"}
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset, unused}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	require.Equal(t, workspaceBundleSchema, bundle.Manifest.Schema)
	require.Equal(t, int32(7), bundle.Manifest.WorkspaceRevision)
	require.Equal(t, digestHex(data), bundle.Manifest.Assets[0].SHA256)
	require.Equal(t, int32(2), bundle.Manifest.Assets[0].RightsRevision)
	require.Equal(t, "design_packet.json", bundle.Manifest.DesignPacketPath)
	require.Equal(t, digestHex(bundle.InterchangeJSON), bundle.Manifest.DesignPacketSHA256)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &packet))
	require.Equal(t, "experience-design.interchange/v1", packet.GetSchema())
	require.Equal(t, "react-component-library", packet.GetSource().GetOwner())
	require.Equal(t, workspace.GetId(), packet.GetSource().GetDocumentId())
	require.Equal(t, "7", packet.GetSource().GetRevision())
	require.Equal(t, bundle.Manifest.PortableWorkspaceSHA256, packet.GetSource().GetContentSha256())
	require.Equal(t, "workspace.json", packet.GetNativePayload().GetPath())
	require.Equal(t, "protobuf-json", packet.GetNativePayload().GetFormat())
	require.Equal(t, bundle.Manifest.PortableWorkspaceSHA256, packet.GetNativePayload().GetContentSha256())
	require.Equal(t, int64(len(bundle.WorkspaceJSON)), packet.GetNativePayload().GetSizeBytes())
	require.Equal(t, "react-component-library", packet.GetTokenSet().GetOwner())
	themeHash := digestHex([]byte(workspace.GetThemeJson()))
	require.Equal(t, "theme-"+themeHash[:16], packet.GetTokenSet().GetId(), "token set identity is content-derived")
	require.Equal(t, themeHash, packet.GetTokenSet().GetRevision(), "token set revision is content-derived, not native")
	tokenHash, err := contracts.DesignTokenSetContentSHA256(packet.GetTokenSet())
	require.NoError(t, err)
	require.Equal(t, tokenHash, packet.GetTokenSet().GetContentSha256())
	require.Len(t, packet.GetTokenSet().GetTokens(), 2)
	require.Len(t, packet.GetMaterials(), 1)
	require.Equal(t, "asset-1", packet.GetMaterials()[0].GetRef())
	require.Equal(t, "CC-BY-4.0", packet.GetMaterials()[0].GetLicenseId())
	require.Equal(t, "https://creativecommons.org/licenses/by/4.0/", packet.GetMaterials()[0].GetLicenseUri())
	require.Equal(t, bundle.Manifest.Assets[0].Path, packet.GetMaterials()[0].GetPath())
	require.Equal(t, digestHex(data), packet.GetMaterials()[0].GetContentSha256())
	require.Equal(t, commonv1.DesignUseStatus_DESIGN_USE_STATUS_SCENARIO_RUNTIME, packet.GetMaterials()[0].GetUseStatus(), "scenario_runtime must not be upgraded to shipping authorization")
	require.Contains(t, packet.GetMaterials()[0].GetEvidenceRef(), "scenario_runtime asserted")
	require.NotEmpty(t, packet.GetRegions())
	require.Equal(t, "asset-1", packet.GetRegions()[0].GetNodes()[0].GetChildren()[0].GetAssetRef())
	require.Equal(t, commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED, packet.GetReceipt().GetResult())
	var rightsMapped bool
	var otherRightsPreserved bool
	var behaviorUnsupported bool
	var nativePreserved bool
	for _, disposition := range packet.GetReceipt().GetDispositions() {
		if strings.Contains(disposition.GetSourcePath(), "rights.allowedUses[scenario_runtime]") && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED {
			rightsMapped = true
		}
		if strings.Contains(disposition.GetSourcePath(), "rights.allowedUses[other]") && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED && strings.Contains(disposition.GetReason(), "workspace_preview") {
			otherRightsPreserved = true
		}
		if disposition.GetSourcePath() == "workspace.behavior" && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED {
			behaviorUnsupported = true
		}
		if disposition.GetSourcePath() == "workspace.pages" && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED {
			nativePreserved = true
		}
	}
	require.True(t, rightsMapped, "RCL scenario_runtime status maps directly to the common status")
	require.True(t, otherRightsPreserved, "other allowed uses remain explicitly preserved in the native manifest")
	require.True(t, behaviorUnsupported, "native behavior loss must be explicit")
	require.True(t, nativePreserved, "native workspace payload remains authoritative")
	var rights workspacev1.WorkspaceAssetRights
	require.NoError(t, protojson.Unmarshal(bundle.Manifest.Assets[0].Rights, &rights))
	require.Equal(t, "CC-BY-4.0", rights.GetLicenseId())
	require.Equal(t, "https://creativecommons.org/licenses/by/4.0/", rights.GetLicenseUrl())
	require.Equal(t, "Example photographer", rights.GetAttribution())
	require.Equal(t, []byte(data), bundle.Assets[bundle.Manifest.Assets[0].Path])

	var portable workspacev1.Workspace
	require.NoError(t, protojson.Unmarshal(bundle.WorkspaceJSON, &portable))
	require.True(t, proto.Equal(workspace.GetPages()[0].GetSourceIdentity(), portable.GetPages()[0].GetSourceIdentity()), "portable workspace JSON preserves typed page source identity")
	require.Contains(t, portable.GetPages()[0].GetDisplays()[0].GetStates()[0].GetArgsJson(), "./media/"+digestHex(data)+".png")
	require.NotContains(t, portable.GetPages()[0].GetDisplays()[0].GetStates()[0].GetArgsJson(), asset.GetUrl())
	require.Contains(t, portable.GetPages()[0].GetDisplays()[0].GetStates()[0].GetArgsJson(), `"precision":9007199254740993`)
	require.Len(t, bundle.Manifest.Assets, 1, "unreferenced workspace assets must not be bundled")
	require.NotEqual(t, bundle.Manifest.SourceWorkspaceSHA256, bundle.Manifest.PortableWorkspaceSHA256)

	var archive bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&archive, bundle))
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	require.NoError(t, err)
	files := map[string][]byte{}
	for _, file := range reader.File {
		entry, err := file.Open()
		require.NoError(t, err)
		contents, err := io.ReadAll(entry)
		require.NoError(t, err)
		require.NoError(t, entry.Close())
		files[file.Name] = contents
	}
	var manifest workspaceBundleManifest
	require.NoError(t, json.Unmarshal(files["manifest.json"], &manifest))
	require.Equal(t, bundle.Manifest.Schema, manifest.Schema)
	require.Equal(t, bundle.Manifest.WorkspaceID, manifest.WorkspaceID)
	require.Equal(t, bundle.Manifest.WorkspaceRevision, manifest.WorkspaceRevision)
	require.Equal(t, bundle.Manifest.SourceWorkspaceSHA256, manifest.SourceWorkspaceSHA256)
	require.Equal(t, bundle.Manifest.PortableWorkspaceSHA256, manifest.PortableWorkspaceSHA256)
	require.Equal(t, bundle.Manifest.DesignPacketPath, manifest.DesignPacketPath)
	require.Equal(t, bundle.Manifest.DesignPacketSHA256, manifest.DesignPacketSHA256)
	require.Equal(t, bundle.Manifest.Assets[0].SHA256, manifest.Assets[0].SHA256)
	var packagedRights workspacev1.WorkspaceAssetRights
	require.NoError(t, protojson.Unmarshal(manifest.Assets[0].Rights, &packagedRights))
	require.True(t, proto.Equal(&rights, &packagedRights))
	require.Equal(t, bundle.WorkspaceJSON, files["workspace.json"])
	require.Equal(t, bundle.InterchangeJSON, files["design_packet.json"])
	require.Equal(t, data, files[bundle.Manifest.Assets[0].Path])
	verified, err := verifyWorkspaceBundle(archive.Bytes())
	require.NoError(t, err)
	require.Equal(t, bundle.Manifest.WorkspaceID, verified.Workspace.GetId())
	require.Equal(t, int32(7), verified.Workspace.GetRevision())
	require.True(t, proto.Equal(workspace.GetPages()[0].GetSourceIdentity(), verified.Workspace.GetPages()[0].GetSourceIdentity()), "verified bundle retains typed page source identity")
	require.Equal(t, "react-component-library", verified.Interchange.GetSource().GetOwner())
	require.Equal(t, int64(len(data)), verified.AssetBytes)

	changed := portableWorkspaceBundle{
		Manifest:        bundle.Manifest,
		WorkspaceJSON:   bundle.WorkspaceJSON,
		InterchangeJSON: bundle.InterchangeJSON,
		Assets:          map[string][]byte{bundle.Manifest.Assets[0].Path: []byte("different media bytes")},
	}
	var tampered bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&tampered, changed))
	_, err = verifyWorkspaceBundle(tampered.Bytes())
	require.ErrorContains(t, err, "bytes do not match")
}

func TestBuildWorkspaceBundleRefusesUnclearedOrUnverifiableImages(t *testing.T) {
	tests := []struct {
		name   string
		status workspacev1.WorkspaceAssetRightsStatus
		uses   []string
		mutate func(*workspacev1.Workspace, *workspacev1.WorkspaceAsset)
		want   string
	}{
		{name: "legacy unspecified", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED, uses: []string{"scenario_runtime"}, want: "not cleared"},
		{name: "reference only", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_REFERENCE_ONLY, uses: []string{"benchmark_reference"}, want: "not cleared"},
		{name: "runtime not allowed", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, uses: []string{"scenario_source"}, want: "does not permit scenario_runtime"},
		{name: "missing source", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, uses: []string{"scenario_runtime"}, mutate: func(_ *workspacev1.Workspace, asset *workspacev1.WorkspaceAsset) { asset.Rights.SourceLocator = "" }, want: "no source locator"},
		{name: "missing license and attribution", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, uses: []string{"scenario_runtime"}, mutate: func(_ *workspacev1.Workspace, asset *workspacev1.WorkspaceAsset) {
			asset.Rights.LicenseId = ""
			asset.Rights.LicenseUrl = ""
			asset.Rights.Attribution = ""
		}, want: "no license or attribution"},
		{name: "unknown source", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, uses: []string{"scenario_runtime"}, mutate: func(workspace *workspacev1.Workspace, _ *workspacev1.WorkspaceAsset) {
			workspace.Pages[0].Displays[0].States[0].ArgsJson = strings.ReplaceAll(workspace.Pages[0].Displays[0].States[0].ArgsJson, "/api/workspaces/ws-1/assets/asset-1", "https://example.test/remote.png")
		}, want: "not a listed asset"},
		{name: "digest mismatch", status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, uses: []string{"scenario_runtime"}, mutate: func(_ *workspacev1.Workspace, asset *workspacev1.WorkspaceAsset) {
			asset.Sha256 = strings.Repeat("0", 64)
		}, want: "byte digest mismatch"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			workspace, asset, data := bundleFixture(testCase.status, testCase.uses...)
			if testCase.mutate != nil {
				testCase.mutate(workspace, asset)
			}
			_, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestWorkspacePacketDoesNotInferAbsentTokenIdentityFromFallbackCSS(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime")
	workspace.ThemeJson = "{}"
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &packet))
	require.Nil(t, packet.GetTokenSet())
	found := false
	for _, disposition := range packet.GetReceipt().GetDispositions() {
		if disposition.GetSourcePath() == "workspace.theme_json" && disposition.GetTargetPath() == "token_set" && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED {
			found = true
		}
	}
	require.True(t, found, "empty workspace theme does not prove token identity from generated CSS fallbacks")
}

func TestWorkspacePacketDeduplicatesIdenticalMaterialBytePaths(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime")
	second := proto.Clone(asset).(*workspacev1.WorkspaceAsset)
	second.Id = "asset-2"
	second.Name = "same-bytes.png"
	second.Url = "/api/workspaces/ws-1/assets/asset-2"
	second.Rights = proto.Clone(asset.GetRights()).(*workspacev1.WorkspaceAssetRights)
	second.Rights.SourceLocator = "https://example.test/second-rights-source.png"
	second.Rights.Attribution = "Second attribution"
	stateJSON := workspace.Pages[0].Displays[0].States[0].ArgsJson
	stateJSON = strings.Replace(stateJSON, `]}}`, `,{"id":"second-image","type":"image","props":{"src":"`+second.GetUrl()+`"}}]}}`, 1)
	workspace.Pages[0].Displays[0].States[0].ArgsJson = stateJSON
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset, second}, map[string][]byte{asset.GetId(): data, second.GetId(): data})
	require.NoError(t, err)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &packet))
	require.Len(t, packet.GetMaterials(), 2)
	require.Equal(t, packet.GetMaterials()[0].GetPath(), packet.GetMaterials()[1].GetPath(), "identical bytes share their verified content-addressed path")
	require.NotEqual(t, packet.GetMaterials()[0].GetSourceUri(), packet.GetMaterials()[1].GetSourceUri())
	require.NotEqual(t, packet.GetMaterials()[0].GetAttribution(), packet.GetMaterials()[1].GetAttribution())
	require.Empty(t, packet.GetRegions()[0].GetNodes()[0].GetChildren()[0].GetAssetRef(), "ambiguous shared bytes must not select the first rights identity")
	require.Empty(t, packet.GetRegions()[0].GetNodes()[0].GetChildren()[2].GetAssetRef(), "ambiguous shared bytes must not select the second rights identity")
	ambiguityReported := false
	for _, disposition := range packet.GetReceipt().GetDispositions() {
		if strings.Contains(disposition.GetSourcePath(), "props.src") && strings.Contains(disposition.GetReason(), "Multiple native asset identities") {
			ambiguityReported = true
		}
	}
	require.True(t, ambiguityReported, "ambiguous image reference must be explicit")
	var archive bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&archive, bundle))
	verified, err := verifyWorkspaceBundle(archive.Bytes())
	require.NoError(t, err)
	require.Len(t, verified.Interchange.GetMaterials(), 2)
}

func TestVerifyWorkspaceBundleRejectsMalformedDesignPacketMetadata(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime")
	base, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	tests := []struct {
		name   string
		mutate func(*commonv1.DesignInterchangePacket)
		want   string
	}{
		{name: "payload length", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.NativePayload.SizeBytes++ }, want: "native payload"},
		{name: "asset reference", mutate: func(packet *commonv1.DesignInterchangePacket) {
			packet.Regions[0].Nodes[0].Children[0].AssetRef = "missing-material"
		}, want: "undeclared material"},
		{name: "source identity", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.Source.DocumentId = "other-workspace" }, want: "source identity"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			bundle := base
			var packet commonv1.DesignInterchangePacket
			require.NoError(t, protojson.Unmarshal(base.InterchangeJSON, &packet))
			testCase.mutate(&packet)
			for _, region := range packet.GetRegions() {
				regionHash, err := contracts.DesignRegionContentSHA256(region)
				require.NoError(t, err)
				region.BaseSha256 = regionHash
			}
			encoded, err := (protojson.MarshalOptions{Multiline: true, Indent: "  "}).Marshal(&packet)
			require.NoError(t, err)
			bundle.InterchangeJSON = append(encoded, '\n')
			bundle.Manifest.DesignPacketSHA256 = digestHex(bundle.InterchangeJSON)
			var archive bytes.Buffer
			require.NoError(t, writeWorkspaceBundle(&archive, bundle))
			_, err = verifyWorkspaceBundle(archive.Bytes())
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestVerifyWorkspaceBundleRejectsRehashedForgedProjection(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime")
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &packet))
	packet.Regions[0].Nodes[0].Children[1].Text = "forged projection text"
	regionHash, err := contracts.DesignRegionContentSHA256(packet.GetRegions()[0])
	require.NoError(t, err)
	packet.Regions[0].BaseSha256 = regionHash
	packet.TokenSet.Tokens[0].Value = "forged token value"
	tokenHash, err := contracts.DesignTokenSetContentSHA256(packet.GetTokenSet())
	require.NoError(t, err)
	packet.TokenSet.ContentSha256 = tokenHash
	forgedJSON, err := protojson.Marshal(&packet)
	require.NoError(t, err)
	bundle.InterchangeJSON = forgedJSON
	bundle.Manifest.DesignPacketSHA256 = digestHex(forgedJSON)
	var archive bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&archive, bundle))
	_, err = verifyWorkspaceBundle(archive.Bytes())
	require.ErrorContains(t, err, "does not match the regenerated RCL projection")
}

func TestVerifyWorkspaceBundleKeepsSidecarAbsentV1Compatibility(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime")
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	bundle.Manifest.DesignPacketPath = ""
	bundle.Manifest.DesignPacketSHA256 = ""
	bundle.InterchangeJSON = nil
	var archive bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&archive, bundle))
	verified, err := verifyWorkspaceBundle(archive.Bytes())
	require.NoError(t, err)
	require.Nil(t, verified.Interchange)
	require.Equal(t, workspace.GetId(), verified.Workspace.GetId())
}

func TestSharedPacketVerificationDoesNotRequireRCLNativeWorkspaceParsing(t *testing.T) {
	for _, owner := range []string{"device-studio", "lpbs"} {
		t.Run(owner, func(t *testing.T) {
			native := []byte(`{"ownerNative":true}`)
			nativeHash := digestHex(native)
			tokens := &commonv1.DesignTokenSet{Owner: owner, Id: "tokens-3", Revision: "revision-3", Tokens: []*commonv1.DesignToken{{Name: "surface", Value: "#fff", ValueKind: "css-color"}}}
			tokenHash, err := contracts.DesignTokenSetContentSHA256(tokens)
			require.NoError(t, err)
			tokens.ContentSha256 = tokenHash
			packet := &commonv1.DesignInterchangePacket{
				Schema: "experience-design.interchange/v1", PacketId: owner + "-packet-1",
				Source:        &commonv1.DesignOwnerIdentity{Owner: owner, DocumentId: owner + "-document", Revision: "revision-3", ContentSha256: nativeHash},
				NativePayload: &commonv1.DesignPayloadRef{Path: "native.json", MediaType: "application/json", Format: owner + ".native", Schema: owner + ".v1", ContentSha256: nativeHash, SizeBytes: int64(len(native))},
				TokenSet:      tokens,
				Lineage:       &commonv1.DesignLineage{ParentPacketId: "parent", SourceBaseSha256: nativeHash, TargetBaseRevision: "revision-2", TargetBaseSha256: nativeHash},
				Materials:     []*commonv1.DesignMaterial{{Ref: "reference", ContentSha256: nativeHash, SourceUri: "https://example.test/reference.png", UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY}},
			}
			encoded, err := protojson.Marshal(packet)
			require.NoError(t, err)
			parsed, err := contracts.ParseAndVerifyDesignInterchangePacket(encoded, map[string][]byte{"native.json": native})
			require.NoError(t, err)
			require.Equal(t, owner, parsed.GetSource().GetOwner())
			require.Equal(t, "tokens-3", parsed.GetTokenSet().GetId())
			require.Equal(t, "revision-3", parsed.GetTokenSet().GetRevision())
			require.Equal(t, "revision-2", parsed.GetLineage().GetTargetBaseRevision())
			require.Equal(t, nativeHash, parsed.GetLineage().GetTargetBaseSha256())
			require.Equal(t, commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY, parsed.GetMaterials()[0].GetUseStatus())
		})
	}
}

func TestVerifyWorkspaceBundleRejectsUnsafeArchivePaths(t *testing.T) {
	var encoded bytes.Buffer
	archive := zip.NewWriter(&encoded)
	entry, err := archive.Create("../outside.txt")
	require.NoError(t, err)
	_, err = entry.Write([]byte("outside"))
	require.NoError(t, err)
	manifest, err := archive.Create("manifest.json")
	require.NoError(t, err)
	_, err = manifest.Write([]byte("{}"))
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	_, err = verifyWorkspaceBundle(encoded.Bytes())
	require.ErrorContains(t, err, "unsafe path")
}

func TestVerifyWorkspaceBundleRejectsNonRegularZipEntries(t *testing.T) {
	for _, testCase := range []struct {
		name string
		mode os.FileMode
	}{
		{name: "symlink", mode: os.ModeSymlink | 0o777},
		{name: "directory", mode: os.ModeDir | 0o755},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			var encoded bytes.Buffer
			archive := zip.NewWriter(&encoded)
			header := &zip.FileHeader{Name: "media-entry"}
			header.SetMode(testCase.mode)
			entry, err := archive.CreateHeader(header)
			require.NoError(t, err)
			_, err = entry.Write([]byte("not a regular package file"))
			require.NoError(t, err)
			regular, err := archive.Create("workspace.json")
			require.NoError(t, err)
			_, err = regular.Write([]byte("{}"))
			require.NoError(t, err)
			require.NoError(t, archive.Close())
			_, err = verifyWorkspaceBundle(encoded.Bytes())
			require.ErrorContains(t, err, "is not a regular file")
		})
	}
}

func TestExportBundleWritesPortablePackageAndRefusesUnclearedAssetBeforeReadingBytes(t *testing.T) {
	for _, cleared := range []bool{true, false} {
		name := "uncleared"
		if cleared {
			name = "cleared"
		}
		t.Run(name, func(t *testing.T) {
			status := workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED
			uses := []string(nil)
			if cleared {
				status = workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO
				uses = []string{"scenario_runtime"}
			}
			workspace, asset, data := bundleFixture(status, uses...)
			assetReads := 0
			mux := http.NewServeMux()
			mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(
				workspaceconnect.WorkspaceServiceGetWorkspaceProcedure,
				func(_ context.Context, _ *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
					return &workspacev1.GetWorkspaceResponse{Workspace: workspace}, nil
				},
			))
			mux.Handle(workspaceconnect.WorkspaceServiceListWorkspaceAssetsProcedure, connect.NewUnaryHandlerSimple(
				workspaceconnect.WorkspaceServiceListWorkspaceAssetsProcedure,
				func(_ context.Context, _ *workspacev1.ListWorkspaceAssetsRequest) (*workspacev1.ListWorkspaceAssetsResponse, error) {
					return &workspacev1.ListWorkspaceAssetsResponse{Assets: []*workspacev1.WorkspaceAsset{asset}}, nil
				},
			))
			mux.HandleFunc(asset.GetUrl(), func(w http.ResponseWriter, _ *http.Request) {
				assetReads++
				_, _ = w.Write(data)
			})
			core := cliapptest.NewTestApp(t, mux)
			group, err := Register(core, cliapptest.ReadManifest(t))
			require.NoError(t, err)
			command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "export-bundle")
			outputPath := filepath.Join(t.TempDir(), "workspace.rclpack")
			out, err := cliapptest.RunCommand(t, command, core, "ws-1", "--output", outputPath)
			if !cleared {
				require.ErrorContains(t, err, "not cleared for scenario use")
				require.Zero(t, assetReads, "uncleared bytes must not be retrieved")
				_, statErr := os.Stat(outputPath)
				require.ErrorIs(t, statErr, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			require.Contains(t, out, "Exported ws-1 at revision 7")
			require.Equal(t, 1, assetReads)
			archive, err := zip.OpenReader(outputPath)
			require.NoError(t, err)
			defer archive.Close()
			entries := map[string][]byte{}
			for _, file := range archive.File {
				entry, err := file.Open()
				require.NoError(t, err)
				entryBytes, err := io.ReadAll(entry)
				require.NoError(t, err)
				require.NoError(t, entry.Close())
				entries[file.Name] = entryBytes
			}
			require.Contains(t, entries, "manifest.json")
			require.Contains(t, entries, "workspace.json")
			require.Contains(t, entries, "media/"+digestHex(data)+".png")
			verifyCommand := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "verify-bundle")
			verifiedOutput, err := cliapptest.RunCommand(t, verifyCommand, core, outputPath)
			require.NoError(t, err)
			require.Contains(t, verifiedOutput, "Verified ws-1 at workspace revision 7")
		})
	}
}

func TestImportBundleCreatesFreshWorkspaceAndRestoresMediaAndRights(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime", "workspace_preview")
	workspace.BindingScenario = "source-scenario"
	workspace.BindingPage = "source-page"
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	var archive bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&archive, bundle))
	packagePath := filepath.Join(t.TempDir(), "workspace.rclpack")
	require.NoError(t, os.WriteFile(packagePath, archive.Bytes(), 0o600))

	var createCalls, assetCalls, rightsCalls, saveCalls, deleteCalls int
	var savedArgs string
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			createCalls++
			require.Equal(t, "Example copy", req.GetName())
			require.Equal(t, workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED, req.GetProvenance())
			require.Empty(t, req.GetBindingScenario())
			require.Empty(t, req.GetBindingPage())
			require.Empty(t, req.GetPages()[0].GetId())
			require.Empty(t, req.GetPages()[0].GetDisplays()[0].GetId())
			require.Empty(t, req.GetPages()[0].GetDisplays()[0].GetStates()[0].GetId())
			created := &workspacev1.Workspace{
				Id: "ws-receiver", Name: req.GetName(), Provenance: req.GetProvenance(), Revision: 1,
				Pages: req.GetPages(),
			}
			created.Pages[0].Id = "pg-receiver"
			created.Pages[0].Displays[0].Id = "dp-receiver"
			created.Pages[0].Displays[0].States[0].Id = "st-receiver"
			return &workspacev1.CreateWorkspaceResponse{Workspace: created}, nil
		},
	))
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
			assetCalls++
			require.Equal(t, "ws-receiver", req.GetWorkspaceId())
			require.Equal(t, "reference.png", req.GetName())
			require.Equal(t, "reference", req.GetFidelity())
			require.Equal(t, data, req.GetData())
			return &workspacev1.CreateWorkspaceAssetResponse{Asset: &workspacev1.WorkspaceAsset{
				Id: "asset-receiver", WorkspaceId: "ws-receiver", Url: "/api/workspaces/ws-receiver/assets/asset-receiver", RightsRevision: 0,
			}}, nil
		},
	))
	mux.Handle(workspaceconnect.WorkspaceServiceSetWorkspaceAssetRightsProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceSetWorkspaceAssetRightsProcedure,
		func(_ context.Context, req *workspacev1.SetWorkspaceAssetRightsRequest) (*workspacev1.SetWorkspaceAssetRightsResponse, error) {
			rightsCalls++
			require.Equal(t, "ws-receiver", req.GetWorkspaceId())
			require.Equal(t, "asset-receiver", req.GetAssetId())
			require.Zero(t, req.GetBaseRevision())
			require.Equal(t, "operator@example.test", req.GetActor())
			require.Equal(t, "https://example.test/image.png", req.GetRights().GetSourceLocator())
			require.Equal(t, "CC-BY-4.0", req.GetRights().GetLicenseId())
			require.Equal(t, "Example photographer", req.GetRights().GetAttribution())
			require.Contains(t, req.GetRights().GetAllowedUses(), "scenario_runtime")
			return &workspacev1.SetWorkspaceAssetRightsResponse{Asset: &workspacev1.WorkspaceAsset{Id: "asset-receiver", RightsRevision: 1}}, nil
		},
	))
	mux.Handle(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.SaveWorkspaceRequest) (*workspacev1.SaveWorkspaceResponse, error) {
			saveCalls++
			require.Equal(t, "ws-receiver", req.GetWorkspace().GetId())
			require.Equal(t, int32(1), req.GetBaseRevision())
			savedArgs = req.GetWorkspace().GetPages()[0].GetDisplays()[0].GetStates()[0].GetArgsJson()
			require.Contains(t, savedArgs, "/api/workspaces/ws-receiver/assets/asset-receiver")
			require.NotContains(t, savedArgs, "./media/")
			saved := req.GetWorkspace()
			saved.Revision = 2
			return &workspacev1.SaveWorkspaceResponse{Workspace: saved}, nil
		},
	))
	mux.Handle(workspaceconnect.WorkspaceServiceDeleteWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceDeleteWorkspaceProcedure,
		func(_ context.Context, _ *workspacev1.DeleteWorkspaceRequest) (*workspacev1.DeleteWorkspaceResponse, error) {
			deleteCalls++
			return &workspacev1.DeleteWorkspaceResponse{Deleted: true}, nil
		},
	))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-bundle")
	out, err := cliapptest.RunCommand(t, command, core, packagePath, "--actor=operator@example.test", "--name=Example copy")
	require.NoError(t, err)
	require.Contains(t, out, "Imported ws-1 revision 7 as workspace Example copy (ws-receiver) at revision 2")
	require.Equal(t, 1, createCalls)
	require.Equal(t, 1, assetCalls)
	require.Equal(t, 1, rightsCalls)
	require.Equal(t, 1, saveCalls)
	require.Zero(t, deleteCalls)
	require.Contains(t, savedArgs, `"precision":9007199254740993`)
}

func TestImportBundleRejectsCorruptPackageBeforeWorkspaceMutation(t *testing.T) {
	packagePath := filepath.Join(t.TempDir(), "corrupt.rclpack")
	require.NoError(t, os.WriteFile(packagePath, []byte("not a ZIP package"), 0o600))
	createCalls := 0
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, _ *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			createCalls++
			return &workspacev1.CreateWorkspaceResponse{}, nil
		},
	))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-bundle")
	_, err = cliapptest.RunCommand(t, command, core, packagePath, "--actor=operator@example.test")
	require.Error(t, err)
	require.Zero(t, createCalls, "package validation must finish before the first receiver-side write")
}

func TestImportBundleDeletesPartialWorkspaceWhenMediaUploadFails(t *testing.T) {
	workspace, asset, data := bundleFixture(workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO, "scenario_runtime")
	bundle, err := buildWorkspaceBundle(workspace, []*workspacev1.WorkspaceAsset{asset}, map[string][]byte{asset.GetId(): data})
	require.NoError(t, err)
	var archive bytes.Buffer
	require.NoError(t, writeWorkspaceBundle(&archive, bundle))
	packagePath := filepath.Join(t.TempDir(), "workspace.rclpack")
	require.NoError(t, os.WriteFile(packagePath, archive.Bytes(), 0o600))
	var deleteCalls int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			return &workspacev1.CreateWorkspaceResponse{Workspace: &workspacev1.Workspace{Id: "ws-partial", Name: req.GetName(), Revision: 1, Pages: req.GetPages()}}, nil
		},
	))
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure,
		func(_ context.Context, _ *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("asset store unavailable"))
		},
	))
	mux.Handle(workspaceconnect.WorkspaceServiceDeleteWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceDeleteWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.DeleteWorkspaceRequest) (*workspacev1.DeleteWorkspaceResponse, error) {
			deleteCalls++
			require.Equal(t, "ws-partial", req.GetId())
			return &workspacev1.DeleteWorkspaceResponse{Deleted: true}, nil
		},
	))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-bundle")
	_, err = cliapptest.RunCommand(t, command, core, packagePath, "--actor=operator@example.test")
	require.ErrorContains(t, err, "asset store unavailable")
	require.Equal(t, 1, deleteCalls, "failed import should not leave a receiver workspace with package-local image paths")
}
