package capacity

import (
	"fmt"
	"sort"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// stepCandidate is one grantable amount considered by Decide.
type stepCandidate struct {
	label  string
	amount int64
}

// Decide renders an admission verdict for a request against a live snapshot,
// the current ledger, and policy. It is pure: capacity arrives via the snapshot
// and `now` is the decision time.
//
// The decision itself is the capacity model's (kernel.Decide): a pool's
// occupied amount is what sensing shows plus the part of each live claim that
// sensing does not yet attribute to it, and a claim is reclaimed only when its
// owner has reported idle for its full grace and it gives way to the requester.
// This function reads the request, snapshot and ledger as that model and words
// the answer.
//
// The ledger passed in should be the active claims on the same resource; a
// caller re-deciding an existing owner excludes that owner's own claims.
func Decide(req CapacityRequest, snapshot hostinventory.Snapshot, ledger []CapacityClaim, policy Policy, now time.Time) Verdict {
	if policy.IdleGrace < 0 {
		policy = DefaultPolicy()
	}
	candidates, err := buildCandidates(req)
	if err != nil {
		return Verdict{Kind: VerdictDeny, Refusal: string(kernel.Unsized), Reason: err.Error()}
	}
	pool, state, warn, problem := sensePool(req.ResourceKind, req.GPUIndex, snapshot)
	if problem != "" {
		return Verdict{Kind: VerdictDeny, Refusal: string(kernel.Unsensed), Reason: problem}
	}
	// Swap occupancy is the fallback pressure reading when fresh memory PSI is
	// unavailable. Production adapters first apply MemoryPressurePolicy; a
	// measured clear PSI switches this reading off, never the fit check.
	if req.ResourceKind == ResourceKindRAM {
		state.Pressured = SwapPressure(snapshot, policy.SwapPressureThresholdPct)
	}

	say := func(amount int64) string { return amountText(req.ResourceKind, amount) }
	host := kernel.Host{pool: state}
	leases := leasesOn(pool, ledger, policy, now)
	request := kernel.Request{Tier: tierOf(req.Priority), NoReclaim: req.NoReclaim}
	for _, candidate := range candidates {
		request.Rungs = append(request.Rungs, kernel.Demand{pool: candidate.amount})
	}
	modelled := modelPolicy(policy)
	decision := kernel.Decide(modelled, host, leases, now, request)

	room, known := kernel.Headroom(host, leases, now, pool)
	if !known {
		return Verdict{Kind: VerdictDeny, Refusal: string(kernel.Unsensed), Reason: "capacity accounting is outside the supported range"}
	}
	free := room.Free
	reclaimable := kernel.Reclaimable(modelled, leases, now, request)
	yielding := kernel.Yielding(modelled, leases, now, request)
	availableNow := room.AvailableAfter(kernel.Returned(reclaimable, pool))
	afterIdle := room.AvailableAfter(kernel.Returned(yielding, pool))
	top, floor := candidates[0], candidates[len(candidates)-1]
	held := kernel.HeldBy(leases, now, pool)
	overlap := min(kernel.Attributed(leases, now, pool), state.Observed)
	budgets := []PoolBudget{{Pool: string(pool), Total: state.Total, Observed: state.Observed,
		Held: held, Attributed: overlap, Unobserved: held - overlap, Reserve: state.Reserve, Free: free, Deficit: room.Deficit,
		AfterReclaim: availableNow, AfterIdle: afterIdle, Requested: top.amount}}
	detail := ""
	if req.ResourceKind == ResourceKindVRAM {
		detail = fmt.Sprintf(" (%s measured on the GPU, %s reserved beyond measured use", say(state.Observed), say(held-overlap))
		if state.Reserve > 0 {
			detail += ", " + say(state.Reserve) + " held by the driver"
		}
		if room.Deficit > 0 {
			detail += ", " + say(room.Deficit) + " over capacity"
		}
		detail += ")"
	}

	switch decision.Kind {
	case kernel.Grant:
		granted := candidates[decision.Rung]
		v := Verdict{Kind: VerdictGrant, Budgets: budgets, GrantedBytes: granted.amount, Step: granted.label}
		if len(decision.Reclaim) > 0 {
			v.ReclaimTargets = decision.Reclaim
			v.ReclaimBytes = room.RequiredReclaim(granted.amount)
			v.Warnings = append(v.Warnings, fmt.Sprintf("grant requires reclaiming %d eligible idle claim(s)", len(decision.Reclaim)))
		}
		if decision.Rung > 0 {
			v.Kind = VerdictDegrade
			v.Reason = fmt.Sprintf("preferred %s exceeds the %s available; granted step %q (%s)", say(top.amount), say(availableNow), granted.label, say(granted.amount))
		}
		if warn != "" {
			v.Warnings = append(v.Warnings, warn)
		}
		return v
	case kernel.Queue:
		return Verdict{
			Kind:          VerdictQueue,
			Budgets:       budgets,
			QueuePosition: aheadOf(leases, yielding, request.Tier, now) + 1,
			Reason:        fmt.Sprintf("needs %s and %s is available now; waiting for %d reclaimable claim(s) to idle", say(floor.amount), say(availableNow), len(yielding)) + detail,
		}
	default:
		refusal := string(decision.Why)
		switch decision.Why {
		case kernel.Pressured:
			return Verdict{Kind: VerdictDeny, Budgets: budgets, Refusal: refusal, Reason: fmt.Sprintf("host is under swap pressure (at or above %d%% of swap in use); "+
				"current memory PSI is unavailable; admission conservatively refuses more RAM", policy.SwapPressureThresholdPct)}
		case kernel.Insufficient:
			if req.NoReclaim {
				return Verdict{Kind: VerdictDeny, Budgets: budgets, Refusal: refusal, Reason: fmt.Sprintf("insufficient %s: needs %s and %s is free (no-reclaim request: other owners' claims were not reclaimed)", req.ResourceKind, say(floor.amount), say(free)) + detail}
			}
			return Verdict{Kind: VerdictDeny, Budgets: budgets, Refusal: refusal, Reason: fmt.Sprintf("insufficient %s: needs %s and %s is available now (%s free + %s held by claims already reclaimable at this priority); if every claim reclaimable at this priority went idle %s would be available",
				req.ResourceKind, say(floor.amount), say(availableNow), say(free), say(availableNow-free), say(afterIdle)) + detail}
		default:
			return Verdict{Kind: VerdictDeny, Budgets: budgets, Refusal: refusal, Reason: fmt.Sprintf("%s request refused: %s", req.ResourceKind, refusal)}
		}
	}
}

// amountText words an amount in its pool's unit: cores for CPU, binary sizes
// for memory.
func amountText(resourceKind string, amount int64) string {
	if resourceKind == ResourceKindCPU {
		return fmt.Sprintf("%.1f cores", float64(amount)/milliPerCore)
	}
	return humanBytes(amount)
}

// aheadOf counts the live claims on the pool that will not give way and sit at
// or above the requester's tier: the work a queued request waits behind.
func aheadOf(leases, yielding []kernel.Lease, tier kernel.Tier, now time.Time) int {
	gives := make(map[string]bool, len(yielding))
	for _, l := range yielding {
		gives[l.ID] = true
	}
	ahead := 0
	for _, l := range leases {
		if l.Live(now) && !gives[l.ID] && l.Tier >= tier {
			ahead++
		}
	}
	return ahead
}

// buildCandidates derives the descending grantable steps for a request. When a
// degrade profile is declared its steps are authoritative; otherwise the steps
// are {preferred} and, if distinct and positive, {floor}.
func buildCandidates(req CapacityRequest) ([]stepCandidate, error) {
	if req.PreferredBytes < 0 || req.FloorBytes < 0 {
		return nil, fmt.Errorf("%w: byte amounts must be non-negative", ErrInvalidClaim)
	}
	if req.FloorBytes > req.PreferredBytes && req.PreferredBytes > 0 {
		return nil, fmt.Errorf("%w: floor %d exceeds preferred %d", ErrInvalidClaim, req.FloorBytes, req.PreferredBytes)
	}
	var cands []stepCandidate
	if req.Profile != nil && len(req.Profile.Steps) > 0 {
		for _, st := range req.Profile.Steps {
			if st.AmountBytes < 0 {
				return nil, fmt.Errorf("%w: profile step %q has negative amount", ErrInvalidClaim, st.Label)
			}
			cands = append(cands, stepCandidate{label: st.Label, amount: st.AmountBytes})
		}
	} else {
		cands = append(cands, stepCandidate{label: "preferred", amount: req.PreferredBytes})
		if req.FloorBytes > 0 && req.FloorBytes < req.PreferredBytes {
			cands = append(cands, stepCandidate{label: "floor", amount: req.FloorBytes})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].amount > cands[j].amount })
	return cands, nil
}
