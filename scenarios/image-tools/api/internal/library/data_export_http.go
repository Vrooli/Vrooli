package library

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

var photoDataExportTransferSlots = make(chan struct{}, 3)

func (h *HTTPHandler) photoDataImportPreview(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	var input struct {
		Records                []PhotoDataImportRecordInput   `json:"records"`
		FolderMappings         []PhotoDataImportFolderMapping `json:"folder_mappings"`
		Items                  []PhotoDataImportPreviewItem   `json:"items"`
		References             []PhotoDataImportReference     `json:"references"`
		AuthoredValues         []PhotoDataImportAuthoredValue `json:"authored_values"`
		Configuration          *PortableConfiguration         `json:"configuration,omitempty"`
		ApplyDetectionPolicies bool                           `json:"apply_detection_policies,omitempty"`
	}
	request := transferRequest{req: r, w: w}
	if !request.decode(9<<20, &input) {
		writeLibraryError(w, ErrInvalid)
		return
	}
	results, err := h.repository.PreviewPhotoDataImport(r.Context(), owner, libraryID, input.Items)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	relationships, err := h.repository.previewRecords(r.Context(), owner, libraryID, input.Records, input.FolderMappings)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	references, err := h.repository.PreviewPhotoDataImportReferences(r.Context(), owner, libraryID, input.References)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	authoredValues, err := h.repository.PreviewPhotoDataImportAuthoredValues(r.Context(), owner, libraryID, input.AuthoredValues)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	var configuration []PhotoDataImportConfigurationConflict
	if input.Configuration != nil {
		configuration, err = h.repository.PreviewPhotoDataImportConfiguration(r.Context(), owner, libraryID, *input.Configuration, input.ApplyDetectionPolicies)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"destination_observation": "best_effort_during_preview", "local_verification": "client_reported", "apply_supported": false, "relationships": relationships, "items": results, "references": references, "authored_values": authoredValues, "configuration": configuration})
}

func (h *HTTPHandler) registerExports(mux *http.ServeMux, library string, bind func(string, string, int, transferAction)) {
	const exports = "/data-exports"
	const run = exports + "/{id}"
	bind("POST", exports, 201, func(ctx context.Context, q transferRequest) (any, error) {
		run, err := q.repo.CreatePhotoDataExport(ctx, q.owner, q.library)
		return map[string]any{"run": run}, err
	})
	bind("GET", exports, 200, func(ctx context.Context, q transferRequest) (any, error) {
		limit, cursor := q.page()
		runs, next, err := q.repo.ListPhotoDataExports(ctx, q.owner, q.library, limit, cursor)
		return map[string]any{"runs": runs, "next_cursor": next}, err
	})
	bind("GET", run, 200, func(ctx context.Context, q transferRequest) (any, error) {
		run, err := q.repo.GetPhotoDataExport(ctx, q.owner, q.library, q.run)
		return map[string]any{"run": run}, err
	})
	bind("DELETE", run, 200, func(ctx context.Context, q transferRequest) (any, error) {
		err := q.repo.DeletePhotoDataExport(ctx, q.owner, q.library, q.run)
		return map[string]string{"status": "deleted"}, err
	})
	bind("GET", run+"/configuration", 200, func(ctx context.Context, q transferRequest) (any, error) {
		return q.repo.GetPhotoDataExportConfiguration(ctx, q.owner, q.library, q.run)
	})
	bind("GET", run+"/items", 200, func(ctx context.Context, q transferRequest) (any, error) {
		limit, cursor := q.page()
		items, next, err := q.repo.ListPhotoDataExportItems(ctx, q.owner, q.library, q.run, limit, cursor)
		return map[string]any{"items": items, "next_cursor": next}, err
	})
	bind("GET", run+"/records", 200, func(ctx context.Context, q transferRequest) (any, error) {
		limit, cursor := q.page()
		records, next, err := q.repo.ListPhotoDataExportRecords(ctx, q.owner, q.library, q.run, limit, cursor)
		return map[string]any{"records": records, "next_cursor": next}, err
	})
	mux.HandleFunc("GET "+library+run+"/items/{asset}/original", func(w http.ResponseWriter, r *http.Request) {
		h.photoDataExportOriginal(w, r, r.PathValue("library"), r.PathValue("id"), r.PathValue("asset"))
	})
}

func (h *HTTPHandler) photoDataExportOriginal(w http.ResponseWriter, r *http.Request, libraryID, runID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	item, err := h.repository.GetPhotoDataExportItem(r.Context(), owner, libraryID, runID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil || asset.SHA256 != item.ExpectedSHA256 || asset.SizeBytes != item.SizeBytes {
		http.Error(w, "snapshotted original is unavailable or changed", http.StatusConflict)
		return
	}
	if item.SizeBytes <= 0 || item.SizeBytes > maxPhotoAssetBytes {
		http.Error(w, "snapshotted original exceeds the transfer limit", http.StatusRequestEntityTooLarge)
		return
	}
	select {
	case photoDataExportTransferSlots <- struct{}{}:
		defer func() { <-photoDataExportTransferSlots }()
	case <-r.Context().Done():
		return
	}
	reader, storedMediaType, err := h.blobs.Get(r.Context(), asset.BlobRef)
	if err != nil {
		http.Error(w, "snapshotted original is unavailable", http.StatusNotFound)
		return
	}
	defer reader.Close()
	if storedMediaType != "" && !strings.EqualFold(storedMediaType, item.MediaType) {
		http.Error(w, "snapshotted original is unavailable or changed", http.StatusConflict)
		return
	}
	data, err := io.ReadAll(io.LimitReader(reader, item.SizeBytes+1))
	if err != nil || int64(len(data)) != item.SizeBytes {
		http.Error(w, "snapshotted original is unavailable or changed", http.StatusConflict)
		return
	}
	digest, err := hex.DecodeString(item.ExpectedSHA256)
	if err != nil || len(digest) != sha256.Size {
		http.Error(w, "snapshotted digest is invalid", http.StatusConflict)
		return
	}
	actual := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(actual[:]), item.ExpectedSHA256) {
		http.Error(w, "snapshotted original is unavailable or changed", http.StatusConflict)
		return
	}
	contentType := item.MediaType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(item.SizeBytes, 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": assetID}))
	w.Header().Set("ETag", `"sha256-`+strings.ToLower(item.ExpectedSHA256)+`"`)
	w.Header().Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(digest))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
