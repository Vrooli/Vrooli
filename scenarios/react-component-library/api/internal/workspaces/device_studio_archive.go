package workspaces

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shotsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	DeviceStudioShotArchiveFormat       = "device-studio.shot-package/v1"
	MaxDeviceStudioArchiveBytes   int64 = 128 << 20
	maxDeviceStudioArchiveFiles         = 4097 // 4096 package files plus the media directory entry
	maxDeviceStudioManifestBytes  int64 = 2 << 20
)

var (
	ErrDeviceStudioArchiveNotFound = errors.New("Device Studio shot archive not found")
	ErrDeviceStudioArchiveConflict = errors.New("Device Studio shot revision already has a different immutable package")
	ErrDeviceStudioArchiveInvalid  = errors.New("invalid Device Studio shot archive")
)

type DeviceStudioShotManifest struct {
	Owner             string                  `json:"owner"`
	Format            string                  `json:"format"`
	PackageSHA256     string                  `json:"package_sha256"`
	SourceProjectID   string                  `json:"source_project_id"`
	SourceShotID      string                  `json:"source_shot_id"`
	SourceRevision    int64                   `json:"source_revision"`
	Name              string                  `json:"name"`
	NativeSchema      string                  `json:"native_schema"`
	PayloadPath       string                  `json:"payload_path"`
	PayloadSHA256     string                  `json:"payload_sha256"`
	InterchangePath   string                  `json:"interchange_path"`
	InterchangeSHA256 string                  `json:"interchange_sha256"`
	Media             []DeviceStudioShotMedia `json:"media"`
}

