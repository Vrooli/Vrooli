package executionwriter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	corestorage "github.com/vrooli/api-core/storage"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"google.golang.org/protobuf/encoding/protojson"
)

// getOrCreateTimeline and writeProtoTimelineFile own the durable timeline
// projection. Outcome and telemetry modules only supply entries/logs.
func (r *FileWriter) getOrCreateTimeline(plan contracts.ExecutionPlan) *executionTimelineData {
	key := plan.ExecutionID.String()
	if value, ok := r.timelines.Load(key); ok {
		return value.(*executionTimelineData)
	}
	timeline := &executionTimelineData{pb: &bastimeline.ExecutionTimeline{ExecutionId: plan.ExecutionID.String(), WorkflowId: plan.WorkflowID.String(), Status: basbase.ExecutionStatus_EXECUTION_STATUS_PENDING}}
	r.timelines.Store(key, timeline)
	return timeline
}

func (r *FileWriter) writeProtoTimelineFile(ctx context.Context, executionID uuid.UUID, timeline *executionTimelineData) error {
	if timeline == nil || timeline.pb == nil {
		return nil
	}
	timeline.mu.Lock()
	defer timeline.mu.Unlock()
	path, err := r.executionFile(ctx, executionID, protoTimelineFileName)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create proto timeline directory: %w", err)
	}
	raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(timeline.pb)
	if err != nil {
		return fmt.Errorf("marshal proto timeline: %w", err)
	}
	if err := corestorage.WriteFileAtomic(path, raw, 0o600); err != nil {
		return fmt.Errorf("write proto timeline file: %w", err)
	}
	r.root.RecordWrite(ctx)
	return nil
}
