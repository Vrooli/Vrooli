package food

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture"
	captureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture/capture_v1connect"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	"nutrition-planner/cli/domains/workspace"
)

type handlers struct {
	client          captureconnect.CaptureServiceClient
	workspaceClient workspaceconnect.WorkspaceServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: captureconnect.NewCaptureServiceClient(httpClient, baseURL), workspaceClient: workspace.NewClient(core)}
}

func (h *handlers) workspaceID() (string, error) {
	return workspace.ResolveLocalID(context.Background(), h.workspaceClient)
}

func (h *handlers) searchCall(ctx cliapp.OperationContext) (*capturev1.SearchFoodsResponse, error) {
	workspaceID, err := h.workspaceID()
	if err != nil {
		return nil, err
	}
	resp, err := h.client.SearchFoods(context.Background(), connect.NewRequest(&capturev1.SearchFoodsRequest{WorkspaceId: workspaceID, Query: ctx.Flag("query")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("search foods", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no food search response")
	}
	return resp.Msg, nil
}

func (h *handlers) searchReport(_ cliapp.OperationContext, msg *capturev1.SearchFoodsResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.Matches))
	for _, match := range msg.Matches {
		if match != nil {
			results = append(results, fmt.Sprintf("%s — %s [brand=%s type=%s]", match.SourceId, match.Name, match.Brand, match.DataType))
		}
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found %d food candidate(s). Review a candidate by source ID before saving.", len(results))}, ResultsHeading: "Food candidates", Results: results}
}

func (h *handlers) reviewCall(ctx cliapp.OperationContext) (*capturev1.ReviewFoodResponse, error) {
	workspaceID, err := h.workspaceID()
	if err != nil {
		return nil, err
	}
	resp, err := h.client.ReviewFood(context.Background(), connect.NewRequest(&capturev1.ReviewFoodRequest{WorkspaceId: workspaceID, SourceId: ctx.Flag("source-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("review food", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Candidate == nil {
		return nil, fmt.Errorf("server returned no reviewed food candidate")
	}
	return resp.Msg, nil
}

func (h *handlers) reviewReport(ctx cliapp.RunContext, msg *capturev1.ReviewFoodResponse) error {
	food := msg.Candidate
	var lines []string
	lines = append(lines, fmt.Sprintf("Review %s — %s", msg.ReviewId, food.Name))
	lines = append(lines, fmt.Sprintf("Serving basis: %s %s", food.ServingQuantity, food.ServingUnit))
	lines = append(lines, fmt.Sprintf("Source: %s (%s), observed %s", food.SourceRef, msg.SourceVersion, msg.ObservedAt))
	for _, nutrient := range food.Nutrients {
		if nutrient != nil {
			lines = append(lines, fmt.Sprintf("%s: %s %s per %s %s [%s]", nutrient.NutrientId, nutrient.Amount, nutrient.Unit, nutrient.Basis, nutrient.BasisUnit, nutrient.Evidence))
		}
	}
	for _, warning := range msg.Warnings {
		lines = append(lines, "Warning: "+warning)
	}
	lines = append(lines, fmt.Sprintf("To save this reviewed food, run: nutrition-planner food save --review-id %s", shellQuote(msg.ReviewId)))
	return ctx.RenderMutation(cliapp.MutationReport{Result: lines})
}

func (h *handlers) saveCall(ctx cliapp.OperationContext) (*capturev1.SaveFoodResponse, error) {
	workspaceID, err := h.workspaceID()
	if err != nil {
		return nil, err
	}
	resp, err := h.client.SaveFood(context.Background(), connect.NewRequest(&capturev1.SaveFoodRequest{WorkspaceId: workspaceID, ReviewId: ctx.Flag("review-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("save food", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Revision == nil {
		return nil, fmt.Errorf("server returned no saved food revision")
	}
	return resp.Msg, nil
}

func (h *handlers) saveReport(_ cliapp.OperationContext, msg *capturev1.SaveFoodResponse) cliapp.MutationReport {
	revision := msg.Revision
	return cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Saved food %s — %s [revision=%d]", revision.Id, revision.Name, revision.Revision)},
		NextCommand: []string{"nutrition-planner recipe list", "nutrition-planner recipe get --recipe-id '<recipe-id>'", fmt.Sprintf("nutrition-planner recipe link-food --recipe-id '<recipe-id>' --ingredient-id '<ingredient-id>' --food-id %s --food-revision %d", shellQuote(revision.Id), revision.Revision)},
	}
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
