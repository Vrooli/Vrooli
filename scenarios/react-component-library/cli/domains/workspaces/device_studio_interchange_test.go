package workspaces

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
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

func deviceStudioPackageFixture(t *testing.T, mediaType string, use commonv1.DesignUseStatus) string {
	return deviceStudioPackageFixtureRevision(t, mediaType, use, 1)
}

func deviceStudioPackageFixtureRevision(t *testing.T, mediaType string, use commonv1.DesignUseStatus, revision int64) string {
	t.Helper()
	root := t.TempDir()
	var mediaBuffer bytes.Buffer
	screen := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			screen.Set(x, y, color.RGBA{R: uint8(revision), G: 64, B: 192, A: 255})
		}
	}
	require.NoError(t, png.Encode(&mediaBuffer, screen))
	media := mediaBuffer.Bytes()
	mediaHash := digestHex(media)
	native := []byte(`{"presentation":{"sourceMediaId":"fixture-screen"},"motionMode":"MOTION_MODE_FIXED"}`)
	nativeHash := digestHex(native)
	packetIdentity, err := json.Marshal([]string{"device-studio", "fixture-project", "fixture-shot", fmt.Sprint(revision), nativeHash})
	require.NoError(t, err)
	region := &commonv1.DesignRegion{
		Id: "screen-content", SelectorFormat: "device-studio.shot-presentation/v1", Selector: "ShotSnapshot.presentation.source_media_id",
		Nodes: []*commonv1.DesignNode{{Id: "screen-content-image", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE, AssetRef: "fixture-screen"}},
	}
	region.BaseSha256, err = contracts.DesignRegionContentSHA256(region)
	require.NoError(t, err)
	packet := &commonv1.DesignInterchangePacket{
		Schema: "experience-design.interchange/v1", PacketId: "device-studio:" + digestHex(packetIdentity),
		Source:        &commonv1.DesignOwnerIdentity{Owner: "device-studio", DocumentId: "fixture-shot", Revision: fmt.Sprint(revision), ContentSha256: nativeHash},
		NativePayload: &commonv1.DesignPayloadRef{Path: "shot.json", MediaType: "application/json", Format: "protobuf-json", Schema: "vrooli.device_studio.v1.shots.ShotSnapshot", ContentSha256: nativeHash, SizeBytes: int64(len(native))},
		Regions:       []*commonv1.DesignRegion{region},
		Materials:     []*commonv1.DesignMaterial{{Ref: "fixture-screen", Path: "media/" + mediaHash, ContentSha256: mediaHash, MediaType: mediaType, UseStatus: use}},
		Receipt:       &commonv1.DesignAdapterReceipt{Adapter: deviceShotPackageFormat, AdapterVersion: "1", SourceSha256: nativeHash, Result: commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED, Dispositions: []*commonv1.DesignDisposition{{SourcePath: "ShotSnapshot.scene", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "native scene role remains in the package"}}},
	}
	packetBytes, err := (protojson.MarshalOptions{Indent: "  "}).Marshal(packet)
	require.NoError(t, err)
	packetBytes = append(packetBytes, '\n')
	packetHash := digestHex(packetBytes)
	manifest := deviceStudioPackage{
		Owner: "device-studio", Format: deviceShotPackageFormat, SourceProjectID: "fixture-project", SourceShotID: "fixture-shot", SourceRevision: revision, Name: "Synthetic screen", NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot",
		PayloadPath: "shot.json", PayloadSHA256: nativeHash, InterchangePath: "design_packet.json", InterchangeSHA256: packetHash,
		Media: []deviceStudioMedia{{SourceMediaID: "fixture-screen", OriginalName: "synthetic-screen.png", MediaType: mediaType, SizeBytes: int64(len(media)), SHA256: mediaHash, Path: "media/" + mediaHash}},
	}
	canonical := manifest
	canonical.PackageSHA256 = ""
	canonicalBytes, err := json.Marshal(canonical)
	require.NoError(t, err)
	manifest.PackageSHA256 = digestHex(canonicalBytes)
	manifestBytes, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "package.json"), manifestBytes, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shot.json"), native, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "design_packet.json"), packetBytes, 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(root, "media"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "media", mediaHash), media, 0o600))
	return root
}

func TestDeviceStudioArchiveZipRoundTripsExactPackageMembers(t *testing.T) {
	root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	verified, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	bundle, err := zipDeviceStudioPackage(verified.rawFiles)
	require.NoError(t, err)
	require.NoError(t, validateDeviceStudioArchiveZIP(bundle))
	reader, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		stream, openErr := entry.Open()
		require.NoError(t, openErr)
		got, readErr := io.ReadAll(stream)
		require.NoError(t, readErr)
		require.NoError(t, stream.Close())
		require.Equal(t, verified.rawFiles[entry.Name], got, entry.Name)
		seen[entry.Name] = true
	}
	require.Len(t, seen, len(verified.rawFiles))
}

