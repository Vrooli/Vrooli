package serving

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
)

// OllamaModel is the owner-reported inventory identity of one installed tag.
type OllamaModel struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// OllamaInventory resolves a tag from the Ollama owner's live inventory. A
// candidate that is not installed cannot be planned, because applying a policy
// that points at a missing model would make local inference refuse.
type OllamaInventory interface {
	LookupModel(context.Context, string) (OllamaModel, error)
}

// OllamaOptions controls an Ollama policy plan.
type OllamaOptions struct {
	Role string
	// ModelID is the exact installed Ollama tag, for example
	// "model-forge/code-local:lora-7".
	ModelID   string
	OutputDir string
	// BaseModel is the model entry cloned when the role is new or its current
	// model has no entry. It must already exist in the policy.
	BaseModel string

	ContextTokens        int
	Family               string
	DiskGB               float64
	RAMGB                float64
	VRAMGB               float64
	Preference           int
	RequiredCapabilities []string
	Capabilities         []string
	Caveats              []string
	Description          string

	ArtifactID     string
	RightsRef      string
	RightsSHA256   string
	License        string
	Classification string
	EvidenceURL    string
	Obligations    []string
	ObservedAt     string

	CreateRole bool
	Now        func() time.Time

	// ResourceManifestPath is the owner resource.json that carries the
	// acceleration claim profile. It is required when SyncAcceleration is set.
	ResourceManifestPath string
	// SyncAcceleration adds or updates the candidate tag's VRAM claim step so
	// the capacity broker and the serving policy agree.
	SyncAcceleration bool
	// AccelerationAmountBytes overrides the derived claim step. Zero derives it
	// from the measured VRAM estimate (GiB).
	AccelerationAmountBytes int64
}

