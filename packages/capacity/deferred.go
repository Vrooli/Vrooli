package capacity

import (
	"context"
	"errors"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// Deferred is work that can wait for room: heavy, not time-sensitive. It
// starts when the host has room now and the hours ahead are expected to stay
// quiet, so it lands in off-hours without anyone choosing a time.
type Deferred struct {
	Work
	// Run is the expected run time.
	Run time.Duration
	// NotBefore is the earliest start. Zero means now.
	NotBefore time.Time
	// Deadline is when the work must be done. Zero means it has none. Near
	// its deadline, work no longer waits for a quiet forecast.
	Deadline time.Time
	// Prompt means a person chose when it starts: now, or at NotBefore. It
	// does not wait for a quiet spell. It never skips the check for room.
	Prompt bool
	// ByAgent means an agent asked for it. The host's person decides whether
	// agents run work here; a refusal is the hold "permission".
	ByAgent bool
	// Behind are the jobs this one would start in front of.
	Behind []Waiting
}

// Waiting is a job that has room to wait for only from other queued work.
// Work that needs the same pools starts in front of it only when it should end
// soon enough not to delay it.
type Waiting struct {
	Tier  string
	Since time.Time
	// Pools are the ones Start reported in WaitsFor.
	Pools []string
}

// Start is the answer to "may this deferred work start now".
type Start struct {
	// Run reports that the work may start.
	Run bool
	// Hold is why it is waiting: notDue, downtime, busyAhead or noRoom.
	Hold string
	// Reason words the hold for a person.
	Reason string
	// Urgent reports that the deadline is near enough to ignore the forecast.
	Urgent bool
	// WaitsFor names the pools the work is short of and would have once other
	// queued work ends. Empty when something else keeps it out.
	WaitsFor []string
}

// Start asks whether deferred work may start now. With admit, a start also
// admits the work and returns its lease, as Admit would. Without it the answer
// is the decision alone, for work that takes its own claims once it runs.
//
// The rule is the capacity model's: due, no planned downtime, a quiet forecast
// (or a near deadline, or a moment a person chose), and an admission grant.
// The forecast is learned from the host's own usage record; until that has
// history, the quiet_hours policy lever decides.
func (b *Broker) Start(ctx context.Context, work Deferred, admit bool) (RenewableLease, Start, error) {
	if b == nil || b.store == nil {
		return nil, Start{}, errors.New("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	request, device, refusal, err := b.plan(ctx, work.Work)
	if err != nil {
		return nil, Start{}, err
	}
	if refusal != "" {
		return nil, Start{Hold: "noRoom", Reason: refusal}, nil
	}
	behind := make([]kernel.Waiting, len(work.Behind))
	for i, waiting := range work.Behind {
		tier, _ := kernel.ParseTier(waiting.Tier)
		behind[i] = kernel.Waiting{Tier: tier, Since: waiting.Since}
		for _, pool := range waiting.Pools {
			behind[i].Short = append(behind[i].Short, kernel.Pool(pool))
		}
	}
	result, err := internalcapacity.StartDeferred(ctx, b.store, internalcapacity.DeferredWork{
		Work: request, Run: work.Run, NotBefore: work.NotBefore, Deadline: work.Deadline, Prompt: work.Prompt, ByAgent: work.ByAgent, Behind: behind,
	}, internalcapacity.StartOptions{Admission: b.admissionOptions(), Admit: admit})
	if err != nil {
		return nil, Start{}, err
	}
	start := Start{Run: result.Run, Hold: string(result.Hold), Reason: result.Reason, Urgent: result.Urgent}
	for _, pool := range result.WaitsFor {
		start.WaitsFor = append(start.WaitsFor, string(pool))
	}
	if !result.Run || !admit {
		return nil, start, nil
	}
	return b.leaseFor(result.Claims, work.Demand, device), start, nil
}

// AgentTasksRefusal says why this host does not run work agents ask for, or ""
// when its person allows it.
func (b *Broker) AgentTasksRefusal(ctx context.Context) (string, error) {
	if b == nil || b.store == nil {
		return "", errors.New("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	policy, err := b.store.GetPolicy(ctx)
	if err != nil {
		return "", err
	}
	if policy.AgentTasks == internalcapacity.AgentTasksOn {
		return "", nil
	}
	return internalcapacity.AgentTasksReason, nil
}
