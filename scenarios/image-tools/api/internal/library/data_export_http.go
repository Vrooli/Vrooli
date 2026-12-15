package library

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

var photoDataExportTransferSlots = make(chan struct{}, 3)

func (h *HTTPHandler) photoDataImportPreview(w http.ResponseWriter, r *http.Request, libraryID string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	var input struct {
		Items                  []PhotoDataImportPreviewItem   `json:"items"`
		References             []PhotoDataImportReference     `json:"references"`
		AuthoredValues         []PhotoDataImportAuthoredValue `json:"authored_values"`
		Configuration          *PortableConfiguration         `json:"configuration,omitempty"`
		ApplyDetectionPolicies bool                           `json:"apply_detection_policies,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 9<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || len(input.Items) > 200 || len(input.References) > 200 || len(input.AuthoredValues) > 200 {
		writeLibraryError(w, ErrInvalid)
		return
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		writeLibraryError(w, ErrInvalid)
		return
	}
	for i := range input.Items {
		item := &input.Items[i]
		digest, err := hex.DecodeString(item.SHA256)
		validLocalStatus := item.LocalStatus == "verified" || item.LocalStatus == "missing" || item.LocalStatus == "unavailable" || item.LocalStatus == "size_conflict" || item.LocalStatus == "digest_conflict" || item.LocalStatus == "duplicate"
		if err != nil || len(digest) != sha256.Size || item.SHA256 != strings.ToLower(item.SHA256) || item.AssetKey != "sha256:"+item.SHA256 || item.SizeBytes <= 0 || item.SizeBytes > maxPhotoAssetBytes || !validLocalStatus {
			writeLibraryError(w, ErrInvalid)
			return
		}
	}
	results, err := h.repository.PreviewPhotoDataImport(r.Context(), owner, libraryID, input.Items)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	for i := range results {
		if seenTwice(input.Items, results[i].ExpectedSHA256) {
			results[i].Outcome = "duplicate_package"
			results[i].DestinationID = ""
		}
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
	writeJSON(w, http.StatusOK, map[string]any{"destination_observation": "best_effort_during_preview", "local_verification": "client_reported", "apply_supported": false, "items": results, "references": references, "authored_values": authoredValues, "configuration": configuration})
}

func seenTwice(items []PhotoDataImportPreviewItem, digest string) bool {
	count := 0
	for _, item := range items {
		if item.SHA256 == digest {
			count++
			if count > 1 {
				return true
			}
		}
	}
	return false
}

func (h *HTTPHandler) photoDataExportRoute(w http.ResponseWriter, r *http.Request, libraryID string, parts []string) {
	switch {
	case len(parts) == 0:
		switch r.Method {
		case http.MethodPost:
			owner, ok := h.owner(w, r, WriteCapability)
			if !ok {
				return
			}
			run, err := h.repository.CreatePhotoDataExport(r.Context(), owner, libraryID)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"run": run})
		case http.MethodGet:
			owner, ok := h.owner(w, r, ReadCapability)
			if !ok {
				return
			}
			limit, valid := boundedPageLimit(r)
			if !valid {
				writeLibraryError(w, ErrInvalid)
				return
			}
			runs, next, err := h.repository.ListPhotoDataExports(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "next_cursor": next})
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	case len(parts) == 1:
		switch r.Method {
		case http.MethodGet:
			owner, ok := h.owner(w, r, ReadCapability)
			if !ok {
				return
			}
			run, err := h.repository.GetPhotoDataExport(r.Context(), owner, libraryID, parts[0])
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"run": run})
		case http.MethodDelete:
			owner, ok := h.owner(w, r, WriteCapability)
			if !ok {
				return
			}
			// Deletion removes only the saved inventory and audit metadata. It
			// never deletes original photo blobs or catalog assets.
			if err := h.repository.DeletePhotoDataExport(r.Context(), owner, libraryID, parts[0]); err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
		default:
			w.Header().Set("Allow", "GET, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	case len(parts) == 2 && parts[1] == "configuration" && r.Method == http.MethodGet:
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		configuration, err := h.repository.GetPhotoDataExportConfiguration(r.Context(), owner, libraryID, parts[0])
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, configuration)
	case len(parts) == 2 && parts[1] == "items" && r.Method == http.MethodGet:
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		limit, valid := boundedPageLimit(r)
		if !valid {
			writeLibraryError(w, ErrInvalid)
			return
		}
		items, next, err := h.repository.ListPhotoDataExportItems(r.Context(), owner, libraryID, parts[0], limit, r.URL.Query().Get("cursor"))
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
	case len(parts) == 2 && parts[1] == "records" && r.Method == http.MethodGet:
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		limit, valid := boundedPageLimit(r)
		if !valid {
			writeLibraryError(w, ErrInvalid)
			return
		}
		records, next, err := h.repository.ListPhotoDataExportRecords(r.Context(), owner, libraryID, parts[0], limit, r.URL.Query().Get("cursor"))
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"records": records, "next_cursor": next})
	case len(parts) == 4 && parts[1] == "items" && parts[3] == "original" && r.Method == http.MethodGet:
		h.photoDataExportOriginal(w, r, libraryID, parts[0], parts[2])
	default:
		http.NotFound(w, r)
	}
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

func boundedPageLimit(r *http.Request) (int, bool) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, false
		}
		limit = parsed
	}
	return limit, limit >= 1 && limit <= maxPageSize
}
