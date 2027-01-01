package studio

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

type localBlobLocator interface {
	LocalPath(key string) (string, error)
}

// AssetContent streams asset bytes to browser media elements and other local
// consumers with HTTP Range support. It is a browser-surface REST edge, not a
// metadata reference RPC: Asset Studio still never returns bytes over Connect.
// Both in-review and released assets can be previewed by the local operator;
// discarded assets are refused because they are no longer part of the canon.
func (h *connectHandler) AssetContent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	h.mu.Lock()
	stored := h.studio.Assets[id]
	if stored == nil {
		h.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	asset := *stored
	h.mu.Unlock()
	if asset.Status == "" {
		http.NotFound(w, r)
		return
	}
	if asset.Status == "discarded" {
		http.Error(w, "asset was discarded", http.StatusNotFound)
		return
	}
	if h.blobs == nil {
		http.Error(w, "asset blob store is unavailable", http.StatusServiceUnavailable)
		return
	}
	contentType := strings.TrimSpace(asset.MediaType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A transfer specifies both pins. An incomplete pin must never degrade
	// to the editor preview, which may include unreleased candidates.
	query := r.URL.Query()
	preview := query.Has("preview_sha256")
	transfer := query.Has("release_version") || query.Has("content_sha256")
	// Unreleased generated candidates may first acquire a digest through
	// GetAssetCandidate. The preview must prove it again from these bytes.
	expected := asset.ContentSHA256
	if preview && expected == "" {
		expected = query.Get("preview_sha256")
	}
	if preview && (transfer || len(query["preview_sha256"]) != 1 || len(expected) != 64 || query.Get("preview_sha256") != expected) {
		http.Error(w, "current preview digest required", http.StatusPreconditionFailed)
		return
	}
	if transfer && (asset.Status != "released" || asset.ReleaseVersion == "" || asset.RightsRef == "" || asset.ContentSHA256 == "" ||
		len(query["release_version"]) != 1 || len(query["content_sha256"]) != 1 ||
		query.Get("release_version") != asset.ReleaseVersion || query.Get("content_sha256") != asset.ContentSHA256) {
		http.Error(w, "current release pins required", http.StatusPreconditionFailed)
		return
	}
	serve := func(modified time.Time, source io.ReadSeeker) {
		if transfer || preview {
			hash := sha256.New()
			n, err := io.Copy(hash, source)
			if err != nil || n <= 0 || (asset.ByteLength > 0 && n != asset.ByteLength) || fmt.Sprintf("%x", hash.Sum(nil)) != expected {
				http.Error(w, "asset content changed", http.StatusPreconditionFailed)
				return
			}
			if _, err := source.Seek(0, io.SeekStart); err != nil {
				http.Error(w, "asset bytes unavailable", http.StatusServiceUnavailable)
				return
			}
			h.mu.Lock()
			current := h.studio.Assets[id]
			valid := current != nil && current.Status != "discarded" && current.BlobKey == asset.BlobKey && current.ContentSHA256 == asset.ContentSHA256 && (preview || (current.Status == "released" && current.ReleaseVersion == asset.ReleaseVersion))
			h.mu.Unlock()
			if !valid {
				http.Error(w, "asset changed during transfer", http.StatusPreconditionFailed)
				return
			}
			w.Header().Set("ETag", `"`+expected+`"`)
		}
		http.ServeContent(w, r, id, modified, source)
	}
	if locator, ok := h.blobs.(localBlobLocator); ok {
		path, err := locator.LocalPath(asset.BlobKey)
		if err != nil {
			http.Error(w, "stored bytes are unavailable", http.StatusNotFound)
			return
		}
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, "stored bytes are unavailable", http.StatusNotFound)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.Error(w, "stored bytes are unavailable", http.StatusNotFound)
			return
		}
		serve(st.ModTime(), f)
		return
	}
	reader, mime, err := h.blobs.Get(r.Context(), asset.BlobKey)
	if err != nil {
		http.Error(w, "stored bytes are unavailable", http.StatusNotFound)
		return
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		http.Error(w, "stored bytes could not be read", http.StatusInternalServerError)
		return
	}
	if strings.TrimSpace(mime) != "" && strings.TrimSpace(asset.MediaType) == "" {
		w.Header().Set("Content-Type", mime)
	}
	serve(time.Time{}, bytes.NewReader(data))
}
