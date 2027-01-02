package generation

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestRenderDefaultInstallerArtworkIsValidAndVaries(t *testing.T) {
	icon := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			if x < 256 {
				icon.SetNRGBA(x, y, color.NRGBA{R: 20, G: 90, B: 180, A: 255})
			} else {
				icon.SetNRGBA(x, y, color.NRGBA{R: 250, G: 200, B: 60, A: 255})
			}
		}
	}
	first, err := renderDefaultInstallerArtwork(defaultDesktopStyling, icon)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range first {
		if err := validateDefaultArtwork(name, data); err != nil {
			t.Fatalf("%s invalid: %v", name, err)
		}
	}
	otherStyling := map[string]string{
		"splashBackgroundStart": "#0b1020",
		"splashBackgroundEnd":   "#172a45",
		"splashTextColor":       "#ffffff",
		"splashAccentColor":     "#00ff88",
	}
	second, err := renderDefaultInstallerArtwork(otherStyling, icon)
	if err != nil {
		t.Fatal(err)
	}
	for name := range first {
		if bytes.Equal(first[name], second[name]) {
			t.Fatalf("%s did not change with styling", name)
		}
	}
	if err := validateDefaultArtwork("unknown.bmp", first["installerHeader.bmp"]); err == nil {
		t.Fatal("accepted an unknown artwork name")
	}
}

