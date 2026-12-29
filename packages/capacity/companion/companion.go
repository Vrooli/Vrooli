// Package companion owns the one job three resource CLIs were each doing
// separately: telling the capacity broker what this resource currently holds
// and whether it is working.
//
// The observation differs per resource — ollama polls /api/ps, whisper and
// reranker bracket requests at the proxy — and everything
// after the observation is identical: claim on the first non-zero footprint,
// release when it reaches zero, heartbeat otherwise. That identical half lived
// in three hand-rolled copies with three different bugs available to it; it
// lives here instead.
//
// The companion reports presence and activity. It never sets a claim's amount
// from what it observes: the ledger sizes every rung from the measured
// footprint (internal/capacity sizing.go, kernel.Sized). A dynamic model
// owner can also request correction from independent, fresh process evidence
// under its reservation lock. Only the broker decides whether to change it.
//
// Two properties are load-bearing and are enforced by this package rather than
// left to each caller:
//
//   - Fail open. Ledger errors stop dependent mutations while the resource
//     keeps running. Completed mutations are not rolled back; an outage must
//     never stop inference or transcription.
//   - One claim per resource lifetime. A changed footprint does not release
//     and re-claim; release-and-reclaim adds a ledger row per change and
//     restarts the claim's dwell, so its use would not be measured.
package companion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"

	"github.com/vrooli/vrooli/internal/buildinfo"
	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
)

// Footprint is one observation of what a resource currently holds.
type Footprint struct {
	// Bytes is what the resource currently holds, or an owner reservation that
	// includes it. It is presence, not an amount: a positive value keeps the
	// claim, and it never resizes one. Zero means it holds nothing, which is a
	// release unless its claim is degraded to a zero-memory rung (alive at its
	// CPU fallback), where the claim is the record of that mode and the broker
	// could never upshift it back once released.
	Bytes int64
	// AdmissionRequired marks a pre-operation reservation that is larger than
	// the observed usage. A fresh claim is admitted through the broker, but an
	// existing smaller claim must not be resized upward without admission.
	AdmissionRequired bool
	// ClaimPreferredBytes and ClaimFloorBytes override the declared ladder for
	// a live owner reservation whose amount is chosen by resource policy.
	ClaimPreferredBytes int64
	ClaimFloorBytes     int64
	// ObservedBytes carries current residency when Bytes also includes a
	// pre-load reservation. Zero means there is no current model residency.
	ObservedBytes int64
	// RungDeparted is a membership check against the same locked inventory.
	// Unknown identities cannot prove that a named placement is gone.
	RungDeparted func(string) bool
	// Activity is "active" or "idle". Empty leaves the ledger's current
	// activity state alone: idleness is the work-owner's truth to report, and
	// an observer that cannot tell must not guess.
	Activity string
}

// Observer is the resource-specific half: look at this resource and say what it
// holds. It is the only thing a resource CLI implements.
type Observer interface {
	// Observe returns the current footprint. An error means "could not tell",
	// and the loop leaves the ledger untouched rather than assuming zero.
	Observe(ctx context.Context) (Footprint, error)
}

// SyncLocker optionally serializes a full observe-and-reconcile pass with an
// owner's reservation handoff.
type SyncLocker interface {
	LockSync(ctx context.Context) (func(), error)
}

// ResidentReconciler is a dynamic model owner whose explicit reservations
// have their own strict admission path. Its observation is only a lower
// bound for the broker to verify against fresh process ownership. Shrink
// is never requested across a reservation handoff.
type ResidentReconciler interface {
	SyncLocker
	ReconcileResident(ctx context.Context, observed Footprint) error
}

// ObserverFunc adapts a function to Observer.
type ObserverFunc func(ctx context.Context) (Footprint, error)

// Observe calls f.
func (f ObserverFunc) Observe(ctx context.Context) (Footprint, error) { return f(ctx) }

// Activity states the broker understands.
const (
	ActivityActive = "active"
	ActivityIdle   = "idle"
)

