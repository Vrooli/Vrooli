package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	corestorage "github.com/vrooli/api-core/storage"

	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

var mediaTypes = map[string]string{
	"mp4": "video/mp4", "mov": "video/quicktime", "webm": "video/webm",
	"jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp",
	"avif": "image/avif", "heic": "image/heic", "tiff": "image/tiff", "bmp": "image/bmp",
}

func photoMediaType(format string) string { return mediaTypes[format] }

func supportedFileName(name string) bool {
	format := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	return format == "jpg" || format == "tif" || photoMediaType(format) != ""
}

// inspectMedia keeps the image guard in front of every importer. Only a
// recognized movie container goes on to the bounded local video probe.
func (h *HTTPHandler) inspectMedia(ctx context.Context, r io.Reader) (storage.Inspected, error) {
	inspected, err := h.guard.Inspect(r)
	if err != nil || inspected.Format != "" {
		return inspected, err
	}
	raw := inspected.Bytes
	switch {
	case len(raw) >= 12 && string(raw[4:8]) == "ftyp":
		inspected.Format = "mp4"
		if string(raw[8:12]) == "qt  " {
			inspected.Format = "mov"
		}
	case http.DetectContentType(raw) == "video/webm":
		inspected.Format = "webm"
	default:
		return inspected, nil
	}
	_, info, err := probeMovie(ctx, raw, false)
	inspected.Width, inspected.Height = info.Width, info.Height
	return inspected, err
}

func probeMovie(ctx context.Context, raw []byte, frame bool) ([]byte, video.Info, error) {
	var info video.Info
	tools, err := video.Discover()
	if err != nil {
		return nil, info, err
	}
	f, err := corestorage.CreateTempFile("", "image-tools-clip-*")
	if err != nil {
		return nil, info, err
	}
	defer corestorage.RemoveFile(f.Name())
	if _, err = f.Write(raw); err != nil {
		f.Close()
		return nil, info, err
	}
	if err = f.Close(); err != nil {
		return nil, info, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	info, err = tools.Probe(ctx, f.Name())
	if err != nil || !frame {
		return nil, info, err
	}
	still, _, err := tools.ExtractStills(ctx, f.Name(), video.Stills{TimestampsMS: []int64{0}, TileWidth: max(16, info.Width), TileHeight: max(16, info.Height)}, info)
	return still, info, err
}

func digestOf(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
func originalKey(sha string) string { return "library/" + sha[:2] + "/" + sha }

// Every import route resolves identity from inspected bytes. In-place roots
// are the one exception to copying an original. Their keys are read only.
func (h *HTTPHandler) storeMedia(ctx context.Context, owner string, input AssetInput, media storage.Inspected, timezone, policy, date, linkedSource string) (Asset, bool, error) {
	if err := input.describe(media, timezone, policy, date, linkedSource); err != nil {
		return Asset{}, false, err
	}
	if h.lookup != nil {
		facts, err := h.lookup(ctx, input.SHA256)
		if err != nil {
			return Asset{}, false, err
		}
		if facts != nil {
			input.Facts = facts
		}
	}
	input.Facts = safety.ImportFacts(media.Bytes, input.Facts)
	h.files.Lock()
	defer h.files.Unlock()
	if linkedSource != "" {
		return h.repository.ImportAsset(ctx, owner, input)
	}
	return h.keepOriginal(ctx, owner, input, media.Bytes)
}

func (input *AssetInput) describe(media storage.Inspected, timezone, policy, date, linkedSource string) error {
	if media.Format == "" || media.Width <= 0 || media.Height <= 0 {
		return ErrInvalid
	}
	input.Format = media.Format
	input.MediaType = photoMediaType(media.Format)
	input.SHA256 = digestOf(media.Bytes)
	input.SizeBytes = int64(len(media.Bytes))
	if input.MediaType == "" {
		return ErrInvalid
	}
	input.BlobRef = originalKey(input.SHA256)
	if linkedSource != "" {
		input.BlobRef = "linked/" + linkedSource + "/" + input.SHA256
	}
	meta := extractedPhotoMetadata{BasicJSON: "{}", Orientation: 1}
	if strings.HasPrefix(input.MediaType, "image/") {
		meta = extractPhotoMetadata(media.Bytes, timezone, policy, media.Format)
	}
	var err error
	input.MetadataJSON, err = withCaptureDate(meta.BasicJSON, date, input.SourceModifiedAt)
	if err != nil {
		return err
	}
	input.Orientation = meta.Orientation
	input.Width, input.Height = orientedDimensions(media.Width, media.Height, meta.Orientation)
	return nil
}

// Multiple pictures and tools can own the same hash. The lock covers
// discovery, staging and commit, including recovery after a failed write.
func (h *HTTPHandler) keepOriginal(ctx context.Context, owner string, in AssetInput, raw []byte) (Asset, bool, error) {
	exists, err := h.verifiedFile(ctx, in.BlobRef, in.SHA256)
	if err != nil {
		return Asset{}, false, err
	}
	if exists {
		return h.repository.ImportAsset(ctx, owner, in)
	}
	if err = queueErasure(ctx, h.repository.db, owner, in.SHA256, in.BlobRef); err != nil {
		return Asset{}, false, err
	}
	var a Asset
	var duplicate bool
	if err = h.blobs.Put(ctx, in.BlobRef, bytes.NewReader(raw), in.MediaType); err == nil {
		a, duplicate, err = h.repository.ImportAsset(ctx, owner, in)
	}
	if err != nil {
		err = errors.Join(err, h.finishErasure(context.WithoutCancel(ctx), owner))
	}
	return a, duplicate, err
}

// Treat only a missing key as available. A routing failure or a corrupt
// existing file must not put somebody else's bytes on our rollback list.
func (h *HTTPHandler) verifiedFile(ctx context.Context, key, sha string) (bool, error) {
	src, _, err := h.blobs.Get(ctx, key)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer src.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(src, maxPhotoAssetBytes+1))
	if err != nil {
		return false, err
	}
	if n > maxPhotoAssetBytes || hex.EncodeToString(hash.Sum(nil)) != sha {
		return false, ErrInvalid
	}
	return true, nil
}

func (r *SQLRepository) useFolder(ctx context.Context, owner, library, label string) (SourceFolder, error) {
	folders, err := r.ListSourceFolders(ctx, owner, library)
	if err != nil {
		return SourceFolder{}, err
	}
	for _, folder := range folders {
		if folder.Label == label {
			return folder, nil
		}
	}
	return r.CreateSourceFolder(ctx, owner, library, label, FolderSettings{Recursive: true, PreserveHierarchy: true})
}

// KeepMade is called once, when a draft gains its first completed render. The
// immutable original is independent of retention for the job's cache file.
func (h *HTTPHandler) KeepMade(ctx context.Context, owner, ref, title string) (string, error) {
	src, _, err := h.blobs.Get(ctx, ref)
	if err != nil {
		return "", err
	}
	defer src.Close()
	media, err := h.inspectMedia(ctx, src)
	if err != nil {
		return "", err
	}
	if media.Format == "" {
		return "", ErrInvalid
	}
	libraries, err := h.repository.ListLibraries(ctx, owner)
	if err != nil {
		return "", err
	}
	if len(libraries) == 0 {
		lib, err := h.repository.CreateLibrary(ctx, owner, "Photos", "UTC")
		if err != nil {
			return "", err
		}
		libraries = []Library{lib}
	}
	lib := libraries[0]
	folder, err := h.repository.useFolder(ctx, owner, lib.ID, "Made here")
	if err != nil {
		return "", err
	}
	// A draft title may contain a private prompt. Use a neutral, unique
	// filename. Studio retains authored titles with the document.
	input := AssetInput{LibraryID: lib.ID, SourceFolderID: folder.ID, RelativePath: uuid.NewString() + "." + media.Format,
		Facts: map[string]string{"picture.made": "made", "model.sell": "ask", "source.sell": "ask"}}
	a, _, err := h.storeMedia(ctx, owner, input, media, lib.Timezone, "none", "", "")
	return a.ID, err
}

// ProtectMade runs before the selected revision becomes visible in Photos.
func (h *HTTPHandler) ProtectMade(ctx context.Context, owner, photoID, ref string) error {
	if photoID == "" || h.lookup == nil {
		return nil
	}
	src, _, err := h.blobs.Get(ctx, ref)
	if err != nil {
		return err
	}
	defer src.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, src); err != nil {
		return err
	}
	facts, err := h.lookup(ctx, hex.EncodeToString(hash.Sum(nil)))
	if err != nil || facts == nil {
		return err
	}
	protection := madeRestrictions(facts)
	if len(protection) == 0 {
		return nil
	}
	patch, _ := json.Marshal(protection)
	return requireChange(h.repository.db.ExecContext(ctx, `UPDATE photo_asset SET private=MAX(private,?), facts_json=json_patch(facts_json,?) WHERE id=? AND library_id IN (SELECT id FROM photo_library WHERE owner_key=?)`, requiresPrivate(facts), string(patch), photoID, owner))
}

