package steps

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/disintegration/imaging"
	"image-tools/internal/access"
	"image-tools/internal/ops"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
)

func TestPreviewMatchesEncodedEdit(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	img := image.NewNRGBA(image.Rect(0, 0, 89, 60))
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			img.SetNRGBA(x, y, color.NRGBA{byte(9 * x), byte(5 * y), byte(7*x + y), byte(11*x + 3*y)})
		}
	}
	src, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := e.Upload(ctx, bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range []int{39, 110} {
		fitted := src
		if edge < 89 {
			fitted, err = encodePNG(imaging.Fit(img, edge, edge, imaging.Linear))
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, step := range []Step{
			{Tool: "adjust", Params: map[string]any{"brightness": 12, "contrast": -7, "gamma": 1.5}},
			{Tool: "filter", Params: map[string]any{"filter": "invert"}, MaskRef: asset.Ref},
			{Tool: "flip", Params: map[string]any{"axis": "vertical"}},
			{Tool: "compress", Params: map[string]any{"quality": 85}},
		} {
			expected, err := e.instant(ctx, step, asset.Ref, "")
			if err != nil {
				t.Fatal(err)
			}
			expected.Input = fitted
			if step.MaskRef != "" {
				expected.Mask = fitted
			}
			want, err := expected.Preview(ctx)
			if err != nil {
				t.Fatalf("%s reference: %v", step.Tool, err)
			}
			got, err := e.Preview(ctx, asset.Ref, step, edge)
			if err != nil {
				t.Fatalf("%s: %v", step.Tool, err)
			}
			decode := func(raw []byte) *image.NRGBA {
				im, _, err := ops.Decode(raw)
				if err != nil {
					t.Fatal(err)
				}
				return imaging.Clone(im)
			}
			a, b := decode(want), decode(got)
			if a.Bounds() != b.Bounds() || !bytes.Equal(a.Pix, b.Pix) {
				t.Fatalf("%s preview differs at edge %d", step.Tool, edge)
			}
		}
	}
}

func TestPreviewMaskMatchesGrayCoverage(t *testing.T) {
	mask := image.NewNRGBA(image.Rect(0, 0, 256, 40))
	base := imaging.New(256, 40, color.Black)
	edited := imaging.New(256, 40, color.White)
	for y := range 40 {
		for x := range 256 {
			mask.SetNRGBA(x, y, color.NRGBA{byte(x * 11), byte(y * 8), byte(x + y), byte(x)})
		}
	}
	result, err := blendMask(t.Context(), base, edited, mask)
	if err != nil {
		t.Fatal(err)
	}
	for y := range 40 {
		for x := range 256 {
			want := color.GrayModel.Convert(mask.At(x, y))
			if got := color.GrayModel.Convert(result.At(x, y)); got != want {
				t.Fatalf("mask at %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
}

func TestPreviewStillChecksAccessAndGuard(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	src := upload(t, e, false)
	step := Step{Tool: "flip"}
	reads := 0
	e.Blobs.(*storage.Store).BeforeRead = func(context.Context, string) error { reads++; return nil }
	for i := 1; i <= 2; i++ {
		if _, err := e.Preview(ctx, src, step, 20); err != nil || reads != i {
			t.Fatalf("preview %d made %d total reads: %v", i, reads, err)
		}
	}
	override := step
	override.InputRef = src
	if _, err := e.Preview(ctx, "out/missing.png", override, 20); err == nil {
		t.Fatal("ignored missing source when a step supplied its own input")
	}
	if _, err := e.Preview(access.WithOwner(ctx, "another-owner"), src, step, 20); err == nil {
		t.Fatal("read a different owner's source")
	}
	e.Guard.MaxDimension = 30
	if _, err := e.Preview(ctx, src, step, 20); !errors.Is(err, storage.ErrTooManyPixels) {
		t.Fatalf("skipped original size guard: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := e.Preview(canceled, src, step, 20); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled preview: %v", err)
	}
}

func TestPreviewCacheIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c previewSourceCache
		data := pixels(t, false)
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				img, original, err := c.source(t.Context(), data, 20)
				if err != nil || original != image.Pt(40, 28) || img.Bounds().Size() != image.Pt(20, 14) {
					t.Errorf("unexpected source: %v, %v", original, err)
					return
				}
				px := img.(*image.NRGBA)
				if px.Pix[3] != 255 {
					t.Error("shared mutable pixels")
				}
				px.Pix[3] = 0
			})
		}
		wg.Wait()
		current := func() *previewFrame {
			c.mu.Lock()
			defer c.mu.Unlock()
			return c.current
		}
		first := current()
		if first == nil || first.pixels.Pix[3] != 255 {
			t.Fatal("first transform modified shared pixels")
		}
		if _, _, err := c.source(access.WithOwner(t.Context(), "someone-else"), data, 20); err != nil || current() == first {
			t.Fatal("shared an entry across owners", err)
		}
		updated := pixels(t, true)
		img, _, err := c.source(access.WithOwner(t.Context(), "someone-else"), updated, 20)
		if err != nil || img.(*image.NRGBA).Pix[0] != 255 {
			t.Fatal("reused stale pixels after content changed", err)
		}
		time.Sleep(31 * time.Second)
		synctest.Wait()
		if current() != nil {
			t.Fatal("retained an expired preview")
		}
	})
}

func TestPreviewChecksOriginalAgainOnRelease(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	ref := upload(t, e, false)
	step := Step{Tool: "flip"}
	if _, err := e.Preview(ctx, ref, step, 20); err != nil {
		t.Fatal(err)
	}

	original := digest(pixels(t, false))
	unavailable := errors.New("privacy lookup unavailable")
	checks := 0
	ctx = safety.WithDecisions(ctx, &safety.Decisions{PhotoFactsByHash: func(_ context.Context, _, hash string) (map[string]string, error) {
		if hash != original {
			t.Fatalf("review used %s instead of the original", hash)
		}
		checks++
		if checks > 1 {
			return nil, unavailable
		}
		return nil, nil
	}})
	out, err := e.Preview(ctx, ref, step, 20)
	if !errors.Is(err, unavailable) || len(out) > 0 {
		t.Fatalf("released %d bytes with %d checks, error %v", len(out), checks, err)
	}
}

func TestPreviewBoundsThumbnailBeforeRendering(t *testing.T) {
	for _, tc := range []struct{ request, want image.Point }{
		{image.Pt(50, 20), image.Pt(50, 20)},
		{image.Pt(24000, 12000), image.Pt(256, 128)},
		{image.Pt(1, 24000), image.Pt(1, 256)},
	} {
		p := ops.Settings{Width: tc.request.X, Height: tc.request.Y}
		if err := previewSettings("thumbnail", &p, image.Pt(2048, 1024), image.Pt(256, 128), 256); err != nil {
			t.Fatal(err)
		}
		if got := image.Pt(p.Width, p.Height); got != tc.want {
			t.Fatalf("thumbnail %v got %v, want %v", tc.request, got, tc.want)
		}
	}
}
