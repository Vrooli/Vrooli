package library

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	imageStorage "image-tools/internal/storage"
)

func (h *HTTPHandler) assets(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	reviewFilter, ok := parseAssetReviewFilter(w, r)
	if !ok {
		return
	}
	viewState, ok := parseAssetViewState(w, r)
	if !ok {
		return
	}
	structural, ok := parseStructuralAssetFilter(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(search) > maxSearchQueryRunes {
		http.Error(w, "photo search query is too long", http.StatusBadRequest)
		return
	}
	items, next, err := h.repository.SearchAssetsSorted(r.Context(), owner, libraryID, search, r.URL.Query().Get("sort"), reviewFilter, structural, viewState, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	h.attachPreviews(r, items)
	writeJSON(w, http.StatusOK, map[string]any{"assets": items, "next_cursor": next})
}

func parseAssetReviewFilter(w http.ResponseWriter, r *http.Request) (AssetReviewFilter, bool) {
	filter := AssetReviewFilter{ReviewState: strings.TrimSpace(r.URL.Query().Get("review_state"))}
	if value, exists := r.URL.Query()["favorite"]; exists {
		if len(value) != 1 {
			http.Error(w, "invalid favorite filter", http.StatusBadRequest)
			return AssetReviewFilter{}, false
		}
		favorite, err := strconv.ParseBool(value[0])
		if err != nil {
			http.Error(w, "invalid favorite filter", http.StatusBadRequest)
			return AssetReviewFilter{}, false
		}
		filter.Favorite = &favorite
	}
	if value := r.URL.Query().Get("min_rating"); value != "" {
		minRating, err := strconv.Atoi(value)
		if err != nil || minRating < 1 {
			http.Error(w, "invalid minimum rating filter", http.StatusBadRequest)
			return AssetReviewFilter{}, false
		}
		filter.MinRating = minRating
	}
	if validateAssetReviewFilter(filter) != nil {
		http.Error(w, "invalid review state filter", http.StatusBadRequest)
		return AssetReviewFilter{}, false
	}
	return filter, true
}

func parseStructuralAssetFilter(w http.ResponseWriter, r *http.Request) (StructuralAssetFilter, bool) {
	query := r.URL.Query()
	filter := StructuralAssetFilter{
		Format: query.Get("format"), MediaType: query.Get("media_type"), OrientationState: query.Get("orientation_state"),
		AlbumID: query.Get("album_id"), SubjectID: query.Get("subject_id"), MediaKind: query.Get("media_kind"),
	}
	for key, target := range map[string]*int{
		"year": &filter.Year, "month": &filter.Month,
		"min_width": &filter.MinWidth, "max_width": &filter.MaxWidth,
		"min_height": &filter.MinHeight, "max_height": &filter.MaxHeight,
	} {
		values, exists := query[key]
		if !exists {
			continue
		}
		if len(values) != 1 {
			http.Error(w, "invalid structural image filter", http.StatusBadRequest)
			return StructuralAssetFilter{}, false
		}
		parsed, err := strconv.Atoi(values[0])
		if err != nil {
			http.Error(w, "invalid structural image filter", http.StatusBadRequest)
			return StructuralAssetFilter{}, false
		}
		*target = parsed
	}
	for _, key := range []string{"format", "media_type", "orientation_state"} {
		if values, exists := query[key]; exists && len(values) != 1 {
			http.Error(w, "invalid structural image filter", http.StatusBadRequest)
			return StructuralAssetFilter{}, false
		}
	}
	filter, err := normalizeStructuralAssetFilter(filter)
	if err != nil {
		http.Error(w, "invalid structural image filter", http.StatusBadRequest)
		return StructuralAssetFilter{}, false
	}
	return filter, true
}

func parseAssetViewState(w http.ResponseWriter, r *http.Request) (string, bool) {
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if state == "" {
		return "active", true
	}
	if state != "active" && state != "trash" && state != "private" {
		http.Error(w, "invalid photo lifecycle state", http.StatusBadRequest)
		return "", false
	}
	return state, true
}

func (h *HTTPHandler) importFile(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, imageStorage.DefaultMaxBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, "invalid or oversized photo upload", http.StatusRequestEntityTooLarge)
		return
	}
	defer r.MultipartForm.RemoveAll()
	in, err := h.repository.parseUpload(r, owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "photo file is required", http.StatusBadRequest)
		return
	}
	defer file.Close()
	media, err := h.inspectMedia(r.Context(), file)
	if !in.accepts(w, media, err) {
		return
	}
	asset, duplicate, err := h.storeMedia(r.Context(), owner, in.AssetInput, media, in.timezone, in.settings.MetadataPolicy, r.FormValue("capture_time_utc"), "")
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	status := http.StatusCreated
	if duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"asset": asset, "duplicate": duplicate})
}

