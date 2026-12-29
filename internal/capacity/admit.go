package capacity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// OperationLeaseTTL is how long an operation's claims survive without a
// heartbeat. An operation renews at a third of it.
const OperationLeaseTTL = 15 * time.Minute

// operationCleanupTimeout bounds the rollback of a partly recorded admission.
// It outlives one SQLite busy wait so a contended ledger does not strand a
// claim the caller was never told about.
const operationCleanupTimeout = 15 * time.Second

// Part is one pool's share of a unit of work.
type Part struct {
	ResourceKind string
	GPUIndex     *int
	Amount       int64
}

// Work is one operation admitted as a whole: every part is granted or none is.
// It is the demand of the capacity model, written in the ledger's terms.
type Work struct {
	OwnerID    string
	InstanceID string
	Priority   int
	Parts      []Part
	// NoReclaim takes only capacity that is already free.
	NoReclaim bool
	// Holder is the process that holds the lease. Its claims are released when
	// it is proven gone, and GPU processes in its tree are attributed to it.
	Holder Holder
	// Deferred marks work started by the deferred queue, so its use is left out
	// of the forecast deferred work reads.
	Deferred bool
	// TTL overrides OperationLeaseTTL.
	TTL time.Duration
}

// WorkAdmission is the answer for a unit of work. Claims is empty unless the
// verdict is a grant.
type WorkAdmission struct {
	Verdict Verdict
	// Refused is the part that did not fit, when the verdict is not a grant.
	Refused *Part
	Claims  []CapacityClaim
}

func (w Work) validate() error {
	if strings.TrimSpace(w.OwnerID) == "" {
		return fmt.Errorf("%w: work needs an owner", ErrInvalidClaim)
	}
	if len(w.Parts) == 0 {
		return fmt.Errorf("%w: work for %s names no capacity; unknown size is not zero", ErrInvalidClaim, w.OwnerID)
	}
	seen := map[string]bool{}
	for _, part := range w.Parts {
		if part.Amount <= 0 {
			return fmt.Errorf("%w: work for %s asks for a non-positive %s amount", ErrInvalidClaim, w.OwnerID, part.ResourceKind)
		}
		pool := string(poolOf(part.ResourceKind, part.GPUIndex))
		if seen[pool] {
			return fmt.Errorf("%w: work for %s names %s twice", ErrInvalidClaim, w.OwnerID, pool)
		}
		seen[pool] = true
	}
	return nil
}

type reclaimProgressKey struct{}

// WithReclaimProgress observes the start of enforced owner handoff. The
// observer runs synchronously outside the admission lock. It must not call
// the broker. A probe and a grant from free capacity never invoke it.
func WithReclaimProgress(ctx context.Context, notify func()) context.Context {
	if notify == nil {
		return ctx
	}
	return context.WithValue(ctx, reclaimProgressKey{}, notify)
}

// AdmitWork is the admission pipeline for operations. It senses the host and
// sweeps the ledger, decides every part with the same rule as any other
// request, and records the claims only when all parts are granted.
//
// Every admission is decided and recorded under the admission lock, so two
// requests cannot spend the same free capacity. Reclaim calls the owners of
// idle claims, and the lock is never held across those calls: when work that
// may reclaim does not fit in free capacity, the lock is dropped, the owners
// are asked to give capacity back, and the work is then decided again under
// the lock against what is actually free. A grant never rests on capacity an
// owner has only been asked for. Reclaim happens only when enforcement is on.
func AdmitWork(ctx context.Context, store AdmitStore, work Work, opts AdmissionOptions) (WorkAdmission, error) {
	if err := work.validate(); err != nil {
		return WorkAdmission{Verdict: Verdict{Kind: VerdictDeny, Reason: err.Error()}}, err
	}
	plan, err := planWork(ctx, store, work, opts)
	if err != nil {
		return WorkAdmission{}, err
	}
	work, opts, ttl, declared, sizingWarnings, requests := plan.work, plan.opts, plan.ttl, plan.declared, plan.warnings, plan.requests

	admission, needsReclaim, err := admitLocked(ctx, store, work, requests, declared, opts, ttl)
	if err != nil || len(needsReclaim) == 0 {
		admission.Verdict.Warnings = append(admission.Verdict.Warnings, sizingWarnings...)
		return admission, err
	}
	// Some part fits only once idle claims step down. Ask their owners, with
	// no lock held, then decide again from free capacity alone.
	part := work.Parts[needsReclaim[0]]
	if opts.Enforce != EnforceOn {
		return refusal(Verdict{Kind: VerdictQueue,
			Reason: fmt.Sprintf("%s fits only after reclaiming idle claims, and enforcement is %s", part.ResourceKind, opts.Enforce)}, part), nil
	}
	if notify, _ := ctx.Value(reclaimProgressKey{}).(func()); notify != nil {
		notify()
	}
	sensing, err := SenseAdmission(ctx, store, opts)
	if err != nil {
		return WorkAdmission{}, err
	}
	asking := opts
	asking.uncounted = true
	for _, i := range needsReclaim {
		verdict, err := DecideAdmission(ctx, store, requests[i], asking, sensing)
		if err != nil {
			return WorkAdmission{}, err
		}
		if !verdict.Granted() {
			countAdmission(ctx, store, opts, requests[i], &verdict)
			return refusal(verdict, work.Parts[i]), nil
		}
	}
	for i := range requests {
		requests[i].NoReclaim = true
	}
	admission, _, err = admitLocked(ctx, store, work, requests, declared, opts, ttl)
	admission.Verdict.Warnings = append(admission.Verdict.Warnings, sizingWarnings...)
	if err == nil && !admission.Verdict.Granted() {
		// The owners stepped down but the host does not show the room yet.
		admission.Verdict.Kind = VerdictQueue
		admission.Verdict.Reason = "idle claims were reclaimed and their capacity is not free yet: " + admission.Verdict.Reason
	}
	return admission, err
}

