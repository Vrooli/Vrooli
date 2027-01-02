package workflow

import (
	"context"
	"errors"
	"fmt"
	"time"

	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"

	"github.com/google/uuid"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executionartifactlock"

	basevidence "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/replay"
)

// GetExecutionReplayPackage loads the writer-owned, versioned evidence package.
// It is the only supported consumer-facing replay handoff; callers never
// reconstruct it from BAS result or artifact filesystem paths.
func (s *WorkflowService) GetExecutionReplayPackage(ctx context.Context, executionID uuid.UUID) (*basevidence.ReplayPackage, error) {
	return replay.NewTimelineLoader(s.repo).LoadReplayPackage(ctx, executionID)
}

// GetExecutionScreenshots delegates timeline reads and screenshot projection to
// the canonical export timeline loader.
func (s *WorkflowService) GetExecutionScreenshots(ctx context.Context, executionID uuid.UUID) ([]*basexecution.ExecutionScreenshot, error) {
	return replay.NewTimelineLoader(s.repo).LoadExecutionScreenshots(ctx, executionID)
}

// ExecutionVideoArtifact captures recorded video artifact metadata.
type ExecutionVideoArtifact struct {
	ArtifactID  string         `json:"artifact_id"`
	StorageURL  string         `json:"storage_url,omitempty"`
	ContentType string         `json:"content_type,omitempty"`
	Label       string         `json:"label,omitempty"`
	SizeBytes   *int64         `json:"size_bytes,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
}

// ExecutionFileArtifact captures trace/HAR artifact metadata.
type ExecutionFileArtifact struct {
	ArtifactID  string         `json:"artifact_id"`
	StorageURL  string         `json:"storage_url,omitempty"`
	ContentType string         `json:"content_type,omitempty"`
	Label       string         `json:"label,omitempty"`
	SizeBytes   *int64         `json:"size_bytes,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
}

// GetExecutionVideoArtifacts adapts the canonical artifact catalog to the
// workflow service's public contract.
func (s *WorkflowService) GetExecutionVideoArtifacts(ctx context.Context, executionID uuid.UUID) ([]ExecutionVideoArtifact, error) {
	files, err := s.executionArtifacts(ctx, executionID, "videos")
	if err != nil {
		return nil, err
	}
	videos := make([]ExecutionVideoArtifact, 0, len(files))
	for _, file := range files {
		videos = append(videos, ExecutionVideoArtifact{
			ArtifactID: file.ArtifactID, StorageURL: file.StorageURL, ContentType: file.ContentType,
			Label: file.Label, SizeBytes: &file.SizeBytes, Payload: file.Payload,
		})
	}
	return videos, nil
}

// GetExecutionTraceArtifacts adapts the canonical artifact catalog to the
// workflow service's public contract.
func (s *WorkflowService) GetExecutionTraceArtifacts(ctx context.Context, executionID uuid.UUID) ([]ExecutionFileArtifact, error) {
	return s.workflowFileArtifacts(ctx, executionID, "traces")
}

// GetExecutionHarArtifacts adapts the canonical artifact catalog to the
// workflow service's public contract.
func (s *WorkflowService) GetExecutionHarArtifacts(ctx context.Context, executionID uuid.UUID) ([]ExecutionFileArtifact, error) {
	return s.workflowFileArtifacts(ctx, executionID, "har")
}

func (s *WorkflowService) executionArtifacts(ctx context.Context, executionID uuid.UUID, kind string) ([]replay.ExecutionArtifact, error) {
	root, err := s.executionRoot(ctx)
	if err != nil {
		return nil, err
	}
	return replay.NewArtifactCatalog(root).List(ctx, executionID, kind)
}

func (s *WorkflowService) workflowFileArtifacts(ctx context.Context, executionID uuid.UUID, kind string) ([]ExecutionFileArtifact, error) {
	files, err := s.executionArtifacts(ctx, executionID, kind)
	if err != nil {
		return nil, err
	}
	items := make([]ExecutionFileArtifact, 0, len(files))
	for _, file := range files {
		items = append(items, ExecutionFileArtifact{
			ArtifactID: file.ArtifactID, StorageURL: file.StorageURL, ContentType: file.ContentType,
			Label: file.Label, SizeBytes: &file.SizeBytes, Payload: file.Payload,
		})
	}
	return items, nil
}

