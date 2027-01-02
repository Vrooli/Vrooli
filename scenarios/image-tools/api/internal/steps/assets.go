package steps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/disintegration/imaging"
	"image-tools/internal/access"
	"image-tools/internal/jobs"
	"image-tools/internal/opid"
	"image-tools/internal/ops"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

type Asset struct {
	Ref    string `json:"ref"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	MIME   string `json:"mime"`
}

func (e *Engine) Upload(ctx context.Context, r io.Reader) (Asset, error) {
	a, err := e.Guard.Inspect(r)
	if err != nil {
		return Asset{}, err
	}
	mime := http.DetectContentType(a.Bytes)
	if a.Format == "" && mime != "video/mp4" {
		return Asset{}, errors.New("choose an image or an MP4 clip")
	}
	if a.Format != "" && !strings.HasPrefix(mime, "image/") {
		mime = "image/" + a.Format
	}
	ref, err := StoreInput(ctx, e.Blobs, a.Bytes)
	return Asset{Ref: ref, Width: a.Width, Height: a.Height, MIME: mime}, err
}

func (e *Engine) resolve(ctx context.Context, ref string) (string, error) {
	if strings.HasPrefix(ref, "library:") {
		if e.Photos == nil {
			return "", fmt.Errorf("photo library unavailable")
		}
		var err error
		ref, _, err = e.Photos.PhotoFacts(ctx, access.Owner(ctx), strings.TrimPrefix(ref, "library:"))
		if err != nil {
			return "", err
		}
	}
	if ref == "" || path.Clean(ref) != ref || strings.Contains(ref, "\\") || !storage.CanReadArtifact(ref) || strings.HasSuffix(ref, ".meta") {
		return "", fmt.Errorf("choose a stored image or clip")
	}
	return ref, nil
}

// A superseded slider request can be canceled while streaming an original.
type sourceReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r sourceReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// ReadImage opens a Studio source through the same owner lookup, artifact
// restrictions, release check and image guard as an instant edit.
func (e *Engine) ReadImage(ctx context.Context, ref string) ([]byte, error) {
	key, err := e.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return e.readImage(ctx, key)
}

func (e *Engine) readImage(ctx context.Context, ref string) ([]byte, error) {
	reader, _, err := e.Blobs.Get(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("image is missing. Reopen the original or choose another file")
	}
	defer reader.Close()
	img, err := e.Guard.Inspect(sourceReader{ctx, reader})
	if err != nil {
		return nil, err
	}
	if img.Format == "" {
		return nil, fmt.Errorf("choose a supported picture")
	}
	return img.Bytes, nil
}

func (e *Engine) check(ctx context.Context, key string) (string, error) {
	r, _, err := e.Blobs.Get(ctx, key)
	if err != nil {
		return "", fmt.Errorf("image or clip was not found. Choose another file")
	}
	defer r.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(sourceReader{ctx, r}, video.MaxInputBytes+1))
	if err != nil {
		return "", err
	}
	if n > video.MaxInputBytes {
		return "", storage.ErrTooLarge
	}
	if n == 0 {
		return "", storage.ErrEmpty
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Resolve external inputs once per edit. After import the definition refers
// to content-bound originals, independent of moves or replacement on disk.
func (e *Engine) sources(ctx context.Context, input *Input) (map[string]string, error) {
	hashes, err := e.resolveSources(ctx, input)
	if err != nil {
		return nil, err
	}
	for key := range hashes {
		hashes[key], err = e.check(ctx, key)
		if err != nil {
			return nil, err
		}
	}
	return hashes, nil
}

// Resolve every declared reference before loading it. Edits need hashes for
// durable identity. A preview reads guarded image bytes directly.
func (e *Engine) resolveSources(ctx context.Context, input *Input) (map[string]string, error) {
	refs := map[string]string{}
	bind := func(ref *string) error {
		if *ref == "" {
			return nil
		}
		key, err := e.resolve(ctx, *ref)
		if err != nil {
			return err
		}
		*ref = key
		refs[key] = ""
		return nil
	}
	if input.PhotoID != "" {
		key, err := e.resolve(ctx, "library:"+input.PhotoID)
		if err != nil {
			return nil, err
		}
		if input.InputRef != "" && input.InputRef != key && input.InputRef != "library:"+input.PhotoID {
			return nil, fmt.Errorf("input does not match this photo")
		}
		input.InputRef = key
	}
	if err := bind(&input.InputRef); err != nil {
		return nil, err
	}
	for i := range input.Steps {
		s := &input.Steps[i]
		for _, k := range []*string{&s.InputRef, &s.MaskRef, &s.ReferenceRef} {
			if err := bind(k); err != nil {
				return nil, err
			}
		}
		if len(s.Plates) > 0 {
			if s.Tool != opid.Composite || len(s.Plates) > 32 {
				return nil, errors.New("choose up to 32 photos for a collage")
			}
			for i := range s.Plates {
				plate := &s.Plates[i]
				if plate.Ref == "" || plate.Width <= 0 || plate.Height <= 0 || plate.X < 0 || plate.Y < 0 {
					return nil, errors.New("choose a photo and a rectangle for each part of the collage")
				}
				if err := bind(&plate.Ref); err != nil {
					return nil, err
				}
			}
		}
		// Conditioning images are inputs, too. Normalize references before
		// passing them through typed AI admission.
		adapters, _ := s.Params["adapters"].([]any)
		for _, a := range adapters {
			row, _ := a.(map[string]any)
			for _, k := range []string{"conditioning_image_key", "conditioningImageKey"} {
				if ref, ok := row[k].(string); ok {
					if err := bind(&ref); err != nil {
						return nil, err
					}
					row[k] = ref
				}
			}
		}
	}
	return refs, nil
}

func (e *Engine) Keep(ctx context.Context, ref string) error {
	jobs.OutputClaims.RLock()
	defer jobs.OutputClaims.RUnlock()
	key, err := e.resolve(ctx, ref)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(key, "out/") {
		return fmt.Errorf("choose a result to keep")
	}
	if _, err = e.check(ctx, key); err != nil {
		return err
	}
	return jobs.KeepOutput(ctx, e.DB, key)
}

func (e *Engine) instant(ctx context.Context, s Step, input, reference string) (Instant, error) {
	raw, err := json.Marshal(s.Params)
	if len(s.Params) == 0 {
		raw = []byte("{}")
	}
	if err != nil {
		return Instant{}, err
	}
	params, err := ops.ParseSettings(s.Tool, raw)
	if err != nil {
		return Instant{}, err
	}
	if s.Seed != nil {
		params.Seed = *s.Seed
	}
	if params.Format == "" {
		params.Format = ops.FormatPNG
	}
	in := Instant{InputRef: input, Operation: s.Tool, Params: params, MaskRef: s.MaskRef, OverlayRef: reference}
	if len(s.Plates) > 0 && input == "" {
		input = s.Plates[0].Ref
		in.InputRef = input
	}
	in.Input, err = e.readImage(ctx, input)
	if err != nil {
		return Instant{}, err
	}
	if len(s.Plates) > 0 {
		if len(params.Plates) > 0 || params.Camera != nil || params.Width <= 0 || params.Height <= 0 || params.Width > storage.DefaultMaxDimension || params.Height > storage.DefaultMaxDimension || int64(params.Width)*int64(params.Height) > 32_000_000 {
			return Instant{}, errors.New("choose a collage size of up to 32 megapixels")
		}
		var total int64
		for i, plate := range s.Plates {
			img := in.Input
			if plate.Ref != input {
				img, err = e.readImage(ctx, plate.Ref)
				if err != nil {
					return Instant{}, err
				}
			}
			total += int64(len(img))
			if total > 128<<20 {
				return Instant{}, errors.New("choose up to 128 MiB of photos for the collage")
			}
			params.Plates = append(params.Plates, ops.PlateSpec{Depth: i, Opacity: 1, X: plate.X, Y: plate.Y, Width: plate.Width, Height: plate.Height, Image: img})
			in.PlateRefs = append(in.PlateRefs, plate.Ref)
		}
	}
	if reference != "" {
		params.OverlayImage, err = e.readImage(ctx, reference)
		if err != nil {
			return Instant{}, err
		}
	}
	if s.MaskRef != "" {
		in.Mask, err = e.readImage(ctx, s.MaskRef)
	}
	return in, err
}

func (e *Engine) Preview(ctx context.Context, ref string, s Step, edge int) ([]byte, error) {
	if !ops.Has(s.Tool) || s.ReferenceStep != "" || edge < 1 || edge > 1024 {
		return nil, errors.New("choose an instant tool and a preview size between 1 and 1024")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input := Input{InputRef: ref, Steps: []Step{s}}
	refs, err := e.resolveSources(ctx, &input)
	if err != nil {
		return nil, err
	}
	s = input.Steps[0]
	if s.InputRef != "" {
		input.InputRef = s.InputRef
	}
	// instant will open each consumed picture under the image guard. Check
	// other references too, including a source overridden by the step.
	if e.Guard.MaxBytes <= video.MaxInputBytes {
		delete(refs, input.InputRef)
		delete(refs, s.MaskRef)
		delete(refs, s.ReferenceRef)
		for _, plate := range s.Plates {
			delete(refs, plate.Ref)
		}
	}
	for key := range refs {
		if _, err := e.check(ctx, key); err != nil {
			return nil, err
		}
	}
	in, err := e.instant(ctx, s, input.InputRef, s.ReferenceRef)
	if err != nil {
		return nil, err
	}
	in.previews = &e.previews
	in.previewEdge = edge
	return in.Preview(ctx)
}

func (in Instant) Preview(ctx context.Context) ([]byte, error) {
	edge := in.previewEdge
	settings := *in.Params
	settings.Format = ops.FormatPNG
	in.Params = &settings
	res, _, err := in.pixels(ctx)
	if err != nil {
		return nil, err
	}
	if res.Format != ops.FormatPNG {
		return nil, errors.New("this tool does not produce a preview image")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if edge > 0 {
		return fitPreview(ctx, res.Bytes, edge)
	}
	return res.Bytes, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	return ops.Encode(img, ops.FormatPNG, ops.EncodeOptions{})
}

// White edits, black preserves. Alpha multiplies coverage so transparent
// canvas pixels and a black brush are equivalent. Encode losslessly, including
// when the original was JPEG, so untouched decoded pixels remain identical.
func applyMask(ctx context.Context, original []byte, edited ops.RunResult, mask []byte) (ops.RunResult, error) {
	src, _, err := ops.Decode(original)
	if err != nil {
		return ops.RunResult{}, err
	}
	dst, _, err := ops.Decode(edited.Bytes)
	if err != nil {
		return ops.RunResult{}, err
	}
	area, _, err := ops.Decode(mask)
	if err != nil {
		return ops.RunResult{}, err
	}
	base, err := blendMask(ctx, src, dst, area)
	if err != nil {
		return ops.RunResult{}, err
	}
	edited.Bytes, err = encodePNG(base)
	edited.Format, edited.Mime = ops.FormatPNG, "image/png"
	return edited, err
}

func blendMask(ctx context.Context, src, dst, area image.Image) (image.Image, error) {
	if src.Bounds().Size() != dst.Bounds().Size() {
		return nil, fmt.Errorf("apply this size change to the whole photo")
	}
	base := imaging.Clone(src)
	top := imaging.Clone(dst)
	if base.Bounds().Size() != area.Bounds().Size() {
		area = imaging.Resize(area, base.Bounds().Dx(), base.Bounds().Dy(), imaging.NearestNeighbor)
	}
	// Use the standard alpha-weighted Gray conversion without allocating
	// an interface value for each pixel. Reuse one row for large masks.
	row := image.NewGray(image.Rect(0, 0, base.Bounds().Dx(), 1))
	for y := 0; y < base.Bounds().Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		draw.Draw(row, row.Bounds(), area, image.Pt(0, y), draw.Src)
		for x, v := range row.Pix {
			m := int(v)
			if m == 0 {
				continue
			}
			idx := base.PixOffset(x, y)
			for ch := idx; ch < idx+4; ch++ {
				base.Pix[ch] = byte((int(base.Pix[ch])*(255-m) + int(top.Pix[ch])*m + 127) / 255)
			}
		}
	}
	return base, nil
}
