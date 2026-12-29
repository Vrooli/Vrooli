package capacity

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/hostpressure"
)

// ResourceClaimSpec is the optional `acceleration.claim` block declared in
// resource.json so the lifecycle can claim on its behalf at admission. Absent
// block => the resource is not a capacity adopter and admission is a no-op.
type ResourceClaimSpec struct {
	ResourceKind   string `json:"resource_kind"`
	PreferredBytes int64  `json:"default_preferred_bytes"`
	FloorBytes     int64  `json:"floor_bytes"`
	Priority       string `json:"default_priority"` // tier seed, overridable by operator state
	Confidence     string `json:"confidence"`
	Protected      bool   `json:"protected,omitempty"`
	// YieldWhenIdle opts the resource's claim into the idle-yield rule: an
	// idle (beyond grace) claim yields its capacity to active work at/above the
	// idle_yield_floor. Default false keeps the strict-priority rule.
	YieldWhenIdle bool `json:"yield_when_idle,omitempty"`
	// IdleUnloadTTLSeconds opts the resource into autonomous idle-unload:
	// once its claim has been idle this long the broker proactively unloads it to
	// floor (advisory logs / enforce actuates), accepting a cold start on next use.
	// 0 (the default) disables it for this resource — autonomous unload is opt-in.
	IdleUnloadTTLSeconds int `json:"idle_unload_ttl_seconds,omitempty"`
	// IdleGraceSeconds overrides the global demand-driven reclaim grace for this
	// resource. 0 keeps policy.idle_grace. Use this for warm audio/STT resources
	// that should remain resident briefly after recent use.
	IdleGraceSeconds int             `json:"idle_grace_seconds,omitempty"`
	TTLSeconds       int             `json:"ttl_seconds,omitempty"`
	Profile          *DegradeProfile `json:"profile,omitempty"`
}

// resourceManifestEnvelope is the minimal shape we decode from resource.json —
// we only care about the declared claim and never fail on the rest. The claim
// lives inside the acceleration block, so a resource cannot reserve VRAM
// without declaring the backend it needs it on.
type resourceManifestEnvelope struct {
	Acceleration *struct {
		Claim *ResourceClaimSpec `json:"claim"`
	} `json:"acceleration"`
}

// LoadResourceClaimSpec reads the optional acceleration.claim block from a resource's
// resource.json. ok is false (with nil error) when the file or block is absent.
func LoadResourceClaimSpec(root, resourceName string) (ResourceClaimSpec, bool, error) {
	path := filepath.Join(root, "resources", resourceName, "resource.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ResourceClaimSpec{}, false, nil
		}
		return ResourceClaimSpec{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	var env resourceManifestEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return ResourceClaimSpec{}, false, fmt.Errorf("parse %s acceleration.claim: %w", path, err)
	}
	if env.Acceleration == nil || env.Acceleration.Claim == nil {
		return ResourceClaimSpec{}, false, nil
	}
	return *env.Acceleration.Claim, true, nil
}

// AdmitStore is the ledger surface admission needs.
type AdmitStore interface {
	ClaimRepository
	PolicyRepository
	LockAdmission(context.Context) (func(), error)
	Close() error
}

