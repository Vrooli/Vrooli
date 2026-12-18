package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
)

const (
	photoThumbnailSize        = 320
	photoThumbnailVersion     = "v1"
	photoThumbnailMaxBytes    = 1 << 20
	photoThumbnailJPEGQuality = 82
)

// Decode one original at a time: a large allowed photo can expand to hundreds
// of megabytes of pixels even though the generated derivative is small.
var photoThumbnailDecodeSlots = make(chan struct{}, 1)

func photoThumbnailKey(sha256Hex string) string {
	return fmt.Sprintf("out/photo-thumbnails/%s/%s.jpg", photoThumbnailVersion, sha256Hex)
}

func (h *HTTPHandler) assetThumbnail(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	key := photoThumbnailKey(asset.SHA256)
	if data, ok := h.readPhotoThumbnail(r.Context(), key); ok {
		writePhotoThumbnail(w, r, data)
		return
	}
	repo, ok := h.repository.(ThumbnailIndexRepository)
	if !ok || h.thumbnailSubmitter == nil {
		http.Error(w, "photo thumbnail processing unavailable", http.StatusServiceUnavailable)
		return
	}
	run, err := repo.CreateThumbnailIndexRun(r.Context(), owner, libraryID, asset.ID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if run.Status == "completed_with_failures" || run.Status == "failed" {
		http.Error(w, "photo thumbnail unavailable", http.StatusUnprocessableEntity)
		return
	}
	run, err = h.ensureThumbnailIndexSubmitted(r.Context(), repo, run)
	if err != nil {
		http.Error(w, "photo thumbnail queued for retry", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Retry-After", "2")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "pending", "run": run})
}

func (h *HTTPHandler) readPhotoThumbnail(ctx context.Context, key string) ([]byte, bool) {
	reader, mimeType, err := h.blobs.Get(ctx, key)
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	if mimeType != "image/jpeg" {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(reader, photoThumbnailMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > photoThumbnailMaxBytes || !validPhotoThumbnail(data) {
		return nil, false
	}
	return data, true
}

func validPhotoThumbnail(data []byte) bool {
	decoded, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	bounds := decoded.Bounds()
	return bounds.Dx() > 0 && bounds.Dy() > 0 && bounds.Dx() <= photoThumbnailSize && bounds.Dy() <= photoThumbnailSize
}

func writePhotoThumbnail(w http.ResponseWriter, r *http.Request, data []byte) {
	digest := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(digest[:]) + `"`
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	w.Header().Set("Cache-Control", "private, no-cache, must-revalidate")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if photoThumbnailETagMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func photoThumbnailETagMatches(values []string, current string) bool {
	current = strings.TrimPrefix(current, "W/")
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || strings.TrimPrefix(candidate, "W/") == current {
				return true
			}
		}
	}
	return false
}
