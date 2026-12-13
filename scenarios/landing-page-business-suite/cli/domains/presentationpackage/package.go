// Package presentationpackage implements LPBS's owner-native, directory-based
// ProductPresentationDocument package. It deliberately does not translate the
// document into another owner's model.
package presentationpackage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const Format = "lpbs.product-presentation-package/v1"
const DocumentFile = "document.json"
const maxManifestBytes = 2 << 20
const maxDocumentBytes = 64 << 20
const maxAssetBytes = 256 << 20
const maxPackageAssetBytes = 512 << 20

type AssetReference struct {
	ID                string `json:"id"`
	URI               string `json:"uri,omitempty"`
	Disposition       string `json:"disposition"`
	RightsDisposition string `json:"rights_disposition"`
	ContentSHA256     string `json:"content_sha256,omitempty"`
	MediaType         string `json:"media_type,omitempty"`
	BytesFile         string `json:"bytes_file,omitempty"`
	Reason            string `json:"reason,omitempty"`
}

type Manifest struct {
	Format                string           `json:"format"`
	Owner                 string           `json:"owner"`
	PackageSHA256         string           `json:"package_sha256"`
	SourceVariant         string           `json:"source_variant"`
	SourceRevision        string           `json:"source_revision,omitempty"`
	SourceGeneration      uint64           `json:"source_generation"`
	DocumentFile          string           `json:"document_file"`
	DocumentSHA256        string           `json:"document_sha256"`
	DocumentSchemaVersion int32            `json:"document_schema_version"`
	InterchangeFile       string           `json:"interchange_file,omitempty"`
	InterchangeSHA256     string           `json:"interchange_sha256,omitempty"`
	Assets                []AssetReference `json:"assets"`
	Portability           string           `json:"portability"`
	PublicationEligible   bool             `json:"publication_eligible"`
}

type Package struct {
	Manifest        Manifest
	Document        []byte
	Blobs           map[string][]byte
	Interchange     *commonv1.DesignInterchangePacket
	InterchangeJSON []byte
}

func Digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func manifestDigest(m Manifest) string {
	m.PackageSHA256 = ""
	b, _ := json.Marshal(m)
	return Digest(b)
}

// Build returns deterministic package members. The document payload is the
// generated-proto JSON representation and is never augmented with package data.
func Build(variant, revision string, generation uint64, document *shared.ProductPresentationDocument) (Package, error) {
	if strings.TrimSpace(variant) == "" || strings.TrimSpace(revision) == "" || document == nil {
		return Package{}, errors.New("variant, source revision, and presentation document are required")
	}
	body, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(document)
	if err != nil {
		return Package{}, fmt.Errorf("marshal native presentation document: %w", err)
	}
	refs := make([]AssetReference, 0, len(document.GetAssets()))
	seen := map[string]bool{}
	for _, asset := range document.GetAssets() {
		if asset == nil {
			continue
		}
		uri := asset.GetPublicUrl()
		refs = append(refs, AssetReference{ID: asset.GetId(), URI: uri, Disposition: "preserved-reference", RightsDisposition: "unverified", ContentSHA256: asset.GetContentHash(), MediaType: asset.GetMime(), Reason: "bytes have not yet been materialized; receiver must resolve and reverify through LPBS owner routes"})
		seen[uri] = true
	}
	// Collect URL-like references embedded in typed block content too (for
	// example video/media references that are not PresentationAsset entries).
	var tree any
	if json.Unmarshal(body, &tree) == nil {
		collectRefs(tree, "document", seen, &refs)
	}
	portability := "complete"
	for range refs {
		portability = "references-only"
		break
	}
	manifest := Manifest{Format: Format, Owner: "landing-page-business-suite", SourceVariant: variant, SourceRevision: revision, SourceGeneration: generation, DocumentFile: DocumentFile, DocumentSHA256: Digest(body), DocumentSchemaVersion: document.GetSchemaVersion(), InterchangeFile: InterchangeFile, Assets: refs, Portability: portability, PublicationEligible: false}
	packet, err := buildInterchange(manifest, body, document, refs)
	if err != nil {
		return Package{}, err
	}
	packetBytes, err := marshalInterchange(packet)
	if err != nil {
		return Package{}, err
	}
	manifest.InterchangeSHA256 = Digest(packetBytes)
	manifest.PackageSHA256 = manifestDigest(manifest)
	return Package{Manifest: manifest, Document: body, Blobs: map[string][]byte{}, Interchange: packet, InterchangeJSON: packetBytes}, nil
}

