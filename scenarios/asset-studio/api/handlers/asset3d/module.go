// Package asset3d serves the read/streaming surface for Asset Studio's durable
// 3D asset library. Mutations are performed by tools/asset-3d/library.py.
package asset3d

import (
	"errors"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"asset-studio/internal/asset3d"
	"asset-studio/internal/module"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/filerouting"
)

type handler struct{ store *asset3d.Store }

func Module(roots *filerouting.RoutedRoots) module.Module {
	h := &handler{store: asset3d.NewStore(roots)}
	return module.Module{Name: "asset3d", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/asset-3d", h.catalog).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/asset-3d/assets/{id}", h.asset).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/asset-3d/assets/{id}/preview", h.preview).Methods(http.MethodGet, http.MethodHead)
		r.HandleFunc("/api/v1/asset-3d/assets/{id}/file/{path:.*}", h.file).Methods(http.MethodGet, http.MethodHead)
	}}
}

func writeJSON(w http.ResponseWriter, raw []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

func writeErr(w http.ResponseWriter, err error) {
	if errors.Is(err, asset3d.ErrNotFound) {
		http.Error(w, "3D asset library record not found", http.StatusNotFound)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func (h *handler) catalog(w http.ResponseWriter, r *http.Request) {
	raw, err := h.store.Catalog(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, raw)
}

func (h *handler) asset(w http.ResponseWriter, r *http.Request) {
	raw, err := h.store.Asset(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, raw)
}

func serve(w http.ResponseWriter, r *http.Request, data []byte, path string) {
	mimeType := mime.TypeByExtension(filepath.Ext(path))
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=60")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

func (h *handler) file(w http.ResponseWriter, r *http.Request) {
	rel := mux.Vars(r)["path"]
	data, err := h.store.AssetFile(r.Context(), mux.Vars(r)["id"], rel)
	if err != nil {
		writeErr(w, err)
		return
	}
	serve(w, r, data, rel)
}

func (h *handler) preview(w http.ResponseWriter, r *http.Request) {
	data, err := h.store.AssetFile(r.Context(), mux.Vars(r)["id"], "mesh/preview.png")
	if err != nil {
		writeErr(w, err)
		return
	}
	serve(w, r, data, "preview.png")
}
