package ops

import (
	"context"
	"fmt"
	"image"
	"sort"

	"image-tools/internal/opid"
	"image-tools/internal/treatments"
)

// RunInput is what an operation receives: the original encoded bytes, the
// decoded image, its source metadata, and the typed parameters.
type RunInput struct {
	Context context.Context
	Bytes   []byte
	Img     image.Image
	Meta    Meta
	Params  *Settings
}

// RunResult is an operation's output: the encoded result bytes plus the result
// format/MIME and (for image results) dimensions. A non-image result (metadata
// read) sets Format "json" and Width/Height 0.
type RunResult struct {
	Bytes  []byte
	Format string
	Mime   string
	Width  int
	Height int
	// ResolvedParams reports the pixel value each relative spatial parameter
	// resolved to for this input, keyed by the absolute parameter's name. It is
	// nil when the request sent none. Without it a caller sending `spacing_rel`
	// cannot learn what actually ran.
	ResolvedParams map[string]float64
}

// RunFunc executes one operation end-to-end (decode already done by Execute).
type RunFunc func(in RunInput) (RunResult, error)

// Op is a registered deterministic operation.
// Op is one in-process operation. Discovery metadata (family, summary, ports)
// comes from the operation's capability manifest; this table owns only execution.
type Op struct {
	Name      string
	run       RunFunc
	transform PixelTransform
	frameSafe bool
}

// PixelTransform applies an operation to already decoded pixels.
type PixelTransform func(image.Image, *Settings) (image.Image, error)

func pixelOp(name string, transform PixelTransform) Op {
	return Op{Name: name, run: pixel(transform), transform: transform}
}

func frameOp(name string, transform PixelTransform) Op {
	op := pixelOp(name, transform)
	op.frameSafe = true
	return op
}

// ImageTransform returns the same pixel function used by Execute for still
// images. Operations requiring encoded bytes must go through Execute instead.
func ImageTransform(name string) (PixelTransform, bool) {
	transform := registry[name].transform
	return transform, transform != nil
}

// FrameTransform returns the shared implementation for edits that can use
// fixed parameters and maintain consistent geometry throughout a shot.
func FrameTransform(name string) (PixelTransform, bool) {
	if !registry[name].frameSafe {
		return nil, false
	}
	return ImageTransform(name)
}

// registry is the canonical deterministic-op table. It is the single source of
// truth consumed by the job runner (execution), the OpsService (discovery), and
// the CLI (command surface).
var registry = func() map[string]Op {
	ops := []Op{
		frameOp(opid.Resize, Resize),
		frameOp(opid.Crop, Crop),
		frameOp(opid.Rotate, Rotate),
		frameOp(opid.Flip, Flip),
		pixelOp(opid.Deskew, Deskew),
		frameOp(opid.Thumbnail, Thumbnail),
		frameOp(opid.Canvas, Canvas),
		frameOp(opid.Adjust, Adjust),
		frameOp(opid.Filter, Filter),
		frameOp(opid.Duotone, treatment(treatments.Duotone)),
		frameOp(opid.Posterize, treatment(treatments.Posterize)),
		frameOp(opid.Halftone, treatment(treatments.Halftone)),
		frameOp(opid.DitherOrdered, treatment(treatments.DitherOrdered)),
		frameOp(opid.DitherDiffusion, treatment(treatments.DitherDiffusion)),
		frameOp(opid.Grain, treatment(treatments.Grain)),
		frameOp(opid.Scrim, treatment(treatments.Scrim)),
		frameOp(opid.LineScreen, tier2(opid.LineScreen)),
		frameOp(opid.Stipple, tier2(opid.Stipple)),
		frameOp(opid.Engraving, tier2(opid.Engraving)),
		frameOp(opid.Aberration, tier2(opid.Aberration)),
		pixelOp(opid.Bloom, tier2(opid.Bloom)),
		frameOp(opid.Curve, tier2(opid.Curve)),
		pixelOp(opid.Defocus, tier2(opid.Defocus)),
		pixelOp(opid.MotionBlur, tier2(opid.MotionBlur)),
		frameOp(opid.AsciiMosaic, tier2(opid.AsciiMosaic)),
		frameOp(opid.PixelSort, tier2(opid.PixelSort)),
		frameOp(opid.Displacement, tier2(opid.Displacement)),
		frameOp(opid.Canny, Canny),
		pixelOp(opid.ScreenshotCleanup, ScreenshotCleanup),
		pixelOp(opid.Convert, convertImage),
		{Name: opid.Rasterize, run: Rasterize},
		{Name: opid.Vectorize, run: Vectorize},
		{Name: opid.IconContainer, run: IconContainer},
		{Name: opid.Compress, run: compressRun},
		frameOp(opid.Overlay, Overlay),
		{Name: opid.Parallax, run: parallaxSequence},
		pixelOp(opid.Composite, Composite),
		{Name: opid.Metadata, run: metadataRun},
		{Name: opid.PrintPrep, run: printPrepRun},
	}
	m := make(map[string]Op, len(ops))
	for _, o := range ops {
		m[o.Name] = o
	}
	return m
}()

