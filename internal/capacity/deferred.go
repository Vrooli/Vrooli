package capacity

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// EnvDeferred marks a process tree as deferred work. The deferred queue sets
// it on the commands it starts, so claims those commands take for themselves
// are recorded as deferred and stay out of the forecast.
const EnvDeferred = "VROOLI_CAPACITY_DEFERRED"

// DeferredFromEnv reports whether this process runs as deferred work.
func DeferredFromEnv() bool { return os.Getenv(EnvDeferred) == "1" }

// DeferredWork is work that can wait for room: what it needs, how long it
// should run and, if it matters, when it must be done.
type DeferredWork struct {
	Work
	// Run is the expected run time. The forecast is read over it.
	Run time.Duration
	// NotBefore is the earliest start. Zero means now.
	NotBefore time.Time
	// Deadline is when the work must be done. Zero means it has none.
	Deadline time.Time
}

// StartResult is the answer to "may this deferred work start now".
type StartResult struct {
	// Run reports that the work may start.
	Run bool
	// Hold is why it is waiting, when it is.
	Hold kernel.Hold
	// Reason words the hold for a person.
	Reason string
	// Urgent reports that the deadline is near enough that the forecast no
	// longer holds the work back.
	Urgent bool
	// Claims are the recorded claims when the start was admitted.
	Claims []CapacityClaim
}

// StartOptions binds the seams of StartDeferred.
type StartOptions struct {
	Admission AdmissionOptions
	// Admit records the work's claims when it may start. A caller whose work
	// admits itself asks without it and gets the decision alone.
	Admit bool
	// Downtime reports planned downtime at an instant, with its reason. Nil
	// reads the shared compute maintenance window.
	Downtime func(now time.Time) string
}

func (o StartOptions) downtime(now time.Time) string {
	if o.Downtime != nil {
		return o.Downtime(now)
	}
	path, err := schedule.MaintenancePath(nil)
	if err != nil {
		return "planned downtime cannot be read: " + err.Error()
	}
	return schedule.MaintenanceReason(path, now)
}

