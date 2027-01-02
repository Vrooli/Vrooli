// Package serving turns a promoted variant projection into an owner-specific
// serving policy change.
//
// The first adapter is llama.cpp's model policy. It verifies the artifact,
// preserves unknown policy fields, writes a candidate policy, and applies it
// only with an exact before-digest compare-and-swap plus a private backup. The
// same plan restores that backup.
//
// This package never routes traffic. A serving owner still restarts or reloads
// its runtime and validates readiness through its own path.
package serving

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
)

const Schema = "model-variant-serving-plan/v1"

const (
	// TargetLlamaCPP plans a llama.cpp model-policy change.
	TargetLlamaCPP = "llama-cpp"
	// TargetOllama plans an Ollama model-policy change.
	TargetOllama = "ollama"
	// TargetAIGateway plans a candidate addition to the AI Gateway role catalog.
	TargetAIGateway = "ai-gateway"
)

var (
	digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	safeID        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	ollamaTag     = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(?::[a-z0-9][a-z0-9._-]{0,127})?$`)
)

// Projection is the digest-pinned handoff the variant catalog writes.
type Projection struct {
	Schema         string                        `json:"schema"`
	Role           string                        `json:"role"`
	VariantID      string                        `json:"variant_id"`
	JobID          string                        `json:"job_id"`
	PlanSHA256     string                        `json:"plan_sha256"`
	Artifact       modelvariant.ArtifactPin      `json:"artifact"`
	ArtifactKind   string                        `json:"artifact_kind,omitempty"`
	RuntimeTargets []modelvariant.RuntimePin     `json:"runtime_targets"`
	Evaluation     modelvariant.EvaluationResult `json:"evaluation"`
	PromotionRef   string                        `json:"promotion_receipt_ref,omitempty"`
	Note           string                        `json:"note,omitempty"`
}

// Plan is the durable serving change and its rollback evidence. Fields below
// ResidentBytes are target-specific and omitted when they do not apply.
type Plan struct {
	Schema          string `json:"schema"`
	Target          string `json:"target"`
	Role            string `json:"role"`
	VariantID       string `json:"variant_id"`
	ModelID         string `json:"model_id,omitempty"`
	PolicyPath      string `json:"policy_path"`
	CandidatePath   string `json:"candidate_path"`
	BackupPath      string `json:"backup_path"`
	BeforeSHA256    string `json:"before_sha256"`
	CandidateSHA256 string `json:"candidate_sha256"`
	ArtifactPath    string `json:"artifact_path,omitempty"`
	ArtifactSHA256  string `json:"artifact_sha256,omitempty"`
	ArtifactBytes   int64  `json:"artifact_bytes,omitempty"`
	ResidentBytes   int64  `json:"resident_bytes,omitempty"`
	// Ollama fields.
	ModelDigest     string   `json:"model_digest,omitempty"`
	ModelDigestKind string   `json:"model_digest_kind,omitempty"`
	ModelSource     string   `json:"model_source,omitempty"`
	ModelObservedAt string   `json:"model_observed_at,omitempty"`
	ArtifactID      string   `json:"artifact_id,omitempty"`
	RightsRevision  string   `json:"rights_revision,omitempty"`
	RightsRef       string   `json:"rights_ref,omitempty"`
	RightsSHA256    string   `json:"rights_sha256,omitempty"`
	License         string   `json:"license,omitempty"`
	Classification  string   `json:"classification,omitempty"`
	EvidenceURL     string   `json:"evidence_url,omitempty"`
	Obligations     []string `json:"obligations,omitempty"`
	BaseModelID     string   `json:"base_model_id,omitempty"`
	// AI Gateway fields.
	Provider      string    `json:"provider,omitempty"`
	ResourceRole  string    `json:"resource_role,omitempty"`
	ResourceModel string    `json:"resource_model,omitempty"`
	Position      int       `json:"position,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	Warnings      []string  `json:"warnings,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	// Companions are owner files that must change with the primary policy.
	// They are applied and rolled back as one unit.
	Companions []Companion `json:"companions,omitempty"`
}

