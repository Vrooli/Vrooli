package library

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

func (h *HTTPHandler) photoDataImportRunRoute(w http.ResponseWriter, r *http.Request, libraryID string, parts []string) {
	if len(parts) == 4 && parts[1] == "assets" && parts[3] == "link" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		owner, ok := h.owner(w, r, WriteCapability)
		if !ok {
			return
		}
		sequence, err := strconv.Atoi(parts[2])
		if err != nil || sequence < 1 {
			writeLibraryError(w, ErrInvalid)
			return
		}
		var input PhotoDataImportAssetLinkRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || !validImportRunLease(input.LeaseToken) || !validDataImportFingerprint(input.PackageFingerprint) {
			writeLibraryError(w, ErrInvalid)
			return
		}
		var trailing any
		if decoder.Decode(&trailing) != io.EOF {
			writeLibraryError(w, ErrInvalid)
			return
		}
		item, err := h.repository.LinkExistingPhotoDataImportAsset(r.Context(), owner, libraryID, parts[0], sequence, input)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"item": item})
		return
	}
	if len(parts) == 2 && parts[1] == "assets" {
		switch r.Method {
		case http.MethodGet:
			owner, ok := h.owner(w, r, ReadCapability)
			if !ok {
				return
			}
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			after, parseErr := strconv.Atoi(r.URL.Query().Get("after_sequence"))
			if parseErr != nil && r.URL.Query().Get("after_sequence") != "" || after < 0 {
				writeLibraryError(w, ErrInvalidCursor)
				return
			}
			items, err := h.repository.ListPhotoDataImportAssets(r.Context(), owner, libraryID, parts[0], limit, after)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"items": items})
			return
		case http.MethodPost:
			owner, ok := h.owner(w, r, WriteCapability)
			if !ok {
				return
			}
			var input PhotoDataImportAssetManifestBatch
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || !validImportRunLease(input.LeaseToken) || !validDataImportFingerprint(input.PackageFingerprint) || len(input.Items) == 0 || len(input.Items) > maxPhotoDataImportRecordsPerBatch {
				writeLibraryError(w, ErrInvalid)
				return
			}
			var trailing any
			if decoder.Decode(&trailing) != io.EOF {
				writeLibraryError(w, ErrInvalid)
				return
			}
			items, err := h.repository.RegisterPhotoDataImportAssets(r.Context(), owner, libraryID, parts[0], input)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"items": items})
			return
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
	}
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			owner, ok := h.owner(w, r, ReadCapability)
			if !ok {
				return
			}
			limit := 50
			if raw := r.URL.Query().Get("limit"); raw != "" {
				parsed, err := strconv.Atoi(raw)
				if err != nil || parsed < 1 || parsed > maxPageSize {
					writeLibraryError(w, ErrInvalid)
					return
				}
				limit = parsed
			}
			runs, next, err := h.repository.ListPhotoDataImportRuns(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "next_cursor": next})
			return
		case http.MethodPost:
			owner, ok := h.owner(w, r, WriteCapability)
			if !ok {
				return
			}
			var input PhotoDataImportRunCreateRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || !photoDataImportRunCreateValid(input) {
				writeLibraryError(w, ErrInvalid)
				return
			}
			var trailing any
			if decoder.Decode(&trailing) != io.EOF {
				writeLibraryError(w, ErrInvalid)
				return
			}
			lease, err := h.repository.CreatePhotoDataImportRun(r.Context(), owner, libraryID, input)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, lease)
			return
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
	}
	if len(parts) == 2 && parts[1] == "records" && r.Method == http.MethodGet {
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		limit := 200
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > maxPageSize {
				writeLibraryError(w, ErrInvalid)
				return
			}
			limit = parsed
		}
		after, err := strconv.Atoi(r.URL.Query().Get("after_sequence"))
		if err != nil && r.URL.Query().Get("after_sequence") != "" || after < 0 {
			writeLibraryError(w, ErrInvalidCursor)
			return
		}
		items, err := h.repository.ListPhotoDataImportRecords(r.Context(), owner, libraryID, parts[0], limit, after)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	if len(parts) == 1 && r.Method == http.MethodGet {
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		run, err := h.repository.GetPhotoDataImportRun(r.Context(), owner, libraryID, parts[0])
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"run": run})
		return
	}
	if len(parts) == 2 {
		owner, ok := h.owner(w, r, WriteCapability)
		if !ok {
			return
		}
		switch parts[1] {
		case "cancel":
			if r.Method != http.MethodPost {
				break
			}
			if err := h.repository.CancelPhotoDataImportRun(r.Context(), owner, libraryID, parts[0]); err != nil {
				writeLibraryError(w, err)
				return
			}
			run, err := h.repository.GetPhotoDataImportRun(r.Context(), owner, libraryID, parts[0])
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"run": run})
			return
		case "resume":
			if r.Method != http.MethodPost {
				break
			}
			lease, err := h.repository.ResumePhotoDataImportRun(r.Context(), owner, libraryID, parts[0])
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, lease)
			return
		case "records":
			if r.Method != http.MethodPost {
				break
			}
			var input PhotoDataImportRecordBatch
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || !validImportRunLease(input.LeaseToken) || !validDataImportFingerprint(input.PackageFingerprint) || len(input.Records) == 0 || len(input.Records) > maxPhotoDataImportRecordsPerBatch {
				writeLibraryError(w, ErrInvalid)
				return
			}
			var trailing any
			if decoder.Decode(&trailing) != io.EOF {
				writeLibraryError(w, ErrInvalid)
				return
			}
			results, err := h.repository.ApplyPhotoDataImportRecords(r.Context(), owner, libraryID, parts[0], input)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"results": results})
			return
		case "finish":
			if r.Method != http.MethodPost {
				break
			}
			var input ImportRunLeaseRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || !validImportRunLease(input.LeaseToken) {
				writeLibraryError(w, ErrInvalid)
				return
			}
			var trailing any
			if decoder.Decode(&trailing) != io.EOF {
				writeLibraryError(w, ErrInvalid)
				return
			}
			if err := h.repository.FinishPhotoDataImportRun(r.Context(), owner, libraryID, parts[0], input.LeaseToken); err != nil {
				writeLibraryError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	w.Header().Set("Allow", "GET, POST")
	http.NotFound(w, r)
}

func photoDataImportRunCreateValid(input PhotoDataImportRunCreateRequest) bool {
	if input.FormatVersion != 2 || input.ExpectedAssetCount < 0 || input.ExpectedAssetCount > maxPhotoDataImportRecordCount || input.ExpectedRecordCount < 0 || input.ExpectedRecordCount > maxPhotoDataImportRecordCount || input.DestinationFolderID == "" || (input.ReviewConflictPolicy != "preserve" && input.ReviewConflictPolicy != "replace") || (input.OverrideConflictPolicy != "preserve" && input.OverrideConflictPolicy != "replace") || !validPhotoDataImportFolderMappings(input.FolderMappings) {
		return false
	}
	return len(input.PackageFingerprint) == 64
}
