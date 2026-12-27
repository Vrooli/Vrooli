package ops

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/disintegration/imaging"
)

const printPrepMaxPixels = 100_000_000

// printPrepRun resamples to the exact physical box at the requested resolution,
// then tags the PNG with that resolution. 1-bit mode means binary black ink on
// transparent alpha; PNG's storage channel depth remains an 8-bit RGBA carrier.
func printPrepRun(in RunInput) (RunResult, error) {
	p := in.Params
	if err := ValidatePrintPrepParams(p); err != nil {
		return RunResult{}, err
	}
	dpi := p.DPI
	if dpi == 0 {
		dpi = 300
	}
	width := int(math.Round(p.WidthIn * float64(dpi)))
	height := int(math.Round(p.HeightIn * float64(dpi)))
	mode := strings.ToLower(strings.TrimSpace(p.InkMode))
	if mode == "" {
		mode = "1bit"
	}
	threshold := p.Threshold
	if threshold == 0 {
		threshold = 0.5
	}
	source := printCrop(in.Img, width, height, p.Gravity)
	// An unscaled NRGBA colour page is ready to encode. Otherwise Resize
	// returns a fresh buffer where we can threshold ink without copying the
	// full page or changing the input.
	out, ready := source.(*image.NRGBA)
	if !ready || mode == "1bit" || out.Rect.Dx() != width || out.Rect.Dy() != height {
		out = imaging.Resize(source, width, height, imaging.Lanczos)
	}
	if err := in.Context.Err(); err != nil {
		return RunResult{}, err
	}
	ink := 0
	if mode == "1bit" {
		var err error
		ink, err = thresholdInk(in.Context, out, threshold)
		if err != nil {
			return RunResult{}, err
		}
		pixels := width * height
		switch ink {
		case 0:
			return RunResult{}, fmt.Errorf("print_prep: 1-bit output is blank (no visible ink)")
		case pixels:
			return RunResult{}, fmt.Errorf("print_prep: 1-bit output is solid black (100%% ink coverage)")
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, out); err != nil {
		return RunResult{}, fmt.Errorf("print_prep: encode PNG: %w", err)
	}
	data, err := withPNGResolution(encoded.Bytes(), dpi)
	if err != nil {
		return RunResult{}, err
	}
	resolved := map[string]float64{"dpi": float64(dpi), "width_px": float64(width), "height_px": float64(height)}
	if mode == "1bit" {
		resolved["ink_coverage"] = float64(ink) / float64(width*height)
	}
	return RunResult{
		Bytes: data, Format: FormatPNG, Mime: MIMEFor(FormatPNG), Width: width, Height: height,
		ResolvedParams: resolved,
	}, nil
}

func printCrop(source image.Image, width, height int, gravity string) image.Image {
	// Trim to the requested aspect ratio before resampling so print preparation
	// never stretches artwork to fit a page box.
	sb := source.Bounds()
	wantAspect := float64(width) / float64(height)
	sourceAspect := float64(sb.Dx()) / float64(sb.Dy())
	if sourceAspect > wantAspect {
		cropWidth := int(math.Round(float64(sb.Dy()) * wantAspect))
		if cropWidth < 1 {
			cropWidth = 1
		}
		source = imaging.CropAnchor(source, cropWidth, sb.Dy(), anchorFor(gravity))
	} else if sourceAspect < wantAspect {
		cropHeight := int(math.Round(float64(sb.Dx()) / wantAspect))
		if cropHeight < 1 {
			cropHeight = 1
		}
		source = imaging.CropAnchor(source, sb.Dx(), cropHeight, anchorFor(gravity))
	}
	return source
}

func thresholdInk(ctx context.Context, out *image.NRGBA, threshold float64) (int, error) {
	width, height := out.Bounds().Dx(), out.Bounds().Dy()
	ink := 0
	for y := range height {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		row := out.Pix[y*out.Stride:][:width*4]
		for i := 0; i < len(row); i += 4 {
			c := row[i : i+4]
			luma := (0.2126*float64(c[0]) + 0.7152*float64(c[1]) + 0.0722*float64(c[2])) / 255
			if c[3] != 0 && luma <= threshold {
				clear(c[:3])
				ink++
			} else {
				clear(c)
			}
		}
	}
	return ink, nil
}

// ValidatePrintPrepParams validates every input-independent print constraint
// before an operation is admitted as a durable job.
func ValidatePrintPrepParams(p *Settings) error {
	if p == nil {
		p = &Settings{}
	}
	if p.WidthIn <= 0 || p.HeightIn <= 0 {
		return fmt.Errorf("print_prep: width_in and height_in must be greater than zero")
	}
	dpi := p.DPI
	if dpi == 0 {
		dpi = 300
	}
	if dpi < 72 || dpi > 1200 {
		return fmt.Errorf("print_prep: dpi must be between 72 and 1200")
	}
	widthPx := math.Round(p.WidthIn * float64(dpi))
	heightPx := math.Round(p.HeightIn * float64(dpi))
	if math.IsNaN(widthPx) || math.IsInf(widthPx, 0) || math.IsNaN(heightPx) || math.IsInf(heightPx, 0) ||
		widthPx < 1 || heightPx < 1 || widthPx > printPrepMaxPixels || heightPx > printPrepMaxPixels || widthPx > float64(printPrepMaxPixels)/heightPx {
		return fmt.Errorf("print_prep: output box exceeds the %d-pixel safety limit", printPrepMaxPixels)
	}
	mode := strings.ToLower(strings.TrimSpace(p.InkMode))
	if mode == "" {
		mode = "1bit"
	}
	if mode != "1bit" && mode != "colour" && mode != "color" {
		return fmt.Errorf("print_prep: ink_mode must be 1bit or colour")
	}
	if math.IsNaN(p.Threshold) || math.IsInf(p.Threshold, 0) || p.Threshold < 0 || p.Threshold > 1 {
		return fmt.Errorf("print_prep: threshold must be in 0..1")
	}
	return nil
}

// withPNGResolution inserts the standard PNG pHYs chunk after IHDR. PNG stores
// pixels per metre; conversion is rounded once so equivalent runs are stable.
func withPNGResolution(src []byte, dpi int) ([]byte, error) {
	if len(src) < 33 || string(src[:8]) != "\x89PNG\r\n\x1a\n" || string(src[12:16]) != "IHDR" {
		return nil, fmt.Errorf("print_prep: encoder returned an invalid PNG")
	}
	// pHYs stores integer pixels per metre. Round upward so the advertised
	// resolution never falls below the requested physical DPI.
	ppm := uint32(math.Ceil(float64(dpi) / 0.0254))
	payload := make([]byte, 9)
	binary.BigEndian.PutUint32(payload[0:4], ppm)
	binary.BigEndian.PutUint32(payload[4:8], ppm)
	payload[8] = 1 // metre units
	chunk := make([]byte, 4+4+len(payload)+4)
	binary.BigEndian.PutUint32(chunk[:4], uint32(len(payload)))
	copy(chunk[4:8], "pHYs")
	copy(chunk[8:17], payload)
	binary.BigEndian.PutUint32(chunk[17:21], crc32.ChecksumIEEE(chunk[4:17]))
	out := make([]byte, 0, len(src)+len(chunk))
	out = append(out, src[:33]...)
	out = append(out, chunk...)
	out = append(out, src[33:]...)
	return out, nil
}