type photoUpload struct {
	AssetInput
	checkpoint *PhotoDataImportAsset
	settings   FolderSettings
	timezone   string
}

// Parsing never changes an existing checkpoint. The import transaction
// verifies its lease, byte identity and folder policy before advancing it.
func (repo *SQLRepository) parseUpload(r *http.Request, owner, lib string) (photoUpload, error) {
	form := func(key string) string { return strings.TrimSpace(r.FormValue(key)) }
	token := form("lease_token")
	seq, _ := strconv.Atoi(form("asset_sequence"))
	u := photoUpload{AssetInput: AssetInput{
		LibraryID: lib, SourceFolderID: r.FormValue("source_folder_id"), RelativePath: r.FormValue("relative_path"), Album: r.FormValue("album"),
		ImportRunID: form("import_run_id"), ImportRunToken: token, DataImportRunID: form("data_import_run_id"), DataImportRunToken: token,
		DataImportFingerprint: form("package_fingerprint"), DataImportAssetSequence: seq, DataImportAssetKey: form("asset_key"),
	}}
	if raw := form("source_modified_at"); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return u, ErrInvalid
		}
		u.SourceModifiedAt = t
	}
	if u.DataImportRunID != "" {
		if err := u.bindPackage(r.Context(), repo, owner); err != nil {
			return u, err
		}
	}
	var err error
	u.RelativePath, err = NormalizeRelativePath(u.RelativePath)
	if err != nil {
		return u, ErrInvalid
	}
	u.settings, err = u.folderSettings(r.Context(), repo, owner)
	if err != nil {
		return u, err
	}
	if u.settings.MetadataPolicy == "basic" || u.settings.MetadataPolicy == "descriptive" {
		library, err := repo.GetLibrary(r.Context(), owner, lib)
		if err != nil {
			return u, err
		}
		u.timezone = library.Timezone
	}
	return u, nil
}

func (u *photoUpload) bindPackage(ctx context.Context, repo *SQLRepository, owner string) error {
	if u.ImportRunID != "" || u.DataImportAssetSequence < 1 || !validDataImportFingerprint(u.DataImportFingerprint) || !validDataImportAssetKey(u.DataImportAssetKey) {
		return ErrInvalid
	}
	run, err := repo.GetPhotoDataImportRun(ctx, owner, u.LibraryID, u.DataImportRunID)
	if err != nil {
		return err
	}
	if run.PackageFingerprint != u.DataImportFingerprint || run.DestinationFolderID == "" {
		return ErrInvalid
	}
	asset, err := repo.GetPhotoDataImportAssetForUpload(ctx, owner, u.LibraryID, u.DataImportRunID, u.DataImportAssetSequence, u.DataImportRunToken, u.DataImportFingerprint, u.DataImportAssetKey)
	if err != nil {
		return err
	}
	u.checkpoint = &asset
	u.SourceFolderID = run.DestinationFolderID
	u.RelativePath = photoDataImportRelativePath(asset.SHA256, asset.Format)
	return nil
}

