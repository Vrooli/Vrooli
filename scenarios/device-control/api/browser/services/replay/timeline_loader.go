package replay

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	basevidence "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"google.golang.org/protobuf/encoding/protojson"
)

// ExecutionRepository supplies the authoritative execution and workflow indexes.
type ExecutionRepository interface {
	GetExecution(ctx context.Context, id uuid.UUID) (*database.ExecutionIndex, error)
	GetWorkflow(ctx context.Context, id uuid.UUID) (*database.WorkflowIndex, error)
}

type TimelineLoader struct {
	repo ExecutionRepository
}

// NewTimelineLoader creates a new TimelineLoader.
func NewTimelineLoader(repo ExecutionRepository) *TimelineLoader {
	return &TimelineLoader{repo: repo}
}

// LoadTimelineProto reads the on-disk proto timeline (preferred) for a given execution.
// Falls back to a minimal proto timeline if no file exists yet.
func (l *TimelineLoader) LoadTimelineProto(ctx context.Context, executionID uuid.UUID) (*bastimeline.ExecutionTimeline, error) {
	execution, err := l.repo.GetExecution(ctx, executionID)
	if err != nil {
		return nil, err
	}

	return loadTimeline(execution)
}

// Use a single index snapshot for the state, artifact location and projection.
func loadTimeline(execution *database.ExecutionIndex) (*bastimeline.ExecutionTimeline, error) {
	if execution == nil {
		return nil, database.ErrNotFound
	}
	pb := &bastimeline.ExecutionTimeline{
		ExecutionId: execution.ID.String(),
		WorkflowId:  execution.WorkflowID.String(),
		Status:      enums.StringToExecutionStatus(execution.Status),
		Progress:    0,
		StartedAt:   autocontracts.TimeToTimestamp(execution.StartedAt),
	}
	if execution.CompletedAt != nil {
		pb.CompletedAt = autocontracts.TimePtrToTimestamp(execution.CompletedAt)
	}

	if strings.TrimSpace(execution.ResultPath) == "" {
		return pb, nil
	}

	timelinePath := filepath.Join(filepath.Dir(execution.ResultPath), "timeline.proto.json")
	raw, err := readArtifactSidecar(timelinePath)
	if os.IsNotExist(err) {
		// Older executions only persisted the proto-aligned result.json. Keep
		// those records readable while timeline.proto.json remains authoritative.
		raw, err = readArtifactSidecar(execution.ResultPath)
	}
	if err != nil {
		if os.IsNotExist(err) {
			return pb, nil
		}
		return nil, fmt.Errorf("read proto timeline: %w", err)
	}
	var parsed bastimeline.ExecutionTimeline
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse proto timeline: %w", err)
	}
	if !matchesExecution(execution, parsed.ExecutionId, parsed.WorkflowId) {
		return nil, fmt.Errorf("timeline identity differs from the execution index")
	}
	redactSensitiveTimelineEntries(parsed.Entries)
	parsed.ExecutionId, parsed.WorkflowId = pb.ExecutionId, pb.WorkflowId
	parsed.Status = pb.Status
	parsed.StartedAt = pb.StartedAt
	parsed.CompletedAt = pb.CompletedAt
	return &parsed, nil
}

// LoadExecutionScreenshots projects screenshot rows from the canonical
// persisted timeline. Legacy executions without timeline.proto.json are read
// through LoadTimelineProto's result.json fallback.
func (l *TimelineLoader) LoadExecutionScreenshots(ctx context.Context, executionID uuid.UUID) ([]*basexecution.ExecutionScreenshot, error) {
	timeline, err := l.LoadTimelineProto(ctx, executionID)
	if err != nil {
		return nil, err
	}

	screenshots := make([]*basexecution.ExecutionScreenshot, 0, len(timeline.GetEntries()))
	for _, entry := range timeline.GetEntries() {
		if entry == nil || entry.GetTelemetry() == nil || entry.GetTelemetry().GetScreenshot() == nil {
			continue
		}
		stepIndex := int32(0)
		if entry.StepIndex != nil {
			stepIndex = *entry.StepIndex
		}
		nodeID := ""
		if entry.NodeId != nil {
			nodeID = *entry.NodeId
		}
		screenshot := &basexecution.ExecutionScreenshot{
			Screenshot: entry.GetTelemetry().GetScreenshot(),
			StepIndex:  stepIndex,
			NodeId:     nodeID,
		}
		if entry.GetAction() != nil && entry.GetAction().GetMetadata() != nil && entry.GetAction().GetMetadata().Label != nil {
			label := strings.TrimSpace(*entry.GetAction().GetMetadata().Label)
			if label != "" {
				screenshot.StepLabel = &label
			}
		}
		if entry.Timestamp != nil {
			screenshot.Timestamp = entry.Timestamp
		}
		screenshots = append(screenshots, screenshot)
	}
	sort.Slice(screenshots, func(i, j int) bool {
		if screenshots[i].StepIndex != screenshots[j].StepIndex {
			return screenshots[i].StepIndex < screenshots[j].StepIndex
		}
		return screenshots[i].NodeId < screenshots[j].NodeId
	})
	return screenshots, nil
}

