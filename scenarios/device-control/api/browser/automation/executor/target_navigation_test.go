package executor

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/scenarioport"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/enginemocks"
	"google.golang.org/protobuf/proto"
)

type fixtureScenarioPorts struct {
	scenarioport.ScenarioCLI
	lookups int
}

func (f *fixtureScenarioPorts) LookupPort(context.Context, string, string) (int, error) {
	f.lookups++
	return 6111, nil
}
func (f *fixtureScenarioPorts) LookupPortAtPath(context.Context, string, string, string) (int, error) {
	f.lookups++
	return 6111, nil
}

func TestSubflowHonorsAdmittedRenderer(t *testing.T) {
	for _, tc := range []struct {
		name, destination string
		attached          bool
	}{
		{"target scenario", "managed-fixture", true},
		{"self alias", "@scenario/self", true},
		{"ordinary browser", "@scenario/self", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ports := &fixtureScenarioPorts{}
			t.Cleanup(scenarioport.SetScenarioCLIForTests(ports))
			parent, child := uuid.New(), uuid.New()
			step := contracts.PlanStep{NodeID: "call", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_SUBFLOW, Params: &basactions.ActionDefinition_Subflow{Subflow: &basactions.SubflowParams{Target: &basactions.SubflowParams_WorkflowId{WorkflowId: child.String()}}}}}
			source := &api.WorkflowSummary{Id: child.String(), Name: "child", FlowDefinition: &workflows.WorkflowDefinitionV2{Nodes: []*workflows.WorkflowNodeV2{
				{Id: "route", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{DestinationType: basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO.Enum(), Scenario: &tc.destination, ScenarioPath: proto.String("/inspect")}}}},
			}}}
			plan := contracts.ExecutionPlan{ExecutionID: uuid.New(), WorkflowID: parent, Graph: &contracts.PlanGraph{Steps: []contracts.PlanStep{step}}}
			req := Request{Plan: plan, ProjectRoot: filepath.Join(t.TempDir(), "managed-fixture", "bas"), Recorder: &stubExecutionWriter{}, WorkflowResolver: &stubWorkflowResolver{workflows: map[uuid.UUID]*api.WorkflowSummary{child: source}}}
			var routes []string
			session := &enginemocks.Session{RunFunc: func(_ context.Context, i contracts.CompiledInstruction) (contracts.StepOutcome, error) {
				if nav := i.Action.GetNavigate(); nav != nil {
					routes = append(routes, nav.GetUrl())
				}
				return contracts.StepOutcome{Success: true}, nil
			}}
			current := executionContext{maxDepth: 5, callStack: []uuid.UUID{parent}, navigation: &navigationState{}}
			store := state.NewFromStore(nil)
			store.ReservePlan(plan)
			spec := engine.SessionSpec{}
			if tc.attached {
				spec.AppTarget = &driver.AppTarget{ScenarioName: "managed-fixture", RendererURL: "http://127.0.0.1:24100/"}
			}
			_, err := NewSimpleExecutor(nil).runPlan(t.Context(), req, current, &failingAutomationEngine{session: session}, spec, nil, store, engine.ReuseModeReuse)
			require.NoError(t, err)
			if tc.attached {
				require.Equal(t, []string{"http://127.0.0.1:24100/inspect"}, routes)
				require.Zero(t, ports.lookups, "target-owned execution tried ordinary scenario discovery")
			} else {
				require.Equal(t, []string{"http://localhost:6111/inspect"}, routes)
				require.Positive(t, ports.lookups)
			}
			require.Empty(t, source.FlowDefinition.Nodes[0].Action.GetNavigate().Url, "child source mutated")
		})
	}
}
