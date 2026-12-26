package workflows

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"

	"connectrpc.com/connect"

	internalsearch "workflow-health/internal/search"
	internalvalidation "workflow-health/internal/validation"

	workflowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/workflow-health/v1/workflows"
)

type Deps struct {
	Logger *log.Logger
	Engine *internalvalidation.Engine
}

type connectHandler struct {
	deps Deps
}

var setupSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	if d.Engine == nil {
		d.Engine = internalvalidation.NewEngine()
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) SearchWorkflows(ctx context.Context, req *connect.Request[workflowsv1.SearchWorkflowsRequest]) (*connect.Response[workflowsv1.SearchWorkflowsResponse], error) {
	msg := req.Msg
	if strings.TrimSpace(msg.GetScenario()) == "" && strings.TrimSpace(msg.GetPath()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("scenario or path is required"))
	}
	catalog, err := h.deps.Engine.ScanSearchCatalog(ctx, msg.GetScenario(), msg.GetPath())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	results := internalsearch.SearchCatalog(catalog, internalsearch.Options{
		Query:            msg.GetQuery(),
		Types:            msg.GetTypes(),
		IncludeFragments: msg.GetIncludeFragments(),
		Limit:            int(msg.GetLimit()),
	})
	resp := &workflowsv1.SearchWorkflowsResponse{
		Scenario: catalog.Scenario,
		Query:    msg.GetQuery(),
		Total:    int32(len(results)),
		Results:  make([]*workflowsv1.WorkflowSearchResult, 0, len(results)),
	}
	for _, result := range results {
		resp.Results = append(resp.Results, toProtoResult(result))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) SearchTestSetup(ctx context.Context, req *connect.Request[workflowsv1.SearchTestSetupRequest]) (*connect.Response[workflowsv1.SearchTestSetupResponse], error) {
	msg := req.Msg
	scenario, query := strings.TrimSpace(msg.GetScenario()), strings.TrimSpace(msg.GetQuery())
	if !setupSlugPattern.MatchString(scenario) || query == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("one scenario slug and non-empty query are required"))
	}
	catalog, err := h.deps.Engine.ScanSearchCatalog(ctx, scenario, "")
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("bounded static browser catalog unavailable"))
	}
	response := internalsearch.SearchTestSetup(catalog, query, int(msg.GetLimit()))
	wire := &workflowsv1.SearchTestSetupResponse{Scenario: response.Scenario, Query: response.Query, Scope: response.Scope}
	for _, d := range response.Degradations {
		wire.Degradations = append(wire.Degradations, &workflowsv1.TestSetupDegradation{Code: d.Code, Message: d.Message})
	}
	for _, item := range response.Inventory {
		wire.Inventory = append(wire.Inventory, toSetupEvidence(item))
	}
	for _, status := range response.InventoryStatus {
		wire.InventoryStatus = append(wire.InventoryStatus, &workflowsv1.TestSetupInventoryStatus{Category: status.Category, Status: status.Status, Count: int32(status.Count)})
	}
	for _, hit := range response.Results {
		candidate := &workflowsv1.TestSetupCandidate{Id: hit.ID, Scenario: hit.Scenario, Title: hit.Title, Summary: hit.Summary, Path: hit.Path, Order: hit.Order, Phase: hit.Phase, ExecutionMode: hit.ExecutionMode, Reset_: hit.Reset, FixtureRefs: hit.FixtureRefs, SetupDependencies: hit.SetupDependencies, Score: hit.Score, Attestation: hit.Attestation, TestHealth: hit.TestHealth, RuntimeObserved: hit.RuntimeObserved, MockFakeStatus: hit.MockFakeStatus}
		for _, e := range hit.Evidence {
			candidate.Evidence = append(candidate.Evidence, toSetupEvidence(e))
		}
		wire.Results = append(wire.Results, candidate)
	}
	return connect.NewResponse(wire), nil
}

func toSetupEvidence(e internalsearch.SetupEvidence) *workflowsv1.TestSetupEvidence {
	return &workflowsv1.TestSetupEvidence{Path: e.Path, Sha256: e.SHA256, Role: e.Role, Relationship: e.Relationship, Basis: e.Basis}
}

func toProtoResult(result internalsearch.Result) *workflowsv1.WorkflowSearchResult {
	return &workflowsv1.WorkflowSearchResult{
		Id:                   result.ID,
		LeafType:             result.LeafType,
		AssetType:            string(result.Asset.Type),
		Role:                 string(result.Asset.Role),
		Title:                result.Title,
		Snippet:              result.Snippet,
		Path:                 result.Asset.Path,
		Score:                result.Score,
		Runnable:             result.Runnable,
		Mutating:             result.Mutating,
		RequiresConfirmation: result.RequiresConfirmation,
		RequiresIsolation:    result.RequiresIsolation,
		SafetySummary:        result.SafetySummary,
		RequirementIds:       result.RequirementIDs,
		Selectors:            result.SelectorRefs,
		Routes:               result.RouteRefs,
		Labels:               result.LabelPairs,
		DependencyPaths:      result.DependencyPaths,
		Guardrails:           result.Guardrails,
	}
}
