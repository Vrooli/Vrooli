// Package posters mounts the read surface for Graphics Studio's poster library.
// Mutations are owned by the poster_library CLI over the scenario's declared
// storage; this module serves the catalog, version/showcase manifests and
// content-addressed bytes so the UI and consumers never copy files from a
// temporary folder.
package posters

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"graphics-studio/internal/module"
	internal "graphics-studio/internal/posters"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/filerouting"
)

type handler struct{ store *internal.Store }

func Module(roots *filerouting.RoutedRoots) module.Module {
	h := &handler{store: internal.NewStore(roots)}
	return module.Module{Name: "posters", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/posters", h.catalog).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/posters/works/{id}", h.work).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/posters/versions/{id}", h.version).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/posters/versions/{id}/asset", h.versionFile("png")).Methods(http.MethodGet, http.MethodHead)
		r.HandleFunc("/api/v1/posters/versions/{id}/html", h.versionFile("html")).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/posters/showcases/{id}", h.showcase).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/posters/showcases/{id}/sheet", h.showcaseFile("sheet")).Methods(http.MethodGet, http.MethodHead)
		r.HandleFunc("/api/v1/posters/showcases/{id}/html", h.showcaseFile("html")).Methods(http.MethodGet)
	}}
}

func writeJSON(w http.ResponseWriter, raw []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

func writeLibraryError(w http.ResponseWriter, err error) {
	if errors.Is(err, internal.ErrNotFound) {
		http.Error(w, "poster library record not found", http.StatusNotFound)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func (h *handler) catalog(w http.ResponseWriter, r *http.Request) {
	raw, err := h.store.Catalog(r.Context())
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, raw)
}

func (h *handler) work(w http.ResponseWriter, r *http.Request) {
	raw, err := h.store.Work(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, raw)
}

func (h *handler) version(w http.ResponseWriter, r *http.Request) {
	raw, err := h.store.Version(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, raw)
}

func (h *handler) showcase(w http.ResponseWriter, r *http.Request) {
	raw, err := h.store.Showcase(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, raw)
}

func serveFile(w http.ResponseWriter, r *http.Request, data []byte, mimeType string) {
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

func (h *handler) versionFile(key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, mimeType, err := h.store.VersionFile(r.Context(), mux.Vars(r)["id"], key)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		serveFile(w, r, data, mimeType)
	}
}

func (h *handler) showcaseFile(key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, mimeType, err := h.store.ShowcaseFile(r.Context(), mux.Vars(r)["id"], key)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		serveFile(w, r, data, mimeType)
	}
}
