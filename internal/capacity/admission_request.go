package capacity

import (
	"context"
	"reflect"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
)

func claimMatchesResourceRequest(claim CapacityClaim, req CapacityRequest) bool {
	return claimMatchesResourceTarget(claim, req) &&
		claimMatchesResourceSizing(claim, req) &&
		claimMatchesResourcePolicy(claim, req) &&
		reflect.DeepEqual(claim.DegradeProfile, req.Profile)
}

func claimMatchesResourceTarget(claim CapacityClaim, req CapacityRequest) bool {
	return claim.ResourceKind == req.ResourceKind &&
		(req.ResourceKind != ResourceKindVRAM || sameGPU(claim.GPUIndex, req.GPUIndex))
}

func claimMatchesResourceSizing(claim CapacityClaim, req CapacityRequest) bool {
	return claim.PreferredBytes == req.PreferredBytes && claim.FloorBytes == req.FloorBytes
}

func claimMatchesResourcePolicy(claim CapacityClaim, req CapacityRequest) bool {
	return claim.Priority == req.Priority && claim.Protected == req.Protected &&
		claim.YieldWhenIdle == req.YieldWhenIdle && claim.IdleUnloadTTL == req.IdleUnloadTTL &&
		claim.IdleGrace == req.IdleGrace
}

// keepsHolding reports a claim that holds more than the sized preferred amount
// under the current manifest policy and that convergeTo, the rule the sweep
// also applies, would not shrink: its owner has not been idle past its grace.
// Re-admission keeps it rather than shrink running work. Growing is never held
// back.
func keepsHolding(claim CapacityClaim, req CapacityRequest, policy Policy, now time.Time) bool {
	return claimMatchesLifecyclePolicy(claim, req) && claim.AmountBytes > req.PreferredBytes &&
		convergeTo(claim, req.PreferredBytes, policy, now) == claim.AmountBytes
}

// admitNow is the decision time of a resource admission.
func admitNow(opts AdmitOptions) time.Time {
	if opts.Clock != nil {
		return opts.Clock().UTC()
	}
	return clock.Real{}.Now().UTC()
}

// sizingWarnings says when a ladder was not sized from evidence.
func sizingWarnings(ladder SizedLadder) []string {
	if ladder.Unresolved == "" {
		return nil
	}
	return []string{"sized from declared amounts: " + ladder.Unresolved}
}

func claimMatchesLifecyclePolicy(claim CapacityClaim, req CapacityRequest) bool {
	if req.OwnerID == "whisper" && req.Profile != nil && req.Profile.Model.Complete() && (claim.DegradeProfile == nil || claim.DegradeProfile.Model != req.Profile.Model) {
		return false
	}
	return claim.OwnerKind == req.OwnerKind && claim.OwnerID == req.OwnerID &&
		claim.ResourceKind == req.ResourceKind &&
		(req.ResourceKind != ResourceKindVRAM || sameGPU(claim.GPUIndex, req.GPUIndex)) &&
		claim.Priority == req.Priority && claim.Protected == req.Protected &&
		claim.YieldWhenIdle == req.YieldWhenIdle &&
		claim.IdleUnloadTTL == req.IdleUnloadTTL && claim.IdleGrace == req.IdleGrace
}

// normalizeAdmitTTL resolves the heartbeat TTL for a reused claim: a declared
// positive TTL is honored, otherwise the engine default (the sweep keeps
// residents alive regardless, but a renewed deadline gives the next sweep slack).
func normalizeAdmitTTL(ttl time.Duration) time.Duration {
	if ttl > 0 {
		return ttl
	}
	return DefaultHeartbeatTTL
}

func (spec ResourceClaimSpec) toRequest(resourceName string) CapacityRequest {
	kind := spec.ResourceKind
	if kind == "" {
		kind = ResourceKindVRAM
	}
	ttl := time.Duration(spec.TTLSeconds) * time.Second
	return CapacityRequest{
		OwnerKind:      OwnerKindResource,
		OwnerID:        resourceName,
		ResourceKind:   kind,
		GPUIndex:       nil,
		PreferredBytes: spec.PreferredBytes,
		FloorBytes:     spec.FloorBytes,
		Priority:       ParsePriorityTier(spec.Priority),
		Protected:      spec.Protected,
		YieldWhenIdle:  spec.YieldWhenIdle,
		IdleUnloadTTL:  time.Duration(spec.IdleUnloadTTLSeconds) * time.Second,
		IdleGrace:      time.Duration(spec.IdleGraceSeconds) * time.Second,
		Profile:        spec.Profile,
		TTL:            ttl,
	}
}

func openAdmitStore(ctx context.Context, opts AdmitOptions) (AdmitStore, error) {
	if opts.OpenStore != nil {
		return opts.OpenStore(ctx)
	}
	cfg := Config{}
	if opts.Clock != nil {
		cfg.Clock = clockAdapter(opts.Clock)
	}
	return NewSQLiteStore(ctx, cfg)
}

type clockAdapter func() time.Time

func (c clockAdapter) Now() time.Time { return c() }

// WithResourceAdmission keeps the exact manifest-derived claim alive throughout
// a bounded start/restart operation, including CPU-only verification/loading.
// Ordinary starts remain advisory. Explicit NoReclaim refuses startup when
// admission or the initial startup lease cannot be established.
// Completion hands residency to the resource companion with one final renewal.
// Failure/cancellation does not mean the supervised process stopped, so it never
// releases the claim. Explicit verified stop owns release.
func WithResourceAdmission(ctx context.Context, opts AdmitOptions, run func(context.Context) error) error {
	return withResourceAdmissionTicks(ctx, opts, nil, run)
}
