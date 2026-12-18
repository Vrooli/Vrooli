package workspaces

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shotsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const maxInterchangeDirectoryBytes = 128 << 20
const maxInterchangeDirectoryFiles = 4096
const maxInterchangeManifestBytes = 2 << 20
const maxInterchangeRegionJSONBytes = 2 << 20
const maxInterchangeRegionNodes = 1000
const maxInterchangeRegionDepth = 12
const maxInterchangeTextBytes = 4096

type interchangeImportMetadata struct {
	Schema                string                            `json:"schema"`
	PacketID              string                            `json:"packetId"`
	PacketSHA256          string                            `json:"packetSha256"`
	PacketCanonicalSHA256 string                            `json:"packetCanonicalSha256,omitempty"`
	SourceVariant         string                            `json:"sourceVariant,omitempty"`
	SourceGeneration      uint64                            `json:"sourceGeneration"`
	SourceManifestSHA256  string                            `json:"sourceManifestSha256"`
	Source                *commonv1.DesignOwnerIdentity     `json:"source"`
	Target                *commonv1.DesignTargetIdentity    `json:"target,omitempty"`
	NativePayload         *commonv1.DesignPayloadRef        `json:"nativePayload"`
	Region                *commonv1.DesignRegion            `json:"region"`
	Materials             []*commonv1.DesignMaterial        `json:"materials"`
	Variants              []*commonv1.DesignVariant         `json:"variants,omitempty"`
	TokenSet              *commonv1.DesignTokenSet          `json:"tokenSet,omitempty"`
	Observation           *commonv1.DesignObservation       `json:"observation,omitempty"`
	Artifacts             []*commonv1.DesignArtifact        `json:"artifacts,omitempty"`
	Lineage               *commonv1.DesignLineage           `json:"lineage,omitempty"`
	SourceReceipt         *commonv1.DesignAdapterReceipt    `json:"sourceReceipt,omitempty"`
	Packet                *commonv1.DesignInterchangePacket `json:"packet,omitempty"`
	DeviceStudioPackage   *deviceStudioPackage              `json:"deviceStudioPackage,omitempty"`
	Dispositions          []*commonv1.DesignDisposition     `json:"dispositions"`
	SourcePackage         string                            `json:"sourcePackage"`
	UpdateContract        string                            `json:"updateContract"`
	DeviceStudioMapping   *deviceStudioReceiverMapping      `json:"deviceStudioMapping,omitempty"`
}

func canonicalInterchangePacketSHA256(packet *commonv1.DesignInterchangePacket) (string, error) {
	if packet == nil {
		return "", errors.New("design interchange packet is required")
	}
	encoded, err := (protojson.MarshalOptions{Multiline: true, Indent: "  "}).Marshal(packet)
	if err != nil {
		return "", err
	}
	return digestHex(encoded), nil
}

type deviceStudioReceiverMapping struct {
	PageID   string `json:"pageId"`
	StateID  string `json:"stateId"`
	NodeID   string `json:"nodeId"`
	AssetURL string `json:"assetUrl"`
}

// lpbsInterchangeManifest mirrors the LPBS package manifest so this directed
// reader can verify the producer's own identity, canonical digest, and packet
// digest before applying its common projection.
type lpbsInterchangeManifest struct {
	Format                string                 `json:"format"`
	Owner                 string                 `json:"owner"`
	PackageSHA256         string                 `json:"package_sha256"`
	SourceVariant         string                 `json:"source_variant"`
	SourceRevision        string                 `json:"source_revision,omitempty"`
	SourceGeneration      uint64                 `json:"source_generation"`
	DocumentFile          string                 `json:"document_file"`
	DocumentSHA256        string                 `json:"document_sha256"`
	DocumentSchemaVersion int32                  `json:"document_schema_version"`
	InterchangeFile       string                 `json:"interchange_file,omitempty"`
	InterchangeSHA256     string                 `json:"interchange_sha256,omitempty"`
	Assets                []lpbsInterchangeAsset `json:"assets"`
	Portability           string                 `json:"portability"`
	PublicationEligible   bool                   `json:"publication_eligible"`
}

type lpbsInterchangeAsset struct {
	ID                string `json:"id"`
	URI               string `json:"uri,omitempty"`
	Disposition       string `json:"disposition"`
	RightsDisposition string `json:"rights_disposition"`
	ContentSHA256     string `json:"content_sha256,omitempty"`
	MediaType         string `json:"media_type,omitempty"`
	BytesFile         string `json:"bytes_file,omitempty"`
	Reason            string `json:"reason,omitempty"`
}

type interchangeImportPackage struct {
	packet      *commonv1.DesignInterchangePacket
	packetHash  string
	manifest    lpbsInterchangeManifest
	files       map[string][]byte
	rawFiles    map[string][]byte
	device      *deviceStudioPackage
	directories []string
}

