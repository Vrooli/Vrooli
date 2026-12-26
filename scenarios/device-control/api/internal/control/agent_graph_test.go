package control

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	_ "modernc.org/sqlite"
)

func liveGraphCascadeDocument() map[string]any {
	return map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "semantics", "type": LiveGraphObserverSemantics, "inputs": []any{"world"}},
			map[string]any{"id": "fast", "type": LiveGraphPolicySemantic, "inputs": []any{"semantics"}, "config": map[string]any{"from_goal": true}},
			map[string]any{
				"id": "slow", "type": LiveGraphPolicyGateway, "inputs": []any{"world"},
				"when": map[string]any{"input": "fast", "field": "confident", "op": "equals", "value": false},
			},
			map[string]any{
				"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"fast", "slow"},
				"config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}},
			},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
		},
	}
}

type countingLiveGraphPlanner struct {
	calls int
	plan  internalflows.AgentPlan
}

func (p *countingLiveGraphPlanner) Plan(context.Context, internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	p.calls++
	return p.plan, nil
}

func TestLiveGraphValidationRejectsUnsupportedTopologiesAndAcceptsCascade(t *testing.T) {
	spec, err := DecodeLiveGraphSpec(liveGraphCascadeDocument())
	require.NoError(t, err)
	require.Len(t, spec.Nodes, 6)

	for name, document := range map[string]map[string]any{
		"unsupported component": {"output": "x", "nodes": []any{map[string]any{"id": "x", "type": "observer.frame"}}},
		"empty graph":           {},
		"gateway requires base": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "world", "type": LiveGraphObserverWorld},
				map[string]any{"id": "slow", "type": LiveGraphPolicyGateway, "inputs": []any{"world"}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"slow"}},
			},
		},
		"semantic config conflict": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "world", "type": LiveGraphObserverWorld},
				map[string]any{"id": "semantics", "type": LiveGraphObserverSemantics, "inputs": []any{"world"}},
				map[string]any{"id": "fast", "type": LiveGraphPolicySemantic, "inputs": []any{"semantics"}, "config": map[string]any{"target": "Wi-Fi", "from_goal": true}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"fast"}},
			},
		},
	} {
		if name == "gateway requires base" {
			spec, err := DecodeLiveGraphSpec(document)
			require.NoError(t, err, name)
			_, err = NewLiveGraphPlanner(spec, nil)
			require.ErrorContains(t, err, "policy.gateway requires a configured agent planner", name)
			continue
		}
		_, err := DecodeLiveGraphSpec(document)
		require.Error(t, err, name)
	}
}

func TestLiveGraphPlannerPrefersSemanticPolicyAndFallsBackToGateway(t *testing.T) {
	spec, err := DecodeLiveGraphSpec(liveGraphCascadeDocument())
	require.NoError(t, err)
	base := &countingLiveGraphPlanner{plan: internalflows.AgentPlan{StepKind: "semantic-target", Action: "Settings"}}
	planner, err := NewLiveGraphPlanner(spec, base)
	require.NoError(t, err)

	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Wi-Fi", Clickable: true, Enabled: true},
		{Text: "Network", Clickable: true, Enabled: true},
	}}
	world := internalflows.AgentWorld{
		Goal: "open Wi-Fi settings", StepKinds: []string{"semantic-target", "key"},
		Semantics: &snapshot,
	}
	plan, evidence, err := planner.PlanWithEvidence(context.Background(), world)
	require.NoError(t, err)
	require.Equal(t, internalflows.AgentPlan{StepKind: "semantic-target", Action: "Wi-Fi"}, plan)
	require.Nil(t, evidence)
	require.Zero(t, base.calls, "a confident semantic match must not call the gateway policy")
	summary := planner.GraphSummary()
	require.Equal(t, 1, summary.Ticks)
	require.Equal(t, 0, summary.Nodes["slow"].Executions)
	require.Equal(t, 1, summary.Nodes["fast"].Executions)

	fallbackWorld := internalflows.AgentWorld{
		Goal: "perform the unknown workflow", StepKinds: []string{"semantic-target", "key"},
		Semantics: &snapshot,
	}
	plan, _, err = planner.PlanWithEvidence(context.Background(), fallbackWorld)
	require.NoError(t, err)
	require.Equal(t, "Settings", plan.Action)
	require.Equal(t, 1, base.calls)
	summary = planner.GraphSummary()
	require.Equal(t, 2, summary.Ticks)
	require.Equal(t, 1, summary.Nodes["slow"].Executions)
	require.Equal(t, 1, summary.Nodes["slow"].Calls)
	require.True(t, planner.GraphUsesGateway())
	require.NotEmpty(t, planner.GraphSpecHash())
}

func TestLiveGraphRuntimeRunsRulesTopologyInsideAgentSession(t *testing.T) {
	fixture := &semanticGraphReplayFixture{
		Strategy:  fakes.New("live-graph-runtime", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapAppLifecycle),
		snapshots: []strategy.SemanticSnapshot{{Elements: []strategy.SemanticElement{{Text: "Home", Clickable: true, Enabled: true}}}},
	}
	db, err := sql.Open("sqlite", "file:live-graph-runtime?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "live-graph-device"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "plan", "type": LiveGraphPolicyRules, "inputs": []any{"world"}, "config": map[string]any{
				"rules": []any{map[string]any{
					"when": map[string]any{"field": "state.foreground_package", "op": "equals", "value": "com.android.settings"},
					"plan": map[string]any{"goal_met": true},
				}},
				"default": map[string]any{"step_kind": "launch", "action": "com.android.settings"},
			}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	ctx, err := internalflows.WithAgentRuntimeOptions(context.Background(), internalflows.AgentRuntimeOptions{GraphSpec: &spec})
	require.NoError(t, err)
	run, err := svc.StartAgentWithAssertions(ctx, "open package:com.android.settings", deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: "com.android.settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.NotNil(t, run.StageMetrics.Graph)
	require.Equal(t, 2, run.StageMetrics.Graph.Ticks, "the graph must confirm its terminal rule after the launched action")
	require.Equal(t, 2, run.StageMetrics.Graph.Nodes["plan"].Executions)
	require.NotEmpty(t, run.StageMetrics.GraphSpecHash)
	require.False(t, run.StageMetrics.GraphUsedGateway)
	require.Equal(t, 0, run.StageMetrics.DirectRouteSteps, "the configured graph owns planning even when a typed shortcut exists")
}