// Config declares one resource's capacity companion.
type Config struct {
	// Resource is the capacity owner id.
	Resource string
	// ResourceKind selects the capacity axis reported by this companion.
	// Empty preserves the original VRAM behavior for existing resources.
	ResourceKind string
	// Observer supplies the resource-specific observation.
	Observer Observer
	// RenewOnly is for a resident whose lifecycle owns admission and release.
	// It never treats a missing ledger row as evidence of unloaded memory.
	RenewOnly bool
	// Ledger is the host capacity ledger. Run defaults it to the host's; nil
	// reaching New is a programming error, not a runtime one.
	Ledger Ledger
	// Interval is the poll cadence. Zero means DefaultInterval.
	Interval time.Duration
	// GPUIndex is the device the claim is against.
	GPUIndex int
	// Priority is the claim's tier name.
	Priority string
	// PreferredBytes and FloorBytes are the declared reservation ladder used
	// when the claim is first created.
	PreferredBytes int64
	FloorBytes     int64
	// Profile is the declared degrade ladder, as JSON.
	Profile string
	// Protected makes the claim immune to degrade while active.
	Protected bool
	// YieldWhenIdle opts the claim into the idle-yield rule.
	YieldWhenIdle bool
	// IdleGrace is the dwell before an idle claim becomes reclaimable.
	IdleGrace time.Duration
	// IdleUnloadTTL is the idle dwell after which the broker unloads the claim
	// to its floor through the declared apply verb. Zero means never.
	IdleUnloadTTL time.Duration
	// LedgerCacheTTL bounds repeated ledger reads when a resource
	// performs a short reconciliation burst. Mutations invalidate the cache.
	// Zero uses the conservative two-second default.
	LedgerCacheTTL time.Duration
	// Log receives one line per ledger action. nil discards them.
	Log io.Writer
	// ParentPID makes a companion self-terminating when its owning process is
	// gone. A positive value identifies the resource process that owns it.
	ParentPID int
	// ParentAlive is injectable for deterministic parent-death tests.
	ParentAlive func(int) bool
}

// DefaultInterval is the poll cadence when none is declared.
const DefaultInterval = 20 * time.Second

const defaultLedgerCacheTTL = 2 * time.Second

func (c Config) interval() time.Duration {
	if c.Interval > 0 {
		return c.Interval
	}
	return DefaultInterval
}

// WithClaimSpec applies the resource's declared `acceleration.claim` block, the
// same data lifecycle admission turns into a claim. The manifest is the one
// source of a claim's kind, tier, idle-yield flag, idle grace and idle-unload
// TTL, so a claim this companion creates is indistinguishable from one the
// lifecycle created: no resource restates them in Go, and a manifest edit
// reaches the ledger through here rather than through a per-resource constant.
//
// The reservation ladder (preferred, floor, profile) is taken from the manifest
// only when the caller declared none; a resource that derives its own ladder
// keeps it as one unit.
func (c Config) WithClaimSpec(spec internalcapacity.ResourceClaimSpec) Config {
	if kind := strings.TrimSpace(spec.ResourceKind); kind != "" {
		c.ResourceKind = kind
	}
	c.Priority = spec.Priority
	c.Protected = spec.Protected
	c.YieldWhenIdle = spec.YieldWhenIdle
	c.IdleGrace = time.Duration(spec.IdleGraceSeconds) * time.Second
	c.IdleUnloadTTL = time.Duration(spec.IdleUnloadTTLSeconds) * time.Second
	if c.PreferredBytes <= 0 {
		c.PreferredBytes = spec.PreferredBytes
		c.FloorBytes = spec.FloorBytes
		c.Profile = ""
		if spec.Profile != nil {
			if data, err := json.Marshal(spec.Profile); err == nil {
				c.Profile = string(data)
			}
		}
	}
	return c
}

// ClaimSource reads a resource's declared claim. ok is false, with no error,
// when the resource declares none.
type ClaimSource func(resource string) (spec internalcapacity.ResourceClaimSpec, ok bool, err error)