func (s *WorkflowService) withExecutionLock(ctx context.Context, id uuid.UUID, write func(context.Context) error) error {
	root, err := s.executionRoot(ctx)
	if err != nil {
		return err
	}
	return executionartifactlock.WithLock(ctx, root, id, write)
}

// UpdateExecutionResult publishes the result path and its current observation counts together.
func (s *WorkflowService) UpdateExecutionResult(ctx context.Context, executionID uuid.UUID, resultPath string, counts database.ExecutionCounts, updatedAt time.Time) error {
	return s.withExecutionLock(ctx, executionID, func(lockCtx context.Context) error {
		return s.repo.UpdateExecutionResult(lockCtx, executionID, resultPath, counts, updatedAt)
	})
}

// Ensure our workflow service satisfies the recorder's minimal interface when used as ExecutionIndexRepository.
var _ executionwriter.ExecutionIndexRepository = (*WorkflowService)(nil)

func (s *WorkflowService) GetExecution(ctx context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	execution, err := s.repo.GetExecution(ctx, id)
	if err != nil || execution == nil || execution.CompletedAt == nil {
		return execution, err
	}
	// A terminal index can precede cleanup. Refresh it only when an active
	// owner still has pending effects, preserving a single lookup on history.
	joined, err := s.joinExecution(ctx, id)
	if err != nil {
		return nil, err
	}
	if joined {
		return s.repo.GetExecution(ctx, id)
	}
	return execution, nil
}

// Ending observation cancels only the read. StopExecution is a separate action.
func (s *WorkflowService) joinExecution(ctx context.Context, id uuid.UUID) (bool, error) {
	value, ok := s.executionCancels.Load(id)
	if !ok {
		return false, nil
	}
	control, valid := value.(executionControl)
	if !valid || control.done == nil {
		return false, errors.New("execution completion owner is invalid")
	}
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-control.done:
		return true, nil
	}
}

// WaitForExecution joins an active runner once. After a restart the index
// alone can attest to a terminal result, never an unfinished run.
func (s *WorkflowService) WaitForExecution(ctx context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("workflow execution service not configured")
	}
	owned, err := s.joinExecution(ctx, id)
	if err != nil {
		return nil, err
	}
	latest, err := s.repo.GetExecution(ctx, id)
	if err != nil {
		return nil, err
	}
	if latest == nil || latest.ID != id {
		return nil, database.ErrNotFound
	}
	if latest.CompletedAt == nil {
		if !owned {
			return nil, fmt.Errorf("execution %s is %s but this API process has no completion owner", id, latest.Status)
		}
		return nil, fmt.Errorf("execution %s runner exited without a persisted terminal result", id)
	}
	return latest, nil
}

func (s *WorkflowService) UpdateExecutionStatus(ctx context.Context, id uuid.UUID, status string, errorMessage *string, completedAt *time.Time, updatedAt time.Time) error {
	return s.persistExecutionStatus(ctx, id, status, errorMessage, completedAt, updatedAt)
}

func (s *WorkflowService) persistExecutionStatus(ctx context.Context, id uuid.UUID, status string, errorMessage *string, completedAt *time.Time, updatedAt time.Time) error {
	return s.withExecutionLock(ctx, id, func(lockCtx context.Context) error {
		return s.repo.UpdateExecutionStatus(lockCtx, id, status, errorMessage, completedAt, updatedAt)
	})
}

func (s *WorkflowService) UpdateExecution(ctx context.Context, execution *database.ExecutionIndex) error {
	if execution == nil || execution.ID == uuid.Nil {
		return errors.New("execution index is nil")
	}
	return s.withExecutionLock(ctx, execution.ID, func(lockCtx context.Context) error {
		return s.repo.UpdateExecution(lockCtx, execution)
	})
}

func (s *WorkflowService) GetExecutionTimelineProto(ctx context.Context, executionID uuid.UUID) (*bastimeline.ExecutionTimeline, error) {
	return replay.NewTimelineLoader(s.repo).LoadTimelineProto(ctx, executionID)
}
