package delivery

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/vrooli/repo-contract-go/brandlock"
	"golang.org/x/image/draw"
)

const public = "ui/public/public/"

// Firefox picks the last favicon even when its media query does not match.
// Ship a single opaque fallback and switch its URL on theme changes.
//
//go:embed brand-tab.js
var tabScript []byte

func decode(url string) (image.Image, error) {
	encoded, ok := strings.CutPrefix(url, "data:image/png;base64,")
	if !ok {
		return nil, errors.New("approved artwork needs a PNG data URL")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != cfg.Height || cfg.Width < 16 || cfg.Width > 4096 {
		return nil, errors.New("expected square PNG artwork between 16 and 4096 pixels")
	}
	return png.Decode(bytes.NewReader(raw))
}

func render(icon, dark string) (map[string][]byte, error) {
	src, err := decode(icon)
	if err != nil {
		return nil, err
	}
	night := src
	if dark != "" {
		night, err = decode(dark)
		if err != nil {
			return nil, err
		}
	}
	dayBG, err := backdrop(src, false)
	if err != nil {
		return nil, err
	}
	nightBG, err := backdrop(night, true)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{public + "brand-tab.js": tabScript}
	for _, target := range []struct {
		path string
		size int
	}{
		{brandlock.Master, 1024}, {public + "favicon-32.png", 32}, {public + "favicon-dark.png", 32},
		{public + "apple-touch-icon.png", 180}, {public + "icon-192.png", 192}, {public + "icon-512.png", 512}, {public + "maskable-icon-512.png", 512}, {public + "og-image.png", 512},
	} {
		canvas, dest := placement(target.path, target.size)
		img := image.NewRGBA(canvas)
		bg := dayBG
		art := src
		if target.path == public+"favicon-dark.png" {
			art = night
			bg = nightBG
		}
		draw.Draw(img, canvas, image.NewUniform(bg), image.Point{}, draw.Src)
		draw.CatmullRom.Scale(img, dest, art, art.Bounds(), draw.Over, nil)
		var buf bytes.Buffer
		if err = png.Encode(&buf, img); err != nil {
			return nil, err
		}
		files[target.path] = buf.Bytes()
	}
	return files, nil
}

// Pick a contrasting plate for transparent artwork. Fully opaque pixels remain
// unchanged. Premultiplied channels weight edge pixels by their coverage.
func backdrop(src image.Image, night bool) (color.RGBA, error) {
	var luma, weight uint64
	b := src.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, blue, a := src.At(x, y).RGBA()
			luma += uint64(21*r + 72*g + 7*blue)
			weight += uint64(a)
		}
	}
	if weight == 0 {
		return color.RGBA{}, errors.New("approved artwork is fully transparent")
	}
	threshold := uint64(38)
	if night {
		threshold = 55
	}
	if luma < threshold*weight {
		return color.RGBA{244, 246, 249, 255}, nil
	}
	return color.RGBA{24, 30, 42, 255}, nil
}

func placement(file string, size int) (image.Rectangle, image.Rectangle) {
	canvas := image.Rect(0, 0, size, size)
	dest := canvas
	if file == public+"maskable-icon-512.png" {
		// A 288px square fits inside the central 80% safe circle.
		dest = canvas.Inset(112)
	}
	if file == public+"og-image.png" {
		canvas = image.Rect(0, 0, 1200, 630)
		dest = dest.Add(image.Pt(344, 59))
	}

	return canvas, dest
}
