package generation

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
)

// Default installer artwork gives every generated Windows installer a shared,
// scenario-branded header and sidebar. Scenario files in ui/desktop replace
// these individually; no text is drawn into the artwork.
func ensureDefaultInstallerArtwork(service *DefaultService, config *DesktopConfig, artwork desktopArtwork, status *BuildStatus) error {
	missing := make([]string, 0, 2)
	for _, file := range artworkFiles {
		if file.name == splashPNG {
			continue
		}
		if artwork[file.name] == nil {
			missing = append(missing, file.name)
		}
	}
	if len(missing) == 0 || strings.TrimSpace(config.OutputPath) == "" {
		return nil
	}
	icon, _, err := resolveScenarioIcon(service.vrooliRoot, config.sourceScenarioName(), config.OutputPath, config.Icon)
	if err != nil {
		// Icon sync owns the missing-icon failure. Leave packager defaults rather
		// than blocking an otherwise usable generated project here.
		return nil
	}
	styling, err := desktopStylingFromConfig(config)
	if err != nil {
		return err
	}
	rendered, err := renderDefaultInstallerArtwork(styling, icon)
	if err != nil {
		return err
	}
	for _, name := range missing {
		if err := validateDefaultArtwork(name, rendered[name]); err != nil {
			return fmt.Errorf("generated default artwork is invalid: %w", err)
		}
	}
	dir, err := openDesktopAssets(config.OutputPath)
	if err != nil {
		return err
	}
	defer dir.Close()
	written := make([]string, 0, len(missing))
	for _, name := range missing {
		if err := writeDesktopAsset(dir, name, rendered[name]); err != nil {
			return err
		}
		written = append(written, name)
	}
	if len(written) > 0 && status.Artifacts != nil {
		status.Artifacts["default_artwork"] = strings.Join(written, ",")
		for _, name := range written {
			status.Artifacts["artwork_sha256:"+name] = fmt.Sprintf("%x", sha256.Sum256(rendered[name]))
		}
	}
	return nil
}

func renderDefaultInstallerArtwork(styling map[string]string, icon image.Image) (map[string][]byte, error) {
	start, err := parseDesktopColor(styling["splashBackgroundStart"])
	if err != nil {
		return nil, err
	}
	end, err := parseDesktopColor(styling["splashBackgroundEnd"])
	if err != nil {
		return nil, err
	}
	accent, err := parseDesktopColor(styling["splashAccentColor"])
	if err != nil {
		return nil, err
	}
	header := image.NewNRGBA(image.Rect(0, 0, 150, 57))
	drawInstallerGradient(header, start, end, true)
	drawInstallerAccent(header, accent, true)
	drawInstallerIcon(header, icon, 9, 8, 40)

	sidebar := image.NewNRGBA(image.Rect(0, 0, 164, 314))
	drawInstallerGradient(sidebar, start, end, false)
	drawInstallerAccent(sidebar, accent, false)
	drawInstallerIcon(sidebar, icon, 30, 100, 104)

	return map[string][]byte{
		"installerHeader.bmp":  encodeInstallerBMP(header),
		"installerSidebar.bmp": encodeInstallerBMP(sidebar),
	}, nil
}

func drawInstallerGradient(dst *image.NRGBA, start, end color.NRGBA, horizontal bool) {
	bounds := dst.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			t := float64(y) / float64(positiveSpan(height-1))
			if horizontal {
				t = float64(x) / float64(positiveSpan(width-1))
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(float64(start.R) + (float64(end.R)-float64(start.R))*t),
				G: uint8(float64(start.G) + (float64(end.G)-float64(start.G))*t),
				B: uint8(float64(start.B) + (float64(end.B)-float64(start.B))*t),
				A: 255,
			})
		}
	}
}

func drawInstallerAccent(dst *image.NRGBA, accent color.NRGBA, horizontal bool) {
	bounds := dst.Bounds()
	if horizontal {
		for y := bounds.Dy() - 4; y < bounds.Dy(); y++ {
			for x := 0; x < bounds.Dx(); x++ {
				dst.SetNRGBA(x, y, accent)
			}
		}
		return
	}
	for y := 0; y < 6; y++ {
		for x := 0; x < bounds.Dx(); x++ {
			dst.SetNRGBA(x, y, accent)
		}
	}
}

func drawInstallerIcon(dst *image.NRGBA, icon image.Image, x, y, size int) {
	scaled := scaleNearest(icon, size, size)
	rect := image.Rect(x, y, x+size, y+size)
	draw.Draw(dst, rect, scaled, image.Point{}, draw.Over)
}

func encodeInstallerBMP(src image.Image) []byte {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	stride := (width*3 + 3) &^ 3
	data := make([]byte, 54+stride*height)
	copy(data, "BM")
	le := binary.LittleEndian
	le.PutUint32(data[2:], uint32(len(data)))
	le.PutUint32(data[10:], 54)
	le.PutUint32(data[14:], 40)
	le.PutUint32(data[18:], uint32(width))
	le.PutUint32(data[22:], uint32(height))
	le.PutUint16(data[26:], 1)
	le.PutUint16(data[28:], 24)
	le.PutUint32(data[34:], uint32(stride*height))
	for y := 0; y < height; y++ {
		row := data[54+(height-1-y)*stride:]
		for x := 0; x < width; x++ {
			c := color.NRGBAModel.Convert(src.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			row[x*3] = c.B
			row[x*3+1] = c.G
			row[x*3+2] = c.R
		}
	}
	return data
}

// validateDefaultArtwork is used by tests and callers that want to check the
// generated bytes against the same contract as scenario artwork.
func validateDefaultArtwork(name string, data []byte) error {
	for _, file := range artworkFiles {
		if file.name != name {
			continue
		}
		if err := file.validate(data); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
	return fmt.Errorf("unknown artwork %q", name)
}

func positiveSpan(value int) int {
	if value < 1 {
		return 1
	}
	return value
}
