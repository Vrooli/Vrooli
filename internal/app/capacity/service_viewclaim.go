package capacity

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
)

// viewClaim projects a claim. sizing, when given, adds how a resource claim's
// amount is sized: its rung, basis and declared amount.
func viewClaim(c engine.CapacityClaim, policy engine.Policy, now time.Time, sizing engine.ClaimSizer) ClaimView {
	v := ClaimView{
		ClaimID:           c.ClaimID,
		OwnerKind:         c.OwnerKind,
		OwnerID:           c.OwnerID,
		InstanceID:        c.InstanceID,
		ResourceKind:      c.ResourceKind,
		GPUIndex:          c.GPUIndex,
		AmountBytes:       c.AmountBytes,
		PreferredBytes:    c.PreferredBytes,
		FloorBytes:        c.FloorBytes,
		Priority:          c.Priority,
		PriorityTier:      engine.PriorityTierName(c.Priority),
		CreatedAt:         c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:         c.UpdatedAt.UTC().Format(time.RFC3339),
		Protected:         c.Protected,
		YieldWhenIdle:     c.YieldWhenIdle,
		Status:            c.Status,
		ActivityState:     c.ActivityState,
		Generation:        c.Generation,
		ObservedBytes:     c.ObservedBytes,
		ObservedPeakBytes: c.ObservedPeakBytes,
		HolderPID:         c.Holder.PID,
	}
	// Nil VRAM indexes are the core default GPU0, including lifecycle rows.
	// Emit that canonical identity explicitly; consumers must not guess it.
	if c.ResourceKind == engine.ResourceKindVRAM && v.GPUIndex == nil {
		zero := 0
		v.GPUIndex = &zero
	}
	if c.LastActiveAt != nil {
		ts := c.LastActiveAt.UTC().Format(time.RFC3339)
		v.LastActiveAt = &ts
	}
	if c.ObservedAt != nil {
		ts := c.ObservedAt.UTC().Format(time.RFC3339)
		v.ObservedAt = &ts
	}
	if c.IdleUnloadTTL > 0 {
		v.IdleUnloadTTL = c.IdleUnloadTTL.String()
	}
	grace := c.IdleGrace
	if grace <= 0 {
		grace = policy.IdleGrace
	}
	if grace > 0 {
		v.IdleGrace = grace.String()
	}
	v.IdleReclaimState = idleReclaimState(c, grace, now)
	if sizing != nil {
		if sized, ok := sizing.Claim(c); ok {
			declared, target := sized.DeclaredBytes, sized.SizedBytes
			v.Rung, v.Basis, v.DeclaredBytes, v.SizedBytes, v.SizingNote = sized.Rung, string(sized.Basis), &declared, &target, sized.Note
			// A dynamic grant has no manifest amount at this rung. The
			// owner's current amount and preferred budget are separate.
			if sized.Rung == engine.FootprintRungDynamic {
				v.DeclaredBytes = nil
			}
			v.BasisPartial = sized.Partial
		}
	}
	return v
}

func idleReclaimState(c engine.CapacityClaim, grace time.Duration, now time.Time) string {
	if !engine.IsActiveClaimStatus(c.Status) {
		return "terminal"
	}
	if c.ActivityState != engine.ActivityIdle {
		return "active"
	}
	if grace > 0 && now.Before(engine.IdleSince(c).Add(grace)) {
		return "warm_idle"
	}
	return "cold_idle"
}

// ClaimRequest is the parsed `vrooli capacity claim` input.
type ClaimRequest struct {
	OwnerKind        string
	OwnerID          string
	InstanceID       string
	ResourceKind     string
	GPUIndex         *int
	PreferredBytes   int64
	FloorBytes       int64
	PriorityTier     string
	NoReclaim        bool
	RequireAdmission bool
	Protected        bool
	YieldWhenIdle    bool
	IdleUnloadTTL    time.Duration
	IdleGrace        time.Duration
	ProfileJSON      string
	TTL              time.Duration
	// HolderPID names the long-running process that holds the claim when it is
	// not the short-lived caller. Zero records no holder.
	HolderPID int
}