// PlanOllama builds a candidate Ollama model policy. The candidate adds the
// variant as a fully bound local model entry, points the role at it, and keeps
// every unrelated policy field. The plan is refused unless the exact tag is
// present in the owner's live inventory.
func PlanOllama(ctx context.Context, policyPath string, projection Projection, opts OllamaOptions, inventory OllamaInventory) (Plan, error) {
	if err := ValidateProjection(projection); err != nil {
		return Plan{}, err
	}
	if err := refuseAdapterProjection(projection, adaptercatalog.TargetOllama); err != nil {
		return Plan{}, err
	}
	if inventory == nil {
		return Plan{}, errors.New("ollama serving plan needs a live inventory resolver for the target tag")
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
		return Plan{}, fmt.Errorf("decode Ollama policy: %w", err)
	}
	roles, ok := document["roles"].(map[string]any)
	if !ok || len(roles) == 0 {
		return Plan{}, errors.New("Ollama policy has no roles object")
	}
	models, ok := document["models"].(map[string]any)
	if !ok || len(models) == 0 {
		return Plan{}, errors.New("Ollama policy has no models object")
	}
	role := strings.TrimSpace(opts.Role)
	if role != "" && role != projection.Role {
		return Plan{}, fmt.Errorf("plan role %q does not match projection role %q", role, projection.Role)
	}
	if role == "" {
		role = strings.TrimSpace(projection.Role)
	}
	roleEntry := map[string]any{}
	roleExisted := false
	if raw, exists := roles[role]; exists {
		entry, ok := raw.(map[string]any)
		if !ok {
			return Plan{}, fmt.Errorf("policy role %q is not an object", role)
		}
		roleEntry = entry
		roleExisted = true
	} else if !opts.CreateRole {
		return Plan{}, fmt.Errorf("policy has no role %q; pass --create-role to add it", role)
	}

	modelID := strings.TrimSpace(opts.ModelID)
	if modelID == "" {
		modelID = safeOllamaTag("model-forge/" + projection.VariantID)
	}
	if !ollamaTag.MatchString(modelID) {
		return Plan{}, fmt.Errorf("model id %q is not a valid lowercase Ollama tag", modelID)
	}
	inventoryModel, err := inventory.LookupModel(ctx, modelID)
	if err != nil {
		return Plan{}, fmt.Errorf("verify Ollama tag %q: %w", modelID, err)
	}
	if strings.TrimSpace(inventoryModel.Digest) == "" || !digestPattern.MatchString(inventoryModel.Digest) {
		return Plan{}, fmt.Errorf("Ollama inventory returned no valid digest for %q", modelID)
	}
	if inventoryModel.Name == "" {
		inventoryModel.Name = modelID
	}
	if inventoryModel.Name != modelID {
		return Plan{}, fmt.Errorf("Ollama inventory resolved %q to a different tag %q", modelID, inventoryModel.Name)
	}

	baseModel := ""
	if current, ok := roleEntry["model"].(string); ok {
		baseModel = strings.TrimSpace(current)
	}
	if _, exists := models[baseModel]; baseModel == "" || !exists {
		baseModel = strings.TrimSpace(opts.BaseModel)
	}
	if _, exists := models[baseModel]; baseModel == "" || !exists {
		return Plan{}, fmt.Errorf("role %q has no model entry to clone; pass --base-model naming an existing policy model", role)
	}
	baseEntry, ok := models[baseModel].(map[string]any)
	if !ok {
		return Plan{}, fmt.Errorf("policy model %q is not an object", baseModel)
	}
	baseCopy, err := deepCopyMap(baseEntry)
	if err != nil {
		return Plan{}, fmt.Errorf("clone policy model %q: %w", baseModel, err)
	}

	observedAt := strings.TrimSpace(opts.ObservedAt)
	if observedAt == "" {
		observedAt = time.Now().UTC().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", observedAt); err != nil {
		return Plan{}, errors.New("--observed-at must be YYYY-MM-DD")
	}
	license := firstNonEmpty(opts.License, projection.Artifact.Rights.License)
	classification := firstNonEmpty(opts.Classification, projection.Artifact.Rights.Classification)
	evidenceURL := firstNonEmpty(opts.EvidenceURL, projection.Artifact.Rights.EvidenceURL, projection.Artifact.Source)
	artifactID := firstNonEmpty(opts.ArtifactID, "model-forge/"+projection.JobID)
	rightsRef := firstNonEmpty(opts.RightsRef, projection.Artifact.Rights.Ref)
	rightsSHA := firstNonEmpty(opts.RightsSHA256, projection.Artifact.Rights.SHA256)
	obligations := append([]string(nil), projection.Artifact.Rights.Obligations...)
	if len(opts.Obligations) > 0 {
		obligations = append([]string(nil), opts.Obligations...)
	}
	if license == "" || classification == "" {
		return Plan{}, errors.New("Ollama serving plan needs the candidate license and rights classification")
	}
	rightsRevision := "ollama-manifest:sha256:" + inventoryModel.Digest
	evidenceRevision := rightsSHA
	if evidenceRevision == "" {
		evidenceRevision = "model-forge/" + projection.JobID
	}

	diskGB := opts.DiskGB
	if diskGB <= 0 {
		if inventoryModel.Size > 0 {
			diskGB = float64(inventoryModel.Size) / 1e9
		} else if baseDisk, ok := numberValue(baseEntry["disk_size_gb_estimate"]); ok && baseDisk > 0 {
			diskGB = baseDisk
		} else {
			diskGB = 1
		}
	}
	ramGB, ramOK := numberValue(baseEntry["ram_gb_estimate"])
	if opts.RAMGB > 0 {
		ramGB, ramOK = opts.RAMGB, true
	}
	vramGB, vramOK := numberValue(baseEntry["vram_gb_estimate"])
	if opts.VRAMGB > 0 {
		vramGB, vramOK = opts.VRAMGB, true
	}
	if !ramOK || ramGB <= 0 {
		ramGB = diskGB * 2
	}
	if !vramOK || vramGB <= 0 {
		vramGB = diskGB * 2
	}

	baseCopy["disk_size_gb_estimate"] = diskGB
	baseCopy["ram_gb_estimate"] = ramGB
	baseCopy["vram_gb_estimate"] = vramGB
	baseCopy["default_eligible"] = false
	baseCopy["tags"] = mergedStrings(baseCopy["tags"], []string{"model-forge", projection.VariantID})
	if len(opts.Caveats) > 0 {
		baseCopy["caveats"] = stringsToAny(opts.Caveats)
	} else {
		baseCopy["caveats"] = []any{
			"Model Forge candidate: compare against the base on the pinned held-out suite before promotion.",
		}
	}
	useCase := "Model Forge variant " + projection.VariantID + " from job " + projection.JobID + " (plan " + projection.PlanSHA256[:12] + ")."
	if roleExisted && strings.TrimSpace(opts.BaseModel) == "" {
		if baseNote, ok := baseCopy["use_case_notes"].(string); ok && strings.TrimSpace(baseNote) != "" {
			useCase += " " + baseNote
		}
	}
	baseCopy["use_case_notes"] = useCase
	if opts.ContextTokens > 0 {
		baseCopy["context_window_tokens"] = opts.ContextTokens
	}
	if family := strings.TrimSpace(opts.Family); family != "" {
		baseCopy["family"] = family
	}
	if _, ok := baseCopy["family"]; !ok || strings.TrimSpace(fmt.Sprint(baseCopy["family"])) == "" {
		baseCopy["family"] = "transformed"
	}
	if len(opts.Capabilities) > 0 {
		baseCopy["capabilities"] = stringsToAny(opts.Capabilities)
	} else if _, ok := baseCopy["capabilities"]; !ok {
		baseCopy["capabilities"] = []any{"generate", "chat"}
	}
	if _, ok := baseCopy["modalities"]; !ok {
		baseCopy["modalities"] = map[string]any{
			"input": []any{"text"}, "output": []any{"text"},
		}
	}
	provenance, ok := baseCopy["provenance"].(map[string]any)
	if !ok {
		provenance = map[string]any{}
	}
	provenance["identity"] = map[string]any{
		"source_kind":  "model_forge",
		"confidence":   "high",
		"source":       "model-forge job " + projection.JobID,
		"observed_at":  observedAt,
		"sample_count": 0,
	}
	provenance["transformation"] = map[string]any{
		"source_kind":  "model_forge",
		"confidence":   "high",
		"source":       "model-forge job " + projection.JobID + " plan " + projection.PlanSHA256,
		"observed_at":  observedAt,
		"sample_count": 0,
	}
	provenance["capacity_estimates"] = map[string]any{
		"source_kind":  "model_forge",
		"confidence":   "medium",
		"source":       "model-forge serving plan; operator-supplied measured estimates",
		"observed_at":  observedAt,
		"sample_count": 0,
	}
	baseCopy["provenance"] = provenance

	rights := map[string]any{
		"artifact_id":    artifactID,
		"revision":       rightsRevision,
		"sha256":         inventoryModel.Digest,
		"license_id":     license,
		"classification": classification,
		"evidence": map[string]any{
			"url":         evidenceURL,
			"revision":    evidenceRevision,
			"observed_at": observedAt,
		},
	}
	if rightsSHA != "" {
		rights["evidence"].(map[string]any)["sha256"] = rightsSHA
	}
	if len(obligations) > 0 {
		rights["obligations"] = stringsToAny(obligations)
	}
	lineage := lineageComponents(projection.Artifact.Rights.Lineage)
	if len(lineage) == 0 {
		lineage = []any{map[string]any{
			"kind": "base_model", "identity": baseModel, "revision": rightsRevision,
		}}
	}
	rights["lineage"] = lineage
	baseCopy["rights"] = rights
	baseCopy["runtime_identity"] = map[string]any{
		"provider":          "ollama",
		"model":             modelID,
		"artifact_id":       artifactID,
		"artifact_revision": rightsRevision,
		"digest_kind":       "ollama_model_contents",
		"digest":            inventoryModel.Digest,
		"source":            "ollama /api/tags",
		"observed_at":       observedAt,
	}
	models[modelID] = baseCopy

	roleEntry["model"] = modelID
	if fallbacks, ok := roleEntry["fallbacks"].([]any); ok {
		roleEntry["fallbacks"] = removeString(fallbacks, modelID)
	}
	if _, exists := roles[role]; !exists {
		capabilities := append([]string(nil), opts.RequiredCapabilities...)
		if len(capabilities) == 0 {
			if containsString(baseCopy["capabilities"], "embedding") {
				capabilities = []string{"embedding"}
			} else {
				capabilities = []string{"generate", "chat"}
			}
		}
		preference := opts.Preference
		if preference <= 0 {
			preference = 50
		}
		description := strings.TrimSpace(opts.Description)
		if description == "" {
			description = "Model Forge transformed candidate for " + projection.VariantID + "."
		}
		roleEntry["required_capabilities"] = stringsToAny(capabilities)
		roleEntry["preference"] = preference
		roleEntry["description"] = description
		roleEntry["provenance"] = map[string]any{
			"source_kind": "model_forge", "confidence": "high",
			"source": "model-forge job " + projection.JobID, "observed_at": observedAt, "sample_count": 0,
		}
	}
	roles[role] = roleEntry
	if err := addProvenanceSourceKind(document, "model_forge"); err != nil {
		return Plan{}, err
	}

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
	candidatePath := filepath.Join(outputDir, safeName(role)+"-ollama-policy.candidate.json")
	backupPath := filepath.Join(outputDir, safeName(role)+"-ollama-policy.backup-"+before[:12]+".json")
	if err := writeAtomic(candidatePath, candidate); err != nil {
		return Plan{}, err
	}
	now := time.Now().UTC()
	if opts.Now != nil {
		now = opts.Now().UTC()
	}
	warnings := []string{
		"Applying this policy does not restart or reload Ollama and does not route traffic; the serving owner must verify readiness.",
		"The plan binds the exact live inventory digest; re-plan if the tag is replaced.",
	}
	if opts.RAMGB <= 0 || opts.VRAMGB <= 0 {
		warnings = append(warnings, "RAM/VRAM estimates were inherited from the cloned base model entry; pass measured values when known.")
	}
	var companions []Companion
	if opts.SyncAcceleration {
		if strings.TrimSpace(opts.ResourceManifestPath) == "" {
			return Plan{}, errors.New("--sync-acceleration needs the owner resource manifest path")
		}
		amount := opts.AccelerationAmountBytes
		if amount <= 0 {
			amount = int64(vramGB * float64(int64(1)<<30))
		}
		companion, err := NewOllamaAccelerationCompanion(opts.ResourceManifestPath, modelID, amount, outputDir)
		if err != nil {
			return Plan{}, err
		}
		if companion != nil {
			companions = append(companions, *companion)
			warnings = append(warnings, "The plan also updates the Ollama acceleration claim step; apply and rollback move it with the policy.")
		} else {
			warnings = append(warnings, "The Ollama acceleration claim step already matches the candidate; no companion edit is needed.")
		}
	}
	return Plan{
		Schema: Schema, Target: TargetOllama, Role: role, VariantID: projection.VariantID, ModelID: modelID,
		PolicyPath: policyPath, CandidatePath: candidatePath, BackupPath: backupPath,
		BeforeSHA256: before, CandidateSHA256: candidateSHA,
		ArtifactPath: "", ArtifactSHA256: inventoryModel.Digest, ArtifactBytes: inventoryModel.Size,
		ModelDigest: inventoryModel.Digest, ModelDigestKind: "ollama_model_contents",
		ModelSource: "ollama /api/tags", ModelObservedAt: observedAt,
		ArtifactID: artifactID, RightsRevision: rightsRevision, RightsRef: rightsRef, RightsSHA256: rightsSHA,
		License: license, Classification: classification, EvidenceURL: evidenceURL,
		Obligations: obligations, BaseModelID: baseModel,
		Warnings: warnings, Companions: companions, CreatedAt: now,
	}, nil
}

