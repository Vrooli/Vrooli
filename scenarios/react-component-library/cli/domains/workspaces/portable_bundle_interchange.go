package workspaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const designInterchangeSchema = "experience-design.interchange/v1"

// buildRCLInterchangeLineage links a re-export to the immediately imported
// packet and pins that packet's native source payload hash. It does not claim
// a target-side update base: interchange imports create fresh RCL workspaces,
// so no receiver base was declared.
func buildRCLInterchangeLineage(workspace *workspacev1.Workspace) (*commonv1.DesignLineage, error) {
	if workspace == nil {
		return nil, errors.New("RCL workspace is required to read imported interchange lineage")
	}
	rawOptions := strings.TrimSpace(workspace.GetOptionsJson())
	if rawOptions == "" || rawOptions == "{}" || rawOptions == "null" {
		return nil, nil
	}
	var options map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawOptions), &options); err != nil {
		if strings.Contains(rawOptions, `"rclInterchange"`) {
			return nil, fmt.Errorf("decode retained RCL interchange metadata: %w", err)
		}
		return nil, nil
	}
	metadataJSON, imported := options["rclInterchange"]
	if !imported {
		return nil, nil
	}
	var metadata interchangeImportMetadata
	if err := json.Unmarshal(metadataJSON, &metadata); err != nil {
		return nil, fmt.Errorf("decode retained RCL interchange metadata: %w", err)
	}
	packet := metadata.Packet
	if metadata.Schema != designInterchangeSchema || packet == nil || metadata.PacketID == "" || metadata.PacketID != packet.GetPacketId() || metadata.Schema != packet.GetSchema() || !isSHA256(metadata.PacketSHA256) {
		return nil, errors.New("retained RCL interchange packet identity or digest is incomplete")
	}
	canonicalPacketHash, err := canonicalInterchangePacketSHA256(packet)
	if err != nil {
		return nil, fmt.Errorf("hash retained RCL interchange packet: %w", err)
	}
	if metadata.PacketCanonicalSHA256 != "" {
		if !isSHA256(metadata.PacketCanonicalSHA256) || metadata.PacketCanonicalSHA256 != canonicalPacketHash {
			return nil, errors.New("retained RCL interchange packet content does not match its canonical digest")
		}
	} else if metadata.PacketSHA256 != canonicalPacketHash {
		return nil, errors.New("legacy retained RCL interchange packet cannot be verified from its stored digest")
	}
	if metadata.Source == nil || !proto.Equal(metadata.Source, packet.GetSource()) || metadata.NativePayload == nil || !proto.Equal(metadata.NativePayload, packet.GetNativePayload()) || !isSHA256(packet.GetSource().GetContentSha256()) || packet.GetSource().GetContentSha256() != packet.GetNativePayload().GetContentSha256() {
		return nil, errors.New("retained RCL interchange source identity does not match its packet")
	}
	if metadata.Region == nil {
		return nil, errors.New("retained RCL interchange region identity is missing")
	}
	regionFound := false
	for _, region := range packet.GetRegions() {
		if proto.Equal(metadata.Region, region) {
			regionFound = true
			break
		}
	}
	if !regionFound {
		return nil, errors.New("retained RCL interchange region does not match its packet")
	}
	return &commonv1.DesignLineage{
		ParentPacketId:   metadata.PacketID,
		SourceBaseSha256: packet.GetSource().GetContentSha256(),
	}, nil
}

