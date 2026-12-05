package workflows

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	workflowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/workflow-health/v1/workflows"
	workflowsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/workflow-health/v1/workflows/workflows_v1connect"
)

type searchContractClient struct {
	workflowsconnect.WorkflowSearchServiceClient
	request *workflowsv1.SearchWorkflowsRequest
	err     error
}

func (c *searchContractClient) SearchWorkflows(_ context.Context, req *connect.Request[workflowsv1.SearchWorkflowsRequest]) (*connect.Response[workflowsv1.SearchWorkflowsResponse], error) {
	c.request = req.Msg
	return connect.NewResponse(&workflowsv1.SearchWorkflowsResponse{
		Scenario: "sample-scenario",
		Query:    req.Msg.Query,
		Total:    1,
		Results: []*workflowsv1.WorkflowSearchResult{{
			Id: "flow-1", LeafType: "workflow.flow", Title: "Create project", Path: "workflows/create.yaml", Score: 0.92,
			Runnable: true, SafetySummary: "read-only", RequirementIds: []string{"REQ-12"}, Guardrails: []string{"preview-first"},
		}},
	}), c.err
}

func searchContext(flags map[string]string, boolFlags map[string]bool, query string, stdout *bytes.Buffer) cliapp.RunContext {
	return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{
			Flags:       []cliapp.Flag{{Name: "scenario"}, {Name: "path"}, {Name: "type"}, {Name: "limit"}, {Name: "include-fragments", Bool: true}},
			Positionals: []cliapp.Positional{{Name: "query"}},
		},
		Flags: flags, BoolFlags: boolFlags, Positionals: map[string]string{"query": query}, Stdout: stdout,
	})
}

func TestSearchForwardsFiltersAndRendersIndependentResultFields(t *testing.T) {
	client := &searchContractClient{}
	h := &handlers{client: client}
	var out bytes.Buffer
	ctx := searchContext(
		map[string]string{"scenario": " sample-scenario ", "path": " /tmp/scenario ", "type": " workflow.flow, workflow.test ", "limit": "7"},
		map[string]bool{"include-fragments": true}, "  create project  ", &out,
	)
	require.NoError(t, h.search(ctx))
	require.Equal(t, &workflowsv1.SearchWorkflowsRequest{
		Scenario: "sample-scenario", Path: "/tmp/scenario", Query: "create project",
		Types: []string{"workflow.flow", "workflow.test"}, IncludeFragments: true, Limit: 7,
	}, client.request)
	for _, expected := range []string{"Found 1 workflow result(s) for sample-scenario", "Create project [workflow.flow score=0.92] workflows/create.yaml", "safety: read-only", "requirements: REQ-12", "guardrails: preview-first"} {
		require.Contains(t, out.String(), expected)
	}
}

func TestSearchRejectsInvalidLimitBeforeRPCAndPreservesOmittedDefault(t *testing.T) {
	for _, value := range []string{"", "0", "-1", "word", "2147483648"} {
		t.Run(value, func(t *testing.T) {
			client := &searchContractClient{}
			err := (&handlers{client: client}).search(searchContext(map[string]string{"limit": value}, nil, "create project", &bytes.Buffer{}))
			require.ErrorContains(t, err, "limit must be a positive integer")
			require.Nil(t, client.request, "invalid limit must not query the catalog")
		})
	}
	client := &searchContractClient{}
	err := (&handlers{client: client}).search(searchContext(nil, nil, "create project", &bytes.Buffer{}))
	require.NoError(t, err)
	require.NotNil(t, client.request)
	require.Zero(t, client.request.Limit, "an omitted limit preserves the server's documented default")
}

func TestSearchRejectsEmptyQueryAndPropagatesSearchFailure(t *testing.T) {
	client := &searchContractClient{}
	h := &handlers{client: client}
	err := h.search(searchContext(nil, nil, "  ", &bytes.Buffer{}))
	require.ErrorContains(t, err, "query is required")
	require.Nil(t, client.request)

	client.err = connect.NewError(connect.CodeUnavailable, errors.New("catalog unavailable"))
	err = h.search(searchContext(nil, nil, "create project", &bytes.Buffer{}))
	require.ErrorContains(t, err, "search workflows for")
	require.ErrorContains(t, err, "catalog unavailable")
}