// ClaimOutput carries the recommendation and any recorded claim. RequireAdmission
// can leave Claim empty on refusal; callers must inspect Verdict in either mode.
type ClaimOutput struct {
	Verdict engine.Verdict `json:"verdict"`
	Claim   ClaimView      `json:"claim"`
	Enforce string         `json:"enforce"`
}

// AdmitRequest asks the broker whether a request would be granted, without
// recording anything. PreferredBytes and FloorBytes are the exact need for a
// pre-flight check (set them equal so "granted" means the whole amount fits).
type AdmitRequest struct {
	OwnerKind      string
	OwnerID        string
	ResourceKind   string
	GPUIndex       *int
	PreferredBytes int64
	FloorBytes     int64
	PriorityTier   string
}

// AdmitOutput is the read-only admission verdict.
type AdmitOutput struct {
	Admitted bool           `json:"admitted"`
	Verdict  engine.Verdict `json:"verdict"`
}

// Admit evaluates admission without mutating the ledger. It is the oracle a
// resource uses before loading a footprint that its steady-state claim does not
// represent (for example a model larger than the resource's preferred rung).
// The decision is engine.Decide — the broker's own policy — and the requester's
// own claims are excluded so a resource is not counted against itself. No sweep,
// no reclaim callback, no recorded row: the caller is asking a question, not
// claiming capacity.
func (s Service) Admit(ctx context.Context, req AdmitRequest) (AdmitOutput, error) {
	if strings.TrimSpace(req.OwnerID) == "" {
		return AdmitOutput{}, fmt.Errorf("--owner-id is required")
	}
	if req.ResourceKind == "" {
		req.ResourceKind = engine.ResourceKindVRAM
	}
	engReq := engine.CapacityRequest{
		OwnerKind:      req.OwnerKind,
		OwnerID:        req.OwnerID,
		ResourceKind:   req.ResourceKind,
		GPUIndex:       req.GPUIndex,
		PreferredBytes: req.PreferredBytes,
		FloorBytes:     req.FloorBytes,
		Priority:       engine.ParsePriorityTier(req.PriorityTier),
		NoReclaim:      true,
	}
	store, err := s.openStore(ctx)
	if err != nil {
		return AdmitOutput{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return AdmitOutput{}, err
	}
	snapshot, err := s.source().Snapshot(ctx)
	if err != nil {
		return AdmitOutput{}, fmt.Errorf("capacity sensing unavailable: %w", err)
	}
	ledger, err := store.ListClaims(ctx, engine.ClaimFilter{ResourceKind: engReq.ResourceKind, Statuses: engine.ActiveClaimStatuses()})
	if err != nil {
		return AdmitOutput{}, err
	}
	if engReq.ResourceKind == engine.ResourceKindVRAM {
		ledger = engine.ProjectGPUUsage(ctx, ledger, snapshot, s.attributor(), s.now())
	}
	ledger = slices.DeleteFunc(ledger, func(c engine.CapacityClaim) bool {
		return c.OwnerKind == engReq.OwnerKind && c.OwnerID == engReq.OwnerID
	})
	verdict := engine.DecideUnderPressure(engReq, snapshot, ledger, policy, s.now(), engine.PressureReader(s.MemoryPressure, s.Source == nil))
	return AdmitOutput{Admitted: verdict.Kind == engine.VerdictGrant, Verdict: verdict}, nil
}

// Claim runs the admission decision and records the resulting claim. In
// advisory mode the claim is recorded at the requested preferred amount even on
// a non-grant verdict. The same advisory record behavior applies when Enforce is
// on: that mode enables reclaim callbacks, while the caller owns enforcement.
// RequireAdmission with NoReclaim instead leaves no claim on a non-grant.
// The verdict and its warnings are always returned.
func (s Service) Claim(ctx context.Context, req ClaimRequest) (ClaimOutput, error) {
	if strings.TrimSpace(req.OwnerID) == "" {
		return ClaimOutput{}, fmt.Errorf("--owner-id is required")
	}
	if req.RequireAdmission && !req.NoReclaim {
		return ClaimOutput{}, fmt.Errorf("require-admission requires no-reclaim")
	}
	if req.ResourceKind == "" {
		req.ResourceKind = engine.ResourceKindVRAM
	}
	var profile *engine.DegradeProfile
	if strings.TrimSpace(req.ProfileJSON) != "" {
		profile = &engine.DegradeProfile{}
		if err := json.Unmarshal([]byte(req.ProfileJSON), profile); err != nil {
			return ClaimOutput{}, fmt.Errorf("parse --profile: %w", err)
		}
	}
	var holder engine.Holder
	if req.HolderPID != 0 {
		resolved, err := engine.HolderFor(req.HolderPID)
		if err != nil {
			return ClaimOutput{}, fmt.Errorf("--holder-pid: %w", err)
		}
		holder = resolved
	}
	store, err := s.openStore(ctx)
	if err != nil {
		return ClaimOutput{}, err
	}
	defer store.Close()

	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return ClaimOutput{}, err
	}
	var sizer engine.ClaimSizer
	var sizingWarnings []string
	if req.OwnerKind == engine.OwnerKindResource && profile != nil {
		// A resource that passes its manifest ladder is admitted at the sized
		// ladder, the same amounts lifecycle admission claims.
		loaded := s.sizer(ctx, store, policy)
		declared := engine.ResourceClaimSpec{ResourceKind: req.ResourceKind, PreferredBytes: req.PreferredBytes, FloorBytes: req.FloorBytes, Profile: profile}
		ladder := loaded.Ladder(req.OwnerID, req.GPUIndex, declared)
		sized := ladder.Apply(declared)
		req.PreferredBytes, req.FloorBytes, profile = sized.PreferredBytes, sized.FloorBytes, sized.Profile
		if ladder.Unresolved != "" {
			sizingWarnings = append(sizingWarnings, "sized from declared amounts: "+ladder.Unresolved)
		}
		sizer = loaded
	}
	engReq := engine.CapacityRequest{
		OwnerKind:      req.OwnerKind,
		OwnerID:        req.OwnerID,
		InstanceID:     req.InstanceID,
		ResourceKind:   req.ResourceKind,
		GPUIndex:       req.GPUIndex,
		PreferredBytes: req.PreferredBytes,
		FloorBytes:     req.FloorBytes,
		Priority:       engine.ParsePriorityTier(req.PriorityTier),
		NoReclaim:      req.NoReclaim,
		// A claim taken from inside deferred work is deferred work: it stays
		// out of the forecast the next deferred job reads.
		Deferred:      engine.DeferredFromEnv(),
		Protected:     req.Protected,
		YieldWhenIdle: req.YieldWhenIdle,
		IdleUnloadTTL: req.IdleUnloadTTL,
		IdleGrace:     req.IdleGrace,
		Profile:       profile,
		TTL:           req.TTL,
		Holder:        holder,
	}
	effective := policy.EffectiveEnforce(envEnforce())
	admission := engine.AdmissionOptions{
		Source: s.Source, MemoryPressure: s.MemoryPressure, Attributor: s.attributor(),
		Exec: s.Exec, Policy: policy, Enforce: effective, Clock: s.now,
	}
	var verdict engine.Verdict
	if req.NoReclaim {
		// Sense the host, then take the fleet-wide admission lock only for the
		// ledger read, decision and write. Holding it across sensing stalled every
		// other admission for as long as nvidia-smi took (20 s on a busy GPU).
		sensing, release, lockErr := engine.SenseThenLock(ctx, store, admission)
		if lockErr != nil {
			return ClaimOutput{}, lockErr
		}
		defer release()
		verdict, err = engine.DecideAdmission(ctx, store, engReq, admission, sensing)
	} else {
		verdict, err = engine.EvaluateAdmission(ctx, store, engReq, admission)
	}
	if err != nil {
		return ClaimOutput{}, err
	}
	verdict.Warnings = append(verdict.Warnings, sizingWarnings...)
	if req.RequireAdmission && !verdict.Granted() {
		return ClaimOutput{Verdict: verdict, Enforce: effective}, nil
	}

	created, err := store.CreateClaim(ctx, engReq.Claim(verdict), req.TTL)
	if err != nil {
		return ClaimOutput{}, err
	}
	return ClaimOutput{Verdict: verdict, Claim: viewClaim(created, policy, s.now(), sizer), Enforce: effective}, nil
}

