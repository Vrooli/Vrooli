package library

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"
)

func (h *HTTPHandler) exportConfiguration(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	config, err := h.repository.ExportConfiguration(r.Context(), owner, libraryID)
	if errors.Is(err, ErrConfigurationExportLimit) {
		http.Error(w, "configuration export exceeds its item or 8 MiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	if errors.Is(err, ErrConfigurationExportInconsistent) {
		http.Error(w, "saved views reference missing subjects", http.StatusConflict)
		return
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="image-tools-photo-configuration.json"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(encoded)
}

func (h *HTTPHandler) importConfiguration(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, (8<<20)+(64<<10)))
	decoder.DisallowUnknownFields()
	var input PortableConfigurationImportRequest
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid configuration import document", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "configuration import must contain one JSON document", http.StatusBadRequest)
		return
	}
	config, err := normalizePortableConfiguration(input.Configuration)
	if err != nil {
		http.Error(w, "unsupported or invalid configuration document", http.StatusBadRequest)
		return
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if len(canonical) > 8<<20 {
		http.Error(w, "configuration import exceeds the 8 MiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	jobIDs, err := h.repository.ImportConfiguration(r.Context(), owner, libraryID, config, input.ApplyDetectionPolicies)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	cancellationFailures := h.cancelPetJobs(r.Context(), owner, libraryID, jobIDs)
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "merged", "folders": len(config.Folders), "tags": len(config.Tags), "albums": len(config.Albums), "subjects": len(config.Subjects), "saved_views": len(config.SavedViews),
		"detection_policies_applied": input.ApplyDetectionPolicies, "pet_job_cancellation_failures": cancellationFailures,
	})
}

func (h *HTTPHandler) libraries(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := h.repository.ListLibraries(r.Context(), owner)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		if guest(r.Context()) {
			for i := range items {
				items[i].Name = "Photos"
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"libraries": items})
	case http.MethodPost:
		var input struct {
			Name     string `json:"name"`
			Timezone string `json:"timezone"`
		}
		owner, ok = h.catalogWrite(w, r, &input, 16<<10, "invalid library request")
		if !ok {
			return
		}
		item, err := h.repository.CreateLibrary(r.Context(), owner, input.Name, input.Timezone)
		catalogResult(w, http.StatusCreated, item, err)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) updateLibrary(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		Name                  string `json:"name"`
		Timezone              string `json:"timezone"`
		DefaultMetadataPolicy string `json:"default_metadata_policy"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid photo library request")
	if !ok {
		return
	}
	item, err := h.repository.UpdateLibrary(r.Context(), owner, libraryID, input.Name, input.Timezone, input.DefaultMetadataPolicy)
	catalogResult(w, http.StatusOK, item, err)
}

func (h *HTTPHandler) createFolder(w http.ResponseWriter, r *http.Request, libraryID string) {
	h.saveFolder(w, r, libraryID, "")
}

func (h *HTTPHandler) updateSourceFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	h.saveFolder(w, r, libraryID, folderID)
}

func (h *HTTPHandler) saveFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	var input struct {
		Label    string         `json:"label"`
		Settings FolderSettings `json:"settings"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 32<<10, "invalid source folder request")
	if !ok {
		return
	}
	if utf8.RuneCountInString(input.Label) > maxFolderLabel {
		http.Error(w, "invalid source folder request", http.StatusBadRequest)
		return
	}
	if folderID == "" {
		item, err := h.repository.CreateSourceFolder(r.Context(), owner, libraryID, input.Label, input.Settings)
		catalogResult(w, http.StatusCreated, item, err)
		return
	}
	item, err := h.repository.UpdateSourceFolder(r.Context(), owner, libraryID, folderID, input.Label, input.Settings)
	catalogResult(w, http.StatusOK, item, err)
}

func (h *HTTPHandler) listFolders(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	var folders []SourceFolder
	var err error
	if r.URL.Query().Get("state") == "removed" {
		folders, err = h.repository.ListRemovedSourceFolders(r.Context(), owner, libraryID)
	} else if r.URL.Query().Get("state") != "" && r.URL.Query().Get("state") != "active" {
		http.Error(w, "invalid source folder state", http.StatusBadRequest)
		return
	} else {
		folders, err = h.repository.ListSourceFolders(r.Context(), owner, libraryID)
	}
	catalogResult(w, http.StatusOK, map[string]any{"folders": folders}, err)
}

