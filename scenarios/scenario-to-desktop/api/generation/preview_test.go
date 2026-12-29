package generation

import (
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
	if preview.DisplayName != "Demo Studio" || preview.StylingSource != "default" || preview.Customized || preview.Styling["splashBackgroundStart"] != defaultDesktopStyling["splashBackgroundStart"] {
		t.Fatalf("default preview = %#v", preview)
	}

	writeDesktopManifest(t, root, "demo", `{"schema_version":1,"styling":{"splashAccentColor":"#FFD166"}}`)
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
