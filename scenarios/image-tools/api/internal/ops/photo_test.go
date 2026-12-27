package ops

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/disintegration/imaging"
)

func TestArbitraryRotationRespectsCanvasAndBackground(t *testing.T) {
	for _, angle := range []float64{20, -87, 153.5} {
		src := solid(100, 32, color.RGBA{R: 240, A: 255})
		p := &Settings{Angle: angle, Background: "#0044DD"}
		fixed, err := Rotate(src, p)
		if err != nil || fixed.Bounds() != src.Bounds() {
			t.Fatalf("fixed canvas at %g°: %v, %v", angle, fixed.Bounds(), err)
		}
		bg := color.NRGBA{G: 68, B: 221, A: 255}
		if fixed.At(0, 0) != bg || fixed.At(50, 16) != (color.NRGBA{R: 240, A: 255}) {
			t.Fatalf("angle %g° fill=%v centre=%v", angle, fixed.At(0, 0), fixed.At(50, 16))
		}
		p.Expand = true
		expanded, err := Rotate(src, p)
		if err != nil || expanded.Bounds() == src.Bounds() {
			t.Fatalf("expanded canvas at %g°: %v, %v", angle, expanded.Bounds(), err)
		}
	}
}

func photoFixture(width, height int) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			im.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: uint8(x + y), A: uint8(255 - x/8)})
		}
	}
	return im
}

func TestAdjustPreservesChannelRoundingAndAlpha(t *testing.T) {
	src := photoFixture(256, 256)
	before := bytes.Clone(src.Pix)
	for _, p := range []Settings{
		{}, {Brightness: 13}, {Contrast: -68}, {Gamma: 1.7}, {Hue: -5, Saturation: 25},
		{Brightness: 16, Contrast: -10, Gamma: 0.75, Hue: 5, Saturation: -12},
		{Brightness: -35, Contrast: 100, Gamma: 2}, {Contrast: -100, Gamma: .45},
	} {
		want := imaging.AdjustContrast(imaging.AdjustBrightness(src, p.Brightness), p.Contrast)
		if p.Gamma != 0 {
			want = imaging.AdjustGamma(want, p.Gamma)
		}
		if p.Saturation != 0 {
			want = imaging.AdjustSaturation(want, p.Saturation)
		}
		if p.Hue != 0 {
			want = adjustHue(want, p.Hue)
		}
		got, err := Adjust(src, &p)
		if err != nil || !bytes.Equal(want.Pix, imaging.Clone(got).Pix) || !bytes.Equal(before, src.Pix) {
			t.Fatalf("changed slider pixels or source: %+v, %v", p, err)
		}
	}
}

// Reproduce common Studio work without storage and HTTP timing noise.
func BenchmarkPhoto(b *testing.B) {
	img := photoFixture(1800, 1200)
	b.Run("lighting", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Adjust(img, &Settings{Brightness: 14, Contrast: 10, Gamma: 1.1}); err != nil {
				b.Fatal(err)
			}
		}
	})
	for _, mode := range []string{"colour", "1bit"} {
		b.Run("print_"+mode, func(b *testing.B) {
			in := RunInput{Context: context.Background(), Img: img, Params: &Settings{WidthIn: 6, HeightIn: 4, DPI: 300, InkMode: mode}}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := printPrepRun(in); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestPrintPreservesAlphaAndAvoidsPerPixelAllocation(t *testing.T) {
	src := photoFixture(144, 144)
	before := bytes.Clone(src.Pix)
	for _, mode := range []string{"colour", "1bit"} {
		in := RunInput{Context: t.Context(), Img: src, Params: &Settings{WidthIn: 1, HeightIn: 1, DPI: 144, InkMode: mode}}
		var printed RunResult
		allocations := testing.AllocsPerRun(2, func() {
			var err error
			printed, err = printPrepRun(in)
			if err != nil {
				t.Fatal(err)
			}
		})
		// Allow encoding overhead while rejecting even one allocation per pixel.
		if allocations > 1000 {
			t.Errorf("%s print allocated %.0f objects for a 144px page", mode, allocations)
		}
		decoded, err := png.Decode(bytes.NewReader(printed.Bytes))
		if err != nil {
			t.Fatal(err)
		}
		dst := imaging.Clone(decoded)
		if !bytes.Equal(src.Pix, before) {
			t.Fatal("print preparation modified the source")
		}
		if mode == "colour" {
			if !bytes.Equal(dst.Pix, src.Pix) {
				t.Fatal("colour print changed unscaled RGBA pixels")
			}
			continue
		}
		if got := dst.NRGBAAt(32, 32); got != (color.NRGBA{A: 251}) {
			t.Errorf("partial alpha ink=%v", got)
		}
		if got := dst.NRGBAAt(143, 143); got != (color.NRGBA{}) {
			t.Errorf("paper=%v", got)
		}
	}
}