func AddBlob(p *Package, assetIndex int, mime string, data []byte) error {
	if p == nil || assetIndex < 0 || assetIndex >= len(p.Manifest.Assets) || len(data) == 0 {
		return errors.New("valid package, asset, and nonempty bytes are required")
	}
	a := &p.Manifest.Assets[assetIndex]
	hash := Digest(data)
	if a.ContentSHA256 != "" && a.ContentSHA256 != hash {
		return errors.New("downloaded asset bytes do not match document content hash")
	}
	if a.MediaType != "" && a.MediaType != mime {
		return errors.New("downloaded asset media type does not match document")
	}
	if p.Blobs == nil {
		p.Blobs = map[string][]byte{}
	}
	ext := ".bin"
	if mime == "image/png" {
		ext = ".png"
	} else if mime == "video/mp4" {
		ext = ".mp4"
	}
	name := "assets/" + hash + ext
	if prior, ok := p.Blobs[name]; ok && Digest(prior) != hash {
		return errors.New("content-addressed asset collision")
	}
	p.Blobs[name] = append([]byte(nil), data...)
	a.ContentSHA256, a.MediaType, a.BytesFile, a.Disposition = hash, mime, name, "bundled"
	refreshPortability(&p.Manifest)
	if err := syncInterchange(p); err != nil {
		return err
	}
	return nil
}

func refreshPortability(m *Manifest) {
	m.Portability = "complete"
	for _, a := range m.Assets {
		if a.Disposition != "bundled" {
			m.Portability = "references-only"
			return
		}
	}
}

func collectRefs(value any, path string, seen map[string]bool, refs *[]AssetReference) {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			childPath := path + "/" + key
			if raw, ok := child.(string); ok {
				lower := strings.ToLower(key)
				isReference := strings.Contains(lower, "url") || strings.Contains(lower, "uri") || strings.Contains(lower, "src") || strings.HasSuffix(lower, "_ref")
				if isReference && strings.TrimSpace(raw) != "" && !seen[raw] {
					seen[raw] = true
					ref := AssetReference{ID: childPath, URI: raw, Disposition: "preserved-reference", RightsDisposition: "unverified", Reason: "referenced by native document; bytes and rights were not materialized or reviewed"}
					if lower == "media_ref" && isHexDigest(raw) {
						ref.ContentSHA256 = raw
						ref.MediaType = "video/mp4"
					}
					*refs = append(*refs, ref)
				}
			}
			collectRefs(child, childPath, seen, refs)
		}
	case []any:
		for i, child := range node {
			collectRefs(child, fmt.Sprintf("%s/%d", path, i), seen, refs)
		}
	}
}

func Write(dir string, p *Package) error {
	if p == nil {
		return errors.New("presentation package is required")
	}
	refreshPortability(&p.Manifest)
	p.Manifest.PackageSHA256 = manifestDigest(p.Manifest)
	if err := syncInterchange(p); err != nil {
		return err
	}
	if err := validate(p.Manifest, p.Document, p.Blobs, p.Interchange, p.InterchangeJSON); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("package destination already exists: %s", dir)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".lpbs-package-")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err = os.WriteFile(filepath.Join(tmp, DocumentFile), p.Document, 0600); err != nil {
		return err
	}
	packetBytes := p.InterchangeJSON
	if len(packetBytes) == 0 {
		var err error
		packetBytes, err = marshalInterchange(p.Interchange)
		if err != nil {
			return err
		}
		p.InterchangeJSON = packetBytes
	}
	if err = os.WriteFile(filepath.Join(tmp, InterchangeFile), packetBytes, 0600); err != nil {
		return err
	}
	for name, data := range p.Blobs {
		if !strings.HasPrefix(name, "assets/") || strings.Contains(name, "..") {
			return errors.New("unsafe asset bytes path")
		}
		if err = os.MkdirAll(filepath.Join(tmp, "assets"), 0700); err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(tmp, name), data, 0600); err != nil {
			return err
		}
	}
	manifest, err := json.MarshalIndent(p.Manifest, "", "  ")
	if err != nil {
		return err
	}
	manifest = append(manifest, '\n')
	if err = os.WriteFile(filepath.Join(tmp, "package.json"), manifest, 0600); err != nil {
		return err
	}
	if err = os.Rename(tmp, dir); err != nil {
		return err
	}
	ok = true
	return nil
}