func (u photoUpload) folderSettings(ctx context.Context, repo *SQLRepository, owner string) (FolderSettings, error) {
	if u.ImportRunID == "" {
		folder, err := repo.GetSourceFolder(ctx, owner, u.LibraryID, u.SourceFolderID)
		return folder.Settings, err
	}
	if !validImportRunLease(u.ImportRunToken) {
		return FolderSettings{}, ErrInvalid
	}
	return u.leasedSettings(ctx, repo.db, owner, folderTimestamp(time.Now()))
}

func (u photoUpload) accepts(w http.ResponseWriter, media imageStorage.Inspected, err error) bool {
	const invalid = http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, imageStorage.ErrTooLarge):
		http.Error(w, "photo exceeds the 64 MiB encoded upload limit", http.StatusRequestEntityTooLarge)
	case errors.Is(err, imageStorage.ErrTooManyPixels):
		http.Error(w, "photo dimensions exceed the library pixel limit", invalid)
	case err != nil:
		http.Error(w, "unsupported or invalid image", invalid)
	case media.Format == "":
		http.Error(w, "image format is not supported by the library", http.StatusUnsupportedMediaType)
	case !u.settings.acceptsFormat(media.Format):
		http.Error(w, "media format is excluded by this source folder's settings", invalid)
	case media.Width <= 0 || media.Height <= 0:
		http.Error(w, "invalid image dimensions", invalid)
	default:
		return matchesPackage(w, u.checkpoint, media)
	}
	return false
}

func matchesPackage(w http.ResponseWriter, a *PhotoDataImportAsset, media imageStorage.Inspected) bool {
	if a == nil {
		return true
	}
	if media.Format != a.Format || int64(len(media.Bytes)) != a.SizeBytes {
		http.Error(w, "uploaded package asset does not match its registered format and size", http.StatusUnprocessableEntity)
		return false
	}
	if a.AssetKey != "sha256:"+a.SHA256 || digestOf(media.Bytes) != a.SHA256 {
		http.Error(w, "uploaded package asset does not match its registered SHA-256", http.StatusUnprocessableEntity)
		return false
	}
	return true
}

func (h *HTTPHandler) assetContent(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if guest(r.Context()) {
		h.guestPreview(w, r, asset)
		return
	}
	reader, mimeType, err := h.blobs.Get(r.Context(), asset.BlobRef)
	if err != nil {
		if strings.HasPrefix(asset.BlobRef, "linked/") {
			http.Error(w, "The linked original changed or is unavailable. Reconnect the folder or restore a copy.", http.StatusGone)
			return
		}
		http.NotFound(w, r)
		return
	}
	defer reader.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.FormatInt(asset.SizeBytes, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if seeker, ok := reader.(io.ReadSeeker); ok {
		http.ServeContent(w, r, asset.ID+"."+asset.Format, asset.ImportedAt, seeker)
		return
	}
	if _, err := io.Copy(w, reader); err != nil {
		return
	}
}

// Guest responses contain rendered pixels only. Never send the file's
// embedded metadata, source name or motion track.
func (h *HTTPHandler) guestPreview(w http.ResponseWriter, r *http.Request, asset Asset) {
	if asset.MediaKind == "video" {
		h.assetThumbnail(w, r, asset.LibraryID, asset.ID)
		return
	}
	raw, err := h.originalBytes(r.Context(), asset)
	if err == nil {
		raw, err = previewJPEG(raw, 2048)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writePhotoThumbnail(w, r, raw)
}

func (h *HTTPHandler) listAssetLocations(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid asset location page size", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	locations, nextCursor, err := h.repository.ListAssetLocations(r.Context(), owner, libraryID, assetID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locations, "next_cursor": nextCursor})
}

func (h *HTTPHandler) importedAssetStateEvidence(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, truncated, err := h.repository.ListImportedAssetStateEvidence(r.Context(), owner, libraryID, assetID, 100)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"evidence": items, "truncated": truncated})
}
