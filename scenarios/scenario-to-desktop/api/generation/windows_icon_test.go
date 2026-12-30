package generation

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/delivery-ramp-go/desktopicon"
)

type icoEntry struct {
	size int
	kind string // "png" or "dib"
	data []byte
}

func readICO(t *testing.T, data []byte) map[int]icoEntry {
	t.Helper()
	if len(data) < 6 || data[0] != 0 || data[1] != 0 || data[2] != 1 || data[3] != 0 {
		t.Fatalf("not an ICO header: %x", data[:min(len(data), 6)])
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	entries := make(map[int]icoEntry, count)
	for i := 0; i < count; i++ {
		pos := 6 + i*16
		if pos+16 > len(data) {
			t.Fatalf("truncated ICO entry %d", i)
		}
		size := int(data[pos])
		if size == 0 {
			size = 256
		}
		if int(data[pos+1]) != size && !(int(data[pos+1]) == 0 && size == 256) {
			t.Fatalf("ICO entry %d height does not match width %d", i, size)
		}
		length := int(binary.LittleEndian.Uint32(data[pos+8:]))
		offset := int(binary.LittleEndian.Uint32(data[pos+12:]))
		if offset < 6 || offset+length > len(data) {
			t.Fatalf("ICO entry %d out of bounds", i)
		}
		payload := data[offset : offset+length]
		kind := "dib"
		if bytes.HasPrefix(payload, []byte("\x89PNG\r\n\x1a\n")) {
			kind = "png"
		}
		entries[size] = icoEntry{size: size, kind: kind, data: payload}
	}
	return entries
}

func cornerArt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			c := color.NRGBA{240, 30, 40, 255}
			if x >= 256 && y >= 256 {
				c = color.NRGBA{20, 90, 220, 255}
			}
			img.SetNRGBA(x, y, c)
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

func TestSyncIconsBuildsWindowsICOFromExistingScenarioArt(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()
	cornerArt(t, filepath.Join(root, "scenarios", "demo", "ui", "public", "public", "icon-512.png"))

	if err := NewIconSyncer(root).SyncIcons("demo", outputDir, "", nil); err != nil {
		t.Fatalf("sync: %v", err)
	}

	assetsDir := filepath.Join(outputDir, "assets")
	for _, target := range iconTargets {
		if _, err := desktopicon.Read(filepath.Join(assetsDir, target.Name), target.Size); err != nil {
			t.Fatalf("%s is not %dx%d: %v", target.Name, target.Size, target.Size, err)
		}
	}

	icoBytes, err := os.ReadFile(filepath.Join(assetsDir, desktopWindowsIcon))
	if err != nil {
		t.Fatal(err)
	}
	entries := readICO(t, icoBytes)
	wantSizes := map[int]bool{16: true, 24: true, 32: true, 48: true, 64: true, 128: true, 256: true}
	if len(entries) != len(wantSizes) {
		t.Fatalf("ICO has %d entries, want %d", len(entries), len(wantSizes))
	}
	for size := range wantSizes {
		entry, ok := entries[size]
		if !ok {
			t.Fatalf("ICO missing %dx%d entry", size, size)
		}
		if size == 256 {
			if entry.kind != "png" {
				t.Fatalf("ICO 256 entry is %s, want PNG", entry.kind)
			}
			decoded, err := png.Decode(bytes.NewReader(entry.data))
			if err != nil {
				t.Fatal(err)
			}
			cfg, _ := png.DecodeConfig(bytes.NewReader(entry.data))
			if cfg.Width != 256 || cfg.Height != 256 {
				t.Fatalf("ICO 256 PNG is %dx%d", cfg.Width, cfg.Height)
			}
			sized, err := desktopicon.Read(filepath.Join(assetsDir, "icon-256x256.png"), 256)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(pixel(decoded, 0, 0), pixel(sized, 0, 0)) ||
				!bytes.Equal(pixel(decoded, 255, 255), pixel(sized, 255, 255)) {
				t.Fatal("ICO 256 entry does not match the staged scenario icon")
			}
			continue
		}
		if entry.kind != "dib" {
			t.Fatalf("ICO %d entry is %s, want BMP DIB", size, entry.kind)
		}
		le := binary.LittleEndian
		if len(entry.data) < 40 || le.Uint32(entry.data[0:]) != 40 ||
			le.Uint32(entry.data[4:]) != uint32(size) || le.Uint32(entry.data[8:]) != uint32(size*2) ||
			le.Uint16(entry.data[12:]) != 1 || le.Uint16(entry.data[14:]) != 32 || le.Uint32(entry.data[16:]) != 0 {
			t.Fatalf("ICO %d DIB header is not 32-bit BI_RGB", size)
		}
		// DIB rows are bottom-up: top-left of the image is the last row.
		stride := size * 4
		if !bytes.Equal(entry.data[40+(size-1)*stride:][:4], []byte{40, 30, 240, 255}) {
			t.Fatalf("ICO %d top-left pixel = %v, want source red", size, entry.data[40+(size-1)*stride:][:4])
		}
		bottomRight := entry.data[40+(size-1)*4:]
		if !bytes.Equal(bottomRight[:4], []byte{220, 90, 20, 255}) {
			t.Fatalf("ICO %d bottom-right pixel = %v, want source blue", size, bottomRight[:4])
		}
	}

	// Re-syncing correct assets must not rewrite the ICO.
	if err := NewIconSyncer(root).SyncIcons("demo", outputDir, "", nil); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(assetsDir, desktopWindowsIcon))
	if err != nil || !bytes.Equal(icoBytes, again) {
		t.Fatal("icon.ico was rewritten on an idempotent sync")
	}
}

