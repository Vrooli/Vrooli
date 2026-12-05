package workspace

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
)

type handlers struct {
	client workspaceconnect.WorkspaceServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: workspaceconnect.NewWorkspaceServiceClient(httpClient, baseURL)}
}

func (h *handlers) listCall(ctx cliapp.OperationContext) (*workspacev1.ListWorkspacesResponse, error) {
	resp, err := h.client.ListWorkspaces(context.Background(), connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list workspaces", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no workspace response")
	}
	return resp.Msg, nil
}

func (h *handlers) listReport(_ cliapp.OperationContext, msg *workspacev1.ListWorkspacesResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.Workspaces))
	for _, item := range msg.Workspaces {
		if item == nil {
			continue
		}
		results = append(results, fmt.Sprintf("%s — %s [revision=%d]", item.Id, item.Name, item.Revision))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found %d workspace(s).", len(msg.Workspaces))}, ResultsHeading: "Workspaces", Results: results}
}
