package modelvariant

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// EngineEnv is the injectable process environment an engine probes. Tests use
// it to avoid depending on the host toolchain.
type EngineEnv struct {
	Getenv   func(string) string
	LookPath func(string) (string, error)
}

// DefaultEngineEnv returns the real process environment.
func DefaultEngineEnv() EngineEnv {
	return EngineEnv{Getenv: os.Getenv, LookPath: exec.LookPath}
}

func (e EngineEnv) getenv(key string) string {
	if e.Getenv == nil {
		return os.Getenv(key)
	}
	return e.Getenv(key)
}

func (e EngineEnv) lookPath(name string) (string, error) {
	if e.LookPath == nil {
		return exec.LookPath(name)
	}
	return e.LookPath(name)
}

// EngineContext is the resolved input for one step invocation.
type EngineContext struct {
	Plan                Plan
	Recipe              Recipe
	Step                Step
	OutputPath          string
	WorkDir             string
	ResumeFrom          string
	DatasetFilePinsPath string
	Env                 []string
}

// StepOptions carries run-scoped input that is deliberately not part of the
// immutable plan, such as a checkpoint discovered after an interruption.
type StepOptions struct {
	ResumeFrom          string
	DatasetFilePinsPath string
	Env                 []string
}

// Engine builds exact argv for one recipe kind. It never executes anything.
type Engine interface {
	Name() string
	Supports(kind RecipeKind) bool
	Build(EngineContext) (Invocation, error)
	Probe(EngineEnv) ToolchainReport
}

// Registry is the closed engine vocabulary. A plan may only name an engine in
// this registry, so a typo cannot become a silent fallback.
type Registry struct {
	engines map[string]Engine
}

// NewRegistry returns the built-in engine set.
func NewRegistry() *Registry {
	engines := []Engine{
		LlamaQuantizeEngine{},
		PEFTSFTEngine{},
		AudioCTCLoRAEngine{},
		ImageLoRAEngine{},
		HereticEngine{},
		MergeExportEngine{},
	}
	r := &Registry{engines: map[string]Engine{}}
	for _, engine := range engines {
		r.engines[engine.Name()] = engine
	}
	return r
}

// AudioCTCLoRAEngine trains a Wav2Vec2 CTC adapter with an audio-aware
// processor and CTC objective. It is a distinct route from text SFT so a
// speech manifest can never be sent to the causal-language-model trainer.
type AudioCTCLoRAEngine struct{}

func (AudioCTCLoRAEngine) Name() string { return "audio-ctc-lora" }
func (AudioCTCLoRAEngine) Supports(kind RecipeKind) bool {
	return kind == KindAudioCTCLoRA
}

func (AudioCTCLoRAEngine) Probe(env EngineEnv) ToolchainReport {
	report := probeOneTool("audio-ctc-lora-trainer", "MODEL_FORGE_AUDIO_CTC_TRAINER", "", env)
	if !report.Ready {
		report.Notes = append(report.Notes,
			"Audio CTC training requires the separately pinned Wav2Vec2/PEFT trainer wrapper; it is not the text PEFT SFT engine.")
	}
	return report
}