func TestReadDeviceStudioPackageAndPreserveUnknownRights(t *testing.T) {
	root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	require.NotNil(t, pkg.device)
	require.Equal(t, "fixture-shot", pkg.packet.GetSource().GetDocumentId())
	require.Len(t, pkg.packet.GetRegions(), 1)
	workspace, material, err := convertDeviceStudioReference(pkg, "Synthetic reference")
	require.NoError(t, err)
	require.Equal(t, "Synthetic reference", workspace.GetName())
	require.Contains(t, workspace.GetSummary(), "not an editable page design")
	require.Equal(t, "image", material.MediaType[:5])
	var importedMetadata struct {
		RCL interchangeImportMetadata `json:"rclInterchange"`
	}
	require.NoError(t, json.Unmarshal([]byte(workspace.GetOptionsJson()), &importedMetadata))
	require.Equal(t, pkg.device.PayloadSHA256, importedMetadata.RCL.NativePayload.GetContentSha256())
	require.Equal(t, pkg.device.Media[0].SHA256, importedMetadata.RCL.Materials[0].GetContentSha256())
	require.Equal(t, commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN, importedMetadata.RCL.Materials[0].GetUseStatus())
	require.Contains(t, workspace.GetPages()[0].GetSpecJson(), "referenceOnly")
}

func TestImportDeviceStudioPackageCreatesReferenceOnlyWorkspaceAndAsset(t *testing.T) {
	root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	var createCalls, assetCalls, saveCalls int
	var savedWorkspace *workspacev1.Workspace
	var uploadedAsset *workspacev1.WorkspaceAsset
	var uploadedData []byte
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			createCalls++
			require.Contains(t, req.GetSummary(), "not an editable page design")
			require.Contains(t, req.GetOptionsJson(), "device-studio")
			pages := req.GetPages()
			pages[0].Displays[0].States[0].Id = "state-reference"
			return &workspacev1.CreateWorkspaceResponse{Workspace: &workspacev1.Workspace{Id: "ws-device-reference", Name: req.GetName(), Summary: req.GetSummary(), OptionsJson: req.GetOptionsJson(), Pages: pages, Revision: 1}}, nil
		}))
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
			assetCalls++
			uploadedData = append([]byte(nil), req.GetData()...)
			uploadedAsset = &workspacev1.WorkspaceAsset{Id: "asset-reference", WorkspaceId: req.GetWorkspaceId(), Name: req.GetName(), Mime: req.GetMime(), Url: "/api/workspaces/ws-device-reference/assets/asset-reference", Rights: &workspacev1.WorkspaceAssetRights{Status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED}}
			return &workspacev1.CreateWorkspaceAssetResponse{Asset: uploadedAsset}, nil
		}))
	mux.Handle(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.SaveWorkspaceRequest) (*workspacev1.SaveWorkspaceResponse, error) {
			saveCalls++
			require.Equal(t, "ex15-fixture-test", req.GetActor())
			require.Contains(t, req.GetWorkspace().GetPages()[0].GetSpecJson(), "/api/workspaces/ws-device-reference/assets/asset-reference")
			savedWorkspace = &workspacev1.Workspace{Id: req.GetWorkspace().GetId(), Name: req.GetWorkspace().GetName(), Revision: 2, Pages: req.GetWorkspace().GetPages(), OptionsJson: req.GetWorkspace().GetOptionsJson()}
			return &workspacev1.SaveWorkspaceResponse{Workspace: savedWorkspace}, nil
		}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-interchange")
	out, err := cliapptest.RunCommand(t, command, core, root, "--region=screen-content", "--actor=ex15-fixture-test")
	require.NoError(t, err)
	require.Contains(t, out, "reference-only")
	require.Contains(t, out, "no scenario_runtime")
	require.Equal(t, 1, createCalls)
	require.Equal(t, 1, assetCalls)
	require.Equal(t, 1, saveCalls)
	require.Equal(t, workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED, uploadedAsset.GetRights().GetStatus())
	lineage, err := buildRCLInterchangeLineage(savedWorkspace)
	require.NoError(t, err)
	var savedOptions map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(savedWorkspace.GetOptionsJson()), &savedOptions))
	var importedMetadata interchangeImportMetadata
	require.NoError(t, json.Unmarshal(savedOptions["rclInterchange"], &importedMetadata))
	require.Equal(t, importedMetadata.PacketID, lineage.GetParentPacketId())
	require.Equal(t, importedMetadata.NativePayload.GetContentSha256(), lineage.GetSourceBaseSha256())
	_, err = buildWorkspaceBundle(savedWorkspace, []*workspacev1.WorkspaceAsset{uploadedAsset}, map[string][]byte{uploadedAsset.GetId(): uploadedData})
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "rights")
	var opts map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(savedWorkspace.GetOptionsJson()), &opts))
	var metadata interchangeImportMetadata
	require.NoError(t, json.Unmarshal(opts["rclInterchange"], &metadata))
	require.Equal(t, &deviceStudioReceiverMapping{PageID: "screen-reference-page", StateID: "state-reference", NodeID: "screen-reference", AssetURL: uploadedAsset.GetUrl()}, metadata.DeviceStudioMapping)
}

