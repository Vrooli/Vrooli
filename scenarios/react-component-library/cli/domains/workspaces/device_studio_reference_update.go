package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
)

func setDeviceStudioReceiverMapping(ws *workspacev1.Workspace, assetURL string) error {
	var options map[string]json.RawMessage
	if err := json.Unmarshal([]byte(ws.GetOptionsJson()), &options); err != nil {
		return err
	}
	var metadata interchangeImportMetadata
	if err := json.Unmarshal(options["rclInterchange"], &metadata); err != nil {
		return err
	}
	stateID := ""
	if len(ws.GetPages()) > 0 && len(ws.GetPages()[0].GetDisplays()) > 0 && len(ws.GetPages()[0].GetDisplays()[0].GetStates()) > 0 {
		stateID = ws.GetPages()[0].GetDisplays()[0].GetStates()[0].GetId()
	}
	if stateID == "" {
		return errors.New("created Device Studio workspace returned no reference state ID")
	}
	metadata.DeviceStudioMapping = &deviceStudioReceiverMapping{PageID: "screen-reference-page", StateID: stateID, NodeID: "screen-reference", AssetURL: assetURL}
	var err error
	options["rclInterchange"], err = json.Marshal(metadata)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(options)
	if err != nil {
		return err
	}
	ws.OptionsJson = string(encoded)
	return nil
}

func decodeMappedImageSpec(raw, nodeID, expectedURL string) (map[string]any, error) {
	var spec map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&spec); err != nil {
		return nil, err
	}
	children, ok := spec["children"].([]any)
	if !ok {
		return nil, errors.New("mapped composition has no image children")
	}
	found := 0
	for _, child := range children {
		node, ok := child.(map[string]any)
		if !ok || node["id"] != nodeID {
			continue
		}
		props, ok := node["props"].(map[string]any)
		if !ok || props["src"] != expectedURL {
			return nil, errors.New("receiver edited the source-owned image reference; refusing update")
		}
		found++
	}
	if found != 1 {
		return nil, errors.New("mapped source-owned image reference is missing or ambiguous")
	}
	return spec, nil
}

func setMappedImageURL(spec map[string]any, nodeID, url string) {
	for _, child := range spec["children"].([]any) {
		node, ok := child.(map[string]any)
		if ok && node["id"] == nodeID {
			node["props"].(map[string]any)["src"] = url
		}
	}
}

