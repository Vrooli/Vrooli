package system

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
)

const stopWorker = "stop-runaway-test-worker"

// The session can be stalled even when the slice and host have room. Keep
// observations outside the session, and never use a persisted PID as authority.
type AgentMemoryCheck struct {
	mu       sync.Mutex
	scan     func(context.Context) ([]memorySample, error)
	open     func(int) (process.Handle, error)
	now      func() time.Time
	previous map[string]memorySample
	target   *memorySample
}

type workerID struct {
	Scope              string
	PID, Parent        int
	Start, ParentStart string
}

func (w workerID) key() string {
	return fmt.Sprintf("%s/%d@%s/%d@%s", w.Scope, w.Parent, w.ParentStart, w.PID, w.Start)
}

type memorySample struct {
	Worker                               workerID
	Program                              string
	RSS, Swap, Current, High, HighEvents int64
	FullAvg10                            float64
	TestWorker                           bool
	at                                   time.Time
}

func NewAgentMemoryCheck() *AgentMemoryCheck {
	return &AgentMemoryCheck{scan: scanAgentMemory, open: process.OpenHandle, now: time.Now}
}

func (*AgentMemoryCheck) ID() string { return "system-agent-memory" }

func (*AgentMemoryCheck) Title() string { return "Agent session memory stalls" }

func (*AgentMemoryCheck) Description() string {
	return "Checks each agent scope for memory reclaim stalls and identifies its largest process."
}

func (*AgentMemoryCheck) Importance() string {
	return "A runaway child can block tool calls and disconnect an otherwise healthy chat."
}

func (*AgentMemoryCheck) Category() checks.Category { return checks.CategorySystem }

func (*AgentMemoryCheck) Platforms() []platform.Type { return []platform.Type{platform.Linux} }

func (*AgentMemoryCheck) IntervalSeconds() int { return 15 }

func (s memorySample) stalled() bool {
	return s.High > 0 && s.Current >= s.High-s.High/20 && s.HighEvents > 0 && s.FullAvg10 >= 20
}

func (s memorySample) recoverable() bool {
	return s.stalled() && s.TestWorker && s.Worker.PID > 1 && s.Worker.Start != "" && s.Worker.ParentStart != "" &&
		s.RSS >= s.High/2 && s.RSS+s.Swap >= s.High
}

func (c *AgentMemoryCheck) Run(ctx context.Context) checks.Result {
	c.mu.Lock()
	defer c.mu.Unlock()
	confirmed := c.target
	c.target = nil
	r := checks.Result{CheckID: c.ID(), Status: checks.StatusOK, Message: "No agent sessions stalled on memory", Details: map[string]any{}}
	samples, err := c.scan(ctx)
	now := c.now()
	next := map[string]memorySample{}
	if err != nil {
		r.Status = checks.StatusWarning
		r.Message = "Agent memory observation incomplete: " + err.Error()
		r.Details["readError"] = err.Error()
	}
	for _, s := range samples {
		if !s.stalled() {
			continue
		}
		scope := s.Worker.Scope
		prev, found := c.previous[scope]
		s.at = now
		next[scope] = s
		// A burst, stale reading or historical high counter cannot authorize a stop.
		age := now.Sub(prev.at)
		if found && age >= 0 && age < 10*time.Second && prev.Worker == s.Worker && prev.recoverable() == s.recoverable() && s.HighEvents >= prev.HighEvents {
			next[scope] = prev
		}
		sustained := found && age >= 10*time.Second && age <= 90*time.Second && s.HighEvents > prev.HighEvents && s.High == prev.High
		if r.Status != checks.StatusCritical {
			r.Status = checks.StatusWarning
			r.Message = fmt.Sprintf("%s stalled on memory %.1f%% of the last 10s (largest process %s PID %d)", scope, s.FullAvg10, s.Program, s.Worker.PID)
		}
		// Autoheal re-runs a check immediately before executing an action.
		// Preserve the original expiry across these rapid rechecks.
		recheck := confirmed != nil && confirmed.Worker == s.Worker && now.Sub(confirmed.at) >= 0 && now.Sub(confirmed.at) <= 30*time.Second && s.HighEvents >= confirmed.HighEvents && s.High == confirmed.High
		if sustained || recheck {
			r.Status = checks.StatusCritical
			if c.target == nil && err == nil && s.recoverable() && prev.recoverable() && s.Worker == prev.Worker {
				candidate := s
				if recheck {
					candidate.at = confirmed.at
				}
				c.target = &candidate
				r.Details["detectedPID"] = s.Worker.PID
				r.Details["worker"] = s.Worker.key()
				r.Message = fmt.Sprintf("%s stalled on memory, Vitest worker PID %d holds %d MiB resident and swapped", scope, s.Worker.PID, (s.RSS+s.Swap)>>20)
			}
		}
	}
	if err != nil {
		next = nil
	}
	c.previous = next
	if len(samples) > 0 {
		r.Details["stalledScopes"] = samples
	}
	if c.target == nil && r.Status != checks.StatusOK {
		return checks.OwnedElsewhere(r, "agent session owner (no confirmed runaway test worker)")
	}
	return r
}

func (c *AgentMemoryCheck) RecoveryActions(r *checks.Result) []checks.RecoveryAction {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r == nil || r.Status != checks.StatusCritical || c.target == nil || r.Details["worker"] != c.target.Worker.key() {
		return nil
	}
	return []checks.RecoveryAction{{ID: stopWorker, Name: "Stop runaway test worker", Description: "Send SIGTERM to the verified Vitest fork consuming the session's memory budget. The test run will fail.", Dangerous: true, Available: true}}
}

func (c *AgentMemoryCheck) ExecuteAction(ctx context.Context, id string) checks.ActionResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := checks.ActionResult{CheckID: c.ID(), ActionID: id, Timestamp: c.now(), Message: "Worker stop refused"}
	if id != stopWorker || c.target == nil {
		r.Error = "no confirmed worker"
		return r
	}
	t := *c.target
	c.target = nil
	delete(c.previous, t.Worker.Scope)
	if err := c.stop(ctx, t); err != nil {
		r.Error = err.Error()
		return r
	}
	r.Success = true
	r.Message = fmt.Sprintf("Vitest worker PID %d exited in %s. Next sample checks session recovery.", t.Worker.PID, t.Worker.Scope)
	return r
}

func (c *AgentMemoryCheck) stop(ctx context.Context, t memorySample) error {
	h, err := c.open(t.Worker.PID)
	if err != nil {
		return err
	}
	defer h.Close()
	samples, err := c.scan(ctx)
	if err != nil {
		return err
	}
	for _, s := range samples {
		if s.Worker != t.Worker || !s.recoverable() || s.High != t.High || s.HighEvents < t.HighEvents {
			continue
		}
		alive, err := h.Alive()
		if err != nil {
			return err
		}
		if age := c.now().Sub(t.at); !alive || age < 0 || age > 30*time.Second {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := h.Signal(false); err != nil {
			return err
		}
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			alive, err = h.Alive()
			if err != nil || !alive {
				return err
			}
			select {
			case <-wait.Done():
				return fmt.Errorf("SIGTERM sent to PID %d, exit unconfirmed: %w", s.Worker.PID, wait.Err())
			case <-tick.C:
			}
		}
	}
	return fmt.Errorf("worker identity or pressure changed, or evidence expired for PID %d", t.Worker.PID)
}