// ApplyReceipt records one compare-and-swap application.
type ApplyReceipt struct {
	Schema     string             `json:"schema"`
	PolicyPath string             `json:"policy_path"`
	BackupPath string             `json:"backup_path"`
	BeforeSHA  string             `json:"before_sha256"`
	AfterSHA   string             `json:"after_sha256"`
	Companions []CompanionReceipt `json:"companions,omitempty"`
	AppliedAt  time.Time          `json:"applied_at"`
}

// RollbackReceipt records one restore.
type RollbackReceipt struct {
	Schema       string             `json:"schema"`
	PolicyPath   string             `json:"policy_path"`
	BackupPath   string             `json:"backup_path"`
	RestoredSHA  string             `json:"restored_sha256"`
	Companions   []CompanionReceipt `json:"companions,omitempty"`
	RolledBackAt time.Time          `json:"rolled_back_at"`
}

// LlamaOptions controls llama.cpp policy planning.
type LlamaOptions struct {
	Role          string
	ModelID       string
	OutputDir     string
	ResidentBytes int64
	ContextTokens int
	Slots         int
	CreateRole    bool
	Now           func() time.Time
}

// ValidateProjection checks the handoff before any policy is touched.
func ValidateProjection(projection Projection) error {
	if strings.TrimSpace(projection.Role) == "" || strings.TrimSpace(projection.VariantID) == "" {
		return errors.New("serving projection needs a role and variant id")
	}
	switch strings.ToLower(strings.TrimSpace(projection.ArtifactKind)) {
	case "", "model", "adapter":
	default:
		return fmt.Errorf("serving projection artifact kind %q must be model or adapter", projection.ArtifactKind)
	}
	if !digestPattern.MatchString(projection.PlanSHA256) {
		return errors.New("serving projection plan digest must be 64 lowercase hex characters")
	}
	if err := modelvariant.ValidateArtifactPin(projection.Artifact); err != nil {
		return fmt.Errorf("serving projection artifact: %w", err)
	}
	if err := modelvariant.ValidateEvaluation(projection.Evaluation); err != nil {
		return fmt.Errorf("serving projection evaluation: %w", err)
	}
	return nil
}

