package serving

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
)

// GatewayOptions controls an AI Gateway role-catalog plan.
type GatewayOptions struct {
	// Role is the gateway inference role, for example "chat.default".
	Role string
	// Provider is the resource provider id, for example "ollama".
	Provider string
	// ResourceRole is the provider-owned role the gateway delegates to.
	ResourceRole string
	// ResourcePolicyPath is an optional provider model-policy file used to
	// verify that ResourceRole exists before a candidate is proposed.
	ResourcePolicyPath string
	Reason             string
	// Position is the insertion index. nil appends after existing candidates.
	Position  *int
	OutputDir string
	Now       func() time.Time
}

// PlanGateway adds one provider candidate to an AI Gateway role. It is
// additive: existing candidates keep their order, and the new entry is inserted
// at the requested position (or appended). It never changes a provider policy
// and never routes traffic.
func PlanGateway(policyPath string, projection Projection, opts GatewayOptions) (Plan, error) {
	if err := ValidateProjection(projection); err != nil {
		return Plan{}, err
	}
	if err := refuseAdapterProjection(projection, adaptercatalog.TargetAIGateway); err != nil {
		return Plan{}, err
	}
	policyPath = filepath.Clean(policyPath)
	if !filepath.IsAbs(policyPath) {
		return Plan{}, errors.New("gateway catalog path must be absolute")
	}
	role := strings.TrimSpace(opts.Role)
	provider := strings.TrimSpace(opts.Provider)
	resourceRole := strings.TrimSpace(opts.ResourceRole)
	if role == "" || provider == "" || resourceRole == "" {
		return Plan{}, errors.New("gateway serving plan needs --role, --provider, and --resource-role")
	}
	resourceModel := ""
	if strings.TrimSpace(opts.ResourcePolicyPath) != "" {
		resourcePolicyPath := filepath.Clean(opts.ResourcePolicyPath)
		if !filepath.IsAbs(resourcePolicyPath) {
			return Plan{}, errors.New("resource policy path must be absolute")
		}
		body, err := readBounded(resourcePolicyPath)
		if err != nil {
			return Plan{}, fmt.Errorf("read resource policy: %w", err)
		}
		var resourcePolicy map[string]any
		if err := json.Unmarshal(body, &resourcePolicy); err != nil {
			return Plan{}, fmt.Errorf("decode resource policy: %w", err)
		}
		resourceRoles, ok := resourcePolicy["roles"].(map[string]any)
		if !ok {
			return Plan{}, errors.New("resource policy has no roles object")
		}
		resourceEntry, ok := resourceRoles[resourceRole].(map[string]any)
		if !ok {
			return Plan{}, fmt.Errorf("resource policy has no role %q", resourceRole)
		}
		resourceModel = strings.TrimSpace(fmt.Sprint(resourceEntry["model"]))
		if resourceModel == "" {
			return Plan{}, fmt.Errorf("resource role %q has no model", resourceRole)
		}
	}

	policyBytes, err := readBounded(policyPath)
	if err != nil {
		return Plan{}, err
	}
	before := sha256Hex(policyBytes)
	var document map[string]any
	if err := json.Unmarshal(policyBytes, &document); err != nil {
		return Plan{}, fmt.Errorf("decode gateway catalog: %w", err)
	}
	roles, ok := document["roles"].(map[string]any)
	if !ok || len(roles) == 0 {
		return Plan{}, errors.New("gateway catalog has no roles object")
	}
	roleEntry, ok := roles[role].(map[string]any)
	if !ok {
		return Plan{}, fmt.Errorf("gateway catalog has no role %q", role)
	}
	candidates, ok := roleEntry["candidates"].([]any)
	if !ok {
		return Plan{}, fmt.Errorf("gateway role %q has no candidates array", role)
	}
	for _, raw := range candidates {
		candidate, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if fmt.Sprint(candidate["provider"]) == provider && fmt.Sprint(candidate["resource_role"]) == resourceRole {
			return Plan{}, fmt.Errorf("gateway role %q already has candidate %s/%s", role, provider, resourceRole)
		}
	}
	reason := strings.TrimSpace(opts.Reason)
	if reason == "" {
		reason = "Model Forge variant " + projection.VariantID + " qualified on the pinned held-out suite; candidate order still belongs to the gateway owner."
	}
	entry := map[string]any{
		"provider": provider, "resource_role": resourceRole, "reason": reason,
	}
	position := len(candidates)
	if opts.Position != nil {
		position = *opts.Position
	}
	if position < 0 || position > len(candidates) {
		position = len(candidates)
	}
	updated := make([]any, 0, len(candidates)+1)
	updated = append(updated, candidates[:position]...)
	updated = append(updated, entry)
	updated = append(updated, candidates[position:]...)
	roleEntry["candidates"] = updated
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
	candidatePath := filepath.Join(outputDir, safeName(role)+"-gateway.candidate.json")
	backupPath := filepath.Join(outputDir, safeName(role)+"-gateway.backup-"+before[:12]+".json")
	if err := writeAtomic(candidatePath, candidate); err != nil {
		return Plan{}, err
	}
	now := time.Now().UTC()
	if opts.Now != nil {
		now = opts.Now().UTC()
	}
	warnings := []string{
		"Applying this plan does not activate or restart AI Gateway and does not route traffic; the gateway owner must reload and verify provider-catalog drift.",
		"Candidate order is policy; inserting above an existing local candidate changes preference.",
	}
	if opts.ResourcePolicyPath == "" {
		warnings = append(warnings, "The provider resource role was not verified against a resource policy; run the gateway's provider-catalog check before applying.")
	}
	return Plan{
		Schema: Schema, Target: TargetAIGateway, Role: role, VariantID: projection.VariantID,
		PolicyPath: policyPath, CandidatePath: candidatePath, BackupPath: backupPath,
		BeforeSHA256: before, CandidateSHA256: candidateSHA,
		ArtifactSHA256: projection.Artifact.Files[0].SHA256,
		Provider:       provider, ResourceRole: resourceRole, ResourceModel: resourceModel,
		Position: position, Reason: reason, Warnings: warnings, CreatedAt: now,
	}, nil
}
