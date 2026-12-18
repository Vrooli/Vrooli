package executionwriter

import (
	"fmt"

	"github.com/google/uuid"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The readable result carries the same typed entries as the authoritative
// timeline, with the artifact payloads left in the timeline and evidence store.
func buildResultManifestPayload(executionID uuid.UUID, result *ExecutionResultData, timeline *executionTimelineData) ([]byte, error) {
	var manifest *bastimeline.ExecutionTimeline
	if timeline != nil {
		timeline.mu.Lock()
		manifest = proto.CloneOf(timeline.pb)
		timeline.mu.Unlock()
	}
	if manifest == nil {
		manifest = &bastimeline.ExecutionTimeline{}
	}
	if manifest.ExecutionId == "" {
		manifest.ExecutionId = executionID.String()
	}
	if result != nil {
		result.mu.Lock()
		workflow, summary := result.WorkflowID, result.Summary
		result.mu.Unlock()
		if manifest.WorkflowId == "" {
			manifest.WorkflowId = workflow
		}
		if summary.TotalSteps > 0 {
			switch {
			case summary.FailedSteps > 0:
				manifest.Status = basbase.ExecutionStatus_EXECUTION_STATUS_FAILED
			case summary.CompletedSteps >= summary.TotalSteps:
				manifest.Status = basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED
			default:
				manifest.Status = basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING
			}
		}
	}
	for _, entry := range manifest.Entries {
		if aggregates := entry.GetAggregates(); aggregates != nil {
			aggregates.Artifacts = nil
		}
	}
	data, err := protojson.MarshalOptions{UseProtoNames: true, Indent: "  "}.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("marshal result manifest: %w", err)
	}
	return data, nil
}
