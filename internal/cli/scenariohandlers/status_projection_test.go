package scenariohandlers

import (
	"testing"
	"time"

	scenarioapp "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
)

func TestStatusResponseFromPreservesCanonicalHealthyStatus(t *testing.T) {
	projection := scenarioapp.StatusResponse{Single: &scenarioapp.StatusSingleOutput{
		Success: true,
		Scenario: scenarioapp.StatusItemOutput{
			Name: "alpha", DisplayName: "Alpha", Status: "running", Processes: 2,
			Runtime: "process", Ports: map[string]int{"API_PORT": 4321},
			Health: "healthy", BuildIdentity: "sha256:build",
			NextAction: scenarioapp.NextAction{Kind: scenarioapp.NextActionObserve, ReasonCode: scenarioapp.NextActionReasonHealthyRunning},
		},
		Runtime: scenarioapp.InfoRuntimeData{Status: "running", Processes: 2, Runtime: "process", Ports: map[string]int{"API_PORT": 4321}},
	}}

	got, err := StatusResponseFrom(cliout.FormatJSON, func(scenariocli.StatusRequest) (scenarioapp.StatusResponse, error) {
		return projection, nil
	}, scenariocli.StatusRequest{Name: "alpha"})
	if err != nil {
		t.Fatalf("StatusResponseFrom: %v", err)
	}
	if got.Single == nil {
		t.Fatal("single status missing")
	}
	wire := scenariocli.ScenarioStatusSingleResponse(*got.Single).GetScenario()
	want := projection.Single.Scenario
	if wire.GetName() != want.Name || wire.GetStatus() != want.Status || wire.GetRuntime() != want.Runtime || int(wire.GetProcesses()) != want.Processes {
		t.Fatalf("CLI healthy status = %+v, canonical projection = %#v", wire, want)
	}
	if int(wire.GetPorts()["API_PORT"]) != want.Ports["API_PORT"] || wire.GetBuildIdentity() != want.BuildIdentity {
		t.Fatalf("CLI healthy runtime facts = %+v, canonical projection = %#v", wire, want)
	}
	if wire.GetNextAction() == nil || wire.GetNextAction().GetKind() != cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_OBSERVE ||
		wire.GetNextAction().GetReasonCode() != string(want.NextAction.ReasonCode) {
		t.Fatalf("CLI next action = %+v, canonical projection = %+v", wire.GetNextAction(), want.NextAction)
	}
}

func TestStatusResponseFromPreservesFailedOperationAndRecovery(t *testing.T) {
	finished := time.Date(2026, time.December, 7, 17, 0, 0, 0, time.UTC)
	projection := scenarioapp.StatusResponse{Single: &scenarioapp.StatusSingleOutput{
		Success: true,
		Scenario: scenarioapp.StatusItemOutput{
			Name: "alpha", Status: "start-failed", StartOperationID: "operation-123",
			StartFailureReason: "dependency failed", StartFailedAt: &finished,
			StartOperation: &lifecycle.StartOperationView{
				OperationID: "operation-123", Scenario: "alpha", Variant: "live", Operation: "start",
				Status: scenarioruntime.StartOperationStatusFailed, Verdict: "failed", Error: "dependency failed",
				RecommendedNextCheckSeconds: 12, FinishedAt: &finished,
				Steps: []scenarioruntime.StartOperationStep{{
					Name: "develop", Status: scenarioruntime.StartStepFailed, StartedAt: finished.Add(-time.Second), EndedAt: &finished,
					Evidence: map[string]string{"stage": "develop", "category": "execution_failed", "component": "start-api"},
				}},
			},
		},
	}}

	got, err := StatusResponseFrom(cliout.FormatJSON, func(scenariocli.StatusRequest) (scenarioapp.StatusResponse, error) {
		return projection, nil
	}, scenariocli.StatusRequest{Name: "alpha"})
	if err != nil {
		t.Fatalf("StatusResponseFrom: %v", err)
	}
	if got.Single == nil {
		t.Fatal("single status missing")
	}
	item := got.Single.Scenario
	operation := scenariocli.ScenarioStatusSingleResponse(*got.Single).GetScenario().GetStartOperation()
	if item.Status != projection.Single.Scenario.Status || item.StartFailureReason != projection.Single.Scenario.StartFailureReason || item.StartFailedAt == nil || !item.StartFailedAt.Equal(finished) {
		t.Fatalf("CLI failure/recovery facts = %+v, canonical projection = %#v", item, projection.Single.Scenario)
	}
	if operation == nil || operation.GetOperationId() != "operation-123" || operation.GetStatus() != string(scenarioruntime.StartOperationStatusFailed) ||
		operation.GetError() != "dependency failed" || operation.GetVerdict() != "failed" || operation.GetRecommendedNextCheckSeconds() != 12 {
		t.Fatalf("CLI operation/recovery wire fields = %+v, canonical operation = %#v", operation, projection.Single.Scenario.StartOperation)
	}
	steps := operation.GetSteps()
	if len(steps) != 1 {
		t.Fatalf("CLI operation failure steps = %+v, want one typed failure step", steps)
	}
	for key, want := range projection.Single.Scenario.StartOperation.Steps[0].Evidence {
		if steps[0].GetEvidence()[key] != want {
			t.Errorf("CLI operation failure evidence[%q] = %q, want %q", key, steps[0].GetEvidence()[key], want)
		}
	}
}