// AdmitOptions configures a single resource admission. Seams are injectable for
// tests; nil values resolve production defaults.
type AdmitOptions struct {
	// ExpectedModel binds a managed launch to the same configuration read by admission.
	ExpectedModel ModelIdentity
	// NoReclaim makes this startup a required admission from already-free capacity.
	NoReclaim bool
	// PreferredBytesOverride replaces the manifest's preferred/floor rung for
	// an owner-controlled model reservation. It is valid only with NoReclaim;
	// the manifest remains the source of priority and idle policy.
	PreferredBytesOverride int64
	// AdmissionBytesOverride is the incremental strict-admission amount when
	// PreferredBytesOverride is the final owner claim amount. Current residency
	// is already included in host usage, so only the new target needs free bytes.
	AdmissionBytesOverride int64
	// ObservedResidentBytes requests an accounting correction for an already
	// resident owner. The broker requires a fresh, complete GPU process snapshot
	// attributed to this exact resource and verifies the observed bytes cover the
	// final claim before it changes the ledger. It never admits a new placement.
	ObservedResidentBytes int64
	// AllowIdleResidentShrink is for a dynamic model owner holding its
	// model synchronization lock with no pending reservation. The broker
	// also requires exact current evidence and a mature reservation.
	AllowIdleResidentShrink bool
	// ResidentRungDeparted verifies a named model left the locked owner
	// inventory. It never authorizes loading another model or skipping grace.
	ResidentRungDeparted func(string) bool
	// ReuseClaimID lets strict lifecycle startup reuse one exact active claim
	// already admitted by the resource owner. It does not alter the claim amount.
	ReuseClaimID string
	// MinimumClaimBytes prevents lifecycle reuse if the owner-admitted claim was
	// reduced after the resource's reservation was confirmed.
	MinimumClaimBytes int64
	Root              string
	ResourceName      string
	// OperatorChoices reads the operator's per-resource capacity choices, which
	// sizing needs for a resource whose footprint depends on a tunable. Nil, or
	// an error, means operator state is unavailable: such a resource is then
	// admitted at its declared amounts and the verdict says why.
	OperatorChoices func(context.Context) (map[string]FitResourceChoice, error)
	// EnforceEnv overrides the VROOLI_CAPACITY_ENFORCE read (tests).
	EnforceEnv string
	Source     CapacitySource
	// MemoryPressure injects fresh PSI evidence; nil uses the production reader only with the default source.
	MemoryPressure func() hostpressure.Reading
	// Attributor resolves observed GPU PIDs to owners for the presence-aware
	// admission sweep. nil resolves the production docker attributor.
	Attributor Attributor
	// Exec runs an adopter's degrade verb during enforce-mode actuation. nil
	// resolves the production CmdExecutor (shells the owner's resource CLI).
	Exec      ApplyExecutor
	OpenStore func(ctx context.Context) (AdmitStore, error)
	Clock     func() time.Time
	// Log receives advisory admission/lease errors. nil discards diagnostics.
	Log io.Writer
}

// AdmissionResult reports what admission did. Skipped=true means no claim was
// recorded (no profile, or enforcement disabled).
type AdmissionResult struct {
	Skipped      bool          `json:"skipped"`
	ClaimCreated bool          `json:"claim_created,omitempty"`
	Reason       string        `json:"reason,omitempty"`
	Enforce      string        `json:"enforce,omitempty"`
	Verdict      Verdict       `json:"verdict,omitempty"`
	ClaimID      string        `json:"claim_id,omitempty"`
	ClaimBytes   int64         `json:"claim_bytes,omitempty"`
	ttl          time.Duration // Same manifest snapshot as the admitted request.
}

// NoReclaimRefusal identifies a denied placement before lifecycle execution.
type NoReclaimRefusal struct{ Verdict Verdict }

func (e *NoReclaimRefusal) Error() string {
	return "no-reclaim admission refused: " + e.Verdict.Reason
}

