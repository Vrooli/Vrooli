package wiring

import (
	"context"
	"fmt"

	"agent-manager/internal/modelpolicydrift"

	"github.com/vrooli/api-core/memoryclient"
)

type modelPolicyReporter struct{ client observationWriter }

func (r modelPolicyReporter) Report(ctx context.Context, report modelpolicydrift.Report) (string, error) {
	finding := report.Finding
	return r.client.Remember(ctx, memoryclient.Observation{
		Text: fmt.Sprintf("Agent Manager detected model-policy drift for runner %s, role %s, model %s. %s",
			finding.Runner, finding.Role, finding.Model, finding.Message),
		Evidence: fmt.Sprintf("Scheduled detector fingerprint %s. Severity %s. Verify with GET /api/v1/health/model-policy-drift. Expected resource-owned policy models to remain present in the live runner catalog.",
			finding.Fingerprint, finding.Severity),
		RoutingHint: "defect",
		RequestKey:  "agent-manager/model-policy-drift/" + finding.Fingerprint,
	})
}
