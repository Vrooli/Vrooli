package generation

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func previewTestRouter(root string) *mux.Router {
	router := mux.NewRouter()
	handler := &desktopPreviewHandler{root: root, analyzer: NewAnalyzer(root)}
	router.HandleFunc("/api/v1/desktop/preview", handler.getPreview).Methods(http.MethodGet)
	router.HandleFunc("/api/v1/desktop/preview/artwork", handler.getArtwork).Methods(http.MethodGet)
	return router
}

func previewRequest(router *mux.Router, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestPreviewReturnsDefaultsAndCustomization(t *testing.T) {
	root := t.TempDir()
	scenario := filepath.Join(root, "scenarios", "demo")
	if err := os.MkdirAll(filepath.Join(scenario, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	serviceJSON := `{"service":{"name":"demo","displayName":"Demo Studio"}}`
	if err := os.WriteFile(filepath.Join(scenario, ".vrooli", "service.json"), []byte(serviceJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	router := previewTestRouter(root)

	rec := previewRequest(router, "/api/v1/desktop/preview?scenario=demo")
	if rec.Code != http.StatusOK {
		t.Fatalf("defaults status = %d, %s", rec.Code, rec.Body.String())
	}
	var preview desktopPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.DisplayName != "Demo Studio" || preview.CustomerDisplayName != "" || preview.StylingSource != "default" || preview.Customized || preview.Styling["splashBackgroundStart"] != defaultDesktopStyling["splashBackgroundStart"] {
		t.Fatalf("default preview = %#v", preview)
	}
	if len(preview.StylingOverrides) != 0 || preview.DefaultStyling["splashAccentColor"] != defaultDesktopStyling["splashAccentColor"] {
		t.Fatalf("default resolution = %#v", preview)
	}
	if preview.Artwork.SplashSource != "shared" || preview.Artwork.InstallerHeaderSource != "unavailable" || preview.Artwork.InstallerSidebarSource != "unavailable" {
		t.Fatalf("default artwork sources = %#v", preview.Artwork)
	}
	if preview.License != "" || preview.LicenseProvenance == nil || preview.LicenseProvenance.Status != LicenseProvenanceMissing {
		t.Fatalf("preview invented license data = %#v", preview)
	}

	writeDesktopManifest(t, root, "demo", `{"schema_version":1,"display_name":"Cepheus","styling":{"splashAccentColor":"#FFD166"}}`)
	splash := image.NewNRGBA(image.Rect(0, 0, 1040, 480))
	draw.Draw(splash, splash.Bounds(), image.NewUniform(color.NRGBA{R: 12, G: 18, B: 40, A: 255}), image.Point{}, draw.Src)
	splashData := encodeArtworkPNG(t, splash)
	putArtwork(t, filepath.Join(scenario, "ui", "desktop", splashPNG), splashData)

	rec = previewRequest(router, "/api/v1/desktop/preview?scenario=demo")
	if rec.Code != http.StatusOK {
		t.Fatalf("custom status = %d, %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.StylingSource != "custom" || !preview.Customized || !preview.Artwork.Splash || preview.Artwork.InstallerHeader {
		t.Fatalf("custom preview = %#v", preview)
	}
	if preview.Styling["splashAccentColor"] != "#ffd166" {
		t.Fatalf("custom styling = %#v", preview.Styling)
	}
	if preview.CustomerDisplayName != "Cepheus" || preview.DisplayName != "Demo Studio" {
		t.Fatalf("custom display names = %#v", preview)
	}
	if preview.StylingOverrides["splashAccentColor"] != "#ffd166" || len(preview.StylingOverrides) != 1 || preview.DefaultStyling["splashAccentColor"] != defaultDesktopStyling["splashAccentColor"] {
		t.Fatalf("override resolution = %#v", preview)
	}
	if preview.Artwork.SplashSource != "scenario" {
		t.Fatalf("custom splash source = %#v", preview.Artwork)
	}

	rec = previewRequest(router, "/api/v1/desktop/preview/artwork?scenario=demo&file=splash.png")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("artwork response = %d %v", rec.Code, rec.Header())
	}
	if rec.Body.Len() != len(splashData) {
		t.Fatalf("artwork length = %d, want %d", rec.Body.Len(), len(splashData))
	}
}

func TestPreviewRejectsUnsafeAndInvalidRequests(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scenarios", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	router := previewTestRouter(root)
	for _, tc := range []struct {
		target string
		code   int
		want   string
	}{
		{"/api/v1/desktop/preview", http.StatusBadRequest, "scenario is required"},
		{"/api/v1/desktop/preview?scenario=../demo", http.StatusBadRequest, "invalid scenario name"},
		{"/api/v1/desktop/preview?scenario=demo%2Fother", http.StatusBadRequest, "invalid scenario name"},
		{"/api/v1/desktop/preview?scenario=missing", http.StatusNotFound, "scenario not found"},
		{"/api/v1/desktop/preview/artwork?scenario=demo&file=../secret", http.StatusBadRequest, "unsupported artwork file"},
		{"/api/v1/desktop/preview/artwork?scenario=demo&file=splash.png", http.StatusNotFound, "artwork not found"},
	} {
		rec := previewRequest(router, tc.target)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: got %d %s, want %d %q", tc.target, rec.Code, rec.Body.String(), tc.code, tc.want)
		}
	}

	writeDesktopManifest(t, root, "demo", `{"schema_version":1,"styling":{"splashTextColor":"#17162f"}}`)
	rec := previewRequest(router, "/api/v1/desktop/preview?scenario=demo")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "contrast") {
		t.Fatalf("invalid manifest response = %d %s", rec.Code, rec.Body.String())
	}

	t.Run("linked scenario", func(t *testing.T) {
		linkedRoot := t.TempDir()
		outside := t.TempDir()
		if err := os.MkdirAll(filepath.Join(linkedRoot, "scenarios"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(linkedRoot, "scenarios", "demo")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		rec := previewRequest(previewTestRouter(linkedRoot), "/api/v1/desktop/preview?scenario=demo")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("linked scenario status = %d %s", rec.Code, rec.Body.String())
		}
	})
}

func TestPreviewServesSharedDefaultInstallerArtworkAndProvenance(t *testing.T) {
	root := t.TempDir()
	scenario := filepath.Join(root, "scenarios", "demo")
	if err := os.MkdirAll(filepath.Join(scenario, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	serviceJSON := `{"service":{"name":"demo","displayName":"Demo Studio"}}`
	if err := os.WriteFile(filepath.Join(scenario, ".vrooli", "service.json"), []byte(serviceJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	icon := color.NRGBA{R: 20, G: 90, B: 180, A: 255}
	writeTestPNG(t, filepath.Join(scenario, "platforms", "electron", "assets", "icon.png"), 512, 512, icon)
	router := previewTestRouter(root)

	rec := previewRequest(router, "/api/v1/desktop/preview?scenario=demo")
	if rec.Code != http.StatusOK {
		t.Fatalf("shared preview status = %d, %s", rec.Code, rec.Body.String())
	}
	var preview desktopPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Artwork.InstallerHeader || preview.Artwork.InstallerHeaderSource != "shared" ||
		preview.Artwork.InstallerSidebarSource != "shared" || preview.Artwork.SplashSource != "shared" {
		t.Fatalf("shared artwork preview = %#v", preview.Artwork)
	}
	if preview.LicenseProvenance == nil || preview.LicenseProvenance.Status != LicenseProvenanceMissing || preview.License != "" {
		t.Fatalf("missing provenance preview = %#v", preview)
	}

	// The shared preview endpoint serves the same deterministic bytes that
	// generation renders, without writing scenario files.
	decodedIcon, _, err := resolveScenarioIcon(root, "demo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := renderDefaultInstallerArtwork(defaultDesktopStyling, decodedIcon)
	if err != nil {
		t.Fatal(err)
	}
	rec = previewRequest(router, "/api/v1/desktop/preview/artwork?scenario=demo&file=installerHeader.bmp")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/bmp" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("shared header response = %d %v", rec.Code, rec.Header())
	}
	if !bytes.Equal(rec.Body.Bytes(), expected["installerHeader.bmp"]) {
		t.Fatal("preview header diverged from generator default artwork")
	}

	// Explicit scenario artwork remains authoritative for its own file only.
	customHeader := sampleBMP(150, 57)
	putArtwork(t, filepath.Join(scenario, "ui", "desktop", "installerHeader.bmp"), customHeader)
	rec = previewRequest(router, "/api/v1/desktop/preview?scenario=demo")
	if rec.Code != http.StatusOK {
		t.Fatalf("mixed preview status = %d, %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Artwork.InstallerHeader || preview.Artwork.InstallerHeaderSource != "scenario" ||
		preview.Artwork.InstallerSidebarSource != "shared" {
		t.Fatalf("mixed artwork preview = %#v", preview.Artwork)
	}
	rec = previewRequest(router, "/api/v1/desktop/preview/artwork?scenario=demo&file=installerHeader.bmp")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), customHeader) {
		t.Fatalf("custom header was not served: %d", rec.Code)
	}

	// Matching explicit declarations and scenario-local LICENSE remain reported
	// without choosing or rewriting license terms.
	notice := "Example publisher\nExample terms for the synthetic desktop test.\n"
	writeLicenseScenario(t, root, "matched", `{"service":{"name":"matched","license":"TEST"}}`, `{"name":"matched-ui","license":"TEST"}`, &notice)
	rec = previewRequest(router, "/api/v1/desktop/preview?scenario=matched")
	if rec.Code != http.StatusOK {
		t.Fatalf("matched preview status = %d, %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.License != "TEST" || preview.LicenseProvenance == nil || preview.LicenseProvenance.Status != LicenseProvenanceMatched || preview.LicenseProvenance.Notice == nil {
		t.Fatalf("matched provenance preview = %#v", preview)
	}
}