func Read(dir string) (Package, error) {
	var p Package
	if err := rejectSymlinkAncestors(dir); err != nil {
		return p, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return p, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return p, errors.New("package path must be a real directory")
	}
	manifest, err := readMember(filepath.Join(dir, "package.json"), maxManifestBytes)
	if err != nil {
		return p, err
	}
	dec := json.NewDecoder(strings.NewReader(string(manifest)))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&p.Manifest); err != nil {
		return p, fmt.Errorf("decode package manifest: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return p, errors.New("package manifest must contain exactly one JSON value")
	}
	if p.Manifest.DocumentFile != DocumentFile {
		return p, errors.New("unsupported document path")
	}
	members, err := enumeratePackageMembers(dir)
	if err != nil {
		return p, err
	}
	listed := map[string]bool{"package.json": true, p.Manifest.DocumentFile: true}
	if p.Manifest.InterchangeFile != "" {
		listed[p.Manifest.InterchangeFile] = true
	}
	for _, asset := range p.Manifest.Assets {
		if asset.Disposition == "bundled" {
			listed[asset.BytesFile] = true
		}
	}
	for name := range members {
		if !listed[name] {
			return p, fmt.Errorf("unlisted package file %q", name)
		}
	}
	p.Document, err = readMember(filepath.Join(dir, DocumentFile), maxDocumentBytes)
	if err != nil {
		return p, err
	}
	var packetBytes []byte
	if p.Manifest.InterchangeFile != "" || p.Manifest.InterchangeSHA256 != "" {
		packetBytes, err = readMember(filepath.Join(dir, InterchangeFile), maxManifestBytes)
		if err != nil {
			return p, err
		}
		p.InterchangeJSON = packetBytes
	}
	p.Blobs = map[string][]byte{}
	var totalAssetBytes int64
	for _, asset := range p.Manifest.Assets {
		if asset.Disposition != "bundled" {
			continue
		}
		if asset.BytesFile == "" || !strings.HasPrefix(asset.BytesFile, "assets/") || strings.Contains(asset.BytesFile, "..") {
			return p, errors.New("invalid bundled asset path")
		}
		if _, alreadyRead := p.Blobs[asset.BytesFile]; alreadyRead {
			continue
		}
		blob, readErr := readMember(filepath.Join(dir, asset.BytesFile), maxAssetBytes)
		if readErr != nil {
			return p, readErr
		}
		totalAssetBytes += int64(len(blob))
		if totalAssetBytes > maxPackageAssetBytes {
			return p, errors.New("package asset bytes exceed the total size limit")
		}
		p.Blobs[asset.BytesFile] = blob
	}
	files := map[string][]byte{p.Manifest.DocumentFile: p.Document}
	for name, data := range p.Blobs {
		files[name] = data
	}
	if len(packetBytes) > 0 {
		p.Interchange, err = contracts.ParseAndVerifyDesignInterchangePacket(packetBytes, files)
		if err != nil {
			return p, err
		}
	}
	if err = validate(p.Manifest, p.Document, p.Blobs, p.Interchange, p.InterchangeJSON); err != nil {
		return p, err
	}
	return p, nil
}

func rejectSymlinkAncestors(value string) error {
	abs, err := filepath.Abs(value)
	if err != nil {
		return err
	}
	volume := filepath.VolumeName(abs)
	rest := strings.TrimPrefix(abs, volume)
	current := volume + string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(rest, string(filepath.Separator)), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			return statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("package path contains symlinked directory or parent: %s", current)
		}
	}
	return nil
}

func enumeratePackageMembers(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	var total int64
	err := filepath.WalkDir(dir, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == dir {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("package contains symlink: %s", current)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("package contains non-regular member: %s", current)
		}
		rel, err := filepath.Rel(dir, current)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		limit := int64(maxAssetBytes)
		if name == "package.json" || name == InterchangeFile {
			limit = maxManifestBytes
		} else if name == DocumentFile {
			limit = maxDocumentBytes
		}
		data, err := readMember(current, limit)
		if err != nil {
			return err
		}
		total += int64(len(data))
		if total > maxDocumentBytes+maxPackageAssetBytes+2*maxManifestBytes {
			return errors.New("package exceeds total size limit")
		}
		files[name] = data
		return nil
	})
	return files, err
}

