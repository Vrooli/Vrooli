package phases

import (
	"context"
	"errors"
	"io"
	"reflect"
	"testing"
	"time"

	"test-genie/internal/orchestrator/phases/validationprovider"
	"test-genie/internal/orchestrator/workspace"
	"test-genie/internal/shared"
)

func TestUnitProviderRunsAdmissionBeforeDelegation(t *testing.T) {
	t.Run("passing admission delegates", func(t *testing.T) {
		var events []string
		scenarioDir := t.TempDir()
		restore := OverrideCommandExecutor(func(ctx context.Context, dir string, _ io.Writer, name string, args ...string) error {
			if dir != scenarioDir || name != "make" || !reflect.DeepEqual(args, []string{"safety-admission"}) {
				t.Fatalf("admission invocation = dir %q, %q %v", dir, name, args)
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("admission command has no bounded deadline")
			}
			events = append(events, "admission")
			return nil
		})
		t.Cleanup(restore)

		client := func(context.Context, workspace.Environment, io.Writer, validationprovider.Provider) *validationprovider.Result {
			events = append(events, "delegate")
			return &validationprovider.Result{RunResult: shared.RunResult[validationprovider.Summary]{Success: true}}
		}
		runner := providerRunner(validationprovider.Provider{Phase: "unit", ProviderScenario: "unit-health"}, client)
		report := runner(context.Background(), workspace.Environment{
			RunID: "unit-admission", ScenarioName: "fixture", ScenarioDir: scenarioDir,
			UnitAdmission: &workspace.UnitAdmission{Command: []string{"make", "safety-admission"}, TimeoutSeconds: 10},
		}, io.Discard)
		if report.Err != nil || !reflect.DeepEqual(events, []string{"admission", "delegate"}) {
			t.Fatalf("report=%+v, events=%v; want admission before delegation", report, events)
		}
	})

	t.Run("failed admission blocks delegation", func(t *testing.T) {
		var delegated bool
		restore := OverrideCommandExecutor(func(ctx context.Context, _ string, _ io.Writer, _ string, _ ...string) error {
			return errors.New("gate rejected unsafe test source")
		})
		t.Cleanup(restore)
		client := func(context.Context, workspace.Environment, io.Writer, validationprovider.Provider) *validationprovider.Result {
			delegated = true
			return &validationprovider.Result{RunResult: shared.RunResult[validationprovider.Summary]{Success: true}}
		}
		runner := providerRunner(validationprovider.Provider{Phase: "unit", ProviderScenario: "unit-health"}, client)
		report := runner(context.Background(), workspace.Environment{
			ScenarioName: "fixture", ScenarioDir: "/scenario",
			UnitAdmission: &workspace.UnitAdmission{Command: []string{"make", "safety-admission"}, TimeoutSeconds: 10},
		}, io.Discard)
		if delegated || report.Err == nil || report.FailureClassification != FailureClassMisconfiguration {
			t.Fatalf("failed admission delegated=%t, report=%+v", delegated, report)
		}
	})

	t.Run("timeout expires admission context", func(t *testing.T) {
		started := make(chan struct{})
		restore := OverrideCommandExecutor(func(ctx context.Context, _ string, _ io.Writer, _ string, _ ...string) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		})
		t.Cleanup(restore)
		start := time.Now()
		report := runUnitAdmission(context.Background(), workspace.Environment{
			ScenarioDir:   "/scenario",
			UnitAdmission: &workspace.UnitAdmission{Command: []string{"gate"}, TimeoutSeconds: 1},
		}, io.Discard)
		select {
		case <-started:
		default:
			t.Fatal("admission executor did not start")
		}
		if report == nil || report.FailureClassification != FailureClassTimeout {
			t.Fatalf("deadline cancellation was not rejected: %+v", report)
		}
		if time.Since(start) < 900*time.Millisecond {
			t.Fatal("admission command returned before its configured deadline")
		}
	})
}

func TestUnitAdmissionRespectsParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var called bool
	restore := OverrideCommandExecutor(func(ctx context.Context, _ string, _ io.Writer, _ string, _ ...string) error {
		called = true
		return ctx.Err()
	})
	t.Cleanup(restore)

	report := runUnitAdmission(ctx, workspace.Environment{
		ScenarioDir:   "/scenario",
		UnitAdmission: &workspace.UnitAdmission{Command: []string{"gate"}, TimeoutSeconds: 10},
	}, io.Discard)
	if !called || report == nil || report.FailureClassification != FailureClassSystem {
		t.Fatalf("canceled admission called=%t report=%+v", called, report)
	}
}
