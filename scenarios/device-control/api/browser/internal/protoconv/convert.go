package protoconv

import (
	"errors"
	"strings"

	"github.com/google/uuid"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
)

// ExecutionToProto projects only public lifecycle fields from an indexed run.
// Use this compact receipt for resume and as the base for execution details.
func ExecutionToProto(execution *database.ExecutionIndex) (*basexecution.Execution, error) {
	if execution == nil || execution.ID == uuid.Nil {
		return nil, errors.New("missing execution identity")
	}

	pb := &basexecution.Execution{
		ExecutionId: execution.ID.String(),
		WorkflowId:  execution.WorkflowID.String(),
		Status:      enums.StringToExecutionStatus(execution.Status),
		StartedAt:   autocontracts.TimeToTimestamp(execution.StartedAt),
		CreatedAt:   autocontracts.TimeToTimestamp(execution.CreatedAt),
		UpdatedAt:   autocontracts.TimeToTimestamp(execution.UpdatedAt),
	}

	pb.CompletedAt = autocontracts.TimePtrToTimestamp(execution.CompletedAt)
	if strings.TrimSpace(execution.ErrorMessage) != "" {
		errMsg := execution.ErrorMessage
		pb.Error = &errMsg
	}
	if execution.ResumedFromID != nil {
		resumedFrom := execution.ResumedFromID.String()
		pb.ResumedFrom = &resumedFrom
	}

	return pb, nil
}
