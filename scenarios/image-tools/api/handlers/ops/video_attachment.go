package ops

import (
	"context"
	"errors"
	"image"
	"io"

	internalops "image-tools/internal/ops"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

const videoStillPrefix = videoInputPrefix + "reference-"

func inspectVideoAttachment(src io.Reader, rasterOnly bool) (storage.Inspected, error) {
	guard := storage.DefaultGuard()
	guard.MaxBytes = maxClipReferenceBytes
	inspected, err := guard.Inspect(src)
	if err != nil {
		return storage.Inspected{}, err
	}
	if !rasterOnly {
		return inspected, nil
	}
	switch inspected.Format {
	case "png", "jpeg", "webp":
	default:
		return storage.Inspected{}, errors.New("attachment must be a PNG, JPEG or WebP still")
	}
	return inspected, video.ValidateStillAttachmentSize(inspected.Width, inspected.Height)
}

func (h videoJobs) attachment(ctx context.Context, key string, raster bool) (storage.Inspected, error) {
	source, _, err := h.store.Get(ctx, key)
	if err != nil {
		return storage.Inspected{}, err
	}
	defer source.Close()
	return inspectVideoAttachment(source, raster)
}

func (r *clipRun) reviewVideoStill() (image.Image, []byte, error) {
	inspected, err := r.attachment(r.ctx, r.Reference, true)
	if err != nil {
		return nil, nil, err
	}
	raster, _, err := internalops.Decode(inspected.Bytes)
	if err != nil {
		return nil, nil, err
	}
	// Review the same still the compositor will use, including its alpha.
	png, err := internalops.Encode(raster, internalops.FormatPNG, internalops.EncodeOptions{})
	if err != nil {
		return nil, nil, err
	}
	decision := r.gate.ReviewMinor(r.review, r.operation, [][]byte{png})
	if !decision.Allowed {
		return nil, nil, errors.New(decision.Reason)
	}
	return raster, png, nil
}
