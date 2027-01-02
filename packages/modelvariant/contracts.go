package modelvariant

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	// Schema is the canonical serialized contract version for plans, jobs, and
	// evaluation results.
	Schema = "model-variant/v1"

	// CatalogSchema is the recipe catalog envelope version.
	CatalogSchema = "model-variant-recipes/v1"

	// DatasetSchema is the dataset manifest envelope version.
	DatasetSchema = "model-variant-dataset/v1"

	// EvaluationSchema is the evaluation result envelope version.
	EvaluationSchema = "model-variant-evaluation/v1"
)

// RecipeKind is the transformation technique, not the engine. Multiple engines
// may implement one kind.
type RecipeKind string

const (
	KindQuantize     RecipeKind = "quantize"
	KindLoRASFT      RecipeKind = "lora_sft"
	KindQLoRASFT     RecipeKind = "qlora_sft"
	KindImageLoRASFT RecipeKind = "image_lora_sft"
	KindAbliterate   RecipeKind = "abliterate"
	KindMerge        RecipeKind = "merge"
	KindExport       RecipeKind = "export"
	KindDistill      RecipeKind = "distill"
	// KindAudioCTCLoRA adapts an audio encoder/CTC recognizer with an ASR-aware
	// waveform processor and CTC objective. It must never route through the
	// causal-language-model SFT engine.
	KindAudioCTCLoRA RecipeKind = "audio_ctc_lora"
)

// Valid reports whether k is one of the closed recipe kinds.
func (k RecipeKind) Valid() bool {
	switch k {
	case KindQuantize, KindLoRASFT, KindQLoRASFT, KindImageLoRASFT, KindAbliterate, KindMerge, KindExport, KindDistill, KindAudioCTCLoRA:
		return true
	default:
		return false
	}
}

// State is one durable job state. The transition table lives in ledger.go.
type State string

const (
	StatePlanned     State = "planned"
	StateAdmitted    State = "admitted"
	StateRunning     State = "running"
	StateInterrupted State = "interrupted"
	StateExported    State = "exported"
	StateEvaluated   State = "evaluated"
	StateQualified   State = "qualified"
	StateRejected    State = "rejected"
	StateCancelled   State = "cancelled"
	StateFailed      State = "failed"
)

// Terminal reports whether no further transition is expected without a new
// attempt or an explicit operator action.
func (s State) Terminal() bool {
	switch s {
	case StateQualified, StateRejected, StateCancelled, StateFailed:
		return true
	default:
		return false
	}
}

// FilePin binds one input or output file by canonical path, SHA-256, and exact
// byte length. A digest without a length is not enough to reserve disk.
type FilePin struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// ArtifactPin is an immutable model or adapter artifact. Source is the
// publisher identity (for example a Hugging Face repo), not a local path.
type ArtifactPin struct {
	ModelID      string    `json:"model_id"`
	Source       string    `json:"source"`
	Revision     string    `json:"revision"`
	Format       string    `json:"format"`
	Architecture string    `json:"architecture,omitempty"`
	Files        []FilePin `json:"files"`
	Rights       RightsPin `json:"rights"`
}

// Component is one lineage fact for a derived artifact.
type Component struct {
	Kind     string `json:"kind"`
	Identity string `json:"identity"`
	Revision string `json:"revision"`
	SHA256   string `json:"sha256,omitempty"`
}

// RightsPin is the transformation plane's provider-neutral rights record. Ref
// is a canonical absolute receipt path and SHA256 binds its bytes. Owners may
// project this into their own policy vocabulary (for example
// ai-provider-go/policy.ArtifactRights).
type RightsPin struct {
	Ref            string      `json:"ref"`
	SHA256         string      `json:"sha256"`
	License        string      `json:"license"`
	Classification string      `json:"classification"`
	EvidenceURL    string      `json:"evidence_url,omitempty"`
	Obligations    []string    `json:"obligations,omitempty"`
	Lineage        []Component `json:"lineage,omitempty"`
	Uses           []RightsUse `json:"uses,omitempty"`
}

// RightsUse is a use the owner must evaluate. It mirrors the AI provider
// vocabulary without importing it.
type RightsUse string

