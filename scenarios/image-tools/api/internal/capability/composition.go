package capability

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// A composed tool is declared alongside its ports. Private swap regions
// and named presets describe what to run. Playback lives in internal/steps.
// Stage kinds an extent may declare.
const (
	// ExtentSwap runs the operation's own model: it produces the first image.
	ExtentSwap = "swap"
	// ExtentRecolour takes the colour of a region of the reference onto the same
	// region of the working image (segment both, then colour transfer).
	ExtentRecolour = "recolour"
	// ExtentRestyle has a general editor redo a region with the reference's look
	// (the hairstyle), then lays only that region of its result into the working
	// image, so the face the swap produced is not re-rendered.
	ExtentRestyle = "restyle"
)

// ExtentSpec declares how much of a person an operation transfers. Each stage is
// one independent change (the inner face, skin tone, hair colour, the whole
// head); presets are named compositions of stages. The UI, the CLI and the
// engine all read this declaration, so adding a stage is data plus, when it
// needs a new kind, one executor.
type ExtentSpec struct {
	// Stages are listed in execution order: a swap stage first, then the stages
	// that adjust its result.
	Stages  []ExtentStage  `json:"stages"`
	Presets []ExtentPreset `json:"presets"`
	// DefaultPreset applies when the request names neither a preset nor stages.
	DefaultPreset string `json:"default_preset"`
}

// ExtentStage is one declared stage.
type ExtentStage struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	LabelKey string `json:"label_key"`
	DescKey  string `json:"desc_key"`
	// Replaces names the stage this one stands in for (the whole head replaces the
	// inner face), so both can never run.
	Replaces string `json:"replaces,omitempty"`
	// Model pins the model that runs a swap stage (a general editor for the
	// whole head) and Prompt is the instruction it is given.
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// StrengthParam is the op parameter that scales a swap stage, 0..1.
	StrengthParam string `json:"strength_param,omitempty"`
	// Region and ReferenceRegion are the phrases that select the part of the
	// working image and of the reference a recolour stage matches; MaskModel is
	// the parser that resolves them. A restyle stage uses Region alone: the part
	// of the working image and of the editor's result that it lays in.
	Region          string `json:"region,omitempty"`
	ReferenceRegion string `json:"reference_region,omitempty"`
	MaskModel       string `json:"mask_model,omitempty"`
	// ReferenceFrom is where a recolour stage reads its colour: ReferenceImage
	// (default) or ReferenceWorking.
	ReferenceFrom string `json:"reference_from,omitempty"`
	// Transfer is the colour-transfer parameters of a recolour stage.
	Transfer map[string]float64 `json:"transfer,omitempty"`
	// Option names the op parameter that picks how a stage runs (skin_target:
	// source or body); Variants declare each choice and DefaultVariant applies when
	// the request does not name one. A variant overrides the stage's own region,
	// reference and transfer fields.
	Option         string                   `json:"option,omitempty"`
	DefaultVariant string                   `json:"default_variant,omitempty"`
	Variants       map[string]ExtentVariant `json:"variants,omitempty"`
	// Composite is the mask-composite parameters of a restyle stage.
	Composite map[string]float64 `json:"composite,omitempty"`
}

// Where a recolour stage reads the colour it moves from.
const (
	// ReferenceImage is the reference photo the request supplies (the source person).
	ReferenceImage = "reference"
	// ReferenceWorking is the working image itself (the target's own body).
	ReferenceWorking = "working"
)

// ExtentVariant is one way a stage can run. Empty fields keep the stage's own.
type ExtentVariant struct {
	LabelKey string `json:"label_key"`
	DescKey  string `json:"desc_key"`
	// Region and ReferenceRegion are the phrases selecting the part of the working
	// image to recolour and the part of the colour source to take the colour from.
	Region          string `json:"region,omitempty"`
	ReferenceRegion string `json:"reference_region,omitempty"`
	// ReferenceFrom is ReferenceImage (default) or ReferenceWorking.
	ReferenceFrom string `json:"reference_from,omitempty"`
	// Transfer overrides entries of the stage's colour-transfer parameters.
	Transfer map[string]float64 `json:"transfer,omitempty"`
}

// ExtentPreset is a named set of stages.
type ExtentPreset struct {
	ID       string   `json:"id"`
	LabelKey string   `json:"label_key"`
	DescKey  string   `json:"desc_key"`
	Stages   []string `json:"stages"`
}

// PresetSpec supplies defaults, bindings and ordered follow-up operations.
type PresetSpec struct {
	// Runs is the operation the request becomes.
	Runs string `json:"runs"`
	// Model is the optional model used when the caller names none. Empty (or
	// "auto") delegates to the operation's best-fit installed model selection.
	Model string `json:"model,omitempty"`
	// Adapters are the conditioning adapters the preset adds, in the order given.
	Adapters []PresetAdapter `json:"adapters"`
	// Prompt wraps the caller's prompt: {prompt} is replaced by it. Empty uses the
	// caller's prompt as written.
	Prompt string `json:"prompt,omitempty"`
	// Negative, Steps and CfgScale are used when the caller gave none.
	Negative string  `json:"negative,omitempty"`
	Steps    int     `json:"steps,omitempty"`
	CfgScale float64 `json:"cfg_scale,omitempty"`
	// Default canvas and seed make named book-art recipes reproducible. A caller
	// may override every default; a seed override is required for distinct figures.
	Width  int   `json:"width,omitempty"`
	Height int   `json:"height,omitempty"`
	Seed   int64 `json:"seed,omitempty"`
	// PostSteps is the declared deterministic hand-off after generation. It is
	// consumed by multi-step clients; generation jobs remain one operation each.
	PostSteps []PresetPostStep `json:"post_steps,omitempty"`
}

