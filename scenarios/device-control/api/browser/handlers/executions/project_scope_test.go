package executions

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/proto"
)

type scopeFixture struct {
	project, workflow uuid.UUID
	writes            int
}

func (f *scopeFixture) AuthorizeProjectRead(ctx context.Context, id string) error {
	if !agentaccess.HasBrowserAgentCredentials(ctx) || id != f.project.String() {
		return errors.New("access denied")
	}
	return nil
}
func (f *scopeFixture) AuthorizeProjectWrite(context.Context, string) error {
	f.writes++
	return errors.New("read only")
}
func (f *scopeFixture) GetWorkflow(_ context.Context, id uuid.UUID) (*database.WorkflowIndex, error) {
	if id != f.workflow {
		return nil, database.ErrNotFound
	}
	return &database.WorkflowIndex{ID: id, ProjectID: &f.project}, nil
}

func TestDelegatedEvidenceFollowsExecutionOwner(t *testing.T) {
	scope := &scopeFixture{project: uuid.New(), workflow: uuid.New()}
	other := uuid.New()
	var filter *uuid.UUID
	index := &database.ExecutionIndex{ID: uuid.New(), WorkflowID: scope.workflow}
	executor := &stubExecutor{
		getFn: func(context.Context, uuid.UUID) (*database.ExecutionIndex, error) { return index, nil },
		listFn: func(_ context.Context, q database.ExecutionQuery) ([]*database.ExecutionIndex, int, error) {
			filter = q.ProjectID
			return nil, 0, nil
		},
	}
	s := &service{deps: Deps{ProjectScopes: scope, WorkflowIndex: scope, Executor: executor}}
	ctx := agentaccess.WithBrowserAgentCredentials(t.Context(), "token", "grant")
	_, err := s.ListExecutions(ctx, connect.NewRequest(&basapi.ListExecutionsRequest{}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = s.ListExecutions(ctx, connect.NewRequest(&basapi.ListExecutionsRequest{ProjectId: proto.String(other.String()), WorkflowId: proto.String(scope.workflow.String())}))
	require.Error(t, err)
	require.Nil(t, filter)
	_, err = s.ListExecutions(ctx, connect.NewRequest(&basapi.ListExecutionsRequest{WorkflowId: proto.String(scope.workflow.String())}))
	require.NoError(t, err)
	require.Equal(t, &scope.project, filter)
	require.NoError(t, s.authorizeExecution(ctx, index.ID, nil, false))
	_, err = s.StopExecution(ctx, connect.NewRequest(&basapi.StopExecutionRequest{ExecutionId: index.ID.String()}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Equal(t, 1, scope.writes)
	index.WorkflowID = uuid.New()
	require.Error(t, s.authorizeExecution(ctx, index.ID, nil, false), "unscoped history is private")
	index.AdhocProjectID = &scope.project
	require.NoError(t, s.authorizeExecution(ctx, index.ID, nil, false))
	index.AdhocProjectID = &other
	for _, read := range []func() error{
		func() error {
			_, err := s.GetExecution(ctx, connect.NewRequest(&basapi.GetExecutionRequest{ExecutionId: index.ID.String()}))
			return err
		},
		func() error {
			_, err := s.GetExecutionTimeline(ctx, connect.NewRequest(&basapi.GetExecutionTimelineRequest{ExecutionId: index.ID.String()}))
			return err
		},
		func() error {
			_, err := s.GetExecutionScreenshots(ctx, connect.NewRequest(&basapi.GetExecutionScreenshotsRequest{ExecutionId: index.ID.String()}))
			return err
		},
		func() error {
			_, err := s.WaitForExecution(ctx, connect.NewRequest(&basapi.WaitForExecutionRequest{ExecutionId: index.ID.String(), TimeoutMs: 100}))
			return err
		},
	} {
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(read()))
	}
}