// StartDeferred applies the capacity model's start rule (kernel.Start) to the
// sensed host, the ledger and the usage record. Deferred work starts when it is
// due, the host is not in planned downtime, the hours ahead are expected to be
// quiet or its deadline is near, and admission grants it.
//
// The hours ahead are judged by the forecast: the highest firm use the usage
// record has seen in the hours of the week the run touches. Where the record
// has no history for one of those hours, the configured quiet hours decide.
func StartDeferred(ctx context.Context, store AdmitStore, work DeferredWork, opts StartOptions) (StartResult, error) {
	if err := work.validate(); err != nil {
		return StartResult{Hold: kernel.NoRoom, Reason: err.Error()}, err
	}
	// The start rule asks about the same sized demand admission will ask for:
	// planWork is the one place work becomes requests.
	admitted := work.Work
	admitted.Deferred = true
	plan, err := planWork(ctx, store, admitted, opts.Admission)
	if err != nil {
		return StartResult{}, err
	}
	admission, policy := plan.opts, plan.opts.Policy
	now := time.Now().UTC()
	if admission.Clock != nil {
		now = admission.Clock().UTC()
	}

	job := kernel.Job{
		Tier: tierOf(work.Priority), Demand: kernel.Demand{}, Run: work.Run,
		NotBefore: work.NotBefore, Deadline: work.Deadline, NoReclaim: work.NoReclaim,
	}
	for _, req := range plan.requests {
		job.Demand[poolOf(req.ResourceKind, req.GPUIndex)] = req.PreferredBytes
	}
	result := StartResult{Urgent: kernel.Urgent(job, now)}
	// The first two holds need no sensing.
	if now.Before(job.NotBefore) {
		result.Hold, result.Reason = kernel.NotDue, "not due until "+job.NotBefore.UTC().Format(time.RFC3339)
		return result, nil
	}
	if reason := opts.downtime(now); reason != "" {
		result.Hold, result.Reason = kernel.Downtime, reason
		return result, nil
	}

	sensing, err := SenseAdmission(ctx, store, admission)
	if err != nil {
		return StartResult{}, err
	}
	if sensing.Unavailable != "" {
		result.Hold, result.Reason = kernel.NoRoom, "capacity sensing unavailable: "+sensing.Unavailable
		return result, nil
	}
	ledger, err := store.ListClaims(ctx, ClaimFilter{Statuses: ActiveClaimStatuses()})
	if err != nil {
		return StartResult{}, err
	}
	host := kernel.Host{}
	var leases []kernel.Lease
	for _, part := range work.Parts {
		pool, state, _, problem := sensePool(part.ResourceKind, part.GPUIndex, sensing.Snapshot)
		if problem != "" {
			result.Hold, result.Reason = kernel.NoRoom, problem
			return result, nil
		}
		host[pool] = state
		leases = append(leases, leasesOn(pool, ledger, policy, now)...)
	}

	outlook := kernel.Outlook{Expected: map[kernel.Pool]int64{}}
	quietHours, err := ParseQuietHours(policy.QuietHours)
	if err != nil {
		return StartResult{}, fmt.Errorf("capacity policy quiet_hours: %w", err)
	}
	outlook.QuietHours = quietHours.Open(now)
	if usage, ok := store.(UsageRepository); ok {
		hours, err := usage.ListUsage(ctx, now.Add(-policy.UsageRetention))
		if err != nil {
			return StartResult{}, err
		}
		outlook.Expected = Forecast(hours, now, work.Run)
	}

	decision := kernel.Start(modelPolicy(policy), host, leases, now, outlook, job)
	if !decision.Run {
		result.Hold = decision.Hold
		result.Reason = holdReason(decision, host, outlook, quietHours, plan.requests, sensing, ledger, policy, now)
		return result, nil
	}
	if !opts.Admit {
		result.Run = true
		return result, nil
	}
	recorded, err := AdmitWork(ctx, store, admitted, admission)
	if err != nil {
		return StartResult{}, err
	}
	if !recorded.Verdict.Granted() {
		result.Hold, result.Reason = kernel.NoRoom, recorded.Verdict.Reason
		return result, nil
	}
	result.Run, result.Claims = true, recorded.Claims
	return result, nil
}

// holdReason words why the model held the work, with the numbers it used. The
// requests are the planned ones, so the amounts are those admission decides.
func holdReason(decision kernel.StartDecision, host kernel.Host, outlook kernel.Outlook, quietHours QuietHours, requests []CapacityRequest, sensing AdmissionSensing, ledger []CapacityClaim, policy Policy, now time.Time) string {
	switch decision.Hold {
	case kernel.BusyAhead:
		for _, req := range requests {
			pool := poolOf(req.ResourceKind, req.GPUIndex)
			expected, known := outlook.Expected[pool]
			if !known {
				return fmt.Sprintf("no usage history yet for the hours this run touches (%s), and it is outside quiet hours %s", req.ResourceKind, quietHours)
			}
			if usable := host[pool].Total - host[pool].Reserve; expected+req.PreferredBytes > usable {
				return fmt.Sprintf("other work is expected to need %s during the run: forecast %s + this job %s exceeds %s", req.ResourceKind,
					amountText(req.ResourceKind, expected), amountText(req.ResourceKind, req.PreferredBytes), amountText(req.ResourceKind, usable))
			}
		}
		return "other work is expected to need the room during the run"
	case kernel.NoRoom:
		// Word the refusal with the same sentence any other request gets.
		for _, req := range requests {
			if verdict := Decide(req, sensing.Snapshot, ledger, policy, now); !verdict.Granted() {
				return verdict.Reason
			}
		}
		return "the host has no room for every part of this job at once"
	default:
		return string(decision.Hold)
	}
}
