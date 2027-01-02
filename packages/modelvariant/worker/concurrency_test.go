package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestScheduleEnforcesWorkerSlots(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if _, err := Register(root, Worker{ID: "worker-a", Hostname: "h", Platform: "linux/amd64", GPUCount: 1, Slots: 2}, now); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := Dispatch(root, Assignment{
			JobID: fmt.Sprintf("job-%d", i), WorkerID: "worker-a", PlanSHA256: strings.Repeat("a", 64), Role: "r",
		}, time.Minute, false, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Choose(root, Requirements{}, now); !errors.Is(err, ErrNoWorkerCapacity) {
		t.Fatalf("expected capacity error, got %v", err)
	}
	if _, err := Schedule(root, Assignment{JobID: "job-3", PlanSHA256: strings.Repeat("a", 64), Role: "r"}, Requirements{}, time.Minute, now); !errors.Is(err, ErrNoWorkerCapacity) {
		t.Fatalf("expected schedule capacity error, got %v", err)
	}
	if _, err := Release(root, "job-0", now); err != nil {
		t.Fatal(err)
	}
	chosen, err := Choose(root, Requirements{}, now)
	if err != nil || chosen.ID != "worker-a" {
		t.Fatalf("choose after release = %+v, %v", chosen, err)
	}
}

func TestScheduleChoosesWorkerWithFreeSlot(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"worker-a", "worker-b"} {
		if _, err := Register(root, Worker{ID: id, Hostname: "h", Platform: "linux/amd64", GPUCount: 1, Slots: 1}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Dispatch(root, Assignment{
		JobID: "job-a", WorkerID: "worker-a", PlanSHA256: strings.Repeat("a", 64), Role: "r",
	}, time.Minute, false, now); err != nil {
		t.Fatal(err)
	}
	chosen, err := Choose(root, Requirements{}, now)
	if err != nil || chosen.ID != "worker-b" {
		t.Fatalf("expected the free worker-b, got %+v, %v", chosen, err)
	}
}

func TestWorkerSlotsDefaultToOne(t *testing.T) {
	for _, value := range []int{0, -1} {
		if got := (Worker{Slots: value}).SlotsOrDefault(); got != 1 {
			t.Fatalf("SlotsOrDefault(%d) = %d", value, got)
		}
	}
	if got := (Worker{Slots: 3}).SlotsOrDefault(); got != 3 {
		t.Fatalf("SlotsOrDefault(3) = %d", got)
	}
}

func TestAgentConcurrencyFallsBackToSlots(t *testing.T) {
	cases := []struct {
		agent *Agent
		want  int
	}{
		{&Agent{}, 1},
		{&Agent{Worker: Worker{Slots: 3}}, 3},
		{&Agent{Concurrency: 2, Worker: Worker{Slots: 3}}, 2},
	}
	for _, test := range cases {
		if got := test.agent.concurrency(); got != test.want {
			t.Fatalf("concurrency = %d, want %d", got, test.want)
		}
	}
}

func TestAgentRunsUpToConcurrencyAssignments(t *testing.T) {
	root := t.TempDir()
	_, _, client := testServer(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := client.Register(ctx, Worker{ID: "agent", Hostname: "h", Platform: "linux/amd64", Slots: 2}); err != nil {
		t.Fatal(err)
	}
	for _, job := range []string{"job-a", "job-b"} {
		if _, err := client.Dispatch(ctx, Assignment{
			JobID: job, WorkerID: "agent", PlanSHA256: strings.Repeat("a", 64), Role: "r",
		}, time.Minute, false); err != nil {
			t.Fatal(err)
		}
	}
	executed := make(chan string, 2)
	agent := &Agent{
		Worker: Worker{ID: "agent", Hostname: "h", Platform: "linux/amd64", Slots: 2},
		Client: client, TTL: time.Minute, PollInterval: 10 * time.Millisecond, Concurrency: 2,
		Executor: func(_ context.Context, assignment Assignment) error {
			executed <- assignment.JobID
			return nil
		},
	}
	runDone := make(chan struct{})
	go func() {
		_ = agent.Run(ctx)
		close(runDone)
	}()
	seen := map[string]bool{}
	timeout := time.After(10 * time.Second)
	for len(seen) < 2 {
		select {
		case job := <-executed:
			seen[job] = true
		case <-timeout:
			t.Fatalf("agent executed %v, want both jobs", seen)
		}
	}
	cancel()
	select {
	case <-runDone:
	case <-time.After(10 * time.Second):
		t.Fatal("agent did not stop after cancellation")
	}
}