func madeRestrictions(facts map[string]string) map[string]string {
	protection := map[string]string{}
	if requiresPrivate(facts) {
		protection["picture.private"] = "yes"
	}
	if facts["model.adult"] == "yes" {
		protection["model.adult"] = "yes"
	}
	if facts["picture.sexual"] == "maybe" {
		protection["picture.sexual"] = "maybe"
	}
	return protection
}

// Fetch every owner-visible copy. Privacy and matching a named person are
// cumulative even when duplicates occupy different collections.
func (r *SQLRepository) PhotoFactsByHash(ctx context.Context, owner, sha string) (map[string]string, error) {
	parts, err := libraryRows(ctx, r.read, scanPictureFacts, `SELECT a.facts_json,a.private,`+realPersonSQL+`
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.sha256=? AND l.owner_key=?`, sha, owner)
	if len(parts) == 0 || err != nil {
		return nil, err
	}
	facts := safety.Derive("kept", parts...)
	facts["model.adult"] = "no"
	for _, part := range parts {
		if part.Facts["model.adult"] == "yes" {
			facts["model.adult"] = "yes"
			break
		}
	}
	return facts, nil
}

func scanPictureFacts(row rowScanner) (safety.Part, error) {
	var raw string
	var named, private bool
	if err := row.Scan(&raw, &private, &named); err != nil {
		return safety.Part{}, err
	}
	var facts map[string]string
	if json.Unmarshal([]byte(raw), &facts) != nil || facts == nil {
		return safety.Part{}, ErrInvalid
	}
	if named {
		facts["person.real"] = "yes"
	}
	if private {
		facts["picture.private"] = "yes"
	} else {
		facts["picture.private"] = "no"
	}
	return safety.Part{Kind: "picture", Facts: facts}, nil
}
