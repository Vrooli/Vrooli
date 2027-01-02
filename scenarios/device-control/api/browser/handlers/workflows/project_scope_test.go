package workflows

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"google.golang.org/protobuf/proto"
)

type projectGrants struct {
	projectID            string
	reads, writes, opens int
}

func (g *projectGrants) AuthorizeProjectRead(ctx context.Context, id string) error {
	g.reads++
	if !agentaccess.HasBrowserAgentCredentials(ctx) || id != g.projectID {
		return errors.New("cross-project access")
	}
	return nil
}
func (g *projectGrants) AuthorizeProjectWrite(context.Context, string) error {
	g.writes++
	return errors.New("read only")
}
func (g *projectGrants) AuthorizeWorkflowObservation(_ context.Context, url string, n int) (*sessionpermission.ManagedSession, error) {
	g.opens++
	if url != "http://localhost:4123/" || n != 1 {
		return nil, errors.New("restricted target")
	}
	return &sessionpermission.ManagedSession{}, nil
}

func TestDelegatedProjectScopePrecedesEffects(t *testing.T) {
	id, project := uuid.NewString(), uuid.NewString()
	grant := &projectGrants{projectID: project}
	flow := &basworkflows.WorkflowDefinitionV2{Nodes: []*basworkflows.WorkflowNodeV2{{Id: "open", Action: &actions.ActionDefinition{
		Type: actions.ActionType_ACTION_TYPE_NAVIGATE, Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: "http://localhost:4123/"}},
	}}}}
	stored := &basapi.WorkflowSummary{Id: id, ProjectId: project, Version: 2, FlowDefinition: flow}
	catalog := &fakeCatalog{getResp: &basapi.GetWorkflowResponse{Workflow: stored}}
	executor := &fakeExecutor{adhocResp: &basexecution.ExecuteAdhocResponse{ExecutionId: uuid.NewString()}, execResp: &basapi.ExecuteWorkflowResponse{ExecutionId: uuid.NewString()}}
	validator := &fakeValidator{}
	s := &service{deps: Deps{ProjectScopes: grant, Executor: executor, Catalog: catalog, Validator: validator}}
	ctx := agentaccess.WithBrowserAgentCredentials(t.Context(), "identity", "grant")
	_, err := s.ValidateWorkflow(ctx, connect.NewRequest(&basapi.ValidateWorkflowRequest{Workflow: flow, ProjectId: proto.String(uuid.NewString()), BaselineWorkflowId: id, ExpectedVersion: 2}))
	require.Error(t, err)
	require.Zero(t, validator.called)
	_, err = s.ListWorkflows(ctx, connect.NewRequest(&basapi.ListWorkflowsRequest{}))
	require.Error(t, err)
	require.Nil(t, catalog.lastListReq)
	_, err = s.CreateWorkflow(ctx, connect.NewRequest(&basapi.CreateWorkflowRequest{ProjectId: project, Name: "test", AiPrompt: "external work"}))
	require.Error(t, err)
	require.Zero(t, grant.writes)
	_, err = s.UpdateWorkflow(ctx, connect.NewRequest(&basapi.UpdateWorkflowRequest{WorkflowId: proto.String(id), ExpectedVersion: 2, FlowDefinition: flow}))
	require.Error(t, err)
	require.Equal(t, 1, grant.writes)
	require.Nil(t, catalog.lastUpdate)
	_, err = s.ExecuteWorkflow(ctx, connect.NewRequest(&basapi.ExecuteWorkflowRequest{WorkflowId: id, WorkflowVersion: proto.Int32(1)}))
	require.Error(t, err)
	require.Nil(t, executor.lastExecReq)
	_, err = s.ExecuteWorkflow(ctx, connect.NewRequest(&basapi.ExecuteWorkflowRequest{WorkflowId: id, WorkflowVersion: proto.Int32(2)}))
	require.NoError(t, err)
	require.NotNil(t, executor.lastExecOpts.ManagedSession)
	require.Equal(t, project, executor.lastExecOpts.ReviewedWorkflow.ProjectId)
	draft := &basexecution.ExecuteAdhocRequest{ProjectId: &project, FlowDefinition: flow}
	for name, alter := range map[string]func(*basexecution.ExecuteAdhocRequest){
		"ownerless":     func(r *basexecution.ExecuteAdhocRequest) { r.ProjectId = nil },
		"other project": func(r *basexecution.ExecuteAdhocRequest) { r.ProjectId = proto.String(uuid.NewString()) },
		"other target": func(r *basexecution.ExecuteAdhocRequest) {
			r.FlowDefinition.Nodes[0].Action.GetNavigate().Url = "https://other.invalid/"
		},
		"session": func(r *basexecution.ExecuteAdhocRequest) {
			r.Parameters = &basexecution.ExecutionParameters{SessionProfileId: proto.String(uuid.NewString())}
		},
		"file root": func(r *basexecution.ExecuteAdhocRequest) {
			r.Parameters = &basexecution.ExecutionParameters{ProjectRoot: proto.String("/tmp")}
		},
		"seed": func(r *basexecution.ExecuteAdhocRequest) {
			r.Options = &basexecution.ExecuteWorkflowOptions{SeedMode: "needs-applying"}
		},
		"state": func(r *basexecution.ExecuteAdhocRequest) {
			r.Parameters = &basexecution.ExecutionParameters{SaveSessionProfileId: proto.String(uuid.NewString())}
		},
		"hidden mutation": func(r *basexecution.ExecuteAdhocRequest) {
			r.FlowDefinition.Nodes[0].Action.Params = &actions.ActionDefinition_Click{Click: &actions.ClickParams{}}
		},
		"destructive": func(r *basexecution.ExecuteAdhocRequest) {
			r.FlowDefinition.Metadata = &basworkflows.WorkflowMetadataV2{ExecutionMode: basworkflows.ExecutionMode_EXECUTION_MODE_DESTRUCTIVE}
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := proto.Clone(draft).(*basexecution.ExecuteAdhocRequest)
			alter(req)
			_, err := s.ExecuteAdhocWorkflow(ctx, connect.NewRequest(req))
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.Nil(t, executor.lastAdhocReq)
		})
	}
	_, err = s.ExecuteAdhocWorkflow(ctx, connect.NewRequest(draft))
	require.NoError(t, err)
	require.NotNil(t, executor.lastAdhocOpts.ManagedSession)
	require.Equal(t, project, executor.lastAdhocReq.GetProjectId())
	require.Equal(t, 1, grant.writes)
}
