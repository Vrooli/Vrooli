package workspace

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
)

// NewClient builds the internal workspace client used to scope API requests.
// Workspace IDs stay an implementation detail of the local dataset and never
// need to appear in normal recipe commands.
func NewClient(core *cliapp.ScenarioApp) workspaceconnect.WorkspaceServiceClient {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return workspaceconnect.NewWorkspaceServiceClient(httpClient, baseURL)
}

// ResolveLocalID returns the one local dataset's internal ID. Older installs
// can contain multiple workspaces, so prefer the automatically initialized
// personal dataset and otherwise use the first locally owned result.
func ResolveLocalID(ctx context.Context, client workspaceconnect.WorkspaceServiceClient) (string, error) {
	resp, err := client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil {
		return "", cliapp.WrapAPIError("resolve local dataset", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return "", fmt.Errorf("server returned no local dataset response")
	}
	var first string
	for _, item := range resp.Msg.Workspaces {
		if item == nil || item.Id == "" {
			continue
		}
		if first == "" {
			first = item.Id
		}
		if item.Name == "My Nooch workspace" {
			return item.Id, nil
		}
	}
	if first == "" {
		return "", fmt.Errorf("local dataset is not initialized; start nutrition-planner once to create it")
	}
	return first, nil
}