func TestUpdateDeviceStudioReferencePreservesReceiverEditsAndReplayIsIdempotent(t *testing.T) {
	ws := deviceReferenceWorkspaceFixture(t)
	updatedPackage := deviceStudioPackageFixtureRevision(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN, 2)
	var saved *workspacev1.Workspace
	var saves, uploads, deletes int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(context.Context, *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
		return &workspacev1.GetWorkspaceResponse{Workspace: ws}, nil
	}))
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, func(_ context.Context, req *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
		uploads++
		require.Equal(t, "reference", req.GetFidelity())
		return &workspacev1.CreateWorkspaceAssetResponse{Asset: &workspacev1.WorkspaceAsset{Url: "/assets/revision-2", Rights: &workspacev1.WorkspaceAssetRights{Status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED}}}, nil
	}))
	mux.Handle(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, func(_ context.Context, req *workspacev1.SaveWorkspaceRequest) (*workspacev1.SaveWorkspaceResponse, error) {
		saves++
		require.Equal(t, int32(7), req.GetBaseRevision())
		saved = protoCloneWorkspace(req.GetWorkspace())
		saved.Revision = 8
		return &workspacev1.SaveWorkspaceResponse{Workspace: saved}, nil
	}))
	mux.Handle(workspaceconnect.WorkspaceServiceDeleteWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceDeleteWorkspaceAssetProcedure, func(context.Context, *workspacev1.DeleteWorkspaceAssetRequest) (*workspacev1.DeleteWorkspaceAssetResponse, error) {
		deletes++
		return &workspacev1.DeleteWorkspaceAssetResponse{Deleted: true}, nil
	}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "update-device-reference")
	out, err := cliapptest.RunCommand(t, command, core, "ws-update", updatedPackage, "--actor=test")
	require.NoError(t, err)
	require.Contains(t, out, "source revision 2")
	require.Equal(t, 1, saves)
	require.Equal(t, 1, uploads)
	require.Equal(t, "/assets/revision-2", imageSource(t, saved.Pages[0].GetSpecJson()))
	require.Equal(t, "receiver title", saved.GetSummary())
	updatedArgs := saved.GetPages()[0].GetDisplays()[0].GetStates()[0].GetArgsJson()
	require.Contains(t, updatedArgs, "receiver state")
	var stateArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(updatedArgs), &stateArgs))
	stateSpecJSON, err := json.Marshal(stateArgs["spec"])
	require.NoError(t, err)
	require.Equal(t, "/assets/revision-2", imageSource(t, string(stateSpecJSON)))
	ws = saved
	_, err = cliapptest.RunCommand(t, command, core, "ws-update", updatedPackage, "--actor=test")
	require.NoError(t, err)
	require.Equal(t, 1, saves)
	require.Equal(t, 1, uploads)
	require.Zero(t, deletes)
}

