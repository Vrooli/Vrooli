package codefacts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"connectrpc.com/connect"
	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	factsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts/facts_v1connect"
)

type fixedResolver string

func (r fixedResolver) ResolveScenarioURLDefault(_ context.Context, scenario string) (string, error) {
	if scenario != Scenario {
		return "", nil
	}
	return string(r), nil
}

type failingResolver struct{ err error }

func (r failingResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return "", r.err
}

type describeService struct {
	factsconnect.UnimplementedCodeFactsServiceHandler
	t *testing.T
}

func newTestClient(t *testing.T, baseURLSuffix string) Client {
	t.Helper()
	mux := http.NewServeMux()
	path, handler := factsconnect.NewCodeFactsServiceHandler(describeService{t: t})
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return Client{Resolver: fixedResolver(server.URL + baseURLSuffix), HTTPClient: server.Client()}
}

func (s describeService) DescribeCodeFacts(_ context.Context, req *connect.Request[factsv1.DescribeCodeFactsRequest]) (*connect.Response[factsv1.CodeFactsReport], error) {
	wantFamilies := []factsv1.FactFamily{
		factsv1.FactFamily_FACT_FAMILY_SURFACES,
		factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS,
	}
	if req.Msg.GetTarget().GetScenario() != "demo" || !slices.Equal(req.Msg.GetInclude(), wantFamilies) || !req.Msg.GetUseCache() {
		s.t.Errorf("request changed in shared client: %v", req.Msg)
	}
	return connect.NewResponse(&factsv1.CodeFactsReport{Warnings: []*factsv1.Warning{{Code: "kept"}}}), nil
}

func (s describeService) DescribeFleetImports(_ context.Context, req *connect.Request[factsv1.DescribeFleetImportsRequest]) (*connect.Response[factsv1.DescribeFleetImportsResponse], error) {
	if len(req.Msg.GetScenarios()) != 1 || req.Msg.GetScenarios()[0] != "demo" || req.Msg.GetLimit() != 12 || !req.Msg.GetUseCache() {
		s.t.Errorf("fleet request changed in shared client: %v", req.Msg)
	}
	return connect.NewResponse(&factsv1.DescribeFleetImportsResponse{Results: []*factsv1.CodeFactsResult{{Scenario: "demo"}}}), nil
}

func (s describeService) CheckProtoAdoption(_ context.Context, req *connect.Request[factsv1.CheckProtoAdoptionRequest]) (*connect.Response[factsv1.ProofReport], error) {
	if req.Msg.GetTarget().GetScenario() != "demo" {
		s.t.Errorf("proto proof target changed in shared client: %v", req.Msg)
	}
	return connect.NewResponse(&factsv1.ProofReport{}), nil
}

func (s describeService) CheckEndpointProof(_ context.Context, req *connect.Request[factsv1.CheckEndpointProofRequest]) (*connect.Response[factsv1.ProofReport], error) {
	if req.Msg.GetTarget().GetScenario() != "demo" || !slices.Equal(req.Msg.GetEndpointIds(), []string{"api.read"}) {
		s.t.Errorf("endpoint proof request changed in shared client: %v", req.Msg)
	}
	return connect.NewResponse(&factsv1.ProofReport{}), nil
}

func TestClientDescribePreservesRequestAndReport(t *testing.T) {
	request := SurfaceInventoryRequest(&factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "demo"}, true)
	report, err := newTestClient(t, "/").Describe(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.GetWarnings()) != 1 || report.GetWarnings()[0].GetCode() != "kept" {
		t.Fatalf("report = %v, want response payload preserved", report)
	}
}

func TestSurfaceRequestIncludesOnlySurfaceFamily(t *testing.T) {
	target := &factsv1.CodeTarget{Path: "/repo/scenarios/demo"}
	request := SurfaceRequest(target, false)
	if request.GetTarget() != target || !slices.Equal(request.GetInclude(), []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES}) || request.GetUseCache() {
		t.Fatalf("surface request = %v", request)
	}
}

func TestClientDescribeClassifiesResolverErrors(t *testing.T) {
	want := errors.New("resolver unavailable")
	_, err := (Client{Resolver: failingResolver{err: want}}).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{})
	var resolutionError *ResolutionError
	if !errors.As(err, &resolutionError) || !errors.Is(err, want) {
		t.Fatalf("error = %v, want a ResolutionError wrapping %v", err, want)
	}
}

func TestClientDescribeFleetImportsPreservesResponse(t *testing.T) {
	response, err := newTestClient(t, "").DescribeFleetImports(context.Background(), &factsv1.DescribeFleetImportsRequest{
		Scenarios: []string{"demo"}, Limit: 12, UseCache: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.GetResults()) != 1 || response.GetResults()[0].GetScenario() != "demo" {
		t.Fatalf("response = %v, want fleet result preserved", response)
	}
}

func TestClientProofRequestsPreserveTargets(t *testing.T) {
	client := newTestClient(t, "")
	target := &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "demo"}
	if _, err := client.CheckProtoAdoption(context.Background(), &factsv1.CheckProtoAdoptionRequest{Target: target}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CheckEndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{Target: target, EndpointIds: []string{"api.read"}}); err != nil {
		t.Fatal(err)
	}
}
