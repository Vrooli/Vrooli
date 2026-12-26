package jobs

import (
	"context"
	"sync"
	"testing"
)

func TestOnChangeObservesEveryDurableTransition(t *testing.T) {
	var mu sync.Mutex
	var states []State
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			emit(50, "halfway")
			return Result{Ref: "out/result.png"}, nil
		},
		OnChange: func(job Job) {
			mu.Lock()
			defer mu.Unlock()
			if len(states) == 0 || states[len(states)-1] != job.State {
				states = append(states, job.State)
			}
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "resize", Lane: LaneCPU, EstimatedSeconds: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Wait(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) < 3 || states[0] != StateQueued || states[len(states)-1] != StateSucceeded {
		t.Fatalf("observed states %v", states)
	}
	sawRunning := false
	for _, state := range states {
		sawRunning = sawRunning || state == StateRunning
	}
	if !sawRunning {
		t.Fatalf("observed states %v, want running", states)
	}
}
