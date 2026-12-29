package readiness

import (
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

const readinessProcedure = "/vrooli.vrooli_onboarding.v1.readiness.ReadinessService/GetReadiness"

// ExitError preserves the machine-readable readiness contract at the process
// boundary. A required item that is not ready is deliberately distinct from a
// transport or command error.
type ExitError struct {
	Code int
	Text string
}

func (e *ExitError) Error() string { return e.Text }
func (e *ExitError) ExitCode() int { return e.Code }

// ManifestHandlers binds the readiness command. It ends with 2 when something
// required is missing. What is only optional is told, and stops nothing.
func ManifestHandlers(core *cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"ReadinessService.GetReadiness": cliapp.ProtoOperationalWithExit(
			readinessResponse,
			func(_ cliapp.OperationContext, response *readinessv1.GetReadinessResponse) cliapp.OperationalReport {
				return operationalReport(response)
			},
			func(_ cliapp.OperationContext, response *readinessv1.GetReadinessResponse) error {
				return readinessExit(response)
			},
		),
	}
}

func readinessTarget(ctx cliapp.OperationContext) string {
	target := "local"
	if ctx.FlagDeclared("target") && strings.TrimSpace(ctx.Flag("target")) != "" {
		target = strings.TrimSpace(ctx.Flag("target"))
	}
	return target
}

func readinessResponse(ctx cliapp.OperationContext) (*readinessv1.GetReadinessResponse, error) {
	// This command emits one report. Wait for the same required checks as an
	// apply, so opening the store for the first time is not itself a failure.
	request, err := protojson.Marshal(&readinessv1.GetReadinessRequest{Target: readinessTarget(ctx), WaitForChecks: true})
	if err != nil {
		return nil, fmt.Errorf("encode readiness request: %w", err)
	}
	body, err := ctx.Core().RequestRoot("POST", readinessProcedure, nil, request)
	if err != nil {
		return nil, err
	}
	response := new(readinessv1.GetReadinessResponse)
	if err := protojson.Unmarshal(body, response); err != nil {
		return nil, fmt.Errorf("decode readiness response: %w", err)
	}
	return response, nil
}

func operationalReport(response *readinessv1.GetReadinessResponse) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{response.GetStatus().String()}}
	if target := strings.TrimSpace(response.GetTarget()); target != "" {
		report.Status = append(report.Status, "Target: "+target)
	}
	if len(response.GetBlockers()) > 0 {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Required blockers", Items: protoBlockerDetails(response.GetBlockers())})
	}
	if len(response.GetDegraded()) > 0 {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Optional, works without", Items: protoBlockerDetails(response.GetDegraded())})
	}
	return report
}

func protoBlockerDetails(items []*sharedv1.CompletionBlocker) []string {
	details := make([]string, 0, len(items))
	for _, item := range items {
		details = append(details, fmt.Sprintf("%s %s — %s. Next: %s", item.GetKind(), item.GetName(), item.GetReason(), item.GetRemediation()))
	}
	return details
}

func readinessExit(response *readinessv1.GetReadinessResponse) error {
	if len(response.GetBlockers()) > 0 {
		return &ExitError{Code: 2, Text: fmt.Sprintf("configuration is not complete: %d blocking item(s) remain; blockers: %s", len(response.GetBlockers()), strings.Join(protoBlockerDetails(response.GetBlockers()), " | "))}
	}
	return nil
}
