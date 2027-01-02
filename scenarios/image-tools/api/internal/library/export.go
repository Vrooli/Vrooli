package library

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	corestorage "github.com/vrooli/api-core/storage"
)

const (
	maxPhotoExportBytes     = 128 << 20
	maxPhotoExportIndexSize = 8 << 20
	maxPhotoExportLocations = 5000
)

type photoExportAsset struct {
	blobRef             string
	ID                  string               `json:"id"`
	ArchivePath         string               `json:"archive_path"`
	SidecarPath         string               `json:"sidecar_path"`
	SHA256              string               `json:"sha256"`
	MediaKind           string               `json:"media_kind"`
	MediaType           string               `json:"media_type"`
	Format              string               `json:"format"`
	Width               int                  `json:"width"`
	Height              int                  `json:"height"`
	Orientation         int                  `json:"orientation"`
	SizeBytes           int64                `json:"size_bytes"`
	RelativePath        string               `json:"relative_path"`
	LocationCount       int                  `json:"location_count"`
	MetadataJSON        json.RawMessage      `json:"metadata,omitempty"`
	CaptureTimeUTC      string               `json:"capture_time_utc,omitempty"`
	ImportedAt          time.Time            `json:"imported_at"`
	Locations           []AssetLocation      `json:"locations"`
	Tags                []Tag                `json:"tags"`
	Review              AssetReview          `json:"review"`
	Categories          []CategorySuggestion `json:"category_suggestions"`
	CategoryOverride    CategoryOverride     `json:"category_override"`
	EffectiveCategories []string             `json:"effective_categories"`
	Subjects            []Subject            `json:"subjects"`
	Faces               []FaceDetection      `json:"faces"`
	PetDetections       []PetDetection       `json:"pet_detections"`
}

type photoExportManifest struct {
	FormatVersion int                `json:"format_version"`
	LibraryID     string             `json:"library_id"`
	LibraryName   string             `json:"library_name"`
	Timezone      string             `json:"timezone"`
	ExportedAt    time.Time          `json:"exported_at"`
	AssetCount    int                `json:"asset_count"`
	Assets        []photoExportAsset `json:"assets"`
}

var errExportLimit = errors.New("photo selection exceeds the export limit")

func (h *HTTPHandler) exportAssets(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if !singleCatalogValue(json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)), &input) || validateBatchAssetIDs(owner, libraryID, input.AssetIDs) != nil {
		writeLibraryError(w, ErrInvalid)
		return
	}
	ctx := r.Context()
	manifest, err := withLibraryTx(ctx, h.repository, owner, libraryID, func(tx *sql.Tx) (photoExportManifest, error) {
		return NewSQLRepository(tx).selectionManifest(ctx, owner, libraryID, input.AssetIDs)
	})
	if err == nil {
		err = h.downloadSelection(ctx, w, owner, manifest)
	}
	if errors.Is(err, errExportLimit) {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		writeLibraryError(w, err)
	}
}

// Read metadata and the exact original references on a single snapshot.
// Release SQLite before opening files or waiting for a slow client.
func (r *SQLRepository) selectionManifest(ctx context.Context, owner, lib string, ids []string) (photoExportManifest, error) {
	library, err := r.GetLibrary(ctx, owner, lib)
	if err != nil {
		return photoExportManifest{}, err
	}
	m := photoExportManifest{FormatVersion: 1, LibraryID: lib, LibraryName: library.Name, Timezone: library.Timezone, ExportedAt: time.Now().UTC(), AssetCount: len(ids)}
	var size int64
	locations := 0
	for _, id := range ids {
		a, err := r.GetAsset(ctx, owner, lib, id)
		if err != nil {
			return m, err
		}
		if a.SizeBytes < 1 || a.SizeBytes > maxPhotoExportBytes-size || a.LocationCount > maxPhotoExportLocations-locations {
			return m, errExportLimit
		}
		record, err := r.exportRecord(ctx, owner, a)
		if err != nil {
			return m, err
		}
		size += a.SizeBytes
		locations += len(record.Locations)
		m.Assets = append(m.Assets, record)
	}
	return m, nil
}