func (h *handlers) updateDeviceStudioReferenceCall(ctx cliapp.RunContext) error {
	id := strings.TrimSpace(ctx.Positional("id"))
	if id == "" {
		return errors.New("workspace id is required")
	}
	actor := strings.TrimSpace(ctx.Flag("actor"))
	if actor == "" {
		return errors.New("--actor is required to save the updated reference workspace")
	}
	pkg, err := readInterchangePackageDirectory(strings.TrimSpace(ctx.Positional("path")))
	if err != nil {
		return err
	}
	if pkg.device == nil {
		return errors.New("a verified Device Studio shot package is required")
	}
	response, err := h.client.GetWorkspace(context.Background(), connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError("read reference workspace", err, nil)
	}
	if response == nil || response.Msg == nil || response.Msg.GetWorkspace() == nil {
		return errors.New("server returned no reference workspace")
	}
	ws := response.Msg.GetWorkspace()
	var options map[string]json.RawMessage
	if err := json.Unmarshal([]byte(ws.GetOptionsJson()), &options); err != nil {
		return fmt.Errorf("decode workspace import metadata: %w", err)
	}
	var metadata interchangeImportMetadata
	if err := json.Unmarshal(options["rclInterchange"], &metadata); err != nil {
		return fmt.Errorf("decode workspace import metadata: %w", err)
	}
	baseline := metadata.DeviceStudioPackage
	mapping := metadata.DeviceStudioMapping
	if baseline == nil || mapping == nil {
		return errors.New("workspace has no Device Studio reference update baseline/mapping")
	}
	if baseline.SourceProjectID != pkg.device.SourceProjectID || baseline.SourceShotID != pkg.device.SourceShotID {
		return errors.New("Device Studio project/shot identity does not match the imported baseline")
	}
	if pkg.device.SourceRevision == baseline.SourceRevision {
		if pkg.device.PackageSHA256 == baseline.PackageSHA256 {
			return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Device Studio revision %d is already applied to workspace %s at revision %d.", baseline.SourceRevision, id, ws.GetRevision())}})
		}
		return errors.New("same Device Studio source revision has different package content; refusing non-identical replay")
	}
	if pkg.device.SourceRevision < baseline.SourceRevision {
		return fmt.Errorf("stale Device Studio revision %d; workspace baseline is %d", pkg.device.SourceRevision, baseline.SourceRevision)
	}
	pageIndex := -1
	for i, page := range ws.GetPages() {
		if page.GetId() == mapping.PageID {
			pageIndex = i
			break
		}
	}
	if pageIndex < 0 {
		return errors.New("mapped source-reference page is missing")
	}
	page := ws.Pages[pageIndex]
	pageSpec, err := decodeMappedImageSpec(page.GetSpecJson(), mapping.NodeID, mapping.AssetURL)
	if err != nil {
		return fmt.Errorf("page fallback spec: %w", err)
	}
	var mappedState *workspacev1.WorkspaceState
	for _, display := range page.GetDisplays() {
		for _, state := range display.GetStates() {
			if state.GetId() == mapping.StateID {
				if mappedState != nil {
					return errors.New("mapped source reference state ID is ambiguous")
				}
				mappedState = state
			}
		}
	}
	if mappedState == nil {
		return errors.New("mapped source-reference state is missing")
	}
	var stateArgs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(mappedState.GetArgsJson()), &stateArgs); err != nil {
		return fmt.Errorf("decode mapped state args: %w", err)
	}
	stateSpecJSON, ok := stateArgs["spec"]
	if !ok {
		return errors.New("mapped state has no explicit spec composition")
	}
	stateSpec, err := decodeMappedImageSpec(string(stateSpecJSON), mapping.NodeID, mapping.AssetURL)
	if err != nil {
		return fmt.Errorf("mapped state spec: %w", err)
	}
	var material *deviceStudioMedia
	for i := range pkg.device.Media {
		if len(pkg.packet.GetRegions()) == 1 && len(pkg.packet.GetRegions()[0].GetNodes()) == 1 && pkg.device.Media[i].SourceMediaID == pkg.packet.GetRegions()[0].GetNodes()[0].GetAssetRef() {
			material = &pkg.device.Media[i]
			break
		}
	}
	if material == nil {
		return errors.New("new Device Studio package has no media matching the imported screen reference")
	}
	assetResponse, err := h.client.CreateWorkspaceAsset(context.Background(), connect.NewRequest(&workspacev1.CreateWorkspaceAssetRequest{WorkspaceId: id, Name: safeInterchangeLabel(material.OriginalName), Mime: material.MediaType, Data: pkg.files[material.Path], Fidelity: "reference"}))
	if err != nil {
		return cliapp.WrapAPIError("upload updated Device Studio reference image", err, nil)
	}
	if assetResponse == nil || assetResponse.Msg == nil || assetResponse.Msg.GetAsset() == nil {
		return errors.New("server returned no updated reference asset")
	}
	asset := assetResponse.Msg.GetAsset()
	if asset.GetRights().GetStatus() != workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED {
		return errors.New("updated Device Studio reference asset did not retain unspecified rights")
	}
	newURL := strings.TrimSpace(asset.GetUrl())
	if newURL == "" {
		return errors.New("server returned an empty updated reference asset URL")
	}
	setMappedImageURL(pageSpec, mapping.NodeID, newURL)
	pageJSON, err := json.Marshal(pageSpec)
	if err != nil {
		return err
	}
	page.SpecJson = string(pageJSON)
	setMappedImageURL(stateSpec, mapping.NodeID, newURL)
	stateSpecJSON, err = json.Marshal(stateSpec)
	if err != nil {
		return err
	}
	stateArgs["spec"] = stateSpecJSON
	stateArgsJSON, err := json.Marshal(stateArgs)
	if err != nil {
		return err
	}
	mappedState.ArgsJson = string(stateArgsJSON)
	baselineCopy := *pkg.device
	metadata.DeviceStudioPackage = &baselineCopy
	metadata.DeviceStudioMapping.AssetURL = newURL
	metadata.SourceManifestSHA256 = pkg.device.PackageSHA256
	metadata.Source = pkg.packet.GetSource()
	metadata.Packet = pkg.packet
	metadata.PacketSHA256 = pkg.packetHash
	metadata.PacketCanonicalSHA256, err = canonicalInterchangePacketSHA256(pkg.packet)
	if err != nil {
		return fmt.Errorf("hash updated Device Studio packet: %w", err)
	}
	metadata.PacketID = pkg.packet.GetPacketId()
	metadata.NativePayload = pkg.packet.GetNativePayload()
	metadata.Region = pkg.packet.GetRegions()[0]
	metadata.Materials = pkg.packet.GetMaterials()
	metadata.SourceReceipt = pkg.packet.GetReceipt()
	options["rclInterchange"], err = json.Marshal(metadata)
	if err != nil {
		return err
	}
	optionsJSON, err := json.Marshal(options)
	if err != nil {
		return err
	}
	ws.OptionsJson = string(optionsJSON)
	saved, err := h.client.SaveWorkspace(context.Background(), connect.NewRequest(&workspacev1.SaveWorkspaceRequest{Workspace: ws, BaseRevision: ws.GetRevision(), Actor: actor}))
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) && ce.Code() == connect.CodeAborted {
			_, cleanupErr := h.client.DeleteWorkspaceAsset(context.Background(), connect.NewRequest(&workspacev1.DeleteWorkspaceAssetRequest{WorkspaceId: id, AssetId: asset.GetId()}))
			if cleanupErr != nil {
				return fmt.Errorf("workspace %s changed during Device Studio update at base revision %d; no update was saved; cleanup of new asset %s failed: %v", id, ws.GetRevision(), asset.GetId(), cleanupErr)
			}
			return fmt.Errorf("workspace %s changed during Device Studio update at base revision %d; no update was saved and new asset %s was removed", id, ws.GetRevision(), asset.GetId())
		}
		return cliapp.WrapAPIError("save updated Device Studio reference", err, nil)
	}
	if saved == nil || saved.Msg == nil || saved.Msg.GetWorkspace() == nil {
		return errors.New("server returned no saved workspace")
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Updated Device Studio reference to source revision %d in workspace %s, revision %d.", pkg.device.SourceRevision, id, saved.Msg.GetWorkspace().GetRevision())}, Changes: []string{"replaced only the mapped screen-reference image URL and source baseline", "preserved other receiver workspace fields and edits", "asset rights remain unspecified/unknown; reference-only status is retained"}})
}
