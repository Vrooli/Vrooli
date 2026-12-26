package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"image-tools/internal/capability"
	"image-tools/internal/opid"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

// A video command is one Steps submission. Only the existing job payload
// crosses a restart. The same binding decodes new choices, validates a
// retained request and selects the implementation that consumes that type.
type clipCommand struct {
	videoPayload
	operation string
	render    func(*clipRun) (video.Info, error)
}

func bind[T any](p *clipCommand, field **T, fresh bool, run func(*clipRun, T) (video.Info, error)) any {
	if fresh {
		*field = new(T)
	}
	if *field == nil {
		return nil
	}
	p.render = func(r *clipRun) (video.Info, error) { return run(r, **field) }
	return *field
}

func (p *clipCommand) settings(fresh bool) any {
	switch p.operation {
	case video.EditOperation:
		p.render = (*clipRun).edit
		return &p.Edit
	case video.AssembleOperation:
		p.render = (*clipRun).assemble
		return &struct{}{}
	case video.AnimateOperation, video.ContinueOperation:
		return bind(p, &p.Conditioned, fresh, (*clipRun).conditioned)
	case video.GenerateOperation:
		return bind(p, &p.Generate, fresh, (*clipRun).generate)
	case video.FaceSwapOperation, video.AppearanceOperation:
		return bind(p, &p.Face, fresh, (*clipRun).reference)
	case video.JoinOperation:
		return bind(p, &p.Join, fresh, (*clipRun).join)
	case video.OCROperation:
		return bind(p, &p.OCR, fresh, (*clipRun).readText)
	case video.AnalyzeOperation:
		return bind(p, &p.Analyze, fresh, (*clipRun).analyze)
	case video.StillsOperation:
		return bind(p, &p.Stills, fresh, (*clipRun).stills)
	case video.AnimationOperation:
		return bind(p, &p.Animation, fresh, (*clipRun).animation)
	case video.SegmentOperation:
		return bind(p, &p.Segment, fresh, (*clipRun).segment)
	case video.DeblurOperation:
		return bind(p, &p.Deblur, fresh, (*clipRun).deblur)
	default:
		return nil
	}
}

func decodeClip(ctx context.Context, op string, raw []byte, saved bool) (*clipCommand, error) {
	p := &clipCommand{operation: op}
	if saved {
		if err := json.Unmarshal(raw, &p.videoPayload); err != nil {
			return nil, err
		}
	}
	settings := p.settings(!saved)
	if settings == nil || saved && p.multipleBodies() {
		return nil, rejectClip(400, "unsupported or incomplete video command: "+op)
	}
	if !saved && decodeVideoParams(raw, settings) != nil {
		if p.Face != nil {
			return nil, invalidClipReference
		}
		return nil, rejectClip(400, "invalid video operation parameters")
	}
	if v, ok := settings.(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			return nil, &clipError{422, err}
		}
	}
	if p.Face != nil && !p.Face.valid(op) {
		return nil, invalidClipReference
	}
	if err := checkClipConsent(ctx, settings); err != nil {
		return nil, err
	}
	return p, nil
}

// Existing job envelopes always include the edit object. The other optional
// bodies are mutually exclusive. An unrelated body must never change which
// inputs we stage, which model we admit or which consent flag we read.
func (p *clipCommand) multipleBodies() bool {
	count := 0
	for _, set := range []bool{p.operation == video.EditOperation, p.operation == video.AssembleOperation,
		p.Generate != nil, p.Conditioned != nil, p.Face != nil, p.Join != nil, p.Analyze != nil, p.OCR != nil,
		p.Stills != nil, p.Animation != nil, p.Segment != nil, p.Deblur != nil} {
		if set {
			count++
		}
	}
	return count != 1 || p.operation != video.EditOperation && p.Edit.UsesOverlayImage()
}

func checkClipConsent(ctx context.Context, settings any) error {
	var affirmed bool
	switch s := settings.(type) {
	case *referenceClipParams:
		affirmed = s.Consent
	case *video.Continuation:
		affirmed = s.Consent
	default:
		return nil
	}
	need := safety.ConsentRequirement{Required: true, Reason: "affirm consent from everyone depicted in the input"}
	if !need.Preview(ctx, affirmed).Allowed {
		return rejectClip(403, need.Reason)
	}
	return nil
}

var invalidClipReference = rejectClip(422, "invalid clip frame rate, face indexes or appearance parts")

func requiresClipModel(operation string) bool {
	manifest, ok := capability.Get(operation)
	return ok && manifest.Engine == capability.EngineVideo && manifest.Requires.Weights
}

func videoInputLimit(operation string) int64 {
	if operation == video.AnimateOperation {
		return maxClipReferenceBytes
	}
	return video.MaxInputBytes
}

func (p *clipCommand) pair() bool {
	return p.Join != nil || p.Analyze != nil && p.Analyze.CompareReference
}

func (p *clipCommand) mediaBudget() int64 {
	n := videoInputLimit(p.operation)
	if p.pair() {
		n *= 2
	}
	return n
}

func (p *clipCommand) imagePart() string {
	switch {
	case p.Face != nil:
		return "reference"
	case p.operation == video.EditOperation && p.Edit.UsesOverlayImage():
		return opid.Overlay
	case p.Segment != nil && p.Segment.UseBackgroundImage:
		return "background"
	default:
		return ""
	}
}

// A retained revision must stay in its caller's readable namespace.
// Multipart commands can use only private, content-addressed uploads.
func (p *clipCommand) validateMedia() error {
	accepted := func(ref, prefix string, required bool) bool {
		if !required {
			return ref == ""
		}
		if p.FromRevision {
			return storage.CanReadArtifact(ref)
		}
		return storage.HasVideoPrefix(ref, prefix)
	}

	if !accepted(p.Input, videoInputPrefix, p.Generate == nil) {
		return rejectClip(422, "choose a stored clip or image")
	}
	if !accepted(p.NextInput, videoInputPrefix, p.pair()) {
		return rejectClip(422, "choose the other clip")
	}
	// Older face jobs used the original private media namespace.
	prefix := videoStillPrefix
	if p.Face != nil {
		prefix = videoInputPrefix
	}
	if !accepted(p.Reference, prefix, p.imagePart() != "") {
		return rejectClip(422, "choose a reference image")
	}
	return nil
}

func decodeVideoParams(raw []byte, settings any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return errors.New("video parameters must be one JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(settings)
}