func pixel(img image.Image, x, y int) []byte {
	c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	return []byte{c.R, c.G, c.B, c.A}
}

func TestSyncIconsFallsBackToStagedDesktopArt(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()
	cornerArt(t, filepath.Join(outputDir, "assets", "icon.png"))

	if err := NewIconSyncer(root).SyncIcons("demo", outputDir, "", nil); err != nil {
		t.Fatalf("fallback sync: %v", err)
	}
	icoBytes, err := os.ReadFile(filepath.Join(outputDir, "assets", desktopWindowsIcon))
	if err != nil || len(readICO(t, icoBytes)) != 7 {
		t.Fatalf("staged-art fallback did not produce the 7-size Windows icon: %v", err)
	}

	missingRoot := t.TempDir()
	if err := NewIconSyncer(missingRoot).SyncIcons("demo", t.TempDir(), "", nil); err == nil || !strings.Contains(err.Error(), "missing desktop icon") {
		t.Fatalf("missing icon error = %v, want explicit failure instead of a default Electron icon", err)
	}
}

func TestGeneratorWindowsIconContractHasNoDrift(t *testing.T) {
	templateBytes, err := os.ReadFile(filepath.Join("..", "..", "templates", "vanilla", "package.json.template"))
	if err != nil {
		t.Fatal(err)
	}
	template := string(templateBytes)
	for _, want := range []string{
		`"icon": "assets/icon.ico"`,
		`"installerIcon": "assets/icon.ico"`,
		`"icon": "assets/icon.png"`,
	} {
		if !strings.Contains(template, want) {
			t.Fatalf("package.json.template missing %s", want)
		}
	}
	if strings.Contains(template, `"uninstallerIcon"`) {
		t.Fatal("package.json.template must not configure nsis.uninstallerIcon; it emits an unmeasured uninstallerIcon.ico")
	}
	winBlock := regexp.MustCompile(`(?s)"win":\s*\{(.*?)\n    \}`).FindStringSubmatch(template)
	if winBlock == nil || !strings.Contains(winBlock[1], `"icon": "assets/icon.ico"`) {
		t.Fatal("Windows executable icon is not assets/icon.ico")
	}
	nsisBlock := regexp.MustCompile(`(?s)"nsis":\s*\{(.*?)\n    \}`).FindStringSubmatch(template)
	if nsisBlock == nil || !strings.Contains(nsisBlock[1], `"installerIcon": "assets/icon.ico"`) {
		t.Fatal("NSIS installerIcon is not assets/icon.ico")
	}
	if strings.Contains(nsisBlock[1], "uninstallerIcon") {
		t.Fatal("NSIS block must not request uninstallerIcon")
	}
	includeBytes, err := os.ReadFile(filepath.Join("..", "..", "templates", "vanilla", "scripts", "installer.nsh"))
	if err != nil {
		t.Fatal(err)
	}
	include := string(includeBytes)
	for _, want := range []string{"!ifdef UNINSTALLER_ICON", "!error", "nsis.uninstallerIcon", "MUI_UNICON"} {
		if !strings.Contains(include, want) {
			t.Fatalf("installer.nsh missing uninstallerIcon guard text %q", want)
		}
	}
	mainBytes, err := os.ReadFile(filepath.Join("..", "..", "templates", "vanilla", "main.ts"))
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`process\.platform === "win32"[^\n]*path\.join\(iconPath, "([^"]+)"\)`).FindStringSubmatch(string(mainBytes))
	if match == nil || match[1] != desktopWindowsIcon {
		t.Fatalf("runtime win32 icon = %v, want %s", match, desktopWindowsIcon)
	}
	if got := desktopicon.WindowsICOSizes; len(got) != 7 || got[0] != 16 || got[6] != 256 {
		t.Fatalf("Windows ICO sizes drifted: %v", got)
	}
}
