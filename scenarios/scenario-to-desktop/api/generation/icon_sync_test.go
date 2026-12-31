package generation

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/packages/delivery-ramp-go/desktopicon"
)

func writeTestPNG(t *testing.T, path string, w, h int, c color.NRGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIconSyncWritesExactSizesAndKeepsCorrectAssets(t *testing.T) {
	root := t.TempDir()
	scenario := "demo"
	// brand-manager-applied electron source.
	srcDir := filepath.Join(root, "scenarios", scenario, "platforms", "electron", "assets")
	writeTestPNG(t, filepath.Join(srcDir, "icon.png"), 512, 512, color.NRGBA{20, 40, 80, 255})

	glyph := filepath.Join(srcDir, "icon-16x16.png")
	writeTestPNG(t, glyph, 16, 16, color.NRGBA{250, 20, 35, 255})
	outputDir := t.TempDir()
	syncer := NewIconSyncer(root)
	if err := syncer.SyncIcons(scenario, outputDir, "", nil); err != nil {
		t.Fatalf("sync: %v", err)
	}

	assetsDir := filepath.Join(outputDir, "assets")
	for _, target := range iconTargets {
		if _, err := desktopicon.Read(filepath.Join(assetsDir, target.Name), target.Size); err != nil {
			t.Fatalf("%s is not %dx%d", target.Name, target.Size, target.Size)
		}
	}
	// The old bug wrote one image under every name; a correct set differs by size.
	p512, _ := os.ReadFile(filepath.Join(assetsDir, "icon-512x512.png"))
	p16, _ := os.ReadFile(filepath.Join(assetsDir, "icon-16x16.png"))
	want, err := os.ReadFile(glyph)
	if err != nil || !bytes.Equal(p16, want) {
		t.Fatal("small Brand Manager glyph missing from staged build")
	}
	if bytes.Equal(p512, p16) {
		t.Fatal("512 and 16 icons must not be byte-identical")
	}

	// A second sync over correct assets writes nothing (idempotent).
	before, _ := os.ReadFile(filepath.Join(assetsDir, "icon-32x32.png"))
	if err := syncer.SyncIcons(scenario, outputDir, "", nil); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(assetsDir, "icon-32x32.png"))
	if !bytes.Equal(before, after) {
		t.Fatal("a correct asset was overwritten on re-sync")
	}
}

func TestIconSyncReplacesPlaceholder(t *testing.T) {
	root := t.TempDir()
	scenario := "demo"
	writeTestPNG(t, filepath.Join(root, "scenarios", scenario, "ui", "public", "public", "icon-512.png"), 512, 512, color.NRGBA{20, 40, 80, 255})

	outputDir := t.TempDir()
	assetsDir := filepath.Join(outputDir, "assets")
	// Seed an unreadable legacy asset under the 16x16 name.
	placeholder := bytes.Repeat([]byte{0x80}, 663)
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "icon-16x16.png"), placeholder, 0o644); err != nil {
		t.Fatal(err)
	}

	syncer := NewIconSyncer(root)
	if err := syncer.SyncIcons(scenario, outputDir, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := desktopicon.Read(filepath.Join(assetsDir, "icon-16x16.png"), 16); err != nil {
		t.Fatal("placeholder 16x16 was not replaced with an exact 16x16 icon")
	}
}
func TestRejectFlatCustomIcon(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "grey.png")
	img := image.NewGray(image.Rect(0, 0, 512, 512))
	for i := range img.Pix {
		img.Pix[i] = 139
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if err := NewIconSyncer(root).SyncIcons("demo", root, file, nil); err == nil {
		t.Fatal("accepted a flat grey PNG")
	}
}

func TestDeliveredMasterReplacesStaleDesktopSizes(t *testing.T) {
	root, output := t.TempDir(), t.TempDir()
	writeTestPNG(t, filepath.Join(root, "scenarios", "demo", "ui", "public", "mobile-icon.png"), 1024, 1024, color.NRGBA{222, 122, 40, 255})
	old := filepath.Join(output, "assets", "icon-32x32.png")
	writeTestPNG(t, old, 32, 32, color.NRGBA{120, 60, 20, 255})
	if err := NewIconSyncer(root).SyncIcons("demo", output, "", nil); err != nil {
		t.Fatal(err)
	}
	img, err := desktopicon.Read(old, 32)
	if err != nil {
		t.Fatal(err)
	}
	if red, _, _, _ := img.At(2, 2).RGBA(); red>>8 != 222 {
		t.Fatal("staged glyph was not updated")
	}
}

func TestDesktopRejectsLostBrandReceipt(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "demo")
	writeTestPNG(t, filepath.Join(dir, "ui", "public", "mobile-icon.png"), 1024, 1024, color.NRGBA{233, 122, 88, 255})
	if err := os.Mkdir(filepath.Join(dir, ".vrooli"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".vrooli", "service.json"), []byte(`{"branding":{"brand":"books","version":5}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveScenarioIcon(root, "demo", "", ""); err == nil {
		t.Fatal("used an unverified icon after the receipt was deleted")
	}
}