// PlanLlamaCPP builds a candidate llama.cpp policy and its rollback facts.
func PlanLlamaCPP(policyPath string, projection Projection, opts LlamaOptions) (Plan, error) {
	if err := ValidateProjection(projection); err != nil {
		return Plan{}, err
	}
	if err := refuseAdapterProjection(projection, adaptercatalog.TargetLlamaCPP); err != nil {
		return Plan{}, err
	}
	policyPath = filepath.Clean(policyPath)
	if !filepath.IsAbs(policyPath) {
		return Plan{}, errors.New("policy path must be absolute")
	}
	policyBytes, err := readBounded(policyPath)
	if err != nil {
		return Plan{}, err
	}
	before := sha256Hex(policyBytes)
	var document map[string]any
	if err := json.Unmarshal(policyBytes, &document); err != nil {
		return Plan{}, fmt.Errorf("decode llama.cpp policy: %w", err)
	}
	roles, ok := document["roles"].(map[string]any)
	if !ok || len(roles) == 0 {
		return Plan{}, errors.New("llama.cpp policy has no roles object")
	}
	role := strings.TrimSpace(opts.Role)
	if role != "" && role != projection.Role {
		return Plan{}, fmt.Errorf("plan role %q does not match projection role %q", role, projection.Role)
	}
	if role == "" {
		role = strings.TrimSpace(projection.Role)
	}
	roleEntry := map[string]any{}
	if raw, exists := roles[role]; exists {
		entry, ok := raw.(map[string]any)
		if !ok {
			return Plan{}, fmt.Errorf("policy role %q is not an object", role)
		}
		roleEntry = entry
	} else if !opts.CreateRole {
		return Plan{}, fmt.Errorf("policy has no role %q; pass --create-role to add it", role)
	}
	models, ok := document["models"].(map[string]any)
	if !ok {
		models = map[string]any{}
		document["models"] = models
	}
	artifact, err := ggufArtifact(projection.Artifact)
	if err != nil {
		return Plan{}, err
	}
	modelID := strings.TrimSpace(opts.ModelID)
	if modelID == "" {
		modelID = safeName(projection.VariantID)
	}
	if !safeID.MatchString(modelID) {
		return Plan{}, fmt.Errorf("model id %q is invalid", modelID)
	}
	modelEntry := map[string]any{}
	if raw, exists := models[modelID]; exists {
		entry, ok := raw.(map[string]any)
		if !ok {
			return Plan{}, fmt.Errorf("policy model %q is not an object", modelID)
		}
		modelEntry = entry
	}
	resident := opts.ResidentBytes
	if resident <= 0 {
		resident = artifact.Bytes
	}
	contextTokens := opts.ContextTokens
	if contextTokens <= 0 {
		contextTokens = 4096
	}
	slots := opts.Slots
	if slots <= 0 {
		slots = 1
	}
	rightsSource := projection.Artifact.Rights.EvidenceURL
	if strings.TrimSpace(rightsSource) == "" {
		rightsSource = projection.Artifact.Source
	}
	modelEntry["resident_bytes"] = resident
	modelEntry["role"] = role
	modelEntry["model_id"] = modelID
	modelEntry["artifact_sha256"] = artifact.SHA256
	modelEntry["bytes"] = artifact.Bytes
	modelEntry["context_tokens"] = contextTokens
	modelEntry["slots"] = slots
	modelEntry["license"] = projection.Artifact.Rights.License
	modelEntry["rights_source"] = rightsSource
	modelEntry["license_affects_ranking"] = false
	models[modelID] = modelEntry
	roleEntry["model"] = modelID
	roles[role] = roleEntry
	candidate, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return Plan{}, err
	}
	candidate = append(candidate, '\n')
	candidateSHA := sha256Hex(candidate)
	outputDir := strings.TrimSpace(opts.OutputDir)
	if outputDir == "" {
		outputDir = filepath.Dir(policyPath)
	}
	outputDir = filepath.Clean(outputDir)
	if !filepath.IsAbs(outputDir) {
		return Plan{}, errors.New("serving output directory must be absolute")
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return Plan{}, err
	}
	name := safeName(role)
	candidatePath := filepath.Join(outputDir, name+"-policy.candidate.json")
	backupPath := filepath.Join(outputDir, name+"-policy.backup-"+before[:12]+".json")
	if err := writeAtomic(candidatePath, candidate); err != nil {
		return Plan{}, err
	}
	now := time.Now().UTC()
	if opts.Now != nil {
		now = opts.Now().UTC()
	}
	warnings := []string{
		"Applying this policy does not restart or reload llama.cpp and does not route traffic; the serving owner must verify readiness.",
	}
	if opts.ResidentBytes <= 0 {
		warnings = append(warnings, "resident_bytes defaults to the artifact size; pass --resident-bytes with a measured runtime footprint when known.")
	}
	return Plan{
		Schema: Schema, Target: TargetLlamaCPP, Role: role, VariantID: projection.VariantID, ModelID: modelID,
		PolicyPath: policyPath, CandidatePath: candidatePath, BackupPath: backupPath,
		BeforeSHA256: before, CandidateSHA256: candidateSHA,
		ArtifactPath: artifact.Path, ArtifactSHA256: artifact.SHA256, ArtifactBytes: artifact.Bytes,
		ResidentBytes: resident, Warnings: warnings, CreatedAt: now,
	}, nil
}