func readMember(path string, max int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("package member must be a regular file: %s", filepath.Base(path))
	}
	if info.Size() > max {
		return nil, fmt.Errorf("package member exceeds size limit: %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}

func DecodeDocument(p Package) (*shared.ProductPresentationDocument, error) {
	var doc shared.ProductPresentationDocument
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(p.Document, &doc); err != nil {
		return nil, fmt.Errorf("decode LPBS native document: %w", err)
	}
	if doc.GetSchemaVersion() != p.Manifest.DocumentSchemaVersion {
		return nil, errors.New("presentation schema version does not match package manifest")
	}
	return &doc, nil
}

func validate(m Manifest, body []byte, blobs map[string][]byte, packet *commonv1.DesignInterchangePacket, packetBytes []byte) error {
	if m.Format != Format || m.Owner != "landing-page-business-suite" {
		return errors.New("unsupported LPBS package identity")
	}
	if m.DocumentFile != DocumentFile || m.SourceVariant == "" {
		return errors.New("package provenance or document path is missing")
	}
	if m.DocumentSHA256 != Digest(body) {
		return errors.New("presentation document hash mismatch")
	}
	if m.InterchangeFile != "" || m.InterchangeSHA256 != "" || packet != nil || len(packetBytes) > 0 {
		if m.InterchangeFile != InterchangeFile || m.InterchangeSHA256 == "" || packet == nil || len(packetBytes) == 0 {
			return errors.New("interchange packet metadata is incomplete")
		}
		if Digest(packetBytes) != m.InterchangeSHA256 {
			return errors.New("interchange packet hash mismatch")
		}
		files := map[string][]byte{m.DocumentFile: body}
		for name, data := range blobs {
			files[name] = data
		}
		parsed, err := contracts.ParseAndVerifyDesignInterchangePacket(packetBytes, files)
		if err != nil {
			return fmt.Errorf("shared interchange packet invalid: %w", err)
		}
		if !proto.Equal(packet, parsed) {
			return errors.New("parsed interchange packet differs from exact sidecar bytes")
		}
		document, err := DecodeDocument(Package{Manifest: m, Document: body})
		if err != nil {
			return err
		}
		expected, err := buildInterchange(m, body, document, m.Assets)
		if err != nil {
			return err
		}
		if !proto.Equal(packet, expected) {
			return errors.New("interchange packet does not match LPBS native identity, assets, or dispositions")
		}
	}
	legacyWithoutPacket := m.InterchangeFile == "" && m.InterchangeSHA256 == "" && packet == nil && len(packetBytes) == 0
	if m.PackageSHA256 == "" {
		if !legacyWithoutPacket {
			return errors.New("package manifest hash is required for packet packages")
		}
	} else if m.PackageSHA256 != manifestDigest(m) {
		return errors.New("package manifest hash mismatch")
	}
	if m.PublicationEligible {
		return errors.New("portable package cannot assert publication eligibility")
	}
	var totalAssetBytes int64
	countedFiles := map[string]bool{}
	for _, a := range m.Assets {
		if a.ID == "" || (a.Disposition != "preserved-reference" && a.Disposition != "bundled") || a.RightsDisposition != "unverified" {
			return errors.New("invalid asset disposition")
		}
		if a.Disposition == "bundled" {
			b, ok := blobs[a.BytesFile]
			if !ok || len(b) == 0 || int64(len(b)) > maxAssetBytes || Digest(b) != a.ContentSHA256 || !mediaTypeMatches(b, a.MediaType) {
				return errors.New("bundled asset hash or media type mismatch")
			}
			if !countedFiles[a.BytesFile] {
				totalAssetBytes += int64(len(b))
				countedFiles[a.BytesFile] = true
			}
		} else if a.BytesFile != "" {
			return errors.New("preserved-reference asset cannot name a bytes file")
		}
	}
	if totalAssetBytes > maxPackageAssetBytes {
		return errors.New("package asset bytes exceed the total size limit")
	}
	if m.Portability != "references-only" && m.Portability != "complete" {
		return errors.New("invalid portability status")
	}
	wantPortability := "complete"
	for _, a := range m.Assets {
		if a.Disposition != "bundled" {
			wantPortability = "references-only"
			break
		}
	}
	if m.Portability != wantPortability {
		return errors.New("package portability status does not match asset dispositions")
	}
	return nil
}

func syncInterchange(p *Package) error {
	document, err := DecodeDocument(*p)
	if err != nil {
		return err
	}
	p.Interchange, err = buildInterchange(p.Manifest, p.Document, document, p.Manifest.Assets)
	if err != nil {
		return err
	}
	packetBytes, err := marshalInterchange(p.Interchange)
	if err != nil {
		return err
	}
	p.Manifest.InterchangeFile = InterchangeFile
	p.Manifest.InterchangeSHA256 = Digest(packetBytes)
	p.Manifest.PackageSHA256 = manifestDigest(p.Manifest)
	p.InterchangeJSON = packetBytes
	return nil
}

func marshalInterchange(packet *commonv1.DesignInterchangePacket) ([]byte, error) {
	data, err := (protojson.MarshalOptions{Indent: "  "}).Marshal(packet)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func mediaTypeMatches(data []byte, want string) bool {
	return http.DetectContentType(data) == want || want == "video/mp4" && len(data) >= 8 && string(data[4:8]) == "ftyp"
}
