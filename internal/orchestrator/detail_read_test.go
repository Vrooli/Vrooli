package orchestrator

import (
	"context"
	"io"
	"testing"
	"time"

	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

type statusReadCounter struct {
	runtimeRegistryQueryStore
	estimates int
}

func (s *statusReadCounter) PhaseDurationEstimates(context.Context, string, string) (map[string]time.Duration, error) {
	s.estimates++
	return nil, nil
}

func TestDetailReadsTerminalOperationWithoutReopeningOrLoadingEstimates(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	writer, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	op, err := writer.BeginStartOperation(t.Context(), scenarioruntime.StartOperation{Scenario: "alpha", Operation: "start"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	op.Status, op.FinishedAt = scenarioruntime.StartOperationStatusFailed, &now
	if _, err = writer.UpdateStartOperation(t.Context(), op); err != nil {
		t.Fatal(err)
	}
	service := New(root, home, io.Discard, io.Discard)
	open := service.runtimeRegistry
	var reader *statusReadCounter
	service.runtimeRegistry = func(ctx context.Context, home string) (runtimeRegistryQueryStore, error) {
		if reader != nil {
			t.Fatal("status reopened registry")
		}
		store, err := open(ctx, home)
		reader = &statusReadCounter{runtimeRegistryQueryStore: store}
		return reader, err
	}
	got, err := service.Detail("alpha")
	if err != nil || got.StartOperation == nil || got.StartOperation.OperationID != op.OperationID || reader.estimates != 0 {
		t.Fatalf("historical status = %+v, %v", got.StartOperation, err)
	}
}