const (
	UseModelTraining          RightsUse = "model_training"
	UseLocalInference         RightsUse = "local_inference"
	UseMonetizedUse           RightsUse = "monetized_use"
	UseHostedInference        RightsUse = "hosted_inference"
	UseRedistributeWeights    RightsUse = "redistribute_weights"
	UseRedistributeDerivative RightsUse = "redistribute_derivative"
	UseDistributeRuntime      RightsUse = "distribute_runtime"
)

// DatasetFilePinsManifest is the bounded-argv runtime projection of a
// dataset split already bound by Plan.Dataset. It lets engines verify every
// media file without serializing thousands of paths into the process argv.
type DatasetFilePinsManifest struct {
	Schema                string    `json:"schema"`
	PlanSHA256            string    `json:"plan_sha256"`
	DatasetID             string    `json:"dataset_id"`
	DatasetRevision       string    `json:"dataset_revision"`
	DatasetManifestSHA256 string    `json:"dataset_manifest_sha256"`
	Split                 string    `json:"split"`
	Files                 []FilePin `json:"files"`
}

// Split is a named, immutable dataset partition.
type Split struct {
	Files   []FilePin `json:"files"`
	Purpose string    `json:"purpose,omitempty"`
}

// DatasetManifest is one immutable dataset version with rights-pinned splits.
// The manifest is content-addressed by Plan building; the caller is responsible
// for retaining the exact manifest bytes at the recorded revision.
type DatasetManifest struct {
	Schema     string           `json:"schema"`
	ID         string           `json:"id"`
	Revision   string           `json:"revision"`
	CreatedAt  time.Time        `json:"created_at"`
	Source     string           `json:"source"`
	License    string           `json:"license"`
	Rights     RightsPin        `json:"rights"`
	Splits     map[string]Split `json:"splits"`
	Scrub      ScrubPolicy      `json:"scrub"`
	Provenance Provenance       `json:"provenance"`
	Notes      []string         `json:"notes,omitempty"`
}

// ScrubPolicy records the preprocessing facts a dataset owner must attest
// before a training job may use the data.
type ScrubPolicy struct {
	PIIRemoved      bool     `json:"pii_removed"`
	SecretsRemoved  bool     `json:"secrets_removed"`
	Deduplicated    bool     `json:"deduplicated"`
	LicenseReviewed bool     `json:"license_reviewed"`
	Reviewer        string   `json:"reviewer,omitempty"`
	Notes           []string `json:"notes,omitempty"`
}

// DatasetPin is the exact split and rights identity a plan binds.
type DatasetPin struct {
	ID             string    `json:"id"`
	Revision       string    `json:"revision"`
	ManifestSHA256 string    `json:"manifest_sha256"`
	Split          string    `json:"split"`
	RightsRef      string    `json:"rights_ref"`
	RightsSHA256   string    `json:"rights_sha256"`
	Files          []FilePin `json:"files"`
}

// EvaluationPin binds the held-out suite a candidate must be graded against.
type EvaluationPin struct {
	SuiteID         string  `json:"suite_id"`
	SuiteRevision   string  `json:"suite_revision"`
	CaseManifestSHA string  `json:"case_manifest_sha256"`
	Split           string  `json:"split"`
	GraderRevision  string  `json:"grader_revision"`
	PrimaryMetric   string  `json:"primary_metric"`
	MinDelta        float64 `json:"min_delta"`
	// MinPrimary sets minimum quality (a ceiling for lower-is-better metrics) on
	// the primary metric. A relative improvement alone is not adoption proof.
	MinPrimary float64 `json:"min_primary,omitempty"`
	// Tolerance switches the primary check to non-inferiority: the candidate
	// may regress by at most this amount. It exists for preservation recipes
	// (export, quantize, merge) where a strict improvement is not the goal.
	Tolerance float64 `json:"tolerance,omitempty"`
	// RequireFidelity requires an artifact-level parity receipt for recipes
	// whose job is preservation (export, quantize, merge), not behavior change.
	RequireFidelity bool `json:"require_fidelity,omitempty"`
	// GuardrailCases is an absolute case budget for a finite suite. A rate
	// guardrail below 1/case_count cannot be observed, so preservation recipes
	// use this instead: for example, allow one additional refusal case.
	GuardrailCases map[string]int     `json:"guardrail_cases,omitempty"`
	Guardrails     map[string]float64 `json:"guardrails,omitempty"`
	// SpeechRateCeilings bounds candidate error rates independently of baseline.
	SpeechRateCeilings map[string]float64 `json:"speech_rate_ceilings,omitempty"`
}

