package workspaces

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

func interchangeFixtureDirectory(t *testing.T) (string, []byte, []byte) {
	t.Helper()
	root := t.TempDir()
	native := []byte(`{"schema_version":1,"pages":[{"id":"home","title":"A useful page"}]}`)
	region := &commonv1.DesignRegion{
		Id:             "page/home",
		SelectorFormat: "lpbs-page-id-locale/v1",
		Selector:       "home",
		Nodes: []*commonv1.DesignNode{{
			Id: "page/home/hero", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_CONTAINER,
			Children: []*commonv1.DesignNode{
				{Id: "page/home/title", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT, Text: "A useful page"},
				{Id: "page/home/action", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_BUTTON, Text: "View plans", Destination: "/plans"},
				{Id: "page/home/image", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE, AssetRef: "portrait"},
			},
		}},
	}
	region.BaseSha256, _ = contracts.DesignRegionContentSHA256(region)
	hashBytes := sha256.Sum256(native)
	nativeHash := hex.EncodeToString(hashBytes[:])
	packet := &commonv1.DesignInterchangePacket{
		Schema: "experience-design.interchange/v1", PacketId: "lpbs:presentation-7:abc123",
		Source:        &commonv1.DesignOwnerIdentity{Owner: "landing-page-business-suite", DocumentId: "presentation/7", Revision: "7", ContentSha256: nativeHash, SourceUri: "https://example.test/source"},
		NativePayload: &commonv1.DesignPayloadRef{Path: "document.json", MediaType: "application/json", Format: "protobuf-json", Schema: "ProductPresentationDocument/v1", ContentSha256: nativeHash, SizeBytes: int64(len(native))},
		Regions:       []*commonv1.DesignRegion{region},
		Materials:     []*commonv1.DesignMaterial{{Ref: "portrait", ContentSha256: strings.Repeat("a", 64), SourceUri: "https://example.test/portrait.png", MediaType: "image/png", LicenseId: "unknown", Attribution: "Photographer", UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN}},
		Variants:      []*commonv1.DesignVariant{{Kind: "locale", Id: "en", Label: "English"}},
		TokenSet:      &commonv1.DesignTokenSet{Owner: "landing-page-business-suite", Id: "themes", Revision: "7", Tokens: []*commonv1.DesignToken{{Name: "primary", Value: "#123456", ValueKind: "color"}}},
	}
	packet.TokenSet.ContentSha256, _ = contracts.DesignTokenSetContentSHA256(packet.TokenSet)
	packetJSON, err := (protojson.MarshalOptions{Multiline: true, Indent: "  "}).Marshal(packet)
	require.NoError(t, err)
	manifest := lpbsInterchangeManifest{
		Format: "lpbs.product-presentation-package/v1", Owner: "landing-page-business-suite", SourceVariant: "7", SourceRevision: "7", SourceGeneration: 3,
		DocumentFile: "document.json", DocumentSHA256: nativeHash, DocumentSchemaVersion: 1,
		InterchangeFile: "design_packet.json", InterchangeSHA256: digestHex(packetJSON),
		Assets:      []lpbsInterchangeAsset{{ID: "portrait", URI: "https://example.test/portrait.png", Disposition: "preserved-reference", RightsDisposition: "unverified", ContentSHA256: strings.Repeat("a", 64), MediaType: "image/png", Reason: "fixture"}},
		Portability: "partial", PublicationEligible: false,
	}
	canonicalManifest, err := json.Marshal(manifest)
	require.NoError(t, err)
	manifest.PackageSHA256 = digestHex(canonicalManifest)
	manifestJSON, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "package.json"), manifestJSON, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "document.json"), native, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "design_packet.json"), packetJSON, 0o600))
	return root, packetJSON, native
}

