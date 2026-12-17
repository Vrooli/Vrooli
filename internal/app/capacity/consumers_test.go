package capacity

import (
	"context"
	"errors"
	"testing"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
)

// steppingScopes returns one reading per call, so the two reads of a request
// see CPU time advance.
type steppingScopes struct {
	readings [][]engine.ScopeUse
	calls    int
	err      error
}

func (s *steppingScopes) Scopes(context.Context) ([]engine.ScopeUse, error) {
	if s.err != nil {
		return nil, s.err
	}
	reading := s.readings[min(s.calls, len(s.readings)-1)]
	s.calls++
	return reading, nil
}

func (*steppingScopes) ScopeOf(int) (string, bool) { return "", false }

func unit(name string, tasks, charged, cpu int64) engine.ScopeUse {
	return engine.ScopeUse{Path: "/vrooli.slice/vrooli-services.slice/vrooli-service-" + name + ".scope", Tasks: tasks, ChargedBytes: charged, CacheBytes: 0, CPUMicros: cpu}
}

// The memory-sorted list hides a unit that is small in memory and large in
// CPU or tasks, so the output names those leaders whatever the order and limit.
func TestConsumersOrdersLimitsAndNamesTheLeaders(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, measuredGPUSnapshot(16, 6), nil)
	svc.Scopes = &steppingScopes{readings: [][]engine.ScopeUse{
		{unit("big-start-api", 10, gib(4), 0), unit("busy-start-api", 20, gib(1), 0), unit("forky-start-api", 3000, gib(2), 0)},
		{unit("big-start-api", 10, gib(4), 1000), unit("busy-start-api", 20, gib(1), 900_000_000), unit("forky-start-api", 3000, gib(2), 2000)},
	}}
	out, err := svc.Consumers(ctx, ConsumersRequest{Window: time.Millisecond, Limit: 1, IncludeRankings: true})
	if err != nil {
		t.Fatal(err)
	}
	if svc.Scopes.(*steppingScopes).calls != 2 || len(out.Rankings) != 2 || out.Rankings[0].Sort != "cpu" || len(out.Rankings[0].Consumers) != 1 || out.Rankings[0].Consumers[0].Name != "busy-start-api" || out.Rankings[1].Sort != "tasks" || len(out.Rankings[1].Consumers) != 1 || out.Rankings[1].Consumers[0].Name != "forky-start-api" {
		t.Fatalf("expected independent rankings from two reads: %+v", out.Rankings)
	}
	if out.Units != 3 || len(out.Consumers) != 1 || out.Consumers[0].Name != "big-start-api" {
		t.Fatalf("default order and limit = %d units, shown %+v; want 3 units with the largest memory shown", out.Units, out.Consumers)
	}
	if out.TotalMemory != gib(7) || out.TotalTasks != 3030 || out.Claiming != 0 {
		t.Fatalf("totals = %d bytes, %d tasks, %d claiming; want every unit counted, shown or not", out.TotalMemory, out.TotalTasks, out.Claiming)
	}
	if out.MostCPU == nil || out.MostCPU.Name != "busy-start-api" || out.MostTasks == nil || out.MostTasks.Name != "forky-start-api" {
		t.Fatalf("leaders = cpu %+v, tasks %+v; want the busy and the forking unit", out.MostCPU, out.MostTasks)
	}

	svc.Scopes.(*steppingScopes).calls = 0
	byTasks, err := svc.Consumers(ctx, ConsumersRequest{Window: time.Millisecond, Sort: ConsumersByTasks})
	if err != nil || len(byTasks.Consumers) != 3 || byTasks.Consumers[0].Name != "forky-start-api" {
		t.Fatalf("by tasks = %+v, err %v; want the forking unit first and no limit", byTasks.Consumers, err)
	}
	if _, err := svc.Consumers(ctx, ConsumersRequest{Sort: "age"}); err == nil {
		t.Fatal("an unknown order was accepted")
	}
}

// A host whose units cannot be read is an error, not an empty machine.
func TestConsumersReportsAnUnreadableHost(t *testing.T) {
	svc := testService(t, measuredGPUSnapshot(16, 6), nil)
	svc.Scopes = &steppingScopes{err: errors.New("unsupported")}
	if _, err := svc.Consumers(context.Background(), ConsumersRequest{Window: time.Millisecond}); err == nil {
		t.Fatal("an unreadable host was reported as no consumers")
	}
}
