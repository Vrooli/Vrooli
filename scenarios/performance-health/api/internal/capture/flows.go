package capture

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vrooli/api-core/workflows"
)

// flowSlugRE constrains a --workflow slug to a single safe path segment so a
// slug can never traverse out of the scenario's bas/flows directory.
var flowSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// FileFlowResolver resolves a perf-flow slug to the bytes of
// <RepoRoot>/scenarios/<scenario>/bas/flows/<slug>.json. It is the production
// FlowResolver; tests drive a fake.
type FileFlowResolver struct {
	RepoRoot string
}

var _ FlowResolver = (*FileFlowResolver)(nil)

// Resolve reads the scenario's bas/flows/<slug>.json. A missing file, an
// invalid slug, or an empty repo root is a typed error (surfaced as a FAILED
// audit, never a silent skip).
func (r *FileFlowResolver) Resolve(scenario, slug string) ([]byte, error) {
	scenario = strings.TrimSpace(scenario)
	slug = strings.TrimSpace(slug)
	if r == nil || strings.TrimSpace(r.RepoRoot) == "" {
		return nil, fmt.Errorf("flow resolver has no repo root; cannot resolve workflow %q", slug)
	}
	if !flowSlugRE.MatchString(scenario) {
		return nil, fmt.Errorf("valid scenario name is required to resolve workflow %q", slug)
	}
	if !flowSlugRE.MatchString(slug) {
		return nil, fmt.Errorf("workflow slug %q must match %s (a single bas/flows file stem)", slug, flowSlugRE)
	}
	data, err := workflows.ReadFlowSource(filepath.Join(r.RepoRoot, "scenarios", scenario), slug)
	if err != nil {
		return nil, fmt.Errorf("read perf flow %q for scenario %q: %w", slug, scenario, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, fmt.Errorf("perf flow %q for scenario %q is empty", slug, scenario)
	}
	return data, nil
}

// ValidatePerfFlow checks owner admission before any profile build or browser
// work. Neither the lifecycle restart nor a capture grants mutation authority.
func ValidatePerfFlow(raw []byte, scenario string) error {
	doc, err := workflows.ResolveDocumentJSON(raw)
	if err != nil {
		return fmt.Errorf("invalid workflow document: %w", err)
	}
	edges, _ := doc.Definition["edges"].([]any)
	for i, value := range edges {
		edge, _ := value.(map[string]any)
		_, from := edge["from"]
		_, to := edge["to"]
		if from || to {
			return fmt.Errorf("edge %d uses from/to. WorkflowDefinitionV2 requires source/target", i)
		}
	}
	def, err := workflows.DecodeDefinition(doc.Definition)
	if err != nil {
		return err
	}
	return workflows.CheckPerformanceInteraction(def, scenario)
}
