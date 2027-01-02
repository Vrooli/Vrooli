package steps

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/vrooli/api-core/blobstore"
	"image-tools/internal/storage"
)

// Include source reads, guarded ingest, both edit decisions and the response
// encoder. Vary the slider so each iteration asks for different pixels.
func BenchmarkStudioPreview(b *testing.B) {
	dir := b.TempDir()
	e := &Engine{Blobs: storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(dir), dir), Guard: storage.DefaultGuard()}
	img := image.NewNRGBA(image.Rect(0, 0, 1920, 1280))
	for y := 0; y < 1280; y++ {
		for x := 0; x < 1920; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: byte(x * y), G: byte(x / 8), B: byte(y / 5), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		b.Fatal(err)
	}
	src, err := e.Upload(b.Context(), &buf)
	if err != nil {
		b.Fatal(err)
	}
	mask := image.NewNRGBA(img.Bounds())
	for y := range 1280 {
		for x := range 1920 {
			mask.SetNRGBA(x, y, color.NRGBA{255, 255, 255, byte(x / 8)})
		}
	}
	buf.Reset()
	if err := png.Encode(&buf, mask); err != nil {
		b.Fatal(err)
	}
	area, err := e.Upload(b.Context(), &buf)
	if err != nil {
		b.Fatal(err)
	}
	for _, scenario := range []struct {
		name, mask string
		edge       int
	}{
		{"tile", "", 256}, {"stage", "", 1024}, {"masked", area.Ref, 1024},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			b.ReportAllocs()
			step := Step{Tool: "filter", Params: map[string]any{"filter": "sharpen"}, MaskRef: scenario.mask}
			var size int
			for i := 0; b.Loop(); i++ {
				step.Params["amount"] = float64(i%4 + 1)
				raw, err := e.Preview(b.Context(), src.Ref, step, scenario.edge)
				if err != nil {
					b.Fatal(err)
				}
				size += len(raw)
			}
			b.ReportMetric(float64(size)/float64(b.N), "bytes/response")
		})
	}
}
