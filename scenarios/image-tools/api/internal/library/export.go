package library

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	maxPhotoExportBytes     = 128 << 20
	maxPhotoExportIndexSize = 8 << 20
	maxPhotoExportLocations = 5000
)

type photoExportAsset struct {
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

func (h *HTTPHandler) exportAssets(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid photo export request", http.StatusBadRequest)
		return
	}
	if err := validateBatchAssetIDs(owner, libraryID, input.AssetIDs); err != nil {
		writeLibraryError(w, err)
		return
	}
	library, err := h.repository.GetLibrary(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}

	manifest := photoExportManifest{
		FormatVersion: 1,
		LibraryID:     libraryID,
		LibraryName:   library.Name,
		Timezone:      library.Timezone,
		ExportedAt:    time.Now().UTC(),
		Assets:        make([]photoExportAsset, 0, len(input.AssetIDs)),
	}
	var totalBytes int64
	totalLocations := 0
	blobRefs := make([]string, 0, len(input.AssetIDs))
	for _, assetID := range input.AssetIDs {
		asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		blobRefs = append(blobRefs, asset.BlobRef)
		totalBytes += asset.SizeBytes
		if totalBytes > maxPhotoExportBytes {
			http.Error(w, "photo export exceeds the 128 MiB limit", http.StatusRequestEntityTooLarge)
			return
		}
		filename := path.Base(strings.ReplaceAll(asset.RelativePath, "\\", "/"))
		if filename == "." || filename == "/" || filename == "" {
			filename = asset.ID + "." + asset.Format
		}
		record := photoExportAsset{
			ID: asset.ID, ArchivePath: "photos/" + asset.ID + "/" + filename,
			SidecarPath: "metadata/" + asset.ID + ".json", SHA256: asset.SHA256,
			MediaKind: asset.MediaKind, MediaType: asset.MediaType, Format: asset.Format,
			Width: asset.Width, Height: asset.Height, Orientation: asset.Orientation, SizeBytes: asset.SizeBytes,
			RelativePath: asset.RelativePath, LocationCount: asset.LocationCount,
			MetadataJSON: json.RawMessage(asset.MetadataJSON), CaptureTimeUTC: asset.CaptureTimeUTC, ImportedAt: asset.ImportedAt,
		}
		record.Locations = make([]AssetLocation, 0, min(asset.LocationCount, maxPageSize))
		cursor := ""
		for {
			page, next, err := h.repository.ListAssetLocations(r.Context(), owner, libraryID, asset.ID, maxPageSize, cursor)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			record.Locations = append(record.Locations, page...)
			totalLocations += len(page)
			if totalLocations > maxPhotoExportLocations {
				http.Error(w, "photo export has too many source locations", http.StatusRequestEntityTooLarge)
				return
			}
			if next == "" {
				break
			}
			cursor = next
		}
		record.Tags, err = h.repository.ListAssetTags(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		record.Review, err = h.repository.GetAssetReview(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		record.Categories, err = h.repository.ListCategorySuggestions(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		record.CategoryOverride, err = h.repository.GetCategoryOverride(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		if record.CategoryOverride.OverrideSet {
			record.EffectiveCategories = record.CategoryOverride.Categories
		} else {
			record.EffectiveCategories = make([]string, 0, len(record.Categories))
			for _, suggestion := range record.Categories {
				if suggestion.ReviewState != "rejected" {
					record.EffectiveCategories = append(record.EffectiveCategories, suggestion.Category)
				}
			}
		}
		record.Subjects, err = h.repository.ListAssetSubjects(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		record.Faces, err = h.repository.ListFaceDetections(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		record.PetDetections, err = h.repository.ListPetDetections(r.Context(), owner, libraryID, asset.ID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		manifest.Assets = append(manifest.Assets, record)
	}
	manifest.AssetCount = len(manifest.Assets)
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		http.Error(w, "could not build photo export manifest", http.StatusInternalServerError)
		return
	}
	if len(manifestJSON) > maxPhotoExportIndexSize {
		http.Error(w, "photo export manifest exceeds the 8 MiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	for _, blobRef := range blobRefs {
		reader, _, err := h.blobs.Get(r.Context(), blobRef)
		if err != nil {
			http.Error(w, "one or more photo originals are unavailable", http.StatusNotFound)
			return
		}
		_ = reader.Close()
	}
	// The archive streams directly to the response, so completion cannot be
	// committed atomically with its bytes. Record the accepted export request
	// before streaming, rather than claiming that the client received it.
	if err := h.repository.RecordExportRequest(r.Context(), owner, libraryID, len(manifest.Assets)); err != nil {
		writeLibraryError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="photo-export-`+time.Now().UTC().Format("20060102T150405Z")+`.zip"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	archive := zip.NewWriter(w)
	if err := writeExportEntry(archive, "manifest.json", manifestJSON, zip.Deflate); err != nil {
		return
	}
	for _, record := range manifest.Assets {
		asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, record.ID)
		if err != nil {
			_ = archive.Close()
			return
		}
		reader, _, err := h.blobs.Get(r.Context(), asset.BlobRef)
		if err != nil {
			_ = archive.Close()
			return
		}
		header := &zip.FileHeader{Name: record.ArchivePath, Method: zip.Store}
		entry, err := archive.CreateHeader(header)
		if err == nil {
			_, err = io.CopyN(entry, reader, record.SizeBytes)
		}
		_ = reader.Close()
		if err != nil {
			_ = archive.Close()
			return
		}
		sidecar, err := json.MarshalIndent(record, "", "  ")
		if err != nil || writeExportEntry(archive, record.SidecarPath, sidecar, zip.Deflate) != nil {
			_ = archive.Close()
			return
		}
	}
	_ = archive.Close()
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
