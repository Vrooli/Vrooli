package generation

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	repo "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/brandlock"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/desktopicon"
)

// desktopWindowsIcon is the multi-resolution Windows icon shared by the
// electron-builder executable, installer/uninstaller and runtime window icon.
const desktopWindowsIcon = "icon.ico"

// iconTargets maps a desktop asset filename to its exact pixel size.
var iconTargets = []struct {
	Name string
	Size int
}{
	{"icon.png", 512},
	{"icon-1024x1024.png", 1024},
	{"icon-512x512.png", 512},
	{"icon-256x256.png", 256},
	{"icon-128x128.png", 128},
	{"icon-64x64.png", 64},
	{"icon-48x48.png", 48},
	{"icon-32x32.png", 32},
	{"icon-16x16.png", 16},
}

// DefaultIconSyncer is the default implementation of IconSyncer.
type DefaultIconSyncer struct {
	vrooliRoot string
}

// NewIconSyncer creates a new icon syncer.
func NewIconSyncer(vrooliRoot string) *DefaultIconSyncer {
	return &DefaultIconSyncer{vrooliRoot: vrooliRoot}
}

// resolveScenarioIcon resolves the same icon sources for generation and for
// the shared installer artwork. A custom replacement stays authoritative.
func resolveScenarioIcon(vrooliRoot, scenario, outputDir, custom string) (image.Image, string, error) {
	assetsDir := filepath.Join(outputDir, "assets")
	root := repo.ScenarioRoot(vrooliRoot, scenario)
	brandIcon := filepath.Join(root, "platforms", "electron", "assets", "icon.png")
	master := filepath.Join(root, brandlock.Master)
	if custom == "" {
		if _, err := os.Stat(root); err == nil {
			if err = brandlock.Verify(root); err != nil {
				return nil, "", err
			}
		}
	}
	candidates := []string{
		master,
		brandIcon,
		filepath.Join(root, "ui", "public", "public", "icon-512.png"),
	}
	if outputDir != "" {
		candidates = append(candidates,
			filepath.Join(assetsDir, "icon.png"),
			filepath.Join(outputDir, "renderer", "manifest-icon-512.maskable.png"),
			filepath.Join(outputDir, "renderer", "apple-icon-180.png"),
		)
	}
	candidates = append(candidates, filepath.Join(root, "ui", "dist", "manifest-icon-512.maskable.png"))
	if custom != "" {
		candidates = []string{custom}
	}
	var decoded image.Image
	var srcPath string
	var err error
	for _, path := range candidates {
		decoded, err = desktopicon.Read(path, 0)
		if err == nil {
			srcPath = path
			break
		}
		if !os.IsNotExist(err) {
			return nil, "", err
		}
	}
	if decoded == nil {
		return nil, "", fmt.Errorf("missing desktop icon for %s: deliver an approved icon in Brand Manager or supply a square PNG: %w", scenario, err)
	}
	return decoded, srcPath, nil
}

// SyncIcons refreshes every size from the delivered master or a custom source.
// Older Electron projects can still supply individually tuned glyphs.
func (s *DefaultIconSyncer) SyncIcons(scenario, outputDir, custom string, logf func(string, map[string]interface{})) error {
	assetsDir := filepath.Join(outputDir, "assets")
	root := repo.ScenarioRoot(s.vrooliRoot, scenario)
	brandIcon := filepath.Join(root, "platforms", "electron", "assets", "icon.png")
	decoded, srcPath, err := resolveScenarioIcon(s.vrooliRoot, scenario, outputDir, custom)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return fmt.Errorf("create assets dir: %w", err)
	}
	for _, target := range iconTargets {
		dst := filepath.Join(assetsDir, target.Name)
		if custom == "" && srcPath != filepath.Join(root, brandlock.Master) {
			source := filepath.Join(filepath.Dir(srcPath), target.Name)
			// Carry size-specific marks to staged builds, including small glyphs.
			if srcPath == brandIcon && source != dst {
				if _, err := desktopicon.Read(source, target.Size); err == nil {
					data, err := os.ReadFile(source)
					if err != nil {
						return err
					}
					if current, err := os.ReadFile(dst); err == nil && bytes.Equal(current, data) {
						continue
					}
					if err := os.WriteFile(dst, data, 0644); err != nil {
						return err
					}
					continue
				}
			} else if _, err := desktopicon.Read(dst, target.Size); err == nil {
				continue
			}
		}
		scaled := scaleNearest(decoded, target.Size, target.Size)
		var buf bytes.Buffer
		if err := png.Encode(&buf, scaled); err != nil {
			return fmt.Errorf("encode %s: %w", target.Name, err)
		}
		if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", target.Name, err)
		}
	}

	if err := syncWindowsIcon(assetsDir, decoded); err != nil {
		return err
	}

	if logf != nil {
		logf("info", map[string]interface{}{
			"msg":       "synced scenario icon into desktop assets",
			"scenario":  scenario,
			"source":    srcPath,
			"assetsDir": assetsDir,
		})
	}
	return nil
}

// syncWindowsIcon builds assets/icon.ico from the exact-size PNG siblings so
// installer, shortcuts, executable, taskbar and uninstaller share one icon.
func syncWindowsIcon(assetsDir string, fallback image.Image) error {
	images := make(map[int]image.Image, len(desktopicon.WindowsICOSizes))
	for _, size := range desktopicon.WindowsICOSizes {
		var imageName string
		for _, target := range iconTargets {
			if target.Size == size {
				imageName = target.Name
				break
			}
		}
		if imageName != "" {
			if img, err := desktopicon.Read(filepath.Join(assetsDir, imageName), size); err == nil {
				images[size] = img
				continue
			}
		}
		images[size] = scaleNearest(fallback, size, size)
	}
	data, err := desktopicon.EncodeICO(images)
	if err != nil {
		return fmt.Errorf("encode %s: %w", desktopWindowsIcon, err)
	}
	dst := filepath.Join(assetsDir, desktopWindowsIcon)
	if current, err := os.ReadFile(dst); err == nil && bytes.Equal(current, data) {
		return nil
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", desktopWindowsIcon, err)
	}
	return nil
}

// scaleNearest scales src to w×h with nearest-neighbour sampling. It needs no
// external resize tool, so desktop packaging works on any host.
func scaleNearest(src image.Image, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw == 0 || sh == 0 {
		return dst
	}
	for y := 0; y < h; y++ {
		sy := b.Min.Y + y*sh/h
		for x := 0; x < w; x++ {
			sx := b.Min.X + x*sw/w
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA))
		}
	}
	return dst
}
