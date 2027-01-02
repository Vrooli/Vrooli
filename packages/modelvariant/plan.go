package modelvariant

import (
	"fmt"
	"maps"
	"strings"
	"time"
)

// BuildInput is the caller-supplied identity and artifacts for a plan. The
// builder fills recipe defaults, derives the dataset pin and lineage, and
// computes the deterministic plan digest.
type BuildInput struct {
	JobID               string
	ExperimentID        string
	ArmID               string
	Role                string
	RecipeID            string
	Catalog             Catalog
	Base                ArtifactPin
	BaseRuntimeIdentity *RuntimeIdentity
	Dataset             *DatasetManifest
	DatasetSplit        string
	Teacher             *ArtifactPin
	Adapter             *ArtifactPin
	Evaluation          EvaluationPin
	Output              ArtifactTarget
	Capacity            Capacity
	Rights              RightsPin
	BaseRights          RightsPin
	DatasetRights       *RightsPin
	Overrides           *RecipeParameters
	Seed                int64
	RuntimeTargets      []RuntimePin
	WorkerRuntimeSHA256 string
	ToolPins            []ToolPin
	Now                 time.Time
}

// BuildPlan validates the inputs and produces an immutable plan.
func BuildPlan(in BuildInput) (Plan, error) {
	if err := ValidateCatalog(in.Catalog); err != nil {
		return Plan{}, err
	}
	recipe, err := in.Catalog.Resolve(in.RecipeID)
	if err != nil {
		return Plan{}, err
	}
	if recipe.Evaluation.RequireFidelity && !in.Evaluation.RequireFidelity {
		return Plan{}, fmt.Errorf("%w: recipe %q requires evaluation.require_fidelity", ErrInvalidPlan, recipe.ID)
	}
	params := recipe.Parameters.Merge(in.Overrides)
	if err := ValidateParameters(recipe.Kind, params); err != nil {
		return Plan{}, fmt.Errorf("recipe %q parameters: %w", recipe.ID, err)
	}
	if err := ValidateArtifactPin(in.Base); err != nil {
		return Plan{}, fmt.Errorf("base artifact: %w", err)
	}
	if !formatAccepted(recipe.Inputs.BaseFormats, in.Base.Format) {
		return Plan{}, fmt.Errorf("%w: recipe %q does not accept base format %q", ErrInvalidPlan, recipe.ID, in.Base.Format)
	}
	if in.BaseRights.Ref == "" {
		in.BaseRights = in.Base.Rights
	}
	if err := validateRightsPin(in.BaseRights, false); err != nil {
		return Plan{}, fmt.Errorf("base rights: %w", err)
	}
	if recipe.Inputs.RequiresDataset && in.Dataset == nil {
		return Plan{}, fmt.Errorf("%w: recipe %q requires a dataset", ErrInvalidPlan, recipe.ID)
	}
	if recipe.Inputs.RequiresAdapter && in.Adapter == nil {
		return Plan{}, fmt.Errorf("%w: recipe %q requires an adapter", ErrInvalidPlan, recipe.ID)
	}
	if recipe.Inputs.RequiresTeacher && in.Teacher == nil {
		return Plan{}, fmt.Errorf("%w: recipe %q requires a teacher artifact", ErrInvalidPlan, recipe.ID)
	}
	split := strings.TrimSpace(in.DatasetSplit)
	if split == "" {
		split = "train"
	}
	var datasetPin *DatasetPin
	var datasetRights *RightsPin
	if in.Dataset != nil {
		pin, err := BuildDatasetPin(*in.Dataset, split)
		if err != nil {
			return Plan{}, err
		}
		datasetPin = &pin
		rights := in.Dataset.Rights
		datasetRights = &rights
	}
	if in.DatasetRights != nil {
		if err := validateRightsPin(*in.DatasetRights, false); err != nil {
			return Plan{}, fmt.Errorf("dataset rights: %w", err)
		}
		datasetRights = in.DatasetRights
	}
	if err := validateRightsPin(in.Rights, false); err != nil {
		return Plan{}, fmt.Errorf("candidate rights: %w", err)
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	plan := Plan{
		Schema:              Schema,
		JobID:               in.JobID,
		ExperimentID:        in.ExperimentID,
		ArmID:               in.ArmID,
		Role:                in.Role,
		Recipe:              withParams(recipe, params),
		Base:                in.Base,
		BaseRuntimeIdentity: in.BaseRuntimeIdentity,
		Dataset:             datasetPin,
		Teacher:             in.Teacher,
		Adapter:             in.Adapter,
		Evaluation:          in.Evaluation,
		Output:              in.Output,
		Capacity:            in.Capacity,
		Rights:              in.Rights,
		BaseRights:          in.BaseRights,
		DatasetRights:       datasetRights,
		CreatedAt:           now,
	}
	// Resolve speech transfer requirements before computing the plan digest.
	plan.Evaluation.Guardrails = inheritSpeechLimits(in.Evaluation.Guardrails, recipe.Evaluation.Guardrails)
	plan.Evaluation.SpeechRateCeilings = inheritSpeechLimits(in.Evaluation.SpeechRateCeilings, recipe.Evaluation.SpeechRateCeilings)
	plan.Steps = buildSteps(plan, in.Seed)
	plan.Tools = toolsForPlan(plan, in.ToolPins)
	plan.RuntimeTargets = runtimeTargets(recipe, in.RuntimeTargets)
	plan.WorkerRuntimeSHA256 = strings.TrimSpace(in.WorkerRuntimeSHA256)
	plan.Rights.Lineage = lineageFor(plan)
	digest, err := PlanDigest(plan)
	if err != nil {
		return Plan{}, err
	}
	plan.PlanSHA256 = digest
	if err := ValidatePlan(plan); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

func inheritSpeechLimits(supplied, defaults map[string]float64) map[string]float64 {
	limits := maps.Clone(supplied)
	for name, limit := range defaults {
		if !speechErrorRate(name) {
			continue
		}
		if limits == nil {
			limits = make(map[string]float64)
		}
		if _, exists := limits[name]; !exists {
			limits[name] = limit
		}
	}
	return limits
}

func withParams(recipe Recipe, params RecipeParameters) Recipe {
	recipe.Parameters = params
	return recipe
}

func formatAccepted(accepted []string, format string) bool {
	for _, candidate := range accepted {
		if candidate == "*" || strings.EqualFold(candidate, format) {
			return true
		}
	}
	return false
}

func buildSteps(plan Plan, seed int64) []Step {
	p := plan.Recipe.Parameters
	switch plan.Recipe.Kind {
	case KindQuantize:
		return []Step{{
			ID:           "quantize",
			Operation:    "quantize",
			Engine:       plan.Recipe.Engine,
			Tool:         "llama-quantize",
			Parameters:   p,
			InputSHA256:  baseSHAs(plan),
			Seed:         seed,
			OutputKind:   "gguf",
			OutputFormat: "gguf",
		}}
	case KindLoRASFT, KindQLoRASFT, KindDistill, KindImageLoRASFT, KindAudioCTCLoRA:
		tool := "peft-trainer"
		if plan.Recipe.Kind == KindImageLoRASFT {
			tool = "image-lora-trainer"
		} else if plan.Recipe.Kind == KindAudioCTCLoRA {
			tool = "audio-ctc-lora-trainer"
		}
		inputs := append([]string{}, baseSHAs(plan)...)
		if plan.Dataset != nil {
			for _, f := range plan.Dataset.Files {
				inputs = append(inputs, f.SHA256)
			}
		}
		if plan.Teacher != nil {
			for _, f := range plan.Teacher.Files {
				inputs = append(inputs, f.SHA256)
			}
		}
		return []Step{{
			ID:           "adapter_train",
			Operation:    string(plan.Recipe.Kind),
			Engine:       plan.Recipe.Engine,
			Tool:         tool,
			Parameters:   p,
			InputSHA256:  inputs,
			Seed:         seed,
			OutputKind:   plan.Recipe.Outputs.Kind,
			OutputFormat: plan.Recipe.Outputs.Format,
		}}
	case KindAbliterate:
		return []Step{{
			ID:           "abliterate",
			Operation:    "abliterate",
			Engine:       plan.Recipe.Engine,
			Tool:         "heretic",
			Parameters:   p,
			InputSHA256:  baseSHAs(plan),
			Seed:         seed,
			OutputKind:   plan.Recipe.Outputs.Kind,
			OutputFormat: plan.Recipe.Outputs.Format,
		}}
	case KindMerge:
		inputs := append([]string{}, baseSHAs(plan)...)
		for _, f := range plan.Adapter.Files {
			inputs = append(inputs, f.SHA256)
		}
		return []Step{{
			ID:           "merge",
			Operation:    "merge",
			Engine:       plan.Recipe.Engine,
			Tool:         "merge-tool",
			Parameters:   p,
			InputSHA256:  inputs,
			Seed:         seed,
			OutputKind:   plan.Recipe.Outputs.Kind,
			OutputFormat: plan.Recipe.Outputs.Format,
		}}
	case KindExport:
		inputs := append([]string{}, baseSHAs(plan)...)
		if plan.Adapter != nil {
			for _, f := range plan.Adapter.Files {
				inputs = append(inputs, f.SHA256)
			}
		}
		return []Step{{
			ID:           "export",
			Operation:    "export",
			Engine:       plan.Recipe.Engine,
			Tool:         "merge-tool",
			Parameters:   p,
			InputSHA256:  inputs,
			Seed:         seed,
			OutputKind:   plan.Recipe.Outputs.Kind,
			OutputFormat: plan.Recipe.Outputs.Format,
		}}
	default:
		return nil
	}
}

func baseSHAs(plan Plan) []string {
	out := make([]string, 0, len(plan.Base.Files))
	for _, f := range plan.Base.Files {
		out = append(out, f.SHA256)
	}
	return out
}

func toolsForPlan(plan Plan, supplied []ToolPin) []ToolPin {
	byName := map[string]ToolPin{}
	for _, tool := range supplied {
		byName[tool.Name] = tool
	}
	needed := map[string]ToolPin{}
	for _, step := range plan.Steps {
		name := step.Tool
		tool, ok := byName[name]
		if !ok {
			tool = ToolPin{Name: name, Version: "unpinned"}
		}
		needed[name] = tool
	}
	out := make([]ToolPin, 0, len(needed))
	for _, name := range sortedKeys(needed) {
		out = append(out, needed[name])
	}
	return out
}

func runtimeTargets(recipe Recipe, supplied []RuntimePin) []RuntimePin {
	if len(supplied) > 0 {
		return append([]RuntimePin(nil), supplied...)
	}
	names := recipe.Outputs.Serving
	if len(names) == 0 {
		if recipe.Kind == KindAudioCTCLoRA {
			// The training recipe emits an HF adapter and processor, but no
			// current Audio Tools runtime consumes that artifact. Do not infer
			// compatibility with text runtimes from the safetensors format.
			return nil
		}
		names = []string{"ollama", "llama-cpp-server"}
	}
	out := make([]RuntimePin, 0, len(names))
	for _, name := range names {
		out = append(out, RuntimePin{Name: name, Format: recipe.Outputs.Format, Serving: true})
	}
	return out
}

func lineageFor(plan Plan) []Component {
	out := append([]Component(nil), plan.Rights.Lineage...)
	add := func(kind, identity, revision, sha string) {
		if identity == "" || revision == "" {
			return
		}
		for _, existing := range out {
			if existing.Kind == kind && existing.Identity == identity && existing.Revision == revision {
				return
			}
		}
		out = append(out, Component{Kind: kind, Identity: identity, Revision: revision, SHA256: sha})
	}
	add("base_model", plan.Base.ModelID, plan.Base.Revision, firstFileSHA(plan.Base.Files))
	if plan.Dataset != nil {
		add("dataset", plan.Dataset.ID, plan.Dataset.Revision, plan.Dataset.ManifestSHA256)
	}
	if plan.Adapter != nil {
		add("adapter", plan.Adapter.ModelID, plan.Adapter.Revision, firstFileSHA(plan.Adapter.Files))
	}
	if plan.Teacher != nil {
		add("teacher", plan.Teacher.ModelID, plan.Teacher.Revision, firstFileSHA(plan.Teacher.Files))
	}
	add("recipe", plan.Recipe.ID, string(plan.Recipe.Kind), "")
	add("engine", plan.Recipe.Engine, plan.Steps[0].Tool, "")
	return out
}

func firstFileSHA(files []FilePin) string {
	if len(files) == 0 {
		return ""
	}
	return files[0].SHA256
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	// Small maps; insertion sort keeps the dependency surface tiny.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