// DeclaredClaim reads the claim from the resource's own resource.json. The
// resource root comes from RESOURCE_ROOT (set for every managed companion) and
// otherwise from the source-root resolver every other control-plane tool uses.
func DeclaredClaim(getenv func(string) string) ClaimSource {
	return func(resource string) (internalcapacity.ResourceClaimSpec, bool, error) {
		var roots []string
		if getenv != nil {
			if dir := strings.TrimSpace(getenv("RESOURCE_ROOT")); dir != "" && filepath.Base(filepath.Clean(dir)) == resource {
				roots = append(roots, filepath.Dir(filepath.Dir(filepath.Clean(dir))))
			}
		}
		if root, err := buildinfo.ResolveSourceRoot(); err == nil {
			roots = append(roots, root)
		}
		for _, root := range roots {
			spec, ok, err := internalcapacity.LoadResourceClaimSpec(root, resource)
			if err != nil || ok {
				return spec, ok, err
			}
		}
		return internalcapacity.ResourceClaimSpec{}, false, nil
	}
}

// Runner drives one resource's capacity reporting.
type Runner struct {
	cfg             Config
	active          *LedgerClaim
	activeFetchedAt time.Time
}

// New builds a Runner. It validates only what would make the loop meaningless,
// because a companion that refuses to start is worse than one that reports
// nothing: the resource itself still needs to run.
func New(cfg Config) (*Runner, error) {
	if strings.TrimSpace(cfg.Resource) == "" {
		return nil, fmt.Errorf("capacity companion: resource name is required")
	}
	if kind := resourceKind(cfg.ResourceKind); kind != "vram" && kind != "ram" && kind != "cpu" {
		return nil, fmt.Errorf("capacity companion: unsupported resource kind %q", kind)
	}
	if cfg.Observer == nil && !cfg.RenewOnly {
		return nil, fmt.Errorf("capacity companion: an observer is required")
	}
	if cfg.Observer != nil && cfg.RenewOnly {
		return nil, fmt.Errorf("capacity companion: a renewal-only companion cannot reconcile an observer")
	}
	if cfg.Ledger == nil {
		return nil, fmt.Errorf("capacity companion: a ledger is required")
	}
	return &Runner{cfg: cfg}, nil
}

// Run polls until the context is cancelled. It returns nil on cancellation:
// being asked to stop is not a failure.
func (r *Runner) Run(ctx context.Context) error {
	ticker := time.NewTicker(r.cfg.interval())
	defer ticker.Stop()
	if r.parentGone() {
		r.logf("parent_gone: exiting")
		return nil
	}
	r.SyncOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if r.parentGone() {
				r.logf("parent_gone: exiting")
				return nil
			}
			r.SyncOnce(ctx)
		}
	}
}

func (r *Runner) parentGone() bool {
	if r.cfg.ParentPID <= 1 {
		return false
	}
	if r.cfg.ParentAlive != nil {
		return !r.cfg.ParentAlive(r.cfg.ParentPID)
	}
	return !platform.IsPIDRunning(r.cfg.ParentPID)
}

// SyncOnce reconciles the ledger against one observation. Errors skip dependent
// ledger actions while resource work continues.
func (r *Runner) SyncOnce(ctx context.Context) {
	if err := r.syncOnce(ctx); err != nil {
		r.logf("%v", err)
	}
}

