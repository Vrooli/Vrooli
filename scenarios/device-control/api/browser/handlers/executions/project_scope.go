package executions

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func deniedProject() error {
	return connect.NewError(connect.CodePermissionDenied, errors.New("execution project scope denied"))
}

// Every execution lookup follows the immutable draft owner or the saved
// workflow index. Neither project IDs in request bodies nor the unscoped
// ad hoc workflow placeholder confer access to an individual run.
func (s *service) workflowProject(ctx context.Context, id uuid.UUID) *uuid.UUID {
	if s.deps.WorkflowIndex == nil || id == uuid.Nil {
		return nil
	}
	index, err := s.deps.WorkflowIndex.GetWorkflow(ctx, id)
	if err != nil || index == nil || index.ID != id {
		return nil
	}
	return index.ProjectID
}

func (s *service) authorizeProject(ctx context.Context, projectID *uuid.UUID, write bool) error {
	if s.deps.ProjectScopes == nil || projectID == nil || *projectID == uuid.Nil {
		return deniedProject()
	}
	authorize := s.deps.ProjectScopes.AuthorizeProjectRead
	if write {
		authorize = s.deps.ProjectScopes.AuthorizeProjectWrite
	}
	if err := authorize(ctx, projectID.String()); err != nil {
		return deniedProject()
	}
	return nil
}

func (s *service) authorizeExecution(ctx context.Context, id uuid.UUID, row *database.ExecutionIndex, write bool) error {
	if !agentaccess.HasBrowserAgentCredentials(ctx) {
		return nil
	}
	if row == nil {
		var err error
		row, err = s.deps.Executor.GetExecution(ctx, id)
		if err != nil {
			return deniedProject()
		}
	}
	if row == nil || row.ID != id {
		return deniedProject()
	}
	project := row.AdhocProjectID
	if project == nil {
		project = s.workflowProject(ctx, row.WorkflowID)
	}
	return s.authorizeProject(ctx, project, write)
}

func (s *service) authorizeList(ctx context.Context, filter, workflowID *uuid.UUID) (*uuid.UUID, error) {
	if !agentaccess.HasBrowserAgentCredentials(ctx) {
		return filter, nil
	}
	if workflowID != nil {
		project := s.workflowProject(ctx, *workflowID)
		if project == nil || (filter != nil && *filter != *project) {
			return nil, deniedProject()
		}
		filter = project
	}
	if err := s.authorizeProject(ctx, filter, false); err != nil {
		return nil, err
	}
	return filter, nil
}
