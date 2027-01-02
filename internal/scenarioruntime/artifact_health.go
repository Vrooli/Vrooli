package scenarioruntime

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	apihealth "github.com/vrooli/api-core/health"
)

// Keep the original response byte-for-byte for a single identity provider.
// Multiple providers need separate evidence when promotion re-reads the sample.
type artifactResponses struct {
	Responses map[string]json.RawMessage `json:"artifact_responses_v1"`
}

func (s HealthSnapshot) VerifyArtifacts(bindings map[int]string, expected string) error {
	var bundle artifactResponses
	if len(bindings) > 1 {
		if err := json.Unmarshal([]byte(s.ResponseJSON), &bundle); err != nil {
			return fmt.Errorf("decode component health responses: %w", err)
		}
	}
	for _, component := range slices.Sorted(maps.Values(bindings)) {
		body := []byte(s.ResponseJSON)
		if len(bindings) > 1 {
			body = bundle.Responses[component]
		}
		var served apihealth.Response
		if err := json.Unmarshal(body, &served); err != nil {
			return fmt.Errorf("component %q has invalid artifact identity payload: %w", component, err)
		}
		if expected == "" || strings.TrimSpace(served.ArtifactBuildIdentity) != expected {
			return fmt.Errorf("component %q served artifact identity %q, expected embedded source identity %q", component, served.ArtifactBuildIdentity, expected)
		}
		if !isRecognizedHealthResponse(served) || !served.Readiness || served.Status == apihealth.StatusUnhealthy ||
			served.BuildIdentity != s.BuildIdentity || served.StartOperationID != s.StartOperationID ||
			served.RuntimeReleaseID != s.RuntimeReleaseID || served.RuntimeReleaseOperationID != s.RuntimeReleaseOperationID {
			return fmt.Errorf("component %q did not serve ready health for the selected runtime", component)
		}
	}
	return nil
}