// A long-running companion retries on its next tick. A one-shot caller needs
// to know whether this pass actually succeeded.
func (r *Runner) syncOnce(ctx context.Context) error {
	if r.cfg.RenewOnly {
		if r.parentGone() {
			return nil
		}
		reporter := Reporter{Resource: r.cfg.Resource, ResourceKind: r.cfg.ResourceKind, GPUIndex: r.cfg.GPUIndex, Ledger: r.cfg.Ledger}
		if err := reporter.Heartbeat(ctx); err != nil {
			return fmt.Errorf("renewal skipped: %w", err)
		}
		return nil
	}
	if locker, ok := r.cfg.Observer.(SyncLocker); ok {
		unlock, err := locker.LockSync(ctx)
		if err != nil {
			return fmt.Errorf("reservation synchronization lock unavailable, leaving the ledger unchanged: %w", err)
		}
		defer unlock()
	}
	footprint, err := r.cfg.Observer.Observe(ctx)
	if err != nil {
		// Could not tell. Leaving the ledger alone is the only safe answer:
		// treating "unknown" as "zero" would release a live reservation.
		return fmt.Errorf("observation unavailable, leaving the ledger unchanged: %w", err)
	}

	active, err := r.activeClaim(ctx)
	if err != nil {
		return fmt.Errorf("ledger unavailable, skipping mutations: %w", err)
	}
	if footprint.Bytes <= 0 {
		if active == nil {
			return nil
		}
		if active.Status == "degraded" && active.AmountBytes <= 0 {
			// The resource is alive at a zero-memory rung (degraded to CPU).
			// Keep the claim (and its mode state) warm so the broker's upshift
			// pass can climb it back when headroom returns.
			if r.heartbeat(ctx, active.ClaimID, active.Generation) == nil {
				return fmt.Errorf("failed to renew degraded claim %s", active.ClaimID)
			}
			return nil
		}
		if !r.release(ctx, active.ClaimID) {
			return fmt.Errorf("failed to release claim %s", active.ClaimID)
		}
		return nil
	}
	if owner, ok := r.cfg.Observer.(ResidentReconciler); ok {
		return r.syncResident(ctx, owner, footprint, active)
	}
	if footprint.AdmissionRequired && active != nil && active.AmountBytes < footprint.Bytes {
		if footprint.ObservedBytes > 0 {
			return fmt.Errorf("reservation needs %d bytes but the active claim has %d while %d bytes are resident; refusing an unadmitted resize", footprint.Bytes, active.AmountBytes, footprint.ObservedBytes)
		}
		if !r.release(ctx, active.ClaimID) {
			return fmt.Errorf("failed to release undersized claim %s", active.ClaimID)
		}
		active = nil
		r.invalidateActiveClaim()
	}
	activity := footprint.Activity
	switch {
	case active == nil:
		active = r.claim(ctx, footprint)
	case r.driftedFromDeclaration(*active):
		// The ledger row predates the manifest's current idle policy and no
		// verb edits a claim's idle policy in place. Replace it once, as
		// lifecycle admission does, and carry the work-owner's activity over.
		r.logf("claim %s idle policy differs from the manifest; replacing it", active.ClaimID)
		if activity == "" {
			activity = active.ActivityState
		}
		if !r.release(ctx, active.ClaimID) {
			return fmt.Errorf("failed to replace claim %s", active.ClaimID)
		}
		active = r.claim(ctx, footprint)
	default:
		// The amount stays what the ledger granted. Use above it is still
		// counted as occupied, because the sweep attributes it to this claim,
		// and the footprint it leaves sizes the rung at re-admission.
		active = r.heartbeat(ctx, active.ClaimID, active.Generation)
	}
	if active == nil {
		return fmt.Errorf("failed to establish or renew %s claim", r.cfg.Resource)
	}
	if activity != "" {
		return r.activity(ctx, active.ClaimID, active.Generation, activity)
	}
	return nil
}

// The API reports only model bytes. Equality can still hide process
// overhead. A larger claim only needs a new probe when the host sweep
// disagrees, or an idle model might have left the device.
func needsResidentCheck(f Footprint, active *LedgerClaim) bool {
	if f.ObservedBytes <= 0 {
		return false
	}
	if active == nil {
		return true
	}
	if active.Status == "degraded" {
		return f.RungDeparted != nil && !f.AdmissionRequired && active.ActivityState == ActivityIdle && active.AmountBytes > f.ObservedBytes
	}
	if active.Status != "granted" {
		return false
	}
	if active.AmountBytes <= f.ObservedBytes || active.ObservedBytes > active.AmountBytes {
		return true
	}
	return !f.AdmissionRequired && active.ActivityState == ActivityIdle && active.ObservedBytes < active.AmountBytes
}