// Ref identifies a single claim by ID, with the generation for guarded ops.
type Ref struct {
	ClaimID    string
	Generation int64
	TTL        time.Duration
	State      string // for activity
	ToStep     string // for degrade
	AmountByte int64  // for degrade
}

// Heartbeat renews a claim's liveness.
func (s Service) Heartbeat(ctx context.Context, ref Ref) (ClaimView, error) {
	return s.mutate(ctx, func(store Store) (engine.CapacityClaim, error) {
		generation := ref.Generation
		if generation == 0 {
			current, err := store.GetClaim(ctx, ref.ClaimID)
			if err != nil {
				return engine.CapacityClaim{}, err
			}
			generation = current.Generation
		}
		return store.HeartbeatClaim(ctx, ref.ClaimID, generation, ref.TTL)
	})
}

// Activity reports the work-owner activity state. When the caller does not
// supply a generation (Generation==0, which is never a live claim generation),
// the current generation is resolved first: the work-owner is the truth source
// for its own activity, so last-writer-wins is correct and consumers should not
// have to fight the optimistic-concurrency guard for a simple active/idle report.
func (s Service) Activity(ctx context.Context, ref Ref) (ClaimView, error) {
	return s.mutate(ctx, func(store Store) (engine.CapacityClaim, error) {
		generation := ref.Generation
		if generation == 0 {
			current, err := store.GetClaim(ctx, ref.ClaimID)
			if err != nil {
				return engine.CapacityClaim{}, err
			}
			generation = current.Generation
		}
		return store.ReportActivity(ctx, ref.ClaimID, generation, ref.State)
	})
}