func (AudioCTCLoRAEngine) Build(ctx EngineContext) (Invocation, error) {
	tool, err := resolveTool("MODEL_FORGE_AUDIO_CTC_TRAINER", "", envFor(ctx))
	if err != nil {
		return Invocation{}, err
	}
	baseSource, err := baseArtifactSource(ctx.Plan, ctx.Step)
	if err != nil {
		return Invocation{}, err
	}
	if baseSource == "" {
		return Invocation{}, fmt.Errorf("%w: audio CTC adapter training needs the base model files", ErrInvalidPlan)
	}
	if ctx.Plan.Dataset == nil || len(ctx.Plan.Dataset.Files) == 0 {
		return Invocation{}, fmt.Errorf("%w: audio CTC adapter training needs a pinned dataset", ErrInvalidPlan)
	}
	if strings.TrimSpace(ctx.DatasetFilePinsPath) == "" {
		return Invocation{}, fmt.Errorf("%w: audio CTC needs a runtime dataset file-pins manifest", ErrInvalidPlan)
	}
	var datasetManifestPaths []string
	for _, file := range ctx.Plan.Dataset.Files {
		if strings.EqualFold(filepath.Ext(file.Path), ".jsonl") || strings.EqualFold(filepath.Ext(file.Path), ".ndjson") {
			datasetManifestPaths = append(datasetManifestPaths, file.Path)
		}
	}
	if len(datasetManifestPaths) != 1 {
		return Invocation{}, fmt.Errorf("%w: audio CTC requires exactly one pinned JSONL dataset manifest; found %d", ErrInvalidPlan, len(datasetManifestPaths))
	}
	p := ctx.Recipe.Parameters
	args := []string{
		"--base", baseSource,
		"--base-model-id", ctx.Plan.Base.ModelID,
		"--base-revision", ctx.Plan.Base.Revision,
		"--dataset", datasetManifestPaths[0],
		"--file-pins", ctx.DatasetFilePinsPath,
		"--plan-sha256", ctx.Plan.PlanSHA256,
		"--dataset-id", ctx.Plan.Dataset.ID,
		"--dataset-revision", ctx.Plan.Dataset.Revision,
		"--dataset-split", ctx.Plan.Dataset.Split,
		"--output", ctx.OutputPath,
		"--work-dir", ctx.WorkDir,
		"--rank", strconv.Itoa(p.Rank),
		"--alpha", strconv.Itoa(p.Alpha),
		"--dropout", strconv.FormatFloat(p.Dropout, 'f', -1, 64),
		"--epochs", strconv.FormatFloat(p.Epochs, 'f', -1, 64),
		"--learning-rate", strconv.FormatFloat(p.LearningRate, 'g', -1, 64),
		"--batch-size", strconv.Itoa(p.BatchSize),
		"--gradient-accumulation", strconv.Itoa(p.GradientAccumulation),
		"--max-audio-seconds", strconv.Itoa(p.MaxAudioSeconds),
		"--target-modules", strings.Join(p.TargetModules, ","),
		"--seed", strconv.FormatInt(p.Seed, 10),
	}
	if p.MaxSteps > 0 {
		args = append(args, "--max-steps", strconv.Itoa(p.MaxSteps))
	}
	env := []string{}
	if strings.TrimSpace(ctx.ResumeFrom) != "" {
		args = append(args, "--resume-from", ctx.ResumeFrom)
		env = append(env, "MODEL_FORGE_RESUME_FROM="+ctx.ResumeFrom)
	}
	return Invocation{
		Engine:     "audio-ctc-lora",
		Executable: tool,
		Args:       args,
		WorkDir:    ctx.WorkDir,
		Env:        env,
		Notes: []string{
			"Inputs must be immutable, rights-reviewed audio/transcript JSONL manifests and every referenced waveform must have an exact file pin in the runtime dataset file-pins manifest.",
			"The trainer writes an HF PEFT adapter and processor assets. This does not make the artifact loadable by whisper.cpp or Sherpa; inference/export ownership remains separate.",
			"Capacity estimates are heuristic until a measured training receipt exists for this exact model and host.",
		},
	}, nil
}