func (r *SQLRepository) exportRecord(ctx context.Context, owner string, asset Asset) (photoExportAsset, error) {
	var record photoExportAsset
	if !safeExportName(asset.ID) {
		return record, ErrInvalid
	}
	filename := path.Base(strings.ReplaceAll(asset.RelativePath, "\\", "/"))
	if !safeExportName(filename) {
		filename = asset.ID + ".original"
	}
	record = photoExportAsset{
		ID: asset.ID, blobRef: asset.BlobRef, ArchivePath: "photos/" + asset.ID + "/" + filename, SidecarPath: "metadata/" + asset.ID + ".json", SHA256: asset.SHA256,
		MediaKind: asset.MediaKind, MediaType: asset.MediaType, Format: asset.Format,
		Width: asset.Width, Height: asset.Height, Orientation: asset.Orientation, SizeBytes: asset.SizeBytes,
		RelativePath: asset.RelativePath, LocationCount: asset.LocationCount,
		MetadataJSON: json.RawMessage(asset.MetadataJSON), CaptureTimeUTC: asset.CaptureTimeUTC, ImportedAt: asset.ImportedAt,
	}
	lib, id := asset.LibraryID, asset.ID
	var err error
	record.Locations, err = r.exportLocations(ctx, owner, lib, id)
	if err != nil {
		return record, err
	}
	record.Tags, err = r.ListAssetTags(ctx, owner, lib, id)
	if err != nil {
		return record, err
	}
	record.Review, err = r.GetAssetReview(ctx, owner, lib, id)
	if err != nil {
		return record, err
	}
	record.Subjects, err = r.ListAssetSubjects(ctx, owner, lib, id)
	if err != nil {
		return record, err
	}
	record.Faces, err = r.ListFaceDetections(ctx, owner, lib, id)
	if err != nil {
		return record, err
	}
	record.PetDetections, err = r.ListPetDetections(ctx, owner, lib, id)
	if err != nil {
		return record, err
	}
	err = record.addCategories(ctx, r, owner, lib)
	return record, err
}

func safeExportName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\:\x00")
}

func (r *SQLRepository) exportLocations(ctx context.Context, owner, lib, id string) ([]AssetLocation, error) {
	locations := []AssetLocation{}
	cursor := ""
	for {
		page, next, err := r.ListAssetLocations(ctx, owner, lib, id, maxPageSize, cursor)
		if err != nil {
			return nil, err
		}
		locations = append(locations, page...)
		if next == "" {
			return locations, nil
		}
		cursor = next
	}
}

func (a *photoExportAsset) addCategories(ctx context.Context, r *SQLRepository, owner, lib string) error {
	var err error
	a.Categories, err = r.ListCategorySuggestions(ctx, owner, lib, a.ID)
	if err != nil {
		return err
	}
	a.CategoryOverride, err = r.GetCategoryOverride(ctx, owner, lib, a.ID)
	if err != nil {
		return err
	}
	if a.CategoryOverride.OverrideSet {
		a.EffectiveCategories = a.CategoryOverride.Categories
		return nil
	}
	a.EffectiveCategories = []string{}
	for _, s := range a.Categories {
		if s.ReviewState != "rejected" {
			a.EffectiveCategories = append(a.EffectiveCategories, s.Category)
		}
	}
	return nil
}

// A selected export is bounded. Verify the entire ZIP in private scratch
// space before sending success or auditing an accepted download.
func (h *HTTPHandler) downloadSelection(ctx context.Context, w http.ResponseWriter, owner string, m photoExportManifest) error {
	spool, err := corestorage.CreateScratchFile("image-tools-export-")
	if err != nil {
		return err
	}
	defer spool.Close()
	if err := m.write(ctx, h, zip.NewWriter(spool)); err != nil {
		return err
	}
	length, err := spool.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if err := h.repository.RecordExportRequest(ctx, owner, m.LibraryID, m.AssetCount); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Content-Disposition", `attachment; filename="photo-export-`+m.ExportedAt.Format("20060102T150405Z")+`.zip"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if n, err := io.Copy(w, io.NewSectionReader(spool, 0, length)); err != nil || n != length {
		panic(http.ErrAbortHandler)
	}
	return nil
}

func (m photoExportManifest) write(ctx context.Context, h *HTTPHandler, archive *zip.Writer) error {
	index, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if len(index) > maxPhotoExportIndexSize {
		return errExportLimit
	}
	if err = writeExportEntry(archive, "manifest.json", index, zip.Deflate); err != nil {
		return err
	}
	for _, a := range m.Assets {
		if err = a.writeOriginal(ctx, h, archive); err != nil {
			return err
		}
		metadata, err := json.MarshalIndent(a, "", "  ")
		if err != nil {
			return err
		}
		if err = writeExportEntry(archive, a.SidecarPath, metadata, zip.Deflate); err != nil {
			return err
		}
	}
	return archive.Close()
}

func (a photoExportAsset) writeOriginal(ctx context.Context, h *HTTPHandler, archive *zip.Writer) error {
	src, _, err := h.blobs.Get(ctx, a.blobRef)
	if err != nil {
		return ErrNotFound
	}
	defer src.Close()
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: a.ArchivePath, Method: zip.Store})
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(entry, hash), io.LimitReader(src, a.SizeBytes+1))
	if err != nil {
		return err
	}
	if n != a.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != a.SHA256 {
		return ErrNotFound
	}
	return nil
}

func writeExportEntry(archive *zip.Writer, name string, data []byte, method uint16) error {
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method})
	if err != nil {
		return fmt.Errorf("photo export: create %s: %w", name, err)
	}
	if _, err := entry.Write(data); err != nil {
		return fmt.Errorf("photo export: write %s: %w", name, err)
	}
	return nil
}
