package workspaces

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

func cloneJSONMap(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	b, e := json.Marshal(v)
	require.NoError(t, e)
	var out map[string]any
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

func TestUpdateLPBSSourceExactReplayAndRejectsTamperedBaseline(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	ws, err := convertInterchangeRegion(pkg, "page/home", "")
	require.NoError(t, err)
	ws.Id = "ws-replay"
	ws.Revision = 5
	options := map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal([]byte(ws.OptionsJson), &options))
	var retained interchangeImportMetadata
	require.NoError(t, json.Unmarshal(options["rclInterchange"], &retained))
	// Build a self-consistent retained baseline and package replay identity.
	packetJSON, err := json.Marshal(retained.Packet)
	require.NoError(t, err)
	// The fixture importer stores the exact protojson packet digest; read it from
	// the verified package rather than relying on encoding/json field ordering.
	packetBytes, err := os.ReadFile(filepath.Join(root, "design_packet.json"))
	require.NoError(t, err)
	retained.PacketSHA256 = digestHex(packetBytes)
	_ = packetJSON
	options["rclInterchange"], err = json.Marshal(retained)
	require.NoError(t, err)
	optionsBytes, err := json.Marshal(options)
	require.NoError(t, err)
	ws.OptionsJson = string(optionsBytes)
	var saves int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(_ context.Context, _ *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
		return &workspacev1.GetWorkspaceResponse{Workspace: ws}, nil
	}))
	mux.Handle(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, func(_ context.Context, _ *workspacev1.SaveWorkspaceRequest) (*workspacev1.SaveWorkspaceResponse, error) {
		saves++
		return nil, nil
	}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "update-lpbs-source")
	out, err := cliapptest.RunCommand(t, command, core, "ws-replay", root, "--apply", "--actor=test")
	require.NoError(t, err)
	require.Contains(t, out, "already applied")
	require.Zero(t, saves)

	// A packet object altered after import must not pass as the exact replay
	// merely because the wrapper still carries the old packet identifier/hash.
	require.NoError(t, json.Unmarshal([]byte(ws.GetOptionsJson()), &options))
	require.NoError(t, json.Unmarshal(options["rclInterchange"], &retained))
	retained.Packet.PacketId = "lpbs:presentation-7:tampered"
	options["rclInterchange"], err = json.Marshal(retained)
	require.NoError(t, err)
	optionsBytes, err = json.Marshal(options)
	require.NoError(t, err)
	ws.OptionsJson = string(optionsBytes)
	_, err = cliapptest.RunCommand(t, command, core, "ws-replay", root, "--apply", "--actor=test")
	require.ErrorContains(t, err, "retained LPBS packet/hash/native-payload identity is invalid")
	require.Zero(t, saves)
}

func TestUpdateLPBSSourceRejectsStaleGenerationBeforeSave(t *testing.T) {
	root, _, _ := interchangeFixtureDirectory(t)
	pkg, err := readInterchangePackageDirectory(root)
	require.NoError(t, err)
	ws, err := convertInterchangeRegion(pkg, "page/home", "Stale source test")
	require.NoError(t, err)
	ws.Id = "ws-stale-generation"
	ws.Revision = 5

	packetBytes, err := os.ReadFile(filepath.Join(root, "design_packet.json"))
	require.NoError(t, err)
	var packet commonv1.DesignInterchangePacket
	require.NoError(t, protojson.Unmarshal(packetBytes, &packet))
	packet.PacketId = "lpbs:presentation-7:older-source"
	packetBytes, err = (protojson.MarshalOptions{Multiline: true, Indent: "  "}).Marshal(&packet)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "design_packet.json"), packetBytes, 0o600))
	manifestBytes, err := os.ReadFile(filepath.Join(root, "package.json"))
	require.NoError(t, err)
	var manifest lpbsInterchangeManifest
	require.NoError(t, json.Unmarshal(manifestBytes, &manifest))
	manifest.SourceGeneration = 2 // the retained receiver baseline is generation 3
	manifest.InterchangeSHA256 = digestHex(packetBytes)
	manifest.PackageSHA256 = ""
	canonicalManifest, err := json.Marshal(manifest)
	require.NoError(t, err)
	manifest.PackageSHA256 = digestHex(canonicalManifest)
	manifestBytes, err = json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "package.json"), manifestBytes, 0o600))

	var saves int
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(_ context.Context, _ *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
		return &workspacev1.GetWorkspaceResponse{Workspace: ws}, nil
	}))
	mux.Handle(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceSaveWorkspaceProcedure, func(_ context.Context, _ *workspacev1.SaveWorkspaceRequest) (*workspacev1.SaveWorkspaceResponse, error) {
		saves++
		return nil, nil
	}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "update-lpbs-source")
	_, err = cliapptest.RunCommand(t, command, core, "ws-stale-generation", root, "--apply", "--actor=test")
	require.ErrorContains(t, err, "stale LPBS source generation 2")
	require.Zero(t, saves)
}

func TestLPBSMergePreservesDisjointReceiverEditAndSourceSibling(t *testing.T) {
	base := map[string]any{"id": "page", "children": []any{map[string]any{"id": "title", "props": map[string]any{"text": "base"}}}}
	receiver := cloneJSONMap(t, base)
	receiver["children"].([]any)[0].(map[string]any)["props"].(map[string]any)["text"] = "local"
	proposed := cloneJSONMap(t, base)
	proposed["children"] = append(proposed["children"].([]any), map[string]any{"id": "subtitle", "props": map[string]any{"text": "new source sibling"}})
	var conflicts []string
	got := mergeLPBSValue(base, receiver, proposed, "", &conflicts)
	require.Empty(t, conflicts)
	children := got.(map[string]any)["children"].([]any)
	require.Len(t, children, 2)
	require.Equal(t, "local", children[0].(map[string]any)["props"].(map[string]any)["text"])
	require.Equal(t, "subtitle", children[1].(map[string]any)["id"])
}

func TestLPBSMergeReportsSamePropertyConflict(t *testing.T) {
	base := map[string]any{"props": map[string]any{"text": "base"}}
	receiver := map[string]any{"props": map[string]any{"text": "local"}}
	proposed := map[string]any{"props": map[string]any{"text": "source"}}
	var conflicts []string
	got := mergeLPBSValue(base, receiver, proposed, "", &conflicts)
	require.Equal(t, []string{"/props/text"}, conflicts)
	require.Equal(t, "local", got.(map[string]any)["props"].(map[string]any)["text"])
}

func TestLPBSMergeRejectsDivergentSameIDInsertions(t *testing.T) {
	var conflicts []string
	got := mergeLPBSChildren(nil, []any{map[string]any{"id": "new", "text": "receiver"}}, []any{map[string]any{"id": "new", "text": "source"}}, "/children", &conflicts)
	require.Contains(t, conflicts, "/children/new")
	require.Equal(t, "receiver", got[0].(map[string]any)["text"])
}