// syncResident never converts a pending model reservation into a grant.
// Confirmation owns admission of future bytes. A failed measurement still
// renews the existing lease, and a missing lease needs positive owner proof.
func (r *Runner) syncResident(ctx context.Context, owner ResidentReconciler, f Footprint, active *LedgerClaim) error {
	var correctionErr error
	if needsResidentCheck(f, active) {
		r.invalidateActiveClaim()
		if err := owner.ReconcileResident(ctx, f); err != nil {
			correctionErr = fmt.Errorf("resident correction unavailable: %w", err)
		} else {
			current, err := r.activeClaim(ctx)
			if err != nil {
				return fmt.Errorf("read corrected claim: %w", err)
			}
			if current == nil || (active != nil && current.ClaimID != active.ClaimID) || current.AmountBytes < f.ObservedBytes {
				return errors.New("claim changed during resident correction, retrying next pass")
			}
			active = current
		}
	}
	if active == nil {
		return correctionErr
	}
	if f.AdmissionRequired && active.AmountBytes < f.Bytes {
		r.logf("reservation needs %d bytes, renewing existing %d bytes pending strict admission", f.Bytes, active.AmountBytes)
	}
	renewed := r.heartbeat(ctx, active.ClaimID, active.Generation)
	if renewed == nil {
		return errors.Join(correctionErr, fmt.Errorf("failed to renew resident claim %s", active.ClaimID))
	}
	if f.Activity != "" {
		return errors.Join(correctionErr, r.activity(ctx, renewed.ClaimID, renewed.Generation, f.Activity))
	}
	return correctionErr
}

// driftedFromDeclaration reports whether a granted claim carries a different
// idle policy than this companion declares. Degraded claims keep their mode
// state and converge when they are next created. The list view reports the
// effective grace, so an undeclared grace is not comparable and is skipped.
func (r *Runner) driftedFromDeclaration(c LedgerClaim) bool {
	if c.Status != "granted" {
		return false
	}
	if c.YieldWhenIdle != r.cfg.YieldWhenIdle || parseDuration(c.IdleUnloadTTL) != r.cfg.IdleUnloadTTL {
		return true
	}
	return r.cfg.IdleGrace > 0 && parseDuration(c.IdleGrace) != r.cfg.IdleGrace
}

func parseDuration(value string) time.Duration {
	d, _ := time.ParseDuration(strings.TrimSpace(value))
	return d
}

// LedgerClaim is the slice of a ledger claim the loop reads.
type LedgerClaim struct {
	ClaimID       string
	OwnerID       string
	OwnerKind     string
	ResourceKind  string
	GPUIndex      *int
	AmountBytes   int64
	ObservedBytes int64
	Generation    int64
	Status        string
	// ActivityState and the idle policy are read so a claim whose idle policy
	// predates the manifest can be recognised and replaced.
	ActivityState string
	YieldWhenIdle bool
	IdleGrace     string
	IdleUnloadTTL string
}

// activeClaim distinguishes confirmed absence from an unavailable ledger.
// Only successful, unambiguous reads are cached.
func (r *Runner) activeClaim(ctx context.Context) (*LedgerClaim, error) {
	ttl := r.cfg.LedgerCacheTTL
	if ttl <= 0 {
		ttl = defaultLedgerCacheTTL
	}
	age := time.Since(r.activeFetchedAt)
	if !r.activeFetchedAt.IsZero() && age >= 0 && age < ttl {
		if r.active == nil {
			return nil, nil
		}
		copy := *r.active
		return &copy, nil
	}
	claims, err := r.cfg.Ledger.ActiveClaims(ctx, r.cfg.Resource)
	if err != nil {
		r.invalidateActiveClaim()
		return nil, err
	}
	claim, err := selectActiveClaim(claims, r.cfg.Resource, resourceKind(r.cfg.ResourceKind), r.cfg.GPUIndex)
	if err != nil {
		r.invalidateActiveClaim()
		return nil, err
	}
	r.active = claim
	r.activeFetchedAt = time.Now()
	if claim == nil {
		return nil, nil
	}
	copy := *claim
	return &copy, nil
}

func activeStatus(status string) bool {
	return status == "granted" || status == "reserved" || status == "degraded"
}

func resourceKind(kind string) string {
	if kind = strings.TrimSpace(kind); kind != "" {
		return kind
	}
	return "vram"
}

func exactResourceClaim(c LedgerClaim, resource, kind string, gpu int) bool {
	if c.ClaimID == "" || c.OwnerID != resource || c.OwnerKind != "resource" || c.ResourceKind != kind || c.Generation <= 0 || !activeStatus(c.Status) {
		return false
	}
	return kind != "vram" || (c.GPUIndex != nil && *c.GPUIndex == gpu)
}

