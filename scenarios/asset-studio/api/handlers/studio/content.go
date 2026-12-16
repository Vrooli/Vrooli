package studio

import (
	"bytes"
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
	asset := h.studio.Assets[id]
	h.mu.Unlock()
	if asset == nil || asset.Status == "" {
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
	w.Header().Set("Cache-Control", "private, max-age=60")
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
		http.ServeContent(w, r, id, st.ModTime(), f)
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
	http.ServeContent(w, r, id, time.Time{}, bytes.NewReader(data))
}
