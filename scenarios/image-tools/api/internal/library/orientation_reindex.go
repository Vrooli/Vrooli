package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

type orientationReindexRequest struct {
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor"`
}

func (h *HTTPHandler) reindexUnknownOrientations(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var request orientationReindexRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&request); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if request.Limit < 0 || len(request.Cursor) > 2048 {
		http.Error(w, ErrInvalid.Error(), http.StatusBadRequest)
		return
	}
	if request.Limit == 0 {
		request.Limit = 50
	}
	if request.Limit > 200 {
		request.Limit = 200
	}
	assets, next, err := h.repository.ListUnknownOrientationAssets(r.Context(), owner, libraryID, request.Limit, request.Cursor)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	updated, failed := 0, 0
	for _, asset := range assets {
		if err := r.Context().Err(); err != nil {
			http.Error(w, "request canceled", http.StatusRequestTimeout)
			return
		}
		reader, _, err := h.blobs.Get(r.Context(), asset.BlobRef)
		if err != nil {
			failed++
			continue
		}
		inspected, inspectErr := h.guard.Inspect(reader)
		_ = reader.Close()
		if inspectErr != nil || inspected.Format == "" || inspected.Width <= 0 || inspected.Height <= 0 {
			failed++
			continue
		}
		digest := sha256.Sum256(inspected.Bytes)
		if !strings.EqualFold(hex.EncodeToString(digest[:]), asset.SHA256) {
			failed++
			continue
		}
		metadata := extractPhotoMetadata(inspected.Bytes, "UTC", "none", inspected.Format)
		width, height := orientedDimensions(inspected.Width, inspected.Height, metadata.Orientation)
		changed, updateErr := h.repository.UpdateUnknownAssetOrientation(r.Context(), owner, libraryID, asset.ID, asset.SHA256, width, height, metadata.Orientation)
		if updateErr != nil {
			failed++
			continue
		}
		if changed {
			updated++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"processed": len(assets), "updated": updated, "failed": failed, "next_cursor": next,
	})
}