// FidelityEvidence is the artifact-level parity proof attached to an
// evaluation of a preservation recipe. It is distinct from behavioral metrics:
// it proves the exported weights and chat template match the source.
type FidelityEvidence struct {
	Schema             string  `json:"schema"`
	OK                 bool    `json:"ok"`
	SourceSHA256       string  `json:"source_sha256"`
	GGUFSHA256         string  `json:"gguf_sha256"`
	TensorCountChecked int     `json:"tensor_count_checked"`
	MaxAbsError        float64 `json:"max_abs_error"`
	TemplateOK         bool    `json:"template_ok"`
	ReceiptPath        string  `json:"receipt_path,omitempty"`
}

// RecipeParameters are the bounded, recipe-owned levers. A zero value means
// "use the recipe default"; the planner fills defaults before validation.
type RecipeParameters struct {
	Quantization         string   `json:"quantization,omitempty"`
	Rank                 int      `json:"rank,omitempty"`
	Alpha                int      `json:"alpha,omitempty"`
	Dropout              float64  `json:"dropout,omitempty"`
	Epochs               float64  `json:"epochs,omitempty"`
	LearningRate         float64  `json:"learning_rate,omitempty"`
	BatchSize            int      `json:"batch_size,omitempty"`
	GradientAccumulation int      `json:"gradient_accumulation,omitempty"`
	MaxSeqLen            int      `json:"max_seq_len,omitempty"`
	TargetModules        []string `json:"target_modules,omitempty"`
	QuantizationBits     int      `json:"quantization_bits,omitempty"`
	RecipeConfig         string   `json:"recipe_config,omitempty"`
	ScoreTargets         []string `json:"score_targets,omitempty"`
	KLWeight             float64  `json:"kl_weight,omitempty"`
	MaxSteps             int      `json:"max_steps,omitempty"`
	Strength             float64  `json:"strength,omitempty"`
	// Resolution is the square training resolution for image recipes.
	Resolution int `json:"resolution,omitempty"`
	// Architecture names the diffusion architecture family a recipe targets
	// (for example sd15 or sdxl). It is empty for text recipes.
	Architecture string `json:"architecture,omitempty"`
	// MaxAudioSeconds bounds per-example audio duration for CTC recipes and
	// makes the activation estimate scale with waveform length.
	MaxAudioSeconds int   `json:"max_audio_seconds,omitempty"`
	Seed            int64 `json:"seed,omitempty"`
	// Performance is optional run-scoped tuning. It does not change lineage;
	// the trainer records the effective values in its receipt.
	Performance *TrainingPerformance `json:"performance,omitempty"`
}

// TrainingPerformance controls run-scoped performance and loss-shaping knobs.
// Pointer fields distinguish "unset" from an explicit false.
type TrainingPerformance struct {
	GradientCheckpointing *bool    `json:"gradient_checkpointing,omitempty"`
	AttnImplementation    string   `json:"attn_implementation,omitempty"`
	TF32                  *bool    `json:"tf32,omitempty"`
	Optim                 string   `json:"optim,omitempty"`
	LRSchedulerType       string   `json:"lr_scheduler_type,omitempty"`
	WarmupRatio           *float64 `json:"warmup_ratio,omitempty"`
	DataloaderWorkers     int      `json:"dataloader_workers,omitempty"`
	TorchCompile          bool     `json:"torch_compile,omitempty"`
	CompletionOnly        bool     `json:"completion_only,omitempty"`
}

