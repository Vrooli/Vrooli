package workspaces

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const workspaceBundleSchema = "rcl.workspace-package/v1"
const maxWorkspaceBundleBytes = 128 << 20
const maxWorkspaceBundleArchiveBytes = maxWorkspaceBundleBytes + (16 << 20)
const maxWorkspaceBundleManifestBytes = 1 << 20
const maxPortableWorkspaceJSONBytes = 16 << 20

type workspaceBundleManifest struct {
	Schema                  string                 `json:"schema"`
	RightsNotice            string                 `json:"rightsNotice"`
	WorkspaceID             string                 `json:"workspaceId"`
	WorkspaceRevision       int32                  `json:"workspaceRevision"`
	SourceWorkspaceSHA256   string                 `json:"sourceWorkspaceSha256"`
	PortableWorkspaceSHA256 string                 `json:"portableWorkspaceSha256"`
	WorkspacePath           string                 `json:"workspacePath"`
	DesignPacketPath        string                 `json:"designPacketPath,omitempty"`
	DesignPacketSHA256      string                 `json:"designPacketSha256,omitempty"`
	Assets                  []workspaceBundleAsset `json:"assets"`
}

type workspaceBundleAsset struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Path           string          `json:"path"`
	MIME           string          `json:"mime"`
	Fidelity       string          `json:"fidelity"`
	Bytes          int64           `json:"bytes"`
	SHA256         string          `json:"sha256"`
	RightsRevision int32           `json:"rightsRevision"`
	Rights         json.RawMessage `json:"rights"`
}

type portableWorkspaceBundle struct {
	Manifest        workspaceBundleManifest
	WorkspaceJSON   []byte
	InterchangeJSON []byte
	Assets          map[string][]byte
}

func referencedWorkspaceAssets(workspace *workspacev1.Workspace, assets []*workspacev1.WorkspaceAsset) ([]*workspacev1.WorkspaceAsset, error) {
	assetsByURL := make(map[string]*workspacev1.WorkspaceAsset, len(assets))
	for _, asset := range assets {
		if asset != nil && asset.GetWorkspaceId() == workspace.GetId() {
			assetsByURL[asset.GetUrl()] = asset
		}
	}
	used := map[string]*workspacev1.WorkspaceAsset{}
	for _, page := range workspace.GetPages() {
		rawJSON := []string{page.GetSpecJson()}
		for _, display := range page.GetDisplays() {
			for _, state := range display.GetStates() {
				rawJSON = append(rawJSON, state.GetArgsJson())
			}
		}
		for _, raw := range rawJSON {
			if err := collectReferencedImageAssets(raw, assetsByURL, used); err != nil {
				return nil, fmt.Errorf("page %q: %w", page.GetId(), err)
			}
		}
	}
	ids := make([]string, 0, len(used))
	for id := range used {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*workspacev1.WorkspaceAsset, 0, len(ids))
	for _, id := range ids {
		out = append(out, used[id])
	}
	return out, nil
}

