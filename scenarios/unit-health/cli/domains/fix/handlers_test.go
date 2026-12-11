package fix

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	cliapptest "github.com/vrooli/cli-core/cliapptest"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
)

type fixClientStub struct {
	previewRequest *scenariovalidationv1.FixRequest
	applyRequest   *scenariovalidationv1.FixRequest
	response       *scenariovalidationv1.FixResponse
	err            error
}

func (c *fixClientStub) ValidateScenario(context.Context, *connect.Request[scenariovalidationv1.ValidateScenarioRequest]) (*connect.Response[scenariovalidationv1.ValidateScenarioResponse], error) {
	return nil, nil
}

func (c *fixClientStub) ValidateTarget(context.Context, *connect.Request[scenariovalidationv1.ValidateTargetRequest]) (*connect.Response[scenariovalidationv1.ValidateTargetResponse], error) {
	return nil, nil
}

func (c *fixClientStub) DescribeProvider(context.Context, *connect.Request[scenariovalidationv1.DescribeProviderRequest]) (*connect.Response[scenariovalidationv1.DescribeProviderResponse], error) {
	return nil, nil
}

func (c *fixClientStub) PreviewFix(_ context.Context, request *connect.Request[scenariovalidationv1.FixRequest]) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	c.previewRequest = request.Msg
	if c.err != nil {
		return nil, c.err
	}
	return connect.NewResponse(c.response), nil
}

func (c *fixClientStub) ApplyFix(_ context.Context, request *connect.Request[scenariovalidationv1.FixRequest]) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	c.applyRequest = request.Msg
	if c.err != nil {
		return nil, c.err
	}
	return connect.NewResponse(c.response), nil
}

var _ scenariovalidationconnect.ScenarioValidationServiceClient = (*fixClientStub)(nil)

func TestPreviewAndApplySendSelectedRulesAndRenderOwnerCandidates(t *testing.T) {
	client := &fixClientStub{response: &scenariovalidationv1.FixResponse{
		Scenario:   "unit-health",
		Candidates: []*scenariovalidationv1.FixCandidate{{RuleId: "COVERAGE_COMMITMENT_BEHIND", FilePath: "scenarios/demo/.vrooli/testing.json", Description: "Raise the committed coverage floor", Applied: true}},
	}}
	h := &handlers{client: client}
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "rules"}}}
	options := cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "unit-health"}, Flags: map[string]string{"rules": " COVERAGE_COMMITMENT_BEHIND, ,OTHER_RULE "}}

	previewCtx, previewOut := cliapptest.NewCapturedRunContext(nil, schema, options)
	if err := h.preview(previewCtx); err != nil {
		t.Fatal(err)
	}
	if client.previewRequest == nil || client.previewRequest.GetScenario() != "unit-health" || strings.Join(client.previewRequest.GetRuleIds(), ",") != "COVERAGE_COMMITMENT_BEHIND,OTHER_RULE" {
		t.Fatalf("preview request = %+v", client.previewRequest)
	}
	if !strings.Contains(previewOut.String(), "Previewed 1 fix candidate(s) for unit-health") || !strings.Contains(previewOut.String(), "COVERAGE_COMMITMENT_BEHIND") {
		t.Fatalf("preview output omitted the candidate or preview status: %s", previewOut.String())
	}

	applyCtx, applyOut := cliapptest.NewCapturedRunContext(nil, schema, options)
	if err := h.apply(applyCtx); err != nil {
		t.Fatal(err)
	}
	if client.applyRequest == nil || client.applyRequest.GetScenario() != "unit-health" || strings.Join(client.applyRequest.GetRuleIds(), ",") != "COVERAGE_COMMITMENT_BEHIND,OTHER_RULE" {
		t.Fatalf("apply request = %+v", client.applyRequest)
	}
	if !strings.Contains(applyOut.String(), "Applied 1 fix candidate(s) for unit-health") {
		t.Fatalf("apply output omitted applied status: %s", applyOut.String())
	}
}

func TestPreviewErrorAndEmptyFixResponseAreExplicit(t *testing.T) {
	h := &handlers{client: &fixClientStub{err: errors.New("service unavailable")}}
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "rules"}}}
	ctx, _ := cliapptest.NewCapturedRunContext(nil, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "unit-health"}})
	if err := h.preview(ctx); err == nil || !strings.Contains(err.Error(), "service unavailable") {
		t.Fatalf("preview error = %v, want service error", err)
	}

	ctx, out := cliapptest.NewCapturedRunContext(nil, cliapp.ArgSchema{}, cliapptest.TestRunContextOptions{})
	if err := renderFix(ctx, &scenariovalidationv1.FixResponse{Scenario: "unit-health"}, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No fix candidates.") {
		t.Fatalf("empty response output = %s", out.String())
	}
	if err := renderFix(ctx, nil, false); err == nil || !strings.Contains(err.Error(), "no fix response") {
		t.Fatalf("nil response error = %v", err)
	}
}

func TestRuleIDsTrimsAndDropsEmptyEntries(t *testing.T) {
	ctx, _ := cliapptest.NewCapturedRunContext(nil, cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "rules"}}}, cliapptest.TestRunContextOptions{Flags: map[string]string{"rules": " A, , B ,, "}})
	if got := strings.Join(ruleIDs(ctx), ","); got != "A,B" {
		t.Fatalf("rule IDs = %q, want A,B", got)
	}
	ctx, _ = cliapptest.NewCapturedRunContext(nil, cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "rules"}}}, cliapptest.TestRunContextOptions{})
	if got := ruleIDs(ctx); got != nil {
		t.Fatalf("empty rule flag = %#v, want nil", got)
	}
}