func buildRCLRetainedInterchangeTokenSet(workspace *workspacev1.Workspace) (*commonv1.DesignTokenSet, error) {
	var options map[string]json.RawMessage
	if err := json.Unmarshal([]byte(workspace.GetOptionsJson()), &options); err != nil {
		if strings.Contains(workspace.GetOptionsJson(), `"rclInterchange"`) {
			return nil, fmt.Errorf("decode retained RCL interchange token metadata: %w", err)
		}
		return nil, nil
	}
	metadataJSON, exists := options["rclInterchange"]
	if !exists {
		return nil, nil
	}
	var metadata interchangeImportMetadata
	if err := json.Unmarshal(metadataJSON, &metadata); err != nil {
		return nil, fmt.Errorf("decode retained RCL interchange token metadata: %w", err)
	}
	if metadata.TokenSet == nil {
		return nil, nil
	}
	if metadata.Packet == nil || !proto.Equal(metadata.Packet.GetTokenSet(), metadata.TokenSet) {
		return nil, errors.New("retained RCL interchange token set does not match its source packet")
	}
	contentHash, err := contracts.DesignTokenSetContentSHA256(metadata.TokenSet)
	if err != nil || !isSHA256(metadata.TokenSet.GetContentSha256()) || contentHash != metadata.TokenSet.GetContentSha256() {
		return nil, errors.New("retained RCL interchange token set content hash is invalid")
	}
	return proto.Clone(metadata.TokenSet).(*commonv1.DesignTokenSet), nil
}

