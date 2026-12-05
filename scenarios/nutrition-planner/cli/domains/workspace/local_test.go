package workspace

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
)

type workspaceClient struct {
	workspaceconnect.WorkspaceServiceClient
	response *workspacev1.ListWorkspacesResponse
	err      error
}

func (c workspaceClient) ListWorkspaces(context.Context, *connect.Request[workspacev1.ListWorkspacesRequest]) (*connect.Response[workspacev1.ListWorkspacesResponse], error) {
	if c.err != nil {
		return nil, c.err
	}
	return connect.NewResponse(c.response), nil
}

func TestResolveLocalIDPrefersInitializedDatasetWithoutExposingOtherChoices(t *testing.T) {
	client := workspaceClient{response: &workspacev1.ListWorkspacesResponse{Workspaces: []*workspacev1.Workspace{
		{Id: "old", Name: "Old kitchen"},
		{Id: "local", Name: "My Nooch workspace"},
	}}}
	id, err := ResolveLocalID(context.Background(), client)
	if err != nil || id != "local" {
		t.Fatalf("ResolveLocalID() = %q, %v", id, err)
	}
}

func TestResolveLocalIDUsesOnlyAvailableLocalDatasetAndReportsMissingState(t *testing.T) {
	for _, item := range []struct {
		name     string
		response *workspacev1.ListWorkspacesResponse
		want     string
	}{
		{name: "legacy install", response: &workspacev1.ListWorkspacesResponse{Workspaces: []*workspacev1.Workspace{{Id: "legacy", Name: "Kitchen"}}}, want: "legacy"},
		{name: "not initialized", response: &workspacev1.ListWorkspacesResponse{}},
	} {
		t.Run(item.name, func(t *testing.T) {
			id, err := ResolveLocalID(context.Background(), workspaceClient{response: item.response})
			if item.want == "" {
				if err == nil {
					t.Fatal("ResolveLocalID() unexpectedly succeeded without a dataset")
				}
				return
			}
			if err != nil || id != item.want {
				t.Fatalf("ResolveLocalID() = %q, %v", id, err)
			}
		})
	}
}

func TestResolveLocalIDPreservesServiceErrors(t *testing.T) {
	_, err := ResolveLocalID(context.Background(), workspaceClient{err: errors.New("workspace service unavailable")})
	if err == nil || err.Error() == "workspace service unavailable" {
		t.Fatalf("ResolveLocalID() error = %v, want wrapped API error", err)
	}
}