type DeviceStudioShotMedia struct {
	SourceMediaID string `json:"source_media_id"`
	OriginalName  string `json:"original_filename"`
	MediaType     string `json:"media_type"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	Path          string `json:"path"`
}

type DeviceStudioArchiveMedia struct {
	SourceMediaID string `json:"sourceMediaId"`
	OriginalName  string `json:"originalFilename"`
	MediaType     string `json:"mediaType"`
	Path          string `json:"path"`
	SizeBytes     int64  `json:"sizeBytes"`
	SHA256        string `json:"sha256"`
	RightsStatus  string `json:"rightsStatus"`
}

type DeviceStudioShotArchive struct {
	ID              string                     `json:"id"`
	Owner           string                     `json:"owner"`
	Format          string                     `json:"format"`
	SourceProjectID string                     `json:"sourceProjectId"`
	SourceShotID    string                     `json:"sourceShotId"`
	SourceRevision  int64                      `json:"sourceRevision"`
	PackageSHA256   string                     `json:"packageSha256"`
	BundleSHA256    string                     `json:"bundleSha256"`
	PayloadSHA256   string                     `json:"payloadSha256"`
	PacketSHA256    string                     `json:"packetSha256"`
	MediaCount      int                        `json:"mediaCount"`
	ByteCount       int64                      `json:"byteCount"`
	CreatedAt       string                     `json:"createdAt"`
	Media           []DeviceStudioArchiveMedia `json:"media"`
}

type VerifiedDeviceStudioShotArchive struct {
	Manifest     DeviceStudioShotManifest
	BundleSHA256 string
	ByteCount    int64
	Packet       *commonv1.DesignInterchangePacket
	Files        map[string][]byte
}

// VerifyDeviceStudioShotArchive verifies a ZIP transport for one native Device
// Studio package. It performs no writes; callers can use it as the preflight for
// both persistence and readback.
func VerifyDeviceStudioShotArchive(bundle []byte) (*VerifiedDeviceStudioShotArchive, error) {
	if len(bundle) == 0 || int64(len(bundle)) > MaxDeviceStudioArchiveBytes {
		return nil, errors.New("Device Studio archive ZIP must be between 1 byte and 128 MiB")
	}
	reader, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		return nil, fmt.Errorf("open Device Studio archive ZIP: %w", err)
	}
	if len(reader.File) == 0 || len(reader.File) > maxDeviceStudioArchiveFiles {
		return nil, fmt.Errorf("Device Studio archive has %d entries; allowed range is 1..%d", len(reader.File), maxDeviceStudioArchiveFiles)
	}
	files := make(map[string][]byte, len(reader.File))
	directories := make(map[string]bool)
	var total int64
	for _, entry := range reader.File {
		name := entry.Name
		if name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || path.Clean(name) != strings.TrimSuffix(name, "/") && !entry.FileInfo().IsDir() {
			return nil, fmt.Errorf("Device Studio archive contains unsafe path %q", name)
		}
		if strings.Contains(name, "..") {
			for _, part := range strings.Split(name, "/") {
				if part == ".." || part == "." || part == "" {
					return nil, fmt.Errorf("Device Studio archive contains unsafe path %q", name)
				}
			}
		}
		if entry.Mode()&0o170000 == 0o120000 {
			return nil, fmt.Errorf("Device Studio archive contains symlink %q", name)
		}
		if entry.FileInfo().IsDir() {
			if name != "media/" || directories[name] {
				return nil, fmt.Errorf("Device Studio archive contains unsupported or duplicate directory %q", name)
			}
			directories[name] = true
			continue
		}
		if !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("Device Studio archive contains non-regular entry %q", name)
		}
		if _, duplicate := files[name]; duplicate {
			return nil, fmt.Errorf("Device Studio archive contains duplicate path %q", name)
		}
		if entry.UncompressedSize64 > uint64(MaxDeviceStudioArchiveBytes) || total+int64(entry.UncompressedSize64) > MaxDeviceStudioArchiveBytes {
			return nil, errors.New("Device Studio archive uncompressed content exceeds 128 MiB")
		}
		if name == "package.json" && entry.UncompressedSize64 > uint64(maxDeviceStudioManifestBytes) {
			return nil, errors.New("Device Studio package manifest exceeds 2 MiB")
		}
		stream, err := entry.Open()
		if err != nil {
			return nil, fmt.Errorf("open Device Studio archive entry %q: %w", name, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, MaxDeviceStudioArchiveBytes+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil {
			return nil, fmt.Errorf("read Device Studio archive entry %q: %w", name, errors.Join(readErr, closeErr))
		}
		if uint64(len(data)) != entry.UncompressedSize64 {
			return nil, fmt.Errorf("Device Studio archive entry %q uncompressed size does not match its directory record", name)
		}
		total += int64(len(data))
		files[name] = data
	}
	if !directories["media/"] {
		return nil, errors.New("Device Studio archive is missing its media directory")
	}
	manifestBytes, ok := files["package.json"]
	if !ok {
		return nil, errors.New("Device Studio archive is missing package.json")
	}
	payload, ok := files["shot.json"]
	if !ok {
		return nil, errors.New("Device Studio archive is missing shot.json")
	}
	packetBytes, ok := files["design_packet.json"]
	if !ok {
		return nil, errors.New("Device Studio archive is missing design_packet.json")
	}
	manifest, err := parseDeviceStudioShotManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	if manifest.PayloadPath != "shot.json" || manifest.InterchangePath != "design_packet.json" || manifest.NativeSchema != "vrooli.device_studio.v1.shots.ShotSnapshot" || manifest.Owner != "device-studio" || manifest.Format != DeviceStudioShotArchiveFormat || manifest.SourceProjectID == "" || manifest.SourceShotID == "" || manifest.SourceRevision <= 0 || strings.TrimSpace(manifest.Name) == "" {
		return nil, errors.New("Device Studio archive manifest owner, source identity, or native schema is unsupported")
	}
	if !archiveSHA256(manifest.PayloadSHA256) || archiveDigest(payload) != manifest.PayloadSHA256 {
		return nil, errors.New("Device Studio archive native payload SHA-256 does not match")
	}
	if !archiveSHA256(manifest.InterchangeSHA256) || archiveDigest(packetBytes) != manifest.InterchangeSHA256 {
		return nil, errors.New("Device Studio archive packet SHA-256 does not match")
	}
	canonical := manifest
	canonical.PackageSHA256 = ""
	canonicalBytes, err := json.Marshal(canonical)
	if err != nil || !archiveSHA256(manifest.PackageSHA256) || archiveDigest(canonicalBytes) != manifest.PackageSHA256 {
		return nil, errors.New("Device Studio archive manifest SHA-256 does not match")
	}
	var snapshot shotsv1.ShotSnapshot
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(payload, &snapshot); err != nil {
		return nil, fmt.Errorf("decode strict Device Studio ShotSnapshot: %w", err)
	}
	contentFiles := make(map[string][]byte, len(files)-3)
	for name, data := range files {
		if name != "package.json" && name != "design_packet.json" {
			contentFiles[name] = data
		}
	}
	packet, err := contracts.ParseAndVerifyDesignInterchangePacket(packetBytes, contentFiles)
	if err != nil {
		return nil, fmt.Errorf("verify Device Studio common packet: %w", err)
	}
	if packet.GetSchema() != "experience-design.interchange/v1" || packet.GetSource().GetOwner() != manifest.Owner || packet.GetSource().GetDocumentId() != manifest.SourceShotID || packet.GetSource().GetRevision() != fmt.Sprint(manifest.SourceRevision) || packet.GetSource().GetContentSha256() != manifest.PayloadSHA256 || packet.GetNativePayload().GetPath() != manifest.PayloadPath || packet.GetNativePayload().GetMediaType() != "application/json" || packet.GetNativePayload().GetFormat() != "protobuf-json" || packet.GetNativePayload().GetSchema() != manifest.NativeSchema || packet.GetNativePayload().GetContentSha256() != manifest.PayloadSHA256 || packet.GetNativePayload().GetSizeBytes() != int64(len(payload)) {
		return nil, errors.New("Device Studio archive manifest and packet source identity disagree")
	}
	identityJSON, _ := json.Marshal([]string{manifest.Owner, manifest.SourceProjectID, manifest.SourceShotID, fmt.Sprint(manifest.SourceRevision), manifest.PayloadSHA256})
	if packet.GetPacketId() != "device-studio:"+archiveDigest(identityJSON) || packet.GetReceipt().GetAdapter() != DeviceStudioShotArchiveFormat || packet.GetReceipt().GetAdapterVersion() != "1" || packet.GetReceipt().GetSourceSha256() != manifest.PayloadSHA256 || packet.GetReceipt().GetResult() != commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED {
		return nil, errors.New("Device Studio archive packet identity or unsupported conversion receipt is invalid")
	}
	mediaByID := make(map[string]DeviceStudioShotMedia, len(manifest.Media))
	mediaPathSet := make(map[string]bool, len(manifest.Media))
	for _, media := range manifest.Media {
		if media.SourceMediaID == "" || media.OriginalName == "" || media.MediaType == "" || media.SizeBytes <= 0 || !archiveSHA256(media.SHA256) || media.Path != "media/"+media.SHA256 {
			return nil, fmt.Errorf("Device Studio archive media entry %q is malformed", media.SourceMediaID)
		}
		if _, exists := mediaByID[media.SourceMediaID]; exists || mediaPathSet[media.Path] {
			return nil, fmt.Errorf("Device Studio archive media ID or path is duplicated for %q", media.SourceMediaID)
		}
		blob, exists := contentFiles[media.Path]
		if !exists || int64(len(blob)) != media.SizeBytes || archiveDigest(blob) != media.SHA256 {
			return nil, fmt.Errorf("Device Studio archive media %q size or SHA-256 does not match", media.SourceMediaID)
		}
		mediaByID[media.SourceMediaID] = media
		mediaPathSet[media.Path] = true
	}
	if len(contentFiles) != len(mediaByID)+1 { // shot.json plus the exact media inventory
		return nil, errors.New("Device Studio archive has missing or unlisted files")
	}
	for name := range contentFiles {
		if name != "shot.json" && !mediaPathSet[name] {
			return nil, fmt.Errorf("Device Studio archive contains unlisted file %q", name)
		}
	}
	referenced := deviceStudioArchiveMediaIDs(snapshot.ProtoReflect())
	if len(referenced) != len(mediaByID) {
		return nil, errors.New("Device Studio archive media inventory does not match ShotSnapshot references")
	}
	for id := range referenced {
		if _, ok := mediaByID[id]; !ok {
			return nil, fmt.Errorf("Device Studio ShotSnapshot references unlisted media %q", id)
		}
	}
	materials := make(map[string]*commonv1.DesignMaterial, len(packet.GetMaterials()))
	for _, material := range packet.GetMaterials() {
		if material == nil || material.GetRef() == "" || materials[material.GetRef()] != nil {
			return nil, errors.New("Device Studio packet materials contain an empty or duplicate reference")
		}
		materials[material.GetRef()] = material
	}
	if len(materials) != len(mediaByID) {
		return nil, errors.New("Device Studio packet materials do not match the media inventory")
	}
	for id, media := range mediaByID {
		material := materials[id]
		if material == nil || material.GetPath() != media.Path || material.GetContentSha256() != media.SHA256 || material.GetMediaType() != media.MediaType || material.GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN {
			return nil, fmt.Errorf("Device Studio material %q is inconsistent or does not retain UNKNOWN rights", id)
		}
	}
	if packet.GetSource().GetSourceUri() != "" || packet.GetTarget() != nil || packet.GetObservation() != nil || packet.GetTokenSet() != nil || len(packet.GetVariants()) != 0 || len(packet.GetArtifacts()) != 0 || packet.GetLineage() != nil || len(packet.GetRegions()) != 1 || packet.GetRegions()[0].GetId() != "screen-content" {
		return nil, errors.New("Device Studio packet contains unsupported source, target, or projection metadata")
	}
	region := packet.GetRegions()[0]
	screenSourceID := snapshot.GetPresentation().GetSourceMediaId()
	if screenSourceID == "" || region.GetSelectorFormat() != "device-studio.shot-presentation/v1" || region.GetSelector() != "ShotSnapshot.presentation.source_media_id" || len(region.GetNodes()) != 1 {
		return nil, errors.New("Device Studio packet screen-content selector does not match its native source field")
	}
	node := region.GetNodes()[0]
	if node.GetKind() != commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE || node.GetAssetRef() != screenSourceID || len(node.GetChildren()) != 0 || node.GetText() != "" {
		return nil, errors.New("Device Studio packet screen-content image does not match its native source media")
	}
	return &VerifiedDeviceStudioShotArchive{Manifest: manifest, BundleSHA256: archiveDigest(bundle), ByteCount: total, Packet: packet, Files: files}, nil
}

func parseDeviceStudioShotManifest(raw []byte) (DeviceStudioShotManifest, error) {
	if len(raw) == 0 || int64(len(raw)) > maxDeviceStudioManifestBytes {
		return DeviceStudioShotManifest{}, errors.New("Device Studio package manifest is empty or exceeds 2 MiB")
	}
	var manifest DeviceStudioShotManifest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return DeviceStudioShotManifest{}, fmt.Errorf("decode strict Device Studio package manifest: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return DeviceStudioShotManifest{}, errors.New("Device Studio package manifest contains trailing JSON")
	}
	return manifest, nil
}

func deviceStudioArchiveMediaIDs(message protoreflect.Message) map[string]bool {
	ids := map[string]bool{}
	var walk func(protoreflect.Message)
	walk = func(current protoreflect.Message) {
		current.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
			if field.IsList() {
				list := value.List()
				for index := 0; index < list.Len(); index++ {
					if field.Kind() == protoreflect.MessageKind {
						walk(list.Get(index).Message())
					}
				}
				return true
			}
			if field.IsMap() {
				return true
			}
			if field.Kind() == protoreflect.MessageKind {
				walk(value.Message())
			} else if field.Kind() == protoreflect.StringKind && strings.HasSuffix(string(field.Name()), "media_id") && strings.TrimSpace(value.String()) != "" {
				ids[value.String()] = true
			}
			return true
		})
	}
	walk(message)
	return ids
}

func archiveDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func archiveSHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

type DeviceStudioShotArchiveStore struct {
	db  Database
	now func() time.Time
}

func NewDeviceStudioShotArchiveStore(db Database) *DeviceStudioShotArchiveStore {
	return &DeviceStudioShotArchiveStore{db: db, now: time.Now}
}

// Put verifies before beginning a transaction, then inserts the immutable ZIP
// and source identity atomically. An identical retry returns the existing row.
func (s *DeviceStudioShotArchiveStore) Put(ctx context.Context, bundle []byte) (DeviceStudioShotArchive, bool, error) {
	verified, err := VerifyDeviceStudioShotArchive(bundle)
	if err != nil {
		return DeviceStudioShotArchive{}, false, fmt.Errorf("%w: %v", ErrDeviceStudioArchiveInvalid, err)
	}
	manifest := verified.Manifest
	query := `SELECT id, package_sha256 FROM device_studio_shot_archives WHERE source_project_id=? AND source_shot_id=? AND source_revision=?`
	var existingID, existingPackageHash string
	err = s.db.QueryRowContext(ctx, query, manifest.SourceProjectID, manifest.SourceShotID, manifest.SourceRevision).Scan(&existingID, &existingPackageHash)
	if err == nil {
		if existingPackageHash == manifest.PackageSHA256 {
			archive, _, getErr := s.Get(ctx, existingID)
			return archive, false, getErr
		}
		return DeviceStudioShotArchive{}, false, ErrDeviceStudioArchiveConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return DeviceStudioShotArchive{}, false, fmt.Errorf("look up Device Studio shot archive identity: %w", err)
	}
	id := "dsa_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	createdAt := s.now().UTC().Format(timestampLayout)
	_, err = s.db.ExecContext(ctx, `INSERT INTO device_studio_shot_archives
		(id, owner, format, source_project_id, source_shot_id, source_revision, package_sha256, bundle_sha256, payload_sha256, packet_sha256, media_count, byte_count, bundle, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, manifest.Owner, manifest.Format, manifest.SourceProjectID, manifest.SourceShotID, manifest.SourceRevision,
		manifest.PackageSHA256, verified.BundleSHA256, manifest.PayloadSHA256, manifest.InterchangeSHA256,
		len(manifest.Media), verified.ByteCount, bundle, createdAt)
	if err != nil {
		var winnerID, winnerPackageHash string
		lookupErr := s.db.QueryRowContext(ctx, query, manifest.SourceProjectID, manifest.SourceShotID, manifest.SourceRevision).Scan(&winnerID, &winnerPackageHash)
		if lookupErr == nil {
			if winnerPackageHash == manifest.PackageSHA256 {
				archive, _, getErr := s.Get(ctx, winnerID)
				return archive, false, getErr
			}
			return DeviceStudioShotArchive{}, false, ErrDeviceStudioArchiveConflict
		}
		return DeviceStudioShotArchive{}, false, fmt.Errorf("persist Device Studio shot archive: %w", err)
	}
	archive, _, err := s.Get(ctx, id)
	return archive, true, err
}

