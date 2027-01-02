package routines

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/shared"
)

// Service handles routine/workflow import business logic.
type Service struct {
	scanner   shared.DirectoryScanner
	indexer   shared.WorkflowIndexer
	projecter shared.ProjectIndexer
	validator *Validator
	log       *logrus.Logger
}

// NewService creates a new Service.
func NewService(
	scanner shared.DirectoryScanner,
	indexer shared.WorkflowIndexer,
	projecter shared.ProjectIndexer,
	log *logrus.Logger,
) *Service {
	return &Service{
		scanner:   scanner,
		indexer:   indexer,
		projecter: projecter,
		validator: NewValidator(),
		log:       log,
	}
}

// InspectFile inspects a workflow file for import.
func (s *Service) InspectFile(ctx context.Context, projectID uuid.UUID, filePath string) (*InspectRoutineResponse, error) {
	// Validate file path
	if err := s.validator.ValidateFilePath(filePath); err != nil {
		return nil, err
	}

	response := &InspectRoutineResponse{
		FilePath:   filePath,
		Validation: shared.NewValidationSummary(),
	}

	// Check 1: File exists
	exists, err := s.scanner.Exists(ctx, filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to check file: %w", err)
	}
	response.Exists = exists

	if !exists {
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "file_exists",
			Status:      shared.ValidationStatusError,
			Label:       "File not found",
			Description: "The specified file path does not exist.",
		})
		response.Validation.ComputeOverallStatus()
		return response, nil
	}

	response.Validation.AddCheck(shared.ValidationCheck{
		ID:          "file_exists",
		Status:      shared.ValidationStatusPass,
		Label:       "File exists",
		Description: "The specified file path exists on the filesystem.",
	})

	// Check 2: Read file content
	content, err := s.scanner.ReadFile(ctx, filePath)
	if err != nil {
		response.ValidationError = fmt.Sprintf("Failed to read file: %v", err)
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "file_readable",
			Status:      shared.ValidationStatusError,
			Label:       "Cannot read file",
			Description: fmt.Sprintf("Failed to read file contents: %v", err),
		})
		response.Validation.ComputeOverallStatus()
		return response, nil
	}

	response.Validation.AddCheck(shared.ValidationCheck{
		ID:          "file_readable",
		Status:      shared.ValidationStatusPass,
		Label:       "File readable",
		Description: "File contents were successfully read.",
	})

	// Check 3: Validate workflow JSON
	validation, err := s.validator.ValidateWorkflowJSON(content)
	if err != nil {
		response.ValidationError = fmt.Sprintf("Validation error: %v", err)
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "valid_json",
			Status:      shared.ValidationStatusError,
			Label:       "Invalid JSON",
			Description: fmt.Sprintf("File is not valid JSON: %v", err),
		})
		response.Validation.ComputeOverallStatus()
		return response, nil
	}

	response.IsValid = validation.IsValid
	if !validation.IsValid && len(validation.Errors) > 0 {
		response.ValidationError = validation.Errors[0].Message
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "valid_json",
			Status:      shared.ValidationStatusError,
			Label:       "Invalid workflow",
			Description: validation.Errors[0].Message,
		})
	} else {
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "valid_json",
			Status:      shared.ValidationStatusPass,
			Label:       "Valid JSON",
			Description: "File contains valid JSON structure.",
		})
	}

	// Check 4: Has nodes array
	if validation.NodeCount > 0 {
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "has_nodes",
			Status:      shared.ValidationStatusPass,
			Label:       "Has nodes",
			Description: fmt.Sprintf("Workflow contains %d node(s).", validation.NodeCount),
			Context: map[string]any{
				"count": validation.NodeCount,
			},
		})
	} else {
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "has_nodes",
			Status:      shared.ValidationStatusWarn,
			Label:       "No nodes",
			Description: "Workflow has no nodes defined. You may want to add nodes after import.",
		})
	}

	// Check 5: Has start node
	if validation.HasStartNode {
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "has_start_node",
			Status:      shared.ValidationStatusPass,
			Label:       "Has start node",
			Description: "Workflow contains a start or trigger node.",
		})
	} else {
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "has_start_node",
			Status:      shared.ValidationStatusInfo,
			Label:       "No start node",
			Description: "No explicit start/trigger node found. This may be intentional for subflows.",
		})
	}

	// Extract preview
	preview, err := s.validator.ExtractWorkflowPreview(content)
	if err != nil {
		s.log.WithError(err).Debug("Failed to extract workflow preview")
	} else {
		response.Preview = preview
	}

	// Check 6: Already indexed
	// Use the filename to check against existing workflows in the project
	filename := filepath.Base(filePath)
	relPath := filepath.Join(shared.WorkflowsDir, filename)

	existing, err := s.indexer.GetWorkflowByFilePath(ctx, projectID, relPath)
	if err == nil && existing != nil {
		response.AlreadyIndexed = true
		response.IndexedID = existing.ID.String()
		response.Validation.AddCheck(shared.ValidationCheck{
			ID:          "already_indexed",
			Status:      shared.ValidationStatusWarn,
			Label:       "Already indexed",
			Description: "This workflow is already registered. Enable overwrite to replace it.",
			Context: map[string]any{
				"workflow_id": existing.ID.String(),
			},
		})
	}

	response.Validation.ComputeOverallStatus()
	return response, nil
}

