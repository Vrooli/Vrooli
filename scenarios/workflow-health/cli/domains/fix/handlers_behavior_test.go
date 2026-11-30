package fix

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
)

type fixClient struct {
	validationconnect.ScenarioValidationServiceClient
	previewRequest *scenariovalidationv1.FixRequest
	applyRequest   *scenariovalidationv1.FixRequest
	previewResp    *connect.Response[scenariovalidationv1.FixResponse]
	applyResp      *connect.Response[scenariovalidationv1.FixResponse]
	nilResponse    bool
	err            error
}

func (c *fixClient) PreviewFix(_ context.Context, req *connect.Request[scenariovalidationv1.FixRequest]) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	c.previewRequest = req.Msg
	if c.previewResp == nil && c.err == nil && !c.nilResponse {
		return connect.NewResponse(&scenariovalidationv1.FixResponse{Scenario: req.Msg.GetScenario()}), nil
	}
	return c.previewResp, c.err
}

func (c *fixClient) ApplyFix(_ context.Context, req *connect.Request[scenariovalidationv1.FixRequest]) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	c.applyRequest = req.Msg
	if c.applyResp == nil && c.err == nil && !c.nilResponse {
		return connect.NewResponse(&scenariovalidationv1.FixResponse{Scenario: req.Msg.GetScenario()}), nil
	}
	return c.applyResp, c.err
}

func fixContext(flags map[string]string, positional map[string]string, out *bytes.Buffer) cliapp.RunContext {
	return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "apply"}, {Name: "path"}, {Name: "rule"}}, Positionals: []cliapp.Positional{{Name: "scenario"}}},
		Flags:  flags, Positionals: positional, Stdout: out,
	})
}

func TestPreviewMapsRequestAndRendersCandidateAndNextSteps(t *testing.T) {
	client := &fixClient{previewResp: connect.NewResponse(&scenariovalidationv1.FixResponse{
		Scenario: "demo", Messages: []string{"Review the proposed edits."},
		Candidates: []*scenariovalidationv1.FixCandidate{{RuleId: "wf-1", FilePath: "flows/main.yaml", Description: "Add retry", Applied: false}},
	})}
	var out bytes.Buffer
	h := &handlers{client: client}
	err := h.preview(fixContext(map[string]string{"path": "/tmp/demo", "rule": " wf-1, ,wf-2 "}, map[string]string{"scenario": "demo"}, &out))
	require.NoError(t, err)
	require.Equal(t, &scenariovalidationv1.FixRequest{Scenario: "demo", Path: "/tmp/demo", RuleIds: []string{"wf-1", "wf-2"}}, client.previewRequest)
	require.Nil(t, client.applyRequest)
	require.Contains(t, out.String(), "1 workflow fix candidate(s) for demo.")
	require.Contains(t, out.String(), "[preview] wf-1 -> flows/main.yaml - Add retry")
	require.Contains(t, out.String(), "Review the proposed edits.")
	require.Contains(t, out.String(), "workflow-health fix preview demo --apply")
	require.Contains(t, out.String(), "workflow-health validate scenario demo --json")
}

func TestPreviewApplyFlagAndApplyRenderAppliedCandidate(t *testing.T) {
	client := &fixClient{applyResp: connect.NewResponse(&scenariovalidationv1.FixResponse{
		Scenario: "demo", Candidates: []*scenariovalidationv1.FixCandidate{{RuleId: "wf-1", FilePath: "flows/main.yaml", Description: "Add retry", Applied: true}},
	})}
	h := &handlers{client: client}
	var out bytes.Buffer
	require.NoError(t, h.preview(fixContext(map[string]string{"apply": "true"}, map[string]string{"scenario": "demo"}, &out)))
	require.NotNil(t, client.applyRequest)
	require.Nil(t, client.previewRequest)
	require.Contains(t, out.String(), "[applied] wf-1 -> flows/main.yaml - Add retry")
	require.NotContains(t, out.String(), "fix preview demo --apply")

	client = &fixClient{applyResp: connect.NewResponse(&scenariovalidationv1.FixResponse{Scenario: "demo"})}
	out.Reset()
	h = &handlers{client: client}
	require.NoError(t, h.apply(fixContext(nil, map[string]string{"scenario": "demo"}, &out)))
	require.NotNil(t, client.applyRequest)
	require.Contains(t, out.String(), "0 workflow fix candidate(s) for demo.")
	require.NotContains(t, out.String(), "fix preview demo --apply")
}

func TestFixDependencyAndEmptyResponsesReturnErrors(t *testing.T) {
	t.Run("dependency error", func(t *testing.T) {
		client := &fixClient{err: connect.NewError(connect.CodeUnavailable, errors.New("validation service down"))}
		err := (&handlers{client: client}).preview(fixContext(nil, map[string]string{"scenario": "demo"}, &bytes.Buffer{}))
		require.ErrorContains(t, err, "workflow fix for \"demo\"")
		require.ErrorContains(t, err, "validation service down")
		require.NotNil(t, client.previewRequest)
	})
	for _, tc := range []struct {
		name string
		resp *connect.Response[scenariovalidationv1.FixResponse]
	}{
		{name: "nil response", resp: nil},
		{name: "nil message", resp: connect.NewResponse((*scenariovalidationv1.FixResponse)(nil))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fixClient{previewResp: tc.resp, nilResponse: tc.name == "nil response"}
			err := (&handlers{client: client}).preview(fixContext(nil, map[string]string{"scenario": "demo"}, &bytes.Buffer{}))
			require.EqualError(t, err, "server returned no fix response")
			require.NotNil(t, client.previewRequest)
		})
	}
}
