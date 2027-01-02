package looks

import (
	"image-tools/internal/opid"

	looksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks"
)

// det builds a deterministic (internal/ops) step.
func det(op string, params map[string]string) *looksv1.LookStep {
	return &looksv1.LookStep{Operation: op, Kind: looksv1.StepKind_STEP_KIND_DETERMINISTIC, Params: params}
}

// ai builds a model-backed (internal/ai) step.
func aiStep(op string, params map[string]string) *looksv1.LookStep {
	if params == nil {
		params = map[string]string{}
	}
	return &looksv1.LookStep{Operation: op, Kind: looksv1.StepKind_STEP_KIND_AI, Params: params}
}

// BuiltinLooks returns the seeded, read-only Look library. Film/camera Looks are
// pure-deterministic (their RenderPreview runs fully on any host with no model);
// style/enhance Looks carry AI steps whose preview is deferred to a Workspace
// run. The set is deliberately small and curated — the library is meant to grow
// via operator-created custom Looks (CreateLook), which this baseline seeds the
// vocabulary for.
//
// Order here is the stable display order (built-ins always sort before custom).
func BuiltinLooks() []*looksv1.Look {
	return []*looksv1.Look{
		{
			Id:          "polaroid-600",
			Name:        "Polaroid 600",
			Description: "Warm, faded instant-film grade — lifted blacks, soft contrast, creamy midtones.",
			Kind:        looksv1.LookKind_LOOK_KIND_FILM,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.Adjust, map[string]string{"brightness": "6", "contrast": "-8", "saturation": "-12", "gamma": "1.08"}),
			},
		},
		{
			Id:          "noir",
			Name:        "Noir",
			Description: "High-contrast black & white — dramatic, filmic monochrome.",
			Kind:        looksv1.LookKind_LOOK_KIND_FILM,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.Filter, map[string]string{"filter": "grayscale"}),
				det(opid.Adjust, map[string]string{"contrast": "18"}),
			},
		},
		{
			Id:          "book-ink",
			Name:        "Book Ink (1-bit)",
			Description: "One-colour ink for workbook and low-ink interiors: grayscale, firm contrast, then a two-level threshold. Pairs with a line-art prompt; check the wrists and fine detail before print. (in-process)",
			Kind:        looksv1.LookKind_LOOK_KIND_FILM,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.Filter, map[string]string{"filter": "grayscale"}),
				det(opid.Adjust, map[string]string{"contrast": "40"}),
				det(opid.Posterize, map[string]string{"levels": "2"}),
			},
		},
		{
			Id:          "old-ipod",
			Name:        "Early Camera Phone",
			Description: "Washed, soft, low-saturation look of a 2000s phone camera.",
			Kind:        looksv1.LookKind_LOOK_KIND_CAMERA,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.Adjust, map[string]string{"saturation": "-25", "contrast": "-6"}),
				det(opid.Filter, map[string]string{"filter": "blur", "amount": "0.6"}),
			},
		},
		{
			Id:          "golden-hour",
			Name:        "Golden Hour",
			Description: "Warm sunset color grade — amber highlights, gentle glow.",
			Kind:        looksv1.LookKind_LOOK_KIND_FILM,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.Adjust, map[string]string{"brightness": "5", "saturation": "12", "hue": "8", "gamma": "0.95"}),
			},
		},
		{
			Id:          "vivid-pop",
			Name:        "Vivid Pop",
			Description: "Punchy, saturated, high-contrast — social-ready vibrance.",
			Kind:        looksv1.LookKind_LOOK_KIND_CAMERA,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.Adjust, map[string]string{"saturation": "30", "contrast": "12"}),
			},
		},
		{
			Id:             "anime",
			Name:           "Anime",
			Description:    "Redraw the subject in clean anime style — cel shading, vibrant flat colors. (model-backed)",
			Kind:           looksv1.LookKind_LOOK_KIND_STYLE,
			Builtin:        true,
			PromptTemplate: "Redraw {subject} in a clean anime art style: cel shading, bold outlines, vibrant flat colors. {prompt}",
			Params:         map[string]string{"strength": "0.6"},
			Steps: []*looksv1.LookStep{
				aiStep(opid.EditInstruct, nil),
			},
		},
		{
			Id:             "photoreal",
			Name:           "Photoreal",
			Description:    "Make the subject look like a real photograph — natural lighting, real skin texture. (model-backed)",
			Kind:           looksv1.LookKind_LOOK_KIND_STYLE,
			Builtin:        true,
			PromptTemplate: "Make {subject} look like a photorealistic photograph: natural lighting, realistic skin texture and pores, true-to-life color. {prompt}",
			Params:         map[string]string{"strength": "0.5"},
			Steps: []*looksv1.LookStep{
				aiStep(opid.EditInstruct, nil),
			},
		},
		{
			Id:          "restore-natural",
			Name:        "Restore & Naturalize",
			Description: "Upscale, then re-add realistic micro-texture so the result doesn't look plastic. (model-backed)",
			Kind:        looksv1.LookKind_LOOK_KIND_ENHANCE,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				aiStep(opid.Upscale, map[string]string{"scale": "2"}),
				aiStep(opid.Naturalize, map[string]string{"realism": "0.6", "face_aware": "true"}),
			},
		},
		{
			Id:          "portrait-detail",
			Name:        "Portrait Detail",
			Description: "Restore eye, brow and skin detail on a small face while keeping the person recognisable. Measured at fidelity 0.9: identity 0.89 to the source, eye-band sharpness roughly doubled. (model-backed)",
			Kind:        looksv1.LookKind_LOOK_KIND_ENHANCE,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				aiStep(opid.FaceRestore, map[string]string{"fidelity": "0.9", "score_threshold": "0.45"}),
			},
		},
		// ---------------------------------------------------------------------
		// Compound-technique Looks (plan Phase 5). These express the multi-step
		// techniques that have no single dedicated op as ORDERED Look steps over
		// the existing op/technique vocabulary — Looks is the one compound
		// substrate (no second pipeline format). Their model-backed steps make
		// them Workspace-previewed (not in-process), exactly like the style Looks.
		// ---------------------------------------------------------------------
		{
			Id:             "edit-via-img2img",
			Name:           "Edit (via img2img)",
			Description:    "Probabilistic edit for a base checkpoint with no true instruction-edit pipeline: low-strength img2img with your instruction as the prompt. Not identity-preserving like a dedicated edit model — the result re-imagines the whole frame. (model-backed)",
			Kind:           looksv1.LookKind_LOOK_KIND_STYLE,
			Builtin:        true,
			PromptTemplate: "{prompt}",
			Params:         map[string]string{"strength": "0.35"},
			Steps: []*looksv1.LookStep{
				aiStep(opid.ImageToImage, nil),
			},
		},
		{
			Id:             "outpaint-extend",
			Name:           "Outpaint (extend canvas)",
			Description:    "Expand the image beyond its borders: pad the canvas to the requested size, generate the new region with inpaint, then re-add micro-texture so the new border blends with the original. (model-backed)",
			Kind:           looksv1.LookKind_LOOK_KIND_ENHANCE,
			Builtin:        true,
			PromptTemplate: "Extend the scene naturally beyond its original borders, continuing the existing content. {prompt}",
			Steps: []*looksv1.LookStep{
				// Deterministic expand-canvas: the caller/Workspace supplies the
				// target width/height + gravity (the new region to fill); the
				// default is a centered, transparent pad the inpaint step regenerates.
				det(opid.Canvas, map[string]string{"gravity": "center", "background": "00000000"}),
				aiStep(opid.Inpaint, nil),
				aiStep(opid.Naturalize, map[string]string{"realism": "0.5"}),
			},
		},
		{
			Id:          "screenshot-cleanup",
			Name:        "Screenshot Cleanup",
			Description: "Trim the window chrome, frame, and letterbox bands around a screenshot's subject, then upscale what is left so it holds up in a page. The trim is deterministic; the upscale needs a model.",
			Kind:        looksv1.LookKind_LOOK_KIND_ENHANCE,
			Builtin:     true,
			Steps: []*looksv1.LookStep{
				det(opid.ScreenshotCleanup, map[string]string{"padding_px": "0"}),
				aiStep(opid.Upscale, map[string]string{"scale": "2"}),
			},
		},
		{
			Id:             "hi-res-fix",
			Name:           "Hi-Res Fix",
			Description:    "Super-resolve, then refine with a low-strength img2img pass so the upscaled detail is coherent rather than merely interpolated — the classic high-resolution-fix chain. (model-backed)",
			Kind:           looksv1.LookKind_LOOK_KIND_ENHANCE,
			Builtin:        true,
			PromptTemplate: "{prompt}",
			Steps: []*looksv1.LookStep{
				aiStep(opid.Upscale, map[string]string{"scale": "2"}),
				aiStep(opid.ImageToImage, map[string]string{"strength": "0.3"}),
			},
		},
	}
}