// workPlan is a unit of work read as the ledger's requests: its parts sized
// the way an admission sizes them, the caller's declared amounts, and the
// admission options with the policy and enforcement mode resolved. Admission
// and probing build it the same way, so both decide the same requests.
type workPlan struct {
	work     Work
	opts     AdmissionOptions
	ttl      time.Duration
	declared []int64
	warnings []string
	requests []CapacityRequest
}

// planWork resolves the policy, sizes the parts and writes the requests. work
// has been validated.
func planWork(ctx context.Context, store AdmitStore, work Work, opts AdmissionOptions) (workPlan, error) {
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return workPlan{}, err
	}
	opts.Policy = policy
	if opts.Enforce == "" {
		opts.Enforce = policy.EffectiveEnforce(os.Getenv(EnvEnforce))
	}
	ttl := work.TTL
	if ttl <= 0 {
		ttl = OperationLeaseTTL
	}
	declared, warnings := sizeOperationParts(ctx, store, &work, policy)
	requests := make([]CapacityRequest, len(work.Parts))
	for i, part := range work.Parts {
		requests[i] = CapacityRequest{
			OwnerKind: OwnerKindOp, OwnerID: work.OwnerID, InstanceID: work.InstanceID,
			ResourceKind: part.ResourceKind, GPUIndex: part.GPUIndex,
			PreferredBytes: part.Amount, FloorBytes: part.Amount,
			Priority: work.Priority, NoReclaim: work.NoReclaim, Holder: work.Holder, Deferred: work.Deferred, TTL: ttl,
		}
	}
	return workPlan{work: work, opts: opts, ttl: ttl, declared: declared, warnings: warnings, requests: requests}, nil
}

// WorkProbe is the answer to "would this work be admitted now?" Nothing was
// recorded, counted or reclaimed to give it.
type WorkProbe struct {
	// Verdict is a grant when every part is decided as granted. Its
	// ReclaimBytes and ReclaimTargets then name what admission would have to
	// step down; both are empty when the work fits in free capacity. Any other
	// verdict is the refusal of the first part that did not fit.
	Verdict Verdict
	// Refused is that part, when the verdict is not a grant.
	Refused *Part
	// Enforce is the policy's enforcement mode: whether admission would really
	// reclaim (on) or only report that it would need to (advisory, off).
	Enforce string
}

// ProbeWork decides a unit of work exactly as AdmitWork does - the same
// validation, sizing, sensing and per-part decision - and stops before
// anything is recorded. It takes no admission lock because nothing is spent,
// counts no admission in the usage record, and asks no owner to step down.
// Sensing still sweeps the ledger as it does for every decision.
func ProbeWork(ctx context.Context, store AdmitStore, work Work, opts AdmissionOptions) (WorkProbe, error) {
	if err := work.validate(); err != nil {
		return WorkProbe{Verdict: Verdict{Kind: VerdictDeny, Reason: err.Error()}}, err
	}
	plan, err := planWork(ctx, store, work, opts)
	if err != nil {
		return WorkProbe{}, err
	}
	sensing, err := SenseAdmission(ctx, store, plan.opts)
	if err != nil {
		return WorkProbe{}, err
	}
	verdicts, refused, _, err := decideParts(ctx, store, plan.requests, plan.opts, sensing)
	if err != nil {
		return WorkProbe{}, err
	}
	probe := WorkProbe{Enforce: plan.opts.Enforce}
	if refused >= 0 {
		part := plan.work.Parts[refused]
		probe.Verdict, probe.Refused = verdicts[refused], &part
		probe.Verdict.Warnings = append(probe.Verdict.Warnings, plan.warnings...)
		return probe, nil
	}
	probe.Verdict = Verdict{Kind: VerdictGrant}
	for _, verdict := range verdicts {
		probe.Verdict.Warnings = append(probe.Verdict.Warnings, verdict.Warnings...)
		probe.Verdict.Budgets = append(probe.Verdict.Budgets, verdict.Budgets...)
		probe.Verdict.ReclaimBytes += verdict.ReclaimBytes
		probe.Verdict.ReclaimTargets = append(probe.Verdict.ReclaimTargets, verdict.ReclaimTargets...)
	}
	probe.Verdict.Warnings = append(probe.Verdict.Warnings, plan.warnings...)
	return probe, nil
}

