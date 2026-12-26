package capacity

import (
	"context"
	"errors"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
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
}

// Start asks whether deferred work may start now. With admit, a start also
// admits the work and returns its lease, as Admit would. Without it the answer
// is the decision alone, for work that takes its own claims once it runs.
//
// The rule is the capacity model's: due, no planned downtime, a quiet forecast
// (or a near deadline), and an admission grant. The forecast is learned from
// the host's own usage record; until that has history, the quiet_hours policy
// lever decides.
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
	result, err := internalcapacity.StartDeferred(ctx, b.store, internalcapacity.DeferredWork{
		Work: request, Run: work.Run, NotBefore: work.NotBefore, Deadline: work.Deadline,
	}, internalcapacity.StartOptions{Admission: b.admissionOptions(), Admit: admit})
	if err != nil {
		return nil, Start{}, err
	}
	start := Start{Run: result.Run, Hold: string(result.Hold), Reason: result.Reason, Urgent: result.Urgent}
	if !result.Run || !admit {
		return nil, start, nil
	}
	return b.leaseFor(result.Claims, work.Demand, device), start, nil
}