func TestConvertInterchangeRegionCreatesEditableDraftAndKeepsSourceIdentity(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	workspace, err := convertInterchangeRegion(pkg, "page/home", "Imported page")
	require.NoError(t, err)
	require.Equal(t, "Imported page", workspace.GetName())
	require.Equal(t, workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED, workspace.GetProvenance())
	require.Equal(t, 1, len(workspace.GetPages()))
	require.Equal(t, 1440, int(workspace.GetPages()[0].GetDisplays()[0].GetWidth()))
	require.Equal(t, workspacev1.StateStatus_STATE_STATUS_DRAFT, workspace.GetPages()[0].GetDisplays()[0].GetStates()[0].GetStatus())

	var state map[string]any
	require.NoError(t, json.Unmarshal([]byte(workspace.GetPages()[0].GetDisplays()[0].GetStates()[0].GetArgsJson()), &state))
	spec := state["spec"].(map[string]any)
	textNode := spec["children"].([]any)[0].(map[string]any)
	require.Equal(t, "stack", textNode["type"])
	children := textNode["children"].([]any)
	require.Equal(t, "A useful page", children[0].(map[string]any)["props"].(map[string]any)["text"])
	require.Equal(t, "View plans", children[1].(map[string]any)["props"].(map[string]any)["text"])
	require.Contains(t, children[2].(map[string]any)["props"].(map[string]any)["text"], "Image not imported")

	var options map[string]any
	require.NoError(t, json.Unmarshal([]byte(workspace.GetOptionsJson()), &options))
	lineage := options["rclInterchange"].(map[string]any)
	require.Equal(t, "landing-page-business-suite", lineage["source"].(map[string]any)["owner"])
	require.Equal(t, float64(3), lineage["sourceGeneration"])
	require.Equal(t, "page/home", lineage["region"].(map[string]any)["id"])
	require.Equal(t, "new-workspace-only; source updates and receiver-side merge are unsupported", lineage["updateContract"])
	require.NotEmpty(t, lineage["tokenSet"])
	require.NotEmpty(t, lineage["variants"])
	require.Contains(t, workspace.GetSummary(), "https://example.test/source")
	materialRetained := false
	for _, disposition := range workspaceImportDispositions(workspace) {
		if disposition.GetSourcePath() == "materials/portrait" && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED {
			materialRetained = true
		}
	}
	require.True(t, materialRetained, "material rights metadata remains explicitly preserved")
	var retainedMetadata struct {
		RCLInterchange interchangeImportMetadata `json:"rclInterchange"`
	}
	require.NoError(t, json.Unmarshal([]byte(workspace.GetOptionsJson()), &retainedMetadata))
	require.Contains(t, workspace.GetOptionsJson(), `"sourceVariant":"7"`)
	require.Equal(t, commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN, retainedMetadata.RCLInterchange.Materials[0].GetUseStatus())
	unsupported := 0
	for _, disposition := range retainedMetadata.RCLInterchange.Dispositions {
		if disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED {
			unsupported++
		}
	}
	require.GreaterOrEqual(t, unsupported, 2, "interaction and image transfer gaps are explicit")
}

func TestRCLReexportCarriesImportedPacketLineage(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	importedPackage, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	workspace, err := convertInterchangeRegion(importedPackage, "page/home", "Imported page")
	require.NoError(t, err)
	workspace.Id = "ws-imported"
	workspace.Revision = 2

	bundle, err := buildWorkspaceBundle(workspace, nil, nil)
	require.NoError(t, err)
	var reexport commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &reexport))
	require.Equal(t, importedPackage.packet.GetPacketId(), reexport.GetLineage().GetParentPacketId())
	require.Equal(t, importedPackage.packet.GetSource().GetContentSha256(), reexport.GetLineage().GetSourceBaseSha256())
	require.True(t, proto.Equal(importedPackage.packet.GetTokenSet(), reexport.GetTokenSet()), "unchanged imported source tokens must survive an RCL re-export exactly")
	require.NotEqual(t, importedPackage.packetHash, reexport.GetLineage().GetSourceBaseSha256(), "lineage source base pins native source bytes, while packet identity is carried separately")
	require.Empty(t, reexport.GetLineage().GetTargetBaseRevision(), "a new RCL workspace has no declared receiving base")
	require.Empty(t, reexport.GetLineage().GetTargetBaseSha256(), "a new RCL workspace has no declared receiving base")
}