func (h *HTTPHandler) removeSourceFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	catalogResult(w, http.StatusNoContent, nil, h.repository.RemoveSourceFolder(r.Context(), owner, libraryID, folderID))
}

func (h *HTTPHandler) restoreSourceFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	catalogResult(w, http.StatusNoContent, nil, h.repository.RestoreSourceFolder(r.Context(), owner, libraryID, folderID))
}

func (h *HTTPHandler) listSavedSearches(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListSavedSearches(r.Context(), owner, libraryID)
	catalogResult(w, http.StatusOK, map[string]any{"saved_searches": items}, err)
}

func (h *HTTPHandler) createSavedSearch(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		Label             string                `json:"label"`
		Query             string                `json:"query"`
		Sort              string                `json:"sort"`
		SubjectID         string                `json:"subject_id"`
		ReviewFilters     AssetReviewFilter     `json:"review_filters"`
		StructuralFilters StructuralAssetFilter `json:"structural_filters"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid saved search")
	if !ok {
		return
	}
	if utf8.RuneCountInString(input.Label) > 64 || utf8.RuneCountInString(input.Query) > maxSearchQueryRunes {
		http.Error(w, "invalid saved search", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateSavedSearch(r.Context(), owner, libraryID, input.Label, input.Query, input.Sort, input.SubjectID, input.ReviewFilters, input.StructuralFilters)
	catalogResult(w, http.StatusCreated, item, err)
}

func (h *HTTPHandler) deleteSavedSearch(w http.ResponseWriter, r *http.Request, libraryID, savedSearchID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	catalogResult(w, http.StatusNoContent, nil, h.repository.DeleteSavedSearch(r.Context(), owner, libraryID, savedSearchID))
}

func (h *HTTPHandler) listAlbums(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListAlbums(r.Context(), owner, libraryID)
	catalogResult(w, http.StatusOK, map[string]any{"albums": items}, err)
}

func (h *HTTPHandler) createAlbum(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		Label string `json:"label"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid photo album")
	if !ok {
		return
	}
	if utf8.RuneCountInString(input.Label) > 64 {
		http.Error(w, "invalid photo album", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateAlbum(r.Context(), owner, libraryID, input.Label)
	catalogResult(w, http.StatusCreated, item, err)
}

func (h *HTTPHandler) deleteAlbum(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	catalogResult(w, http.StatusNoContent, nil, h.repository.DeleteAlbum(r.Context(), owner, libraryID, albumID))
}

func (h *HTTPHandler) listAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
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
	limit, ok := catalogPageSize(r)
	if !ok {
		http.Error(w, "invalid album page size", http.StatusBadRequest)
		return
	}
	assets, nextCursor, err := h.repository.ListAlbumAssetsSorted(r.Context(), owner, libraryID, albumID, r.URL.Query().Get("q"), r.URL.Query().Get("sort"), reviewFilter, structural, viewState, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	h.attachPreviews(r, assets)
	writeJSON(w, http.StatusOK, map[string]any{"assets": assets, "next_cursor": nextCursor})
}

func (h *HTTPHandler) updateAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string, remove bool) {
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 32<<10, "invalid photo album membership request")
	if !ok {
		return
	}
	if len(input.AssetIDs) == 0 || len(input.AssetIDs) > maxBatchAssetCount {
		http.Error(w, "invalid photo album membership request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.updateAlbumAssets(r.Context(), owner, libraryID, albumID, input.AssetIDs, remove)
	key := "added_count"
	if remove {
		key = "removed_count"
	}
	catalogResult(w, http.StatusOK, map[string]int{key: count}, err)
}

func (h *HTTPHandler) addAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	h.updateAlbumAssets(w, r, libraryID, albumID, false)
}

func (h *HTTPHandler) removeAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	h.updateAlbumAssets(w, r, libraryID, albumID, true)
}

func (h *HTTPHandler) cancelPetJobs(ctx context.Context, owner, libraryID string, jobIDs []string) int {
	cancellationFailures := 0
	for _, jobID := range jobIDs {
		if h.jobCanceler == nil || h.jobCanceler.Cancel(ctx, jobID) != nil {
			cancellationFailures++
			continue
		}
		if err := h.repository.ClearPetDetectionJob(ctx, owner, libraryID, jobID); err != nil && !errors.Is(err, ErrNotFound) {
			cancellationFailures++
		}
	}
	return cancellationFailures
}
