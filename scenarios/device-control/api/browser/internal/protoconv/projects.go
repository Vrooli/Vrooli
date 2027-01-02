package protoconv

import (
	"github.com/google/uuid"
	basprojects "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/projects"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

// ProjectStatsToProto binds statistics to the requested project. A missing
// aggregate still has an identity, including for an empty project.
func ProjectStatsToProto(id uuid.UUID, stats *database.ProjectStats) *basprojects.ProjectStats {
	pb := &basprojects.ProjectStats{ProjectId: id.String()}
	if stats != nil && stats.ProjectID == id {
		pb.WorkflowCount = int32(stats.WorkflowCount)
		pb.ExecutionCount = int32(stats.ExecutionCount)
		pb.LastExecution = autocontracts.TimePtrToTimestamp(stats.LastExecution)
	}
	return pb
}
