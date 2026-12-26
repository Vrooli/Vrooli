package ops

import (
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"
)

func TestPrintPrepRejectsBlankAndSolidBlackOneBitOutputs(t *testing.T) {
	white := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(white, white.Bounds(), &image.Uniform{C: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, image.Point{}, draw.Src)
	transparent := image.NewRGBA(image.Rect(0, 0, 8, 8))
	black := solid(8, 8, color.RGBA{A: 255})

	for _, tc := range []struct {
		name string
		img  image.Image
		want string
	}{
		{name: "opaque white blank", img: white, want: "output is blank"},
		{name: "transparent blank", img: transparent, want: "output is blank"},
		{name: "all black", img: black, want: "output is solid black"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ExecuteContext(context.Background(), "print_prep", encodePNG(t, tc.img),
				&Settings{WidthIn: 1, HeightIn: 1, DPI: 72, InkMode: "1bit"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("printPrepRun error = %v, want message containing %q", err, tc.want)
			}
		})
	}
}

func TestPrintPrepAcceptsVisibleOneBitIllustration(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(2, 2, 6, 6), &image.Uniform{C: color.RGBA{A: 255}}, image.Point{}, draw.Src)

	result, err := ExecuteContext(context.Background(), "print_prep", encodePNG(t, img),
		&Settings{WidthIn: 1, HeightIn: 1, DPI: 72, InkMode: "1bit"})
	if err != nil {
		t.Fatalf("printPrepRun rejected visible illustration: %v", err)
	}
	if result.ResolvedParams["ink_coverage"] <= 0 || result.ResolvedParams["ink_coverage"] >= 1 {
		t.Fatalf("ink coverage = %v, want a nonempty, non-solid result", result.ResolvedParams["ink_coverage"])
	}
}

func TestPrintPrepNeverRoundsRequestedDPIDown(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(2, 2, 6, 6), &image.Uniform{C: color.RGBA{A: 255}}, image.Point{}, draw.Src)
	result, err := ExecuteContext(context.Background(), "print_prep", encodePNG(t, img),
		&Settings{WidthIn: 1, HeightIn: 1, DPI: 300, InkMode: "1bit"})
	if err != nil {
		t.Fatal(err)
	}
	ppm := uint32(0)
	for offset := 8; offset+12 <= len(result.Bytes); {
		length := int(binary.BigEndian.Uint32(result.Bytes[offset : offset+4]))
		end := offset + 12 + length
		if end > len(result.Bytes) {
			t.Fatal("invalid PNG chunk bounds")
		}
		if string(result.Bytes[offset+4:offset+8]) == "pHYs" {
			ppm = binary.BigEndian.Uint32(result.Bytes[offset+8 : offset+12])
			break
		}
		offset = end
	}
	if ppm < 11812 { // ceil(300 / 0.0254) pixels per metre.
		t.Fatalf("PNG declares %d pixels/metre (%.2f dpi), want at least 300 dpi", ppm, float64(ppm)*0.0254)
	}
}
