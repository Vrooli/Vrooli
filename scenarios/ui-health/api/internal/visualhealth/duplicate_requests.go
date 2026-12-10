package visualhealth

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

type requestOccurrence struct {
	count int
	entry *visualpb.NetworkEntry
}

// duplicateRequestFindings reports repeated application requests as warnings.
// The artifact contract does not include request bodies or idempotency
// semantics, so the analyzer cannot conclude that repeated calls are defects.
func duplicateRequestFindings(step *visualpb.VisualStepArtifact) []*visualpb.VisualFinding {
	if step == nil {
		return nil
	}
	seen := make(map[string]requestOccurrence)
	for _, entry := range step.GetNetwork() {
		if entry == nil || !isApplicationRequest(entry) {
			continue
		}
		method := strings.ToUpper(strings.TrimSpace(entry.GetMethod()))
		if method == "" {
			method = "GET"
		}
		key := method + " " + canonicalRequestURL(entry.GetUrl())
		occurrence := seen[key]
		occurrence.count++
		occurrence.entry = entry
		seen[key] = occurrence
	}
	var out []*visualpb.VisualFinding
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		occurrence := seen[key]
		if occurrence.count < 2 {
			continue
		}
		out = append(out, &visualpb.VisualFinding{
			Code: "visual_duplicate_request", Severity: severityWarning, Category: visualpb.VisualCategory_VISUAL_CATEGORY_ASSET,
			Message:  fmt.Sprintf("browser issued the same application request %d times in one step", occurrence.count),
			Location: occurrence.entry.GetUrl(), Evidence: key,
			Remediation: "Review repeated application calls against endpoint intent, request payloads, and idempotency expectations.",
			StepId:      step.GetStepId(),
		})
	}
	return out
}

func isApplicationRequest(entry *visualpb.NetworkEntry) bool {
	t := strings.ToLower(strings.TrimSpace(entry.GetResourceType()))
	if t == "fetch" || t == "xhr" || t == "xmlhttprequest" {
		return true
	}
	if t != "" {
		return false
	}
	path := strings.ToLower(canonicalRequestURL(entry.GetUrl()))
	return strings.Contains(path, "/api/") || strings.HasSuffix(path, "/api")
}

func canonicalRequestURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	u.Fragment = ""
	return u.String()
}
