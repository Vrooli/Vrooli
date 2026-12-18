package workflow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/proto"
)

// GetWorkflow implements automation/executor.WorkflowResolver. It is the
// executor's hot path during a run; we deliberately do NOT trigger a
// filesystem sync here. API writers keep the canonical .workflow.json
// file in lockstep with the DB index, so the row already points at the
// freshest content. The previous always-sync pattern raced with
// in-flight updates and caused the executor to load stale workflow
// definitions ("navigate to http://localhost/" instead of the latest URL).
func (s *WorkflowService) GetWorkflow(ctx context.Context, workflowID uuid.UUID) (*basapi.WorkflowSummary, error) {
	index, err := s.repo.GetWorkflow(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	return s.hydrateWorkflowSummary(ctx, index)
}

// GetWorkflowVersion implements automation/executor.WorkflowResolver.
func (s *WorkflowService) GetWorkflowVersion(ctx context.Context, workflowID uuid.UUID, version int) (*basapi.WorkflowSummary, error) {
	index, err := s.repo.GetWorkflow(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	if index.ProjectID == nil {
		return nil, fmt.Errorf("%w: workflow has no project", ErrWorkflowRestoreProjectMismatch)
	}
	project, err := s.repo.GetProject(ctx, *index.ProjectID)
	if err != nil {
		return nil, err
	}

	ver, err := getWorkflowVersion(ctx, project, workflowID, int32(version))
	if err != nil {
		return nil, err
	}

	// Base the version summary off the current workflow so metadata is retained.
	current, err := s.hydrateWorkflowSummary(ctx, index)
	if err != nil {
		return nil, err
	}
	out := proto.Clone(current).(*basapi.WorkflowSummary)
	out.Version = ver.Version
	out.FlowDefinition = ver.FlowDefinition
	if ver.CreatedAt != nil {
		out.UpdatedAt = ver.CreatedAt
	}
	if strings.TrimSpace(ver.ChangeDescription) != "" {
		out.LastChangeDescription = ver.ChangeDescription
	}
	if strings.TrimSpace(ver.CreatedBy) != "" {
		out.CreatedBy = ver.CreatedBy
	}
	return out, nil
}

// GetWorkflowByProjectPath resolves persisted children under workflows/.
// A project-independent or unindexed ad hoc call uses its explicit source
// root. A failed lookup must never change the selected project.
func (s *WorkflowService) GetWorkflowByProjectPath(ctx context.Context, callingWorkflowID uuid.UUID, workflowPath string, projectRoot string) (*basapi.WorkflowSummary, error) {
	rel, err := validateAndNormalizePath(workflowPath)
	if err != nil {
		return nil, err
	}
	var projectID uuid.UUID
	if s.repo != nil {
		caller, err := s.repo.GetWorkflow(ctx, callingWorkflowID)
		if err != nil && !errors.Is(err, database.ErrNotFound) {
			return nil, err
		}
		if caller != nil && caller.ProjectID != nil {
			project, err := s.repo.GetProject(ctx, *caller.ProjectID)
			if err != nil {
				return nil, err
			}
			if project == nil || project.ID != *caller.ProjectID {
				return nil, database.ErrNotFound
			}
			projectID = project.ID
			projectRoot = project.FolderPath
			rel = filepath.Join(workflowDirectoryName, rel)
		}
	}
	if projectRoot == "" {
		return nil, database.ErrNotFound
	}
	return readWorkflowAt(ctx, projectRoot, rel, projectID, uuid.Nil)
}

// validateAndNormalizePath validates and normalizes a workflow path.
func validateAndNormalizePath(workflowPath string) (string, error) {
	trimmed := strings.TrimSpace(workflowPath)
	if trimmed == "" {
		return "", fmt.Errorf("workflow path is required")
	}
	trimmed = strings.TrimPrefix(trimmed, "/")
	rel := filepath.Clean(filepath.FromSlash(trimmed))
	if rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("invalid workflow path: %q", workflowPath)
	}
	return rel, nil
}
