package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"

	"image-tools/internal/storage"
	"image/jpeg"
	"net/http"
	"strings"

	"github.com/disintegration/imaging"
)

const (
	photoThumbnailSize        = 320
	photoThumbnailVersion     = "v2"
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
	asset, err := h.repository.previewSource(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	key := photoThumbnailKey(asset.SHA256)
	if data, ok := readPhotoThumbnailFromStore(r.Context(), h.blobs, key, photoThumbnailMaxBytes); ok {
		writePhotoThumbnail(w, r, data)
		return
	}
	data, err := h.thumbnail(r.Context(), asset)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		slog.Warn("photo preview failed", "asset", asset.ID, "error", err)
		http.Error(w, "preview unavailable", http.StatusUnprocessableEntity)
		return
	}
	writePhotoThumbnail(w, r, data)
}

func (h *HTTPHandler) thumbnail(ctx context.Context, asset Asset) ([]byte, error) {
	key := photoThumbnailKey(asset.SHA256)
	select {
	case photoThumbnailDecodeSlots <- struct{}{}:
		defer func() { <-photoThumbnailDecodeSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if existing, ok := readPhotoThumbnailFromStore(ctx, h.blobs, key, photoThumbnailMaxBytes); ok {
		return existing, nil
	}
	raw, err := h.originalBytes(ctx, asset)
	if err != nil {
		return nil, err
	}
	if asset.MediaKind == "video" {
		raw, _, err = probeMovie(ctx, raw, true)
		if err != nil {
			return nil, err
		}
	}
	data, err := previewJPEG(raw, photoThumbnailSize)
	if err != nil {
		return nil, err
	}
	return h.cacheThumbnail(ctx, asset, key, data)
}

func (h *HTTPHandler) cacheThumbnail(ctx context.Context, asset Asset, key string, data []byte) ([]byte, error) {
	tiny, tinyErr := tinyPreview(data)
	h.files.Lock()
	defer h.files.Unlock()
	// A slow decode may complete after the user emptied the trash.
	if err := h.repository.confirmPreviewSource(ctx, asset); err != nil {
		return nil, err
	}
	// A tiny first paint accompanies the next indexed page. A failed
	// derivative must never prevent a successful full preview from showing.
	if tinyErr == nil {
		if err := h.blobs.Put(ctx, tinyKey(asset.SHA256), bytes.NewReader(tiny), "image/jpeg"); err != nil && ctx.Err() == nil {
			slog.Warn("small preview unavailable", "asset", asset.ID, "error", err)
		}
	}
	if err := h.blobs.Put(ctx, key, bytes.NewReader(data), "image/jpeg"); err != nil {
		return nil, err
	}
	return data, nil
}

func (h *HTTPHandler) originalBytes(ctx context.Context, asset Asset) ([]byte, error) {
	src, _, err := h.blobs.Get(ctx, asset.BlobRef)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	inspected, err := h.guard.Inspect(src)
	if err != nil {
		return nil, err
	}
	if digestOf(inspected.Bytes) != asset.SHA256 {
		return nil, fmt.Errorf("original changed")
	}
	return inspected.Bytes, nil
}

func previewJPEG(raw []byte, size int) ([]byte, error) {
	image, err := imaging.Decode(bytes.NewReader(raw), imaging.AutoOrientation(true))
	if err != nil {
		return nil, err
	}
	small := imaging.Fit(image, size, size, imaging.Lanczos)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, small, &jpeg.Options{Quality: photoThumbnailJPEGQuality}); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

func readPhotoThumbnailFromStore(ctx context.Context, blobs *storage.Store, key string, limit int) ([]byte, bool) {
	reader, mimeType, err := blobs.Get(ctx, key)
	if err != nil || mimeType != "image/jpeg" {
		if reader != nil {
			_ = reader.Close()
		}
		return nil, false
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil || len(data) == 0 || len(data) > limit || !validPhotoThumbnail(data) {
		return nil, false
	}
	return data, true
}

func validPhotoThumbnail(data []byte) bool {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > photoThumbnailSize || cfg.Height > photoThumbnailSize {
		return false
	}
	// The encoder always terminates the stream with EOI. Check for a
	// truncated entry without decoding every warm thumbnail on every scroll.
	return cfg.Width > 0 && cfg.Height > 0 && bytes.HasSuffix(data, []byte{0xff, 0xd9})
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

func tinyKey(sha string) string {
	return "out/photo-thumbnails/" + photoThumbnailVersion + "/tiny/" + sha + ".jpg"
}

func tinyPreview(raw []byte) ([]byte, error) {
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	thumb := imaging.Fit(img, 24, 24, imaging.Box)
	var data bytes.Buffer
	if err = jpeg.Encode(&data, thumb, &jpeg.Options{Quality: 48}); err != nil {
		return nil, err
	}
	if data.Len() > 1024 {
		return nil, ErrInvalid
	}
	return data.Bytes(), nil
}

// A page never waits for the original to be decoded. Requests for the larger
// derivative are still authorized separately, including on cache hits.
func (h *HTTPHandler) attachPreviews(r *http.Request, items []Asset) {
	if r.URL.Query().Get("preview") != "true" || guest(r.Context()) || h.blobs == nil {
		return
	}
	for i := range items {
		a := &items[i]
		if !a.inlinePreviewAllowed() {
			continue
		}
		if raw, ok := readPhotoThumbnailFromStore(r.Context(), h.blobs, tinyKey(a.SHA256), 1024); ok {
			a.Preview = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
		}
	}
}

func (a *Asset) inlinePreviewAllowed() bool {
	return !a.Private && !a.Cover && a.LifecycleState == "active" && a.ResultRef == "" && !strings.HasPrefix(a.BlobRef, "linked/") && validFileDigest(a.SHA256)
}