func buildWorkspaceInterchangePacket(source, portable *workspacev1.Workspace, portableJSON []byte, assets []workspaceBundleAsset) (*commonv1.DesignInterchangePacket, error) {
	if source == nil || portable == nil {
		return nil, errors.New("RCL workspace identity is required for interchange")
	}
	workspaceHash := digestHex(portableJSON)
	packetID := fmt.Sprintf("rcl-workspace-%s-r%d-%s", source.GetId(), source.GetRevision(), workspaceHash[:12])
	lineage, err := buildRCLInterchangeLineage(source)
	if err != nil {
		return nil, err
	}
	retainedTokenSet, err := buildRCLRetainedInterchangeTokenSet(source)
	if err != nil {
		return nil, err
	}
	packet := &commonv1.DesignInterchangePacket{
		Schema:        designInterchangeSchema,
		PacketId:      packetID,
		Source:        &commonv1.DesignOwnerIdentity{Owner: "react-component-library", DocumentId: source.GetId(), Revision: fmt.Sprint(source.GetRevision()), ContentSha256: workspaceHash, SourceUri: "rcl://workspace/" + url.PathEscape(source.GetId())},
		NativePayload: &commonv1.DesignPayloadRef{Path: "workspace.json", MediaType: "application/json", Format: "protobuf-json", Schema: "react-component-library.v1.workspace.Workspace", ContentSha256: workspaceHash, SizeBytes: int64(len(portableJSON))},
		Lineage:       lineage,
		Variants:      buildRCLInterchangeVariants(portable),
		Materials:     buildRCLInterchangeMaterials(assets),
	}

	materialByPath := make(map[string]string, len(assets))
	ambiguousMaterialPaths := make(map[string]bool)
	for _, asset := range assets {
		portablePath := "./" + asset.Path
		if existing, found := materialByPath[portablePath]; found && existing != asset.ID {
			delete(materialByPath, portablePath)
			ambiguousMaterialPaths[portablePath] = true
			continue
		}
		if !ambiguousMaterialPaths[portablePath] {
			materialByPath[portablePath] = asset.ID
		}
	}
	for _, page := range portable.GetPages() {
		for _, display := range page.GetDisplays() {
			for _, state := range display.GetStates() {
				raw := state.GetArgsJson()
				if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" || strings.TrimSpace(raw) == "null" {
					raw = page.GetSpecJson()
				}
				root, err := parseRCLInterchangeRoot(raw)
				if err != nil {
					return nil, fmt.Errorf("page %q display %q state %q: %w", page.GetId(), display.GetId(), state.GetId(), err)
				}
				region := &commonv1.DesignRegion{
					Id:             page.GetId() + "." + display.GetId() + "." + state.GetId(),
					SelectorFormat: "rcl.workspace-state/v1",
					Selector:       "page/" + page.GetId() + "/display/" + display.GetId() + "/state/" + state.GetId(),
				}
				node, dispositions := lowerRCLInterchangeNode(root, "workspace.pages["+page.GetId()+"].displays["+display.GetId()+"].states["+state.GetId()+"]", materialByPath, ambiguousMaterialPaths)
				if node != nil {
					region.Nodes = []*commonv1.DesignNode{node}
				}
				baseHash, err := contracts.DesignRegionContentSHA256(region)
				if err != nil {
					return nil, fmt.Errorf("page %q display %q state %q: hash common design region: %w", page.GetId(), display.GetId(), state.GetId(), err)
				}
				region.BaseSha256 = baseHash
				packet.Regions = append(packet.Regions, region)
				packet.Receipt = appendDispositions(packet.Receipt, dispositions...)
			}
		}
	}

	packet.Receipt = appendDispositions(packet.Receipt,
		&commonv1.DesignDisposition{SourcePath: "workspace.pages", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "The complete editable RCL workspace remains available in native_payload; the common regions are a bounded projection."},
		&commonv1.DesignDisposition{SourcePath: "workspace.layout.props", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "RCL-specific layout properties and algorithms remain in the native workspace and are not applied by this projection."},
		&commonv1.DesignDisposition{SourcePath: "workspace.behavior", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "The common packet does not carry RCL application behavior, callbacks, or data bindings."},
	)
	for _, asset := range assets {
		var rights workspacev1.WorkspaceAssetRights
		_ = protojson.Unmarshal(asset.Rights, &rights)
		otherUses := make([]string, 0, len(rights.GetAllowedUses()))
		for _, use := range rights.GetAllowedUses() {
			if use != "scenario_runtime" {
				otherUses = append(otherUses, use)
			}
		}
		packet.Receipt = appendDispositions(packet.Receipt,
			&commonv1.DesignDisposition{
				SourcePath: fmt.Sprintf("manifest.assets[%s].rights.allowedUses[scenario_runtime]", asset.ID),
				TargetPath: fmt.Sprintf("materials[%s].use_status", asset.ID),
				Status:     commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED,
				Reason:     "The recorded RCL scenario_runtime assertion maps to the matching common status; it does not imply broader shipping or publication rights.",
			},
			&commonv1.DesignDisposition{
				SourcePath: fmt.Sprintf("manifest.assets[%s].rights", asset.ID),
				TargetPath: fmt.Sprintf("materials[%s].evidence_ref", asset.ID),
				Status:     commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED,
				Reason:     "The full RCL declaration remains in manifest.json and is referenced as evidence; this packet does not independently validate legal rights.",
			},
		)
		if len(otherUses) > 0 {
			packet.Receipt = appendDispositions(packet.Receipt, &commonv1.DesignDisposition{
				SourcePath: fmt.Sprintf("manifest.assets[%s].rights.allowedUses[other]", asset.ID),
				Status:     commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED,
				Reason:     fmt.Sprintf("Additional RCL allowed-use assertions (%s) remain in the complete native rights record in manifest.json; the common packet has no field for this set.", strings.Join(otherUses, ", ")),
			})
		}
	}
	packet.Receipt.Adapter = "react-component-library.workspace-bundle"
	packet.Receipt.AdapterVersion = workspaceBundleSchema
	packet.Receipt.SourceSha256 = workspaceHash
	packet.Receipt.Result = commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED
	if theme, err := buildRCLInterchangeTokenSet(source); err != nil {
		return nil, err
	} else if theme != nil {
		packet.TokenSet = theme
		packet.Receipt = appendDispositions(packet.Receipt,
			&commonv1.DesignDisposition{SourcePath: "workspace.theme_json", TargetPath: "token_set.tokens", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, Reason: "Flat string-valued theme entries are copied byte-for-value as opaque named tokens; no token interpretation or consumer mapping is claimed."},
			&commonv1.DesignDisposition{SourcePath: "workspace.theme_json", TargetPath: "token_set.id/revision", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_NORMALIZED, Reason: "Token-set identity and revision are deterministic content identifiers derived from the exact theme JSON; they are not native RCL token-set revisions."},
		)
		if retainedTokenSet != nil {
			packet.Receipt = appendDispositions(packet.Receipt, &commonv1.DesignDisposition{SourcePath: "rclInterchange.tokenSet", TargetPath: "native_payload.options_json.rclInterchange.tokenSet", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: fmt.Sprintf("Original %s token set %s revision %s remains unchanged in the native payload; the common packet carries the current RCL theme token set.", retainedTokenSet.GetOwner(), retainedTokenSet.GetId(), retainedTokenSet.GetRevision())})
		}
	} else if retainedTokenSet != nil {
		packet.TokenSet = retainedTokenSet
		packet.Receipt = appendDispositions(packet.Receipt, &commonv1.DesignDisposition{SourcePath: "rclInterchange.tokenSet", TargetPath: "token_set", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: fmt.Sprintf("Original %s token set %s revision %s and its content hash are copied unchanged; no RCL theme token set replaced it.", retainedTokenSet.GetOwner(), retainedTokenSet.GetId(), retainedTokenSet.GetRevision())})
	} else if strings.TrimSpace(source.GetThemeJson()) != "" && strings.TrimSpace(source.GetThemeJson()) != "{}" && strings.TrimSpace(source.GetThemeJson()) != "null" {
		packet.Receipt = appendDispositions(packet.Receipt, &commonv1.DesignDisposition{SourcePath: "workspace.theme_json", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Theme JSON remains in the native payload because this owner adapter could not safely map a flat string token set."})
	} else {
		packet.Receipt = appendDispositions(packet.Receipt, &commonv1.DesignDisposition{SourcePath: "workspace.theme_json", TargetPath: "token_set", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "No workspace token identity or values are present; generated CSS fallbacks do not establish an owner token set."})
	}
	return packet, nil
}

func appendDispositions(receipt *commonv1.DesignAdapterReceipt, values ...*commonv1.DesignDisposition) *commonv1.DesignAdapterReceipt {
	if receipt == nil {
		receipt = &commonv1.DesignAdapterReceipt{}
	}
	receipt.Dispositions = append(receipt.Dispositions, values...)
	return receipt
}

func buildRCLInterchangeVariants(workspace *workspacev1.Workspace) []*commonv1.DesignVariant {
	variants := []*commonv1.DesignVariant{}
	seen := map[string]bool{}
	for _, page := range workspace.GetPages() {
		if !seen["page/"+page.GetId()] {
			variants = append(variants, &commonv1.DesignVariant{Kind: "page", Id: page.GetId(), Label: page.GetName()})
			seen["page/"+page.GetId()] = true
		}
		for _, display := range page.GetDisplays() {
			for _, state := range display.GetStates() {
				displayID := page.GetId() + "/" + display.GetId()
				stateID := displayID + "/" + state.GetId()
				if !seen["display/"+displayID] {
					variants = append(variants, &commonv1.DesignVariant{Kind: "display", Id: displayID, Label: display.GetId(), ViewportWidth: display.GetWidth(), ViewportHeight: display.GetHeight()})
					seen["display/"+displayID] = true
				}
				if !seen["state/"+stateID] {
					variants = append(variants, &commonv1.DesignVariant{Kind: "state", Id: stateID, Label: state.GetName()})
					seen["state/"+stateID] = true
				}
			}
		}
	}
	return variants
}

func buildRCLInterchangeMaterials(assets []workspaceBundleAsset) []*commonv1.DesignMaterial {
	materials := make([]*commonv1.DesignMaterial, 0, len(assets))
	for _, asset := range assets {
		var rights workspacev1.WorkspaceAssetRights
		_ = protojson.Unmarshal(asset.Rights, &rights)
		materials = append(materials, &commonv1.DesignMaterial{
			Ref: asset.ID, ContentSha256: asset.SHA256, SourceUri: rights.GetSourceLocator(),
			LicenseId: rights.GetLicenseId(), LicenseUri: rights.GetLicenseUrl(), Attribution: rights.GetAttribution(),
			UseStatus:   commonv1.DesignUseStatus_DESIGN_USE_STATUS_SCENARIO_RUNTIME,
			EvidenceRef: fmt.Sprintf("manifest.json#/assets/%s/rights (revision %d; scenario_runtime asserted)", url.PathEscape(asset.ID), asset.RightsRevision),
			Path:        asset.Path, MediaType: asset.MIME,
		})
	}
	return materials
}

func buildRCLInterchangeTokenSet(workspace *workspacev1.Workspace) (*commonv1.DesignTokenSet, error) {
	raw := strings.TrimSpace(workspace.GetThemeJson())
	if raw == "" || raw == "{}" || raw == "null" {
		return nil, nil
	}
	var tokens map[string]any
	if err := json.Unmarshal([]byte(raw), &tokens); err != nil || len(tokens) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(tokens))
	for name := range tokens {
		names = append(names, name)
	}
	sort.Strings(names)
	themeHash := digestHex([]byte(workspace.GetThemeJson()))
	set := &commonv1.DesignTokenSet{Owner: "react-component-library", Id: "theme-" + themeHash[:16], Revision: themeHash, ContentSha256: themeHash}
	for _, name := range names {
		value, ok := tokens[name].(string)
		if !ok {
			return nil, nil
		}
		set.Tokens = append(set.Tokens, &commonv1.DesignToken{Name: name, Value: value, ValueKind: "opaque"})
	}
	if len(set.Tokens) == 0 {
		return nil, nil
	}
	contentHash, err := contracts.DesignTokenSetContentSHA256(set)
	if err != nil {
		return nil, err
	}
	set.ContentSha256 = contentHash
	return set, nil
}

