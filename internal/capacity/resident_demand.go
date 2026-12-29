package capacity

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// ResidentDemandResult distinguishes a successful idle activity report from
// a complete footprint measurement. Only the latter settles idle sizing.
type ResidentDemandResult struct {
	CapacityClaim
	PendingIdle bool
}

// SetResidentDemand is for the owner's exclusive, drained work boundary.
// The caller serializes the last completion with the next first request and
// MUST withhold all GPU work until the active transition succeeds. A passive
// activity report, a timer or a low utilization sample grants no such authority.
//
// A loaded idle worker keeps its measured residency plus the sizing margin.
// PreferredBytes stays the admitted work budget. A subsequent request buys
// the difference under the operation admission lock, without reclaim. Both
// state and bytes change in one generation-checked write. Non-participants
// retain the ordinary reservation for their full lifetime.
func SetResidentDemand(ctx context.Context, store AdmitStore, resource string, active bool, opts AdmitOptions) (ResidentDemandResult, error) {
	writer, ok := store.(interface {
		reportActivity(context.Context, string, int64, string, *int64) (CapacityClaim, error)
	})
	if !ok {
		return ResidentDemandResult{}, fmt.Errorf("%w: resident demand requires an atomic store", ErrInvalidClaim)
	}
	c, err := residentBudget(ctx, store, resource, opts.Root)
	if err != nil {
		return ResidentDemandResult{}, err
	}
	// A fully reserved worker can start without probing the host. A
	// concurrent degrade invalidates the compare-and-swap in reportActivity.
	if active && c.AmountBytes >= c.PreferredBytes {
		updated, err := store.ReportActivity(ctx, c.ClaimID, c.Generation, ActivityActive)
		return ResidentDemandResult{CapacityClaim: updated}, err
	}
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return ResidentDemandResult{}, err
	}
	ao := AdmissionOptions{Source: opts.Source, Attributor: opts.Attributor, Clock: opts.Clock, Policy: policy}
	sensed, release, err := SenseThenLock(ctx, store, ao)
	if err != nil {
		return ResidentDemandResult{}, err
	}
	defer release()
	current, err := residentBudget(ctx, store, resource, opts.Root)
	if err != nil {
		return ResidentDemandResult{}, err
	}
	if current.ClaimID != c.ClaimID || current.Generation != c.Generation {
		return ResidentDemandResult{}, fmt.Errorf("%w: %s reservation changed during sensing", ErrStaleGeneration, resource)
	}
	if active {
		verdict, err := DecideAdmission(ctx, store, residentBurstRequest(c), ao, sensed)
		if err != nil {
			return ResidentDemandResult{}, err
		}
		if !verdict.Granted() {
			return ResidentDemandResult{}, &NoReclaimRefusal{Verdict: verdict}
		}
		updated, err := writer.reportActivity(ctx, c.ClaimID, c.Generation, ActivityActive, &c.PreferredBytes)
		return ResidentDemandResult{CapacityClaim: updated}, err
	}
	// An incomplete sample still permits reporting idle, never a reduction.
	// An unrelated job can temporarily obscure process attribution. Retain
	// the budget and retry at the next heartbeat while a reduction is possible.
	target := c.AmountBytes
	pending := c.YieldWhenIdle && !c.Protected && c.AmountBytes > c.FloorBytes
	obs, found := sensed.swept.observations[c.ClaimID]
	if pending && found && obs.complete && obs.generation == c.Generation {
		_, state, _, problem := sensePool(ResourceKindVRAM, c.GPUIndex, sensed.Snapshot)
		if problem == "" && obs.bytes <= state.Observed {
			pending = false
			// The current grant's floor still binds the actuator and the
			// admission ledger, even when the owner declares zero at that step.
			target = max(c.FloorBytes, kernel.IdleTarget(sizingHeadroomPct(policy), c.AmountBytes, obs.bytes, true))
		}
	}
	if c.ActivityState != ActivityIdle || target != c.AmountBytes {
		current, err = writer.reportActivity(ctx, c.ClaimID, c.Generation, ActivityIdle, &target)
	}
	return ResidentDemandResult{CapacityClaim: current, PendingIdle: pending}, err
}

// ResidentBudget reads the single granted GPU work budget a private owner
// can gate with SetResidentDemand. It neither changes the grant nor authorizes
// execution. Each wake must still go through SetResidentDemand.
func ResidentBudget(ctx context.Context, store ClaimRepository, resource string) (CapacityClaim, error) {
	return residentBudget(ctx, store, resource, "")
}

func residentBudget(ctx context.Context, store ClaimRepository, resource, root string) (CapacityClaim, error) {
	if strings.TrimSpace(resource) == "" || !filepath.IsLocal(resource) || filepath.Base(resource) != resource || resource == "." {
		return CapacityClaim{}, fmt.Errorf("%w: resident demand requires a resource name", ErrInvalidClaim)
	}
	claims, err := store.ListClaims(ctx, ClaimFilter{OwnerKind: OwnerKindResource, OwnerID: resource,
		ResourceKind: ResourceKindVRAM, Statuses: ActiveClaimStatuses()})
	if err != nil {
		return CapacityClaim{}, err
	}
	if len(claims) == 0 {
		return CapacityClaim{}, fmt.Errorf("%w: no GPU reservation for %s", ErrNotFound, resource)
	}
	if len(claims) != 1 {
		return CapacityClaim{}, fmt.Errorf("%w: %s has %d GPU reservations", ErrInvalidClaim, resource, len(claims))
	}
	c := claims[0]
	if c.OwnerID != resource || c.OwnerKind != OwnerKindResource {
		return CapacityClaim{}, fmt.Errorf("%w: wrong GPU reservation owner for %s", ErrInvalidClaim, resource)
	}
	if !legacyResidentFloor(c) {
		if err := validateResidentBudget(c); err != nil {
			return CapacityClaim{}, err
		}
		return c, nil
	}
	if root == "" {
		root, err = buildinfo.ResolveSourceRoot()
		if err != nil {
			return CapacityClaim{}, err
		}
	}
	spec, found, err := LoadResourceClaimSpec(root, resource)
	if err != nil {
		return CapacityClaim{}, err
	}
	if !found || !matchesLegacyResident(c, spec) {
		return CapacityClaim{}, fmt.Errorf("%w: %s needs a matching declaration for its legacy GPU floor", ErrInvalidClaim, resource)
	}
	return c, nil
}

