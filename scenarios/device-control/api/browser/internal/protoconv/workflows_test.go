package protoconv

import (
	"testing"
	"time"

	workflowvalidator "github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
)

func TestWorkflowValidationResultToProto(t *testing.T) {
	now := time.Now()
	result := &workflowvalidator.Result{
		Valid: true,
		Errors: []workflowvalidator.Issue{
			{Severity: workflowvalidator.SeverityError, Code: "E1", Message: "msg"},
		},
		Warnings: []workflowvalidator.Issue{
			{Severity: workflowvalidator.SeverityWarning, Code: "W1", Message: "warn"},
		},
		Stats: workflowvalidator.Stats{
			NodeCount:            1,
			EdgeCount:            2,
			SelectorCount:        3,
			UniqueSelectorCount:  4,
			ElementWaitCount:     5,
			HasMetadata:          true,
			HasExecutionViewport: true,
		},
		SchemaVersion: "workflow_definition_v2",
		CheckedAt:     now,
		DurationMs:    42,
	}

	pb := WorkflowValidationResultToProto(result)
	if pb == nil || len(pb.Errors) != 1 || len(pb.Warnings) != 1 {
		t.Fatalf("unexpected validation proto")
	}
	if pb.SchemaVersion != "workflow_definition_v2" || pb.DurationMs != 42 {
		t.Fatalf("unexpected meta fields")
	}
}