func collectReferencedImageAssets(raw string, assetsByURL map[string]*workspacev1.WorkspaceAsset, used map[string]*workspacev1.WorkspaceAsset) error {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" || strings.TrimSpace(raw) == "null" {
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return fmt.Errorf("unreadable composition JSON: %w", err)
	}
	var visit func(any) error
	visit = func(node any) error {
		switch typed := node.(type) {
		case map[string]any:
			if typed["type"] == "image" {
				if props, ok := typed["props"].(map[string]any); ok {
					if source, ok := props["src"].(string); ok && strings.TrimSpace(source) != "" {
						asset, found := assetsByURL[source]
						if !found {
							return fmt.Errorf("image layer %q references a source that is not a listed asset owned by this workspace", typed["id"])
						}
						used[asset.GetId()] = asset
					}
				}
			}
			for _, child := range typed {
				if err := visit(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range typed {
				if err := visit(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(value)
}

// buildWorkspaceBundle converts only workspace-owned asset URLs to relative,
// content-addressed paths. Every material must have a current digest-bound
// declaration that permits scenario runtime use. Remote and inline images are
// intentionally refused because this export cannot verify their rights.
func buildWorkspaceBundle(workspace *workspacev1.Workspace, assets []*workspacev1.WorkspaceAsset, assetBytes map[string][]byte) (portableWorkspaceBundle, error) {
	if workspace == nil || strings.TrimSpace(workspace.GetId()) == "" {
		return portableWorkspaceBundle{}, errors.New("workspace identity is required")
	}
	original, err := protojson.Marshal(workspace)
	if err != nil {
		return portableWorkspaceBundle{}, fmt.Errorf("encode source workspace: %w", err)
	}
	snapshot := proto.Clone(workspace).(*workspacev1.Workspace)
	assetsByURL := make(map[string]*workspacev1.WorkspaceAsset, len(assets))
	for _, asset := range assets {
		if asset == nil || asset.GetWorkspaceId() != workspace.GetId() {
			continue
		}
		assetsByURL[asset.GetUrl()] = asset
	}
	used := map[string]*workspacev1.WorkspaceAsset{}
	for _, page := range snapshot.GetPages() {
		page.SpecJson, err = rewriteImageSources(page.GetSpecJson(), assetsByURL, used)
		if err != nil {
			return portableWorkspaceBundle{}, fmt.Errorf("page %q: %w", page.GetId(), err)
		}
		for _, display := range page.GetDisplays() {
			for _, state := range display.GetStates() {
				state.ArgsJson, err = rewriteImageSources(state.GetArgsJson(), assetsByURL, used)
				if err != nil {
					return portableWorkspaceBundle{}, fmt.Errorf("page %q display %q state %q: %w", page.GetId(), display.GetId(), state.GetId(), err)
				}
			}
		}
	}
	portableJSON, err := protojson.Marshal(snapshot)
	if err != nil {
		return portableWorkspaceBundle{}, fmt.Errorf("encode portable workspace: %w", err)
	}
	if len(portableJSON) > maxPortableWorkspaceJSONBytes {
		return portableWorkspaceBundle{}, errors.New("workspace JSON exceeds the portable package limit")
	}

	manifest := workspaceBundleManifest{
		Schema:                  workspaceBundleSchema,
		RightsNotice:            "Rights are recorded declarations, not automated legal review.",
		WorkspaceID:             workspace.GetId(),
		WorkspaceRevision:       workspace.GetRevision(),
		SourceWorkspaceSHA256:   digestHex(original),
		PortableWorkspaceSHA256: digestHex(portableJSON),
		WorkspacePath:           "workspace.json",
		Assets:                  make([]workspaceBundleAsset, 0, len(used)),
	}
	assetFiles := make(map[string][]byte, len(used))
	usedIDs := make([]string, 0, len(used))
	for id := range used {
		usedIDs = append(usedIDs, id)
	}
	sort.Strings(usedIDs)
	for _, id := range usedIDs {
		asset := used[id]
		if err := validateScenarioRuntimeRights(asset); err != nil {
			return portableWorkspaceBundle{}, fmt.Errorf("asset %q (%s): %w", asset.GetName(), id, err)
		}
		data, ok := assetBytes[id]
		if !ok || len(data) == 0 {
			return portableWorkspaceBundle{}, fmt.Errorf("asset %q (%s): bytes were not supplied", asset.GetName(), id)
		}
		actualDigest := digestHex(data)
		if !strings.EqualFold(asset.GetSha256(), actualDigest) {
			return portableWorkspaceBundle{}, fmt.Errorf("asset %q (%s): byte digest mismatch", asset.GetName(), id)
		}
		if int64(len(data)) != asset.GetBytes() {
			return portableWorkspaceBundle{}, fmt.Errorf("asset %q (%s): byte length mismatch", asset.GetName(), id)
		}
		extension := extensionForMime(asset.GetMime())
		assetPath := "media/" + actualDigest + extension
		rightsJSON, err := protojson.Marshal(asset.GetRights())
		if err != nil {
			return portableWorkspaceBundle{}, fmt.Errorf("asset %q (%s): encode rights declaration: %w", asset.GetName(), id, err)
		}
		manifest.Assets = append(manifest.Assets, workspaceBundleAsset{
			ID: id, Name: asset.GetName(), Path: assetPath, MIME: asset.GetMime(), Fidelity: asset.GetFidelity(), Bytes: int64(len(data)),
			SHA256: actualDigest, RightsRevision: asset.GetRightsRevision(), Rights: rightsJSON,
		})
		assetFiles[assetPath] = append([]byte(nil), data...)
	}
	packet, err := buildWorkspaceInterchangePacket(workspace, snapshot, portableJSON, manifest.Assets)
	if err != nil {
		return portableWorkspaceBundle{}, err
	}
	packetJSON, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(packet)
	if err != nil {
		return portableWorkspaceBundle{}, fmt.Errorf("encode common design interchange packet: %w", err)
	}
	packetJSON = append(packetJSON, '\n')
	manifest.DesignPacketPath = "design_packet.json"
	manifest.DesignPacketSHA256 = digestHex(packetJSON)
	return portableWorkspaceBundle{Manifest: manifest, WorkspaceJSON: portableJSON, InterchangeJSON: packetJSON, Assets: assetFiles}, nil
}

func rewriteImageSources(raw string, assetsByURL map[string]*workspacev1.WorkspaceAsset, used map[string]*workspacev1.WorkspaceAsset) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" || strings.TrimSpace(raw) == "null" {
		return raw, nil
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", fmt.Errorf("unreadable composition JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return "", errors.New("composition JSON contains trailing values")
		}
		return "", fmt.Errorf("composition JSON has trailing data: %w", err)
	}
	var visit func(any) error
	visit = func(node any) error {
		switch typed := node.(type) {
		case map[string]any:
			if typed["type"] == "image" {
				if props, ok := typed["props"].(map[string]any); ok {
					if source, ok := props["src"].(string); ok && strings.TrimSpace(source) != "" {
						asset, found := assetsByURL[source]
						if !found {
							return fmt.Errorf("image layer %q references a source that is not a listed asset owned by this workspace", typed["id"])
						}
						if err := validateScenarioRuntimeRights(asset); err != nil {
							return fmt.Errorf("image layer %q: asset %q: %w", typed["id"], asset.GetId(), err)
						}
						props["src"] = "./" + assetPathFor(asset)
						used[asset.GetId()] = asset
					}
				}
			}
			for _, child := range typed {
				if err := visit(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range typed {
				if err := visit(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(value); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode portable composition JSON: %w", err)
	}
	return string(encoded), nil
}

func assetPathFor(asset *workspacev1.WorkspaceAsset) string {
	return "media/" + strings.ToLower(asset.GetSha256()) + extensionForMime(asset.GetMime())
}

func validateScenarioRuntimeRights(asset *workspacev1.WorkspaceAsset) error {
	if asset.GetRightsRevision() < 1 {
		return errors.New("no recorded rights revision; export is refused")
	}
	rights := asset.GetRights()
	if rights == nil || rights.GetSchemaVersion() != "rcl.workspace-asset-rights/v1" {
		return errors.New("missing or unsupported rights declaration; export is refused")
	}
	if rights.GetStatus() != workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO {
		return errors.New("asset is not cleared for scenario use; export is refused")
	}
	if strings.TrimSpace(rights.GetSourceLocator()) == "" {
		return errors.New("rights declaration has no source locator; export is refused")
	}
	if strings.TrimSpace(rights.GetLicenseId()) == "" && strings.TrimSpace(rights.GetLicenseUrl()) == "" && strings.TrimSpace(rights.GetAttribution()) == "" {
		return errors.New("rights declaration has no license or attribution; export is refused")
	}
	for _, use := range rights.GetAllowedUses() {
		if use == "scenario_runtime" {
			if strings.TrimSpace(asset.GetSha256()) == "" {
				return errors.New("asset has no content digest; export is refused")
			}
			return nil
		}
	}
	return errors.New("rights declaration does not permit scenario_runtime; export is refused")
}

func digestHex(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func extensionForMime(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	default:
		extensions, _ := mime.ExtensionsByType(mimeType)
		if len(extensions) > 0 && filepath.Ext(extensions[0]) == extensions[0] {
			return extensions[0]
		}
		return ".bin"
	}
}

func writeWorkspaceBundle(writer io.Writer, bundle portableWorkspaceBundle) error {
	archive := zip.NewWriter(writer)
	manifestJSON, err := json.MarshalIndent(bundle.Manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode package manifest: %w", err)
	}
	if len(manifestJSON) > maxWorkspaceBundleManifestBytes {
		return errors.New("workspace package manifest exceeds its size limit")
	}
	files := map[string][]byte{
		"manifest.json":  manifestJSON,
		"workspace.json": bundle.WorkspaceJSON,
	}
	if len(bundle.InterchangeJSON) > 0 {
		files["design_packet.json"] = bundle.InterchangeJSON
	}
	for name, data := range bundle.Assets {
		files[name] = data
	}
	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	for _, name := range paths {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			_ = archive.Close()
			return fmt.Errorf("add %s to package: %w", name, err)
		}
		if _, err := entry.Write(files[name]); err != nil {
			_ = archive.Close()
			return fmt.Errorf("write %s to package: %w", name, err)
		}
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("finish workspace package: %w", err)
	}
	return nil
}

func writeWorkspaceBundleFile(path string, bundle portableWorkspaceBundle) error {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "." || path == "" {
		return errors.New("--output path is required")
	}
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".rcl-workspace-*.zip")
	if err != nil {
		return fmt.Errorf("create temporary package beside %s: %w", path, err)
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := writeWorkspaceBundle(temp, bundle); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync workspace package: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close workspace package: %w", err)
	}
	info, err := os.Stat(tempName)
	if err != nil {
		return fmt.Errorf("inspect temporary workspace package: %w", err)
	}
	if info.Size() > maxWorkspaceBundleArchiveBytes {
		return errors.New("workspace package exceeds the archive size limit")
	}
	encoded, err := os.ReadFile(tempName)
	if err != nil {
		return fmt.Errorf("read temporary workspace package for verification: %w", err)
	}
	if _, err := verifyWorkspaceBundle(encoded); err != nil {
		return fmt.Errorf("verify workspace package before replace: %w", err)
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		return fmt.Errorf("set workspace package permissions: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

type verifiedWorkspaceBundle struct {
	Manifest    workspaceBundleManifest
	Workspace   *workspacev1.Workspace
	Interchange *commonv1.DesignInterchangePacket
	AssetBytes  int64
	Media       map[string][]byte
}

func verifyWorkspaceBundle(data []byte) (verifiedWorkspaceBundle, error) {
	if len(data) == 0 || int64(len(data)) > maxWorkspaceBundleArchiveBytes {
		return verifiedWorkspaceBundle{}, errors.New("workspace package is empty or exceeds the archive size limit")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return verifiedWorkspaceBundle{}, fmt.Errorf("open workspace package: %w", err)
	}
	if len(archive.File) < 2 || len(archive.File) > 515 {
		return verifiedWorkspaceBundle{}, errors.New("workspace package has an invalid entry count")
	}
	files := make(map[string][]byte, len(archive.File))
	for _, entry := range archive.File {
		name := entry.Name
		clean := path.Clean(name)
		if name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || clean != name || clean == "." || strings.HasPrefix(clean, "../") {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package contains an unsafe path %q", name)
		}
		if !entry.Mode().IsRegular() || entry.Mode()&os.ModeSymlink != 0 {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package entry %q is not a regular file", name)
		}
		if _, exists := files[name]; exists {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package repeats path %q", name)
		}
		limit := uint64(maxWorkspaceBundleBytes)
		switch name {
		case "manifest.json":
			limit = maxWorkspaceBundleManifestBytes
		case "workspace.json":
			limit = maxPortableWorkspaceJSONBytes
		case "design_packet.json":
			limit = maxWorkspaceBundleManifestBytes
		default:
			if !strings.HasPrefix(name, "media/") {
				return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package contains an unsupported entry %q", name)
			}
			limit = 8 << 20
		}
		if entry.UncompressedSize64 > limit {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package entry %q exceeds its size limit", name)
		}
		reader, err := entry.Open()
		if err != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("read workspace package entry %q: %w", name, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
		closeErr := reader.Close()
		if readErr != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("read workspace package entry %q: %w", name, readErr)
		}
		if closeErr != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("close workspace package entry %q: %w", name, closeErr)
		}
		if uint64(len(body)) != entry.UncompressedSize64 || uint64(len(body)) > limit {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package entry %q has an invalid length", name)
		}
		files[name] = body
	}
	manifestBytes, ok := files["manifest.json"]
	if !ok {
		return verifiedWorkspaceBundle{}, errors.New("workspace package is missing manifest.json")
	}
	workspaceBytes, ok := files["workspace.json"]
	if !ok {
		return verifiedWorkspaceBundle{}, errors.New("workspace package is missing workspace.json")
	}
	interchangeBytes, hasInterchange := files["design_packet.json"]
	var manifest workspaceBundleManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return verifiedWorkspaceBundle{}, fmt.Errorf("decode workspace package manifest: %w", err)
	}
	if manifest.Schema != workspaceBundleSchema || manifest.RightsNotice != "Rights are recorded declarations, not automated legal review." || manifest.WorkspacePath != "workspace.json" {
		return verifiedWorkspaceBundle{}, errors.New("workspace package declares an unsupported schema or workspace path")
	}
	if manifest.DesignPacketPath != "" && manifest.DesignPacketPath != "design_packet.json" {
		return verifiedWorkspaceBundle{}, errors.New("workspace package declares an unsupported interchange path")
	}
	if (manifest.DesignPacketPath == "") != (manifest.DesignPacketSHA256 == "") || (manifest.DesignPacketPath != "") != hasInterchange {
		return verifiedWorkspaceBundle{}, errors.New("workspace package interchange metadata does not match its entries")
	}
	if hasInterchange && (!isSHA256(manifest.DesignPacketSHA256) || digestHex(interchangeBytes) != manifest.DesignPacketSHA256) {
		return verifiedWorkspaceBundle{}, errors.New("workspace package interchange digest mismatch")
	}
	if strings.TrimSpace(manifest.WorkspaceID) == "" || manifest.WorkspaceRevision < 1 || !isSHA256(manifest.SourceWorkspaceSHA256) || !isSHA256(manifest.PortableWorkspaceSHA256) {
		return verifiedWorkspaceBundle{}, errors.New("workspace package source identity or digest is invalid")
	}
	if len(manifest.Assets) > 512 {
		return verifiedWorkspaceBundle{}, errors.New("workspace package declares too many assets")
	}
	var packet *commonv1.DesignInterchangePacket
	if hasInterchange {
		packetFiles := make(map[string][]byte, len(files)-2)
		for name, body := range files {
			if name != "manifest.json" && name != "design_packet.json" {
				packetFiles[name] = body
			}
		}
		var err error
		packet, err = contracts.ParseAndVerifyDesignInterchangePacket(interchangeBytes, packetFiles)
		if err != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("verify design interchange packet: %w", err)
		}
		if err := verifyWorkspaceInterchangePacket(packet, workspaceBytes, manifest); err != nil {
			return verifiedWorkspaceBundle{}, err
		}
	}
	if digestHex(workspaceBytes) != manifest.PortableWorkspaceSHA256 {
		return verifiedWorkspaceBundle{}, errors.New("portable workspace digest mismatch")
	}
	var workspace workspacev1.Workspace
	if err := protojson.Unmarshal(workspaceBytes, &workspace); err != nil {
		return verifiedWorkspaceBundle{}, fmt.Errorf("decode portable workspace: %w", err)
	}
	if workspace.GetId() != manifest.WorkspaceID || workspace.GetRevision() != manifest.WorkspaceRevision {
		return verifiedWorkspaceBundle{}, errors.New("workspace identity or revision does not match the manifest")
	}
	assetIDs := map[string]struct{}{}
	assetPaths := map[string]struct{}{}
	var totalAssetBytes int64
	for _, asset := range manifest.Assets {
		if strings.TrimSpace(asset.ID) == "" {
			return verifiedWorkspaceBundle{}, errors.New("workspace package contains an asset without an id")
		}
		if _, exists := assetIDs[asset.ID]; exists {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package repeats asset id %q", asset.ID)
		}
		assetIDs[asset.ID] = struct{}{}
		if !isSHA256(asset.SHA256) || strings.TrimSpace(asset.Name) == "" || !validWorkspaceAssetMime(asset.MIME) || !validWorkspaceAssetFidelity(asset.Fidelity) || asset.Path != "media/"+asset.SHA256+extensionForMime(asset.MIME) || asset.Bytes < 1 || asset.Bytes > 8<<20 {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package asset %q has invalid media metadata", asset.ID)
		}
		if asset.RightsRevision < 1 {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package asset %q has no rights revision", asset.ID)
		}
		var rights workspacev1.WorkspaceAssetRights
		if err := protojson.Unmarshal(asset.Rights, &rights); err != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package asset %q has invalid rights data: %w", asset.ID, err)
		}
		if err := validateScenarioRuntimeRights(&workspacev1.WorkspaceAsset{Rights: &rights, RightsRevision: asset.RightsRevision, Sha256: asset.SHA256}); err != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package asset %q: %w", asset.ID, err)
		}
		media, exists := files[asset.Path]
		if !exists {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package is missing media %q", asset.Path)
		}
		if int64(len(media)) != asset.Bytes || digestHex(media) != asset.SHA256 {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package media digest or length mismatch for asset %q", asset.ID)
		}
		assetPaths[asset.Path] = struct{}{}
		totalAssetBytes += asset.Bytes
		if totalAssetBytes > maxWorkspaceBundleBytes {
			return verifiedWorkspaceBundle{}, errors.New("workspace package exceeds the total media size limit")
		}
	}
	for name := range files {
		if strings.HasPrefix(name, "media/") {
			if _, expected := assetPaths[name]; !expected {
				return verifiedWorkspaceBundle{}, fmt.Errorf("workspace package has unreferenced media %q", name)
			}
		}
	}
	usedPaths, err := portableImagePaths(&workspace)
	if err != nil {
		return verifiedWorkspaceBundle{}, err
	}
	if len(usedPaths) != len(assetPaths) {
		return verifiedWorkspaceBundle{}, errors.New("workspace image references do not match the manifest asset set")
	}
	for name := range usedPaths {
		if _, exists := assetPaths[name]; !exists {
			return verifiedWorkspaceBundle{}, fmt.Errorf("workspace references unlisted media %q", name)
		}
	}
	if hasInterchange {
		expectedPacket, err := buildWorkspaceInterchangePacket(&workspace, &workspace, workspaceBytes, manifest.Assets)
		if err != nil {
			return verifiedWorkspaceBundle{}, fmt.Errorf("regenerate expected RCL design packet: %w", err)
		}
		if !proto.Equal(packet, expectedPacket) {
			return verifiedWorkspaceBundle{}, errors.New("design interchange packet does not match the regenerated RCL projection")
		}
	}
	media := make(map[string][]byte, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		media[asset.Path] = append([]byte(nil), files[asset.Path]...)
	}
	return verifiedWorkspaceBundle{Manifest: manifest, Workspace: &workspace, Interchange: packet, AssetBytes: totalAssetBytes, Media: media}, nil
}

func isSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

func validWorkspaceAssetMime(value string) bool {
	switch value {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml":
		return true
	default:
		return false
	}
}

func validWorkspaceAssetFidelity(value string) bool {
	return value == "reference" || value == "captured"
}

func portableImagePaths(workspace *workspacev1.Workspace) (map[string]struct{}, error) {
	paths := map[string]struct{}{}
	for _, page := range workspace.GetPages() {
		rawJSON := []string{page.GetSpecJson()}
		for _, display := range page.GetDisplays() {
			for _, state := range display.GetStates() {
				rawJSON = append(rawJSON, state.GetArgsJson())
			}
		}
		for _, raw := range rawJSON {
			if err := collectPortableImagePaths(raw, paths); err != nil {
				return nil, fmt.Errorf("page %q: %w", page.GetId(), err)
			}
		}
	}
	return paths, nil
}

func collectPortableImagePaths(raw string, paths map[string]struct{}) error {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" || strings.TrimSpace(raw) == "null" {
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return fmt.Errorf("unreadable composition JSON: %w", err)
	}
	var visit func(any) error
	visit = func(node any) error {
		switch typed := node.(type) {
		case map[string]any:
			if typed["type"] == "image" {
				if props, ok := typed["props"].(map[string]any); ok {
					if source, ok := props["src"].(string); ok && strings.TrimSpace(source) != "" {
						if !strings.HasPrefix(source, "./media/") {
							return fmt.Errorf("image layer %q has a nonportable source", typed["id"])
						}
						name := strings.TrimPrefix(source, "./")
						if path.Clean(name) != name || strings.Contains(name, "\\") {
							return fmt.Errorf("image layer %q has an unsafe media path", typed["id"])
						}
						paths[name] = struct{}{}
					}
				}
			}
			for _, child := range typed {
				if err := visit(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range typed {
				if err := visit(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(value)
}

func (h *handlers) exportBundleCall(ctx cliapp.RunContext) error {
	id := strings.TrimSpace(ctx.Positional("id"))
	if id == "" {
		return errors.New("workspace id is required")
	}
	output := strings.TrimSpace(ctx.Flag("output"))
	if output == "" {
		return errors.New("--output is required")
	}
	workspaceResponse, err := h.client.GetWorkspace(context.Background(), connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("get workspace %q", id), err, nil)
	}
	if workspaceResponse == nil || workspaceResponse.Msg == nil || workspaceResponse.Msg.GetWorkspace() == nil {
		return fmt.Errorf("server returned no workspace for %q", id)
	}
	workspace := workspaceResponse.Msg.GetWorkspace()
	assetsResponse, err := h.client.ListWorkspaceAssets(context.Background(), connect.NewRequest(&workspacev1.ListWorkspaceAssetsRequest{WorkspaceId: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("list workspace %q assets", id), err, nil)
	}
	if assetsResponse == nil || assetsResponse.Msg == nil {
		return errors.New("server returned no workspace asset list")
	}
	assets, err := referencedWorkspaceAssets(workspace, assetsResponse.Msg.GetAssets())
	if err != nil {
		return err
	}
	var totalBytes int64
	for _, asset := range assets {
		if err := validateScenarioRuntimeRights(asset); err != nil {
			return fmt.Errorf("asset %q (%s): %w", asset.GetName(), asset.GetId(), err)
		}
		if asset.GetBytes() < 0 {
			return errors.New("workspace asset byte count is invalid")
		}
		if asset.GetBytes() > maxWorkspaceBundleBytes-totalBytes {
			return fmt.Errorf("referenced media exceeds the %d MiB package limit", maxWorkspaceBundleBytes/(1<<20))
		}
		totalBytes += asset.GetBytes()
	}
	data := make(map[string][]byte, len(assets))
	for _, asset := range assets {
		if h.core == nil {
			return errors.New("workspace asset transport is not configured")
		}
		body, err := h.core.GetRoot(asset.GetUrl(), nil)
		if err != nil {
			return cliapp.WrapAPIError(fmt.Sprintf("read asset %q bytes", asset.GetId()), err, nil)
		}
		data[asset.GetId()] = body
	}
	bundle, err := buildWorkspaceBundle(workspace, assetsResponse.Msg.GetAssets(), data)
	if err != nil {
		return err
	}
	if err := writeWorkspaceBundleFile(output, bundle); err != nil {
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Exported %s at revision %d to %s.", workspace.GetId(), workspace.GetRevision(), output)},
		Changes: []string{
			fmt.Sprintf("included %d referenced image(s) with verified SHA-256 and rights revision", len(bundle.Manifest.Assets)),
			"workspace image URLs now point to content-addressed package media",
		},
		NextCommand: []string{
			"inspect manifest.json and verify the package before importing it into a receiving scenario",
		},
	})
}

func (h *handlers) verifyBundleCall(ctx cliapp.RunContext) error {
	packagePath := strings.TrimSpace(ctx.Positional("path"))
	if packagePath == "" {
		return errors.New("workspace package path is required")
	}
	verified, err := readWorkspaceBundleFile(packagePath)
	if err != nil {
		return err
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Verified %s at workspace revision %d.", verified.Manifest.WorkspaceID, verified.Manifest.WorkspaceRevision),
			fmt.Sprintf("%d asset declaration(s); %d media bytes; all declared hashes and runtime rights are consistent.", len(verified.Manifest.Assets), verified.AssetBytes),
		},
		ResultsHeading: "Package identity",
		Results: []string{
			"schema: " + verified.Manifest.Schema,
			"source workspace SHA-256: " + verified.Manifest.SourceWorkspaceSHA256,
			"portable workspace SHA-256: " + verified.Manifest.PortableWorkspaceSHA256,
		},
	})
}

func readWorkspaceBundleFile(packagePath string) (verifiedWorkspaceBundle, error) {
	file, err := os.Open(packagePath)
	if err != nil {
		return verifiedWorkspaceBundle{}, fmt.Errorf("open workspace package %s: %w", packagePath, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return verifiedWorkspaceBundle{}, fmt.Errorf("inspect workspace package %s: %w", packagePath, err)
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxWorkspaceBundleArchiveBytes {
		return verifiedWorkspaceBundle{}, errors.New("workspace package must be a regular file under the archive size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxWorkspaceBundleArchiveBytes+1))
	if err != nil {
		return verifiedWorkspaceBundle{}, fmt.Errorf("read workspace package %s: %w", packagePath, err)
	}
	verified, err := verifyWorkspaceBundle(data)
	if err != nil {
		return verifiedWorkspaceBundle{}, err
	}
	return verified, nil
}

func freshImportedWorkspace(source *workspacev1.Workspace, name, bindingScenario, bindingPage string) (*workspacev1.Workspace, error) {
	if source == nil {
		return nil, errors.New("workspace package has no workspace")
	}
	if (strings.TrimSpace(bindingScenario) == "") != (strings.TrimSpace(bindingPage) == "") {
		return nil, errors.New("--binding-scenario and --binding-page must be supplied together")
	}
	workspace := proto.Clone(source).(*workspacev1.Workspace)
	workspace.Id = ""
	workspace.Revision = 0
	workspace.CreatedAt = ""
	workspace.UpdatedAt = ""
	workspace.Provenance = workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED
	workspace.OriginWorkspaceId = ""
	workspace.BindingScenario = strings.TrimSpace(bindingScenario)
	workspace.BindingPage = strings.TrimSpace(bindingPage)
	if strings.TrimSpace(name) != "" {
		workspace.Name = strings.TrimSpace(name)
	}
	for _, page := range workspace.GetPages() {
		if page == nil {
			continue
		}
		page.Id = ""
		for _, display := range page.GetDisplays() {
			if display == nil {
				continue
			}
			display.Id = ""
			for _, state := range display.GetStates() {
				if state != nil {
					state.Id = ""
				}
			}
		}
	}
	return workspace, nil
}

func rewriteImportedMedia(workspace *workspacev1.Workspace, mediaURLs map[string]string) error {
	if workspace == nil {
		return errors.New("workspace is required")
	}
	for _, page := range workspace.GetPages() {
		if page == nil {
			continue
		}
		var err error
		page.SpecJson, err = rewritePortableImageSources(page.GetSpecJson(), mediaURLs)
		if err != nil {
			return fmt.Errorf("page %q: %w", page.GetId(), err)
		}
		for _, display := range page.GetDisplays() {
			if display == nil {
				continue
			}
			for _, state := range display.GetStates() {
				if state == nil {
					continue
				}
				state.ArgsJson, err = rewritePortableImageSources(state.GetArgsJson(), mediaURLs)
				if err != nil {
					return fmt.Errorf("page %q display %q state %q: %w", page.GetId(), display.GetId(), state.GetId(), err)
				}
			}
		}
	}
	return nil
}

func rewritePortableImageSources(raw string, mediaURLs map[string]string) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" || strings.TrimSpace(raw) == "null" {
		return raw, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", fmt.Errorf("decode composition JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", errors.New("composition JSON contains trailing data")
	}
	var walk func(any) error
	walk = func(node any) error {
		switch typed := node.(type) {
		case map[string]any:
			if typed["type"] == "image" {
				if props, ok := typed["props"].(map[string]any); ok {
					if source, ok := props["src"].(string); ok {
						if strings.TrimSpace(source) != "" {
							pathName := strings.TrimPrefix(source, "./")
							if !strings.HasPrefix(source, "./media/") || path.Clean(pathName) != pathName || strings.Contains(pathName, "\\") {
								return fmt.Errorf("image layer %q has a nonportable source", typed["id"])
							}
							url, exists := mediaURLs[pathName]
							if !exists || strings.TrimSpace(url) == "" {
								return fmt.Errorf("image layer %q references unavailable package media %q", typed["id"], pathName)
							}
							props["src"] = url
						}
					}
				}
			}
			for _, child := range typed {
				if err := walk(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range typed {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(value); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode imported composition JSON: %w", err)
	}
	return string(encoded), nil
}
