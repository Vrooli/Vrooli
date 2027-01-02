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
	Splash                 bool   `json:"splash"`
	InstallerHeader        bool   `json:"installer_header"`
	InstallerSidebar       bool   `json:"installer_sidebar"`
	SplashSource           string `json:"splash_source"`
	InstallerHeaderSource  string `json:"installer_header_source"`
	InstallerSidebarSource string `json:"installer_sidebar_source"`
}

type desktopPreviewResponse struct {
	Scenario            string                `json:"scenario"`
	DisplayName         string                `json:"display_name"`
	CustomerDisplayName string                `json:"customer_display_name,omitempty"`
	License             string                `json:"license,omitempty"`
	LicenseProvenance   *LicenseProvenance    `json:"license_provenance,omitempty"`
	Styling             map[string]string     `json:"styling"`
	DefaultStyling      map[string]string     `json:"default_styling"`
	StylingOverrides    map[string]string     `json:"styling_overrides"`
	StylingSource       string                `json:"styling_source"`
	Customized          bool                  `json:"customized"`
	Artwork             desktopPreviewArtwork `json:"artwork"`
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
	defaultInstaller := previewDefaultInstallerArtwork(h.root, scenario, presentation.Styling)
	splashSource := "shared"
	if presentation.Artwork[splashPNG] != nil {
		splashSource = "scenario"
	}
	response := desktopPreviewResponse{
		Scenario:            scenario,
		DisplayName:         displayName,
		CustomerDisplayName: presentation.DisplayName,
		License:             metadata.License,
		LicenseProvenance:   metadata.LicenseProvenance,
		Styling:             presentation.Styling,
		DefaultStyling:      copyDesktopStyling(defaultDesktopStyling),
		StylingOverrides:    copyDesktopStyling(presentation.Overrides),
		StylingSource:       presentation.StylingSource,
		Artwork: desktopPreviewArtwork{
			Splash:                 presentation.Artwork[splashPNG] != nil,
			InstallerHeader:        presentation.Artwork["installerHeader.bmp"] != nil,
			InstallerSidebar:       presentation.Artwork["installerSidebar.bmp"] != nil,
			SplashSource:           splashSource,
			InstallerHeaderSource:  previewInstallerSource(presentation.Artwork["installerHeader.bmp"], defaultInstaller["installerHeader.bmp"]),
			InstallerSidebarSource: previewInstallerSource(presentation.Artwork["installerSidebar.bmp"], defaultInstaller["installerSidebar.bmp"]),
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
	if len(data) == 0 && name != splashPNG {
		// Preview the same shared default installer branding that generation
		// renders when the scenario does not supply its own files.
		data = previewDefaultInstallerArtwork(h.root, scenario, presentation.Styling)[name]
	}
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

func previewInstallerSource(custom, generated []byte) string {
	if len(custom) > 0 {
		return "scenario"
	}
	if len(generated) > 0 {
		return "shared"
	}
	return "unavailable"
}

// previewDefaultInstallerArtwork uses the generator's icon and artwork owners so
// the preview and generated installer cannot diverge. Missing or invalid icons
// leave the shared artwork unavailable instead of blocking the preview.
func previewDefaultInstallerArtwork(root, scenario string, styling map[string]string) desktopArtwork {
	icon, _, err := resolveScenarioIcon(root, scenario, "", "")
	if err != nil {
		return nil
	}
	rendered, err := renderDefaultInstallerArtwork(styling, icon)
	if err != nil {
		return nil
	}
	return rendered
}