func parseRCLInterchangeRoot(raw string) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode composition JSON: %w", err)
	}
	if object, ok := value.(map[string]any); ok {
		if spec, found := object["spec"]; found {
			value = spec
		}
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("composition root must be an object")
	}
	return root, nil
}

func lowerRCLInterchangeNode(raw map[string]any, sourcePath string, materialByPath map[string]string, ambiguousMaterialPaths map[string]bool) (*commonv1.DesignNode, []*commonv1.DesignDisposition) {
	id, _ := raw["id"].(string)
	nodeType, _ := raw["type"].(string)
	dispositions := []*commonv1.DesignDisposition{}
	props, _ := raw["props"].(map[string]any)
	kind := commonv1.DesignNodeKind_DESIGN_NODE_KIND_UNSPECIFIED
	switch nodeType {
	case "page", "stack", "row", "grid", "surface", "card", "divider", "spacer", "slot":
		kind = commonv1.DesignNodeKind_DESIGN_NODE_KIND_CONTAINER
	case "text":
		kind = commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT
	case "image":
		kind = commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE
	case "link":
		kind = commonv1.DesignNodeKind_DESIGN_NODE_KIND_LINK
	case "button":
		kind = commonv1.DesignNodeKind_DESIGN_NODE_KIND_BUTTON
	default:
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "RCL node type has no supported common semantic mapping; native content is preserved."})
		return nil, dispositions
	}
	if id == "" {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + ".id", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "RCL node has no stable id and cannot be projected."})
		return nil, dispositions
	}
	node := &commonv1.DesignNode{Id: sourcePath + "/" + id, Kind: kind, Attributes: map[string]string{"rcl.id": id}}
	if value, ok := props["text"].(string); ok && (kind == commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT || kind == commonv1.DesignNodeKind_DESIGN_NODE_KIND_LINK || kind == commonv1.DesignNodeKind_DESIGN_NODE_KIND_BUTTON) {
		node.Text = value
	}
	for _, key := range []string{"role", "aria-label", "accessibleName"} {
		if value, ok := props[key].(string); ok && value != "" {
			node.Attributes[key] = value
		}
	}
	if kind == commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE {
		if src, ok := props["src"].(string); ok {
			if ambiguousMaterialPaths[src] {
				dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + ".props.src", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Multiple native asset identities share these content-addressed bytes; the common node asset_ref is left unset to avoid choosing one rights record."})
			} else if ref := materialByPath[src]; ref == "" {
				dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + ".props.src", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Image source is not a declared bundled material."})
			} else {
				node.AssetRef = ref
			}
		}
	}
	if len(props) > 0 {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + ".props", TargetPath: "regions.nodes", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "RCL-specific layout and behavior properties remain in native_payload; only the explicitly supported common fields are projected."})
	}
	if children, ok := raw["children"].([]any); ok {
		for index, childValue := range children {
			child, ok := childValue.(map[string]any)
			if !ok {
				dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: fmt.Sprintf("%s.children[%d]", sourcePath, index), Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Malformed child node is preserved only in native_payload."})
				continue
			}
			projected, childDispositions := lowerRCLInterchangeNode(child, fmt.Sprintf("%s.children[%d]", sourcePath, index), materialByPath, ambiguousMaterialPaths)
			dispositions = append(dispositions, childDispositions...)
			if projected != nil {
				node.Children = append(node.Children, projected)
			}
		}
	}
	return node, dispositions
}

