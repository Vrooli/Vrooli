package capacity

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/kernel"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostpressure"
)

// AdmissionOptions binds the shared sensing/decision pipeline. ExcludeClaims is
// only the exact reservations this owner is replacing, never other owners.
type AdmissionOptions struct {
	Source         CapacitySource
	MemoryPressure func() hostpressure.Reading
	Attributor     Attributor
	// RequireGPUProcessOwners captures pre-lock attribution when an owner-only
	// resident correction needs to prove exact process ownership.
	RequireGPUProcessOwners bool
	Exec                    ApplyExecutor
	Policy                  Policy
	Enforce                 string
	Clock                   func() time.Time
	ExcludeClaims           []string
	// uncounted marks a decision that is one step of a larger admission; the
	// caller counts the final answer itself.
	uncounted bool
}

// AdmissionSensing is the host observation an admission decision rests on:
// one capacity snapshot and the liveness sweep run against it. It is gathered
// WITHOUT the admission lock - sensing shells out to nvidia-smi, docker and
// systemd and takes seconds on a loaded host - and handed to DecideAdmission,
// which takes the lock only around the ledger read, the decision and the write.
type AdmissionSensing struct {
	Snapshot hostinventory.Snapshot
	// gpuOwners is resolved before the admission lock for owner-specific
	// accounting corrections; those corrections must not shell out while the
	// shared admission lock is held.
	gpuOwners map[int]Attribution
	// Unavailable is non-empty when the host could not be sensed; the decision
	// is then a denial, in advisory mode too.
	Unavailable string
	swept       SweepResult
	sensedAt    time.Time
}

// SensedAt is when the snapshot was taken.
func (a AdmissionSensing) SensedAt() time.Time { return a.sensedAt }

// MaxAdmissionSensingAge bounds how stale sensing may be when the decision is
// made. A caller that queued longer than this for the admission lock senses
// again before it decides (see SenseThenLock).
const MaxAdmissionSensingAge = 10 * time.Second

// SenseAdmission reads the host and sweeps stale claims. It never holds the
// admission lock; every ledger write inside Sweep is its own short transaction.
func SenseAdmission(ctx context.Context, store ClaimRepository, opts AdmissionOptions) (AdmissionSensing, error) {
	source := opts.Source
	if source == nil {
		source = HostInventorySource{}
	}
	snapshot, err := source.Snapshot(ctx)
	if err != nil {
		return AdmissionSensing{Unavailable: err.Error()}, nil
	}
	now := clock.Real{}.Now()
	if opts.Clock != nil {
		now = opts.Clock().UTC()
	}
	attr := opts.Attributor
	if attr == nil {
		attr = NewDockerAttributor()
	}
	var gpuOwners map[int]Attribution
	if opts.RequireGPUProcessOwners {
		gpuOwners = make(map[int]Attribution, len(snapshot.GPUProcesses))
		for _, process := range snapshot.GPUProcesses {
			gpuOwners[process.PID] = attr.Attribute(ctx, process.PID)
		}
	}
	swept, err := Sweep(ctx, store, snapshot, attr, opts.Policy, now)
	if err != nil {
		return AdmissionSensing{}, err
	}
	return AdmissionSensing{Snapshot: snapshot, gpuOwners: gpuOwners, swept: swept, sensedAt: time.Now()}, nil
}

// SenseThenLock senses outside the admission lock, takes the lock, and
// guarantees the sensing it returns is no older than MaxAdmissionSensingAge at
// the moment the lock is held. If the lock queue made it older, the sensing is
// redone and the lock retaken (bounded), so a long queue never turns into a
// decision on a stale host reading and the lock is still never held while
// sensing. The returned release must be called exactly once.
func SenseThenLock(ctx context.Context, store ClaimRepository, opts AdmissionOptions) (AdmissionSensing, func(), error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		sensing, err := SenseAdmission(ctx, store, opts)
		if err != nil {
			return AdmissionSensing{}, nil, err
		}
		release, err := LockAdmission(ctx, store)
		if err != nil {
			return AdmissionSensing{}, nil, err
		}
		if sensing.Unavailable != "" || time.Since(sensing.sensedAt) <= MaxAdmissionSensingAge || attempt == 2 {
			return sensing, release, nil
		}
		release()
		lastErr = fmt.Errorf("admission sensing aged past %s while queued for the admission lock", MaxAdmissionSensingAge)
	}
	return AdmissionSensing{}, nil, lastErr
}

