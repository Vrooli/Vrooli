// Package variantjobs owns durable identity and recovery rules for reproducible
// model transformations. Engine-specific commands and serving remain with
// their respective resource owners.
package variantjobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	slashpath "path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	digestPattern        = regexp.MustCompile(`^[a-f0-9]{64}$`)
	runtimeDigestPattern = regexp.MustCompile(`^(?:[a-f0-9]{64}|sha256:[a-f0-9]{64})$`)
	revisionPattern      = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64}|sha256:[a-f0-9]{64})$`)
	jobIDPattern         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	modelIDPattern       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$`)
)

const ManifestSchema = "local-model-variant-lineage/v1"

type FilePin struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type ArtifactPin struct {
	Source       string    `json:"source"`
	Revision     string    `json:"revision"`
	Format       string    `json:"format"`
	Architecture string    `json:"architecture,omitempty"`
	Files        []FilePin `json:"files"`
}

type BundlePin struct {
	Source   string    `json:"source"`
	Revision string    `json:"revision"`
	Files    []FilePin `json:"files"`
}

type DatasetPin struct {
	ID             string `json:"id"`
	Revision       string `json:"revision"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Split          string `json:"split"`
	RightsRef      string `json:"rights_ref"`
	RightsSHA256   string `json:"rights_sha256"`
}

type ToolPin struct {
	Name            string `json:"name"`
	Revision        string `json:"revision"`
	BinarySHA256    string `json:"binary_sha256"`
	BinaryBytes     int64  `json:"binary_bytes,omitempty"`
	BinaryPath      string `json:"binary_path,omitempty"`
	SourceRepo      string `json:"source_repo,omitempty"`
	BuildOptions    string `json:"build_options,omitempty"`
	BuildReceiptRef string `json:"build_receipt_ref,omitempty"`
	BuildReceiptSHA string `json:"build_receipt_sha256,omitempty"`
}

type Step struct {
	ID                 string   `json:"id"`
	Operation          string   `json:"operation"`
	Tool               ToolPin  `json:"tool"`
	InputSHA256        []string `json:"input_sha256"`
	ConfigSHA256       string   `json:"config_sha256"`
	Seed               int64    `json:"seed"`
	DataRevision       string   `json:"data_revision,omitempty"`
	DataManifestSHA256 string   `json:"data_manifest_sha256,omitempty"`
	DataSplit          string   `json:"data_split,omitempty"`
	OutputFormat       string   `json:"output_format"`
	VariantLabel       string   `json:"variant_label,omitempty"`
}

type EvaluationPin struct {
	SuiteID         string `json:"suite_id"`
	SuiteRevision   string `json:"suite_revision"`
	CaseManifestSHA string `json:"case_manifest_sha256"`
	Split           string `json:"split"`
	GraderRevision  string `json:"grader_revision"`
}

type RuntimePin struct {
	Name                    string   `json:"name"`
	Revision                string   `json:"revision"`
	BinarySHA256            string   `json:"binary_sha256"`
	Format                  string   `json:"format"`
	ModelDigestKind         string   `json:"model_digest_kind"`
	RequiredRuntimeReceipts []string `json:"required_runtime_receipts,omitempty"`
}

type DiskPath struct {
	Path      string `json:"path"`
	Role      string `json:"role"`
	PeakBytes int64  `json:"peak_bytes"`
}

type DistillationGate struct {
	TeacherAdvantageSHA string       `json:"teacher_advantage_sha256"`
	TeacherArtifact     *ArtifactPin `json:"teacher_artifact,omitempty"`
	TeacherRightsRef    string       `json:"teacher_rights_ref"`
	TeacherRightsSHA    string       `json:"teacher_rights_sha256"`
	DatasetRightsRef    string       `json:"dataset_rights_ref"`
	HeldOutSuiteSHA     string       `json:"held_out_suite_sha256"`
}

type Plan struct {
	Schema                      string            `json:"schema"`
	JobID                       string            `json:"job_id"`
	Role                        string            `json:"role"`
	ExperimentID                string            `json:"experiment_id"`
	ArmID                       string            `json:"arm_id"`
	BaseModelID                 string            `json:"base_model_id"`
	Base                        ArtifactPin       `json:"base"`
	BaseRuntimeDigest           string            `json:"base_runtime_digest"`
	BaseRuntimeBuildInputSHA    string            `json:"base_runtime_build_input_sha256"`
	BaseRuntimeArtifactSHA      string            `json:"base_runtime_artifact_sha256"`
	BaseRuntimeArtifactBytes    int64             `json:"base_runtime_artifact_bytes"`
	BaseRuntimeBuildReceiptRef  string            `json:"base_runtime_build_receipt_ref"`
	BaseRuntimeBuildReceiptSHA  string            `json:"base_runtime_build_receipt_sha256"`
	BaseRuntimeImportReceiptRef string            `json:"base_runtime_import_receipt_ref"`
	BaseRuntimeImportReceiptSHA string            `json:"base_runtime_import_receipt_sha256"`
	BaseRuntimeIdentityRef      string            `json:"base_runtime_identity_receipt_ref"`
	BaseRuntimeIdentitySHA      string            `json:"base_runtime_identity_receipt_sha256"`
	BaseRuntimeModelID          string            `json:"base_runtime_model_id"`
	VariantModelID              string            `json:"variant_model_id"`
	ArtifactPath                string            `json:"artifact_path"`
	Tokenizer                   BundlePin         `json:"tokenizer"`
	ChatTemplate                BundlePin         `json:"chat_template"`
	Dataset                     DatasetPin        `json:"dataset"`
	Engine                      ToolPin           `json:"engine"`
	Runtimes                    []RuntimePin      `json:"runtimes"`
	Steps                       []Step            `json:"steps"`
	AdapterTargetModules        []string          `json:"adapter_target_modules,omitempty"`
	AdapterRank                 int               `json:"adapter_rank,omitempty"`
	BaseTargetShapesSHA         string            `json:"base_target_shapes_sha256,omitempty"`
	Evaluation                  EvaluationPin     `json:"evaluation"`
	BaseRightsRef               string            `json:"base_rights_ref"`
	BaseRightsSHA               string            `json:"base_rights_sha256"`
	RightsRef                   string            `json:"rights_ref"`
	RightsRefSHA                string            `json:"rights_ref_sha256"`
	DiskPaths                   []DiskPath        `json:"disk_paths"`
	RAMPeakBytes                int64             `json:"ram_peak_bytes"`
	VRAMPeakBytes               int64             `json:"vram_peak_bytes"`
	Distillation                *DistillationGate `json:"distillation,omitempty"`
}

func (p Plan) Validate() error {
	if p.Schema != ManifestSchema {
		return fmt.Errorf("variant job schema must be %q", ManifestSchema)
	}
	if !jobIDPattern.MatchString(p.JobID) {
		return errors.New("variant job ID is empty or unsafe")
	}
	if strings.TrimSpace(p.Role) == "" || !jobIDPattern.MatchString(p.ExperimentID) || !jobIDPattern.MatchString(p.ArmID) || !validModelID(p.BaseModelID) || !validModelID(p.BaseRuntimeModelID) || !validModelID(p.VariantModelID) || p.BaseModelID != p.Base.Source || p.VariantModelID == p.BaseModelID || p.VariantModelID == p.BaseRuntimeModelID || !validRuntimeDigest(p.BaseRuntimeDigest) || !validDigest(p.BaseRuntimeArtifactSHA) || p.BaseRuntimeArtifactBytes <= 0 || !canonicalAbsRef(p.BaseRuntimeBuildReceiptRef) || !validDigest(p.BaseRuntimeBuildReceiptSHA) || !canonicalAbsRef(p.BaseRuntimeImportReceiptRef) || !validDigest(p.BaseRuntimeImportReceiptSHA) || !canonicalAbsRef(p.BaseRuntimeIdentityRef) || !validDigest(p.BaseRuntimeIdentitySHA) {
		return errors.New("variant job must pin its source/serving model IDs, arm, exact baseline runtime/artifact identities, and build/import receipts")
	}
	if strings.TrimSpace(p.ArtifactPath) != p.ArtifactPath || !filepath.IsAbs(p.ArtifactPath) || filepath.Clean(p.ArtifactPath) != p.ArtifactPath {
		return errors.New("variant job must pin a canonical absolute staged artifact path")
	}
	if err := validateArtifact("base", p.Base); err != nil {
		return err
	}
	baseArtifactSHA, err := ArtifactDigest(p.Base)
	if err != nil || p.BaseRuntimeBuildInputSHA != baseArtifactSHA {
		return errors.New("base runtime build receipt must bind the exact pinned source base artifact")
	}
	if err := validateBundle("tokenizer", p.Tokenizer); err != nil {
		return err
	}
	if err := validateBundle("chat template", p.ChatTemplate); err != nil {
		return err
	}
	if p.Dataset.ID == "" || !isImmutableRevision(p.Dataset.Revision) || !validDigest(p.Dataset.ManifestSHA256) || p.Dataset.Split != "train" || !canonicalAbsRef(p.Dataset.RightsRef) || !validDigest(p.Dataset.RightsSHA256) {
		return errors.New("variant job requires an immutable train dataset revision, manifest digest, and digest-pinned rights receipt")
	}
	if err := validateTool("engine", p.Engine); err != nil {
		return err
	}
	if p.Evaluation.SuiteID == "" || !isImmutableRevision(p.Evaluation.SuiteRevision) || !validDigest(p.Evaluation.CaseManifestSHA) || p.Evaluation.Split != "heldout" || p.Evaluation.Split == p.Dataset.Split || !isImmutableRevision(p.Evaluation.GraderRevision) {
		return errors.New("variant job requires an immutable held-out evaluation suite, case manifest digest, split, and grader revision")
	}
	if !canonicalAbsRef(p.BaseRightsRef) || !validDigest(p.BaseRightsSHA) || !canonicalAbsRef(p.RightsRef) || !validDigest(p.RightsRefSHA) {
		return errors.New("variant job requires separate source/base and candidate rights receipts with references and digests")
	}
	if len(p.DiskPaths) == 0 {
		return errors.New("variant job must declare every disk write path before admission")
	}
	seenDiskPaths := map[string]bool{}
	for _, path := range p.DiskPaths {
		if strings.TrimSpace(path.Path) == "" || !filepath.IsAbs(path.Path) || filepath.Clean(path.Path) != path.Path || seenDiskPaths[path.Path] || strings.TrimSpace(path.Role) == "" || path.PeakBytes <= 0 {
			return errors.New("variant job disk paths must be unique canonical absolute paths with a role and positive peak estimate")
		}
		seenDiskPaths[path.Path] = true
	}
	artifactInAdmittedPath := false
	for _, path := range p.DiskPaths {
		relative, err := filepath.Rel(path.Path, p.ArtifactPath)
		if err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			artifactInAdmittedPath = true
			break
		}
	}
	if !artifactInAdmittedPath {
		return errors.New("variant artifact path must be inside one of the declared admitted disk paths")
	}
	if p.RAMPeakBytes <= 0 {
		return errors.New("variant job must declare a positive RAM peak estimate")
	}
	if p.VRAMPeakBytes < 0 {
		return errors.New("variant job VRAM peak cannot be negative")
	}
	if len(p.Runtimes) == 0 {
		return errors.New("variant job must pin at least one serving runtime")
	}
	seenRuntimeTargets := map[string]bool{}
	for _, runtime := range p.Runtimes {
		if strings.TrimSpace(runtime.Name) != runtime.Name || runtime.Name == "" || strings.TrimSpace(runtime.Revision) != runtime.Revision || !isImmutableRevision(runtime.Revision) || !validDigest(runtime.BinarySHA256) || strings.TrimSpace(runtime.Format) != runtime.Format || runtime.Format == "" || (runtime.ModelDigestKind != "artifact_sha256" && runtime.ModelDigestKind != "runtime_manifest_sha256") {
			return errors.New("variant job runtime targets require immutable revisions, executable digests, formats and model-digest semantics")
		}
		key := strings.Join([]string{runtime.Name, runtime.Revision, runtime.BinarySHA256, runtime.Format}, "\x00")
		if seenRuntimeTargets[key] {
			return errors.New("variant job contains duplicate runtime identity with ambiguous model-digest semantics")
		}
		seenRuntimeTargets[key] = true
		seenReceiptKinds := map[string]bool{}
		for _, kind := range runtime.RequiredRuntimeReceipts {
			if (kind != "build" && kind != "process") || seenReceiptKinds[kind] {
				return errors.New("runtime required receipt kinds must be unique build/process entries")
			}
			seenReceiptKinds[kind] = true
		}
	}
	if len(p.Steps) == 0 {
		return errors.New("variant job requires at least one immutable derivation step")
	}
	seen := map[string]bool{}
	pinnedInputs := map[string]bool{p.Dataset.ManifestSHA256: true}
	addArtifactInputs := func(artifact ArtifactPin) {
		for _, file := range artifact.Files {
			pinnedInputs[file.SHA256] = true
		}
		if digest, err := ArtifactDigest(artifact); err == nil {
			pinnedInputs[digest] = true
		}
	}
	addBundleInputs := func(bundle BundlePin) {
		for _, file := range bundle.Files {
			pinnedInputs[file.SHA256] = true
		}
		if digest, err := BundleDigest(bundle); err == nil {
			pinnedInputs[digest] = true
		}
	}
	addArtifactInputs(p.Base)
	addBundleInputs(p.Tokenizer)
	addBundleInputs(p.ChatTemplate)
	if p.Distillation != nil && p.Distillation.TeacherArtifact != nil {
		if err := validateArtifact("distillation teacher", *p.Distillation.TeacherArtifact); err != nil {
			return err
		}
		addArtifactInputs(*p.Distillation.TeacherArtifact)
	}
	distill := false
	adapterTrain := false
	for _, step := range p.Steps {
		if step.ID == "" || seen[step.ID] {
			return errors.New("variant job step IDs must be non-empty and unique")
		}
		if err := validateTool("step tool", step.Tool); err != nil {
			return err
		}
		switch step.Operation {
		case "quantize", "adapter_train", "adapter_merge", "export":
			if step.Operation == "adapter_train" {
				adapterTrain = true
			}
		case "distill":
			distill = true
		default:
			return fmt.Errorf("unsupported variant operation %q", step.Operation)
		}
		if !validDigest(step.ConfigSHA256) || step.OutputFormat == "" || len(step.InputSHA256) == 0 {
			return fmt.Errorf("step %q must pin config digest, input artifact digests and output format", step.ID)
		}
		for _, input := range step.InputSHA256 {
			if validDigest(input) {
				if !pinnedInputs[input] {
					return fmt.Errorf("step %q input digest is not bound to a pinned base, tokenizer, template, dataset, or teacher artifact", step.ID)
				}
				continue
			}
			if !strings.HasPrefix(input, "step:") || !seen[strings.TrimPrefix(input, "step:")] {
				return fmt.Errorf("step %q input must be a pinned artifact digest or an output from a preceding step", step.ID)
			}
		}
		seen[step.ID] = true
		if step.Seed < 0 {
			return fmt.Errorf("step %q seed cannot be negative", step.ID)
		}
		if step.Operation == "adapter_train" {
			if !isImmutableRevision(step.DataRevision) || !validDigest(step.DataManifestSHA256) || step.DataSplit != "train" {
				return fmt.Errorf("adapter training step %q must bind the exact train split and dataset revision", step.ID)
			}
			if step.DataRevision != p.Dataset.Revision || step.DataManifestSHA256 != p.Dataset.ManifestSHA256 || step.DataSplit != p.Dataset.Split {
				return fmt.Errorf("adapter training step %q dataset identity does not match the plan's pinned dataset and split", step.ID)
			}
		}
		if step.Operation == "quantize" {
			if step.Tool.Name != "llama-quantize" || !canonicalAbsRef(step.Tool.BinaryPath) || step.Tool.BinaryBytes <= 0 || step.Tool.SourceRepo != llamaCPPSourceRepo || step.Tool.BuildOptions != llamaCPPBuildOptions || !canonicalAbsRef(step.Tool.BuildReceiptRef) || !validDigest(step.Tool.BuildReceiptSHA) {
				return fmt.Errorf("quantize step %q must pin llama-quantize through its absolute binary path and digest-bound managed build receipt", step.ID)
			}
		}
	}
	if adapterTrain {
		if len(p.AdapterTargetModules) == 0 || p.AdapterRank <= 0 || !validDigest(p.BaseTargetShapesSHA) {
			return errors.New("adapter training requires exact target modules, positive rank, and base target-tensor-shape digest in its immutable plan")
		}
		moduleSet := map[string]bool{}
		for _, module := range p.AdapterTargetModules {
			module = strings.TrimSpace(module)
			if module == "" || moduleSet[module] {
				return errors.New("adapter target modules must be non-empty and unique")
			}
			moduleSet[module] = true
		}
	}
	if distill {
		if p.Distillation == nil || !validDigest(p.Distillation.TeacherAdvantageSHA) || p.Distillation.TeacherArtifact == nil || !canonicalAbsRef(p.Distillation.TeacherRightsRef) || !validDigest(p.Distillation.TeacherRightsSHA) || p.Distillation.DatasetRightsRef != p.Dataset.RightsRef || !validDigest(p.Distillation.HeldOutSuiteSHA) {
			return errors.New("distillation requires evidenced teacher advantage, dataset rights, and held-out evaluation")
		}
	}
	if !containsRuntimeFormat(p.Runtimes, p.Steps[len(p.Steps)-1].OutputFormat) {
		return errors.New("final variant step output format is not importable by any pinned runtime target")
	}
	return nil
}

func containsRuntimeFormat(runtimes []RuntimePin, format string) bool {
	for _, runtime := range runtimes {
		if runtime.Format == format {
			return true
		}
	}
	return false
}

// ValidatePairedPlans ensures Q4/Q5 or export arms differ only in their
// candidate derivation while sharing the exact role, base, tokenizer, template,
// dataset and held-out grader/cases.
func ValidatePairedPlans(plans []Plan) error {
	if len(plans) < 2 {
		return errors.New("paired variant comparison requires at least two arms")
	}
	first := plans[0]
	if err := first.Validate(); err != nil {
		return fmt.Errorf("first variant arm: %w", err)
	}
	baseDigest, _ := ArtifactDigest(first.Base)
	tokenizerDigest, _ := BundleDigest(first.Tokenizer)
	templateDigest, _ := BundleDigest(first.ChatTemplate)
	armIDs := map[string]bool{}
	for i, plan := range plans {
		if err := plan.Validate(); err != nil {
			return fmt.Errorf("variant arm %q: %w", plan.ArmID, err)
		}
		if plan.ExperimentID != first.ExperimentID || plan.Role != first.Role || plan.BaseModelID != first.BaseModelID || plan.BaseRuntimeModelID != first.BaseRuntimeModelID || plan.BaseRuntimeDigest != first.BaseRuntimeDigest || plan.BaseRuntimeArtifactSHA != first.BaseRuntimeArtifactSHA || plan.BaseRuntimeArtifactBytes != first.BaseRuntimeArtifactBytes || plan.BaseRuntimeBuildReceiptRef != first.BaseRuntimeBuildReceiptRef || plan.BaseRuntimeBuildReceiptSHA != first.BaseRuntimeBuildReceiptSHA || plan.BaseRuntimeImportReceiptRef != first.BaseRuntimeImportReceiptRef || plan.BaseRuntimeImportReceiptSHA != first.BaseRuntimeImportReceiptSHA || plan.BaseRuntimeIdentityRef != first.BaseRuntimeIdentityRef || plan.BaseRuntimeIdentitySHA != first.BaseRuntimeIdentitySHA || plan.Dataset != first.Dataset || plan.Evaluation != first.Evaluation || plan.BaseRightsRef != first.BaseRightsRef || plan.BaseRightsSHA != first.BaseRightsSHA || plan.RightsRef != first.RightsRef || plan.RightsRefSHA != first.RightsRefSHA || plan.Engine != first.Engine || !reflect.DeepEqual(plan.Runtimes, first.Runtimes) {
			return errors.New("paired variant arms do not share the same experiment, role, base runtime, dataset, evaluation, and rights facts")
		}
		base, _ := ArtifactDigest(plan.Base)
		tokenizer, _ := BundleDigest(plan.Tokenizer)
		template, _ := BundleDigest(plan.ChatTemplate)
		if base != baseDigest || tokenizer != tokenizerDigest || template != templateDigest || plan.Base.Source != first.Base.Source || plan.Base.Revision != first.Base.Revision || plan.Base.Format != first.Base.Format || plan.Base.Architecture != first.Base.Architecture || plan.Tokenizer.Source != first.Tokenizer.Source || plan.Tokenizer.Revision != first.Tokenizer.Revision || plan.ChatTemplate.Source != first.ChatTemplate.Source || plan.ChatTemplate.Revision != first.ChatTemplate.Revision {
			return errors.New("paired variant arms do not share the same base weights, tokenizer and chat template")
		}
		if armIDs[plan.ArmID] {
			return fmt.Errorf("paired variant arm ID %q is duplicated", plan.ArmID)
		}
		armIDs[plan.ArmID] = true
		if i > 0 && plan.JobID == first.JobID {
			return errors.New("paired variant arms must have distinct durable job IDs")
		}
		if i > 0 && (plan.VariantModelID == first.VariantModelID || plan.ArtifactPath == first.ArtifactPath) {
			return errors.New("paired variant arms must have distinct candidate model IDs and artifact paths")
		}
		if i > 0 {
			if err := validatePairedDerivation(first, plan); err != nil {
				return fmt.Errorf("variant arm %q: %w", plan.ArmID, err)
			}
		}
	}
	return nil
}

func validatePairedDerivation(first, other Plan) error {
	if len(first.Steps) != len(other.Steps) || len(first.Steps) == 0 || !reflect.DeepEqual(first.AdapterTargetModules, other.AdapterTargetModules) || first.AdapterRank != other.AdapterRank || first.BaseTargetShapesSHA != other.BaseTargetShapesSHA || !reflect.DeepEqual(first.Distillation, other.Distillation) {
		return errors.New("paired arms changed the adapter, distillation, or transform pipeline")
	}
	last := len(first.Steps) - 1
	if !reflect.DeepEqual(first.Steps[:last], other.Steps[:last]) {
		return errors.New("paired arms must share every derivation step before their final comparison step")
	}
	a, b := first.Steps[last], other.Steps[last]
	if a.Operation != b.Operation || (a.Operation != "quantize" && a.Operation != "export") || a.Tool != b.Tool || !reflect.DeepEqual(a.InputSHA256, b.InputSHA256) || a.Seed != b.Seed || a.DataRevision != b.DataRevision || a.DataManifestSHA256 != b.DataManifestSHA256 || a.DataSplit != b.DataSplit || (a.Operation == "quantize" && a.OutputFormat != b.OutputFormat) || a.ConfigSHA256 == b.ConfigSHA256 || a.VariantLabel == "" || b.VariantLabel == "" || a.VariantLabel == b.VariantLabel {
		return errors.New("paired arms must differ only in a final pinned quantize/export configuration and label")
	}
	return nil
}

func (p Plan) Digest() (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	canonical := p
	canonical.Base.Files = sortedFiles(p.Base.Files)
	canonical.Tokenizer.Files = sortedFiles(p.Tokenizer.Files)
	canonical.ChatTemplate.Files = sortedFiles(p.ChatTemplate.Files)
	canonical.DiskPaths = append([]DiskPath(nil), p.DiskPaths...)
	sort.Slice(canonical.DiskPaths, func(i, j int) bool {
		if canonical.DiskPaths[i].Path == canonical.DiskPaths[j].Path {
			return canonical.DiskPaths[i].Role < canonical.DiskPaths[j].Role
		}
		return canonical.DiskPaths[i].Path < canonical.DiskPaths[j].Path
	})
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("encode immutable variant plan: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func sortedFiles(files []FilePin) []FilePin {
	out := append([]FilePin(nil), files...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func validateArtifact(label string, a ArtifactPin) error {
	if a.Source == "" || !isImmutableRevision(a.Revision) || a.Format == "" || len(a.Files) == 0 {
		return fmt.Errorf("%s artifact must pin source, immutable revision, format and file digests", label)
	}
	return validateFiles(label, a.Files)
}

func validateBundle(label string, b BundlePin) error {
	if b.Source == "" || !isImmutableRevision(b.Revision) || len(b.Files) == 0 {
		return fmt.Errorf("%s bundle must pin source, immutable revision and file digests", label)
	}
	return validateFiles(label, b.Files)
}

func validateFiles(label string, files []FilePin) error {
	seen := map[string]bool{}
	for _, file := range files {
		cleanPath := slashpath.Clean(file.Path)
		unsafePath := strings.TrimSpace(file.Path) != file.Path || strings.Contains(file.Path, "\\") || slashpath.IsAbs(file.Path) || cleanPath != file.Path || cleanPath == ".." || strings.HasPrefix(cleanPath, "../")
		if file.Path == "" || unsafePath || seen[file.Path] || !validDigest(file.SHA256) || file.Bytes <= 0 {
			return fmt.Errorf("%s file pins need unique canonical relative paths, positive sizes and exact SHA-256 digests", label)
		}
		seen[file.Path] = true
	}
	return nil
}

func validateTool(label string, tool ToolPin) error {
	if strings.TrimSpace(tool.Name) != tool.Name || tool.Name == "" || strings.TrimSpace(tool.Revision) != tool.Revision || !isImmutableRevision(tool.Revision) || !validDigest(tool.BinarySHA256) {
		return fmt.Errorf("%s must have a pinned name, immutable revision and binary digest", label)
	}
	return nil
}

func validDigest(d string) bool { return digestPattern.MatchString(d) }

func canonicalAbsRef(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && filepath.IsAbs(value) && filepath.Clean(value) == value
}

func validModelID(value string) bool {
	if len(value) == 0 || len(value) > 128 || !modelIDPattern.MatchString(value) || strings.Contains(value, "\\") {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func validRuntimeDigest(d string) bool { return runtimeDigestPattern.MatchString(d) }

func isImmutableRevision(rev string) bool {
	return revisionPattern.MatchString(strings.TrimSpace(rev))
}

type State string

const (
	StatePlanned     State = "planned"
	StateAdmitted    State = "admitted"
	StateRunning     State = "running"
	StateInterrupted State = "interrupted"
	StateVerified    State = "verified"
	StatePublished   State = "published"
	StateEvaluated   State = "evaluated"
	StateQualified   State = "qualified"
	StateFailed      State = "failed"
	StateCancelled   State = "cancelled"
)

type Event struct {
	At            time.Time `json:"at"`
	From          State     `json:"from"`
	To            State     `json:"to"`
	Phase         string    `json:"phase"`
	Receipt       string    `json:"receipt,omitempty"`
	ReceiptSHA256 string    `json:"receipt_sha256,omitempty"`
}

type EvaluationResult struct {
	Role                       string             `json:"role"`
	SuiteID                    string             `json:"suite_id"`
	SuiteRevision              string             `json:"suite_revision"`
	CaseManifestSHA            string             `json:"case_manifest_sha256"`
	Split                      string             `json:"split"`
	GraderRevision             string             `json:"grader_revision"`
	BaseDigest                 string             `json:"base_digest"`
	BaseArtifactSHA            string             `json:"base_artifact_sha256"`
	BaseRuntimeReceiptRef      string             `json:"base_runtime_receipt_ref"`
	BaseRuntimeReceiptSHA      string             `json:"base_runtime_receipt_sha256"`
	CandidateDigest            string             `json:"candidate_digest"`
	CandidateArtifactSHA       string             `json:"candidate_artifact_sha256"`
	CandidateRuntimeReceiptRef string             `json:"candidate_runtime_receipt_ref"`
	CandidateRuntimeReceiptSHA string             `json:"candidate_runtime_receipt_sha256"`
	Decision                   string             `json:"decision"`
	Metrics                    map[string]float64 `json:"metrics"`
	ReceiptRef                 string             `json:"receipt_ref"`
	ReceiptSHA256              string             `json:"receipt_sha256"`
}

type Record struct {
	Schema       string              `json:"schema"`
	Plan         Plan                `json:"plan"`
	PlanSHA256   string              `json:"plan_sha256"`
	Version      uint64              `json:"version"`
	State        State               `json:"state"`
	LeaseID      string              `json:"lease_id,omitempty"`
	ProcessID    int                 `json:"process_id,omitempty"`
	ProcessStart string              `json:"process_start,omitempty"`
	Phase        string              `json:"phase,omitempty"`
	Completed    []StepResult        `json:"completed_steps,omitempty"`
	Publication  *PublicationReceipt `json:"publication,omitempty"`
	Evaluation   *EvaluationResult   `json:"evaluation,omitempty"`
	Events       []Event             `json:"events"`
	UpdatedAt    time.Time           `json:"updated_at"`
}

// PublicationReceipt keeps the imported source artifact identity distinct
// from the runtime's declared model digest semantics and retains import,
// build, process, and serving identity receipts needed for reconciliation.
type PublicationReceipt struct {
	SourceModelID                string    `json:"source_model_id"`
	SourceArtifactSHA256         string    `json:"source_artifact_sha256"`
	VariantModelID               string    `json:"variant_model_id"`
	ArtifactSHA256               string    `json:"artifact_sha256"`
	ArtifactBytes                int64     `json:"artifact_bytes"`
	ArtifactPath                 string    `json:"artifact_path"`
	ArtifactReceiptRef           string    `json:"artifact_receipt_ref"`
	ArtifactReceiptSHA           string    `json:"artifact_receipt_sha256"`
	ImportStatus                 string    `json:"import_status"`
	RuntimeName                  string    `json:"runtime_name"`
	RuntimeRevision              string    `json:"runtime_revision"`
	RuntimeBinarySHA256          string    `json:"runtime_binary_sha256"`
	RuntimeFormat                string    `json:"runtime_format"`
	RuntimeModelID               string    `json:"runtime_model_id"`
	RuntimeModelDigest           string    `json:"runtime_model_digest"`
	RuntimeIdentityRef           string    `json:"runtime_identity_receipt_ref"`
	RuntimeIdentitySHA           string    `json:"runtime_identity_receipt_sha256"`
	RuntimeModelImportReceiptRef string    `json:"runtime_model_import_receipt_ref"`
	RuntimeModelImportReceiptSHA string    `json:"runtime_model_import_receipt_sha256"`
	RuntimeModelReceiptRef       string    `json:"runtime_model_receipt_ref"`
	RuntimeModelReceiptSHA       string    `json:"runtime_model_receipt_sha256"`
	RuntimeReservationID         string    `json:"runtime_reservation_id"`
	RuntimeCapacityClaimID       string    `json:"runtime_capacity_claim_id"`
	RuntimeCapacityRequested     int64     `json:"runtime_capacity_requested_bytes"`
	RuntimeCapacityAdmitted      int64     `json:"runtime_capacity_admitted_bytes"`
	RuntimeCapacityLeaseExpires  time.Time `json:"runtime_capacity_lease_expires_at"`
	RuntimeBuildReceiptRef       string    `json:"runtime_build_receipt_ref,omitempty"`
	RuntimeBuildReceiptSHA       string    `json:"runtime_build_receipt_sha256,omitempty"`
	RuntimeProcessReceiptRef     string    `json:"runtime_process_receipt_ref,omitempty"`
	RuntimeProcessReceiptSHA     string    `json:"runtime_process_receipt_sha256,omitempty"`
	RightsRef                    string    `json:"rights_ref"`
	RightsRefSHA                 string    `json:"rights_ref_sha256"`
	DiskJobReceiptID             string    `json:"disk_job_receipt_id"`
	DiskJobStatus                string    `json:"disk_job_status"`
	ImportReceiptRef             string    `json:"import_receipt_ref"`
	ImportReceiptSHA256          string    `json:"import_receipt_sha256"`
}

type StepResult struct {
	StepID        string          `json:"step_id"`
	Output        ArtifactPin     `json:"output"`
	CompletedAt   time.Time       `json:"completed_at"`
	ReceiptRef    string          `json:"receipt_ref"`
	ReceiptSHA256 string          `json:"receipt_sha256"`
	Adapter       *AdapterBinding `json:"adapter_binding,omitempty"`
}

type AdapterBinding struct {
	BaseArtifactSHA       string   `json:"base_artifact_sha256"`
	Architecture          string   `json:"architecture"`
	TokenizerSHA          string   `json:"tokenizer_sha256"`
	ChatTemplateSHA       string   `json:"chat_template_sha256"`
	TargetModules         []string `json:"target_modules"`
	Rank                  int      `json:"rank"`
	TargetTensorShapesSHA string   `json:"target_tensor_shapes_sha256"`
	AdapterConfigSHA      string   `json:"adapter_config_sha256"`
}

func ValidateAdapterBinding(plan Plan, adapter AdapterBinding) error {
	baseDigest, err := ArtifactDigest(plan.Base)
	if err != nil {
		return fmt.Errorf("identify base artifact: %w", err)
	}
	tokenizerDigest, err := BundleDigest(plan.Tokenizer)
	if err != nil {
		return fmt.Errorf("identify tokenizer bundle: %w", err)
	}
	templateDigest, err := BundleDigest(plan.ChatTemplate)
	if err != nil {
		return fmt.Errorf("identify chat-template bundle: %w", err)
	}
	if adapter.BaseArtifactSHA != baseDigest || adapter.Architecture != plan.Base.Architecture || adapter.TokenizerSHA != tokenizerDigest || adapter.ChatTemplateSHA != templateDigest || adapter.Rank != plan.AdapterRank || adapter.TargetTensorShapesSHA != plan.BaseTargetShapesSHA || !validDigest(adapter.AdapterConfigSHA) {
		return errors.New("adapter base, architecture, tokenizer, template, or adapter-config identity does not match the pinned plan")
	}
	if !sameStringSet(adapter.TargetModules, plan.AdapterTargetModules) {
		return errors.New("adapter target modules do not match the pinned training recipe")
	}
	return nil
}

func validateAdapterOutput(plan Plan, output ArtifactPin, adapter AdapterBinding) error {
	if err := ValidateAdapterBinding(plan, adapter); err != nil {
		return err
	}
	for _, file := range output.Files {
		if filepath.Base(file.Path) == "adapter_config.json" && file.SHA256 == adapter.AdapterConfigSHA {
			return nil
		}
	}
	return errors.New("adapter compatibility receipt digest does not match the committed adapter_config.json output")
}

func BundleDigest(bundle BundlePin) (string, error) {
	return ArtifactDigest(ArtifactPin{Source: bundle.Source, Revision: bundle.Revision, Format: "bundle", Files: bundle.Files})
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	left, right := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(left)
	sort.Strings(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func NewRecord(plan Plan, now time.Time) (Record, error) {
	digest, err := plan.Digest()
	if err != nil {
		return Record{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return Record{
		Schema: ManifestSchema, Plan: plan, PlanSHA256: digest, Version: 1,
		State: StatePlanned, UpdatedAt: now.UTC(), Events: []Event{{At: now.UTC(), To: StatePlanned, Phase: "plan-validated"}},
	}, nil
}

func (r Record) Advance(next State, phase, receipt, receiptSHA256 string, now time.Time) (Record, error) {
	if strings.TrimSpace(phase) == "" {
		return r, errors.New("variant job state transition requires a named phase")
	}
	if (strings.TrimSpace(receipt) == "") != (receiptSHA256 == "") || (receipt != "" && !validDigest(receiptSHA256)) {
		return r, errors.New("variant job transition receipt reference and SHA-256 must be supplied together")
	}
	if next == StateAdmitted && strings.TrimSpace(receipt) == "" {
		return r, errors.New("variant job admission requires a digest-pinned capacity lease receipt")
	}
	if next == StateRunning && (strings.TrimSpace(r.LeaseID) == "" || r.ProcessID <= 0 || strings.TrimSpace(r.ProcessStart) == "") {
		return r, errors.New("variant job cannot run without its capacity lease and exact producer process identity")
	}
	if next == StateInterrupted && strings.TrimSpace(receipt) == "" {
		return r, errors.New("variant job interruption requires a digest-pinned producer-stop receipt")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !validTransition(r.State, next) && !(r.State == next && validSameStateEvent(r.State)) {
		return r, fmt.Errorf("invalid variant job transition %s -> %s", r.State, next)
	}
	if next == StateVerified && len(r.Completed) != len(r.Plan.Steps) {
		return r, errors.New("variant job cannot be verified before every planned transform output is committed")
	}
	if next == StatePublished && !validPublication(r.Publication) {
		return r, errors.New("variant job cannot be published without the managed import receipt, source digest and bytes, exact tag, manifest digest, and disk-job receipt")
	}
	if next == StateEvaluated && r.Evaluation == nil {
		return r, errors.New("variant job cannot be marked evaluated without a paired evaluation receipt")
	}
	if next == StateQualified && (r.Evaluation == nil || r.Evaluation.Decision != "pass") {
		return r, errors.New("variant job cannot qualify without a passing held-out evaluation")
	}
	r.Version++
	from := r.State
	r.State = next
	r.Phase = phase
	r.UpdatedAt = now.UTC()
	r.Events = append(r.Events, Event{At: now.UTC(), From: from, To: next, Phase: phase, Receipt: receipt, ReceiptSHA256: receiptSHA256})
	return r, nil
}

func (r Record) setPublished(receipt PublicationReceipt, now time.Time) (Record, error) {
	if r.State != StateVerified || !validPublication(&receipt) || !matchesRuntimePin(r.Plan.Runtimes, receipt) || len(r.Completed) != len(r.Plan.Steps) {
		return r, errors.New("publication requires verified output and the complete managed import receipt")
	}
	last := r.Completed[len(r.Completed)-1].Output
	actualArtifactDigest, err := ArtifactDigest(last)
	baseDigest, baseErr := ArtifactDigest(r.Plan.Base)
	lastResult := r.Completed[len(r.Completed)-1]
	if err != nil || baseErr != nil || actualArtifactDigest != strings.ToLower(receipt.ArtifactSHA256) || artifactBytes(last) != receipt.ArtifactBytes || receipt.SourceModelID != r.Plan.BaseModelID || receipt.SourceArtifactSHA256 != baseDigest || receipt.VariantModelID != r.Plan.VariantModelID || receipt.RuntimeModelID != r.Plan.VariantModelID || receipt.ArtifactPath != r.Plan.ArtifactPath || receipt.ArtifactReceiptRef != lastResult.ReceiptRef || receipt.ArtifactReceiptSHA != lastResult.ReceiptSHA256 || receipt.RightsRef != r.Plan.RightsRef || receipt.RightsRefSHA != r.Plan.RightsRefSHA || receipt.RuntimeModelImportReceiptRef != receipt.ImportReceiptRef || receipt.RuntimeModelImportReceiptSHA != receipt.ImportReceiptSHA256 || receipt.RuntimeCapacityLeaseExpires.IsZero() || !receipt.RuntimeCapacityLeaseExpires.After(now) || filepath.Base(receipt.ArtifactPath) != filepath.Base(last.Files[0].Path) {
		return r, errors.New("published runtime source digest does not match the final verified variant artifact")
	}
	receipt.ArtifactSHA256 = strings.ToLower(receipt.ArtifactSHA256)
	receipt.RuntimeModelDigest = strings.ToLower(receipt.RuntimeModelDigest)
	r.Publication = &receipt
	r.Version++
	if now.IsZero() {
		now = time.Now().UTC()
	}
	r.UpdatedAt = now.UTC()
	r.Phase = "runtime-published"
	r.Events = append(r.Events, Event{At: now.UTC(), From: StateVerified, To: StateVerified, Phase: r.Phase, Receipt: receipt.ImportReceiptRef, ReceiptSHA256: receipt.ImportReceiptSHA256})
	return r, nil
}

func validPublication(p *PublicationReceipt) bool {
	if p == nil || !validModelID(p.SourceModelID) || !validDigest(p.SourceArtifactSHA256) || !validModelID(p.VariantModelID) || !validDigest(p.ArtifactSHA256) || p.ArtifactBytes <= 0 || !canonicalAbsRef(p.ArtifactPath) || !canonicalAbsRef(p.ArtifactReceiptRef) || !validDigest(p.ArtifactReceiptSHA) || p.ImportStatus != "ready" || strings.TrimSpace(p.RuntimeName) == "" || !isImmutableRevision(p.RuntimeRevision) || !validDigest(p.RuntimeBinarySHA256) || strings.TrimSpace(p.RuntimeFormat) == "" || !validModelID(p.RuntimeModelID) || !validRuntimeDigest(p.RuntimeModelDigest) || !canonicalAbsRef(p.RuntimeIdentityRef) || !validDigest(p.RuntimeIdentitySHA) || !canonicalAbsRef(p.RuntimeModelImportReceiptRef) || !validDigest(p.RuntimeModelImportReceiptSHA) || !canonicalAbsRef(p.RuntimeModelReceiptRef) || !validDigest(p.RuntimeModelReceiptSHA) || strings.TrimSpace(p.RuntimeReservationID) == "" || strings.TrimSpace(p.RuntimeCapacityClaimID) == "" || p.RuntimeCapacityRequested <= 0 || p.RuntimeCapacityAdmitted < p.RuntimeCapacityRequested || p.RuntimeCapacityLeaseExpires.IsZero() || strings.TrimSpace(p.DiskJobReceiptID) == "" || p.DiskJobStatus != "completed" || !canonicalAbsRef(p.ImportReceiptRef) || !validDigest(p.ImportReceiptSHA256) || !canonicalAbsRef(p.RightsRef) || !validDigest(p.RightsRefSHA) {
		return false
	}
	return validOptionalReceipt(p.RuntimeBuildReceiptRef, p.RuntimeBuildReceiptSHA) && validOptionalReceipt(p.RuntimeProcessReceiptRef, p.RuntimeProcessReceiptSHA)
}

func validOptionalReceipt(ref, sha string) bool {
	return (strings.TrimSpace(ref) == "" && sha == "") || (canonicalAbsRef(ref) && validDigest(sha))
}

func matchesRuntimePin(pins []RuntimePin, publication PublicationReceipt) bool {
	for _, pin := range pins {
		if pin.Name == publication.RuntimeName && pin.Revision == publication.RuntimeRevision && pin.BinarySHA256 == publication.RuntimeBinarySHA256 && pin.Format == publication.RuntimeFormat {
			switch pin.ModelDigestKind {
			case "artifact_sha256":
				if publication.RuntimeModelDigest != publication.ArtifactSHA256 {
					return false
				}
			case "runtime_manifest_sha256":
			default:
				return false
			}
			for _, kind := range pin.RequiredRuntimeReceipts {
				switch kind {
				case "build":
					if !validOptionalReceipt(publication.RuntimeBuildReceiptRef, publication.RuntimeBuildReceiptSHA) || publication.RuntimeBuildReceiptRef == "" {
						return false
					}
				case "process":
					if !validOptionalReceipt(publication.RuntimeProcessReceiptRef, publication.RuntimeProcessReceiptSHA) || publication.RuntimeProcessReceiptRef == "" {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

func artifactBytes(a ArtifactPin) int64 {
	var total int64
	for _, file := range a.Files {
		if file.Bytes <= 0 || total > int64(^uint64(0)>>1)-file.Bytes {
			return -1
		}
		total += file.Bytes
	}
	return total
}

// ArtifactDigest returns the exact file digest for a single-file artifact, or
// a deterministic tree digest for a multi-file artifact.
func ArtifactDigest(artifact ArtifactPin) (string, error) {
	if err := validateFiles("artifact digest", artifact.Files); err != nil {
		return "", err
	}
	if len(artifact.Files) == 1 {
		return artifact.Files[0].SHA256, nil
	}
	files := sortedFiles(artifact.Files)
	h := sha256.New()
	for _, file := range files {
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%d\n", file.Path, file.SHA256, file.Bytes)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (r Record) SetEvaluation(result EvaluationResult, now time.Time) (Record, error) {
	if r.State != StatePublished {
		return r, errors.New("evaluation requires a published runtime artifact")
	}
	if err := validateEvaluation(r.Plan, derefPublication(r.Publication), result); err != nil {
		return r, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	r.Evaluation = &result
	r.Version++
	r.UpdatedAt = now.UTC()
	r.Phase = "paired-evaluation-recorded"
	r.Events = append(r.Events, Event{At: now.UTC(), From: StatePublished, To: StatePublished, Phase: r.Phase, Receipt: result.ReceiptRef, ReceiptSHA256: result.ReceiptSHA256})
	return r, nil
}

func derefPublication(publication *PublicationReceipt) PublicationReceipt {
	if publication == nil {
		return PublicationReceipt{}
	}
	return *publication
}

func validateEvaluation(plan Plan, publication PublicationReceipt, result EvaluationResult) error {
	pin := plan.Evaluation
	if result.Role != plan.Role || result.SuiteID != pin.SuiteID || result.SuiteRevision != pin.SuiteRevision || result.CaseManifestSHA != pin.CaseManifestSHA || result.Split != pin.Split || result.GraderRevision != pin.GraderRevision {
		return errors.New("evaluation result does not use the plan's frozen suite, split and grader")
	}
	if !validRuntimeDigest(result.BaseDigest) || !validDigest(result.BaseArtifactSHA) || strings.TrimSpace(result.BaseRuntimeReceiptRef) == "" || !validDigest(result.BaseRuntimeReceiptSHA) || !validRuntimeDigest(result.CandidateDigest) || !validDigest(result.CandidateArtifactSHA) || strings.TrimSpace(result.CandidateRuntimeReceiptRef) == "" || !validDigest(result.CandidateRuntimeReceiptSHA) || result.ReceiptRef == "" || !validDigest(result.ReceiptSHA256) {
		return errors.New("evaluation requires artifact/runtime digests, digest-pinned runtime identity receipts, and a digest-pinned result receipt")
	}
	if result.BaseDigest != plan.BaseRuntimeDigest || result.BaseArtifactSHA != plan.BaseRuntimeArtifactSHA || result.BaseRuntimeReceiptRef != plan.BaseRuntimeIdentityRef || result.BaseRuntimeReceiptSHA != plan.BaseRuntimeIdentitySHA || result.CandidateDigest != publication.RuntimeModelDigest || result.CandidateArtifactSHA != publication.ArtifactSHA256 || result.CandidateRuntimeReceiptRef != publication.RuntimeIdentityRef || result.CandidateRuntimeReceiptSHA != publication.RuntimeIdentitySHA {
		return errors.New("evaluation runtime digests do not match the pinned base and published candidate")
	}
	if result.Decision != "pass" && result.Decision != "fail" && result.Decision != "inconclusive" {
		return errors.New("evaluation decision must be pass, fail or inconclusive")
	}
	if len(result.Metrics) == 0 {
		return errors.New("evaluation result must record at least one measured metric")
	}
	for name, value := range result.Metrics {
		if strings.TrimSpace(name) == "" || math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("evaluation metrics require names and finite values")
		}
	}
	return nil
}

func (r Record) CompleteStep(stepID string, output ArtifactPin, receiptRef, receiptSHA256 string, now time.Time) (Record, error) {
	return r.completeStep(stepID, output, nil, receiptRef, receiptSHA256, now)
}

func (r Record) CompleteAdapterStep(stepID string, output ArtifactPin, adapter AdapterBinding, receiptRef, receiptSHA256 string, now time.Time) (Record, error) {
	return r.completeStep(stepID, output, &adapter, receiptRef, receiptSHA256, now)
}

func (r Record) completeStep(stepID string, output ArtifactPin, adapter *AdapterBinding, receiptRef, receiptSHA256 string, now time.Time) (Record, error) {
	if r.State != StateRunning {
		return r, errors.New("variant step output can only be committed while the job is running")
	}
	if len(r.Completed) >= len(r.Plan.Steps) {
		return r, errors.New("all planned variant steps are already complete")
	}
	step := r.Plan.Steps[len(r.Completed)]
	if step.ID != stepID {
		return r, fmt.Errorf("variant step %q cannot complete before planned step %q", stepID, step.ID)
	}
	if err := validateArtifact("step output", output); err != nil {
		return r, err
	}
	if output.Format != step.OutputFormat {
		return r, fmt.Errorf("variant step %q output format %q does not match planned %q", stepID, output.Format, step.OutputFormat)
	}
	if !canonicalAbsRef(receiptRef) || !validDigest(receiptSHA256) {
		return r, errors.New("variant step completion requires an absolute retained receipt path and exact SHA-256")
	}
	if step.Operation == "adapter_train" {
		if adapter == nil {
			return r, errors.New("adapter training output requires an explicit base/tokenizer/template compatibility receipt")
		}
		if err := validateAdapterOutput(r.Plan, output, *adapter); err != nil {
			return r, err
		}
	} else if adapter != nil {
		return r, errors.New("adapter compatibility receipt supplied for a non-training step")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	r.Completed = append(r.Completed, StepResult{StepID: stepID, Output: output, CompletedAt: now.UTC(), ReceiptRef: receiptRef, ReceiptSHA256: receiptSHA256, Adapter: adapter})
	r.Version++
	r.Phase = "step:" + stepID
	r.UpdatedAt = now.UTC()
	r.Events = append(r.Events, Event{At: now.UTC(), From: StateRunning, To: StateRunning, Phase: r.Phase, Receipt: receiptRef, ReceiptSHA256: receiptSHA256})
	return r, nil
}

func validTransition(from, to State) bool {
	allowed := map[State][]State{
		StatePlanned:     {StateAdmitted, StateCancelled, StateFailed},
		StateAdmitted:    {StateRunning, StateCancelled, StateFailed},
		StateRunning:     {StateRunning, StateInterrupted, StateVerified, StateCancelled, StateFailed},
		StateInterrupted: {StateAdmitted, StateRunning, StateFailed, StateCancelled},
		StateVerified:    {StatePublished, StateFailed},
		StatePublished:   {StateEvaluated, StateFailed},
		StateEvaluated:   {StateQualified, StateFailed},
	}
	for _, candidate := range allowed[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

type RecoveryAction string

const (
	RecoveryStart           RecoveryAction = "start"
	RecoveryLeaveRunning    RecoveryAction = "leave-running"
	RecoveryReattachLease   RecoveryAction = "reattach-lease"
	RecoveryReserveLease    RecoveryAction = "reserve-new-lease"
	RecoveryReconcile       RecoveryAction = "reconcile-published-state"
	RecoveryTerminal        RecoveryAction = "terminal"
	RecoveryRefusePlanDrift RecoveryAction = "refuse-plan-drift"
)

func DecideRecovery(record Record, candidate Plan, priorProducerAlive bool) RecoveryAction {
	digest, err := candidate.Digest()
	if err != nil || digest != record.PlanSHA256 {
		return RecoveryRefusePlanDrift
	}
	switch record.State {
	case StateQualified, StateFailed, StateCancelled:
		return RecoveryTerminal
	case StatePlanned:
		return RecoveryStart
	case StateRunning:
		if priorProducerAlive {
			return RecoveryLeaveRunning
		}
		if record.LeaseID != "" {
			return RecoveryReattachLease
		}
		return RecoveryReserveLease
	case StateInterrupted:
		if priorProducerAlive {
			return RecoveryLeaveRunning
		}
		if record.LeaseID != "" {
			return RecoveryReattachLease
		}
		return RecoveryReserveLease
	case StateVerified, StatePublished, StateEvaluated:
		if priorProducerAlive {
			return RecoveryLeaveRunning
		}
		return RecoveryReconcile
	default:
		return RecoveryTerminal
	}
}

type Reference struct {
	Owner string `json:"owner"`
	Kind  string `json:"kind"`
	ID    string `json:"id"`
}

type ArtifactRetention struct {
	SourceArtifact          bool        `json:"source_artifact"`
	ReferenceSnapshotSHA256 string      `json:"reference_snapshot_sha256"`
	References              []Reference `json:"references"`
	RollbackUntil           time.Time   `json:"rollback_until,omitempty"`
}

func MayDeleteArtifact(retention ArtifactRetention, now time.Time) bool {
	if retention.SourceArtifact || !validDigest(retention.ReferenceSnapshotSHA256) || len(retention.References) > 0 || retention.RollbackUntil.IsZero() {
		return false
	}
	return !now.Before(retention.RollbackUntil)
}