func validateResidentBudget(c CapacityClaim) error {
	resource := c.OwnerID
	if c.ResourceKind != ResourceKindVRAM || c.Status != StatusGranted || c.AmountBytes <= 0 || c.PreferredBytes <= 0 ||
		c.FloorBytes < 0 || c.FloorBytes > c.AmountBytes || c.DegradeProfile == nil {
		return fmt.Errorf("%w: %s needs a granted GPU placement", ErrInvalidClaim, resource)
	}
	steps := c.DegradeProfile.Steps
	if len(steps) == 0 || steps[0].AmountBytes != c.PreferredBytes {
		return fmt.Errorf("%w: missing GPU work budget for %s", ErrInvalidClaim, resource)
	}
	for _, step := range steps[1:] {
		if step.AmountBytes != 0 || c.FloorBytes != 0 {
			return fmt.Errorf("%w: ambiguous GPU profile for %s", ErrInvalidClaim, resource)
		}
	}
	return nil
}

// Older controllers sized CPU and unloaded placements from GPU observations.
// Only the exact two-step shape with the measured second step stored as the
// floor is eligible. A degraded grant still needs a new admission.
func legacyResidentFloor(c CapacityClaim) bool {
	if c.OwnerKind != OwnerKindResource || c.ResourceKind != ResourceKindVRAM || c.Status != StatusGranted ||
		c.FloorBytes <= 0 || c.FloorBytes >= c.PreferredBytes || c.AmountBytes < c.FloorBytes || c.AmountBytes > c.PreferredBytes ||
		c.DegradeProfile == nil || len(c.DegradeProfile.Steps) != 2 {
		return false
	}
	work, alternative := c.DegradeProfile.Steps[0], c.DegradeProfile.Steps[1]
	return (work.Label == "gpu" || work.Label == "vulkan") && work.AmountBytes == c.PreferredBytes &&
		nonGPUPlacement(alternative.Label) && alternative.AmountBytes == c.FloorBytes
}

// The declaration must prove the alternative is a zero-VRAM placement.
// Compare the full profile and policy at the grant's original sizing. Keep the
// ledger's actual amounts for reclaim, idle retention and burst admission.
func matchesLegacyResident(c CapacityClaim, spec ResourceClaimSpec) bool {
	if !legacyResidentFloor(c) || spec.ResourceKind != ResourceKindVRAM || spec.PreferredBytes <= 0 || spec.FloorBytes != 0 ||
		spec.Profile == nil || len(spec.Profile.Steps) != 2 {
		return false
	}
	work, alternative := spec.Profile.Steps[0], spec.Profile.Steps[1]
	if work.AmountBytes != spec.PreferredBytes || alternative.AmountBytes != 0 {
		return false
	}
	work.AmountBytes, alternative.AmountBytes = c.PreferredBytes, c.FloorBytes
	profile := *spec.Profile
	profile.Steps = []DegradeStep{work, alternative}
	req := spec.toRequest(c.OwnerID)
	req.PreferredBytes, req.FloorBytes, req.Profile = c.PreferredBytes, c.FloorBytes, &profile
	return claimMatchesResourceRequest(c, req)
}

// Revalidate a single live budget while its current claim remains in the
// ledger. Even a zero increment must leave the pool free of a deficit.
func residentBurstRequest(c CapacityClaim) CapacityRequest {
	delta := kernel.BurstDelta(c.AmountBytes, c.PreferredBytes)
	return CapacityRequest{OwnerKind: OwnerKindResource, OwnerID: c.OwnerID, ResourceKind: ResourceKindVRAM,
		GPUIndex: c.GPUIndex, Priority: c.Priority, PreferredBytes: delta, FloorBytes: delta, NoReclaim: true}
}

// The caller holds the admission lock. Reuse only the same manifest,
// placement and grant. A generation change requires a new decision.
func renewResidentBudget(ctx context.Context, store ClaimRepository, c CapacityClaim, ao AdmissionOptions, sensing AdmissionSensing, ttl time.Duration) (AdmissionResult, error) {
	verdict, err := DecideAdmission(ctx, store, residentBurstRequest(c), ao, sensing)
	if err != nil {
		return AdmissionResult{}, err
	}
	result := AdmissionResult{Enforce: ao.Enforce, Verdict: verdict, ttl: ttl}
	if !verdict.Granted() {
		return result, &NoReclaimRefusal{Verdict: verdict}
	}
	if c.AmountBytes < c.PreferredBytes {
		c, err = store.ResizeClaim(ctx, c.ClaimID, c.Generation, c.PreferredBytes)
		if err != nil {
			return AdmissionResult{}, err
		}
	}
	renewed, err := store.HeartbeatClaim(ctx, c.ClaimID, c.Generation, ttl)
	if err != nil {
		return AdmissionResult{}, err
	}
	result.ClaimID, result.ClaimBytes = renewed.ClaimID, renewed.AmountBytes
	result.Verdict.GrantedBytes = renewed.AmountBytes
	result.Verdict.Step = renewed.DegradeProfile.Steps[0].Label
	result.Reason = "revalidated existing resident work budget"
	return result, nil
}
