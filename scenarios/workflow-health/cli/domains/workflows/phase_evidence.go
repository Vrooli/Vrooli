package workflows

import (
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

func (h *handlers) phaseEvidence(ctx cliapp.RunContext) error {
	scenario, query := strings.TrimSpace(ctx.Positional("scenario")), strings.TrimSpace(ctx.Positional("query"))
	if scenario == "" || query == "" {
		return fmt.Errorf("scenario and query are required")
	}
	limit, err := parseLimit(ctx.Flag("limit"), ctx.FlagProvided("limit"))
	if err != nil {
		return err
	}
	body, err := ctx.Core().Request("POST", "/search/scenario-phase-evidence", nil, map[string]any{"scenario": scenario, "query": query, "limit": limit})
	if err != nil {
		return fmt.Errorf("search latest Workflow Health phase evidence: %w", err)
	}
	response := &structpb.Struct{}
	if err := protojson.Unmarshal(body, response); err != nil {
		return fmt.Errorf("decode phase evidence response: %w", err)
	}
	return cliapp.RenderProtoList(ctx, response, phaseEvidenceReport(response))
}

func phaseEvidenceReport(response *structpb.Struct) cliapp.ListReport {
	fields := response.AsMap()
	results, _ := fields["results"].([]any)
	lines := make([]string, 0, len(results)+1)
	if health, _ := fields["currentTestHealth"].(string); !strings.EqualFold(health, "UNKNOWN") {
		lines = append(lines, "degraded current_test_health_unverified: API did not report the required UNKNOWN state; current test health remains UNKNOWN")
	}
	for _, value := range results {
		row, _ := value.(map[string]any)
		freshness, _ := row["freshness"].(map[string]any)
		lines = append(lines, fmt.Sprintf("run=%s run_state=%s phase=%s terminal_status=%s freshness=%s completed_at=%s", phaseEvidenceString(row, "runId"), phaseEvidenceString(row, "runState"), phaseEvidenceString(row, "phase"), phaseEvidenceString(row, "phaseStatus"), phaseEvidenceString(freshness, "state"), phaseEvidenceString(row, "completedAt")))
		if reason := phaseEvidenceString(freshness, "reason"); reason != "UNKNOWN" {
			lines = append(lines, "  freshness_reason="+reason)
		}
		if scopes, ok := freshness["scopes"].([]any); ok {
			for _, rawScope := range scopes {
				scope, _ := rawScope.(map[string]any)
				lines = append(lines, fmt.Sprintf("  identity scope=%s state=%s captured=%s current=%s reason=%s", phaseEvidenceString(scope, "scope"), phaseEvidenceString(scope, "state"), phaseEvidenceString(scope, "capturedIdentity"), phaseEvidenceString(scope, "currentIdentity"), phaseEvidenceString(scope, "reason")))
			}
		}
		if findings, ok := row["findings"].([]any); ok {
			for _, item := range findings {
				finding, _ := item.(map[string]any)
				lines = append(lines, fmt.Sprintf("  %v %v · %v: %v (%v)", finding["severity"], finding["code"], finding["title"], finding["message"], finding["location"]))
			}
		}
	}
	currentTestHealth := "UNKNOWN"
	if degradations, ok := fields["degradations"].([]any); ok {
		for _, item := range degradations {
			degradation, _ := item.(map[string]any)
			lines = append(lines, fmt.Sprintf("degraded %v: %v", degradation["code"], degradation["reason"]))
		}
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Latest durable Workflow Health phase evidence for %s; current test health is %s. Terminal phase status and findings are historical validation evidence; currentness requires a completed run and matching nonempty captured/current identity for every source scope.", phaseEvidenceString(fields, "scenario"), currentTestHealth)}, ResultsHeading: "Phase, identity, and finding evidence", Results: lines}
}

func phaseEvidenceString(fields map[string]any, key string) string {
	value, _ := fields[key].(string)
	if strings.TrimSpace(value) == "" {
		return "UNKNOWN"
	}
	return value
}
