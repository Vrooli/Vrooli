package modelvariant

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	modelIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
	engineIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	revisionPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64}|[A-Za-z0-9][A-Za-z0-9._:/-]{0,127})$`)
)

// ValidateCatalog proves the closed recipe vocabulary is internally consistent.
func ValidateCatalog(c Catalog) error {
	if c.Schema != CatalogSchema {
		return fmt.Errorf("%w: catalog schema must be %q", ErrInvalidPlan, CatalogSchema)
	}
	if len(c.Recipes) == 0 {
		return fmt.Errorf("%w: catalog has no recipes", ErrInvalidPlan)
	}
	ids := c.SortedRecipeIDs()
	for _, id := range ids {
		recipe := c.Recipes[id]
		if recipe.ID != id {
			return fmt.Errorf("%w: recipe key %q does not match id %q", ErrInvalidPlan, id, recipe.ID)
		}
		if err := ValidateRecipe(recipe); err != nil {
			return fmt.Errorf("recipe %q: %w", id, err)
		}
	}
	return nil
}

// ValidateRecipe checks one recipe's identity, defaults, and envelope.
func ValidateRecipe(r Recipe) error {
	if !idPattern.MatchString(r.ID) {
		return fmt.Errorf("%w: recipe id must be a lowercase identifier", ErrInvalidPlan)
	}
	if strings.TrimSpace(r.DisplayName) == "" || strings.TrimSpace(r.Description) == "" {
		return fmt.Errorf("%w: recipe %q needs a display name and description", ErrInvalidPlan, r.ID)
	}
	if !r.Kind.Valid() {
		return fmt.Errorf("%w: recipe %q has unknown kind %q", ErrInvalidPlan, r.ID, r.Kind)
	}
	if !engineIDPattern.MatchString(r.Engine) {
		return fmt.Errorf("%w: recipe %q has an invalid engine id", ErrInvalidPlan, r.ID)
	}
	if len(r.Inputs.BaseFormats) == 0 {
		return fmt.Errorf("%w: recipe %q must declare accepted base formats", ErrInvalidPlan, r.ID)
	}
	if strings.TrimSpace(r.Outputs.Kind) == "" || strings.TrimSpace(r.Outputs.Format) == "" {
		return fmt.Errorf("%w: recipe %q must declare output kind and format", ErrInvalidPlan, r.ID)
	}
	if len(r.Requirements.Tools) == 0 {
		return fmt.Errorf("%w: recipe %q must name at least one tool", ErrInvalidPlan, r.ID)
	}
	if r.Evaluation.Required {
		if strings.TrimSpace(r.Evaluation.PrimaryMetric) == "" {
			return fmt.Errorf("%w: recipe %q requires evaluation but names no primary metric", ErrInvalidPlan, r.ID)
		}
		if r.Evaluation.MinDelta < 0 {
			return fmt.Errorf("%w: recipe %q has a negative evaluation delta", ErrInvalidPlan, r.ID)
		}
		if r.Evaluation.Tolerance < 0 || r.Evaluation.Tolerance > 1 {
			return fmt.Errorf("%w: recipe %q evaluation tolerance must be between 0 and 1", ErrInvalidPlan, r.ID)
		}
		if r.Evaluation.MinPrimary < 0 || r.Evaluation.MinPrimary > 1 {
			return fmt.Errorf("%w: recipe %q evaluation min_primary must be between 0 and 1", ErrInvalidPlan, r.ID)
		}
		if err := RequireSpeechLimits(nil, nil, GatePolicy{Guardrails: r.Evaluation.Guardrails, SpeechRateCeilings: r.Evaluation.SpeechRateCeilings}); err != nil {
			return fmt.Errorf("recipe %q: %w", r.ID, err)
		}
		for metric, budget := range r.Evaluation.GuardrailCases {
			if strings.TrimSpace(metric) == "" || budget < 0 {
				return fmt.Errorf("%w: recipe %q has an invalid guardrail case budget", ErrInvalidPlan, r.ID)
			}
		}
	}
	if r.Rights.Redistribution == "" {
		return fmt.Errorf("%w: recipe %q must declare redistribution handling", ErrInvalidPlan, r.ID)
	}
	if err := ValidateParameters(r.Kind, r.Parameters); err != nil {
		return fmt.Errorf("recipe %q defaults: %w", r.ID, err)
	}
	if r.Provenance.SourceKind == "" || r.Provenance.Source == "" || r.Provenance.Confidence == "" || r.Provenance.ObservedAt == "" {
		return fmt.Errorf("%w: recipe %q needs complete provenance", ErrInvalidPlan, r.ID)
	}
	return nil
}

// ValidateParameters enforces kind-specific bounds. It is also used after a
// caller applies overrides, so a bad override is rejected before a plan exists.
func ValidateParameters(kind RecipeKind, p RecipeParameters) error {
	switch kind {
	case KindQuantize:
		if strings.TrimSpace(p.Quantization) == "" {
			return errors.New("quantize requires a quantization label such as Q4_K_M")
		}
		switch p.Quantization {
		case "Q4_0", "Q5_0", "Q4_K_M", "Q5_K_M", "Q6_K", "Q8_0", "F16":
		default:
			return fmt.Errorf("unsupported quantization %q", p.Quantization)
		}
	case KindImageLoRASFT:
		if p.Rank <= 0 || p.Rank > 256 {
			return errors.New("image adapter training requires rank in 1..256")
		}
		if p.Alpha <= 0 {
			return errors.New("image adapter training requires a positive alpha")
		}
		if p.Dropout < 0 || p.Dropout > 0.5 {
			return errors.New("image adapter dropout must be in 0..0.5")
		}
		if p.LearningRate <= 0 || p.LearningRate > 1 {
			return errors.New("image adapter learning rate must be in (0,1]")
		}
		if len(p.TargetModules) == 0 {
			return errors.New("image adapter training requires target modules")
		}
		if p.Resolution < 256 || p.Resolution > 1024 || p.Resolution%64 != 0 {
			return errors.New("image adapter resolution must be a multiple of 64 in 256..1024")
		}
		if strings.TrimSpace(p.Architecture) == "" {
			return errors.New("image adapter training requires a diffusion architecture")
		}
	case KindLoRASFT, KindQLoRASFT, KindDistill, KindAudioCTCLoRA:
		if p.Rank <= 0 || p.Rank > 256 {
			return errors.New("adapter training requires rank in 1..256")
		}
		if p.Alpha <= 0 {
			return errors.New("adapter training requires a positive alpha")
		}
		if p.Dropout < 0 || p.Dropout > 0.5 {
			return errors.New("adapter dropout must be in 0..0.5")
		}
		if p.LearningRate <= 0 || p.LearningRate > 1 {
			return errors.New("adapter learning rate must be in (0,1]")
		}
		if len(p.TargetModules) == 0 {
			return errors.New("adapter training requires target modules")
		}
		if p.QuantizationBits != 0 && p.QuantizationBits != 4 && p.QuantizationBits != 8 {
			return errors.New("adapter quantization bits must be 4 or 8")
		}
		if kind == KindQLoRASFT && p.QuantizationBits == 0 {
			return errors.New("QLoRA requires quantization bits (4 or 8)")
		}
		if kind == KindAudioCTCLoRA {
			if p.QuantizationBits != 0 {
				return errors.New("audio CTC LoRA does not support quantized base loading")
			}
			if p.MaxAudioSeconds < 1 || p.MaxAudioSeconds > 60 {
				return errors.New("audio CTC LoRA requires max_audio_seconds in 1..60")
			}
			if p.Architecture != "wav2vec2_ctc" {
				return errors.New("audio CTC LoRA currently supports architecture wav2vec2_ctc")
			}
		}
	case KindAbliterate:
		if strings.TrimSpace(p.RecipeConfig) == "" {
			return errors.New("abliteration requires a named recipe config")
		}
		if len(p.ScoreTargets) == 0 {
			return errors.New("abliteration requires at least one score target")
		}
		if p.KLWeight < 0 || p.KLWeight > 10 {
			return errors.New("abliteration KL weight must be in 0..10")
		}
		if p.Strength < 0 || p.Strength > 2 {
			return errors.New("abliteration strength must be in 0..2")
		}
	case KindMerge, KindExport:
		if strings.TrimSpace(p.Quantization) != "" {
			switch p.Quantization {
			case "Q4_0", "Q5_0", "Q4_K_M", "Q5_K_M", "Q6_K", "Q8_0", "F16":
			default:
				return fmt.Errorf("unsupported export quantization %q", p.Quantization)
			}
		}
	default:
		return fmt.Errorf("unknown recipe kind %q", kind)
	}
	if p.Performance != nil {
		switch p.Performance.AttnImplementation {
		case "", "auto", "sdpa", "flash_attention_2", "eager":
		default:
			return fmt.Errorf("unsupported attention implementation %q", p.Performance.AttnImplementation)
		}
		switch p.Performance.Optim {
		case "", "adamw_torch", "paged_adamw_8bit", "adamw_8bit":
		default:
			return fmt.Errorf("unsupported optimizer %q", p.Performance.Optim)
		}
		if p.Performance.WarmupRatio != nil && (*p.Performance.WarmupRatio < 0 || *p.Performance.WarmupRatio > 1) {
			return errors.New("warmup ratio must be in 0..1")
		}
		if p.Performance.DataloaderWorkers < 0 || p.Performance.DataloaderWorkers > 16 {
			return errors.New("dataloader workers must be in 0..16")
		}
	}
	if p.MaxSeqLen < 0 || p.MaxSeqLen > 1_048_576 {
		return errors.New("max sequence length is out of bounds")
	}
	if p.BatchSize < 0 || p.GradientAccumulation < 0 {
		return errors.New("batch size and gradient accumulation cannot be negative")
	}
	if p.Epochs < 0 || p.Epochs > 100 {
		return errors.New("epochs must be in 0..100")
	}
	return nil
}

// ValidateDataset checks one immutable dataset manifest and its splits.
func ValidateDataset(d DatasetManifest) error {
	if d.Schema != DatasetSchema {
		return fmt.Errorf("%w: dataset schema must be %q", ErrInvalidPlan, DatasetSchema)
	}
	if !idPattern.MatchString(d.ID) {
		return fmt.Errorf("%w: dataset id must be a lowercase identifier", ErrInvalidPlan)
	}
	if !revisionPattern.MatchString(d.Revision) {
		return fmt.Errorf("%w: dataset revision is not immutable-looking", ErrInvalidPlan)
	}
	if strings.TrimSpace(d.Source) == "" || strings.TrimSpace(d.License) == "" {
		return fmt.Errorf("%w: dataset needs a source and license", ErrInvalidPlan)
	}
	if len(d.Splits) == 0 {
		return fmt.Errorf("%w: dataset has no splits", ErrInvalidPlan)
	}
	for name, split := range d.Splits {
		if !idPattern.MatchString(name) {
			return fmt.Errorf("%w: split name %q is not a lowercase identifier", ErrInvalidPlan, name)
		}
		if len(split.Files) == 0 {
			return fmt.Errorf("%w: split %q has no files", ErrInvalidPlan, name)
		}
		for _, f := range split.Files {
			if err := validateFilePin(f); err != nil {
				return fmt.Errorf("split %q: %w", name, err)
			}
		}
	}
	if _, ok := d.Splits["train"]; ok {
		if !d.Scrub.PIIRemoved || !d.Scrub.SecretsRemoved || !d.Scrub.Deduplicated || !d.Scrub.LicenseReviewed {
			return fmt.Errorf("%w: a train split requires pii_removed, secrets_removed, deduplicated, and license_reviewed", ErrInvalidPlan)
		}
	}
	if err := validateSplitLeakage(d.Splits); err != nil {
		return err
	}
	if err := validateRightsPin(d.Rights, false); err != nil {
		return fmt.Errorf("dataset rights: %w", err)
	}
	if d.Provenance.SourceKind == "" || d.Provenance.Source == "" || d.Provenance.Confidence == "" || d.Provenance.ObservedAt == "" {
		return fmt.Errorf("%w: dataset needs complete provenance", ErrInvalidPlan)
	}
	return nil
}

func validateSplitLeakage(splits map[string]Split) error {
	seen := map[string]string{}
	for name, split := range splits {
		for _, f := range split.Files {
			if previous, ok := seen[f.SHA256]; ok && previous != name {
				return fmt.Errorf("%w: identical file digest appears in splits %q and %q", ErrInvalidPlan, previous, name)
			}
			seen[f.SHA256] = name
		}
	}
	return nil
}

// DatasetDigest returns the canonical content digest of a dataset manifest.
// Build time is excluded so the same rows, splits, rights, scrub facts, and
// provenance resolve to the same identity when a build is repeated later.
func DatasetDigest(d DatasetManifest) (string, error) {
	d.CreatedAt = time.Time{}
	body, err := MarshalCanonical(d)
	if err != nil {
		return "", err
	}
	return sha256Hex(body), nil
}

// BuildDatasetPin resolves one split and binds the manifest digest and rights.
func BuildDatasetPin(d DatasetManifest, split string) (DatasetPin, error) {
	if err := ValidateDataset(d); err != nil {
		return DatasetPin{}, err
	}
	chosen, ok := d.Splits[split]
	if !ok {
		return DatasetPin{}, fmt.Errorf("%w: dataset %q has no split %q", ErrInvalidPlan, d.ID, split)
	}
	digest, err := DatasetDigest(d)
	if err != nil {
		return DatasetPin{}, err
	}
	return DatasetPin{
		ID:             d.ID,
		Revision:       d.Revision,
		ManifestSHA256: digest,
		Split:          split,
		RightsRef:      d.Rights.Ref,
		RightsSHA256:   d.Rights.SHA256,
		Files:          append([]FilePin(nil), chosen.Files...),
	}, nil
}

func validateFilePin(f FilePin) error {
	if !canonicalAbsPath(f.Path) {
		return fmt.Errorf("%w: file path must be canonical and absolute", ErrInvalidPlan)
	}
	if !digestPattern.MatchString(f.SHA256) {
		return fmt.Errorf("%w: file digest must be 64 lowercase hex characters", ErrInvalidPlan)
	}
	if f.Bytes <= 0 {
		return fmt.Errorf("%w: file byte length must be positive", ErrInvalidPlan)
	}
	return nil
}

func validateRightsPin(r RightsPin, requireLineage bool) error {
	if !canonicalAbsPath(r.Ref) {
		return fmt.Errorf("%w: rights ref must be a canonical absolute path", ErrInvalidPlan)
	}
	if !digestPattern.MatchString(r.SHA256) {
		return fmt.Errorf("%w: rights ref digest must be 64 lowercase hex characters", ErrInvalidPlan)
	}
	if strings.TrimSpace(r.License) == "" {
		return fmt.Errorf("%w: rights license is required", ErrInvalidPlan)
	}
	switch r.Classification {
	case "unrestricted", "conditional", "behavioral_restrictions", "prohibited", "unknown":
	default:
		return fmt.Errorf("%w: unknown rights classification %q", ErrInvalidPlan, r.Classification)
	}
	if requireLineage && len(r.Lineage) == 0 {
		return fmt.Errorf("%w: derived rights must carry lineage", ErrInvalidPlan)
	}
	for _, c := range r.Lineage {
		if strings.TrimSpace(c.Kind) == "" || strings.TrimSpace(c.Identity) == "" || strings.TrimSpace(c.Revision) == "" {
			return fmt.Errorf("%w: lineage components need kind, identity, and revision", ErrInvalidPlan)
		}
	}
	for _, use := range r.Uses {
		switch use {
		case UseModelTraining, UseLocalInference, UseMonetizedUse, UseHostedInference, UseRedistributeWeights, UseRedistributeDerivative, UseDistributeRuntime:
		default:
			return fmt.Errorf("%w: unknown rights use %q", ErrInvalidPlan, use)
		}
	}
	return nil
}

// ValidateArtifactPin checks a base, teacher, or adapter artifact.
func ValidateArtifactPin(a ArtifactPin) error {
	if !modelIDPattern.MatchString(a.ModelID) {
		return fmt.Errorf("%w: artifact model id is invalid", ErrInvalidPlan)
	}
	if strings.TrimSpace(a.Source) == "" || !revisionPattern.MatchString(a.Revision) {
		return fmt.Errorf("%w: artifact source and immutable revision are required", ErrInvalidPlan)
	}
	if strings.TrimSpace(a.Format) == "" {
		return fmt.Errorf("%w: artifact format is required", ErrInvalidPlan)
	}
	if len(a.Files) == 0 {
		return fmt.Errorf("%w: artifact has no pinned files", ErrInvalidPlan)
	}
	for _, f := range a.Files {
		if err := validateFilePin(f); err != nil {
			return err
		}
	}
	if err := validateRightsPin(a.Rights, false); err != nil {
		return fmt.Errorf("artifact rights: %w", err)
	}
	return nil
}

// ValidatePlan enforces every invariant a job may rely on.
func ValidatePlan(p Plan) error {
	if p.Schema != Schema {
		return fmt.Errorf("%w: schema must be %q", ErrInvalidPlan, Schema)
	}
	if !idPattern.MatchString(p.JobID) || !idPattern.MatchString(p.ExperimentID) || !idPattern.MatchString(p.ArmID) {
		return fmt.Errorf("%w: job, experiment, and arm ids must be lowercase identifiers", ErrInvalidPlan)
	}
	if strings.TrimSpace(p.Role) == "" {
		return fmt.Errorf("%w: role is required", ErrInvalidPlan)
	}
	if err := ValidateRecipe(p.Recipe); err != nil {
		return fmt.Errorf("plan recipe: %w", err)
	}
	if err := ValidateArtifactPin(p.Base); err != nil {
		return fmt.Errorf("plan base: %w", err)
	}
	if p.WorkerRuntimeSHA256 != "" && !digestPattern.MatchString(p.WorkerRuntimeSHA256) {
		return fmt.Errorf("%w: worker runtime must be a 64-hex digest", ErrInvalidPlan)
	}
	if p.BaseRuntimeIdentity != nil {
		if p.BaseRuntimeIdentity.Provider == "" || p.BaseRuntimeIdentity.Model == "" || !digestPattern.MatchString(p.BaseRuntimeIdentity.ArtifactSHA) {
			return fmt.Errorf("%w: base runtime identity is incomplete", ErrInvalidPlan)
		}
	}
	if p.Recipe.Inputs.RequiresDataset && p.Dataset == nil {
		return fmt.Errorf("%w: recipe %q requires a dataset", ErrInvalidPlan, p.Recipe.ID)
	}
	if p.Dataset != nil {
		if p.Dataset.ID == "" || !revisionPattern.MatchString(p.Dataset.Revision) || !digestPattern.MatchString(p.Dataset.ManifestSHA256) || p.Dataset.Split == "" {
			return fmt.Errorf("%w: dataset pin is incomplete", ErrInvalidPlan)
		}
		if !canonicalAbsPath(p.Dataset.RightsRef) || !digestPattern.MatchString(p.Dataset.RightsSHA256) {
			return fmt.Errorf("%w: dataset rights pin is incomplete", ErrInvalidPlan)
		}
		if len(p.Dataset.Files) == 0 {
			return fmt.Errorf("%w: dataset split has no files", ErrInvalidPlan)
		}
		for _, f := range p.Dataset.Files {
			if err := validateFilePin(f); err != nil {
				return err
			}
		}
	}
	if p.Recipe.Inputs.RequiresAdapter && p.Adapter == nil {
		return fmt.Errorf("%w: recipe %q requires an adapter", ErrInvalidPlan, p.Recipe.ID)
	}
	if p.Recipe.Inputs.RequiresTeacher && p.Teacher == nil {
		return fmt.Errorf("%w: recipe %q requires a teacher artifact", ErrInvalidPlan, p.Recipe.ID)
	}
	if p.Adapter != nil {
		if err := ValidateArtifactPin(*p.Adapter); err != nil {
			return fmt.Errorf("plan adapter: %w", err)
		}
	}
	if p.Teacher != nil {
		if err := ValidateArtifactPin(*p.Teacher); err != nil {
			return fmt.Errorf("plan teacher: %w", err)
		}
	}
	if p.Evaluation.SuiteID == "" || !revisionPattern.MatchString(p.Evaluation.SuiteRevision) || !digestPattern.MatchString(p.Evaluation.CaseManifestSHA) || !revisionPattern.MatchString(p.Evaluation.GraderRevision) {
		return fmt.Errorf("%w: evaluation pin is incomplete", ErrInvalidPlan)
	}
	if p.Evaluation.Split != "heldout" && p.Evaluation.Split != "held-out" && p.Evaluation.Split != "test" {
		return fmt.Errorf("%w: evaluation split must be heldout, held-out, or test", ErrInvalidPlan)
	}
	if p.Evaluation.MinDelta < 0 {
		return fmt.Errorf("%w: evaluation min_delta must not be negative", ErrInvalidPlan)
	}
	if p.Evaluation.Tolerance < 0 || p.Evaluation.Tolerance > 1 {
		return fmt.Errorf("%w: evaluation tolerance must be between 0 and 1", ErrInvalidPlan)
	}
	if p.Evaluation.MinPrimary < 0 || p.Evaluation.MinPrimary > 1 {
		return fmt.Errorf("%w: evaluation min_primary must be between 0 and 1", ErrInvalidPlan)
	}
	if err := RequireSpeechLimits(p.Recipe.Evaluation.Guardrails, p.Recipe.Evaluation.SpeechRateCeilings, GatePolicyFor(p)); err != nil {
		return err
	}
	for metric, budget := range p.Evaluation.GuardrailCases {
		if strings.TrimSpace(metric) == "" || budget < 0 {
			return fmt.Errorf("%w: evaluation guardrail case budget is invalid", ErrInvalidPlan)
		}
	}
	if p.Dataset != nil && p.Evaluation.Split == p.Dataset.Split {
		return fmt.Errorf("%w: evaluation split must differ from the training split", ErrInvalidPlan)
	}
	if len(p.Steps) == 0 {
		return fmt.Errorf("%w: plan has no steps", ErrInvalidPlan)
	}
	stepIDs := map[string]bool{}
	for _, step := range p.Steps {
		if !idPattern.MatchString(step.ID) || stepIDs[step.ID] {
			return fmt.Errorf("%w: step id %q is invalid or repeated", ErrInvalidPlan, step.ID)
		}
		stepIDs[step.ID] = true
		if step.Operation == "" || step.Engine == "" || step.Tool == "" {
			return fmt.Errorf("%w: step %q is incomplete", ErrInvalidPlan, step.ID)
		}
		if len(step.InputSHA256) == 0 {
			return fmt.Errorf("%w: step %q has no input digest", ErrInvalidPlan, step.ID)
		}
		for _, sha := range step.InputSHA256 {
			if !digestPattern.MatchString(sha) {
				return fmt.Errorf("%w: step %q has an invalid input digest", ErrInvalidPlan, step.ID)
			}
		}
		if err := ValidateParameters(p.Recipe.Kind, step.Parameters); err != nil {
			return fmt.Errorf("step %q parameters: %w", step.ID, err)
		}
	}
	if len(p.Tools) == 0 {
		return fmt.Errorf("%w: plan must pin its tools", ErrInvalidPlan)
	}
	toolNames := map[string]bool{}
	for _, tool := range p.Tools {
		if !idPattern.MatchString(tool.Name) {
			return fmt.Errorf("%w: tool name %q is invalid", ErrInvalidPlan, tool.Name)
		}
		toolNames[tool.Name] = true
	}
	for _, step := range p.Steps {
		if !toolNames[step.Tool] {
			return fmt.Errorf("%w: step %q names unpinned tool %q", ErrInvalidPlan, step.ID, step.Tool)
		}
	}
	if !canonicalAbsPath(p.Output.Path) {
		return fmt.Errorf("%w: output path must be canonical and absolute", ErrInvalidPlan)
	}
	if strings.TrimSpace(p.Output.Format) == "" || strings.TrimSpace(p.Output.Kind) == "" {
		return fmt.Errorf("%w: output format and kind are required", ErrInvalidPlan)
	}
	if len(p.Capacity.DiskPaths) == 0 {
		return fmt.Errorf("%w: plan must declare every write path", ErrInvalidPlan)
	}
	seenPaths := map[string]bool{}
	outputCovered := false
	for _, path := range p.Capacity.DiskPaths {
		if !canonicalAbsPath(path.Path) || path.Role == "" || path.PeakBytes <= 0 || seenPaths[path.Path] {
			return fmt.Errorf("%w: disk paths must be unique canonical paths with a role and positive peak", ErrInvalidPlan)
		}
		seenPaths[path.Path] = true
		if relative, err := filepath.Rel(path.Path, p.Output.Path); err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			outputCovered = true
		}
	}
	if !outputCovered {
		return fmt.Errorf("%w: output path must be inside a declared disk path", ErrInvalidPlan)
	}
	if p.Capacity.RAMPeakBytes <= 0 || p.Capacity.VRAMPeakBytes < 0 || p.Capacity.CPUMilli < 0 {
		return fmt.Errorf("%w: capacity RAM peak must be positive and VRAM/CPU peaks non-negative", ErrInvalidPlan)
	}
	if p.Capacity.GPURequired && p.Capacity.VRAMPeakBytes <= 0 {
		return fmt.Errorf("%w: a GPU-required plan needs a positive VRAM peak", ErrInvalidPlan)
	}
	if err := validateRightsPin(p.Rights, false); err != nil {
		return fmt.Errorf("candidate rights: %w", err)
	}
	if err := validateRightsPin(p.BaseRights, false); err != nil {
		return fmt.Errorf("base rights: %w", err)
	}
	if p.DatasetRights != nil {
		if err := validateRightsPin(*p.DatasetRights, false); err != nil {
			return fmt.Errorf("dataset rights: %w", err)
		}
	}
	if p.CreatedAt.IsZero() {
		return fmt.Errorf("%w: created_at is required", ErrInvalidPlan)
	}
	if p.PlanSHA256 != "" {
		expected, err := PlanDigest(p)
		if err != nil {
			return err
		}
		if p.PlanSHA256 != expected {
			return fmt.Errorf("%w: plan digest does not match content", ErrInvalidPlan)
		}
	}
	return nil
}

// PlanDigest returns the deterministic content digest of a plan.
func PlanDigest(p Plan) (string, error) {
	copy := p
	copy.PlanSHA256 = ""
	body, err := MarshalCanonical(copy)
	if err != nil {
		return "", err
	}
	return sha256Hex(body), nil
}

// ValidateEvaluation checks a held-out result before it can be gated.
func ValidateEvaluation(e EvaluationResult) error {
	if e.Schema != EvaluationSchema {
		return fmt.Errorf("%w: evaluation schema must be %q", ErrInvalidPlan, EvaluationSchema)
	}
	if e.JobID == "" || e.SuiteID == "" || e.SuiteRevision == "" || e.CaseManifestSHA == "" || e.GraderRevision == "" {
		return fmt.Errorf("%w: evaluation identity is incomplete", ErrInvalidPlan)
	}
	if e.Split != "heldout" && e.Split != "held-out" && e.Split != "test" {
		return fmt.Errorf("%w: evaluation split must be heldout, held-out, or test", ErrInvalidPlan)
	}
	if !digestPattern.MatchString(e.BaseDigest) || !digestPattern.MatchString(e.CandidateDigest) {
		return fmt.Errorf("%w: evaluation base and candidate digests are required", ErrInvalidPlan)
	}
	if e.BaseDigest == e.CandidateDigest {
		return fmt.Errorf("%w: candidate digest equals base digest; a derivative must be a distinct artifact", ErrInvalidPlan)
	}
	if len(e.BaseMetrics) == 0 || len(e.CandidateMetrics) == 0 {
		return fmt.Errorf("%w: evaluation needs base and candidate metrics", ErrInvalidPlan)
	}
	if e.Decision != "pass" && e.Decision != "fail" {
		return fmt.Errorf("%w: evaluation decision must be pass or fail", ErrInvalidPlan)
	}
	if e.RecordedAt.IsZero() {
		return fmt.Errorf("%w: recorded_at is required", ErrInvalidPlan)
	}
	for i, evalCase := range e.Cases {
		if strings.TrimSpace(evalCase.CaseID) == "" {
			return fmt.Errorf("%w: evaluation case %d has no id", ErrInvalidPlan, i)
		}
		if len(evalCase.BaseOutput) > MaxCaseOutputBytes || len(evalCase.CandidateOutput) > MaxCaseOutputBytes {
			return fmt.Errorf("%w: evaluation case %q output exceeds %d bytes", ErrInvalidPlan, evalCase.CaseID, MaxCaseOutputBytes)
		}
	}
	return nil
}

// CanonicalPath reports whether path is absolute and already clean.
func CanonicalPath(path string) bool { return canonicalAbsPath(path) }

func canonicalAbsPath(path string) bool {
	if strings.TrimSpace(path) != path || path == "" {
		return false
	}
	if !filepath.IsAbs(path) {
		return false
	}
	return filepath.Clean(path) == path
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// SortedToolNames returns the plan's tool names in stable order.
func (p Plan) SortedToolNames() []string {
	names := make([]string, 0, len(p.Tools))
	for _, tool := range p.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// PrimaryInputSHA returns the first step's first input digest. It is kept for
// plan identity and historical evaluations; use BaseWeightsSHA when a consumer
// needs the base model weights rather than an arbitrary first file.
func (p Plan) PrimaryInputSHA() string {
	if len(p.Steps) == 0 || len(p.Steps[0].InputSHA256) == 0 {
		return ""
	}
	return p.Steps[0].InputSHA256[0]
}

// BaseWeightsSHA returns the digest of the first weight file in the base pin.
// A base pin is an artifact set, not one file; binding an adapter to a config or
// tokenizer file would let it load against different weights with the same
// config.
func (p Plan) BaseWeightsSHA() string {
	for _, extension := range []string{".safetensors", ".gguf", ".bin", ".pt", ".pth"} {
		for _, file := range p.Base.Files {
			if strings.HasSuffix(strings.ToLower(file.Path), extension) && file.SHA256 != "" {
				return file.SHA256
			}
		}
	}
	return ""
}