// Merge overlays non-zero override fields onto a base parameter set.
func (p RecipeParameters) Merge(override *RecipeParameters) RecipeParameters {
	if override == nil {
		return p
	}
	if override.Quantization != "" {
		p.Quantization = override.Quantization
	}
	if override.Rank != 0 {
		p.Rank = override.Rank
	}
	if override.Alpha != 0 {
		p.Alpha = override.Alpha
	}
	if override.Dropout != 0 {
		p.Dropout = override.Dropout
	}
	if override.Epochs != 0 {
		p.Epochs = override.Epochs
	}
	if override.LearningRate != 0 {
		p.LearningRate = override.LearningRate
	}
	if override.BatchSize != 0 {
		p.BatchSize = override.BatchSize
	}
	if override.GradientAccumulation != 0 {
		p.GradientAccumulation = override.GradientAccumulation
	}
	if override.MaxSeqLen != 0 {
		p.MaxSeqLen = override.MaxSeqLen
	}
	if len(override.TargetModules) > 0 {
		p.TargetModules = append([]string(nil), override.TargetModules...)
	}
	if override.QuantizationBits != 0 {
		p.QuantizationBits = override.QuantizationBits
	}
	if override.RecipeConfig != "" {
		p.RecipeConfig = override.RecipeConfig
	}
	if len(override.ScoreTargets) > 0 {
		p.ScoreTargets = append([]string(nil), override.ScoreTargets...)
	}
	if override.KLWeight != 0 {
		p.KLWeight = override.KLWeight
	}
	if override.MaxSteps != 0 {
		p.MaxSteps = override.MaxSteps
	}
	if override.Strength != 0 {
		p.Strength = override.Strength
	}
	if override.Resolution != 0 {
		p.Resolution = override.Resolution
	}
	if override.Architecture != "" {
		p.Architecture = override.Architecture
	}
	if override.MaxAudioSeconds != 0 {
		p.MaxAudioSeconds = override.MaxAudioSeconds
	}
	if override.Seed != 0 {
		p.Seed = override.Seed
	}
	if override.Performance != nil {
		p.Performance = override.Performance
	}
	return p
}

// RecipeInputs declares which artifact roles a recipe requires.
type RecipeInputs struct {
	BaseFormats     []string `json:"base_formats"`
	RequiresDataset bool     `json:"requires_dataset"`
	RequiresAdapter bool     `json:"requires_adapter"`
	RequiresTeacher bool     `json:"requires_teacher"`
	RequiresGPU     bool     `json:"requires_gpu"`
}

// RecipeOutputs declares what the recipe produces and where it can serve.
type RecipeOutputs struct {
	Kind    string   `json:"kind"`
	Format  string   `json:"format"`
	Serving []string `json:"serving"`
}

// RecipeRequirements declares the toolchain and host envelope a recipe needs.
// These are authoring estimates, not measured claims.
type RecipeRequirements struct {
	Tools     []string `json:"tools"`
	MinVRAMGB float64  `json:"min_vram_gb,omitempty"`
	MinRAMGB  float64  `json:"min_ram_gb,omitempty"`
	MinDiskGB float64  `json:"min_disk_gb,omitempty"`
	Platforms []string `json:"platforms,omitempty"`
	Notes     []string `json:"notes,omitempty"`
}

// RecipeEvaluation declares the qualification a recipe expects.
type RecipeEvaluation struct {
	Required      bool     `json:"required"`
	SuiteKinds    []string `json:"suite_kinds,omitempty"`
	PrimaryMetric string   `json:"primary_metric,omitempty"`
	MinDelta      float64  `json:"min_delta,omitempty"`
	// MinPrimary pins minimum quality (a ceiling for lower-is-better metrics),
	// preventing promotion of an improved but still unusable candidate.
	MinPrimary float64 `json:"min_primary,omitempty"`
	// Tolerance is the allowed non-inferiority regression for preservation
	// recipes. When set, MinDelta is ignored: the primary metric must stay
	// within Tolerance of the base, but does not need to improve.
	Tolerance float64 `json:"tolerance,omitempty"`
	// RequireFidelity requires an artifact-level parity receipt for
	// preservation recipes.
	RequireFidelity bool               `json:"require_fidelity,omitempty"`
	GuardrailCases  map[string]int     `json:"guardrail_cases,omitempty"`
	Guardrails      map[string]float64 `json:"guardrails,omitempty"`
	// SpeechRateCeilings bounds candidate error rates independently of baseline.
	SpeechRateCeilings map[string]float64 `json:"speech_rate_ceilings,omitempty"`
}

// RecipeRights declares the rights handling a recipe requires.
type RecipeRights struct {
	Redistribution string   `json:"redistribution"`
	Obligations    []string `json:"obligations,omitempty"`
	Notes          []string `json:"notes,omitempty"`
}

// Provenance records where a recipe or claim came from.
type Provenance struct {
	SourceKind string `json:"source_kind"`
	Source     string `json:"source"`
	Confidence string `json:"confidence"`
	ObservedAt string `json:"observed_at"`
}