// EvaluateAdmission is the shared native CLI/resource decision boundary. It
// senses once, preserves residents through Sweep, applies pressure policy and
// realizes only the reclaim cohort selected by Decide. Recording is separate
// from a grant; unavailable sensing is a denial, including in advisory mode.
// Callers that hold the admission lock use SenseThenLock + DecideAdmission so
// the lock never spans sensing.
func EvaluateAdmission(ctx context.Context, store ClaimRepository, req CapacityRequest, opts AdmissionOptions) (Verdict, error) {
	sensing, err := SenseAdmission(ctx, store, opts)
	if err != nil {
		return Verdict{}, err
	}
	return DecideAdmission(ctx, store, req, opts, sensing)
}

// DecideAdmission is the decision half of EvaluateAdmission: it reads the
// ledger, applies pressure policy and Decide to sensing taken earlier, and
// realizes the selected reclaim cohort. The answer is counted in the usage
// record once, whatever it is.
func DecideAdmission(ctx context.Context, store ClaimRepository, req CapacityRequest, opts AdmissionOptions, sensing AdmissionSensing) (Verdict, error) {
	verdict, err := decideAdmission(ctx, store, req, opts, sensing)
	if err == nil && !opts.uncounted {
		countAdmission(ctx, store, opts, req, &verdict)
	}
	return verdict, err
}

func decideAdmission(ctx context.Context, store ClaimRepository, req CapacityRequest, opts AdmissionOptions, sensing AdmissionSensing) (Verdict, error) {
	if sensing.Unavailable != "" {
		return Verdict{Kind: VerdictDeny, Refusal: string(kernel.Unsensed), Reason: "capacity sensing unavailable: " + sensing.Unavailable}, nil
	}
	snapshot, swept := sensing.Snapshot, sensing.swept
	now := clock.Real{}.Now()
	if opts.Clock != nil {
		now = opts.Clock().UTC()
	}
	ledger, err := store.ListClaims(ctx, ClaimFilter{ResourceKind: req.ResourceKind, Statuses: ActiveClaimStatuses()})
	if err != nil {
		return Verdict{}, err
	}
	ledger = slices.DeleteFunc(ledger, func(c CapacityClaim) bool {
		return slices.Contains(opts.ExcludeClaims, c.ClaimID) && c.OwnerKind == req.OwnerKind && c.OwnerID == req.OwnerID
	})
	policy := opts.Policy
	verdict := DecideUnderPressure(req, snapshot, ledger, policy, now, PressureReader(opts.MemoryPressure, opts.Source == nil))
	if len(swept.Deferred) > 0 {
		verdict.Warnings = append(verdict.Warnings, fmt.Sprintf("preserved %d resident claim(s) whose GPU presence is unverified", len(swept.Deferred)))
	}
	if len(snapshot.GPUs) > 0 && (snapshot.ProbeStatuses["nvidia_gpu"] != "ok" || snapshot.ProbeStatuses["nvidia_gpu_processes"] != "ok") {
		verdict.Warnings = append(verdict.Warnings, "GPU process absence is unverified; resident claims were preserved")
	}
	return AdmitReclaim(ctx, store, req.Priority, verdict, ledger, opts.Exec, policy, opts.Enforce, now), nil
}

// countAdmission counts one final admission answer in the usage record. The
// count is an observation: a ledger that cannot take it adds a warning and
// never changes the answer.
func countAdmission(ctx context.Context, store ClaimRepository, opts AdmissionOptions, req CapacityRequest, verdict *Verdict) {
	usage, ok := store.(UsageRepository)
	if !ok {
		return
	}
	now := clock.Real{}.Now()
	if opts.Clock != nil {
		now = opts.Clock().UTC()
	}
	if err := usage.RecordAdmission(ctx, now, req, *verdict); err != nil {
		verdict.Warnings = append(verdict.Warnings, "admission was not counted in the usage record: "+err.Error())
	}
}