// Degrade steps a claim down to a profile rung.
func (s Service) Degrade(ctx context.Context, ref Ref) (ClaimView, error) {
	return s.mutate(ctx, func(store Store) (engine.CapacityClaim, error) {
		amount := ref.AmountByte
		if amount == 0 || ref.Generation == 0 {
			// Resolve omitted values from one consistent current claim snapshot.
			current, err := store.GetClaim(ctx, ref.ClaimID)
			if err != nil {
				return engine.CapacityClaim{}, err
			}
			if amount == 0 {
				resolved, ok := resolveStepAmount(current, ref.ToStep)
				if !ok {
					return engine.CapacityClaim{}, fmt.Errorf("step %q not found in claim profile", ref.ToStep)
				}
				amount = resolved
			}
			if ref.Generation == 0 {
				ref.Generation = current.Generation
			}
		}
		return store.DegradeClaim(ctx, ref.ClaimID, ref.Generation, ref.ToStep, amount)
	})
}

// Resize changes an existing claim's amount in place. It is the operation an
// adopter uses when its real footprint moves, so the ledger keeps one row and
// one observed-usage history per resource lifetime instead of one row per
// change.
func (s Service) Resize(ctx context.Context, ref Ref) (ClaimView, error) {
	return s.mutate(ctx, func(store Store) (engine.CapacityClaim, error) {
		generation := ref.Generation
		if generation == 0 {
			current, err := store.GetClaim(ctx, ref.ClaimID)
			if err != nil {
				return engine.CapacityClaim{}, err
			}
			generation = current.Generation
		}
		return store.ResizeClaim(ctx, ref.ClaimID, generation, ref.AmountByte)
	})
}