// selectActiveClaim picks the resource's one claim on the selected axis, and
// the device on VRAM. Two of them are ambiguous and refuse every mutation.
func selectActiveClaim(claims []LedgerClaim, resource, kind string, gpu int) (*LedgerClaim, error) {
	var found *LedgerClaim
	for _, claim := range claims {
		if claim.ClaimID == "" || claim.Generation <= 0 {
			// A row that cannot be addressed exactly is evidence of a damaged
			// ledger, not of absence: creating a claim beside it would double up.
			return nil, fmt.Errorf("capacity ledger lists a claim without an exact identity for %s", resource)
		}
		if !exactResourceClaim(claim, resource, kind, gpu) {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("capacity ledger holds ambiguous resource/GPU claims for %s", resource)
		}
		copy := claim
		found = &copy
	}
	return found, nil
}

func (r *Runner) invalidateActiveClaim() {
	r.active = nil
	r.activeFetchedAt = time.Time{}
}

func (r *Runner) claim(ctx context.Context, footprint Footprint) *LedgerClaim {
	preferred := footprint.ClaimPreferredBytes
	floor := footprint.ClaimFloorBytes
	exactRung := preferred > 0
	if preferred <= 0 {
		preferred = r.cfg.PreferredBytes
	}
	if !exactRung {
		floor = r.cfg.FloorBytes
	}
	request := ClaimRequest{
		Owner: r.cfg.Resource, ResourceKind: resourceKind(r.cfg.ResourceKind), GPUIndex: r.cfg.GPUIndex,
		Preferred: preferred, Floor: max(floor, 0), Priority: strings.TrimSpace(r.cfg.Priority),
		Protected: r.cfg.Protected, YieldWhenIdle: r.cfg.YieldWhenIdle,
		IdleGrace: r.cfg.IdleGrace, IdleUnloadTTL: r.cfg.IdleUnloadTTL,
	}
	if !exactRung {
		request.Profile = strings.TrimSpace(r.cfg.Profile)
	}
	defer r.invalidateActiveClaim()
	claim, err := r.cfg.Ledger.Claim(ctx, request)
	if err != nil {
		r.logf("claim failed; skipping subsequent ledger actions: %v", err)
		return nil
	}
	if !exactResourceClaim(claim, r.cfg.Resource, request.ResourceKind, r.cfg.GPUIndex) {
		r.logf("claim response has no validated current claim; skipping activity")
		return nil
	}
	return &claim
}

func (r *Runner) heartbeat(ctx context.Context, claimID string, generation int64) *LedgerClaim {
	if strings.TrimSpace(claimID) == "" {
		return nil
	}
	return r.mutateCurrent(ctx, claimID, generation, func(generation int64) (*LedgerClaim, bool) {
		defer r.invalidateActiveClaim()
		claim, err := r.cfg.Ledger.Heartbeat(ctx, claimID, generation)
		if err != nil {
			r.logf("heartbeat failed; skipping subsequent ledger actions: %v", err)
			return nil, isStaleGeneration(err)
		}
		if !exactResourceClaim(claim, r.cfg.Resource, resourceKind(r.cfg.ResourceKind), r.cfg.GPUIndex) || claim.ClaimID != claimID || claim.Generation != generation {
			r.logf("heartbeat response has no validated current claim; skipping activity")
			return nil, false
		}
		return &claim, false
	})
}

// mutateCurrent runs a generation-guarded mutation and, when it lost a race to
// another writer, re-reads the claim once and retries against its current
// generation. The work owner's edge reports activity (which bumps the
// generation) between this loop's read and its write; that is a lost race, not
// a changed claim, so the guard is kept and the loop simply reads again. The
// retry only proceeds for the same claim id: an owner whose claim was replaced
// or released is left for the next pass to resolve.
func (r *Runner) mutateCurrent(ctx context.Context, claimID string, generation int64, attempt func(generation int64) (*LedgerClaim, bool)) *LedgerClaim {
	claim, stale := attempt(generation)
	if !stale {
		return claim
	}
	current, err := r.activeClaim(ctx)
	if err != nil || current == nil || current.ClaimID != claimID || current.Generation == generation {
		return nil
	}
	r.logf("claim %s moved from generation %d to %d; retrying once", claimID, generation, current.Generation)
	claim, _ = attempt(current.Generation)
	return claim
}

