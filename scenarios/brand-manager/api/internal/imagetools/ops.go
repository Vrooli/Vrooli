package imagetools

import (
	"bytes"
	"context"
	"mime/multipart"

	"brand-manager/internal/generation"

	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
)

// VectorizeOptions are the image-tools vectorize parameters brand-manager exposes.
type VectorizeOptions struct {
	Colors                     int
	KeepColors                 []string
	DropBackgroundLayers       bool
	ClipToLargestRoundedRegion bool
	InsetPx                    float64
	TolerancePx                float64
	Smoothing                  bool
	MinAreaPx                  float64
}

// Vectorize runs the deterministic vectorize op over a raster and returns SVG.
func (c *Client) Vectorize(ctx context.Context, src []byte, opts VectorizeOptions) ([]byte, error) {
	msg := &opsv1.OpParams{Op: &opsv1.OpParams_Vectorize{Vectorize: &opsv1.VectorizeParams{
		Colors:                     int32(opts.Colors),
		KeepColors:                 opts.KeepColors,
		DropBackgroundLayers:       opts.DropBackgroundLayers,
		ClipToLargestRoundedRegion: opts.ClipToLargestRoundedRegion,
		InsetPx:                    opts.InsetPx,
		TolerancePx:                opts.TolerancePx,
		Smoothing:                  opts.Smoothing,
		MinAreaPx:                  opts.MinAreaPx,
	}}}
	return c.runOpJSON(ctx, "vectorize", src, msg)
}

// Rasterize renders an SVG at an exact size, optionally onto a background.
func (c *Client) Rasterize(ctx context.Context, svg []byte, width, height int, background string) ([]byte, error) {
	msg := &opsv1.OpParams{Op: &opsv1.OpParams_Rasterize{Rasterize: &opsv1.RasterizeParams{
		Width: int32(width), Height: int32(height), Background: background,
	}}}
	return c.runOpJSON(ctx, "rasterize", svg, msg)
}

// IconContainer packs PNG renders into an ICO or ICNS.
func (c *Client) IconContainer(ctx context.Context, src []byte, format string, sizes []int) ([]byte, error) {
	pbSizes := make([]int32, 0, len(sizes))
	for _, s := range sizes {
		pbSizes = append(pbSizes, int32(s))
	}
	msg := &opsv1.OpParams{Op: &opsv1.OpParams_IconContainer{IconContainer: &opsv1.IconContainerParams{
		Format: format, Sizes: pbSizes,
	}}}
	return c.runOpJSON(ctx, "icon_container", src, msg)
}

// runOpJSON marshals a typed OpParams and runs the sync op.
func (c *Client) runOpJSON(ctx context.Context, operation string, src []byte, msg *opsv1.OpParams) ([]byte, error) {
	raw, err := protojson.Marshal(msg)
	if err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: "marshal params: " + err.Error()}
	}
	return c.runOp(ctx, operation, src, string(raw))
}

// RemoveObject runs object_removal with a mask and returns the result. The
// grow/halo knobs are the mask_fill provider defaults; image-tools reads them
// from its own op parameters, so brand-manager does not duplicate them.
func (c *Client) RemoveObject(ctx context.Context, src, mask []byte) (generation.ImageOutput, error) {
	baseURL, err := c.resolve(ctx)
	if err != nil {
		return generation.ImageOutput{}, generation.ErrImageBackendUnavailable{Detail: err.Error()}
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	const op = "object_removal"
	if err := writeImagePart(mw, "file", "source.png", src); err != nil {
		return generation.ImageOutput{}, generation.ErrImageJobFailed{Operation: op, Detail: err.Error()}
	}
	if err := writeImagePart(mw, "mask", "mask.png", mask); err != nil {
		return generation.ImageOutput{}, generation.ErrImageJobFailed{Operation: op, Detail: err.Error()}
	}
	submit, err := c.postAI(ctx, baseURL, op, &body, mw)
	if err != nil {
		return generation.ImageOutput{}, err
	}
	job, err := c.waitJob(ctx, baseURL, submit.GetJobId())
	if err != nil {
		return generation.ImageOutput{}, err
	}
	return c.downloadResult(ctx, baseURL, job.GetOperation(), submit.GetModelId(), submit, job)
}