func TestRCLReexportUsesCurrentThemeAndPreservesImportedTokenIdentity(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	importedPackage, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	workspace, err := convertInterchangeRegion(importedPackage, "page/home", "Imported page")
	require.NoError(t, err)
	workspace.Id = "ws-imported-theme"
	workspace.Revision = 2
	workspace.ThemeJson = `{"accent":"#abcdef"}`
	bundle, err := buildWorkspaceBundle(workspace, nil, nil)
	require.NoError(t, err)
	var reexport commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &reexport))
	require.Equal(t, "react-component-library", reexport.GetTokenSet().GetOwner())
	require.Equal(t, "#abcdef", reexport.GetTokenSet().GetTokens()[0].GetValue())
	var found bool
	for _, disposition := range reexport.GetReceipt().GetDispositions() {
		if disposition.GetSourcePath() == "rclInterchange.tokenSet" {
			found = true
			require.Equal(t, commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, disposition.GetStatus())
			require.Contains(t, disposition.GetReason(), "common packet carries the current RCL theme token set")
		}
	}
	require.True(t, found, "the displaced source token set must be explicitly reported as preserved in the native payload")
}

func TestRCLReexportDoesNotFabricateLineageOrTrustMalformedImportMetadata(t *testing.T) {
	plain := &workspacev1.Workspace{Id: "ws-authored", Name: "Authored", Revision: 1, OptionsJson: `{"theme":"plain"}`}
	bundle, err := buildWorkspaceBundle(plain, nil, nil)
	require.NoError(t, err)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &packet))
	require.Nil(t, packet.GetLineage())

	plain.OptionsJson = `{"rclInterchange":{"schema":"experience-design.interchange/v1","packetId":"broken"}}`
	_, err = buildWorkspaceBundle(plain, nil, nil)
	require.ErrorContains(t, err, "retained RCL interchange packet identity or digest is incomplete")
}

func TestRCLReexportRejectsRetainedPacketMutationAgainstCanonicalDigest(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	workspace, err := convertInterchangeRegion(pkg, "page/home", "Imported page")
	require.NoError(t, err)
	workspace.Id = "ws-tampered-packet"
	workspace.Revision = 2
	var options map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(workspace.OptionsJson), &options))
	var metadata interchangeImportMetadata
	require.NoError(t, json.Unmarshal(options["rclInterchange"], &metadata))
	metadata.Packet.TokenSet.Tokens[0].Value = "#fedcba"
	metadata.TokenSet.Tokens[0].Value = "#fedcba"
	newHash, err := contracts.DesignTokenSetContentSHA256(metadata.TokenSet)
	require.NoError(t, err)
	metadata.Packet.TokenSet.ContentSha256 = newHash
	metadata.TokenSet.ContentSha256 = newHash
	options["rclInterchange"], err = json.Marshal(metadata)
	require.NoError(t, err)
	optionsJSON, err := json.Marshal(options)
	require.NoError(t, err)
	workspace.OptionsJson = string(optionsJSON)
	_, err = buildWorkspaceBundle(workspace, nil, nil)
	require.ErrorContains(t, err, "canonical digest")
}

func TestRCLReexportAcceptsLegacyPacketWhenStoredDigestMatchesCanonicalBytes(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	workspace, err := convertInterchangeRegion(pkg, "page/home", "Legacy imported page")
	require.NoError(t, err)
	workspace.Id = "ws-legacy-packet"
	workspace.Revision = 2
	var options map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(workspace.OptionsJson), &options))
	var metadata interchangeImportMetadata
	require.NoError(t, json.Unmarshal(options["rclInterchange"], &metadata))
	metadata.PacketCanonicalSHA256 = "" // imports predating the explicit canonical digest
	options["rclInterchange"], err = json.Marshal(metadata)
	require.NoError(t, err)
	optionsJSON, err := json.Marshal(options)
	require.NoError(t, err)
	workspace.OptionsJson = string(optionsJSON)
	bundle, err := buildWorkspaceBundle(workspace, nil, nil)
	require.NoError(t, err)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(bundle.InterchangeJSON, &packet))
	require.Equal(t, pkg.packet.GetPacketId(), packet.GetLineage().GetParentPacketId())
}

func TestReadsAndImportsPackageWrittenByLPBSOwner(t *testing.T) {
	packagePath := filepath.Join("testdata", "lpbs-basic")
	pkg, err := readInterchangePackageDirectory(packagePath)
	require.NoError(t, err)
	require.Equal(t, "landing-page-business-suite", pkg.packet.GetSource().GetOwner())
	require.Equal(t, "presentation/starter", pkg.packet.GetSource().GetDocumentId())
	require.Equal(t, "r7", pkg.packet.GetSource().GetRevision())
	require.Equal(t, uint64(3), pkg.manifest.SourceGeneration)
	require.Len(t, pkg.packet.GetRegions(), 1)
	require.True(t, strings.HasPrefix(pkg.packet.GetRegions()[0].GetId(), "page/"))
	workspace, err := convertInterchangeRegion(pkg, pkg.packet.GetRegions()[0].GetId(), "LPBS producer fixture")
	require.NoError(t, err)
	require.Contains(t, workspace.GetPages()[0].GetSpecJson(), "A useful page")
}

