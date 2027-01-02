package validator

import (
	"testing"

	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	workflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/proto"
)

func TestPromotionPreservesAcceptanceContract(t *testing.T) { // [REQ:BAS-AGENT-REUSE]
	before := &workflows.WorkflowDefinitionV2{Nodes: []*workflows.WorkflowNodeV2{{Id: "verify", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_ASSERT}}}}
	require.NoError(t, ValidatePromotionChecks(nil, before))
	require.Error(t, ValidatePromotionChecks(nil, &workflows.WorkflowDefinitionV2{}))
	after := proto.Clone(before).(*workflows.WorkflowDefinitionV2)
	after.Nodes[0].Id = "replacement"
	require.ErrorContains(t, ValidatePromotionChecks(before, after), "preserve assertion")
	after = proto.Clone(before).(*workflows.WorkflowDefinitionV2)
	after.Metadata = &workflows.WorkflowMetadataV2{Name: proto.String("changed")}
	require.ErrorContains(t, ValidatePromotionChecks(before, after), "metadata")
	after = proto.Clone(before).(*workflows.WorkflowDefinitionV2)
	after.Nodes = append(after.Nodes, &workflows.WorkflowNodeV2{Id: "repaired-navigation", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_NAVIGATE}})
	require.Error(t, ValidatePromotionChecks(before, after))
}
