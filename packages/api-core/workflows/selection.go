package workflows

import (
	"crypto/sha256"
	"fmt"
	"path"
	"strings"
)

// A selected observer request must opt into the capability as well as
// supply its digest. A provider without this capability rejects the subset.
const ObserverCapability = "workflow.observer"
const MaxObserverCases = 8

// ObserverSelectionDigest binds a review to the scenario and exact standalone
// case sources in catalog execution order. No caller-supplied digest can turn
// an unreviewed, externally dependent or write-capable workflow into an observer.
func ObserverSelectionDigest(catalog *ScenarioWorkflowCatalog, casePaths []string) (string, error) {
	if catalog == nil || catalog.Scenario == "" || len(casePaths) == 0 || len(casePaths) > MaxObserverCases {
		return "", fmt.Errorf("observer selection requires a scenario and 1 to %d cases", MaxObserverCases)
	}
	selected := make(map[string]bool, len(casePaths))
	for _, p := range casePaths {
		if path.Clean(p) != p || !strings.HasPrefix(p, "bas/cases/") || !strings.HasSuffix(p, ".json") || strings.ContainsAny(p, "\\:\x00") || selected[p] {
			return "", fmt.Errorf("invalid or duplicate observer case %q", p)
		}
		selected[p] = true
	}
	digest := sha256.New()
	fmt.Fprintf(digest, "%s/v1\n%q\n", ObserverCapability, catalog.Scenario)
	for _, c := range catalog.Cases {
		pending, found := selected[c.Path]
		if !found {
			continue
		}
		if !pending || c.Scenario != catalog.Scenario || c.Type != AssetTypeCase || c.ParseError != "" ||
			c.ExecutionMode != "observer" || !c.checkedObserver || len(c.Dependencies) != 0 ||
			needsApproval(c.Labels, c.Safety) || c.sourceDigest == ([32]byte{}) {
			return "", fmt.Errorf("case %q is not a standalone observer", c.Path)
		}
		fmt.Fprintf(digest, "%q\n%x\n", c.Path, c.sourceDigest)
		selected[c.Path] = false
	}
	for _, p := range casePaths {
		if selected[p] {
			return "", fmt.Errorf("observer case %q was not found", p)
		}
	}
	return fmt.Sprintf("sha256:%x", digest.Sum(nil)), nil
}
