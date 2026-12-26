package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	autoengine "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func (s *WorkflowService) CheckHealth() string {
	ok, err := s.CheckAutomationHealth(context.Background())
	if err != nil || !ok {
		if s.log != nil && err != nil {
			s.log.WithError(err).Warn("Automation engine health check failed")
		}
		return "degraded"
	}

	return "healthy"
}

// CreateProject creates a new project index row and persists proto metadata to disk.
func (s *WorkflowService) CreateProject(ctx context.Context, project *database.ProjectIndex, description string) error {
	now := time.Now().UTC()
	project.CreatedAt = now
	project.UpdatedAt = now
	if err := s.repo.CreateProject(ctx, project); err != nil {
		return err
	}
	return persistProjectProto(project, description)
}

// GetProject gets a project by ID
func (s *WorkflowService) GetProject(ctx context.Context, id uuid.UUID) (*database.ProjectIndex, error) {
	return s.repo.GetProject(ctx, id)
}

// GetProjectByName gets a project by name
func (s *WorkflowService) GetProjectByName(ctx context.Context, name string) (*database.ProjectIndex, error) {
	return s.repo.GetProjectByName(ctx, name)
}

// GetProjectByFolderPath gets a project by folder path
func (s *WorkflowService) GetProjectByFolderPath(ctx context.Context, folderPath string) (*database.ProjectIndex, error) {
	return s.repo.GetProjectByFolderPath(ctx, folderPath)
}

// UpdateProject updates a project
func (s *WorkflowService) UpdateProject(ctx context.Context, project *database.ProjectIndex, description string) error {
	project.UpdatedAt = time.Now().UTC()
	if err := s.repo.UpdateProject(ctx, project); err != nil {
		return err
	}
	return persistProjectProto(project, description)
}

// DeleteProject deletes a project and all its workflows.
// If deleteFiles is true, it also deletes project files from disk:
// - The workflows/ directory
// - The .bas/ directory (import manifest, etc.)
// - The project.bas.json file
// The project folder itself is preserved.
func (s *WorkflowService) DeleteProject(ctx context.Context, id uuid.UUID, deleteFiles bool) error {
	// Get project first if we need to delete files
	var project *database.ProjectIndex
	if deleteFiles {
		var err error
		project, err = s.repo.GetProject(ctx, id)
		if err != nil {
			// If project not found, nothing to delete from disk
			if err == database.ErrNotFound {
				return s.repo.DeleteProject(ctx, id)
			}
			return err
		}
	}

	// Delete from database
	if err := s.repo.DeleteProject(ctx, id); err != nil {
		return err
	}

	// Delete files if requested
	if deleteFiles && project != nil && project.FolderPath != "" {
		s.deleteProjectFiles(project)
	}

	return nil
}

// deleteProjectFiles removes BAS-related files from the project folder.
// It deletes:
// - {project}/workflows/ directory
// - {project}/.bas/ directory
// - {project}/project.bas.json file
func (s *WorkflowService) deleteProjectFiles(project *database.ProjectIndex) {
	if project == nil || project.FolderPath == "" {
		return
	}

	// Delete workflows directory
	workflowsDir := ProjectWorkflowsDir(project)
	if err := os.RemoveAll(workflowsDir); err != nil && !os.IsNotExist(err) {
		s.log.WithError(err).WithField("path", workflowsDir).Warn("Failed to delete workflows directory")
	}

	// Delete .bas directory
	basDir := filepath.Join(project.FolderPath, ".bas")
	if err := os.RemoveAll(basDir); err != nil && !os.IsNotExist(err) {
		s.log.WithError(err).WithField("path", basDir).Warn("Failed to delete .bas directory")
	}

	// Delete project.json
	projectFile := filepath.Join(project.FolderPath, projectMetadataFileName)
	if err := os.Remove(projectFile); err != nil && !os.IsNotExist(err) {
		s.log.WithError(err).WithField("path", projectFile).Warn("Failed to delete project.json")
	}

	s.log.WithField("project_id", project.ID).Info("Deleted project files from disk")
}

// ListProjects lists all projects
func (s *WorkflowService) ListProjects(ctx context.Context, limit, offset int) ([]*database.ProjectIndex, error) {
	return s.repo.ListProjects(ctx, limit, offset)
}

// GetProjectStats gets statistics for a project
func (s *WorkflowService) GetProjectStats(ctx context.Context, projectID uuid.UUID) (*database.ProjectStats, error) {
	return s.repo.GetProjectStats(ctx, projectID)
}

func (s *WorkflowService) GetProjectsStats(ctx context.Context, projectIDs []uuid.UUID) (map[uuid.UUID]*database.ProjectStats, error) {
	return s.repo.GetProjectsStats(ctx, projectIDs)
}

// ListWorkflowsByProject lists workflows for a specific project
func (s *WorkflowService) ListWorkflowsByProject(ctx context.Context, projectID uuid.UUID, limit, offset int) ([]*database.WorkflowIndex, error) {
	if err := s.syncProjectWorkflows(ctx, projectID); err != nil {
		return nil, err
	}
	return s.repo.ListWorkflowsByProject(ctx, projectID, limit, offset)
}

// CheckAutomationHealth reports whether the configured automation engine is reachable.
func (s *WorkflowService) CheckAutomationHealth(ctx context.Context) (bool, error) {
	if s == nil {
		return false, errors.New("workflow service not configured")
	}

	engineName := autoengine.FromEnv().Resolve("")
	factory := s.engineFactory

	if factory == nil {
		return false, errors.New("canonical automation engine factory is not configured")
	}

	eng, err := factory.Resolve(ctx, engineName)
	if err != nil {
		return false, err
	}
	if _, err := eng.Capabilities(ctx); err != nil {
		return false, err
	}
	return true, nil
}
