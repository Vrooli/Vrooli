package generation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"scenario-to-desktop-api/shared/validation"

	"github.com/gorilla/mux"
)

type desktopPreviewArtwork struct {
	Splash           bool `json:"splash"`
	InstallerHeader  bool `json:"installer_header"`
	InstallerSidebar bool `json:"installer_sidebar"`
}

type desktopPreviewResponse struct {
	Scenario      string                `json:"scenario"`
	DisplayName   string                `json:"display_name"`
	Styling       map[string]string     `json:"styling"`
	StylingSource string                `json:"styling_source"`
	Customized    bool                  `json:"customized"`
	Artwork       desktopPreviewArtwork `json:"artwork"`
}

type desktopPreviewHandler struct {
	root     string
	analyzer ScenarioAnalyzer
}

// RegisterPreviewRoutes exposes read-only presentation resolution for the
// generator UI. It never writes scenario files or generated projects.
func RegisterPreviewRoutes(router *mux.Router, vrooliRoot string) {
	handler := &desktopPreviewHandler{root: vrooliRoot, analyzer: NewAnalyzer(vrooliRoot)}
	router.HandleFunc("/api/v1/desktop/preview", handler.getPreview).Methods(http.MethodGet)
	router.HandleFunc("/api/v1/desktop/preview/artwork", handler.getArtwork).Methods(http.MethodGet)
}

func previewScenario(r *http.Request) (string, error) {
	scenario := strings.TrimSpace(r.URL.Query().Get("scenario"))
	if scenario == "" {
		return "", fmt.Errorf("scenario is required")
	}
	if !validation.IsSafeScenarioName(scenario) || scenario == "." || !filepath.IsLocal(scenario) {
		return "", fmt.Errorf("invalid scenario name")
	}
	return scenario, nil
}

func (h *desktopPreviewHandler) getPreview(w http.ResponseWriter, r *http.Request) {
	scenario, err := previewScenario(r)
	if err != nil {
		writePreviewError(w, http.StatusBadRequest, err)
		return
	}
	presentation, err := readDesktopPresentation(h.root, scenario)
	if err != nil {
		writePreviewError(w, http.StatusUnprocessableEntity, err)
		return
	}
	metadata, err := h.analyzer.AnalyzeScenario(scenario)
	if err != nil {
		writePreviewError(w, http.StatusNotFound, fmt.Errorf("scenario not found"))
		return
	}
	displayName := strings.TrimSpace(metadata.DisplayName)
	if displayName == "" {
		displayName = scenario
	}
	response := desktopPreviewResponse{
		Scenario:      scenario,
		DisplayName:   displayName,
		Styling:       presentation.Styling,
		StylingSource: presentation.StylingSource,
		Artwork: desktopPreviewArtwork{
			Splash:           presentation.Artwork[splashPNG] != nil,
			InstallerHeader:  presentation.Artwork["installerHeader.bmp"] != nil,
			InstallerSidebar: presentation.Artwork["installerSidebar.bmp"] != nil,
		},
	}
	response.Customized = response.StylingSource == "custom" || response.Artwork.Splash || response.Artwork.InstallerHeader || response.Artwork.InstallerSidebar
	writePreviewJSON(w, http.StatusOK, response)
}

func (h *desktopPreviewHandler) getArtwork(w http.ResponseWriter, r *http.Request) {
	scenario, err := previewScenario(r)
	if err != nil {
		writePreviewError(w, http.StatusBadRequest, err)
		return
	}
	name := r.URL.Query().Get("file")
	allowed := false
	contentType := ""
	for _, file := range artworkFiles {
		if file.name == name {
			allowed = true
			if name == splashPNG {
				contentType = "image/png"
			} else {
				contentType = "image/bmp"
			}
			break
		}
	}
	if !allowed {
		writePreviewError(w, http.StatusBadRequest, fmt.Errorf("unsupported artwork file"))
		return
	}
	presentation, err := readDesktopPresentation(h.root, scenario)
	if err != nil {
		writePreviewError(w, http.StatusUnprocessableEntity, err)
		return
	}
	data := presentation.Artwork[name]
	if len(data) == 0 {
		writePreviewError(w, http.StatusNotFound, fmt.Errorf("artwork not found"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func writePreviewError(w http.ResponseWriter, status int, err error) {
	writePreviewJSON(w, status, map[string]string{"error": err.Error()})
}

func writePreviewJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
