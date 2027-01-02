// Package steps owns immutable edits, their content identities and playback.
package steps

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"image-tools/internal/jobs"
	"image-tools/internal/ops"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
)

type Blobs interface {
	Get(context.Context, string) (io.ReadCloser, string, error)
	Write(context.Context, storage.OutputTarget, io.Reader, string) (string, error)
}

type Recorder interface {
	RecordContext(context.Context, jobs.Spec, string, error) (jobs.Job, error)
}

var ErrPersistence = errors.New("could not retain this edit")

func digest(data []byte) string {
	d := sha256.Sum256(data)
	return hex.EncodeToString(d[:])
}

// StoreInput shares an immutable, owner-scoped upload across edits and reports.
func StoreInput(ctx context.Context, blobs Blobs, data []byte) (string, error) {
	ref := storage.InputPrefix + "steps/" + digest(data)
	// Never rewrite an existing original. Identical multipart edits share the bytes.
	if r, _, err := blobs.Get(ctx, ref); err == nil {
		r.Close()
		return ref, nil
	}
	return blobs.Write(ctx, storage.OutputTarget{BlobKey: ref}, bytes.NewReader(data), http.DetectContentType(data))
}

// Instant is also the single-step /ops request. Pixel attachments stay in
// managed storage and never enter a job payload or a settings digest.
type Instant struct {
	previewEdge int
	previews    *previewSourceCache
	OperationID string
	PlateRefs   []string
	Operation   string
	Input       []byte
	InputRef    string
	OverlayRef  string
	Mask        []byte
	MaskRef     string
	Params      *ops.Settings
	OutputPath  string
	Recipe      string
}

type provenance struct {
	Operation  string            `json:"operation"`
	Recipe     string            `json:"recipe"`
	InputRef   string            `json:"input_ref"`
	InputSHA   string            `json:"input_sha256"`
	OverlayRef string            `json:"overlay_ref,omitempty"`
	MaskRef    string            `json:"mask_ref,omitempty"`
	PlateRefs  []string          `json:"plate_refs,omitempty"`
	Params     map[string]string `json:"params"`
}

func (in Instant) payload(ctx context.Context, blobs Blobs, retain bool) ([]byte, error) {
	settings := *in.Params
	settings.OverlayImage = nil
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	var values map[string]json.RawMessage
	if err = json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	values["seed"] = json.RawMessage(strconv.FormatInt(settings.Seed, 10))
	p := provenance{Operation: in.Operation, Recipe: in.Recipe, InputRef: in.InputRef, InputSHA: digest(in.Input), MaskRef: in.MaskRef, OverlayRef: in.OverlayRef, Params: map[string]string{}}
	for name, raw := range values {
		value := string(raw)
		if strings.HasPrefix(value, "\"") {
			if err = json.Unmarshal(raw, &value); err != nil {
				return nil, err
			}
		}
		p.Params[name] = value
	}
	if retain {
		if p.InputRef == "" {
			p.InputRef, err = StoreInput(ctx, blobs, in.Input)
			if err != nil {
				return nil, err
			}
		}
		if p.OverlayRef == "" && len(in.Params.OverlayImage) > 0 {
			p.OverlayRef, err = StoreInput(ctx, blobs, in.Params.OverlayImage)
			if err != nil {
				return nil, err
			}
		}
		for i, plate := range settings.Plates {
			if i < len(in.PlateRefs) {
				p.PlateRefs = append(p.PlateRefs, in.PlateRefs[i])
				continue
			}
			key, err := StoreInput(ctx, blobs, plate.Image)
			if err != nil {
				return nil, err
			}
			p.PlateRefs = append(p.PlateRefs, key)
		}
	}
	if p.Recipe == "" {
		p.Recipe = identity(in.Operation, p.Params, p.InputSHA, "", append([]string{p.OverlayRef, p.MaskRef}, p.PlateRefs...))
	}
	return json.Marshal(p)
}