// Names returns the engine names in stable order.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.engines))
	for name := range r.engines {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Resolve returns one engine.
func (r *Registry) Resolve(name string) (Engine, error) {
	engine, ok := r.engines[strings.TrimSpace(name)]
	if !ok {
		return nil, fmt.Errorf("%w: engine %q", ErrToolUnavailable, name)
	}
	return engine, nil
}

// BuildStep resolves the plan's engine and returns the exact invocation.
func (r *Registry) BuildStep(plan Plan, step Step) (Invocation, error) {
	return r.BuildStepWithOptions(plan, step, StepOptions{})
}

// BuildStepWithOptions is BuildStep plus run-scoped options.
func (r *Registry) BuildStepWithOptions(plan Plan, step Step, opts StepOptions) (Invocation, error) {
	engine, err := r.Resolve(step.Engine)
	if err != nil {
		return Invocation{}, err
	}
	if !engine.Supports(plan.Recipe.Kind) {
		return Invocation{}, fmt.Errorf("%w: engine %q does not support recipe kind %q", ErrInvalidPlan, step.Engine, plan.Recipe.Kind)
	}
	return engine.Build(EngineContext{
		Plan:                plan,
		Recipe:              plan.Recipe,
		Step:                step,
		OutputPath:          plan.Output.Path,
		WorkDir:             filepath.Dir(plan.Output.Path),
		ResumeFrom:          opts.ResumeFrom,
		DatasetFilePinsPath: opts.DatasetFilePinsPath,
		Env:                 opts.Env,
	})
}

// ProbeAll reports every engine's toolchain state.
func (r *Registry) ProbeAll(env EngineEnv) []ToolchainReport {
	reports := make([]ToolchainReport, 0, len(r.engines))
	for _, name := range r.Names() {
		reports = append(reports, r.engines[name].Probe(env))
	}
	return reports
}

// LlamaQuantizeEngine wraps the managed llama-quantize tool already owned by
// resources/llama-cpp-server. The executable is resolved from the resource's
// own active build receipt in a full integration; this engine accepts the exact
// path through MODEL_FORGE_LLAMA_QUANTIZE.
type LlamaQuantizeEngine struct{}

func (LlamaQuantizeEngine) Name() string                  { return "llama-quantize" }
func (LlamaQuantizeEngine) Supports(kind RecipeKind) bool { return kind == KindQuantize }

func (LlamaQuantizeEngine) Probe(env EngineEnv) ToolchainReport {
	return probeOneTool("llama-quantize", "MODEL_FORGE_LLAMA_QUANTIZE", "llama-quantize", env)
}

func (LlamaQuantizeEngine) Build(ctx EngineContext) (Invocation, error) {
	tool, err := resolveTool("MODEL_FORGE_LLAMA_QUANTIZE", "llama-quantize", envFor(ctx))
	if err != nil {
		return Invocation{}, err
	}
	input, err := singleInputPath(ctx.Plan, ctx.Step)
	if err != nil {
		return Invocation{}, err
	}
	return Invocation{
		Engine:     "llama-quantize",
		Executable: tool,
		Args:       []string{input, ctx.OutputPath, ctx.Recipe.Parameters.Quantization},
		WorkDir:    ctx.WorkDir,
		Notes: []string{
			"Input and output must be on an admitted disk path.",
			"Preserve the llama.cpp build receipt so the quantizer identity is reproducible.",
		},
	}, nil
}

// PEFTSFTEngine is the adapter training engine. It deliberately does not ship
// a trainer; the owner pins one exact executable (for example a reviewed
// trainer image or script) through MODEL_FORGE_PEFT_TRAINER. The argv is the
// stable contract a trainer must accept.
type PEFTSFTEngine struct{}

func (PEFTSFTEngine) Name() string { return "peft-sft" }
func (PEFTSFTEngine) Supports(kind RecipeKind) bool {
	return kind == KindLoRASFT || kind == KindQLoRASFT || kind == KindDistill
}

func (PEFTSFTEngine) Probe(env EngineEnv) ToolchainReport {
	report := probeOneTool("peft-sft", "MODEL_FORGE_PEFT_TRAINER", "", env)
	if !report.Ready {
		report.Notes = append(report.Notes,
			"No trainer is shipped by modelvariant or model-forge. Pin a reviewed PEFT/TRL trainer executable before running an adapter recipe.")
	}
	return report
}

func (PEFTSFTEngine) Build(ctx EngineContext) (Invocation, error) {
	tool, err := resolveTool("MODEL_FORGE_PEFT_TRAINER", "", envFor(ctx))
	if err != nil {
		return Invocation{}, err
	}
	baseSource, err := baseArtifactSource(ctx.Plan, ctx.Step)
	if err != nil {
		return Invocation{}, err
	}
	if baseSource == "" {
		return Invocation{}, fmt.Errorf("%w: adapter training needs the base artifact files", ErrInvalidPlan)
	}
	if ctx.Plan.Dataset == nil {
		return Invocation{}, fmt.Errorf("%w: adapter training needs a pinned dataset", ErrInvalidPlan)
	}
	datasetPaths := make([]string, 0, len(ctx.Plan.Dataset.Files))
	for _, f := range ctx.Plan.Dataset.Files {
		datasetPaths = append(datasetPaths, f.Path)
	}
	p := ctx.Recipe.Parameters
	args := []string{
		"--base", baseSource,
		"--dataset", strings.Join(datasetPaths, ","),
		"--dataset-id", ctx.Plan.Dataset.ID,
		"--dataset-revision", ctx.Plan.Dataset.Revision,
		"--dataset-split", ctx.Plan.Dataset.Split,
		"--output", ctx.OutputPath,
		"--recipe", string(ctx.Recipe.Kind),
		"--rank", fmt.Sprint(p.Rank),
		"--alpha", fmt.Sprint(p.Alpha),
		"--dropout", fmt.Sprint(p.Dropout),
		"--epochs", fmt.Sprint(p.Epochs),
		"--learning-rate", fmt.Sprint(p.LearningRate),
		"--batch-size", fmt.Sprint(p.BatchSize),
		"--gradient-accumulation", fmt.Sprint(p.GradientAccumulation),
		"--max-seq-len", fmt.Sprint(p.MaxSeqLen),
		"--target-modules", strings.Join(p.TargetModules, ","),
		"--seed", fmt.Sprint(p.Seed),
	}
	if p.QuantizationBits > 0 {
		args = append(args, "--quantization-bits", fmt.Sprint(p.QuantizationBits))
	}
	if ctx.Plan.Teacher != nil {
		teacherPaths := make([]string, 0, len(ctx.Plan.Teacher.Files))
		for _, f := range ctx.Plan.Teacher.Files {
			teacherPaths = append(teacherPaths, f.Path)
		}
		args = append(args, "--teacher", strings.Join(teacherPaths, ","))
	}
	env := []string{}
	notes := []string{
		"The trainer must write only to the admitted output path and must checkpoint under the job work directory.",
		"Export the adapter or merged model with an exact toolchain pin before the job can be evaluated.",
	}
	if p.MaxSteps > 0 {
		args = append(args, "--max-steps", strconv.Itoa(p.MaxSteps))
	}
	if perf := p.Performance; perf != nil {
		if perf.GradientCheckpointing != nil {
			if *perf.GradientCheckpointing {
				args = append(args, "--gradient-checkpointing")
			} else {
				args = append(args, "--no-gradient-checkpointing")
			}
		}
		if perf.AttnImplementation != "" {
			args = append(args, "--attn-implementation", perf.AttnImplementation)
		}
		if perf.TF32 != nil {
			if *perf.TF32 {
				args = append(args, "--tf32")
			} else {
				args = append(args, "--no-tf32")
			}
		}
		if perf.Optim != "" {
			args = append(args, "--optim", perf.Optim)
		}
		if perf.LRSchedulerType != "" {
			args = append(args, "--lr-scheduler-type", perf.LRSchedulerType)
		}
		if perf.WarmupRatio != nil {
			args = append(args, "--warmup-ratio", strconv.FormatFloat(*perf.WarmupRatio, 'f', -1, 64))
		}
		if perf.DataloaderWorkers > 0 {
			args = append(args, "--dataloader-workers", strconv.Itoa(perf.DataloaderWorkers))
		}
		if perf.TorchCompile {
			args = append(args, "--torch-compile")
		}
		if perf.CompletionOnly {
			args = append(args, "--completion-only")
		}
		notes = append(notes, "Run-scoped performance knobs are recorded in the training receipt.")
	}
	if strings.TrimSpace(ctx.ResumeFrom) != "" {
		args = append(args, "--resume-from", ctx.ResumeFrom)
		env = append(env, "MODEL_FORGE_RESUME_FROM="+ctx.ResumeFrom)
		notes = append(notes, "This attempt resumes from an explicit checkpoint discovered after an interruption.")
	}
	return Invocation{
		Engine:     "peft-sft",
		Executable: tool,
		Args:       args,
		WorkDir:    ctx.WorkDir,
		Env:        env,
		Notes:      notes,
	}, nil
}

// ImageLoRAEngine trains a low-rank adapter for a diffusion base. It is a
// separate engine from PEFTSFTEngine because the modality, data shape, and
// output format differ: image recipes read images plus captions, target UNet
// attention projections, and produce diffusers-compatible LoRA safetensors.
// The trainer itself is owner-pinned through MODEL_FORGE_IMAGE_LORA_TRAINER.
type ImageLoRAEngine struct{}

func (ImageLoRAEngine) Name() string { return "diffusers-lora" }
func (ImageLoRAEngine) Supports(kind RecipeKind) bool {
	return kind == KindImageLoRASFT
}

func (ImageLoRAEngine) Probe(env EngineEnv) ToolchainReport {
	report := probeOneTool("image-lora-trainer", "MODEL_FORGE_IMAGE_LORA_TRAINER", "", env)
	if !report.Ready {
		report.Notes = append(report.Notes,
			"No diffusion trainer is shipped by modelvariant or model-forge. Pin a reviewed diffusers/PEFT trainer before running an image adapter recipe.")
	}
	return report
}

func (ImageLoRAEngine) Build(ctx EngineContext) (Invocation, error) {
	tool, err := resolveTool("MODEL_FORGE_IMAGE_LORA_TRAINER", "", envFor(ctx))
	if err != nil {
		return Invocation{}, err
	}
	baseSource, err := baseArtifactSource(ctx.Plan, ctx.Step)
	if err != nil {
		return Invocation{}, err
	}
	if baseSource == "" {
		return Invocation{}, fmt.Errorf("%w: image adapter training needs the base diffusion artifact files", ErrInvalidPlan)
	}
	if ctx.Plan.Dataset == nil {
		return Invocation{}, fmt.Errorf("%w: image adapter training needs a pinned dataset", ErrInvalidPlan)
	}
	datasetPaths := make([]string, 0, len(ctx.Plan.Dataset.Files))
	for _, f := range ctx.Plan.Dataset.Files {
		datasetPaths = append(datasetPaths, f.Path)
	}
	p := ctx.Recipe.Parameters
	args := []string{
		"--base", baseSource,
		"--dataset", strings.Join(datasetPaths, ","),
		"--dataset-id", ctx.Plan.Dataset.ID,
		"--dataset-revision", ctx.Plan.Dataset.Revision,
		"--dataset-split", ctx.Plan.Dataset.Split,
		"--output", ctx.OutputPath,
		"--recipe", string(ctx.Recipe.Kind),
		"--rank", fmt.Sprint(p.Rank),
		"--alpha", fmt.Sprint(p.Alpha),
		"--dropout", fmt.Sprint(p.Dropout),
		"--epochs", fmt.Sprint(p.Epochs),
		"--learning-rate", fmt.Sprint(p.LearningRate),
		"--batch-size", fmt.Sprint(p.BatchSize),
		"--gradient-accumulation", fmt.Sprint(p.GradientAccumulation),
		"--max-seq-len", fmt.Sprint(p.MaxSeqLen),
		"--target-modules", strings.Join(p.TargetModules, ","),
		"--resolution", fmt.Sprint(p.Resolution),
		"--architecture", p.Architecture,
		"--seed", fmt.Sprint(p.Seed),
	}
	if p.MaxSteps > 0 {
		args = append(args, "--max-steps", fmt.Sprint(p.MaxSteps))
	}
	env := []string{}
	notes := []string{
		"The trainer must write a diffusers-loadable LoRA safetensors file at the admitted output path and checkpoint under the job work directory.",
		"image-tools owns adapter import, architecture compatibility, readiness, and composition; this engine only produces weights and lineage.",
	}
	if strings.TrimSpace(ctx.ResumeFrom) != "" {
		args = append(args, "--resume-from", ctx.ResumeFrom)
		env = append(env, "MODEL_FORGE_RESUME_FROM="+ctx.ResumeFrom)
		notes = append(notes, "This attempt resumes from an explicit checkpoint discovered after an interruption.")
	}
	return Invocation{
		Engine:     "diffusers-lora",
		Executable: tool,
		Args:       args,
		WorkDir:    ctx.WorkDir,
		Env:        env,
		Notes:      notes,
	}, nil
}

// HereticEngine wraps the training-free abliteration/ARA approach popularized
// by p-e-w/heretic (AGPL-3.0, archived 2026-11-28). Vrooli owns a pinned
// adapter; it does not depend on the archived CLI's UX.
type HereticEngine struct{}

func (HereticEngine) Name() string                  { return "heretic" }
func (HereticEngine) Supports(kind RecipeKind) bool { return kind == KindAbliterate }

func (HereticEngine) Probe(env EngineEnv) ToolchainReport {
	report := probeOneTool("heretic", "MODEL_FORGE_HERETIC", "heretic", env)
	report.Notes = append(report.Notes,
		"Heretic is training-free behavior modification (ARA/directional ablation), not supervised fine-tuning. Prefer a pinned local adapter over the archived upstream CLI.")
	return report
}

func (HereticEngine) Build(ctx EngineContext) (Invocation, error) {
	tool, err := resolveTool("MODEL_FORGE_HERETIC", "heretic", envFor(ctx))
	if err != nil {
		return Invocation{}, err
	}
	basePaths, err := inputPaths(ctx.Plan, ctx.Step, "base")
	if err != nil {
		return Invocation{}, err
	}
	if len(basePaths) == 0 {
		return Invocation{}, fmt.Errorf("%w: abliteration needs the base artifact files", ErrInvalidPlan)
	}
	baseSource, err := baseArtifactSource(ctx.Plan, ctx.Step)
	if err != nil {
		return Invocation{}, err
	}
	p := ctx.Recipe.Parameters
	args := []string{
		baseSource,
		"--config", p.RecipeConfig,
		"--output", ctx.OutputPath,
		"--score-targets", strings.Join(p.ScoreTargets, ","),
		"--kl-weight", fmt.Sprint(p.KLWeight),
		"--seed", fmt.Sprint(p.Seed),
	}
	if p.MaxSteps > 0 {
		args = append(args, "--max-steps", fmt.Sprint(p.MaxSteps))
	}
	if p.Strength > 0 {
		args = append(args, "--strength", fmt.Sprint(p.Strength))
	}
	return Invocation{
		Engine:     "heretic",
		Executable: tool,
		Args:       args,
		WorkDir:    ctx.WorkDir,
		Env:        []string{"HERETIC_CONFIG_FILE=" + p.RecipeConfig},
		Notes: []string{
			"Keep the reproduction manifest (modifier, scorer settings, environment pins) with the output artifact.",
			"Run the same held-out suite as the base before promotion; abliteration can silently reduce general capability.",
		},
	}, nil
}

// MergeExportEngine merges an adapter into a base and/or exports a servable
// artifact. It is the bridge from a trained adapter to a runtime format.
type MergeExportEngine struct{}

func (MergeExportEngine) Name() string { return "merge-export" }
func (MergeExportEngine) Supports(kind RecipeKind) bool {
	return kind == KindMerge || kind == KindExport
}

func (MergeExportEngine) Probe(env EngineEnv) ToolchainReport {
	return probeOneTool("merge-export", "MODEL_FORGE_MERGE_TOOL", "", env)
}

func (MergeExportEngine) Build(ctx EngineContext) (Invocation, error) {
	tool, err := resolveTool("MODEL_FORGE_MERGE_TOOL", "", envFor(ctx))
	if err != nil {
		return Invocation{}, err
	}
	baseSource, err := baseArtifactSource(ctx.Plan, ctx.Step)
	if err != nil {
		return Invocation{}, err
	}
	args := []string{
		"--base", baseSource,
		"--output", ctx.OutputPath,
		"--format", ctx.Plan.Output.Format,
		"--kind", ctx.Plan.Output.Kind,
	}
	if ctx.Plan.Adapter != nil {
		adapterSource, err := artifactSourceFromFiles(ctx.Plan.Adapter.Files)
		if err != nil {
			return Invocation{}, err
		}
		args = append(args, "--adapter", adapterSource)
	}
	if ctx.Recipe.Parameters.Quantization != "" {
		args = append(args, "--quantization", ctx.Recipe.Parameters.Quantization)
	}
	return Invocation{
		Engine:     "merge-export",
		Executable: tool,
		Args:       args,
		WorkDir:    ctx.WorkDir,
		Notes: []string{
			"Merge math changes numerics; pin the exact merge tool and verify the exported digest.",
		},
	}, nil
}

func envFor(ctx EngineContext) EngineEnv {
	values := map[string]string{}
	for _, pair := range ctx.Env {
		key, value, ok := strings.Cut(pair, "=")
		if ok {
			values[key] = value
		}
	}
	return EngineEnv{
		Getenv: func(key string) string {
			if value, ok := values[key]; ok {
				return value
			}
			return os.Getenv(key)
		},
		LookPath: exec.LookPath,
	}
}

func resolveTool(envVar, fallback string, env EngineEnv) (string, error) {
	if configured := strings.TrimSpace(env.getenv(envVar)); configured != "" {
		path, err := env.lookPath(configured)
		if err != nil {
			if info, statErr := os.Stat(configured); statErr == nil && !info.IsDir() {
				return configured, nil
			}
			return "", fmt.Errorf("%w: %s=%q is not executable", ErrToolUnavailable, envVar, configured)
		}
		return path, nil
	}
	if fallback == "" {
		return "", fmt.Errorf("%w: set %s to the exact owned tool executable", ErrToolUnavailable, envVar)
	}
	path, err := env.lookPath(fallback)
	if err != nil {
		return "", fmt.Errorf("%w: %q not found on PATH and %s is unset", ErrToolUnavailable, fallback, envVar)
	}
	return path, nil
}

func probeOneTool(name, envVar, fallback string, env EngineEnv) ToolchainReport {
	report := ToolchainReport{Engine: name}
	status := ToolStatus{Name: name, EnvVar: envVar}
	configured := strings.TrimSpace(env.getenv(envVar))
	candidate := configured
	if candidate == "" {
		candidate = fallback
	}
	if candidate == "" {
		status.Message = envVar + " is not set"
		report.Tools = append(report.Tools, status)
		return report
	}
	path, err := env.lookPath(candidate)
	if err != nil {
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			path = candidate
			err = nil
		}
	}
	if err != nil {
		status.Message = fmt.Sprintf("%q not found", candidate)
		report.Tools = append(report.Tools, status)
		return report
	}
	status.Executable = path
	status.Found = true
	report.Tools = append(report.Tools, status)
	report.Ready = true
	return report
}