func TestUpdateDeviceStudioReferenceRefusesEditedImageAndCASConflict(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprintf("conflict-%v", conflict), func(t *testing.T) {
			ws := deviceReferenceWorkspaceFixture(t)
			if !conflict {
				ws.Pages[0].SpecJson = strings.Replace(ws.Pages[0].SpecJson, "/assets/original", "/assets/receiver-edit", 1)
			}
			pkg := deviceStudioPackageFixtureRevision(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN, 2)
			saves, deletes := 0, 0
			mux := http.NewServeMux()
			mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(context.Context, *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
				return &workspacev1.GetWorkspaceResponse{Workspace: ws}, nil
			}))
			mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, func(context.Context, *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
				return &workspacev1.CreateWorkspaceAssetResponse{Asset: &workspacev1.WorkspaceAsset{Id: "asset-new", Url: "/assets/new", Rights: &workspacev1.WorkspaceAssetRights{Status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED}}}, nil
			}))
			mux.Handle(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, func(context.Context, *workspacev1.SaveWorkspaceRequest) (*workspacev1.SaveWorkspaceResponse, error) {
				saves++
				return nil, connect.NewError(connect.CodeAborted, nil)
			}))
			mux.Handle(workspaceconnect.WorkspaceServiceDeleteWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceDeleteWorkspaceAssetProcedure, func(context.Context, *workspacev1.DeleteWorkspaceAssetRequest) (*workspacev1.DeleteWorkspaceAssetResponse, error) {
				deletes++
				return &workspacev1.DeleteWorkspaceAssetResponse{Deleted: true}, nil
			}))
			core := cliapptest.NewTestApp(t, mux)
			group, err := Register(core, cliapptest.ReadManifest(t))
			require.NoError(t, err)
			cmd := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "update-device-reference")
			_, err = cliapptest.RunCommand(t, cmd, core, "ws-update", pkg, "--actor=test")
			require.Error(t, err)
			if conflict {
				require.Contains(t, err.Error(), "changed during Device Studio update")
				require.Contains(t, err.Error(), "new asset asset-new was removed")
				require.Equal(t, 1, saves)
				require.Equal(t, 1, deletes)
			} else {
				require.Contains(t, err.Error(), "receiver edited")
				require.Zero(t, saves)
				require.Zero(t, deletes)
			}
		})
	}
}

func TestUpdateDeviceStudioReferenceRefusesEditedMappedStateSpec(t *testing.T) {
	ws := deviceReferenceWorkspaceFixture(t)
	state := ws.Pages[0].Displays[0].States[0]
	var args map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(state.GetArgsJson()), &args))
	var spec map[string]any
	require.NoError(t, json.Unmarshal(args["spec"], &spec))
	spec["children"].([]any)[0].(map[string]any)["props"].(map[string]any)["src"] = "/assets/state-edit"
	args["spec"], _ = json.Marshal(spec)
	argsJSON, err := json.Marshal(args)
	require.NoError(t, err)
	state.ArgsJson = string(argsJSON)
	pkg := deviceStudioPackageFixtureRevision(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN, 2)
	var uploads int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(context.Context, *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
		return &workspacev1.GetWorkspaceResponse{Workspace: ws}, nil
	}))
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, func(context.Context, *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
		uploads++
		return nil, nil
	}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "update-device-reference")
	_, err = cliapptest.RunCommand(t, command, core, "ws-update", pkg, "--actor=test")
	require.Error(t, err)
	require.Contains(t, err.Error(), "receiver edited the source-owned image reference")
	require.Zero(t, uploads)
}

func TestUpdateDeviceStudioReferenceRejectsStaleSourceRevision(t *testing.T) {
	ws := deviceReferenceWorkspaceFixture(t)
	newerPath := deviceStudioPackageFixtureRevision(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN, 2)
	newer, err := readInterchangePackageDirectory(newerPath)
	require.NoError(t, err)
	var options map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(ws.GetOptionsJson()), &options))
	var metadata interchangeImportMetadata
	require.NoError(t, json.Unmarshal(options["rclInterchange"], &metadata))
	metadata.DeviceStudioPackage = newer.device
	options["rclInterchange"], err = json.Marshal(metadata)
	require.NoError(t, err)
	optionsJSON, err := json.Marshal(options)
	require.NoError(t, err)
	ws.OptionsJson = string(optionsJSON)
	stalePath := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(context.Context, *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
		return &workspacev1.GetWorkspaceResponse{Workspace: ws}, nil
	}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "update-device-reference")
	_, err = cliapptest.RunCommand(t, command, core, "ws-update", stalePath, "--actor=test")
	require.Error(t, err)
	require.Contains(t, err.Error(), "stale Device Studio revision")
}

func deviceReferenceWorkspaceFixture(t *testing.T) *workspacev1.Workspace {
	t.Helper()
	pkgPath := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	pkg, err := readInterchangePackageDirectory(pkgPath)
	require.NoError(t, err)
	ws, _, err := convertDeviceStudioReference(pkg, "fixture")
	require.NoError(t, err)
	ws.Id = "ws-update"
	ws.Revision = 7
	ws.Summary = "receiver title"
	ws.Pages[0].Displays[0].States[0].Id = "state-reference"
	require.NoError(t, rewriteImportedMedia(ws, map[string]string{"media/" + pkg.device.Media[0].SHA256: "/assets/original"}))
	require.NoError(t, setDeviceStudioReceiverMapping(ws, "/assets/original"))
	args := map[string]json.RawMessage{"receiver": json.RawMessage(`"receiver state"`)}
	var spec json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(ws.Pages[0].GetSpecJson()), &spec))
	args["spec"] = spec
	argsJSON, err := json.Marshal(args)
	require.NoError(t, err)
	ws.Pages[0].Displays[0].States[0].ArgsJson = string(argsJSON)
	return ws
}
func imageSource(t *testing.T, raw string) string {
	t.Helper()
	var spec map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &spec))
	children := spec["children"].([]any)
	return children[0].(map[string]any)["props"].(map[string]any)["src"].(string)
}
func protoCloneWorkspace(ws *workspacev1.Workspace) *workspacev1.Workspace {
	return proto.Clone(ws).(*workspacev1.Workspace)
}