func verifyWorkspaceInterchangePacket(packet *commonv1.DesignInterchangePacket, workspaceBytes []byte, manifest workspaceBundleManifest) error {
	if packet.GetSchema() != designInterchangeSchema || packet.GetSource() == nil || packet.GetNativePayload() == nil {
		return errors.New("workspace package interchange packet is incomplete")
	}
	if packet.GetSource().GetOwner() != "react-component-library" || packet.GetSource().GetDocumentId() != manifest.WorkspaceID || packet.GetSource().GetRevision() != fmt.Sprint(manifest.WorkspaceRevision) {
		return errors.New("workspace package interchange source identity does not match the RCL workspace")
	}
	payload := packet.GetNativePayload()
	if payload == nil || payload.GetPath() != "workspace.json" || payload.GetFormat() != "protobuf-json" || payload.GetSchema() != "react-component-library.v1.workspace.Workspace" || payload.GetContentSha256() != digestHex(workspaceBytes) || payload.GetSizeBytes() != int64(len(workspaceBytes)) || packet.GetSource().GetContentSha256() != digestHex(workspaceBytes) {
		return errors.New("workspace package interchange native payload does not match workspace.json")
	}
	if packet.GetReceipt() == nil || packet.GetReceipt().GetResult() != commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED {
		return errors.New("workspace package interchange must report semantic conversion as unsupported")
	}
	declared := map[string]bool{}
	assetByID := map[string]workspaceBundleAsset{}
	for _, asset := range manifest.Assets {
		declared[asset.ID] = false
		assetByID[asset.ID] = asset
	}
	for _, material := range packet.GetMaterials() {
		asset, exists := assetByID[material.GetRef()]
		if !exists || material.GetPath() != asset.Path {
			return fmt.Errorf("workspace package interchange material %q is not in the RCL manifest", material.GetRef())
		}
		if material.GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_SCENARIO_RUNTIME || material.GetContentSha256() != asset.SHA256 || material.GetMediaType() != asset.MIME {
			return fmt.Errorf("workspace package interchange material %q overstates RCL runtime rights", material.GetRef())
		}
		var rights workspacev1.WorkspaceAssetRights
		if err := protojson.Unmarshal(asset.Rights, &rights); err != nil {
			return fmt.Errorf("workspace package asset %q has invalid rights data: %w", asset.ID, err)
		}
		if material.GetSourceUri() != rights.GetSourceLocator() || material.GetAttribution() != rights.GetAttribution() || material.GetLicenseId() != rights.GetLicenseId() || material.GetLicenseUri() != rights.GetLicenseUrl() || !strings.Contains(material.GetEvidenceRef(), "scenario_runtime asserted") {
			return fmt.Errorf("workspace package interchange material %q does not preserve the RCL rights evidence", material.GetRef())
		}
		declared[material.GetRef()] = true
	}
	for id, found := range declared {
		if !found {
			return fmt.Errorf("workspace package interchange is missing material %q", id)
		}
	}
	for _, region := range packet.GetRegions() {
		for _, node := range region.GetNodes() {
			if err := verifyRCLPacketAssetRefs(node, declared); err != nil {
				return err
			}
		}
	}
	return nil
}

func verifyRCLPacketAssetRefs(node *commonv1.DesignNode, materials map[string]bool) error {
	if node.GetAssetRef() != "" && !materials[node.GetAssetRef()] {
		return fmt.Errorf("workspace package interchange node %q references an undeclared material %q", node.GetId(), node.GetAssetRef())
	}
	for _, child := range node.GetChildren() {
		if err := verifyRCLPacketAssetRefs(child, materials); err != nil {
			return err
		}
	}
	return nil
}
