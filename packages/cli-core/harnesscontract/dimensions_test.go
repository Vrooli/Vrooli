package harnesscontract

import "testing"

func TestDimensionsAggregateAgentProviderToolTreeAndPermission(t *testing.T) {
	contract := mustLoad(t)
	telemetry := Telemetry{
		Sessions: []SessionRecord{
			{ID: "root", Agent: "build", Provider: "p", Model: "m", Cost: 1.0},
			{ID: "child", ParentID: "root", Agent: "explore", Provider: "q", Model: "m", Cost: 0.5},
		},
		Turns: []TurnRecord{
			{SessionID: "root", Agent: "build", Provider: "p", Model: "m", HasText: true, Cost: 0.2},
			{SessionID: "root", Agent: "build", Provider: "p", Model: "m", HasText: false, Cost: 0.1, ToolCalls: []ToolCallRecord{
				{Name: "shell", Status: "error", Error: "permission denied: /secret", DurationMS: 400},
				{Name: "read", Status: "completed", DurationMS: 100},
			}},
			{SessionID: "child", Agent: "explore", Provider: "q", Model: "m", HasText: true, Cost: 0.3},
		},
	}
	dimensions := contract.Dimensions(telemetry)
	if len(dimensions.Agents) != 2 || len(dimensions.Providers) != 2 {
		t.Fatalf("agents=%+v providers=%+v", dimensions.Agents, dimensions.Providers)
	}
	build := dimensionByName(dimensions.Agents, "build")
	if build.Turns != 2 || build.EmptyTurns != 1 || build.ToolCalls != 2 || build.ToolErrors != 1 {
		t.Fatalf("build = %+v", build)
	}
	if len(dimensions.Trees) != 1 || dimensions.Trees[0].Name != "root" || dimensions.Trees[0].Sessions != 2 {
		t.Fatalf("trees = %+v", dimensions.Trees)
	}
	if dimensions.Trees[0].Cost < 1.49 || dimensions.Trees[0].Cost > 1.51 || dimensions.Trees[0].Turns != 3 {
		t.Fatalf("root tree = %+v", dimensions.Trees[0])
	}
	shell := toolByName(dimensions.Tools, "shell")
	if shell.Calls != 1 || shell.Errors != 1 || shell.ErrorRate != 1 || shell.AvgMS != 400 || shell.MaxMS != 400 {
		t.Fatalf("shell = %+v", shell)
	}
	if dimensions.Permissions.Denied != 1 || dimensions.Permissions.ByAgent["build"] != 1 || dimensions.Permissions.ByTool["shell"] != 1 {
		t.Fatalf("permissions = %+v", dimensions.Permissions)
	}
}

func dimensionByName(values []DimensionTelemetry, name string) DimensionTelemetry {
	for _, value := range values {
		if value.Name == name {
			return value
		}
	}
	return DimensionTelemetry{}
}

func toolByName(values []ToolTelemetry, name string) ToolTelemetry {
	for _, value := range values {
		if value.Name == name {
			return value
		}
	}
	return ToolTelemetry{}
}