func TestDeviceStudioImportRejectsRightsUpgradeBeforeWorkspaceMutation(t *testing.T) {
	root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_SHIPPING_AUTHORIZED)
	var createCalls int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, _ *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			createCalls++
			return &workspacev1.CreateWorkspaceResponse{}, nil
		}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-interchange")
	_, err = cliapptest.RunCommand(t, command, core, root, "--region=screen-content")
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "unknown")
	require.Zero(t, createCalls)
}

func TestDeviceStudioImportRollsBackNewWorkspaceWhenAssetUploadFails(t *testing.T) {
	root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	var deleteCalls int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.CreateWorkspaceRequest) (*workspacev1.CreateWorkspaceResponse, error) {
			return &workspacev1.CreateWorkspaceResponse{Workspace: &workspacev1.Workspace{Id: "ws-partial", Name: req.GetName(), Revision: 1, OptionsJson: req.GetOptionsJson(), Pages: req.GetPages()}}, nil
		}))
	mux.Handle(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceCreateWorkspaceAssetProcedure,
		func(context.Context, *workspacev1.CreateWorkspaceAssetRequest) (*workspacev1.CreateWorkspaceAssetResponse, error) {
			return nil, connect.NewError(connect.CodeInternal, nil)
		}))
	mux.Handle(workspaceconnect.WorkspaceServiceDeleteWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceDeleteWorkspaceProcedure,
		func(_ context.Context, req *workspacev1.DeleteWorkspaceRequest) (*workspacev1.DeleteWorkspaceResponse, error) {
			deleteCalls++
			require.Equal(t, "ws-partial", req.GetId())
			return &workspacev1.DeleteWorkspaceResponse{}, nil
		}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "import-interchange")
	_, err = cliapptest.RunCommand(t, command, core, root, "--region=screen-content", "--actor=ex15-fixture-test")
	require.Error(t, err)
	require.Equal(t, 1, deleteCalls)
}

func TestDeviceStudioPackageRequiresSupportedImageType(t *testing.T) {
	root := deviceStudioPackageFixture(t, "image/webp", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	_, err := readInterchangePackageDirectory(root)
	require.Error(t, err)
	require.Contains(t, err.Error(), "supported image")
}

func TestDeviceStudioPackageRejectsAlteredManifestPacketAndImageBytes(t *testing.T) {
	t.Run("outer manifest unknown field", func(t *testing.T) {
		root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
		raw, err := os.ReadFile(filepath.Join(root, "package.json"))
		require.NoError(t, err)
		raw = append(raw[:len(raw)-1], []byte(`,"unexpected":true}`)...)
		require.NoError(t, os.WriteFile(filepath.Join(root, "package.json"), raw, 0o600))
		_, err = readInterchangePackageDirectory(root)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unknown field")
	})
	t.Run("packet bytes", func(t *testing.T) {
		root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
		raw, err := os.ReadFile(filepath.Join(root, "design_packet.json"))
		require.NoError(t, err)
		raw[len(raw)-1] = ' '
		require.NoError(t, os.WriteFile(filepath.Join(root, "design_packet.json"), raw, 0o600))
		_, err = readInterchangePackageDirectory(root)
		require.Error(t, err)
		require.Contains(t, err.Error(), "packet digest")
	})
	t.Run("image bytes", func(t *testing.T) {
		root := deviceStudioPackageFixture(t, "image/png", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
		entries, err := os.ReadDir(filepath.Join(root, "media"))
		require.NoError(t, err)
		require.Len(t, entries, 1)
		mediaPath := filepath.Join(root, "media", entries[0].Name())
		data, err := os.ReadFile(mediaPath)
		require.NoError(t, err)
		data[len(data)-1] ^= 1
		require.NoError(t, os.WriteFile(mediaPath, data, 0o600))
		_, err = readInterchangePackageDirectory(root)
		require.Error(t, err)
		require.Contains(t, err.Error(), "bytes do not match")
	})
}
