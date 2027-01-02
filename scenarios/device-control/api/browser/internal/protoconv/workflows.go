package protoconv

import (
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	workflowvalidator "github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// WorkflowValidationResultToProto converts validator.Result to proto.
func WorkflowValidationResultToProto(result *workflowvalidator.Result) *basapi.WorkflowValidationResult {
	if result == nil {
		return nil
	}
	issueToProto := func(issue workflowvalidator.Issue) *basapi.WorkflowValidationIssue {
		return &basapi.WorkflowValidationIssue{
			Severity: enums.StringToValidationSeverity(string(issue.Severity)),
			Code:     issue.Code,
			Message:  issue.Message,
			NodeId:   issue.NodeID,
			NodeType: enums.StringToActionType(issue.NodeType),
			Field:    issue.Field,
			Pointer:  issue.Pointer,
			Hint:     issue.Hint,
		}
	}

	errors := make([]*basapi.WorkflowValidationIssue, 0, len(result.Errors))
	for _, e := range result.Errors {
		errors = append(errors, issueToProto(e))
	}
	warnings := make([]*basapi.WorkflowValidationIssue, 0, len(result.Warnings))
	for _, w := range result.Warnings {
		warnings = append(warnings, issueToProto(w))
	}

	return &basapi.WorkflowValidationResult{
		Valid:    result.Valid,
		Errors:   errors,
		Warnings: warnings,
		Stats: &basapi.WorkflowValidationStats{
			NodeCount:            int32(result.Stats.NodeCount),
			EdgeCount:            int32(result.Stats.EdgeCount),
			SelectorCount:        int32(result.Stats.SelectorCount),
			UniqueSelectorCount:  int32(result.Stats.UniqueSelectorCount),
			ElementWaitCount:     int32(result.Stats.ElementWaitCount),
			HasMetadata:          result.Stats.HasMetadata,
			HasExecutionViewport: result.Stats.HasExecutionViewport,
		},
		SchemaVersion: result.SchemaVersion,
		CheckedAt:     timestamppb.New(result.CheckedAt),
		DurationMs:    result.DurationMs,
	}
}
