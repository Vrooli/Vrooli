package generation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeDesktopManifest(t *testing.T, root, scenario, content string) {
	t.Helper()
	path := filepath.Join(root, "scenarios", scenario, "ui", "desktop", desktopManifestName)
	putArtwork(t, path, []byte(content))
}

func TestReadDesktopPresentationDefaultsAndOverrides(t *testing.T) {
	root := t.TempDir()
	presentation, err := readDesktopPresentation(root, "demo")
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if presentation.StylingSource != "default" || presentation.ManifestSHA256 != "" || len(presentation.Overrides) != 0 || presentation.DisplayName != "" {
		t.Fatalf("default source = %#v", presentation)
	}
	for key, want := range defaultDesktopStyling {
		if presentation.Styling[key] != want {
			t.Errorf("%s = %q, want %q", key, presentation.Styling[key], want)
		}
	}

	manifest := `{
		"schema_version": 1,
		"styling": {
			"splashBackgroundStart": "#0B1020",
			"splashBackgroundEnd": "#172A45",
			"splashTextColor": "#FFF",
			"splashAccentColor": "#FFD166"
		}
	}`
	writeDesktopManifest(t, root, "demo", manifest)
	splash := image.NewNRGBA(image.Rect(0, 0, 1040, 480))
	putArtwork(t, filepath.Join(root, "scenarios", "demo", "ui", "desktop", splashPNG), encodeArtworkPNG(t, splash))

	presentation, err = readDesktopPresentation(root, "demo")
	if err != nil {
		t.Fatalf("custom: %v", err)
	}
	if presentation.StylingSource != "custom" {
		t.Fatalf("source = %q", presentation.StylingSource)
	}
	if presentation.Styling["splashBackgroundStart"] != "#0b1020" || presentation.Styling["splashTextColor"] != "#ffffff" {
		t.Fatalf("styling not normalized: %#v", presentation.Styling)
	}
	if len(presentation.Overrides) != 4 || presentation.Overrides["splashTextColor"] != "#ffffff" {
		t.Fatalf("overrides = %#v", presentation.Overrides)
	}
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte(manifest))); presentation.ManifestSHA256 != want {
		t.Fatalf("manifest digest = %q, want %q", presentation.ManifestSHA256, want)
	}
	if presentation.Artwork[splashPNG] == nil {
		t.Fatal("splash artwork missing from snapshot")
	}

	config := &DesktopConfig{
		Styling: map[string]interface{}{
			"splashBackgroundStart": defaultDesktopStyling["splashBackgroundStart"],
			"splashBackgroundEnd":   defaultDesktopStyling["splashBackgroundEnd"],
			"splashTextColor":       defaultDesktopStyling["splashTextColor"],
			"splashAccentColor":     "#00ff88",
			"splashArtwork":         "/untrusted/path.png",
		},
		Window: map[string]interface{}{"background": defaultDesktopStyling["splashBackgroundStart"]},
	}
	if err := applyDesktopPresentation(config, presentation); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if config.Styling["splashBackgroundStart"] != "#0b1020" {
		t.Fatalf("shared default masked scenario override: %#v", config.Styling)
	}
	if config.Styling["splashAccentColor"] != "#00ff88" {
		t.Fatalf("explicit non-default did not win: %#v", config.Styling)
	}
	if config.Window["background"] != "#0b1020" {
		t.Fatalf("window background = %v", config.Window["background"])
	}
	if config.Styling["splashArtwork"] != true {
		t.Fatalf("splashArtwork = %v", config.Styling["splashArtwork"])
	}
	service := &DefaultService{vrooliRoot: root}
	prepared := &DesktopConfig{ScenarioName: "demo", OutputPath: t.TempDir()}
	art, err := service.prepareDesktopArtwork(prepared)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if prepared.desktopCustomizationDigest != presentation.ManifestSHA256 {
		t.Fatal("customization digest not carried to config")
	}
	if len(art[splashPNG]) == 0 || prepared.Styling["splashArtwork"] != true {
		t.Fatal("prepared artwork snapshot was not carried")
	}
}

func TestDesktopManifestRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name, content, want string
	}{
		{"malformed", "{", "invalid JSON"},
		{"trailing", `{"schema_version":1,"styling":{"splashTextColor":"#fff"}} {}`, "trailing content"},
		{"missing version", `{"styling":{"splashTextColor":"#fff"}}`, "schema_version"},
		{"wrong version", `{"schema_version":2,"styling":{"splashTextColor":"#fff"}}`, "schema_version"},
		{"empty styling", `{"schema_version":1,"styling":{}}`, "at least one"},
		{"blank display name", `{"schema_version":1,"display_name":"   "}`, "must not be blank"},
		{"multiline display name", `{"schema_version":1,"display_name":"Cepheus\nNext"}`, "single line"},
		{"quoted display name", `{"schema_version":1,"display_name":"Cepheus \"Next\""}`, "single line"},
		{"template token display name", `{"schema_version":1,"display_name":"Cepheus {{VERSION}}"}`, "single line"},
		{"long display name", `{"schema_version":1,"display_name":"` + strings.Repeat("C", 65) + `"}`, "at most 64"},
		{"unknown field", `{"schema_version":1,"styling":{"splashTextColor":"#fff"},"extra":true}`, "unknown field"},
		{"unknown style", `{"schema_version":1,"styling":{"splashShadow":"#fff"}}`, "unknown styling"},
		{"bad color", `{"schema_version":1,"styling":{"splashTextColor":"red"}}`, "hex color"},
		{"low contrast", `{"schema_version":1,"styling":{"splashTextColor":"#17162f"}}`, "contrast"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeDesktopManifest(t, root, "demo", tc.content)
			if _, err := readDesktopPresentation(root, "demo"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestDesktopManifestEnforcesSafeRegularFile(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "scenarios", "demo", "ui", "desktop")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(root, "outside.json")
		if err := os.WriteFile(outside, []byte(`{"schema_version":1,"styling":{"splashTextColor":"#fff"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, desktopManifestName)); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, err := readDesktopPresentation(root, "demo"); err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("symlink error = %v", err)
		}
	})
	t.Run("directory", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "scenarios", "demo", "ui", "desktop", desktopManifestName), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := readDesktopPresentation(root, "demo"); err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("directory error = %v", err)
		}
	})
	t.Run("oversized", func(t *testing.T) {
		root := t.TempDir()
		writeDesktopManifest(t, root, "demo", strings.Repeat(" ", maxCustomization+1))
		if _, err := readDesktopPresentation(root, "demo"); err == nil || !strings.Contains(err.Error(), "8 KiB") {
			t.Fatalf("oversized error = %v", err)
		}
	})
	t.Run("traversal", func(t *testing.T) {
		root := t.TempDir()
		if _, err := readDesktopPresentation(root, "../demo"); err == nil {
			t.Fatal("accepted a traversal scenario name")
		}
	})
}

func TestApplyDesktopPresentationRejectsInvalidExplicitStyling(t *testing.T) {
	root := t.TempDir()
	presentation, err := readDesktopPresentation(root, "demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []interface{}{"not-a-color", 42} {
		config := &DesktopConfig{Styling: map[string]interface{}{"splashTextColor": value}}
		if err := applyDesktopPresentation(config, presentation); err == nil || !strings.Contains(err.Error(), "splashTextColor") {
			t.Fatalf("value %v error = %v", value, err)
		}
	}
}

func TestDesktopManifestCustomerDisplayNameIsOptionalAndPresentationOnly(t *testing.T) {
	root := t.TempDir()
	writeDesktopManifest(t, root, "demo", `{"schema_version":1,"display_name":"  Cepheus  "}`)
	presentation, err := readDesktopPresentation(root, "demo")
	if err != nil {
		t.Fatalf("display name manifest: %v", err)
	}
	if presentation.DisplayName != "Cepheus" || presentation.StylingSource != "custom" || len(presentation.Overrides) != 0 {
		t.Fatalf("presentation = %#v", presentation)
	}
	config := &DesktopConfig{
		AppDisplayName: "Vrooli Onboarding",
		AppID:          "com.vrooli.vrooli-onboarding",
		Styling:        map[string]interface{}{},
		Window:         map[string]interface{}{},
	}
	if err := applyDesktopPresentation(config, presentation); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if config.CustomerDisplayName != "Cepheus" || config.AppDisplayName != "Vrooli Onboarding" || config.AppID != "com.vrooli.vrooli-onboarding" {
		t.Fatalf("config identity = %#v", config)
	}

	explicit := &DesktopConfig{
		CustomerDisplayName: "  Orion  ",
		Styling:             map[string]interface{}{},
		Window:              map[string]interface{}{},
	}
	if err := applyDesktopPresentation(explicit, presentation); err != nil {
		t.Fatalf("explicit apply: %v", err)
	}
	if explicit.CustomerDisplayName != "Orion" {
		t.Fatalf("explicit display name = %q", explicit.CustomerDisplayName)
	}
	if err := applyDesktopPresentation(&DesktopConfig{CustomerDisplayName: "bad\nname"}, &desktopPresentation{Styling: presentation.Styling}); err == nil || !strings.Contains(err.Error(), "display_name") {
		t.Fatalf("invalid explicit display name error = %v", err)
	}
}

func TestDesktopPresentationPreviewJSONShape(t *testing.T) {
	root := t.TempDir()
	writeDesktopManifest(t, root, "demo", `{"schema_version":1,"styling":{"splashAccentColor":"#FFD166"}}`)
	presentation, err := readDesktopPresentation(root, "demo")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(presentation)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), root) {
		t.Fatal("presentation serialization leaked local root")
	}
}