func refusal(verdict Verdict, part Part) WorkAdmission {
	return WorkAdmission{Verdict: verdict, Refused: &part}
}

// sizeOperationParts sizes each RAM part through the Sizer: the caller's amount
// is the declared figure and the owner family's footprint is the evidence. A
// settled footprint sets the amount, an unsettled one can only raise it, and
// none leaves it. work's parts are replaced by sized copies; declared holds the
// caller's amounts, which each recorded claim keeps as its preferred amount so
// the claim view shows declared beside sized. CPU is compressible and keeps its
// declared amount.
func sizeOperationParts(ctx context.Context, store AdmitStore, work *Work, policy Policy) (declared []int64, warnings []string) {
	work.Parts = append([]Part(nil), work.Parts...)
	declared = make([]int64, len(work.Parts))
	var sizer *Sizer
	for i, part := range work.Parts {
		declared[i] = part.Amount
		if part.ResourceKind != ResourceKindRAM {
			continue
		}
		if sizer == nil {
			loaded := OperationSizer(ctx, store, work.OwnerID, policy)
			sizer = &loaded
		}
		rung, unresolved := sizer.Operation(work.OwnerID, part.Amount)
		work.Parts[i].Amount = rung.AmountBytes
		if unresolved != "" {
			warnings = append(warnings, "operation RAM is its declared amount: "+unresolved)
		}
	}
	return declared, warnings
}

// decideParts is the one decision every admission and every probe makes: each
// request decided against one sensing, in order, without acting - reclaim
// callbacks must never run under the admission lock, and a probe must not run
// them at all. It stops at the first part that is not granted and returns its
// index (refused, -1 when none); needsReclaim lists the granted parts that
// would need idle claims stepped down. Nothing is counted or recorded.
func decideParts(ctx context.Context, store AdmitStore, requests []CapacityRequest, opts AdmissionOptions, sensing AdmissionSensing) (verdicts []Verdict, refused int, needsReclaim []int, err error) {
	deciding := opts
	deciding.Enforce, deciding.uncounted = EnforceAdvisory, true
	verdicts = make([]Verdict, len(requests))
	for i, req := range requests {
		verdict, err := DecideAdmission(ctx, store, req, deciding, sensing)
		if err != nil {
			return nil, -1, nil, err
		}
		verdicts[i] = verdict
		if !verdict.Granted() {
			return verdicts, i, nil, nil
		}
		if len(verdict.ReclaimTargets) > 0 {
			needsReclaim = append(needsReclaim, i)
		}
	}
	return verdicts, -1, needsReclaim, nil
}

// admitLocked decides every request under the admission lock and records the
// claims when all are granted from free capacity. needsReclaim lists the parts
// that would be granted only by reclaiming idle claims; nothing is recorded
// then, and nothing has been reclaimed.
func admitLocked(ctx context.Context, store AdmitStore, work Work, requests []CapacityRequest, declared []int64, opts AdmissionOptions, ttl time.Duration) (admission WorkAdmission, needsReclaim []int, err error) {
	sensing, release, err := SenseThenLock(ctx, store, opts)
	if err != nil {
		return WorkAdmission{}, nil, err
	}
	defer release()
	verdicts, refused, needsReclaim, err := decideParts(ctx, store, requests, opts, sensing)
	if err != nil {
		return WorkAdmission{}, nil, err
	}
	if refused >= 0 {
		countAdmission(ctx, store, opts, requests[refused], &verdicts[refused])
		return refusal(verdicts[refused], work.Parts[refused]), nil, nil
	}
	if len(needsReclaim) > 0 {
		return WorkAdmission{}, needsReclaim, nil
	}
	admission = WorkAdmission{Verdict: Verdict{Kind: VerdictGrant}}
	for i, req := range requests {
		claim := req.Claim(verdicts[i])
		// The preferred amount is what the caller declared; the grant is sized.
		claim.PreferredBytes = declared[i]
		// An operation holds its claims while it works; its owner reports idle.
		claim.ActivityState = ActivityActive
		recorded, err := store.CreateClaim(ctx, claim, ttl)
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), operationCleanupTimeout)
			defer cancel()
			errs := []error{fmt.Errorf("record %s capacity claim: %w", req.ResourceKind, err)}
			for _, created := range admission.Claims {
				if _, releaseErr := store.ReleaseClaim(cleanup, created.ClaimID); releaseErr != nil {
					errs = append(errs, fmt.Errorf("roll back capacity claim %s: %w", created.ClaimID, releaseErr))
				}
			}
			return WorkAdmission{}, nil, errors.Join(errs...)
		}
		admission.Claims = append(admission.Claims, recorded)
		admission.Verdict.Budgets = append(admission.Verdict.Budgets, verdicts[i].Budgets...)
		admission.Verdict.Warnings = append(admission.Verdict.Warnings, verdicts[i].Warnings...)
		countAdmission(ctx, store, opts, req, &verdicts[i])
	}
	return admission, nil, nil
}