// Apply installs the candidate policy with an exact before-digest guard. When
// the plan carries companions, they are applied first and restored if the
// primary policy cannot be installed, so the owner files never disagree.
func Apply(plan Plan, now time.Time) (ApplyReceipt, error) {
	if err := validatePlan(plan); err != nil {
		return ApplyReceipt{}, err
	}
	current, err := readBounded(plan.PolicyPath)
	if err != nil {
		return ApplyReceipt{}, err
	}
	if got := sha256Hex(current); got != plan.BeforeSHA256 {
		return ApplyReceipt{}, fmt.Errorf("policy changed since the plan was written (got %s, expected %s)", got, plan.BeforeSHA256)
	}
	candidate, err := readBounded(plan.CandidatePath)
	if err != nil {
		return ApplyReceipt{}, err
	}
	if got := sha256Hex(candidate); got != plan.CandidateSHA256 {
		return ApplyReceipt{}, fmt.Errorf("candidate policy digest mismatch (got %s)", got)
	}
	if err := validateCandidatePolicy(plan, candidate); err != nil {
		return ApplyReceipt{}, err
	}
	if err := writeAtomic(plan.BackupPath, current); err != nil {
		return ApplyReceipt{}, err
	}
	receipts := make([]CompanionReceipt, 0, len(plan.Companions))
	applied := make([]Companion, 0, len(plan.Companions))
	for _, companion := range plan.Companions {
		receipt, companionErr := applyCompanion(companion)
		if companionErr != nil {
			restoreCompanions(applied)
			return ApplyReceipt{}, companionErr
		}
		receipts = append(receipts, receipt)
		applied = append(applied, companion)
	}
	if err := writeAtomic(plan.PolicyPath, candidate); err != nil {
		// Best effort: put the original back if the rename partially failed.
		restoreCompanions(applied)
		_ = writeAtomic(plan.PolicyPath, current)
		return ApplyReceipt{}, err
	}
	installed, err := readBounded(plan.PolicyPath)
	if err != nil || sha256Hex(installed) != plan.CandidateSHA256 {
		restoreCompanions(applied)
		_ = writeAtomic(plan.PolicyPath, current)
		return ApplyReceipt{}, errors.New("installed policy digest did not match the candidate; original restored")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return ApplyReceipt{
		Schema: "model-variant-serving-apply/v1", PolicyPath: plan.PolicyPath, BackupPath: plan.BackupPath,
		BeforeSHA: plan.BeforeSHA256, AfterSHA: plan.CandidateSHA256, Companions: receipts, AppliedAt: now.UTC(),
	}, nil
}

func restoreCompanions(companions []Companion) {
	for index := len(companions) - 1; index >= 0; index-- {
		_, _ = restoreCompanion(companions[index])
	}
}

// Rollback restores the exact pre-plan policy bytes and every companion.
func Rollback(plan Plan, now time.Time) (RollbackReceipt, error) {
	if err := validatePlan(plan); err != nil {
		return RollbackReceipt{}, err
	}
	current, err := readBounded(plan.PolicyPath)
	if err != nil {
		return RollbackReceipt{}, err
	}
	currentSHA := sha256Hex(current)
	policyApplied := currentSHA == plan.CandidateSHA256
	if !policyApplied && currentSHA != plan.BeforeSHA256 {
		return RollbackReceipt{}, fmt.Errorf("policy is neither the planned candidate nor the original (got %s)", currentSHA)
	}
	receipts := make([]CompanionReceipt, 0, len(plan.Companions))
	for index := len(plan.Companions) - 1; index >= 0; index-- {
		receipt, companionErr := restoreCompanion(plan.Companions[index])
		if companionErr != nil {
			return RollbackReceipt{}, companionErr
		}
		receipts = append(receipts, receipt)
	}
	if policyApplied {
		backup, err := readBounded(plan.BackupPath)
		if err != nil {
			return RollbackReceipt{}, fmt.Errorf("read policy backup: %w", err)
		}
		if got := sha256Hex(backup); got != plan.BeforeSHA256 {
			return RollbackReceipt{}, fmt.Errorf("backup digest mismatch (got %s)", got)
		}
		if err := writeAtomic(plan.PolicyPath, backup); err != nil {
			return RollbackReceipt{}, err
		}
		restored, err := readBounded(plan.PolicyPath)
		if err != nil || sha256Hex(restored) != plan.BeforeSHA256 {
			return RollbackReceipt{}, errors.New("restored policy digest did not match the backup")
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return RollbackReceipt{
		Schema: "model-variant-serving-rollback/v1", PolicyPath: plan.PolicyPath, BackupPath: plan.BackupPath,
		RestoredSHA: plan.BeforeSHA256, Companions: receipts, RolledBackAt: now.UTC(),
	}, nil
}

func validatePlan(plan Plan) error {
	if plan.Schema != Schema {
		return errors.New("serving plan schema is unsupported")
	}
	switch plan.Target {
	case TargetLlamaCPP, TargetOllama:
		if strings.TrimSpace(plan.Role) == "" || strings.TrimSpace(plan.ModelID) == "" {
			return errors.New("serving plan needs a role and model id")
		}
	case TargetAIGateway:
		if strings.TrimSpace(plan.Role) == "" || strings.TrimSpace(plan.Provider) == "" || strings.TrimSpace(plan.ResourceRole) == "" {
			return errors.New("gateway serving plan needs a gateway role, provider, and resource role")
		}
	default:
		return fmt.Errorf("serving target %q is unsupported", plan.Target)
	}
	if !digestPattern.MatchString(plan.BeforeSHA256) || !digestPattern.MatchString(plan.CandidateSHA256) {
		return errors.New("serving plan digests are incomplete")
	}
	if plan.Target == TargetOllama {
		if !digestPattern.MatchString(plan.ModelDigest) || plan.ModelDigestKind != "ollama_model_contents" || plan.ModelSource == "" || plan.ModelObservedAt == "" {
			return errors.New("ollama serving plan needs the exact inventory digest, digest kind, source, and observed date")
		}
		if plan.ArtifactID == "" || plan.RightsRevision == "" || plan.License == "" || plan.Classification == "" {
			return errors.New("ollama serving plan needs artifact identity, rights revision, license, and classification")
		}
	}
	for _, path := range []string{plan.PolicyPath, plan.CandidatePath, plan.BackupPath} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return errors.New("serving plan paths must be canonical absolute paths")
		}
	}
	seen := map[string]bool{}
	for _, companion := range plan.Companions {
		if err := companion.validate(); err != nil {
			return fmt.Errorf("serving companion: %w", err)
		}
		if companion.Path == plan.PolicyPath {
			return errors.New("a serving companion cannot be the primary policy path")
		}
		if seen[companion.Path] {
			return fmt.Errorf("serving companion path %s is duplicated", companion.Path)
		}
		seen[companion.Path] = true
	}
	return nil
}

func validateCandidatePolicy(plan Plan, body []byte) error {
	var document map[string]any
	if err := json.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("candidate policy is not valid JSON: %w", err)
	}
	switch plan.Target {
	case TargetLlamaCPP:
		return validateLlamaCandidate(plan, document)
	case TargetOllama:
		return validateOllamaCandidate(plan, document)
	case TargetAIGateway:
		return validateGatewayCandidate(plan, document)
	default:
		return fmt.Errorf("serving target %q is unsupported", plan.Target)
	}
}