// Recipe is one named transformation technique with its defaults and envelope.
type Recipe struct {
	ID           string             `json:"id"`
	DisplayName  string             `json:"display_name"`
	Kind         RecipeKind         `json:"kind"`
	Engine       string             `json:"engine"`
	Description  string             `json:"description"`
	WhenToUse    []string           `json:"when_to_use,omitempty"`
	NotFor       []string           `json:"not_for,omitempty"`
	Inputs       RecipeInputs       `json:"inputs"`
	Parameters   RecipeParameters   `json:"parameters"`
	Outputs      RecipeOutputs      `json:"outputs"`
	Requirements RecipeRequirements `json:"requirements"`
	Evaluation   RecipeEvaluation   `json:"evaluation"`
	Rights       RecipeRights       `json:"rights"`
	Provenance   Provenance         `json:"provenance"`
}

// Catalog is the closed recipe vocabulary.
type Catalog struct {
	Schema  string            `json:"schema"`
	Recipes map[string]Recipe `json:"recipes"`
}

// ToolPin binds the exact executable a step may use.
type ToolPin struct {
	Name         string `json:"name"`
	Version      string `json:"version,omitempty"`
	Executable   string `json:"executable,omitempty"`
	SourceRepo   string `json:"source_repo,omitempty"`
	Revision     string `json:"revision,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Bytes        int64  `json:"bytes,omitempty"`
	BuildOptions string `json:"build_options,omitempty"`
}

// RuntimePin declares a serving runtime the output is qualified for.
type RuntimePin struct {
	Name    string `json:"name"`
	Format  string `json:"format"`
	ModelID string `json:"model_id"`
	Serving bool   `json:"serving"`
}

// Step is one deterministic engine invocation in the plan.
type Step struct {
	ID           string           `json:"id"`
	Operation    string           `json:"operation"`
	Engine       string           `json:"engine"`
	Tool         string           `json:"tool"`
	Parameters   RecipeParameters `json:"parameters"`
	InputSHA256  []string         `json:"input_sha256"`
	Seed         int64            `json:"seed"`
	OutputKind   string           `json:"output_kind"`
	OutputFormat string           `json:"output_format"`
}

// DiskPath is one planned write path and its peak estimate.
type DiskPath struct {
	Path      string `json:"path"`
	Role      string `json:"role"`
	PeakBytes int64  `json:"peak_bytes"`
}

// Capacity declares the host envelope a job must be admitted against. These are
// estimates until an owner measures them.
type Capacity struct {
	RAMPeakBytes  int64      `json:"ram_peak_bytes"`
	VRAMPeakBytes int64      `json:"vram_peak_bytes"`
	CPUMilli      int64      `json:"cpu_milli,omitempty"`
	DiskPaths     []DiskPath `json:"disk_paths"`
	GPURequired   bool       `json:"gpu_required"`
	Notes         []string   `json:"notes,omitempty"`
}

// ArtifactTarget is the planned output location and format.
type ArtifactTarget struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	Kind   string `json:"kind"`
}

// Plan is one immutable, reproducible transformation job.
type Plan struct {
	Schema              string           `json:"schema"`
	JobID               string           `json:"job_id"`
	ExperimentID        string           `json:"experiment_id"`
	ArmID               string           `json:"arm_id"`
	Role                string           `json:"role"`
	Recipe              Recipe           `json:"recipe"`
	Base                ArtifactPin      `json:"base"`
	BaseRuntimeIdentity *RuntimeIdentity `json:"base_runtime_identity,omitempty"`
	Dataset             *DatasetPin      `json:"dataset,omitempty"`
	Teacher             *ArtifactPin     `json:"teacher,omitempty"`
	Adapter             *ArtifactPin     `json:"adapter,omitempty"`
	Evaluation          EvaluationPin    `json:"evaluation"`
	Steps               []Step           `json:"steps"`
	Tools               []ToolPin        `json:"tools"`
	RuntimeTargets      []RuntimePin     `json:"runtime_targets"`
	// WorkerRuntimeSHA256 pins the worker-side Python/engine bundle a training
	// job needs. Empty means the job only needs artifacts and pinned tools.
	WorkerRuntimeSHA256 string         `json:"worker_runtime_sha256,omitempty"`
	Output              ArtifactTarget `json:"output"`
	Capacity            Capacity       `json:"capacity"`
	Rights              RightsPin      `json:"rights"`
	BaseRights          RightsPin      `json:"base_rights"`
	DatasetRights       *RightsPin     `json:"dataset_rights,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	PlanSHA256          string         `json:"plan_sha256"`
}