// AdmitResource derives the lifecycle request from the resource manifest.
// Ordinary startup remains advisory; explicit NoReclaim requires a fresh grant
// before changing the reservation. Missing declarations and disabled policy are
// reported as skipped, never certified as successful admission.
//
//nolint:gocyclo // admission evaluates resource identity, budget, lease, and contention outcomes explicitly.
func AdmitResource(ctx context.Context, opts AdmitOptions) (AdmissionResult, error) {
	if opts.PreferredBytesOverride < 0 || opts.AdmissionBytesOverride < 0 || opts.ObservedResidentBytes < 0 {
		return AdmissionResult{}, fmt.Errorf("preferred-byte override must be positive when set")
	}
	if opts.AdmissionBytesOverride > 0 && (!opts.NoReclaim || opts.PreferredBytesOverride <= 0) {
		return AdmissionResult{}, fmt.Errorf("incremental admission override requires a strict final-claim override")
	}
	if opts.AllowIdleResidentShrink && opts.ObservedResidentBytes <= 0 {
		return AdmissionResult{}, fmt.Errorf("idle shrink requires an observed resident correction")
	}
	if opts.ObservedResidentBytes > 0 && (!opts.NoReclaim || opts.PreferredBytesOverride <= 0 || opts.AdmissionBytesOverride != 0) {
		return AdmissionResult{}, fmt.Errorf("observed-resident accounting requires a strict final-claim override without incremental admission")
	}
	if strings.TrimSpace(opts.ReuseClaimID) != "" && (!opts.NoReclaim || opts.PreferredBytesOverride > 0 || opts.AdmissionBytesOverride > 0 || opts.MinimumClaimBytes <= 0) {
		return AdmissionResult{}, fmt.Errorf("claim reuse requires strict admission without byte overrides")
	}
	if opts.MinimumClaimBytes < 0 || (opts.MinimumClaimBytes > 0 && strings.TrimSpace(opts.ReuseClaimID) == "") {
		return AdmissionResult{}, fmt.Errorf("minimum claim bytes require an owner-admitted claim ID")
	}
	enforceEnv := opts.EnforceEnv
	if strings.TrimSpace(enforceEnv) == "" {
		enforceEnv = strings.TrimSpace(os.Getenv(EnvEnforce))
	}
	// Explicit env-off short-circuits before touching disk/DB.
	if enforceEnv == EnforceOff {
		return AdmissionResult{Skipped: true, Reason: "enforcement disabled (env off)", Enforce: EnforceOff}, nil
	}

	spec, ok, err := LoadResourceClaimSpec(opts.Root, opts.ResourceName)
	if err != nil {
		return AdmissionResult{}, err
	}
	if !ok {
		return AdmissionResult{Skipped: true, Reason: "resource declares no capacity block"}, nil
	}

	store, err := openAdmitStore(ctx, opts)
	if err != nil {
		return AdmissionResult{}, err
	}
	defer store.Close()

	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return AdmissionResult{}, err
	}
	effective := policy.EffectiveEnforce(enforceEnv)
	if effective == EnforceOff {
		return AdmissionResult{Skipped: true, Reason: "enforcement disabled (policy off)", Enforce: EnforceOff}, nil
	}
	admission := AdmissionOptions{
		Source: opts.Source, MemoryPressure: opts.MemoryPressure, Attributor: opts.Attributor,
		Exec: opts.Exec, Policy: policy, Enforce: effective, Clock: opts.Clock,
	}
	// A strict no-reclaim startup serializes its decision and write against
	// every other admission, but it senses the host BEFORE taking the lock: it
	// used to hold the fleet-wide lock across hardware probing, and a lifecycle
	// restart held it for over 50 s.
	var sensing AdmissionSensing
	if opts.NoReclaim && strings.TrimSpace(opts.ReuseClaimID) == "" {
		var release func()
		sensing, release, err = SenseThenLock(ctx, store, admission)
		if err != nil {
			return AdmissionResult{}, err
		}
		defer release()
	}

	// The manifest ladder is sized from the measured footprints of exactly this
	// configuration before anything compares or claims it.
	sizer := NewSizer(ctx, store, opts.Root, opts.OperatorChoices, policy)
	spec, err = sizer.selectedSpec(opts.ResourceName, spec)
	if err != nil {
		return AdmissionResult{}, err
	}
	if opts.ExpectedModel.Complete() && (spec.Profile == nil || spec.Profile.Model != opts.ExpectedModel) {
		return AdmissionResult{}, fmt.Errorf("selected model changed before admission for %s", opts.ResourceName)
	}
	ladder := sizer.Ladder(opts.ResourceName, nil, spec)
	req := ladder.Apply(spec).toRequest(opts.ResourceName)
	if claimID := strings.TrimSpace(opts.ReuseClaimID); claimID != "" {
		unlock, err := store.LockAdmission(ctx)
		if err != nil {
			return AdmissionResult{}, err
		}
		defer unlock()
		claim, err := store.GetClaim(ctx, claimID)
		if err != nil {
			return AdmissionResult{}, err
		}
		minimum := opts.MinimumClaimBytes
		if !claimMatchesLifecyclePolicy(claim, req) || claim.Status != StatusGranted || claim.AmountBytes <= 0 {
			return AdmissionResult{}, fmt.Errorf("capacity claim %s is not an active granted claim for resource %s under its current manifest policy", claimID, opts.ResourceName)
		}
		if claim.AmountBytes < minimum {
			return AdmissionResult{}, fmt.Errorf("capacity claim %s covers %d bytes, below the confirmed reservation minimum of %d bytes", claimID, claim.AmountBytes, minimum)
		}
		refreshed, err := store.HeartbeatClaim(ctx, claim.ClaimID, claim.Generation, normalizeAdmitTTL(req.TTL))
		if err != nil {
			return AdmissionResult{}, err
		}
		return AdmissionResult{Enforce: effective, Verdict: Verdict{Kind: VerdictGrant, GrantedBytes: refreshed.AmountBytes, Step: "owner-reservation", Reason: "reused exact owner-admitted claim"}, ClaimID: refreshed.ClaimID, ClaimBytes: refreshed.AmountBytes, Reason: "reused exact owner-admitted claim", ttl: normalizeAdmitTTL(req.TTL)}, nil
	}
	if opts.PreferredBytesOverride > 0 {
		if !opts.NoReclaim {
			return AdmissionResult{}, fmt.Errorf("preferred-byte overrides require no-reclaim admission")
		}
		if opts.AdmissionBytesOverride > opts.PreferredBytesOverride {
			return AdmissionResult{}, fmt.Errorf("incremental admission bytes cannot exceed the final claim amount")
		}
		req.PreferredBytes = opts.PreferredBytesOverride
		req.FloorBytes = opts.PreferredBytesOverride
		req.Profile = nil
	}
	req.NoReclaim = opts.NoReclaim
	if opts.ObservedResidentBytes > 0 {
		return correctObservedResidentClaim(ctx, store, req, admission, sensing, opts, sizer)
	}
	existing, err := store.ListClaims(ctx, ClaimFilter{
		OwnerKind: OwnerKindResource, OwnerID: opts.ResourceName,
		ResourceKind: req.ResourceKind, Statuses: ActiveClaimStatuses(),
	})
	if err != nil {
		return AdmissionResult{}, err
	}
	// A single-budget restart replaces its own process under the lifecycle
	// lock. Keeping the live claim in the decision preserves the overlap
	// with that process. Model handoffs and changed ladders still require
	// the owner's explicit replacement protocol below.
	if opts.NoReclaim && opts.PreferredBytesOverride == 0 && len(existing) == 1 {
		current := existing[0]
		if current.AmountBytes <= req.PreferredBytes && current.PreferredBytes == req.PreferredBytes &&
			((claimMatchesResourceRequest(current, req) && validateResidentBudget(current) == nil) || matchesLegacyResident(current, spec)) {
			result, err := renewResidentBudget(ctx, store, current, admission, sensing, normalizeAdmitTTL(req.TTL))
			result.Verdict.Warnings = append(result.Verdict.Warnings, sizingWarnings(ladder)...)
			return result, err
		}
	}
	var reusable *CapacityClaim
	var replaced []string
	for _, claim := range existing {
		matches := claimMatchesResourceRequest(claim, req) && (!opts.NoReclaim || claim.AmountBytes == req.PreferredBytes)
		if reusable == nil && claim.Status != StatusReserved && (matches || keepsHolding(claim, req, policy, admitNow(opts))) {
			c := claim
			reusable = &c
		} else {
			replaced = append(replaced, claim.ClaimID)
		}
	}
	var verdict Verdict
	if reusable != nil && !opts.NoReclaim {
		// Residency renewal is not a new placement. Do not reclaim someone else's
		// capacity merely to renew accounting for an already admitted resident.
		verdict = reusedClaimVerdict(*reusable)
		verdict.Warnings = append(verdict.Warnings, sizingWarnings(ladder)...)
	} else {
		ignored := append([]string(nil), replaced...)
		decisionReq := req
		if reusable != nil {
			ignored = append(ignored, reusable.ClaimID)
		}
		if opts.NoReclaim {
			// Startup executes the selected manifest, not an unimplemented lower-rung
			// recommendation. Require its full budget; explicit claim callers can still
			// request and execute smaller rungs through their own owner path.
			decisionReq.FloorBytes, decisionReq.Profile = req.PreferredBytes, nil
			if opts.AdmissionBytesOverride > 0 {
				decisionReq.PreferredBytes = opts.AdmissionBytesOverride
				decisionReq.FloorBytes = opts.AdmissionBytesOverride
				decisionReq.Profile = nil
			}
		}
		admission.ExcludeClaims = ignored
		if opts.NoReclaim {
			verdict, err = DecideAdmission(ctx, store, decisionReq, admission, sensing)
		} else {
			verdict, err = EvaluateAdmission(ctx, store, decisionReq, admission)
		}
		if err != nil {
			return AdmissionResult{}, err
		}
		verdict.Warnings = append(verdict.Warnings, sizingWarnings(ladder)...)
		if opts.NoReclaim && !verdict.Granted() {
			return AdmissionResult{Enforce: effective, Verdict: verdict}, &NoReclaimRefusal{Verdict: verdict}
		}
		if reusable != nil {
			warnings := verdict.Warnings
			verdict = reusedClaimVerdict(*reusable)
			verdict.Warnings = warnings
		}
	}

	var recorded CapacityClaim
	if reusable != nil {
		recorded, err = store.HeartbeatClaim(ctx, reusable.ClaimID, reusable.Generation, normalizeAdmitTTL(req.TTL))
	} else {
		claim := req.Claim(verdict)
		if opts.AdmissionBytesOverride > 0 && verdict.Granted() {
			claim.AmountBytes = req.PreferredBytes
		}
		recorded, err = store.CreateClaim(ctx, claim, req.TTL)
	}
	if err != nil {
		return AdmissionResult{}, err
	}
	// Keep the old accounting until its successor is recorded or renewed. A
	// failed decision/write must not erase an existing owner's reservation.
	for _, id := range replaced {
		if _, err := store.ReleaseClaim(ctx, id); err != nil {
			return AdmissionResult{Enforce: effective, Verdict: verdict, ClaimID: recorded.ClaimID}, fmt.Errorf("claim %s recorded; release prior capacity claim %s: %w", recorded.ClaimID, id, err)
		}
	}
	reason := ""
	if reusable != nil {
		reason = "reused existing active claim"
	}
	return AdmissionResult{Enforce: effective, Verdict: verdict, ClaimID: recorded.ClaimID, ClaimBytes: recorded.AmountBytes, ClaimCreated: reusable == nil, Reason: reason, ttl: normalizeAdmitTTL(req.TTL)}, nil
}