func validateLlamaCandidate(plan Plan, document map[string]any) error {
	roles, ok := document["roles"].(map[string]any)
	if !ok {
		return errors.New("candidate policy has no roles object")
	}
	role, ok := roles[plan.Role].(map[string]any)
	if !ok || fmt.Sprint(role["model"]) != plan.ModelID {
		return errors.New("candidate policy does not bind the planned role to the planned model")
	}
	models, ok := document["models"].(map[string]any)
	if !ok {
		return errors.New("candidate policy has no models object")
	}
	model, ok := models[plan.ModelID].(map[string]any)
	if !ok || fmt.Sprint(model["artifact_sha256"]) != plan.ArtifactSHA256 {
		return errors.New("candidate policy does not bind the planned model to the planned artifact")
	}
	return nil
}

func validateOllamaCandidate(plan Plan, document map[string]any) error {
	roles, ok := document["roles"].(map[string]any)
	if !ok {
		return errors.New("candidate policy has no roles object")
	}
	role, ok := roles[plan.Role].(map[string]any)
	if !ok || fmt.Sprint(role["model"]) != plan.ModelID {
		return errors.New("candidate policy does not point the planned role at the planned Ollama model")
	}
	models, ok := document["models"].(map[string]any)
	if !ok {
		return errors.New("candidate policy has no models object")
	}
	model, ok := models[plan.ModelID].(map[string]any)
	if !ok {
		return errors.New("candidate policy has no planned Ollama model entry")
	}
	rights, ok := model["rights"].(map[string]any)
	if !ok || fmt.Sprint(rights["artifact_id"]) != plan.ArtifactID || fmt.Sprint(rights["revision"]) != plan.RightsRevision ||
		fmt.Sprint(rights["sha256"]) != plan.ModelDigest || fmt.Sprint(rights["license_id"]) != plan.License ||
		fmt.Sprint(rights["classification"]) != plan.Classification {
		return errors.New("candidate policy does not bind the planned rights to the planned model")
	}
	identity, ok := model["runtime_identity"].(map[string]any)
	if !ok {
		return errors.New("candidate policy is missing the Ollama runtime identity")
	}
	if fmt.Sprint(identity["provider"]) != "ollama" || fmt.Sprint(identity["model"]) != plan.ModelID ||
		fmt.Sprint(identity["digest"]) != plan.ModelDigest || fmt.Sprint(identity["digest_kind"]) != plan.ModelDigestKind ||
		fmt.Sprint(identity["artifact_id"]) != plan.ArtifactID || fmt.Sprint(identity["artifact_revision"]) != plan.RightsRevision {
		return errors.New("candidate policy runtime identity does not match the plan")
	}
	for _, field := range []string{"family", "capabilities", "modalities"} {
		if _, ok := model[field]; !ok {
			return fmt.Errorf("candidate policy model is missing %s", field)
		}
	}
	return nil
}