// Always ask about the original inputs, even when rendering a reduced preview.
func (in Instant) pixels(ctx context.Context) (ops.RunResult, string, error) {
	if err := ctx.Err(); err != nil {
		return ops.RunResult{}, "", err
	}
	parts := [][]byte{in.Input}
	if len(in.Mask) > 0 {
		parts = append(parts, in.Mask)
	}
	if len(in.Params.OverlayImage) > 0 {
		parts = append(parts, in.Params.OverlayImage)
	}
	for i, plate := range in.Params.Plates {
		if i < len(in.PlateRefs) && in.PlateRefs[i] == in.InputRef {
			continue
		}
		parts = append(parts, plate.Image)
	}
	ctx, err := safety.BeginEdit(ctx, in.Operation, parts...)
	if err != nil {
		return ops.RunResult{}, "", err
	}
	var result ops.RunResult
	if in.previewEdge > 0 {
		result, err = in.previewPixels(ctx)
	} else {
		result, err = in.render(ctx)
	}
	if err != nil {
		return ops.RunResult{}, "", err
	}
	if err := ctx.Err(); err != nil {
		return ops.RunResult{}, "", err
	}
	var decision string
	result.Bytes, decision, err = safety.FinishEdit(ctx, result.Bytes)
	var review *safety.ReviewError
	if errors.As(err, &review) {
		err = jobs.Kinded(jobs.FailureSafetyUnavailable, err)
	}
	return result, decision, err
}

func (in Instant) render(ctx context.Context) (ops.RunResult, error) {
	settings := *in.Params
	if len(in.Mask) > 0 {
		settings.Format = ops.FormatPNG
	}
	result, err := ops.ExecuteContext(ctx, in.Operation, in.Input, &settings)
	if err != nil {
		return ops.RunResult{}, err
	}
	if len(in.Mask) > 0 {
		result, err = applyMask(ctx, in.Input, result, in.Mask)
		if err != nil {
			return ops.RunResult{}, err
		}
	}
	return result, nil
}

// Run uses the same verification, recording and publication order for a
// multipart request and a revision. Failed or refused work publishes no bytes.
func (in Instant) Run(ctx context.Context, blobs Blobs, records Recorder) (ops.RunResult, jobs.Job, error) {
	res, decision, runErr := in.pixels(ctx)
	payload, err := in.payload(ctx, blobs, runErr == nil)
	if err != nil {
		return ops.RunResult{}, jobs.Job{}, fmt.Errorf("%w: %w", ErrPersistence, err)
	}
	spec := jobs.Spec{ClientOperationID: in.OperationID, RequestFingerprint: in.Recipe, Operation: in.Operation, Lane: jobs.LaneCPU, Payload: payload, Meta: safety.ResultMeta(ctx, res.Bytes, decision)}
	if runErr != nil {
		_, _ = records.RecordContext(ctx, spec, "", runErr)
		return ops.RunResult{}, jobs.Job{}, runErr
	}
	for key, value := range res.ResolvedParams {
		spec.Meta["resolved_"+key] = strconv.FormatFloat(value, 'f', -1, 64)
	}
	spec.Meta["format"] = res.Format
	spec.Meta["mime"] = res.Mime
	spec.Meta["width"] = strconv.Itoa(res.Width)
	spec.Meta["height"] = strconv.Itoa(res.Height)
	target := storage.OutputTarget{LocalPath: in.OutputPath}
	if in.OutputPath == "" {
		ext := res.Format
		if ext == ops.FormatJPEG {
			ext = "jpg"
		}
		target.BlobKey = "out/" + digest(res.Bytes) + "." + ext
	}
	jobs.OutputClaims.RLock()
	defer jobs.OutputClaims.RUnlock()
	ref, err := blobs.Write(ctx, target, bytes.NewReader(res.Bytes), res.Mime)
	if err != nil {
		return ops.RunResult{}, jobs.Job{}, fmt.Errorf("%w: %w", ErrPersistence, err)
	}
	job, err := records.RecordContext(ctx, spec, ref, nil)
	if err != nil {
		return ops.RunResult{}, jobs.Job{}, fmt.Errorf("%w: %w", ErrPersistence, err)
	}
	return res, job, nil
}