func TestImportInterchangeUsesNormalWorkspaceCreateAfterPackageVerification(t *testing.T) {
	root := filepath.Join("testdata", "lpbs-basic")
	producerPackage, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	regionID := producerPackage.packet.GetRegions()[0].GetId()
	var createCalls int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			createCalls++
			require.Equal(t, workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED, req.GetProvenance())
			require.Equal(t, 1, len(req.GetPages()))
			require.Empty(t, req.GetPages()[0].GetId())
			require.Contains(t, req.GetOptionsJson(), "landing-page-business-suite")
			return &workspacev1.CreateWorkspaceResponse{Workspace: &workspacev1.Workspace{Id: "ws-interchange", Name: req.GetName(), Revision: 1}}, nil
		},
	))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-interchange")
	out, err := cliapptest.RunCommand(t, command, core, root, "--region="+regionID, "--name=Imported page")
	require.NoError(t, err)
	require.Contains(t, out, "Imported region "+regionID)
	require.Contains(t, out, "ws-interchange")
	require.Equal(t, 1, createCalls)
}

func TestImportInterchangeRejectsTamperedPackageBeforeWorkspaceMutation(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "document.json"), []byte(`{"tampered":true}`), 0o600))
	var createCalls int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, _ *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			createCalls++
			return &workspacev1.CreateWorkspaceResponse{Workspace: &workspacev1.Workspace{Id: "unexpected", Revision: 1}}, nil
		},
	))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-interchange")
	_, err = cliapptest.RunCommand(t, command, core, root, "--region=page/home")
	require.Error(t, err)
	require.Contains(t, err.Error(), "bytes do not match")
	require.Zero(t, createCalls)
}

func TestReadInterchangePackageRejectsUnlistedFilesAndSymlinks(t *testing.T) {
	t.Run("unlisted file", func(t *testing.T) {
		root, _, _ := interchangeFixtureDirectory(t)
		require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("not covered by packet"), 0o600))
		_, err := readInterchangePackageDirectory(root)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unlisted file")
	})
	t.Run("symlink", func(t *testing.T) {
		root, _, _ := interchangeFixtureDirectory(t)
		link := filepath.Join(root, "linked-document.json")
		if err := os.Symlink(filepath.Join(root, "document.json"), link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := readInterchangePackageDirectory(root)
		require.Error(t, err)
		require.Contains(t, err.Error(), "symlink")
	})
}

func TestVerifyLPBSInterchangeManifestRejectsRightsUpgrade(t *testing.T) {
	root, _, native := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	manifest, err := os.ReadFile(filepath.Join(root, "package.json"))
	require.NoError(t, err)
	pkg.packet.Materials[0].UseStatus = commonv1.DesignUseStatus_DESIGN_USE_STATUS_SHIPPING_AUTHORIZED
	err = verifyLPBSInterchangeManifest(manifest, pkg.packet, pkg.packetHash, map[string][]byte{"document.json": native})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown-rights status")
}

func TestConvertInterchangeRegionBoundsTreeBeforeWorkspaceCreation(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	deep := &commonv1.DesignNode{Id: "deep", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT, Text: "bounded"}
	for i := 0; i < maxInterchangeRegionDepth; i++ {
		deep = &commonv1.DesignNode{Id: "parent-" + string(rune('a'+i)), Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_CONTAINER, Children: []*commonv1.DesignNode{deep}}
	}
	pkg.packet.Regions[0].Nodes = []*commonv1.DesignNode{deep}
	_, err = convertInterchangeRegion(pkg, "page/home", "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "level RCL import limit")
}

func TestSafeInterchangeLabelRemovesControlCharacters(t *testing.T) {
	require.Equal(t, "LPBS imported page", safeInterchangeLabel("LPBS\nimported\x1bpage"))
}