func TestEnsureDefaultInstallerArtworkWritesMissingAndRecordsDigests(t *testing.T) {
	root, output := t.TempDir(), t.TempDir()
	writeTestPNG(t, filepath.Join(root, "scenarios", "demo", "platforms", "electron", "assets", "icon.png"), 512, 512, color.NRGBA{20, 40, 80, 255})
	if err := os.MkdirAll(filepath.Join(output, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	service := &DefaultService{vrooliRoot: root}
	config := &DesktopConfig{ScenarioName: "demo", OutputPath: output}
	status := &BuildStatus{Status: "ready", Artifacts: map[string]string{}}
	customHeader := sampleBMP(150, 57)
	if err := os.WriteFile(filepath.Join(output, "assets", "installerHeader.bmp"), customHeader, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureDefaultInstallerArtwork(service, config, desktopArtwork{"installerHeader.bmp": customHeader}, status); err != nil {
		t.Fatal(err)
	}
	header, err := os.ReadFile(filepath.Join(output, "assets", "installerHeader.bmp"))
	if err != nil || !bytes.Equal(header, customHeader) {
		t.Fatalf("custom header overwritten: %v", err)
	}
	sidebar, err := os.ReadFile(filepath.Join(output, "assets", "installerSidebar.bmp"))
	if err != nil {
		t.Fatalf("missing default sidebar: %v", err)
	}
	if err := validateDefaultArtwork("installerSidebar.bmp", sidebar); err != nil {
		t.Fatalf("default sidebar invalid: %v", err)
	}
	if status.Artifacts["default_artwork"] != "installerSidebar.bmp" {
		t.Fatalf("default artwork artifact = %q", status.Artifacts["default_artwork"])
	}
	if want := fmt.Sprintf("%x", sha256.Sum256(sidebar)); status.Artifacts["artwork_sha256:installerSidebar.bmp"] != want {
		t.Fatalf("default digest = %q, want %q", status.Artifacts["artwork_sha256:installerSidebar.bmp"], want)
	}
}

func TestEnsureDefaultInstallerArtworkSkipsWithoutIconAndProtectsLinks(t *testing.T) {
	t.Run("no icon", func(t *testing.T) {
		root, output := t.TempDir(), t.TempDir()
		if err := os.MkdirAll(filepath.Join(output, "assets"), 0o755); err != nil {
			t.Fatal(err)
		}
		status := &BuildStatus{Status: "ready", Artifacts: map[string]string{}}
		if err := ensureDefaultInstallerArtwork(&DefaultService{vrooliRoot: root}, &DesktopConfig{ScenarioName: "demo", OutputPath: output}, nil, status); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(output, "assets", "installerHeader.bmp")); !os.IsNotExist(err) {
			t.Fatalf("wrote default artwork without an icon: %v", err)
		}
	})
	t.Run("linked output asset", func(t *testing.T) {
		root, output := t.TempDir(), t.TempDir()
		writeTestPNG(t, filepath.Join(root, "scenarios", "demo", "platforms", "electron", "assets", "icon.png"), 512, 512, color.NRGBA{20, 40, 80, 255})
		if err := os.MkdirAll(filepath.Join(output, "assets"), 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(root, "outside.bmp")
		if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(output, "assets", "installerHeader.bmp")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		status := &BuildStatus{Status: "ready", Artifacts: map[string]string{}}
		if err := ensureDefaultInstallerArtwork(&DefaultService{vrooliRoot: root}, &DesktopConfig{ScenarioName: "demo", OutputPath: output}, nil, status); err == nil {
			t.Fatal("wrote through a linked output asset")
		}
	})
}

func TestGenerateRefreshesDefaultInstallerArtworkOnRegeneration(t *testing.T) {
	root, output, bin := t.TempDir(), t.TempDir(), t.TempDir()
	writeTestPNG(t, filepath.Join(root, "scenarios", "demo", "platforms", "electron", "assets", "icon.png"), 512, 512, color.NRGBA{20, 40, 80, 255})
	writeNodeFixture(t, bin, "exit 0")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	builds := newMockBuildStore()
	service := &DefaultService{
		vrooliRoot: root, templateDir: writeGeneratorStampFixture(t), builds: builds,
		iconSyncer: NewIconSyncer(root), logger: slog.Default(),
	}
	generate := func(id string) *BuildStatus {
		t.Helper()
		builds.Create(id)
		service.Generate(id, &DesktopConfig{ScenarioName: "demo", AppName: "demo", OutputPath: output})
		status, _ := builds.Get(id)
		if status.Status != "ready" || status.CompletedAt == nil {
			t.Fatalf("%s status = %#v", id, status)
		}
		return status
	}
	first := generate("first")
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(output, "assets", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := validateDefaultArtwork(name, data); err != nil {
			t.Fatalf("%s invalid: %v", name, err)
		}
		return data
	}
	firstHeader := read("installerHeader.bmp")
	read("installerSidebar.bmp")
	if first.Artifacts["default_artwork"] != "installerHeader.bmp,installerSidebar.bmp" {
		t.Fatalf("default artwork artifact = %q", first.Artifacts["default_artwork"])
	}
	if want := fmt.Sprintf("%x", sha256.Sum256(firstHeader)); first.Artifacts["artwork_sha256:installerHeader.bmp"] != want {
		t.Fatal("first default header digest missing")
	}

	writeDesktopManifest(t, root, "demo", `{"schema_version":1,"styling":{"splashBackgroundStart":"#0b1020","splashBackgroundEnd":"#172a45","splashAccentColor":"#00ff88"}}`)
	second := generate("second")
	secondHeader := read("installerHeader.bmp")
	if bytes.Equal(firstHeader, secondHeader) {
		t.Fatal("regeneration kept stale default installer artwork")
	}
	if want := fmt.Sprintf("%x", sha256.Sum256(secondHeader)); second.Artifacts["artwork_sha256:installerHeader.bmp"] != want {
		t.Fatal("regenerated default header digest missing")
	}

	customHeader := sampleBMP(150, 57)
	putArtwork(t, filepath.Join(root, "scenarios", "demo", "ui", "desktop", "installerHeader.bmp"), customHeader)
	third := generate("third")
	if got := read("installerHeader.bmp"); !bytes.Equal(got, customHeader) {
		t.Fatal("custom installer header was not preserved")
	}
	if _, exists := third.Artifacts["artwork_sha256:installerHeader.bmp"]; !exists {
		t.Fatal("custom header digest missing")
	}
	if third.Artifacts["default_artwork"] != "installerSidebar.bmp" {
		t.Fatalf("third default artwork artifact = %q", third.Artifacts["default_artwork"])
	}

	if err := os.Remove(filepath.Join(root, "scenarios", "demo", "ui", "desktop", "installerHeader.bmp")); err != nil {
		t.Fatal(err)
	}
	generate("fourth")
	if got := read("installerHeader.bmp"); bytes.Equal(got, customHeader) {
		t.Fatal("stale custom installer header survived regeneration")
	}
}