// An absent identifier in older evidence can be supplied by the index. A
// conflicting identifier must never be reassigned to the requested run.
func matchesExecution(execution *database.ExecutionIndex, id, workflow string) bool {
	return (id == "" || id == execution.ID.String()) && (workflow == "" || workflow == execution.WorkflowID.String())
}

// LoadReplayPackage loads the writer-owned renderer-neutral package. A missing
// package is an expected legacy-execution condition; callers decide whether to
// use their compatible timeline fallback.
func (l *TimelineLoader) LoadReplayPackage(ctx context.Context, executionID uuid.UUID) (*basevidence.ReplayPackage, error) {
	execution, err := l.repo.GetExecution(ctx, executionID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(execution.ResultPath) == "" {
		return nil, os.ErrNotExist
	}
	raw, err := readArtifactSidecar(filepath.Join(filepath.Dir(execution.ResultPath), "evidence.proto.json"))
	if err != nil {
		return nil, err
	}
	var pack basevidence.ReplayPackage
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, &pack); err != nil {
		return nil, fmt.Errorf("parse replay package: %w", err)
	}
	if !matchesExecution(execution, pack.ExecutionId, pack.GetWorkflowId()) || !matchesExecution(execution, pack.GetEvidence().GetExecutionId(), "") {
		return nil, fmt.Errorf("replay package identity differs from the execution index")
	}
	redactSensitiveTimelineEntries(pack.Timeline)
	return &pack, nil
}

func redactSensitiveTimelineEntries(entries []*bastimeline.TimelineEntry) {
	for _, entry := range entries {
		driver.RedactSensitiveTimelineEntry(entry)
	}
}

// LoadTimeline assembles replay-ready timeline data for a given execution.
// Reads execution data from the result JSON file stored on disk.
func (l *TimelineLoader) LoadTimeline(ctx context.Context, executionID uuid.UUID) (*ExecutionTimeline, error) {
	execution, err := l.repo.GetExecution(ctx, executionID)
	if err != nil {
		return nil, err
	}

	pbTimeline, err := loadTimeline(execution)
	if err != nil {
		return nil, fmt.Errorf("read timeline proto: %w", err)
	}
	presentation := BuildExecutionTimelinePresentation(execution, pbTimeline)
	if workflow, workflowErr := l.repo.GetWorkflow(ctx, execution.WorkflowID); workflowErr == nil && workflow != nil {
		loadWorkflowCaptureGeometry(workflow, presentation)
	}
	return presentation, nil
}

func loadWorkflowCaptureGeometry(workflow *database.WorkflowIndex, out *ExecutionTimeline) {
	if workflow == nil || out == nil || strings.TrimSpace(workflow.FilePath) == "" {
		return
	}
	raw, err := os.ReadFile(workflow.FilePath)
	if err != nil {
		return
	}
	var definition basworkflows.WorkflowDefinitionV2
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &definition); err != nil {
		return
	}
	settings := definition.GetSettings()
	if settings == nil {
		return
	}
	if out.ViewportWidth <= 0 {
		out.ViewportWidth = int(settings.GetViewportWidth())
	}
	if out.ViewportHeight <= 0 {
		out.ViewportHeight = int(settings.GetViewportHeight())
	}
	if out.DeviceScaleFactor <= 0 {
		if fingerprint := settings.GetBrowserProfile().GetFingerprint(); fingerprint != nil {
			out.DeviceScaleFactor = fingerprint.GetDeviceScaleFactor()
		}
	}
}