// PresetPostStep is one ordered operation in a preset's follow-up recipe.
type PresetPostStep struct {
	Operation string          `json:"operation"`
	Params    json.RawMessage `json:"params,omitempty"`
}

// PromptPlaceholder marks where the caller's prompt goes in a preset's Prompt.
const PromptPlaceholder = "{prompt}"

// PresetAdapter is one standing adapter of a preset.
type PresetAdapter struct {
	// ID is the adapter catalog id.
	ID string `json:"id"`
	// Input names the port whose upload the adapter reads (its control or
	// reference image). An adapter whose port was not supplied is left out, so an
	// optional port makes its adapter optional.
	Input string `json:"input"`
	// Scale is the strength used when ScaleParam is absent from the request; 0
	// takes the adapter's own default.
	Scale float64 `json:"scale,omitempty"`
	// ScaleParam is the op parameter that sets this adapter's strength.
	ScaleParam string `json:"scale_param,omitempty"`
}

// ImagePort is the input name of an operation's primary image port.
const ImagePort = "image"

func (r *Registry) validatePreset(m Manifest) error {
	p := m.Preset
	target, ok := r.byID[p.Runs]
	switch {
	case !ok:
		return fmt.Errorf("preset runs unknown operation %q", p.Runs)
	case target.Preset != nil:
		return fmt.Errorf("preset cannot run another preset %q", p.Runs)
	case target.Engine != EngineAI || m.Engine != EngineAI:
		return fmt.Errorf("both the preset and its target must use engine ai")
	case p.Prompt != "" && !strings.Contains(p.Prompt, PromptPlaceholder):
		return fmt.Errorf("preset prompt must contain %s", PromptPlaceholder)
	}
	if err := p.checkDefaults(); err != nil {
		return err
	}
	if err := r.checkPostSteps(p.PostSteps); err != nil {
		return err
	}
	return r.checkAdapters(m)
}

func (p *PresetSpec) checkDefaults() error {
	if min(p.Steps, p.Width, p.Height) < 0 || p.Seed < 0 || p.CfgScale < 0 {
		return fmt.Errorf("negative preset steps, dimensions, seed or cfg_scale")
	}
	return nil
}

func (r *Registry) checkPostSteps(steps []PresetPostStep) error {
	for i, step := range steps {
		if !slices.Contains([]Engine{EngineCompute, EngineAI}, r.byID[step.Operation].Engine) {
			return fmt.Errorf("post_step %d names unknown or non-executable operation %q", i, step.Operation)
		}
		if len(step.Params) == 0 {
			continue
		}
		var values map[string]any
		if err := json.Unmarshal(step.Params, &values); err != nil || values == nil {
			return fmt.Errorf("post_step %d params must be an object", i)
		}
		if err := r.ValidateSettings(step.Operation, values); err != nil {
			return fmt.Errorf("post_step %d params: %w", i, err)
		}
	}
	return nil
}

func (r *Registry) checkAdapters(m Manifest) error {
	for _, a := range m.Preset.Adapters {
		if a.ID == "" || strings.TrimSpace(a.ID) != a.ID {
			return fmt.Errorf("preset has an invalid adapter id")
		}
		if _, ok := m.IO.input(a.Input); !ok {
			return fmt.Errorf("adapter %q reads undeclared port %q", a.ID, a.Input)
		}
		if a.Scale < 0 {
			return fmt.Errorf("adapter %q has a negative scale", a.ID)
		}
		if a.ScaleParam != "" && r.schemas[m.ID].Property(a.ScaleParam) == nil {
			return fmt.Errorf("adapter %q scale_param %q is not in the params_schema", a.ID, a.ScaleParam)
		}
	}
	return nil
}

// PresetTarget reports what a preset operation runs: the target operation, the
// default model (empty when the preset names none) and its standing adapters.
// The submit edge uses it to expand the request; the read-only explain surface
// uses it for the same expansion so `--explain` describes the job that would run.
func PresetTarget(op string) (runs string, model string, adapters []PresetAdapter, ok bool) {
	m, found := Get(op)
	if !found || m.Preset == nil {
		return "", "", nil, false
	}
	return m.Preset.Runs, m.Preset.PinnedModel(), m.Preset.Adapters, true
}

// PinnedModel leaves automatic selection to the ordinary model chooser.
func (p *PresetSpec) PinnedModel() string {
	if p == nil || p.Model == "auto" {
		return ""
	}
	return p.Model
}
