package capacity

import (
	"context"
	"fmt"
	"sort"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
)

// DefaultConsumersWindow is how long CPU use is measured over when a request
// names no window.
const DefaultConsumersWindow = time.Second

// Consumer orderings.
const (
	ConsumersByMemory = "memory"
	ConsumersByCPU    = "cpu"
	ConsumersByTasks  = "tasks"
)

// ConsumersRequest asks who is using the machine. Window is the span CPU use
// is measured over; Sort is one of the Consumers orderings (memory when
// empty); Limit keeps the first that many units (all when zero).
type ConsumersRequest struct {
	Window          time.Duration
	Sort            string
	Limit           int
	IncludeRankings bool
}

// ConsumersOutput is every unit of the host's process tree with what it uses
// and what its claims reserve. Totals cover every unit, shown or not.
type ConsumersOutput struct {
	Rankings      []ConsumerRanking `json:"rankings,omitempty"`
	ObservedAt    string            `json:"observed_at"`
	WindowSeconds float64           `json:"window_seconds"`
	Sort          string            `json:"sort"`
	Units         int               `json:"units"`
	Claiming      int               `json:"claiming"`
	// MostCPU and MostTasks name the leading unit on the two orderings a
	// memory-sorted list hides: a runaway shows there first.
	MostCPU     *engine.Consumer  `json:"most_cpu,omitempty"`
	MostTasks   *engine.Consumer  `json:"most_tasks,omitempty"`
	TotalMemory int64             `json:"total_memory_bytes"`
	TotalCPU    int64             `json:"total_cpu_millis"`
	TotalTasks  int64             `json:"total_tasks"`
	Consumers   []engine.Consumer `json:"consumers"`
}

type ConsumerRanking struct {
	Sort      string            `json:"sort"`
	Consumers []engine.Consumer `json:"consumers"`
}

func (s Service) scopes() engine.ScopeSource {
	if s.Scopes != nil {
		return s.Scopes
	}
	return engine.HostScopes{}
}

// Consumers reads the host's units twice, Window apart, and joins them with
// the active ledger. It reads only: nothing is recorded and nothing is
// stopped.
func (s Service) Consumers(ctx context.Context, req ConsumersRequest) (ConsumersOutput, error) {
	window := req.Window
	if window <= 0 {
		window = DefaultConsumersWindow
	}
	order := req.Sort
	if order == "" {
		order = ConsumersByMemory
	}
	ranks := map[string]func(engine.Consumer) int64{
		ConsumersByMemory: func(c engine.Consumer) int64 { return c.MemoryBytes },
		ConsumersByCPU:    func(c engine.Consumer) int64 { return c.CPUMillis },
		ConsumersByTasks:  func(c engine.Consumer) int64 { return c.Tasks },
	}
	if req.IncludeRankings && req.Limit <= 0 {
		return ConsumersOutput{}, fmt.Errorf("additional rankings require a positive limit")
	}
	if _, known := ranks[order]; !known {
		return ConsumersOutput{}, fmt.Errorf("sort must be %s, %s or %s", ConsumersByMemory, ConsumersByCPU, ConsumersByTasks)
	}
	store, err := s.openStore(ctx)
	if err != nil {
		return ConsumersOutput{}, err
	}
	defer store.Close()
	ledger, err := store.ListClaims(ctx, engine.ClaimFilter{Statuses: engine.ActiveClaimStatuses()})
	if err != nil {
		return ConsumersOutput{}, err
	}
	source := s.scopes()
	before, err := source.Scopes(ctx)
	if err != nil {
		return ConsumersOutput{}, fmt.Errorf("read the host's units: %w", err)
	}
	started := time.Now()
	select {
	case <-ctx.Done():
		return ConsumersOutput{}, ctx.Err()
	case <-time.After(window):
	}
	after, err := source.Scopes(ctx)
	if err != nil {
		return ConsumersOutput{}, fmt.Errorf("read the host's units: %w", err)
	}
	measured := time.Since(started)
	consumers := engine.Consumers(before, after, measured, ledger, source.ScopeOf)
	ranked := func(rows []engine.Consumer, key string) []engine.Consumer {
		rank := ranks[key]
		sort.SliceStable(rows, func(i, j int) bool { return rank(rows[i]) > rank(rows[j]) })
		if req.Limit > 0 && len(rows) > req.Limit {
			return rows[:req.Limit]
		}
		return rows
	}
	out := ConsumersOutput{
		ObservedAt: s.now().Format(time.RFC3339), WindowSeconds: measured.Seconds(), Sort: order, Units: len(consumers),
	}
	if req.IncludeRankings {
		for _, key := range []string{ConsumersByMemory, ConsumersByCPU, ConsumersByTasks} {
			if key != order {
				rows := ranked(append([]engine.Consumer(nil), consumers...), key)
				out.Rankings = append(out.Rankings, ConsumerRanking{Sort: key, Consumers: rows})
			}
		}
	}
	out.Consumers = ranked(consumers, order)
	for i := range consumers {
		consumer := consumers[i]
		out.TotalMemory += max(consumer.MemoryBytes, 0)
		out.TotalCPU += max(consumer.CPUMillis, 0)
		out.TotalTasks += max(consumer.Tasks, 0)
		if consumer.Claims > 0 {
			out.Claiming++
		}
		if consumer.CPUMillis > 0 && (out.MostCPU == nil || consumer.CPUMillis > out.MostCPU.CPUMillis) {
			out.MostCPU = &consumers[i]
		}
		if consumer.Tasks > 0 && (out.MostTasks == nil || consumer.Tasks > out.MostTasks.Tasks) {
			out.MostTasks = &consumers[i]
		}
	}
	return out, nil
}
