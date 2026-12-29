package generation

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func encodeArtworkPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func sampleBMP(width, height int) []byte {
	rowBytes := (width*24 + 31) / 32 * 4
	b := make([]byte, 54+rowBytes*height)
	copy(b, "BM")
	le := binary.LittleEndian
	le.PutUint32(b[2:], uint32(len(b)))
	le.PutUint32(b[10:], 54)
	le.PutUint32(b[14:], 40)
	le.PutUint32(b[18:], uint32(width))
	le.PutUint32(b[22:], uint32(height))
	le.PutUint16(b[26:], 1)
	le.PutUint16(b[28:], 24)
	le.PutUint32(b[34:], uint32(rowBytes*height))
	b[54] = 200
	return b
}

func putArtwork(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateDesktopArtworkRefreshesOnlyManagedFiles(t *testing.T) {
	root, output, bin := t.TempDir(), t.TempDir(), t.TempDir()
	source := filepath.Join(root, "scenarios", "demo", "ui", "desktop")
	assets := filepath.Join(output, "assets")
	splashPath := filepath.Join(source, "splash.png")
	img := image.NewNRGBA(image.Rect(0, 0, 1040, 480))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{R: 120, A: 255}), image.Point{}, draw.Src)
	rgb := encodeArtworkPNG(t, img)
	img.SetNRGBA(0, 0, color.NRGBA{A: 128})
	rgba := encodeArtworkPNG(t, img)
	header, sidebar := sampleBMP(150, 57), sampleBMP(164, 314)
	putArtwork(t, splashPath, rgb)
	putArtwork(t, filepath.Join(source, "installerHeader.bmp"), header)
	putArtwork(t, filepath.Join(source, "installerSidebar.bmp"), sidebar)
	putArtwork(t, filepath.Join(source, "notes.txt"), []byte("private"))
	putArtwork(t, filepath.Join(assets, "icon.png"), []byte("existing icon"))

	// Capture the JSON actually given to Node, including during regeneration.
	// Simulate a source edit after the generator received its inputs.
	writeNodeFixture(t, bin, `set -eu
cp "$2" "$ART_OUTPUT/actual.json"
if [ -n "$ART_EDIT" ]; then rm "$ART_EDIT"; fi
if [ "$ART_FAIL" = yes ]; then exit 1; fi`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ART_OUTPUT", output)
	t.Setenv("ART_EDIT", splashPath)
	t.Setenv("ART_FAIL", "")
	t.Setenv("TMPDIR", t.TempDir())
	builds := newMockBuildStore()
	service := &DefaultService{vrooliRoot: root, templateDir: writeGeneratorStampFixture(t), builds: builds}
	config := &DesktopConfig{
		ScenarioName: "demo", AppName: "custom-app", OutputPath: output,
		Styling:  map[string]interface{}{"splashArtwork": "/untrusted/path.png", "splashAccentColor": "#00ff88"},
		Features: map[string]interface{}{"splash": false},
	}
	generate := func(id, wantStatus string) {
		t.Helper()
		builds.Create(id)
		service.Generate(id, config)
		status, _ := builds.Get(id)
		if status.Status != wantStatus || status.CompletedAt == nil {
			t.Fatalf("%s status: %#v", id, status)
		}
		for _, file := range artworkFiles {
			want := ""
			if wantStatus == "ready" {
				data, err := os.ReadFile(filepath.Join(assets, file.name))
				if err == nil {
					want = fmt.Sprintf("%x", sha256.Sum256(data))
				} else if !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			if got := status.Artifacts["artwork_sha256:"+file.name]; got != want {
				t.Errorf("%s %s digest: got %q, want %q", id, file.name, got, want)
			}
		}
	}
	check := func(splash, banner, panel []byte) {
		t.Helper()
		var received DesktopConfig
		data, err := os.ReadFile(filepath.Join(output, "actual.json"))
		if err != nil || json.Unmarshal(data, &received) != nil {
			t.Fatalf("missing generator config: %v, %s", err, data)
		}
		if received.Styling["splashArtwork"] != (splash != nil) || received.Styling["splashAccentColor"] != "#00ff88" || received.Features["splash"] != false {
			t.Fatalf("wrong generator input: %v, %v", received.Styling, received.Features)
		}
		for name, want := range map[string][]byte{
			"splash.png": splash, "installerHeader.bmp": banner, "installerSidebar.bmp": panel,
			"icon.png": []byte("existing icon"), "notes.txt": nil,
		} {
			got, err := os.ReadFile(filepath.Join(assets, name))
			if want == nil && !os.IsNotExist(err) || want != nil && (err != nil || !bytes.Equal(got, want)) {
				t.Errorf("%s: got %d bytes (%v), want %d", name, len(got), err, len(want))
			}
		}
	}
	generate("initial", "ready")
	check(rgb, header, sidebar)

	t.Setenv("ART_EDIT", "")
	putArtwork(t, splashPath, rgba)
	generate("replacement", "ready")
	check(rgba, header, sidebar)

	putArtwork(t, splashPath, []byte("broken"))
	generate("invalid", "failed")
	status, _ := builds.Get("invalid")
	if status.Artifacts["derived_config_sha256"] != "" || !strings.Contains(strings.Join(status.ErrorLog, " "), "splash.png") {
		t.Fatalf("invalid artwork should stop before config generation: %#v", status)
	}
	check(rgba, header, sidebar)

	for _, name := range []string{"splash.png", "installerHeader.bmp"} {
		if err := os.Remove(filepath.Join(source, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ART_FAIL", "yes")
	generate("template-failed", "failed")
	got, err := os.ReadFile(filepath.Join(assets, "splash.png"))
	if err != nil || !bytes.Equal(got, rgba) {
		t.Fatalf("failed template run changed previous artwork: %v", err)
	}
	t.Setenv("ART_FAIL", "")
	generate("sidebar-only", "ready")
	check(nil, nil, sidebar)

	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	generate("defaults", "ready")
	check(nil, nil, nil)
}

func TestDesktopArtworkUsesAppNameAndProtectsLinkedOutput(t *testing.T) {
	root, output := t.TempDir(), t.TempDir()
	const name = "installerHeader.bmp"
	header := sampleBMP(150, 57)
	putArtwork(t, filepath.Join(root, "scenarios", "demo", "ui", "desktop", name), header)
	external := filepath.Join(root, "original")
	putArtwork(t, external, []byte("keep me"))
	target := filepath.Join(output, "assets", name)
	if err := os.Mkdir(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	service := &DefaultService{vrooliRoot: root}
	cfg := &DesktopConfig{AppName: "demo", OutputPath: output}
	art, err := service.prepareDesktopArtwork(cfg)
	if err != nil || cfg.Styling["splashArtwork"] != false {
		t.Fatalf("header-only config: %v, %v", cfg.Styling, err)
	}
	// A link may appear between validation and publication.
	if err := os.Symlink(external, target); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := art.sync(output); err == nil {
		t.Fatal("publication followed a symlink")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(external, target); err != nil {
		t.Skipf("hard link unavailable: %v", err)
	}
	if err := art.sync(output); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, header) {
		t.Fatalf("header was not staged: %v", err)
	}
	if got, err := os.ReadFile(external); err != nil || string(got) != "keep me" {
		t.Fatalf("changed external file: %q, %v", got, err)
	}
}

func TestDesktopArtworkRejectsMalformedInputs(t *testing.T) {
	rect := image.Rect(0, 0, 1040, 480)
	valid := encodeArtworkPNG(t, image.NewNRGBA(rect))
	badBMP := func(offset int, value byte) []byte {
		b := sampleBMP(150, 57)
		b[offset] = value
		return b
	}
	for _, tc := range []struct {
		label, file string
		data        []byte
	}{
		{"empty", "splash.png", nil},
		{"wrong size", "splash.png", encodeArtworkPNG(t, image.NewNRGBA(image.Rect(0, 0, 1, 1)))},
		{"grayscale", "splash.png", encodeArtworkPNG(t, image.NewGray(rect))},
		{"truncated PNG", "splash.png", valid[:len(valid)-12]},
		{"too large", "splash.png", append(valid, make([]byte, 2<<20)...)},
		{"wrong dimensions", "installerSidebar.bmp", sampleBMP(150, 57)},
		{"missing header", "installerHeader.bmp", []byte("BM")},
		{"wrong depth", "installerHeader.bmp", badBMP(28, 32)},
		{"compressed", "installerHeader.bmp", badBMP(30, 1)},
		{"bad offset", "installerHeader.bmp", badBMP(13, 255)},
		{"header overlaps pixels", "installerHeader.bmp", badBMP(10, 50)},
		{"truncated pixels", "installerHeader.bmp", sampleBMP(150, 57)[:55]},
	} {
		t.Run(tc.label, func(t *testing.T) {
			root := t.TempDir()
			putArtwork(t, filepath.Join(root, "scenarios", "demo", "ui", "desktop", tc.file), tc.data)
			if _, err := readDesktopArtwork(root, "demo"); err == nil || !strings.Contains(err.Error(), tc.file) {
				t.Fatalf("expected error naming %s, got %v", tc.file, err)
			}
		})
	}
}

func TestDesktopArtworkRejectsLinksAndTraversal(t *testing.T) {
	root := t.TempDir()
	if _, err := readDesktopArtwork(root, "../demo"); err == nil {
		t.Fatal("accepted a scenario path")
	}
	for _, link := range []string{
		"scenarios/demo", "scenarios/demo/ui", "scenarios/demo/ui/desktop", "scenarios/demo/ui/desktop/splash.png",
		"output", "output/assets", "output/assets/splash.png",
	} {
		t.Run(link, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, link)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), path); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			s := &DefaultService{vrooliRoot: root}
			if _, err := s.prepareDesktopArtwork(&DesktopConfig{AppName: "demo", OutputPath: filepath.Join(root, "output")}); err == nil {
				t.Fatal("accepted linked path")
			}
		})
	}
}
