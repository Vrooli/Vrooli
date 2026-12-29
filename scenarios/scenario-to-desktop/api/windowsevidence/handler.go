package windowsevidence

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gorilla/mux"
	shared "github.com/vrooli/api-core/windowsevidence"

	"scenario-to-desktop-api/captures"
	httputil "scenario-to-desktop-api/shared/http"
)

const maxPackUploadBytes = shared.MaxPackBytes

// Handler exposes the local controller-side Windows lifecycle pack import
// route beside the capture API. It stores bytes only through captures.Service;
// listing/querying imported evidence reuses the existing evidence and capture
// APIs instead of adding a second read surface.
type Handler struct {
	importer *Importer
}

// NewHandler creates a handler backed by the existing capture owner.
func NewHandler(service *captures.Service) *Handler {
	return &Handler{importer: NewImporter(service)}
}

// RegisterRoutes registers the local Windows lifecycle evidence import route.
func (h *Handler) RegisterRoutes(r *mux.Router) {
	r = r.NewRoute().Subrouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
			next.ServeHTTP(w, req)
		})
	})
	r.HandleFunc("/api/v1/windows-evidence/import", h.importPack).Methods(http.MethodPost)
}

func (h *Handler) importPack(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.importer == nil {
		httputil.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "windows evidence importer is unavailable"})
		return
	}
	// The scenario API has no per-route authorization for local domain routes.
	// This upload writes private files, so admit only a direct loopback caller
	// on the controller and refuse proxied/remote requests.
	if !isLocalControllerRequest(r) {
		httputil.WriteJSON(w, http.StatusForbidden, map[string]string{"error": "windows evidence import is available only from the local controller"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPackUploadBytes)
	parseErr := r.ParseMultipartForm(8 << 20)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if parseErr != nil {
		status := http.StatusBadRequest
		if strings.Contains(strings.ToLower(parseErr.Error()), "too large") {
			status = http.StatusRequestEntityTooLarge
		}
		httputil.WriteJSON(w, status, map[string]string{"error": "evidence pack upload must be multipart form data with a file field"})
		return
	}
	scenario := strings.TrimSpace(r.FormValue("scenario"))
	if scenario == "" {
		scenario = strings.TrimSpace(r.URL.Query().Get("scenario"))
	}
	if !shared.ValidScenario(scenario) {
		httputil.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "a lowercase scenario identifier is required"})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		httputil.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "multipart file field is required"})
		return
	}
	defer file.Close()

	workDir, err := os.MkdirTemp("", "windows-evidence-upload-*")
	if err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create upload workspace"})
		return
	}
	defer os.RemoveAll(workDir)
	archivePath := filepath.Join(workDir, "pack.zip")
	archive, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create upload file"})
		return
	}
	written, copyErr := io.Copy(archive, io.LimitReader(file, maxPackUploadBytes+1))
	closeErr := archive.Close()
	if copyErr != nil || closeErr != nil {
		httputil.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "could not read evidence pack upload"})
		return
	}
	if written > maxPackUploadBytes {
		httputil.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "evidence pack exceeds the upload size limit"})
		return
	}
	packDir := filepath.Join(workDir, "pack")
	if err := os.Mkdir(packDir, 0o700); err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create extraction directory"})
		return
	}
	if _, err := shared.ExtractPackFile(archivePath, "", packDir); err != nil {
		httputil.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	result, err := h.importer.Import(r.Context(), packDir, scenario)
	if err != nil {
		status := http.StatusUnprocessableEntity
		message := "evidence pack failed verification"
		switch {
		case errors.Is(err, ErrScenarioMismatch):
			status = http.StatusBadRequest
			message = err.Error()
		case errors.Is(err, ErrAlreadyImported):
			status = http.StatusConflict
			message = err.Error()
		}
		httputil.WriteJSON(w, status, map[string]string{"error": message})
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, result)
}

// isLocalControllerRequest admits only a direct loopback connection with no
// forwarding headers. This is the only protection available on the local API,
// so it is kept narrow rather than exposing the upload to a tunnel or proxy.
func isLocalControllerRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.TrimSpace(r.Header.Get("Forwarded")) != "" || strings.TrimSpace(r.Header.Get("X-Forwarded-For")) != "" {
		return false
	}
	remote := strings.TrimSpace(r.RemoteAddr)
	host := remote
	if parsedHost, _, err := net.SplitHostPort(remote); err == nil {
		host = parsedHost
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}