type deviceStudioPackage struct {
	Owner             string              `json:"owner"`
	Format            string              `json:"format"`
	PackageSHA256     string              `json:"package_sha256"`
	SourceProjectID   string              `json:"source_project_id"`
	SourceShotID      string              `json:"source_shot_id"`
	SourceRevision    int64               `json:"source_revision"`
	Name              string              `json:"name"`
	NativeSchema      string              `json:"native_schema"`
	PayloadPath       string              `json:"payload_path"`
	PayloadSHA256     string              `json:"payload_sha256"`
	InterchangePath   string              `json:"interchange_path"`
	InterchangeSHA256 string              `json:"interchange_sha256"`
	Media             []deviceStudioMedia `json:"media"`
}
type deviceStudioMedia struct {
	SourceMediaID string `json:"source_media_id"`
	OriginalName  string `json:"original_filename"`
	MediaType     string `json:"media_type"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	Path          string `json:"path"`
}

func (h *handlers) importInterchangeCall(ctx cliapp.RunContext) error {
	packagePath := strings.TrimSpace(ctx.Positional("path"))
	if packagePath == "" {
		return errors.New("design package directory is required")
	}
	regionID := strings.TrimSpace(ctx.Flag("region"))
	if regionID == "" {
		return errors.New("--region is required and must identify one exact stable region")
	}
	verified, err := readInterchangePackageDirectory(packagePath)
	if err != nil {
		return err
	}
	if verified.device != nil {
		return h.importDeviceStudioInterchange(ctx, verified, regionID)
	}
	if verified.packet.GetSource().GetOwner() != "landing-page-business-suite" {
		return fmt.Errorf("no directed semantic import adapter for source owner %q", verified.packet.GetSource().GetOwner())
	}
	workspace, err := convertInterchangeRegion(verified, regionID, ctx.Flag("name"))
	if err != nil {
		return err
	}
	createdResponse, err := h.client.CreateWorkspace(context.Background(), connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: workspace.GetName(), Summary: workspace.GetSummary(),
		Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
		Tags:       workspace.GetTags(), ThemeJson: workspace.GetThemeJson(), OptionsJson: workspace.GetOptionsJson(), Pages: workspace.GetPages(),
	}))
	if err != nil {
		return cliapp.WrapAPIError("create workspace from design interchange region", err, nil)
	}
	if createdResponse == nil || createdResponse.Msg == nil || createdResponse.Msg.GetWorkspace() == nil {
		return errors.New("server returned no imported workspace")
	}
	created := createdResponse.Msg.GetWorkspace()
	unsupported := 0
	unsupportedDispositions := make([]*commonv1.DesignDisposition, 0)
	for _, disposition := range workspaceImportDispositions(workspace) {
		if disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED {
			unsupported++
			unsupportedDispositions = append(unsupportedDispositions, disposition)
		}
	}
	changes := []string{
		fmt.Sprintf("created one draft page with %d explicit unsupported or noninteractive dispositions", unsupported),
		"stored packet, source, native-payload, region, token, variant, observation, artifact, and material-rights metadata in the workspace",
	}
	for i, disposition := range unsupportedDispositions {
		if i == 20 {
			changes = append(changes, fmt.Sprintf("%d additional unsupported dispositions are recorded in workspace interchange metadata", len(unsupportedDispositions)-i))
			break
		}
		changes = append(changes, fmt.Sprintf("unsupported %s: %s", safeInterchangeLabel(disposition.GetSourcePath()), safeInterchangeLabel(disposition.GetReason())))
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Imported region %s from %s packet %s as editable RCL draft %s (%s), revision %d.", safeInterchangeLabel(regionID), safeInterchangeLabel(verified.packet.GetSource().GetOwner()), safeInterchangeLabel(verified.packet.GetPacketId()), safeInterchangeLabel(created.GetName()), created.GetId(), created.GetRevision())},
		Changes: changes,
		NextCommand: []string{
			fmt.Sprintf("`workspaces get %s` — inspect and edit the imported draft", created.GetId()),
			"the original package remains the source of unconverted content; this import does not synchronize later updates or merge receiver edits",
		},
	})
}

func readInterchangePackageDirectory(directory string) (interchangeImportPackage, error) {
	root, err := filepath.Abs(directory)
	if err != nil {
		return interchangeImportPackage{}, fmt.Errorf("resolve package path: %w", err)
	}
	for current := root; ; current = filepath.Dir(current) {
		info, statErr := os.Lstat(current)
		if statErr != nil {
			return interchangeImportPackage{}, fmt.Errorf("inspect package path: %w", statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return interchangeImportPackage{}, fmt.Errorf("package path contains symlink %q", current)
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return interchangeImportPackage{}, fmt.Errorf("inspect package directory: %w", err)
	}
	if !rootInfo.IsDir() {
		return interchangeImportPackage{}, errors.New("design interchange package must be a directory")
	}
	files := map[string][]byte{}
	var manifestBytes []byte
	var total int64
	count := 0
	directories := make([]string, 0, 4)
	err = filepath.WalkDir(root, func(filename string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if filename == root {
			return nil
		}
		info, err := os.Lstat(filename)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("package contains symlink %q", filename)
		}
		relative, err := filepath.Rel(root, filename)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if entry.IsDir() {
			directories = append(directories, name)
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("package contains non-regular file %q", filename)
		}
		count++
		if count > maxInterchangeDirectoryFiles {
			return errors.New("design interchange package contains too many files")
		}
		if name == "package.json" {
			if info.Size() < 0 || info.Size() > maxInterchangeManifestBytes {
				return errors.New("design package manifest exceeds the 2 MiB size limit")
			}
			manifestBytes, err = os.ReadFile(filename)
			if err != nil {
				return err
			}
			return nil
		}
		if info.Size() < 0 || total+info.Size() > maxInterchangeDirectoryBytes {
			return errors.New("design interchange package exceeds the 128 MiB size limit")
		}
		data, err := os.ReadFile(filename)
		if err != nil {
			return err
		}
		total += int64(len(data))
		files[name] = data
		return nil
	})
	if err != nil {
		return interchangeImportPackage{}, fmt.Errorf("read design interchange package: %w", err)
	}
	if len(manifestBytes) == 0 {
		return interchangeImportPackage{}, errors.New("design package is missing package.json")
	}
	var dispatch struct {
		Format string `json:"format"`
	}
	if err := json.Unmarshal(manifestBytes, &dispatch); err != nil {
		return interchangeImportPackage{}, fmt.Errorf("decode package manifest format: %w", err)
	}
	packetJSON, ok := files["design_packet.json"]
	if !ok {
		return interchangeImportPackage{}, errors.New("design interchange package is missing design_packet.json")
	}
	rawFiles := make(map[string][]byte, len(files)+1)
	for name, data := range files {
		rawFiles[name] = data
	}
	rawFiles["package.json"] = manifestBytes
	delete(files, "design_packet.json")
	packet, err := contracts.ParseAndVerifyDesignInterchangePacket(packetJSON, files)
	if err != nil {
		return interchangeImportPackage{}, fmt.Errorf("verify design interchange package before import: %w", err)
	}
	packetHash := digestHex(packetJSON)
	if dispatch.Format == "device-studio.shot-package/v1" {
		device, err := verifyDeviceStudioInterchangeManifest(manifestBytes, packet, packetHash, files)
		if err != nil {
			return interchangeImportPackage{}, err
		}
		for _, dir := range directories {
			if dir != "media" {
				return interchangeImportPackage{}, fmt.Errorf("Device Studio package contains unlisted directory %q", dir)
			}
		}
		if !interchangeContains(directories, "media") {
			return interchangeImportPackage{}, errors.New("Device Studio package media directory is missing")
		}
		return interchangeImportPackage{packet: packet, packetHash: packetHash, files: files, rawFiles: rawFiles, device: device, directories: directories}, nil
	}
	if err := verifyLPBSInterchangeManifest(manifestBytes, packet, packetHash, files); err != nil {
		return interchangeImportPackage{}, err
	}
	var manifest lpbsInterchangeManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return interchangeImportPackage{}, fmt.Errorf("decode verified LPBS manifest: %w", err)
	}
	return interchangeImportPackage{packet: packet, packetHash: packetHash, manifest: manifest, files: files, rawFiles: rawFiles}, nil
}

func verifyLPBSInterchangeManifest(raw []byte, packet *commonv1.DesignInterchangePacket, packetHash string, files map[string][]byte) error {
	var manifest lpbsInterchangeManifest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return fmt.Errorf("decode LPBS package manifest: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("LPBS package manifest contains trailing JSON")
	}
	if manifest.Owner != "landing-page-business-suite" || manifest.Format != "lpbs.product-presentation-package/v1" || manifest.DocumentFile == "" || manifest.DocumentSchemaVersion < 1 {
		return errors.New("LPBS package identity or document metadata is incomplete")
	}
	if manifest.InterchangeFile != "design_packet.json" || manifest.InterchangeSHA256 != packetHash {
		return errors.New("LPBS package interchange digest does not match the verified packet")
	}
	canonical := manifest
	canonical.PackageSHA256 = ""
	canonicalBytes, err := json.Marshal(canonical)
	if err != nil || manifest.PackageSHA256 == "" || manifest.PackageSHA256 != digestHex(canonicalBytes) {
		return errors.New("LPBS package manifest digest is invalid")
	}
	document, ok := files[manifest.DocumentFile]
	if !ok || manifest.DocumentSHA256 != digestHex(document) {
		return errors.New("LPBS package document digest does not match the common native payload")
	}
	if packet.GetNativePayload().GetPath() != manifest.DocumentFile || packet.GetNativePayload().GetContentSha256() != manifest.DocumentSHA256 || packet.GetNativePayload().GetSchema() != fmt.Sprintf("ProductPresentationDocument/v%d", manifest.DocumentSchemaVersion) || packet.GetNativePayload().GetFormat() != "protobuf-json" || packet.GetNativePayload().GetMediaType() != "application/json" {
		return errors.New("LPBS package manifest and common packet disagree on native document identity")
	}
	if packet.GetSource().GetDocumentId() != "presentation/"+manifest.SourceVariant || packet.GetSource().GetRevision() != manifest.SourceRevision {
		return errors.New("LPBS package manifest and common packet disagree on source identity")
	}
	if packet.GetSource().GetOwner() != manifest.Owner || manifest.PublicationEligible {
		return errors.New("LPBS package owner or publication eligibility conflicts with the common packet safety boundary")
	}
	materials := make(map[string]*commonv1.DesignMaterial, len(packet.GetMaterials()))
	for _, material := range packet.GetMaterials() {
		materials[material.GetRef()] = material
	}
	if len(manifest.Assets) != len(materials) {
		return errors.New("LPBS package asset inventory does not match common material records")
	}
	seen := map[string]bool{}
	for _, asset := range manifest.Assets {
		material := materials[asset.ID]
		if material == nil || seen[asset.ID] || asset.RightsDisposition != "unverified" {
			return fmt.Errorf("LPBS asset %q is missing, duplicated, or has an unsupported rights disposition", asset.ID)
		}
		seen[asset.ID] = true
		if material.GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN || material.GetSourceUri() != asset.URI || material.GetContentSha256() != asset.ContentSHA256 || material.GetMediaType() != asset.MediaType || material.GetPath() != asset.BytesFile {
			return fmt.Errorf("LPBS asset %q provenance, bytes, or unknown-rights status conflicts with the common material", asset.ID)
		}
	}
	return nil
}

const deviceShotPackageFormat = "device-studio.shot-package/v1"

func verifyDeviceStudioInterchangeManifest(raw []byte, packet *commonv1.DesignInterchangePacket, packetHash string, files map[string][]byte) (*deviceStudioPackage, error) {
	var manifest deviceStudioPackage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode Device Studio package manifest: %w", err)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return nil, errors.New("Device Studio package manifest contains trailing JSON")
	}
	if manifest.Owner != "device-studio" || manifest.Format != deviceShotPackageFormat || manifest.SourceProjectID == "" || manifest.SourceShotID == "" || manifest.SourceRevision <= 0 || manifest.Name == "" || manifest.NativeSchema != "vrooli.device_studio.v1.shots.ShotSnapshot" || manifest.PayloadPath != "shot.json" || manifest.InterchangePath != "design_packet.json" || !validInterchangeSHA(manifest.PayloadSHA256) || !validInterchangeSHA(manifest.InterchangeSHA256) {
		return nil, errors.New("Device Studio package identity or native metadata is incomplete or unsupported")
	}
	canonical := manifest
	canonical.PackageSHA256 = ""
	canonicalJSON, err := json.Marshal(canonical)
	if err != nil || manifest.PackageSHA256 == "" || manifest.PackageSHA256 != digestHex(canonicalJSON) {
		return nil, errors.New("Device Studio package manifest digest is invalid")
	}
	if manifest.InterchangeSHA256 != packetHash {
		return nil, errors.New("Device Studio package packet digest does not match")
	}
	payload, ok := files[manifest.PayloadPath]
	if !ok || digestHex(payload) != manifest.PayloadSHA256 {
		return nil, errors.New("Device Studio native payload hash does not match")
	}
	var snapshot shotsv1.ShotSnapshot
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(payload, &snapshot); err != nil {
		return nil, fmt.Errorf("decode strict Device Studio ShotSnapshot: %w", err)
	}
	if packet.GetSchema() != "experience-design.interchange/v1" || packet.GetSource().GetOwner() != "device-studio" || packet.GetSource().GetDocumentId() != manifest.SourceShotID || packet.GetSource().GetRevision() != fmt.Sprint(manifest.SourceRevision) || packet.GetSource().GetContentSha256() != manifest.PayloadSHA256 || packet.GetNativePayload().GetPath() != manifest.PayloadPath || packet.GetNativePayload().GetMediaType() != "application/json" || packet.GetNativePayload().GetFormat() != "protobuf-json" || packet.GetNativePayload().GetSchema() != manifest.NativeSchema || packet.GetNativePayload().GetContentSha256() != manifest.PayloadSHA256 || packet.GetNativePayload().GetSizeBytes() != int64(len(payload)) {
		return nil, errors.New("Device Studio package manifest and common packet disagree on native shot identity")
	}
	packetIdentity, err := json.Marshal([]string{"device-studio", manifest.SourceProjectID, manifest.SourceShotID, fmt.Sprint(manifest.SourceRevision), manifest.PayloadSHA256})
	if err != nil {
		return nil, fmt.Errorf("encode Device Studio packet identity: %w", err)
	}
	expectedPacketID := "device-studio:" + digestHex(packetIdentity)
	if packet.GetPacketId() != expectedPacketID || packet.GetReceipt().GetAdapter() != deviceShotPackageFormat || packet.GetReceipt().GetAdapterVersion() != "1" || packet.GetReceipt().GetSourceSha256() != manifest.PayloadSHA256 || packet.GetReceipt().GetResult() != commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED {
		return nil, errors.New("Device Studio packet adapter identity is incomplete or unsupported")
	}
	// Device Studio's bounded projection is exactly one screen reference. Its physical scene remains native-only.
	mediaByID := make(map[string]deviceStudioMedia, len(manifest.Media))
	allowed := map[string]bool{"shot.json": true, "design_packet.json": true, "media": true}
	for _, item := range manifest.Media {
		if item.SourceMediaID == "" || item.OriginalName == "" || item.SizeBytes <= 0 || !validInterchangeSHA(item.SHA256) || item.MediaType == "" || item.Path != "media/"+item.SHA256 {
			return nil, fmt.Errorf("invalid Device Studio media entry %q", item.SourceMediaID)
		}
		if _, dup := mediaByID[item.SourceMediaID]; dup {
			return nil, fmt.Errorf("duplicate Device Studio media id %q", item.SourceMediaID)
		}
		blob, exists := files[item.Path]
		if !exists || int64(len(blob)) != item.SizeBytes || digestHex(blob) != item.SHA256 {
			return nil, fmt.Errorf("Device Studio media %q is missing or fails its size/hash check", item.SourceMediaID)
		}
		mediaByID[item.SourceMediaID] = item
		allowed[item.Path] = true
	}
	for filename := range files {
		if !allowed[filename] {
			return nil, fmt.Errorf("Device Studio package contains unlisted file %q", filename)
		}
	}
	ids := deviceSnapshotMediaIDs(&snapshot)
	if len(ids) != len(mediaByID) {
		return nil, errors.New("Device Studio media inventory does not match native snapshot references")
	}
	for _, id := range ids {
		if _, ok := mediaByID[id]; !ok {
			return nil, fmt.Errorf("Device Studio native snapshot references unlisted media %q", id)
		}
	}
	materials := map[string]*commonv1.DesignMaterial{}
	for _, material := range packet.GetMaterials() {
		if material == nil || material.GetRef() == "" || materials[material.GetRef()] != nil {
			return nil, errors.New("Device Studio packet has malformed or duplicate material references")
		}
		materials[material.GetRef()] = material
	}
	if len(materials) != len(mediaByID) {
		return nil, errors.New("Device Studio packet materials do not match its media inventory")
	}
	for id, item := range mediaByID {
		m := materials[id]
		if m == nil || m.GetPath() != item.Path || m.GetContentSha256() != item.SHA256 || m.GetMediaType() != item.MediaType || m.GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN {
			return nil, fmt.Errorf("Device Studio material %q disagrees with package media or upgrades unknown rights", id)
		}
	}
	sourceID := snapshot.GetPresentation().GetSourceMediaId()
	if sourceID == "" {
		return nil, errors.New("Device Studio shot has no supported screen presentation source")
	}
	source, ok := mediaByID[sourceID]
	if !ok {
		return nil, errors.New("Device Studio screen source does not resolve to packaged media")
	}
	if source.MediaType != "image/png" && source.MediaType != "image/jpeg" {
		return nil, errors.New("Device Studio screen source is not a supported image material")
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(files[source.Path]))
	if err != nil || (format != "png" && format != "jpeg") || (source.MediaType == "image/png" && format != "png") || (source.MediaType == "image/jpeg" && format != "jpeg") {
		return nil, errors.New("Device Studio screen source bytes are not a decodable PNG or JPEG")
	}
	if packet.GetSource().GetSourceUri() != "" || packet.GetTarget() != nil || packet.GetObservation() != nil || packet.GetTokenSet() != nil || len(packet.GetVariants()) != 0 || len(packet.GetArtifacts()) != 0 || packet.GetLineage() != nil {
		return nil, errors.New("Device Studio packet contains unsupported target, token, variant, artifact, lineage, or observation metadata")
	}
	if len(packet.GetRegions()) != 1 {
		return nil, errors.New("Device Studio packet must contain exactly the supported screen-content region")
	}
	region := packet.GetRegions()[0]
	if region.GetId() != "screen-content" || region.GetSelectorFormat() != "device-studio.shot-presentation/v1" || region.GetSelector() != "ShotSnapshot.presentation.source_media_id" || len(region.GetNodes()) != 1 {
		return nil, errors.New("Device Studio screen-content selector or projection is malformed")
	}
	node := region.GetNodes()[0]
	if node.GetKind() != commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE || node.GetAssetRef() != sourceID || len(node.GetChildren()) != 0 || node.GetText() != "" {
		return nil, errors.New("Device Studio screen-content region must map only its source image material")
	}
	if err := contracts.VerifyDesignInterchangePacket(packet, files); err != nil {
		return nil, fmt.Errorf("verify Device Studio design packet: %w", err)
	}
	return &manifest, nil
}

func validInterchangeSHA(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func interchangeContains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func deviceSnapshotMediaIDs(snapshot *shotsv1.ShotSnapshot) []string {
	ids := map[string]bool{}
	var walk func(protoreflect.Message)
	walk = func(message protoreflect.Message) {
		message.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
			if fd.IsList() {
				list := value.List()
				for i := 0; i < list.Len(); i++ {
					if fd.Kind() == protoreflect.MessageKind {
						walk(list.Get(i).Message())
					}
				}
				return true
			}
			if fd.IsMap() {
				return true
			}
			if fd.Kind() == protoreflect.MessageKind {
				walk(value.Message())
				return true
			}
			if fd.Kind() == protoreflect.StringKind && strings.HasSuffix(string(fd.Name()), "media_id") && strings.TrimSpace(value.String()) != "" {
				ids[value.String()] = true
			}
			return true
		})
	}
	walk(snapshot.ProtoReflect())
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	return out
}

func convertInterchangeRegion(pkg interchangeImportPackage, regionID, requestedName string) (*workspacev1.Workspace, error) {
	var selected *commonv1.DesignRegion
	for _, region := range pkg.packet.GetRegions() {
		if region.GetId() == regionID {
			selected = region
			break
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("design packet has no region with exact id %q", regionID)
	}
	if len(selected.GetNodes()) == 0 {
		return nil, fmt.Errorf("design packet region %q has no semantic nodes to import", regionID)
	}
	selectedJSON, err := json.Marshal(selected)
	if err != nil {
		return nil, fmt.Errorf("encode selected source region: %w", err)
	}
	if len(selectedJSON) > maxInterchangeRegionJSONBytes {
		return nil, errors.New("selected region exceeds the 2 MiB RCL import limit")
	}
	nodeCount := 0
	if err := validateInterchangeRegionTree(selected.GetNodes(), 1, &nodeCount); err != nil {
		return nil, err
	}
	dispositions := make([]*commonv1.DesignDisposition, 0, 16)
	root := map[string]any{"id": "page", "type": "page", "props": map[string]any{}}
	children := make([]any, 0, len(selected.GetNodes()))
	for index, node := range selected.GetNodes() {
		converted, nodeDispositions := lowerInterchangeNode(node, fmt.Sprintf("regions[%s].nodes[%d]", regionID, index))
		children = append(children, converted)
		dispositions = append(dispositions, nodeDispositions...)
	}
	root["children"] = children
	pageJSON, err := json.Marshal(root)
	if err != nil {
		return nil, fmt.Errorf("encode imported RCL composition: %w", err)
	}
	argsJSON, err := json.Marshal(map[string]json.RawMessage{"spec": pageJSON})
	if err != nil {
		return nil, fmt.Errorf("encode imported RCL state: %w", err)
	}
	name := safeInterchangeLabel(requestedName)
	if name == "" {
		name = fmt.Sprintf("Imported %s region", safeInterchangeLabel(pkg.packet.GetSource().GetOwner()))
	}
	canonicalPacketHash, err := canonicalInterchangePacketSHA256(pkg.packet)
	if err != nil {
		return nil, fmt.Errorf("hash canonical LPBS design packet: %w", err)
	}
	metadata := interchangeImportMetadata{
		Schema: pkg.packet.GetSchema(), PacketID: pkg.packet.GetPacketId(), PacketSHA256: pkg.packetHash, PacketCanonicalSHA256: canonicalPacketHash,
		SourceVariant: pkg.manifest.SourceVariant, SourceGeneration: pkg.manifest.SourceGeneration, SourceManifestSHA256: pkg.manifest.PackageSHA256,
		Source: pkg.packet.GetSource(), Target: pkg.packet.GetTarget(), NativePayload: pkg.packet.GetNativePayload(), Region: selected,
		Materials: pkg.packet.GetMaterials(), Variants: pkg.packet.GetVariants(), TokenSet: pkg.packet.GetTokenSet(),
		Observation: pkg.packet.GetObservation(), Artifacts: pkg.packet.GetArtifacts(), Lineage: pkg.packet.GetLineage(), SourceReceipt: pkg.packet.GetReceipt(), Packet: pkg.packet,
		SourcePackage:  "Retain the original verified LPBS package separately; unconverted native bytes and assets are not copied into this RCL workspace.",
		UpdateContract: "new-workspace-only; source updates and receiver-side merge are unsupported",
	}
	for _, material := range pkg.packet.GetMaterials() {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: "materials/" + material.GetRef(), Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Material bytes and rights assertions remain in the original package; this import does not transfer or upgrade rights."})
	}
	if pkg.packet.GetTokenSet() != nil {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: "token_set", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Token names and values remain attached to source identity in interchange metadata; they are not mapped to the RCL palette."})
	}
	if pkg.packet.GetObservation() != nil {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: "observation", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Source observation remains in the original packet and is not represented as a receiver capture."})
	}
	for _, variant := range pkg.packet.GetVariants() {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: "variants/" + variant.GetKind() + "/" + variant.GetId(), Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Source variants remain in interchange metadata; the imported draft uses an explicit RCL desktop canvas default."})
	}
	if pkg.packet.GetTarget() != nil {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: "target", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Target owner and base identity remain in source metadata; this import always creates a new RCL workspace and does not update the declared target."})
	}
	metadata.Dispositions = dispositions
	optionsJSON, err := json.Marshal(map[string]any{"rclInterchange": metadata})
	if err != nil {
		return nil, fmt.Errorf("encode imported source identity: %w", err)
	}
	if len(optionsJSON) > maxInterchangeRegionJSONBytes {
		return nil, errors.New("source identity and loss report exceed the 2 MiB RCL import limit")
	}
	page := &workspacev1.WorkspacePage{
		Name: safeInterchangeLabel(selected.GetId()), Route: "/", SpecJson: string(pageJSON),
		Displays: []*workspacev1.WorkspaceDisplay{{Device: workspacev1.DisplayDevice_DISPLAY_DEVICE_DESKTOP, Width: 1440, Height: 900, States: []*workspacev1.WorkspaceState{{Name: "Imported draft", ArgsJson: string(argsJSON), Status: workspacev1.StateStatus_STATE_STATUS_DRAFT}}}},
	}
	return &workspacev1.Workspace{
		Name:        name,
		Summary:     safeInterchangeLabel(fmt.Sprintf("Editable semantic projection of %s packet %s region %s. Original source: %s", pkg.packet.GetSource().GetOwner(), pkg.packet.GetPacketId(), selected.GetId(), pkg.packet.GetSource().GetSourceUri())),
		Provenance:  workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
		Tags:        []string{"interchange", "source-" + safeTag(pkg.packet.GetSource().GetOwner())},
		OptionsJson: string(optionsJSON), Pages: []*workspacev1.WorkspacePage{page},
	}, nil
}

func convertDeviceStudioReference(pkg interchangeImportPackage, requestedName string) (*workspacev1.Workspace, deviceStudioMedia, error) {
	if pkg.device == nil || len(pkg.packet.GetRegions()) != 1 {
		return nil, deviceStudioMedia{}, errors.New("verified Device Studio package with one screen-content region is required")
	}
	region := pkg.packet.GetRegions()[0]
	if region.GetId() != "screen-content" {
		return nil, deviceStudioMedia{}, errors.New("Device Studio import region must be exactly screen-content")
	}
	var source *deviceStudioMedia
	for i := range pkg.device.Media {
		if pkg.device.Media[i].SourceMediaID == region.GetNodes()[0].GetAssetRef() {
			source = &pkg.device.Media[i]
			break
		}
	}
	if source == nil || region.GetSelector() != "ShotSnapshot.presentation.source_media_id" || len(region.GetNodes()) != 1 || region.GetNodes()[0].GetKind() != commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE || region.GetNodes()[0].GetAssetRef() != source.SourceMediaID {
		return nil, deviceStudioMedia{}, errors.New("unsupported Device Studio screen-content mapping")
	}
	if len(pkg.files[source.Path]) == 0 {
		return nil, deviceStudioMedia{}, errors.New("Device Studio screen image bytes are unavailable")
	}
	name := safeInterchangeLabel(requestedName)
	if name == "" {
		name = safeInterchangeLabel("Device Studio screen reference — " + pkg.device.Name)
	}
	imageNode := map[string]any{"id": "screen-reference", "type": "image", "props": map[string]any{"src": "./media/" + source.SHA256, "alt": "Reference-only Device Studio screen presentation", "fit": "contain", "referenceOnly": true}}
	pageJSON, err := json.Marshal(map[string]any{"id": "screen-reference-page", "type": "page", "props": map[string]any{}, "children": []any{imageNode}})
	if err != nil {
		return nil, deviceStudioMedia{}, err
	}
	argsJSON, err := json.Marshal(map[string]json.RawMessage{"spec": pageJSON})
	if err != nil {
		return nil, deviceStudioMedia{}, err
	}
	canonicalPacketHash, err := canonicalInterchangePacketSHA256(pkg.packet)
	if err != nil {
		return nil, deviceStudioMedia{}, fmt.Errorf("hash canonical Device Studio design packet: %w", err)
	}
	metadata := interchangeImportMetadata{Schema: pkg.packet.GetSchema(), PacketID: pkg.packet.GetPacketId(), PacketSHA256: pkg.packetHash, PacketCanonicalSHA256: canonicalPacketHash, SourceManifestSHA256: pkg.device.PackageSHA256, Source: pkg.packet.GetSource(), NativePayload: pkg.packet.GetNativePayload(), Region: region, Materials: pkg.packet.GetMaterials(), SourceReceipt: pkg.packet.GetReceipt(), Packet: pkg.packet, DeviceStudioPackage: pkg.device, SourcePackage: "Retain the original verified Device Studio shot package separately; the owner-native ShotSnapshot remains authoritative and is not copied into this workspace.", UpdateContract: "reference-only-screen-image-v1; source updates replace only the mapped screen-reference image URL when the receiver has not edited that field"}
	metadata.Dispositions = append(metadata.Dispositions, pkg.packet.GetReceipt().GetDispositions()...)
	metadata.Dispositions = append(metadata.Dispositions, &commonv1.DesignDisposition{SourcePath: "regions/screen-content", TargetPath: "RCL reference board image", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, Reason: "The selected screen source is shown as a reference-only image; it is not an editable page design or a shipping-ready asset."})
	for _, material := range pkg.packet.GetMaterials() {
		metadata.Dispositions = append(metadata.Dispositions, &commonv1.DesignDisposition{SourcePath: "materials/" + material.GetRef(), Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Source bytes are copied only to a reference-only RCL asset; all rights remain unknown and no scenario_runtime or shipping clearance is asserted."})
	}
	options, err := json.Marshal(map[string]any{"rclInterchange": metadata})
	if err != nil {
		return nil, deviceStudioMedia{}, err
	}
	if len(options) > maxInterchangeRegionJSONBytes {
		return nil, deviceStudioMedia{}, errors.New("Device Studio source metadata exceeds the 2 MiB RCL import limit")
	}
	page := &workspacev1.WorkspacePage{Id: "screen-reference-page", Name: "Screen reference — reference-only", Route: "/", SpecJson: string(pageJSON), Displays: []*workspacev1.WorkspaceDisplay{{Device: workspacev1.DisplayDevice_DISPLAY_DEVICE_DESKTOP, Width: 1440, Height: 900, States: []*workspacev1.WorkspaceState{{Name: "Reference only", ArgsJson: string(argsJSON), Status: workspacev1.StateStatus_STATE_STATUS_DRAFT}}}}}
	workspace := &workspacev1.Workspace{Name: name, Summary: "Reference-only view of Device Studio screen presentation. This screenshot is not an editable page design or shipping-ready material. Source rights are unknown.", Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED, Tags: []string{"interchange", "device-studio", "reference-only"}, OptionsJson: string(options), Pages: []*workspacev1.WorkspacePage{page}}
	return workspace, *source, nil
}

func (h *handlers) importDeviceStudioInterchange(ctx cliapp.RunContext, pkg interchangeImportPackage, regionID string) error {
	if regionID != "screen-content" {
		return errors.New("Device Studio import supports only the exact screen-content region")
	}
	actor := strings.TrimSpace(ctx.Flag("actor"))
	if actor == "" {
		return errors.New("--actor is required to save the imported reference workspace revision")
	}
	workspace, material, err := convertDeviceStudioReference(pkg, ctx.Flag("name"))
	if err != nil {
		return err
	}
	createdResponse, err := h.client.CreateWorkspace(context.Background(), connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: workspace.GetName(), Summary: workspace.GetSummary(), Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED, Tags: workspace.GetTags(), OptionsJson: workspace.GetOptionsJson(), Pages: workspace.GetPages()}))
	if err != nil {
		return cliapp.WrapAPIError("create Device Studio reference workspace", err, nil)
	}
	if createdResponse == nil || createdResponse.Msg == nil || createdResponse.Msg.GetWorkspace() == nil {
		return errors.New("server returned no Device Studio reference workspace")
	}
	created := createdResponse.Msg.GetWorkspace()
	cleanup := func(cause error) error {
		_, cleanupErr := h.client.DeleteWorkspace(context.Background(), connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{Id: created.GetId()}))
		if cleanupErr != nil {
			return fmt.Errorf("%w; partial workspace %s could not be removed: %v", cause, created.GetId(), cleanupErr)
		}
		return cause
	}
	assetResponse, err := h.client.CreateWorkspaceAsset(context.Background(), connect.NewRequest(&workspacev1.CreateWorkspaceAssetRequest{WorkspaceId: created.GetId(), Name: safeInterchangeLabel(material.OriginalName), Mime: material.MediaType, Data: pkg.files[material.Path], Fidelity: "reference"}))
	if err != nil {
		return cleanup(cliapp.WrapAPIError("upload Device Studio screen reference image", err, nil))
	}
	if assetResponse == nil || assetResponse.Msg == nil || assetResponse.Msg.GetAsset() == nil {
		return cleanup(errors.New("server returned no Device Studio reference asset"))
	}
	asset := assetResponse.Msg.GetAsset()
	if asset.GetRights().GetStatus() != workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED {
		return cleanup(errors.New("new Device Studio reference asset did not retain unspecified rights"))
	}
	if strings.TrimSpace(asset.GetUrl()) == "" {
		return cleanup(errors.New("server returned an empty Device Studio reference asset URL"))
	}
	if err := rewriteImportedMedia(created, map[string]string{"media/" + material.SHA256: asset.GetUrl()}); err != nil {
		return cleanup(err)
	}
	if err := setDeviceStudioReceiverMapping(created, asset.GetUrl()); err != nil {
		return cleanup(err)
	}
	saved, err := h.client.SaveWorkspace(context.Background(), connect.NewRequest(&workspacev1.SaveWorkspaceRequest{Workspace: created, BaseRevision: created.GetRevision(), Actor: actor}))
	if err != nil {
		return cleanup(cliapp.WrapAPIError("save Device Studio reference asset URL", err, nil))
	}
	if saved == nil || saved.Msg == nil || saved.Msg.GetWorkspace() == nil {
		return cleanup(errors.New("server returned no saved Device Studio reference workspace"))
	}
	created = saved.Msg.GetWorkspace()
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Imported Device Studio screen-content from shot %s revision %d as reference-only RCL workspace %s (%s), revision %d.", safeInterchangeLabel(pkg.device.SourceShotID), pkg.device.SourceRevision, safeInterchangeLabel(created.GetName()), created.GetId(), created.GetRevision())}, Changes: []string{"copied one verified screen image into an RCL reference-only asset", "asset rights remain unspecified/unknown; no scenario_runtime or shipping clearance was recorded", "retained the complete packet, native payload identity, source revision, and receiver mapping in workspace metadata", "this screenshot is not an editable page design or shipping-ready material"}, NextCommand: []string{fmt.Sprintf("`workspaces get %s` — inspect the reference-only workspace", created.GetId()), fmt.Sprintf("`workspaces update-device-reference %s <package-dir> --actor <name>` — apply a newer verified shot revision while preserving unrelated receiver edits", created.GetId())}})
}

func validateInterchangeRegionTree(nodes []*commonv1.DesignNode, depth int, count *int) error {
	for _, node := range nodes {
		if depth > maxInterchangeRegionDepth {
			return fmt.Errorf("selected region exceeds the %d-level RCL import limit", maxInterchangeRegionDepth)
		}
		*count = *count + 1
		if *count > maxInterchangeRegionNodes {
			return fmt.Errorf("selected region exceeds the %d-node RCL import limit", maxInterchangeRegionNodes)
		}
		if len(node.GetText()) > maxInterchangeTextBytes {
			return fmt.Errorf("selected region node %q text exceeds the %d-byte RCL import limit", node.GetId(), maxInterchangeTextBytes)
		}
		if err := validateInterchangeRegionTree(node.GetChildren(), depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func lowerInterchangeNode(node *commonv1.DesignNode, sourcePath string) (map[string]any, []*commonv1.DesignDisposition) {
	if node == nil {
		return map[string]any{"id": "missing-node", "type": "text", "props": map[string]any{"text": "[Unsupported empty node]"}}, []*commonv1.DesignDisposition{{SourcePath: sourcePath, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Empty semantic node was replaced with a visible placeholder."}}
	}
	id := "interchange-" + shortInterchangeID(node.GetId())
	props := map[string]any{}
	children := make([]any, 0, len(node.GetChildren()))
	dispositions := []*commonv1.DesignDisposition{}
	nodeType := "text"
	switch node.GetKind() {
	case commonv1.DesignNodeKind_DESIGN_NODE_KIND_CONTAINER:
		nodeType = "stack"
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath, TargetPath: "composition/" + id, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, Reason: "A common container maps to an editable RCL stack; source-specific layout behavior is not inferred."})
	case commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT:
		props["text"] = node.GetText()
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + "/text", TargetPath: "composition/" + id + "/props/text", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, Reason: "Plain text content maps to an editable RCL text layer."})
	case commonv1.DesignNodeKind_DESIGN_NODE_KIND_LINK, commonv1.DesignNodeKind_DESIGN_NODE_KIND_BUTTON:
		label := node.GetText()
		if label == "" {
			label = "[Interactive control]"
		}
		props["text"] = label
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath, TargetPath: "composition/" + id, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "The label is retained as editable text; interaction and destination are not imported."})
	case commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE:
		label := "[Image not imported]"
		if node.GetAssetRef() != "" {
			label += " " + node.GetAssetRef()
		}
		props["text"] = label
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath, TargetPath: "composition/" + id, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Image bytes and rights are not transferred; a visible placeholder prevents the missing material from being mistaken for a complete design."})
	default:
		props["text"] = "[Unsupported semantic node]"
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath, TargetPath: "composition/" + id, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Unknown common node kind was replaced with a visible placeholder."})
	}
	for key := range node.GetAttributes() {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + "/attributes/" + key, Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Attribute semantics are not mapped by the bounded RCL interchange importer."})
	}
	if node.GetDestination() != "" {
		dispositions = append(dispositions, &commonv1.DesignDisposition{SourcePath: sourcePath + "/destination", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Navigation destination is preserved in the source package and is not installed as behavior."})
	}
	for index, child := range node.GetChildren() {
		converted, childDispositions := lowerInterchangeNode(child, fmt.Sprintf("%s/children/%d", sourcePath, index))
		children = append(children, converted)
		dispositions = append(dispositions, childDispositions...)
	}
	out := map[string]any{"id": id, "type": nodeType, "props": props}
	if len(children) > 0 {
		out["children"] = children
	}
	return out, dispositions
}

func shortInterchangeID(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:6])
}

func safeTag(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var out strings.Builder
	lastDash := false
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			out.WriteRune(r)
			lastDash = r == '-'
		} else if !lastDash {
			out.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(out.String(), "-")
}

func safeInterchangeLabel(value string) string {
	var out strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			out.WriteByte(' ')
		} else {
			out.WriteRune(r)
		}
		if out.Len() >= 240 {
			break
		}
	}
	return strings.TrimSpace(out.String())
}

func workspaceImportDispositions(workspace *workspacev1.Workspace) []*commonv1.DesignDisposition {
	if workspace == nil {
		return nil
	}
	var metadata struct {
		RCLInterchange interchangeImportMetadata `json:"rclInterchange"`
	}
	if json.Unmarshal([]byte(workspace.GetOptionsJson()), &metadata) != nil {
		return nil
	}
	return metadata.RCLInterchange.Dispositions
}