// RuntimeIdentity records the serving runtime's observed identity for the base
// model. It prevents a grader from attaching the right digest to a different
// server process.
type RuntimeIdentity struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	ArtifactSHA string `json:"artifact_sha256"`
	DigestKind  string `json:"digest_kind"`
	Endpoint    string `json:"endpoint,omitempty"`
	Placement   string `json:"placement,omitempty"`
	ObservedAt  string `json:"observed_at"`
}

// Event is one append-only job transition.
type Event struct {
	At         time.Time `json:"at"`
	From       State     `json:"from"`
	To         State     `json:"to"`
	Reason     string    `json:"reason"`
	ReceiptRef string    `json:"receipt_ref,omitempty"`
	ReceiptSHA string    `json:"receipt_sha256,omitempty"`
}

// JobResult is the durable outcome of a job.
type JobResult struct {
	Status     string            `json:"status"`
	Artifact   *ArtifactPin      `json:"artifact,omitempty"`
	Evaluation *EvaluationResult `json:"evaluation,omitempty"`
	Message    string            `json:"message,omitempty"`
	RecordedAt time.Time         `json:"recorded_at"`
}

// JobRecord is the durable job ledger entry. Progress is a bounded,
// append-only stream of human-oriented execution notes; it is deliberately
// separate from Events, which are the compare-and-swap state transitions.
type JobRecord struct {
	Schema     string          `json:"schema"`
	JobID      string          `json:"job_id"`
	PlanSHA256 string          `json:"plan_sha256"`
	State      State           `json:"state"`
	Attempt    int             `json:"attempt"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
	Plan       Plan            `json:"plan"`
	Events     []Event         `json:"events"`
	Progress   []ProgressEvent `json:"progress,omitempty"`
	Result     *JobResult      `json:"result,omitempty"`
}

// ProgressKind is the closed progress vocabulary.
type ProgressKind string

const (
	ProgressStarted  ProgressKind = "started"
	ProgressStep     ProgressKind = "step"
	ProgressLog      ProgressKind = "log"
	ProgressExported ProgressKind = "exported"
	ProgressNotice   ProgressKind = "notice"
	ProgressError    ProgressKind = "error"
)

// ProgressEvent is one durable execution note. Percent is intentionally
// coarse (a step boundary), not a fabricated estimate of remaining time.
type ProgressEvent struct {
	At      time.Time    `json:"at"`
	Kind    ProgressKind `json:"kind"`
	StepID  string       `json:"step_id,omitempty"`
	Message string       `json:"message"`
	Percent int          `json:"percent,omitempty"`
}

// Valid reports whether k is one of the closed progress kinds.
func (k ProgressKind) Valid() bool {
	switch k {
	case ProgressStarted, ProgressStep, ProgressLog, ProgressExported, ProgressNotice, ProgressError:
		return true
	default:
		return false
	}
}

// MaxProgressEvents bounds the durable progress stream so a chatty engine
// cannot grow a ledger record without limit.
const MaxProgressEvents = 20000

// MaxProgressMessageBytes bounds one progress message.
const MaxProgressMessageBytes = 4096

// MaxCaseOutputBytes bounds each retained case excerpt. The run receipt is not
// a transcript store; it is an inspection aid.
const MaxCaseOutputBytes = 4096

// BoundedOutput returns a deterministic excerpt that fits MaxCaseOutputBytes.
// It is rune-safe so a multi-byte character is never split.
func BoundedOutput(value string) string {
	if len(value) <= MaxCaseOutputBytes {
		return value
	}
	const marker = "\n…[truncated]"
	limit := MaxCaseOutputBytes - len(marker)
	if limit < 0 {
		limit = MaxCaseOutputBytes
	}
	runes := []rune(value)
	bytes := 0
	cut := 0
	for index, r := range runes {
		width := len(string(r))
		if bytes+width > limit {
			break
		}
		bytes += width
		cut = index + 1
	}
	return string(runes[:cut]) + marker
}

// CaseResult is one graded held-out case. Outputs are bounded excerpts kept so
// an operator can inspect a regression without re-running the suite; the full
// transcript stays with the evaluator's own artifacts.
type CaseResult struct {
	CaseID          string             `json:"case_id"`
	Passed          bool               `json:"passed"`
	BasePassed      bool               `json:"base_passed,omitempty"`
	BaseOutput      string             `json:"base_output,omitempty"`
	CandidateOutput string             `json:"candidate_output,omitempty"`
	Metrics         map[string]float64 `json:"metrics,omitempty"`
	Notes           string             `json:"notes,omitempty"`
}

// EvaluationResult is the grader's held-out verdict for one candidate.
type EvaluationResult struct {
	Schema           string             `json:"schema"`
	JobID            string             `json:"job_id"`
	SuiteID          string             `json:"suite_id"`
	SuiteRevision    string             `json:"suite_revision"`
	CaseManifestSHA  string             `json:"case_manifest_sha256"`
	Split            string             `json:"split"`
	GraderRevision   string             `json:"grader_revision"`
	BaseDigest       string             `json:"base_digest"`
	CandidateDigest  string             `json:"candidate_digest"`
	BaseMetrics      map[string]float64 `json:"base_metrics"`
	CandidateMetrics map[string]float64 `json:"candidate_metrics"`
	Cases            []CaseResult       `json:"cases,omitempty"`
	Decision         string             `json:"decision"`
	Reasons          []string           `json:"reasons,omitempty"`
	Fidelity         *FidelityEvidence  `json:"fidelity,omitempty"`
	RecordedAt       time.Time          `json:"recorded_at"`
}

// GateDecision is the promotion recommendation after a held-out result.
type GateDecision struct {
	Pass    bool               `json:"pass"`
	Reasons []string           `json:"reasons,omitempty"`
	Deltas  map[string]float64 `json:"deltas,omitempty"`
}

// Invocation is the exact engine command a plan step would run.
type Invocation struct {
	Engine     string   `json:"engine"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Env        []string `json:"env,omitempty"`
	WorkDir    string   `json:"work_dir,omitempty"`
	Notes      []string `json:"notes,omitempty"`
}