// Names returns the registered operation names in stable (sorted) order.
func Names() []string {
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func tier2(name string) PixelTransform {
	return treatment(func(img image.Image, p Settings) (image.Image, error) {
		return treatments.Tier2(img, name, p)
	})
}

// Reserve before reading the tonal range and pass the same bounds into
// auto-levels so the reserved white never becomes the brightest subject.
func treatment(fn func(image.Image, Settings) (image.Image, error)) PixelTransform {
	return func(img image.Image, p *Settings) (image.Image, error) {
		return fn(treatments.ReserveBefore(img, *p), *p)
	}
}

// List returns the operation catalog in stable order (for discovery).
func List() []Op {
	ops := make([]Op, 0, len(registry))
	for _, n := range Names() {
		ops = append(ops, registry[n])
	}
	return ops
}

// Has reports whether op is a registered deterministic operation.
func Has(name string) bool {
	_, ok := registry[name]
	return ok
}

// Execute decodes src, runs the named operation with params, and returns the
// encoded result. It is the single entry point the job runner calls; it never
// touches storage, jobs, or HTTP. The guard/ingest check happens upstream at
// the multipart boundary — Execute assumes src is already size-bounded.
func Execute(name string, src []byte, p *Settings) (RunResult, error) {
	return ExecuteContext(context.Background(), name, src, p)
}

func ExecuteContext(ctx context.Context, name string, src []byte, p *Settings) (RunResult, error) {
	if ctx == nil {
		return RunResult{}, fmt.Errorf("ops: execution context is required")
	}
	if err := ctx.Err(); err != nil {
		return RunResult{}, err
	}
	op, ok := registry[name]
	if !ok {
		return RunResult{}, fmt.Errorf("ops: unknown operation %q", name)
	}
	if p == nil {
		p = &Settings{}
	}
	img, meta, err := Decode(src)
	if err != nil {
		return RunResult{}, err
	}
	// Relative spatial parameters resolve here, once, against the decoded
	// geometry — the first point in the pipeline where the image's size is
	// known. Resolving inside each treatment instead would mean nine
	// implementations of one rule.
	b := img.Bounds()
	resolved := ResolveSpatialParams(p, b.Dx(), b.Dy())
	res, err := op.run(RunInput{Context: ctx, Bytes: src, Img: img, Meta: meta, Params: p})
	if err != nil {
		return RunResult{}, err
	}
	if len(resolved) != 0 {
		if res.ResolvedParams == nil {
			res.ResolvedParams = make(map[string]float64, len(resolved))
		}
		for key, value := range resolved {
			res.ResolvedParams[key] = value
		}
	}
	return res, nil
}

// pixel adapts a pixel transform (image→image) into a RunFunc by encoding the
// result in the resolved output format with the request's quality options.
func pixel(transform PixelTransform) RunFunc {
	return func(in RunInput) (RunResult, error) {
		out, err := transform(in.Img, in.Params)
		if err != nil {
			return RunResult{}, err
		}
		format := resolveOutputFormat(in.Params.Format, in.Meta.Format)
		data, err := Encode(out, format, EncodeOptions{Quality: in.Params.Quality, Lossless: in.Params.Lossless})
		if err != nil {
			return RunResult{}, err
		}
		b := out.Bounds()
		return RunResult{Bytes: data, Format: format, Mime: MIMEFor(format), Width: b.Dx(), Height: b.Dy()}, nil
	}
}

// compressRun handles both quality re-encode and target-size compression.
func compressRun(in RunInput) (RunResult, error) {
	if in.Params.TargetBytes > 0 {
		data, format, _, err := compressToTarget(in.Img, in.Params)
		if err != nil {
			return RunResult{}, err
		}
		b := in.Img.Bounds()
		return RunResult{Bytes: data, Format: format, Mime: MIMEFor(format), Width: b.Dx(), Height: b.Dy()}, nil
	}
	// No target size: a plain quality re-encode in the resolved format.
	return pixel(func(img image.Image, _ *Settings) (image.Image, error) { return img, nil })(in)
}