func validateGatewayCandidate(plan Plan, document map[string]any) error {
	roles, ok := document["roles"].(map[string]any)
	if !ok {
		return errors.New("gateway catalog has no roles object")
	}
	role, ok := roles[plan.Role].(map[string]any)
	if !ok {
		return errors.New("gateway catalog has no planned role")
	}
	candidates, ok := role["candidates"].([]any)
	if !ok {
		return errors.New("gateway role has no candidates array")
	}
	for _, raw := range candidates {
		candidate, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if fmt.Sprint(candidate["provider"]) == plan.Provider && fmt.Sprint(candidate["resource_role"]) == plan.ResourceRole {
			if plan.Reason != "" && fmt.Sprint(candidate["reason"]) != plan.Reason {
				return errors.New("gateway candidate exists with a different reason")
			}
			return nil
		}
	}
	return errors.New("gateway candidate is missing after the planned change")
}

type artifactFile struct {
	Path   string
	SHA256 string
	Bytes  int64
}

func ggufArtifact(artifact modelvariant.ArtifactPin) (artifactFile, error) {
	candidates := make([]modelvariant.FilePin, 0, len(artifact.Files))
	for _, file := range artifact.Files {
		if strings.EqualFold(filepath.Ext(file.Path), ".gguf") {
			candidates = append(candidates, file)
		}
	}
	if len(candidates) == 0 && len(artifact.Files) == 1 && strings.EqualFold(artifact.Format, "gguf") {
		candidates = append(candidates, artifact.Files[0])
	}
	if len(candidates) != 1 {
		return artifactFile{}, errors.New("llama.cpp serving requires exactly one GGUF artifact file")
	}
	pin := candidates[0]
	info, err := os.Lstat(pin.Path)
	if err != nil {
		return artifactFile{}, fmt.Errorf("inspect GGUF artifact: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return artifactFile{}, errors.New("GGUF artifact must be a regular non-symlink file")
	}
	if info.Size() != pin.Bytes {
		return artifactFile{}, fmt.Errorf("GGUF artifact is %d bytes, expected %d", info.Size(), pin.Bytes)
	}
	file, err := os.Open(pin.Path)
	if err != nil {
		return artifactFile{}, err
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		_ = file.Close()
		return artifactFile{}, err
	}
	if err := file.Close(); err != nil {
		return artifactFile{}, err
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != pin.SHA256 {
		return artifactFile{}, fmt.Errorf("GGUF artifact digest mismatch (got %s)", got)
	}
	return artifactFile{Path: pin.Path, SHA256: pin.SHA256, Bytes: pin.Bytes}, nil
}

func readBounded(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s must be a regular non-symlink file", path)
	}
	if info.Size() > 32<<20 {
		return nil, fmt.Errorf("%s exceeds the 32 MiB policy cap", path)
	}
	return os.ReadFile(path)
}

func writeAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(dir, ".serving-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func safeName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "variant"
	}
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	return builder.String()
}
