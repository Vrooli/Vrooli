package forecasts

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) compareCall(ctx cliapp.OperationContext) (*v.PreviewWhatIfResponse, error) {
	fields := []struct{ flag, proto string }{
		{"add-work-json", "addWork"},
		{"remaining-effort-json", "remainingEffort"},
		{"move-target-json", "moveTarget"},
		{"protect-day-json", "protectDay"},
		{"available-hours-json", "availableHours"},
		{"prioritize-initiative-json", "prioritizeInitiative"},
	}
	draft := make(map[string]json.RawMessage, 1)
	for _, field := range fields {
		if value := ctx.Flag(field.flag); value != "" {
			draft[field.proto] = json.RawMessage(value)
		}
	}
	if len(draft) != 1 {
		return nil, fmt.Errorf("provide exactly one hypothetical change")
	}
	raw, err := json.Marshal(draft)
	if err != nil {
		return nil, fmt.Errorf("invalid draft JSON: %w", err)
	}
	in := &v.PreviewWhatIfRequest{}
	if err := protojson.Unmarshal(raw, in); err != nil {
		return nil, fmt.Errorf("invalid draft change: %w", err)
	}
	if in.Change == nil {
		return nil, fmt.Errorf("provide a draft object")
	}
	in.LocalDate, in.Timezone = ctx.Flag("local-date"), ctx.Flag("timezone")
	if value := ctx.Flag("horizon-days"); value != "" {
		days, err := strconv.ParseInt(value, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("horizon-days must be an integer: %w", err)
		}
		in.HorizonDays = int32(days)
	}
	result, err := h.client.PreviewWhatIf(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("compare what-if forecast", err, nil)
	}
	return result.Msg, nil
}

func (h *handlers) compareReport(_ cliapp.OperationContext, out *v.PreviewWhatIfResponse) cliapp.ListReport {
	results := []string{
		fmt.Sprintf("Baseline finish %s. %s", valueOr(out.GetBaseline().GetCentralFinish(), "unavailable"), out.GetBaseline().GetExplanation()),
		fmt.Sprintf("Draft finish %s. %s", valueOr(out.GetScenario().GetCentralFinish(), "unavailable"), out.GetScenario().GetExplanation()),
	}
	for _, impact := range out.WorkImpacts {
		results = append(results, fmt.Sprintf("%s: finish %s to %s. Unplaced minutes %d to %d.", impact.Title,
			valueOr(impact.BaselineFinish, "unknown"), valueOr(impact.ScenarioFinish, "unknown"),
			impact.BaselineUnplacedMinutes, impact.ScenarioUnplacedMinutes))
	}
	before := make(map[string]*v.InitiativeOutlook, len(out.GetBaseline().GetInitiativeOutlooks()))
	for _, initiative := range out.GetBaseline().GetInitiativeOutlooks() {
		before[initiative.Id] = initiative
	}
	for _, draft := range out.GetScenario().GetInitiativeOutlooks() {
		original := before[draft.Id]
		if original.GetCoveredMinutes() != draft.CoveredMinutes || original.GetShortfallMinutes() != draft.ShortfallMinutes {
			results = append(results, fmt.Sprintf("%s through %s: covered minutes %d to %d. Shortfall minutes %d to %d.",
				draft.Title, draft.ThroughDate, original.GetCoveredMinutes(), draft.CoveredMinutes, original.GetShortfallMinutes(), draft.ShortfallMinutes))
		}
	}
	return cliapp.ListReport{Summary: []string{"Hypothetical forecast"}, ResultsHeading: "Accepted baseline and draft", Results: results}
}