// Import imports a workflow file into a project.
func (s *Service) Import(ctx context.Context, projectID uuid.UUID, req *ImportRoutineRequest) (*ImportRoutineResponse, error) {
	// Validate request
	if err := s.validator.ValidateFilePath(req.FilePath); err != nil {
		return nil, err
	}

	// Get project info
	project, err := s.projecter.GetProjectByID(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}

	// Check source file exists
	exists, err := s.scanner.Exists(ctx, req.FilePath)
	if err != nil || !exists {
		return nil, fmt.Errorf("source file does not exist")
	}

	// Read and validate source
	content, err := s.scanner.ReadFile(ctx, req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read source file: %w", err)
	}

	validation, err := s.validator.ValidateWorkflowJSON(content)
	if err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}
	if !validation.IsValid && len(validation.Errors) > 0 {
		return nil, fmt.Errorf("invalid workflow: %s", validation.Errors[0].Message)
	}

	// Extract preview for metadata
	preview, err := s.validator.ExtractWorkflowPreview(content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse workflow: %w", err)
	}

	// Determine destination path
	destFilename := filepath.Base(req.FilePath)
	if req.DestPath != "" {
		destFilename = req.DestPath
		if !strings.HasSuffix(strings.ToLower(destFilename), ".json") {
			destFilename += ".workflow.json"
		}
	}

	// Ensure it ends with .workflow.json
	if !strings.HasSuffix(strings.ToLower(destFilename), ".workflow.json") {
		destFilename = strings.TrimSuffix(destFilename, ".json") + ".workflow.json"
	}

	relPath := filepath.Join(shared.WorkflowsDir, destFilename)
	destPath, err := shared.SafeJoin(project.FolderPath, relPath)
	if err != nil {
		return nil, fmt.Errorf("invalid destination path: %w", err)
	}

	// Check if destination exists
	destExists, _ := s.scanner.Exists(ctx, destPath)
	if destExists && !req.OverwriteIfExists {
		return nil, fmt.Errorf("workflow already exists at destination")
	}

	// Copy file to destination
	if err := s.scanner.CopyFile(ctx, req.FilePath, destPath); err != nil {
		return nil, fmt.Errorf("failed to copy workflow: %w", err)
	}

	// Determine workflow name
	name := preview.Name
	if req.Name != "" {
		name = req.Name
	}
	if name == "" {
		// Use filename without extension
		name = strings.TrimSuffix(destFilename, ".workflow.json")
		name = strings.TrimSuffix(name, ".json")
	}

	// Create or update index
	workflowID := uuid.New()
	if preview.ID != "" {
		if parsed, err := uuid.Parse(preview.ID); err == nil {
			// Check if this ID is already used
			existing, _ := s.indexer.GetWorkflowByID(ctx, parsed)
			if existing == nil {
				workflowID = parsed
			}
		}
	}

	indexData := &shared.WorkflowIndexData{
		ID:          workflowID,
		ProjectID:   projectID,
		Name:        name,
		Description: preview.Description,
		FilePath:    relPath,
		Version:     preview.Version,
		NodeCount:   preview.NodeCount,
		EdgeCount:   preview.EdgeCount,
		Tags:        preview.Tags,
	}

	if err := s.indexer.CreateWorkflowIndex(ctx, projectID, indexData); err != nil {
		// Log but don't fail - the file was copied successfully
		s.log.WithError(err).WithField("workflow_id", workflowID).Warn("Failed to create workflow index")
	}

	response := &ImportRoutineResponse{
		WorkflowID: workflowID.String(),
		Name:       name,
		Path:       relPath,
	}

	// Add warnings from validation
	for _, w := range validation.Warnings {
		response.Warnings = append(response.Warnings, w.Message)
	}

	return response, nil
}