func (s *DeviceStudioShotArchiveStore) Get(ctx context.Context, id string) (DeviceStudioShotArchive, []byte, error) {
	var archive DeviceStudioShotArchive
	var bundle []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, owner, format, source_project_id, source_shot_id, source_revision, package_sha256, bundle_sha256, payload_sha256, packet_sha256, media_count, byte_count, bundle, created_at
		FROM device_studio_shot_archives WHERE id=?`, strings.TrimSpace(id)).Scan(
		&archive.ID, &archive.Owner, &archive.Format, &archive.SourceProjectID, &archive.SourceShotID, &archive.SourceRevision,
		&archive.PackageSHA256, &archive.BundleSHA256, &archive.PayloadSHA256, &archive.PacketSHA256,
		&archive.MediaCount, &archive.ByteCount, &bundle, &archive.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceStudioShotArchive{}, nil, ErrDeviceStudioArchiveNotFound
	}
	if err != nil {
		return DeviceStudioShotArchive{}, nil, fmt.Errorf("read Device Studio shot archive: %w", err)
	}
	verified, err := VerifyDeviceStudioShotArchive(bundle)
	if err != nil {
		return DeviceStudioShotArchive{}, nil, fmt.Errorf("stored Device Studio archive failed digest verification: %w", err)
	}
	manifest := verified.Manifest
	if archive.Owner != manifest.Owner || archive.Format != manifest.Format || archive.SourceProjectID != manifest.SourceProjectID || archive.SourceShotID != manifest.SourceShotID || archive.SourceRevision != manifest.SourceRevision || archive.PackageSHA256 != manifest.PackageSHA256 || archive.BundleSHA256 != verified.BundleSHA256 || archive.PayloadSHA256 != manifest.PayloadSHA256 || archive.PacketSHA256 != manifest.InterchangeSHA256 || archive.MediaCount != len(manifest.Media) || archive.ByteCount != verified.ByteCount {
		return DeviceStudioShotArchive{}, nil, errors.New("stored Device Studio archive metadata does not match the verified package")
	}
	archive.Media = make([]DeviceStudioArchiveMedia, 0, len(manifest.Media))
	for _, media := range manifest.Media {
		archive.Media = append(archive.Media, DeviceStudioArchiveMedia{SourceMediaID: media.SourceMediaID, OriginalName: media.OriginalName, MediaType: media.MediaType, Path: media.Path, SizeBytes: media.SizeBytes, SHA256: media.SHA256, RightsStatus: "UNKNOWN"})
	}
	return archive, bundle, nil
}