func singleInputPath(plan Plan, step Step) (string, error) {
	paths, err := inputPaths(plan, step, "")
	if err != nil {
		return "", err
	}
	if len(paths) != 1 {
		return "", fmt.Errorf("%w: step %q must bind exactly one input file", ErrInvalidPlan, step.ID)
	}
	return paths[0], nil
}

// baseArtifactSource resolves the base artifact to the path a trainer or
// abliteration tool should load. A directory of pinned Hugging Face files is
// passed as the directory; a single GGUF file stays a file. The individual file
// digests remain pinned in the plan and are re-verified before execution.
func baseArtifactSource(plan Plan, step Step) (string, error) {
	paths, err := inputPaths(plan, step, "base")
	if err != nil {
		return "", err
	}
	return artifactSource(paths)
}

func artifactSourceFromFiles(files []FilePin) (string, error) {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	return artifactSource(paths)
}

func artifactSource(paths []string) (string, error) {
	if len(paths) == 0 {
		return "", nil
	}
	// A diffusers snapshot is identified by model_index.json at its root. Its
	// component files live in sibling subdirectories, so a shared-parent check
	// would wrongly return a comma-separated file list.
	for _, path := range paths {
		if filepath.Base(path) == "model_index.json" {
			return filepath.Dir(path), nil
		}
	}
	if len(paths) == 1 {
		path := paths[0]
		if strings.EqualFold(filepath.Ext(path), ".gguf") {
			return path, nil
		}
		dir := filepath.Dir(path)
		if fileExists(filepath.Join(dir, "config.json")) || fileExists(filepath.Join(dir, "adapter_config.json")) {
			return dir, nil
		}
		return path, nil
	}
	dir := filepath.Dir(paths[0])
	for _, path := range paths[1:] {
		if filepath.Dir(path) != dir {
			return strings.Join(paths, ","), nil
		}
	}
	return dir, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// inputPaths resolves the step's pinned digests back to artifact file paths.
// When role is non-empty it returns only that role's referenced files; the
// caller can therefore read base, dataset, adapter, and teacher separately even
// though one step binds all of them.
func inputPaths(plan Plan, step Step, role string) ([]string, error) {
	referenced := map[string]bool{}
	for _, sha := range step.InputSHA256 {
		referenced[sha] = true
	}
	roleFiles := func(kind string) []FilePin {
		switch kind {
		case "base":
			return plan.Base.Files
		case "dataset":
			if plan.Dataset != nil {
				return plan.Dataset.Files
			}
		case "adapter":
			if plan.Adapter != nil {
				return plan.Adapter.Files
			}
		case "teacher":
			if plan.Teacher != nil {
				return plan.Teacher.Files
			}
		}
		return nil
	}
	resolved := map[string]bool{}
	var out []string
	for _, kind := range []string{"base", "dataset", "adapter", "teacher"} {
		for _, f := range roleFiles(kind) {
			if !referenced[f.SHA256] {
				continue
			}
			resolved[f.SHA256] = true
			if role == "" || role == kind {
				out = append(out, f.Path)
			}
		}
	}
	for _, sha := range step.InputSHA256 {
		if !resolved[sha] {
			return nil, fmt.Errorf("%w: step %q input digest %s is not a pinned plan file", ErrInvalidPlan, step.ID, sha)
		}
	}
	return out, nil
}
