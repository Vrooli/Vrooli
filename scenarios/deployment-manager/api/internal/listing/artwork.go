package listing

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/desktopicon"
)

// Artwork previews applied source files. It cannot prove which icon shipped.
// It is intentionally absent from the listing table. A later icon apply is visible
// on the next read without copying brand assets into the deployment UI bundle.
type Artwork struct {
	Desktop     string   `json:"desktop,omitempty"`
	DesktopIcon string   `json:"desktop_icon,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Colors      []string `json:"colors,omitempty"`
}

// ScenarioArtwork looks up the applied sources for a validated scenario ID.
func ScenarioArtwork(app string) Artwork {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil || !slug.MatchString(app) {
		return Artwork{}
	}
	return ReadArtwork(repocontract.ScenarioRoot(root, app))
}

// ReadArtwork checks the artwork under one scenario directory.
func ReadArtwork(dir string) Artwork {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Artwork{}
	}
	defer root.Close()
	webRaw, webErr := sourceBytes(root, "ui/public/public/icon-512.png")
	result := webPreview(webRaw)
	// Match the generator's precedence. A rejected desktop source stops
	// generation even when the web icon looks fine.
	raw, err := sourceBytes(root, "platforms/electron/assets/icon.png")
	dedicated := !errors.Is(err, os.ErrNotExist)
	if !dedicated {
		raw, err = webRaw, webErr
	}
	if err != nil {
		return result
	}
	if _, err := desktopicon.Decode(raw, "source", 0); err != nil {
		result.Desktop = "invalid"
	} else if dedicated {
		result.Desktop = "dedicated"
		result.DesktopIcon = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	} else if result.Icon != "" {
		result.Desktop = "web"
	}
	return result
}

func sourceBytes(root *os.Root, path string) ([]byte, error) {
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return nil, fmt.Errorf("unsupported preview file")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("unsupported preview file")
	}
	return io.ReadAll(io.LimitReader(f, 2<<20))
}

func webPreview(raw []byte) Artwork {
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 512 || cfg.Height != 512 {
		return Artwork{}
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return Artwork{}
	}

	return iconArtwork(img, raw)
}

func iconArtwork(img image.Image, raw []byte) Artwork {
	// Derive contrasting preview swatches from the actual icon's most frequent
	// opaque colour. These are editorial suggestions, never brand declarations.
	counts := map[[3]uint8]int{}
	var base, pale [3]uint8
	paleCount := 0
	for y := 0; y < 512; y += 4 {
		for x := 0; x < 512; x += 4 {
			r, g, b, a := img.At(x, y).RGBA()
			if a != 65535 {
				continue
			}
			key := [3]uint8{uint8((r >> 8) & 255), uint8((g >> 8) & 255), uint8((b >> 8) & 255)}
			counts[key]++
			// Use a real light foreground when the mark supplies one. Each channel
			// stays above 208 for contrast with the dark poster lettering.
			if min(key[0], key[1], key[2]) >= 208 && counts[key] > paleCount {
				pale, paleCount = key, counts[key]
			}
			if counts[key] > counts[base] {
				base = key
			}
		}
	}
	if len(counts) == 0 {
		return Artwork{}
	}
	// Keep dark tiles intact. Scale brighter tiles proportionally so a
	// saturated brand retains its hue and white text stays readable.
	dark, light := base, pale
	peak := max(int(base[0]), int(base[1]), int(base[2]), 80)
	for i, c := range base {
		dark[i] = uint8(int(c) * 80 / peak)
		if paleCount < 32 {
			light[i] = 208 + c/6
		}
	}
	return Artwork{Icon: "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw), Colors: []string{fmt.Sprintf("#%X", dark), fmt.Sprintf("#%X", light), "#FFDA60"}}
}