func (r *Runner) release(ctx context.Context, claimID string) bool {
	if strings.TrimSpace(claimID) == "" {
		return false
	}
	released, err := r.cfg.Ledger.Release(ctx, claimID)
	r.invalidateActiveClaim()
	if err != nil {
		r.logf("release failed; skipping subsequent ledger actions: %v", err)
		return false
	}
	if released.ClaimID != claimID || released.Status != "released" {
		r.logf("release response did not verify claim %s as released", claimID)
		return false
	}
	return true
}

func (r *Runner) activity(ctx context.Context, claimID string, generation int64, state string) error {
	defer r.invalidateActiveClaim()
	if _, err := r.cfg.Ledger.Activity(ctx, claimID, generation, state); err != nil {
		return fmt.Errorf("activity failed; skipping subsequent ledger actions: %w", err)
	}
	return nil
}

func (r *Runner) logf(format string, args ...any) {
	if r.cfg.Log == nil {
		return
	}
	fmt.Fprintf(r.cfg.Log, "capacity companion (%s): "+format+"\n", append([]any{r.cfg.Resource}, args...)...)
}

// Reporter is the companion contract for a resource that is not a poller.
//
// whisper's activity edge is a reverse proxy: it learns that work started when
// a request arrives and that it ended when the response completes, so it has no
// footprint to poll. What it shares with the pollers is the half after the
// observation — find this resource's active claim, then act on it — and that
// half is here rather than copied into the proxy.
type Reporter struct {
	// GPUIndex selects the exact device; zero is GPU0.
	GPUIndex int
	// Resource is the capacity owner id.
	Resource string
	// ResourceKind selects the capacity axis; empty preserves VRAM behavior.
	ResourceKind string
	// Ledger is the host capacity ledger.
	Ledger Ledger
}

// ReportActivity sets the activity state on this resource's active claim.
//
// It is deliberately fire-and-forget: a broker outage must never affect a
// transcription, so every failure is swallowed. Activity auto-resolves the
// generation under last-writer-wins, so no generation is passed.
func (r Reporter) ReportActivity(ctx context.Context, state string) {
	claim, ok := r.ActiveClaim(ctx)
	if !ok {
		return
	}
	_, _ = r.Ledger.Activity(ctx, claim.ClaimID, 0, state)
}

// ActiveClaim returns this resource's current active claim.
func (r Reporter) ActiveClaim(ctx context.Context) (LedgerClaim, bool) {
	if r.Ledger == nil || strings.TrimSpace(r.Resource) == "" {
		return LedgerClaim{}, false
	}
	claims, err := r.Ledger.ActiveClaims(ctx, r.Resource)
	if err != nil {
		return LedgerClaim{}, false
	}
	claim, err := selectActiveClaim(claims, r.Resource, resourceKind(r.ResourceKind), r.GPUIndex)
	if err != nil || claim == nil {
		return LedgerClaim{}, false
	}
	return *claim, true
}

// Heartbeat renews only an existing resource-owned admission. It never creates,
// resizes or changes activity; failures remain advisory to the request path.
func (r Reporter) Heartbeat(ctx context.Context) error {
	claim, ok := r.ActiveClaim(ctx)
	if !ok {
		return fmt.Errorf("no active admission claim for %s", r.Resource)
	}
	_, err := r.Ledger.Heartbeat(ctx, claim.ClaimID, claim.Generation)
	if !isStaleGeneration(err) {
		return err
	}
	// Activity reports bump the generation between the read and the write; read
	// once more and retry the same claim rather than failing the request path.
	if current, ok := r.ActiveClaim(ctx); ok && current.ClaimID == claim.ClaimID && current.Generation != claim.Generation {
		_, err = r.Ledger.Heartbeat(ctx, current.ClaimID, current.Generation)
	}
	return err
}