func correctObservedResidentClaim(ctx context.Context, store ClaimRepository, req CapacityRequest, admission AdmissionOptions, sensing AdmissionSensing, opts AdmitOptions, sizer Sizer) (AdmissionResult, error) {
	if sensing.Unavailable != "" {
		return AdmissionResult{}, fmt.Errorf("observed-resident capacity sensing unavailable: %s", sensing.Unavailable)
	}
	now := clock.Real{}.Now()
	if opts.Clock != nil {
		now = opts.Clock().UTC()
	}
	snapshot := sensing.Snapshot
	if !completeGPUProcessProbe(snapshot) {
		return AdmissionResult{}, fmt.Errorf("observed-resident correction requires a complete GPU process snapshot")
	}
	observedAt := snapshot.FieldProvenance["gpu_processes"].ObservedAt
	if observedAt.IsZero() || observedAt.After(now) || now.Sub(observedAt) > MaxAdmissionSensingAge {
		return AdmissionResult{}, fmt.Errorf("observed-resident correction requires a fresh GPU process snapshot")
	}
	var observed int64
	for _, evidence := range sensing.swept.evidence {
		process, owners := evidence.process, evidence.owners
		if !sameGPU(req.GPUIndex, &process.GPUIndex) {
			continue
		}
		if len(owners) > 1 || (evidence.held && owners[req.OwnerID]) {
			return AdmissionResult{}, fmt.Errorf("GPU process %d has ambiguous ownership for observed-resident correction", process.PID)
		}
		if evidence.held {
			continue
		}
		if owners[req.OwnerID] {
			if process.UsedBytes > uint64(math.MaxInt64-observed) {
				return AdmissionResult{}, fmt.Errorf("GPU residency for %s is outside the supported range", req.OwnerID)
			}
			observed += int64(process.UsedBytes)
		} else if len(owners) == 0 && processIdentityCouldHideOwner(process) {
			return AdmissionResult{}, fmt.Errorf("GPU process %d (%q) has unresolved ownership and could hide %s residency", process.PID, process.ProcessName, req.OwnerID)
		}
	}
	minimum := max(opts.ObservedResidentBytes, req.PreferredBytes)
	if observed < minimum {
		return AdmissionResult{}, fmt.Errorf("GPU-attributed %s residency (%d bytes) does not prove the required resident footprint (%d bytes)", req.OwnerID, observed, minimum)
	}
	claimBytes := observed
	claims, err := store.ListClaims(ctx, ClaimFilter{OwnerKind: OwnerKindResource, OwnerID: req.OwnerID, ResourceKind: req.ResourceKind, Statuses: ActiveClaimStatuses()})
	if err != nil {
		return AdmissionResult{}, err
	}
	if len(claims) > 1 {
		return AdmissionResult{}, fmt.Errorf("observed-resident correction found multiple active %s claims for %s", req.ResourceKind, req.OwnerID)
	}
	verdict := Verdict{Kind: VerdictGrant, GrantedBytes: claimBytes, Step: "observed-resident", Reason: "fresh GPU process attribution confirms owner residency"}
	var recorded CapacityClaim
	if len(claims) == 1 {
		claim := claims[0]
		departed := opts.AllowIdleResidentShrink && claim.AmountBytes > claimBytes &&
			claimBytes >= claim.FloorBytes && placementDeparted(claim, opts.ResidentRungDeparted)
		if !claimMatchesLifecyclePolicy(claim, req) || (claim.Status != StatusGranted && !(claim.Status == StatusDegraded && departed)) {
			return AdmissionResult{}, fmt.Errorf("active claim %s does not match %s's current manifest policy", claim.ClaimID, req.OwnerID)
		}
		obs, found := sensing.swept.observations[claim.ClaimID]
		if !found || obs.generation != claim.Generation || obs.bytes != observed {
			return AdmissionResult{}, fmt.Errorf("%w: %s placement changed during sensing", ErrStaleGeneration, req.OwnerID)
		}
		// A retained GPU floor is dynamic for measurement only. Its budget
		// still belongs to the admission gate.
		dynamic := sizer.claimRung(claim) == FootprintRungDynamic && claim.Status == StatusGranted
		shrink := opts.AllowIdleResidentShrink && claim.AmountBytes > claimBytes && !legacyResidentFloor(claim) &&
			!claim.Protected && obs.complete && (dynamic && idlePastGrace(claim, admission.Policy, now) ||
			departed && departedBudgetExpired(claim, admission.Policy, now))

		if claim.AmountBytes < claimBytes || shrink {
			recorded, err = store.ResizeClaim(ctx, claim.ClaimID, claim.Generation, claimBytes)
		} else {
			recorded, err = store.HeartbeatClaim(ctx, claim.ClaimID, claim.Generation, normalizeAdmitTTL(req.TTL))
		}
	} else {
		claim := req.Claim(verdict)
		claim.AmountBytes = claimBytes
		recorded, err = store.CreateClaim(ctx, claim, req.TTL)
	}
	if err != nil {
		return AdmissionResult{}, err
	}
	verdict.GrantedBytes = recorded.AmountBytes
	return AdmissionResult{Enforce: admission.Enforce, Verdict: verdict, ClaimID: recorded.ClaimID, ClaimBytes: recorded.AmountBytes, ClaimCreated: len(claims) == 0, Reason: "corrected claim from fresh owner-attributed GPU residency", ttl: normalizeAdmitTTL(req.TTL)}, nil
}