// Release terminates a claim cleanly.
func (s Service) Release(ctx context.Context, ref Ref) (ClaimView, error) {
	return s.mutate(ctx, func(store Store) (engine.CapacityClaim, error) {
		return store.ReleaseClaim(ctx, ref.ClaimID)
	})
}

func (s Service) mutate(ctx context.Context, fn func(Store) (engine.CapacityClaim, error)) (ClaimView, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return ClaimView{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return ClaimView{}, err
	}
	claim, err := fn(store)
	if err != nil {
		return ClaimView{}, err
	}
	return viewClaim(claim, policy, s.now(), nil), nil
}

func resolveStepAmount(c engine.CapacityClaim, label string) (int64, bool) {
	if c.DegradeProfile == nil {
		return 0, false
	}
	for _, st := range c.DegradeProfile.Steps {
		if st.Label == label {
			return st.AmountBytes, true
		}
	}
	return 0, false
}

// ListRequest narrows the claim listing.
type ListRequest struct {
	OwnerID    string
	ActiveOnly bool
	AllHistory bool
}

// ListOutput is the claim listing.
type ListOutput struct {
	Claims []ClaimView `json:"claims"`
}

type PlacementTableOutput struct {
	ObservedAt string                     `json:"observed_at"`
	Rows       []engine.PlacementTableRow `json:"rows"`
}

// PlacementTable reports active model claims against persisted, artifact-
// verified per-role suite receipts. It is read-only and intentionally does not
// invoke the opportunistic capacity sweep performed by the general list call.
func (s Service) PlacementTable(ctx context.Context) (PlacementTableOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return PlacementTableOutput{}, err
	}
	defer store.Close()
	claims, err := store.ListClaims(ctx, engine.ClaimFilter{ResourceKind: engine.ResourceKindVRAM, Statuses: engine.ActiveClaimStatuses()})
	if err != nil {
		return PlacementTableOutput{}, err
	}
	repo, ok := store.(engine.PlacementQualificationRepository)
	if !ok {
		return PlacementTableOutput{}, fmt.Errorf("capacity store does not support placement qualifications")
	}
	now := s.now()
	rows, err := engine.ReadPlacementTable(ctx, repo, claims, now, 7*24*time.Hour)
	if err != nil {
		return PlacementTableOutput{}, err
	}
	return PlacementTableOutput{ObservedAt: now.Format(time.RFC3339Nano), Rows: rows}, nil
}

// List returns claims, optionally filtered to one owner / active only.
func (s Service) List(ctx context.Context, req ListRequest) (ListOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return ListOutput{}, err
	}
	defer store.Close()
	// Opportunistic, debounced resident-claim sweep so a list reflects
	// presence-refreshed/expired claims during active periods. Best-effort: a
	// sensing failure or cursor-less store is a silent no-op. Footprints are
	// recorded by the maintenance sweep, not here.
	if policy, perr := store.GetPolicy(ctx); perr == nil {
		_, _, _ = engine.MaybeSweep(ctx, store, s.source(), s.attributor(), policy, s.now)
	}
	filter := engine.ClaimFilter{OwnerID: req.OwnerID}
	if req.ActiveOnly || !req.AllHistory {
		filter.Statuses = engine.ActiveClaimStatuses()
	}
	claims, err := store.ListClaims(ctx, filter)
	if err != nil {
		return ListOutput{}, err
	}
	out := ListOutput{Claims: make([]ClaimView, 0, len(claims))}
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return ListOutput{}, err
	}
	now := s.now()
	sizer := s.sizer(ctx, store, policy)
	for _, c := range claims {
		out.Claims = append(out.Claims, viewClaim(c, policy, now, sizer))
	}
	return out, nil
}