func deepCopyMap(in map[string]any) (map[string]any, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func addProvenanceSourceKind(document map[string]any, kind string) error {
	constraints, ok := document["constraints"].(map[string]any)
	if !ok {
		return errors.New("Ollama policy has no constraints object")
	}
	raw, ok := constraints["provenance_source_kinds"].([]any)
	if !ok {
		return errors.New("Ollama policy has no provenance source-kind vocabulary")
	}
	for _, value := range raw {
		if fmt.Sprint(value) == kind {
			return nil
		}
	}
	constraints["provenance_source_kinds"] = append(raw, kind)
	return nil
}

func lineageComponents(components []modelvariant.Component) []any {
	if len(components) == 0 {
		return nil
	}
	out := make([]any, 0, len(components))
	for _, component := range components {
		entry := map[string]any{
			"kind": component.Kind, "identity": component.Identity, "revision": component.Revision,
		}
		if component.SHA256 != "" {
			entry["sha256"] = component.SHA256
		}
		out = append(out, entry)
	}
	return out
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func mergedStrings(existing any, additions []string) []any {
	out := make([]any, 0)
	seen := map[string]bool{}
	if values, ok := existing.([]any); ok {
		for _, value := range values {
			text := fmt.Sprint(value)
			if text == "" || seen[text] {
				continue
			}
			seen[text] = true
			out = append(out, value)
		}
	}
	for _, value := range additions {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func removeString(values []any, target string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		if fmt.Sprint(value) != target {
			out = append(out, value)
		}
	}
	return out
}

func stringsToAny(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func containsString(value any, target string) bool {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if fmt.Sprint(item) == target {
				return true
			}
		}
	case []string:
		for _, item := range typed {
			if item == target {
				return true
			}
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func safeOllamaTag(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_', r == '/', r == ':':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	tag := strings.Trim(builder.String(), "-./:")
	if tag == "" {
		return "model-forge/variant"
	}
	return tag
}
