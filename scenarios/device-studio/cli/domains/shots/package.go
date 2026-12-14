package shots

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shotsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const shotPackageFormat = "device-studio.shot-package/v1"

type shotPackage struct {
	Owner             string         `json:"owner"`
	Format            string         `json:"format"`
	PackageSHA256     string         `json:"package_sha256"`
	SourceProjectID   string         `json:"source_project_id"`
	SourceShotID      string         `json:"source_shot_id"`
	SourceRevision    int64          `json:"source_revision"`
	Name              string         `json:"name"`
	NativeSchema      string         `json:"native_schema"`
	PayloadPath       string         `json:"payload_path"`
	PayloadSHA256     string         `json:"payload_sha256"`
	InterchangePath   string         `json:"interchange_path,omitempty"`
	InterchangeSHA256 string         `json:"interchange_sha256,omitempty"`
	Media             []packageMedia `json:"media"`
}

type packageMedia struct {
	SourceMediaID string `json:"source_media_id"`
	OriginalName  string `json:"original_filename"`
	MediaType     string `json:"media_type"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	Path          string `json:"path"`
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func mediaPath(media packageMedia) string { return path.Join("media", media.SHA256) }

func canonicalPackageHash(p shotPackage) string {
	p.PackageSHA256 = ""
	b, _ := json.Marshal(p)
	return digest(b)
}

func writeShotPackage(root string, p shotPackage, payload []byte, blobs map[string][]byte) (shotPackage, error) {
	if strings.TrimSpace(root) == "" {
		return p, errors.New("package output path is required")
	}
	if p.Owner != "device-studio" || p.Format != shotPackageFormat || p.NativeSchema != "vrooli.device_studio.v1.shots.ShotSnapshot" || p.PayloadPath != "shot.json" || len(payload) == 0 || digest(payload) != p.PayloadSHA256 {
		return p, errors.New("shot package identity or native payload hash is invalid")
	}
	root = filepath.Clean(root)
	if _, err := os.Lstat(root); err == nil {
		return p, fmt.Errorf("package output already exists: %s", root)
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, fmt.Errorf("inspect package output: %w", err)
	}
	for i := range p.Media {
		item := &p.Media[i]
		blob, ok := blobs[item.SourceMediaID]
		if !ok || int64(len(blob)) != item.SizeBytes || digest(blob) != item.SHA256 {
			return p, fmt.Errorf("source media %q is missing or does not match its declared size and hash", item.SourceMediaID)
		}
		item.Path = mediaPath(*item)
	}
	sort.Slice(p.Media, func(i, j int) bool { return p.Media[i].SourceMediaID < p.Media[j].SourceMediaID })
	p.InterchangePath = "design_packet.json"
	packet, err := buildDesignInterchangePacket(p, payload)
	if err != nil {
		return p, err
	}
	packetBytes, err := marshalDesignInterchangePacket(packet)
	if err != nil {
		return p, fmt.Errorf("encode design interchange packet: %w", err)
	}
	p.InterchangeSHA256 = digest(packetBytes)
	p.PackageSHA256 = canonicalPackageHash(p)
	parent := filepath.Dir(root)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return p, fmt.Errorf("create package parent: %w", err)
	}
	tmp, err := os.MkdirTemp(parent, ".device-studio-shot-package-")
	if err != nil {
		return p, fmt.Errorf("create package staging directory: %w", err)
	}
	defer os.RemoveAll(tmp)
	mediaDir := filepath.Join(tmp, "media")
	if err := os.Mkdir(mediaDir, 0700); err != nil {
		return p, fmt.Errorf("create package media directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, p.PayloadPath), payload, 0600); err != nil {
		return p, fmt.Errorf("write owner-native shot payload: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, p.InterchangePath), packetBytes, 0600); err != nil {
		return p, fmt.Errorf("write design interchange packet: %w", err)
	}
	for _, item := range p.Media {
		if err := os.WriteFile(filepath.Join(tmp, filepath.FromSlash(item.Path)), blobs[item.SourceMediaID], 0600); err != nil {
			return p, fmt.Errorf("write packaged media %q: %w", item.SourceMediaID, err)
		}
	}
	manifest, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return p, fmt.Errorf("encode shot package manifest: %w", err)
	}
	manifest = append(manifest, '\n')
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), manifest, 0600); err != nil {
		return p, fmt.Errorf("write shot package manifest: %w", err)
	}
	if err := os.Rename(tmp, root); err != nil {
		return p, fmt.Errorf("publish shot package directory: %w", err)
	}
	return p, nil
}

func snapshotMediaIDs(snapshot *shotsv1.ShotSnapshot) []string {
	ids := map[string]struct{}{}
	var walk func(protoreflect.Message)
	walk = func(message protoreflect.Message) {
		message.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
			if fd.IsList() {
				list := value.List()
				for i := 0; i < list.Len(); i++ {
					if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
						walk(list.Get(i).Message())
					}
				}
				return true
			}
			if fd.IsMap() {
				return true
			}
			if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
				walk(value.Message())
				return true
			}
			if fd.Kind() == protoreflect.StringKind && strings.HasSuffix(string(fd.Name()), "media_id") {
				if id := strings.TrimSpace(value.String()); id != "" {
					ids[id] = struct{}{}
				}
			}
			return true
		})
	}
	if snapshot != nil {
		walk(snapshot.ProtoReflect())
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func remapSnapshotMedia(snapshot *shotsv1.ShotSnapshot, remap map[string]string) error {
	for _, id := range snapshotMediaIDs(snapshot) {
		if strings.TrimSpace(remap[id]) == "" {
			return fmt.Errorf("shot package media %q has no receiver mapping", id)
		}
	}
	var walk func(protoreflect.Message)
	walk = func(message protoreflect.Message) {
		message.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
			if fd.IsList() {
				list := value.List()
				for i := 0; i < list.Len(); i++ {
					if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
						walk(list.Get(i).Message())
					}
				}
				return true
			}
			if fd.IsMap() {
				return true
			}
			if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
				walk(value.Message())
				return true
			}
			if fd.Kind() != protoreflect.StringKind || !strings.HasSuffix(string(fd.Name()), "media_id") {
				return true
			}
			oldID := strings.TrimSpace(value.String())
			if oldID == "" {
				return true
			}
			newID, ok := remap[oldID]
			if !ok || strings.TrimSpace(newID) == "" {
				return true
			}
			message.Set(fd, protoreflect.ValueOfString(newID))
			return true
		})
	}
	if snapshot == nil {
		return errors.New("shot package has no snapshot")
	}
	walk(snapshot.ProtoReflect())
	return nil
}

func verifyShotPackage(root string) (shotPackage, *shotsv1.ShotSnapshot, error) {
	var p shotPackage
	root, err := resolvePackageRoot(root)
	if err != nil {
		return p, nil, err
	}
	manifestPath := filepath.Join(root, "package.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() {
		return p, nil, fmt.Errorf("shot package manifest is missing or not a regular file")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return p, nil, fmt.Errorf("read shot package manifest: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, nil, fmt.Errorf("decode shot package manifest: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return p, nil, errors.New("shot package manifest must contain one JSON value")
	}
	hasInterchangePath := p.InterchangePath != ""
	hasInterchangeHash := p.InterchangeSHA256 != ""
	if p.Owner != "device-studio" || p.Format != shotPackageFormat || p.SourceProjectID == "" || p.SourceShotID == "" || p.SourceRevision <= 0 || p.Name == "" || p.NativeSchema != "vrooli.device_studio.v1.shots.ShotSnapshot" || p.PayloadPath != "shot.json" || !validSHA256(p.PayloadSHA256) || hasInterchangePath != hasInterchangeHash || (hasInterchangePath && (p.InterchangePath != designPacketPath || !validSHA256(p.InterchangeSHA256))) {
		return p, nil, errors.New("shot package identity is incomplete or unsupported")
	}
	if p.PackageSHA256 != canonicalPackageHash(p) {
		return p, nil, errors.New("shot package manifest hash does not match")
	}
	if err := verifyPackageMembers(root, p); err != nil {
		return p, nil, err
	}
	payloadPath := filepath.Join(root, filepath.FromSlash(p.PayloadPath))
	payloadInfo, err := os.Lstat(payloadPath)
	if err != nil || !payloadInfo.Mode().IsRegular() {
		return p, nil, errors.New("shot package native payload is missing or unsafe")
	}
	payload, err := os.ReadFile(payloadPath)
	if err != nil || digest(payload) != p.PayloadSHA256 {
		return p, nil, errors.New("shot package native payload hash does not match")
	}
	var packet *commonv1.DesignInterchangePacket
	if hasInterchangePath {
		packetPath := filepath.Join(root, filepath.FromSlash(p.InterchangePath))
		packetBytes, err := os.ReadFile(packetPath)
		if err != nil || digest(packetBytes) != p.InterchangeSHA256 {
			return p, nil, errors.New("shot package design interchange packet hash does not match")
		}
		packet = &commonv1.DesignInterchangePacket{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(packetBytes, packet); err != nil {
			return p, nil, fmt.Errorf("decode design interchange packet: %w", err)
		}
	}
	snapshot := &shotsv1.ShotSnapshot{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(payload, snapshot); err != nil {
		return p, nil, fmt.Errorf("decode owner-native ShotSnapshot: %w", err)
	}
	ids := snapshotMediaIDs(snapshot)
	if len(ids) != len(p.Media) {
		return p, nil, errors.New("shot package media manifest does not match snapshot references")
	}
	byID := make(map[string]packageMedia, len(p.Media))
	packageFiles := map[string][]byte{p.PayloadPath: payload}
	for _, item := range p.Media {
		if item.SourceMediaID == "" || item.MediaType == "" || item.OriginalName == "" || item.SizeBytes <= 0 || !validSHA256(item.SHA256) || item.Path != mediaPath(item) {
			return p, nil, fmt.Errorf("invalid package media entry %q", item.SourceMediaID)
		}
		if _, exists := byID[item.SourceMediaID]; exists {
			return p, nil, fmt.Errorf("duplicate package media source id %q", item.SourceMediaID)
		}
		byID[item.SourceMediaID] = item
	}
	for _, id := range ids {
		item, ok := byID[id]
		if !ok {
			return p, nil, fmt.Errorf("snapshot references media %q absent from package", id)
		}
		blobPath := filepath.Join(root, filepath.FromSlash(item.Path))
		info, err := os.Lstat(blobPath)
		if err != nil || !info.Mode().IsRegular() || info.Size() != item.SizeBytes {
			return p, nil, fmt.Errorf("media %q is missing, unsafe, or has the wrong size", id)
		}
		blob, err := os.ReadFile(blobPath)
		if err != nil || digest(blob) != item.SHA256 {
			return p, nil, fmt.Errorf("media %q hash does not match package manifest", id)
		}
		packageFiles[item.Path] = blob
	}
	if packet != nil {
		if err := verifyDesignInterchangePacket(packet, p, payload, packageFiles); err != nil {
			return p, nil, err
		}
	}
	return p, snapshot, nil
}

func resolvePackageRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("shot package directory is required")
	}
	abs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("resolve shot package path: %w", err)
	}
	volume := filepath.VolumeName(abs)
	current := volume + string(filepath.Separator)
	rest := strings.TrimPrefix(abs, current)
	parts := strings.Split(rest, string(filepath.Separator))
	for index, part := range parts {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return "", fmt.Errorf("inspect shot package path component %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("shot package path contains symlinked directory %q", current)
		}
		if index < len(parts)-1 && !info.IsDir() {
			return "", fmt.Errorf("shot package parent %q is not a directory", current)
		}
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() {
		return "", errors.New("shot package path is not a directory")
	}
	return abs, nil
}

func verifyPackageMembers(root string, p shotPackage) error {
	if p.PayloadPath != "shot.json" || (p.InterchangePath != "" && p.InterchangePath != designPacketPath) {
		return errors.New("shot package contains an unsupported payload path")
	}
	allowedFiles := map[string]bool{"package.json": true, p.PayloadPath: true}
	allowedDirs := map[string]bool{"media": true}
	mediaDirInfo, err := os.Lstat(filepath.Join(root, "media"))
	if err != nil || !mediaDirInfo.IsDir() || mediaDirInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("shot package media directory is missing or unsafe")
	}
	if p.InterchangePath != "" {
		allowedFiles[p.InterchangePath] = true
	}
	for _, item := range p.Media {
		if item.SourceMediaID == "" || item.Path != mediaPath(item) || !validSHA256(item.SHA256) {
			return fmt.Errorf("shot package media entry %q has an unsafe or unsupported path", item.SourceMediaID)
		}
		allowedFiles[item.Path] = true
	}
	return filepath.WalkDir(root, func(fullPath string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if fullPath == root {
			return nil
		}
		rel, err := filepath.Rel(root, fullPath)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := os.Lstat(fullPath)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("shot package contains symlinked path %q", rel)
		}
		if entry.IsDir() {
			if !allowedDirs[rel] {
				return fmt.Errorf("shot package contains unlisted directory %q", rel)
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("shot package contains non-regular file %q", rel)
		}
		if !allowedFiles[rel] {
			return fmt.Errorf("shot package contains unlisted file %q", rel)
		}
		return nil
	})
}

func validSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && strings.ToLower(s) == s
}