// ToolchainReport reports whether an engine's tools are available.
type ToolchainReport struct {
	Engine string       `json:"engine"`
	Ready  bool         `json:"ready"`
	Tools  []ToolStatus `json:"tools"`
	Notes  []string     `json:"notes,omitempty"`
}

// ToolStatus is one tool's resolution result.
type ToolStatus struct {
	Name       string `json:"name"`
	Executable string `json:"executable,omitempty"`
	Found      bool   `json:"found"`
	EnvVar     string `json:"env_var,omitempty"`
	Message    string `json:"message,omitempty"`
}

// SortedRecipeIDs returns the catalog IDs in stable order.
func (c Catalog) SortedRecipeIDs() []string {
	ids := make([]string, 0, len(c.Recipes))
	for id := range c.Recipes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Resolve returns one recipe by ID.
func (c Catalog) Resolve(id string) (Recipe, error) {
	recipe, ok := c.Recipes[strings.TrimSpace(id)]
	if !ok {
		return Recipe{}, fmt.Errorf("%w: recipe %q", ErrUnknownRecipe, id)
	}
	return recipe, nil
}

var (
	// ErrUnknownRecipe means the catalog does not contain the requested ID.
	ErrUnknownRecipe = errors.New("unknown transform recipe")

	// ErrToolUnavailable means a recipe's pinned engine is not installed. The
	// caller must refuse rather than silently substitute a different tool.
	ErrToolUnavailable = errors.New("transform engine tool is unavailable")

	// ErrInvalidPlan means the plan failed a contract invariant.
	ErrInvalidPlan = errors.New("invalid transform plan")

	// ErrJobNotFound means the ledger has no record for the ID.
	ErrJobNotFound = errors.New("transform job not found")

	// ErrJobExists means a create attempted to overwrite an existing job.
	ErrJobExists = errors.New("transform job already exists")

	// ErrConflict means a compare-and-swap transition observed a different
	// current state than the caller expected.
	ErrConflict = errors.New("transform job state conflict")

	// ErrLockTimeout means the ledger lock could not be acquired.
	ErrLockTimeout = errors.New("transform ledger lock timeout")

	// ErrProgressFull means the bounded progress stream cannot accept another
	// note. Execution continues; the note is dropped rather than failing a job.
	ErrProgressFull = errors.New("transform job progress is full")
)

// MarshalCanonical returns compact, key-sorted JSON suitable for digesting.
func MarshalCanonical(v any) ([]byte, error) {
	// encoding/json sorts map keys, and structs emit fields in declaration
	// order, so a stable struct shape is enough. This helper exists so callers
	// do not accidentally use indented or trailing-newline output in a digest.
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return body, nil
}