// A different model serving a request must not renew an absent model's
// reservation. Protect the placement for a full grace interval from its
// admission or last change. Only the synchronized, complete absence proof
// permits this clock. A live or uncertain placement keeps normal idle grace.
func departedBudgetExpired(claim CapacityClaim, policy Policy, now time.Time) bool {
	return claim.ActivityState == ActivityIdle && claim.AmountChangedAt != nil && !claim.AmountChangedAt.IsZero() &&
		!now.Before(claim.AmountChangedAt.Add(effectiveIdleGrace(claim, policy)))
}

// A model server can keep smaller workers alive after a named placement
// leaves. Equal-size placements are ambiguous, so every matching label must
// have left the same locked inventory before the remaining bytes are dynamic.
func placementDeparted(claim CapacityClaim, absent func(string) bool) bool {
	if absent == nil || claim.DegradeProfile == nil {
		return false
	}
	matched := false
	for _, step := range claim.DegradeProfile.Steps {
		if step.AmountBytes != claim.AmountBytes {
			continue
		}
		if step.Label == "" || !absent(step.Label) {
			return false
		}
		matched = true
	}
	return matched
}

func reusedClaimVerdict(claim CapacityClaim) Verdict {
	v := Verdict{Kind: VerdictGrant, GrantedBytes: claim.AmountBytes, Step: "preferred"}
	if claim.AmountBytes < claim.PreferredBytes {
		v.Kind, v.Step = VerdictDegrade, "floor"
		v.Reason = "reused existing degraded reservation"
	}
	if claim.DegradeProfile != nil {
		for _, step := range claim.DegradeProfile.Steps {
			if step.AmountBytes == claim.AmountBytes {
				v.Step = step.Label
				break
			}
		}
	}
	return v
}
