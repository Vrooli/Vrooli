package workflow

import (
	"errors"
	"fmt"
	"maps"

	"github.com/vrooli/api-core/workflows"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

// ErrInvalidWorkflowFormat is returned when a workflow is missing required V2 structure.
// All persisted workflows must have nodes with typed ActionDefinition values.
var ErrInvalidWorkflowFormat = errors.New("invalid workflow format: nodes must have 'action' field with typed action definitions")

// BuildFlowDefinitionV2ForWrite is the map-shaped ingress for newly-authored
// workflows. It deliberately accepts only V2 protojson: callers must provide
// typed actions, and no execution code consumes this map
// representation.
func BuildFlowDefinitionV2ForWrite(flow map[string]any, metadata map[string]any, settings map[string]any) (*basworkflows.WorkflowDefinitionV2, error) {
	if flow == nil {
		return &basworkflows.WorkflowDefinitionV2{}, nil
	}

	merged := maps.Clone(flow)
	if metadata != nil && merged["metadata"] == nil {
		merged["metadata"] = metadata
	}
	if settings != nil && merged["settings"] == nil {
		merged["settings"] = settings
	}

	definition, err := workflows.DecodeDefinition(merged)
	if err != nil {
		return nil, fmt.Errorf("decode workflow definition at ingress: %w", err)
	}
	return requireWorkflowActions(definition)
}

func requireWorkflowActions(definition *basworkflows.WorkflowDefinitionV2) (*basworkflows.WorkflowDefinitionV2, error) {
	for _, node := range definition.GetNodes() {
		if node.GetAction() == nil {
			return nil, fmt.Errorf("node %q has no action defined", node.GetId())
		}
	}
	return definition, nil
}
