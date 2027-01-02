package food

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture"
	captureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture/capture_v1connect"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspacerpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
)

type foodFlowServer struct {
	captureconnect.UnimplementedCaptureServiceHandler
	workspacerpc.UnimplementedWorkspaceServiceHandler
	searchRequests []*capturev1.SearchFoodsRequest
	reviewRequests []*capturev1.ReviewFoodRequest
	saveRequests   []*capturev1.SaveFoodRequest
}

func (s *foodFlowServer) ListWorkspaces(context.Context, *connect.Request[workspacev1.ListWorkspacesRequest]) (*connect.Response[workspacev1.ListWorkspacesResponse], error) {
	return connect.NewResponse(&workspacev1.ListWorkspacesResponse{Workspaces: []*workspacev1.Workspace{{Id: "local-dataset", Name: "Local"}}}), nil
}

func (s *foodFlowServer) SearchFoods(_ context.Context, req *connect.Request[capturev1.SearchFoodsRequest]) (*connect.Response[capturev1.SearchFoodsResponse], error) {
	s.searchRequests = append(s.searchRequests, req.Msg)
	return connect.NewResponse(&capturev1.SearchFoodsResponse{Matches: []*capturev1.FoodMatch{{SourceId: "source-1", Name: "Cooked lentils", Brand: "USDA", DataType: "Foundation"}}}), nil
}

func (s *foodFlowServer) ReviewFood(_ context.Context, req *connect.Request[capturev1.ReviewFoodRequest]) (*connect.Response[capturev1.ReviewFoodResponse], error) {
	s.reviewRequests = append(s.reviewRequests, req.Msg)
	return connect.NewResponse(&capturev1.ReviewFoodResponse{
		ReviewId: "review-1",
		Candidate: &catalogv1.CatalogRevision{
			Name: "Cooked lentils", ServingQuantity: "100", ServingUnit: "g", SourceRef: "https://example.test/food/1",
			Nutrients: []*catalogv1.NutrientValue{{NutrientId: "protein", Amount: "9", Unit: "g", Basis: "100", BasisUnit: "g", Evidence: "source"}},
		},
		SourceVersion: "2026-12", ObservedAt: "2026-12-10T00:00:00Z", Warnings: []string{"One nutrient is unreported."},
	}), nil
}

func (s *foodFlowServer) SaveFood(_ context.Context, req *connect.Request[capturev1.SaveFoodRequest]) (*connect.Response[capturev1.SaveFoodResponse], error) {
	s.saveRequests = append(s.saveRequests, req.Msg)
	return connect.NewResponse(&capturev1.SaveFoodResponse{Revision: &catalogv1.CatalogRevision{Id: "food-1", Revision: 3, Name: "Cooked lentils"}}), nil
}

func TestFoodSearchReviewSaveCLISequence(t *testing.T) {
	fixture := &foodFlowServer{}
	_, captureHandler := captureconnect.NewCaptureServiceHandler(fixture)
	_, workspaceHandler := workspacerpc.NewWorkspaceServiceHandler(fixture)
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "WorkspaceService") {
			workspaceHandler.ServeHTTP(w, r)
			return
		}
		captureHandler.ServeHTTP(w, r)
	}))
	group, err := Register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	groups := []cliapp.SubcommandGroup{group}

	search := cliapptest.FindCommand(t, groups, "food", "search")
	searchOutput, err := cliapptest.RunCommand(t, search, core, "--query", "cooked lentils")
	if err != nil || !strings.Contains(searchOutput, "source-1") || !strings.Contains(searchOutput, "Cooked lentils") {
		t.Fatalf("food search = %q, %v", searchOutput, err)
	}
	if len(fixture.searchRequests) != 1 || fixture.searchRequests[0].WorkspaceId != "local-dataset" || fixture.searchRequests[0].Query != "cooked lentils" {
		t.Fatalf("unexpected search request: %+v", fixture.searchRequests)
	}

	review := cliapptest.FindCommand(t, groups, "food", "review")
	reviewOutput, err := cliapptest.RunCommand(t, review, core, "--source-id", "source-1")
	if err != nil || !strings.Contains(reviewOutput, "Review review-1") || !strings.Contains(reviewOutput, "protein: 9 g per 100 g") || !strings.Contains(reviewOutput, "One nutrient is unreported.") || !strings.Contains(reviewOutput, "food save --review-id 'review-1'") {
		t.Fatalf("food review = %q, %v", reviewOutput, err)
	}
	if len(fixture.reviewRequests) != 1 || fixture.reviewRequests[0].WorkspaceId != "local-dataset" || fixture.reviewRequests[0].SourceId != "source-1" {
		t.Fatalf("unexpected review request: %+v", fixture.reviewRequests)
	}

	save := cliapptest.FindCommand(t, groups, "food", "save")
	saveOutput, err := cliapptest.RunCommand(t, save, core, "--review-id", "review-1")
	if err != nil || !strings.Contains(saveOutput, "Saved food food-1 — Cooked lentils [revision=3]") || !strings.Contains(saveOutput, "--food-id 'food-1' --food-revision 3") {
		t.Fatalf("food save = %q, %v", saveOutput, err)
	}
	if len(fixture.saveRequests) != 1 || fixture.saveRequests[0].WorkspaceId != "local-dataset" || fixture.saveRequests[0].ReviewId != "review-1" {
		t.Fatalf("unexpected save request: %+v", fixture.saveRequests)
	}
}
