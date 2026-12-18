package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type metadataReindexCreateRequest struct {
	Policy string `json:"policy"`
}
type metadataReindexPageRequest struct {
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor"`
}

func (h *HTTPHandler) metadataReindexCollection(w http.ResponseWriter, r *http.Request, libraryID string) {
	repo := h.repository
	if r.Method == http.MethodPost {
		owner, ok := h.owner(w, r, WriteCapability)
		if !ok {
			return
		}
		var req metadataReindexCreateRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req) != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		run, err := repo.CreateMetadataReindex(r.Context(), owner, libraryID, strings.TrimSpace(req.Policy))
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"run": run})
		return
	}
	if r.Method == http.MethodGet {
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 {
				writeLibraryError(w, ErrInvalid)
				return
			}
			limit = v
			if limit > 200 {
				limit = 200
			}
		}
		runs, next, err := repo.ListMetadataReindexes(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "next_cursor": next})
		return
	}
	w.Header().Set("Allow", "GET, POST")
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func (h *HTTPHandler) metadataReindexRun(w http.ResponseWriter, r *http.Request, libraryID, runID, action string) {
	repo := h.repository
	if action == "" && r.Method == http.MethodGet {
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		run, err := repo.GetMetadataReindex(r.Context(), owner, libraryID, runID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"run": run})
		return
	}
	if action == "items" && r.Method == http.MethodGet {
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 {
				writeLibraryError(w, ErrInvalid)
				return
			}
			limit = v
			if limit > 200 {
				limit = 200
			}
		}
		items, next, err := repo.ListMetadataReindexItems(r.Context(), owner, libraryID, runID, limit, r.URL.Query().Get("cursor"), r.URL.Query().Get("state"))
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	switch action {
	case "cancel":
		if err := repo.CancelMetadataReindex(r.Context(), owner, libraryID, runID); err != nil {
			writeLibraryError(w, err)
			return
		}
		run, err := repo.GetMetadataReindex(r.Context(), owner, libraryID, runID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"run": run})
		return
	case "retry":
		if err := repo.RetryMetadataReindexFailures(r.Context(), owner, libraryID, runID); err != nil {
			writeLibraryError(w, err)
			return
		}
		run, err := repo.GetMetadataReindex(r.Context(), owner, libraryID, runID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"run": run})
		return
	case "process":
		var req metadataReindexPageRequest
		if r.Body != nil {
			if decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); decodeErr != nil && decodeErr != io.EOF {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
		}
		if req.Limit < 0 || len(req.Cursor) > 2048 {
			writeLibraryError(w, ErrInvalid)
			return
		}
		if req.Limit == 0 {
			req.Limit = 50
		}
		if req.Limit > 200 {
			req.Limit = 200
		}
		items, next, err := repo.ClaimMetadataReindexPage(r.Context(), owner, libraryID, runID, req.Limit, req.Cursor)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		processed, failed := 0, 0
		finishFailure := func(item MetadataReindexClaim, failureCode string) bool {
			if finishErr := repo.FinishMetadataReindexItem(r.Context(), item, false, "", failureCode); finishErr != nil {
				writeLibraryError(w, finishErr)
				return false
			}
			processed++
			failed++
			return true
		}
		for _, item := range items {
			if r.Context().Err() != nil {
				break
			}
			if item.BlobRef == "" {
				if !finishFailure(item, "asset_missing") {
					return
				}
				continue
			}
			reader, _, getErr := h.blobs.Get(r.Context(), item.BlobRef)
			if getErr != nil {
				if !finishFailure(item, "blob_unavailable") {
					return
				}
				continue
			}
			inspected, inspectErr := h.guard.Inspect(reader)
			_ = reader.Close()
			if inspectErr != nil || inspected.Format == "" || inspected.Width <= 0 || inspected.Height <= 0 {
				if !finishFailure(item, "invalid_image") {
					return
				}
				continue
			}
			sum := sha256.Sum256(inspected.Bytes)
			if !strings.EqualFold(hex.EncodeToString(sum[:]), item.ExpectedSHA256) {
				if !finishFailure(item, "digest_mismatch") {
					return
				}
				continue
			}
			metadata := extractPhotoMetadata(inspected.Bytes, item.Timezone, item.Policy, inspected.Format)
			if err = repo.FinishMetadataReindexItem(r.Context(), item, true, metadata.BasicJSON, ""); err != nil {
				writeLibraryError(w, err)
				return
			}
			processed++
		}
		run, err := repo.GetMetadataReindex(r.Context(), owner, libraryID, runID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"run": run, "processed": processed, "failed": failed, "next_cursor": next})
		return
	default:
		http.NotFound(w, r)
	}
}
