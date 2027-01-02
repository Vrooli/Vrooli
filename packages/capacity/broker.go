// Package capacity exposes the narrow public admission seam used by modules
// that cannot import Vrooli's root internal/capacity package.
package capacity

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostpressure"
)

const capacityCleanupTimeout = 5 * time.Second

// OperationLeaseTTL is how long an operation's claims and disk leases survive
// without a heartbeat. It is the ledger's one lease lifetime.
const OperationLeaseTTL = internalcapacity.OperationLeaseTTL

// RecommendedLeaseHeartbeatInterval returns a renewal cadence derived from
// OperationLeaseTTL. Long-running owner work should call Heartbeat more
// frequently than this interval and still treat renewal errors as loss of
// admission.
func RecommendedLeaseHeartbeatInterval() time.Duration {
	return OperationLeaseTTL / 3
}

// PoolBudget is the measured use and outstanding promises for a pool.
type PoolBudget = internalcapacity.PoolBudget

// Verdict describes whether a short-lived operation may consume its requested
// host capacity. Queue and deny both fall back to serial execution upstream.
type Verdict struct {
	// Budgets contains the per-pool decision, or the first pool that refused.
	Budgets []PoolBudget
	Kind    string
	Reason  string
	// Refusal is why a denial was a denial, in the capacity model's terms:
	// "unsized", "unsensed", "pressured" or "insufficient". Empty on any other
	// verdict, and for a refusal that was not decided by the model (an
	// unavailable device, for instance); Reason says why then.
	Refusal string
	// ReclaimBytes is how much idle claims would have to step down for a grant
	// to fit. Zero when the work fits in free capacity. Admit reports it only
	// on a refusal; Probe reports it on a grant.
	ReclaimBytes int64
	// Enforce is the policy's enforcement mode, set by Probe: "on" when
	// admission really steps idle claims down to make room, "advisory" or "off"
	// when it only reports that it would need to.
	Enforce string
}

// Granted follows the admission engine, including degraded grants.
func (v Verdict) Granted() bool {
	return (internalcapacity.Verdict{Kind: v.Kind}).Granted()
}

// Refused reports an evaluated refusal. Callers must check broker errors first.
func (v Verdict) Refused() bool {
	return v.Kind == internalcapacity.VerdictDeny || v.Kind == internalcapacity.VerdictQueue
}

// Reclaims reports whether admission would step idle claims down to make room
// for the work this verdict describes: the work needs reclaim and the policy
// enforces it.
func (v Verdict) Reclaims() bool {
	return v.ReclaimBytes > 0 && v.Enforce == internalcapacity.EnforceOn
}

// HostObservation is the read-only host state used by callers that need to
// explain an admission decision. It is sourced through the same short-lived
// snapshot cache as Admit, so observing it does not perform a second probe.
type HostObservation struct {
	AvailableRAMBytes uint64  `json:"availableRamBytes"`
	Load1             float64 `json:"load1"`
	SwapUsedPercent   float64 `json:"swapUsedPercent"`
}

// Lease releases all claims acquired for one operation.
type Lease interface {
	Release(context.Context) error
}

// RenewableLease is implemented by leases that can extend their ledger claims.
// Lease remains unchanged for existing consumers; long-running operations can
// opt in to renewal when they hold the concrete broker lease.
type RenewableLease interface {
	Lease
	Heartbeat(context.Context) error
}

// RAMShrinker lets an owner reduce a single RAM claim after its peak phase.
// Increasing a claim requires a new admission; zero requires Release.
type RAMShrinker interface {
	ShrinkRAM(context.Context, int64) error
}

// ActivityReporter is implemented by leases whose owner reports idleness.
// The broker never infers idleness: a claim stays idle until its work-owner
// says it is serving work, and an idle unprotected claim can be reclaimed by a
// higher-priority request once its grace elapses. Owners therefore report
// active when work starts and idle when it stops.
type ActivityReporter interface {
	ReportActivity(ctx context.Context, active bool) error
}

// GPUIdentity identifies the exact accelerator admitted for an operation.
// Callers should bind child processes to UUID (or the corresponding vendor
// selector) from this value rather than rediscovering a device by index.
type GPUIdentity struct {
	Index int
	UUID  string
	Name  string
}

// GPULease is a renewable operation lease bound to one observed GPU identity.
type GPULease interface {
	RenewableLease
	Identity() GPUIdentity
}

// snapshotTTL bounds how long one host-capacity reading is reused across
// admissions.
//
// It exists because Admit is called once per admitted operation and
// hostinventory.Collect is not cheap: it shells out to nvidia-smi, docker,
// loginctl, systemctl, grdctl, and a Secret Service probe. On a healthy host
// that is ~175 ms; on 2026-08-08 a single wedged gnome-keyring-daemon pushed it
// to 8.2 s, and Test Genie — which admits every phase of every suite — spent
// 46.6% of its total wall-clock inside this call. Caching does not fix a wedged
// host, but it stops one slow probe from being multiplied by the admission
// count.
//
// Two seconds is chosen against what the reading is for: free RAM and CPU
// headroom, used to decide whether one more short-lived operation fits. Those
// move on a timescale of seconds under real load, and every claim this broker
// grants is already recorded in the ledger — which is read fresh on every
// Admit — so concurrent grants inside one TTL window still see each other.
// The snapshot only supplies the host's total and free capacity, not the
// outstanding claims against it.
const snapshotTTL = 2 * time.Second

// Broker is a serialized adapter over the shared capacity ledger. It does not
// implement a second policy: Decide, claim persistence, and resource units all
// remain owned by internal/capacity.
type Broker struct {
	mu     sync.Mutex
	store  *internalcapacity.SQLiteStore
	source internalcapacity.CapacitySource
	// memoryPressure reads fresh Linux PSI for production admission. A nil
	// reader is intentionally unknown for injected snapshot brokers.
	memoryPressure func() hostpressure.Reading

	// cachedSnapshot is the last host reading and when it was taken. It is
	// guarded by mu, which Admit already holds for its whole body.
	cachedSnapshot hostinventory.Snapshot
	cachedAt       time.Time
	// now is a clock seam so the TTL is testable without sleeping.
	now func() time.Time

	// afterClaimCreated is a narrow fault-injection seam for admission cleanup
	// tests. Production brokers leave it nil.
	afterClaimCreated func(internalcapacity.CapacityClaim)
}

// OwnerIDFor formats an operation claim identity as scenario:run:phase. Colons
// delimit components; callers must provide components without colons.
func OwnerIDFor(scenario, runID, phase string) string {
	if strings.Contains(scenario, ":") || strings.Contains(runID, ":") || strings.Contains(phase, ":") {
		return ""
	}
	return scenario + ":" + runID + ":" + phase
}

// RunOwnerPrefix returns the prefix selecting all phase claims for one run.
// The returned format is scenario:run: and components must not contain colons.
func RunOwnerPrefix(scenario, runID string) string {
	if strings.Contains(scenario, ":") || strings.Contains(runID, ":") {
		return ""
	}
	return scenario + ":" + runID + ":"
}

// ReleaseRun releases every operation claim belonging to one run.
func (b *Broker) ReleaseRun(ctx context.Context, scenario, runID string) error {
	if b == nil || b.store == nil {
		return nil
	}
	prefix := RunOwnerPrefix(scenario, runID)
	if prefix == "" {
		return fmt.Errorf("invalid run owner identity")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	claims, err := b.store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerIDPrefix: prefix, Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil {
		return err
	}
	for _, claim := range claims {
		if _, err := b.store.ReleaseClaim(ctx, claim.ClaimID); err != nil {
			return err
		}
	}
	return nil
}

// NewBroker opens the shared capacity ledger. An empty dbPath uses the normal
// Vrooli runtime-home state path outside tests; tests must pass an explicit path.
func NewBroker(ctx context.Context, dbPath string) (*Broker, error) {
	dbPath, err := internalcapacity.ResolveConfiguredDBPath(internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		return nil, err
	}
	// Schema verification reapplies idempotent DDL even for an existing
	// ledger. Serialize construction with admissions before opening SQLite so
	// two first-use brokers cannot race in ensureSchema before Admit's lock.
	unlock, err := internalcapacity.LockAdmissionPath(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("capacity broker initialization lock unavailable: %w", err)
	}
	defer unlock()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		return nil, err
	}
	broker := NewBrokerWithSource(store, internalcapacity.HostInventorySource{})
	broker.memoryPressure = internalcapacity.ReadHostMemoryPressure
	return broker, nil
}

// NewBrokerWithSource is a test seam and is also useful to callers that have
// already collected a host snapshot through another lifecycle pass.
func NewBrokerWithSource(store *internalcapacity.SQLiteStore, source internalcapacity.CapacitySource) *Broker {
	if source == nil {
		source = internalcapacity.HostInventorySource{}
	}
	return &Broker{store: store, source: source}
}

// WithClock makes the broker read the time from now: the host-reading cache
// and the start rule (Start's quiet hours, forecast and deadlines). It is a
// test seam beside NewBrokerWithSource and returns b. The ledger keeps its own
// clock, so a fixed instant far from the real one suits a broker that only
// answers Start, not one that records claims.
func (b *Broker) WithClock(now func() time.Time) *Broker {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
	return b
}

// Close closes the underlying ledger.
func (b *Broker) Close() error {
	if b == nil || b.store == nil {
		return nil
	}
	return b.store.Close()
}

// ObserveHostState returns the latest host reading without creating a claim.
// It is intentionally separate from Admit so shadow instrumentation can
// record the context of a verdict without changing ledger state.
func (b *Broker) ObserveHostState(ctx context.Context) (HostObservation, error) {
	if b == nil || b.source == nil {
		return HostObservation{}, fmt.Errorf("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	snapshot, err := b.snapshot(ctx)
	if err != nil {
		return HostObservation{}, err
	}
	used := uint64(0)
	if snapshot.Swap.TotalBytes > snapshot.Swap.FreeBytes {
		used = snapshot.Swap.TotalBytes - snapshot.Swap.FreeBytes
	}
	percent := 0.0
	if snapshot.Swap.TotalBytes > 0 {
		percent = float64(used) * 100 / float64(snapshot.Swap.TotalBytes)
	}
	return HostObservation{
		AvailableRAMBytes: snapshot.Memory.AvailableBytes,
		Load1:             snapshot.Load.Load1,
		SwapUsedPercent:   percent,
	}, nil
}

// snapshot returns a host reading no older than snapshotTTL, collecting a fresh
// one otherwise. The caller must hold b.mu.
//
// A failed collection does not evict a still-valid cached reading, and never
// serves an expired one: sensing that has genuinely stopped working must reach
// the caller as a deny, not be papered over by a stale number that would grant
// capacity the host may no longer have.
func (b *Broker) snapshot(ctx context.Context) (hostinventory.Snapshot, error) {
	now := time.Now
	if b.now != nil {
		now = b.now
	}
	at := now()
	if !b.cachedAt.IsZero() && at.Sub(b.cachedAt) < snapshotTTL {
		return b.cachedSnapshot, nil
	}
	fresh, err := b.source.Snapshot(ctx)
	if err != nil {
		return hostinventory.Snapshot{}, err
	}
	b.cachedSnapshot, b.cachedAt = fresh, at
	return fresh, nil
}

type leaseClaim struct {
	id         string
	generation int64
	kind       string
	amount     int64
}

type lease struct {
	mu       sync.Mutex
	broker   *Broker
	claims   []leaseClaim
	released bool
}

// ShrinkRAM changes only a single-resource RAM lease. Serializing it with
// heartbeat and activity updates keeps the optimistic generation current.
func (l *lease) ShrinkRAM(ctx context.Context, bytes int64) error {
	if l == nil || l.broker == nil {
		return fmt.Errorf("capacity lease is unavailable")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return fmt.Errorf("capacity lease has been released")
	}
	if len(l.claims) != 1 || l.claims[0].kind != internalcapacity.ResourceKindRAM {
		return fmt.Errorf("capacity shrink requires a single RAM claim")
	}
	claim := &l.claims[0]
	if bytes <= 0 || bytes > claim.amount {
		return fmt.Errorf("capacity shrink requires a positive amount no greater than the current claim")
	}
	if bytes == claim.amount {
		return nil
	}
	updated, err := l.broker.store.ShrinkOperationRAM(ctx, claim.id, claim.generation, bytes)
	if err != nil {
		return fmt.Errorf("shrink RAM claim %s: %w", claim.id, err)
	}
	claim.generation, claim.amount = updated.Generation, updated.AmountBytes
	return nil
}

// Heartbeat extends every claim under its captured generation. If a claim was
// expired, released, or changed by another owner, the store rejects renewal;
// this method never recreates or revives a claim.
func (l *lease) Heartbeat(ctx context.Context) error {
	if l == nil || l.broker == nil {
		return fmt.Errorf("capacity lease is unavailable")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return fmt.Errorf("capacity lease has been released")
	}
	for _, claim := range l.claims {
		if _, err := l.broker.store.HeartbeatClaim(ctx, claim.id, claim.generation, OperationLeaseTTL); err != nil {
			return fmt.Errorf("renew capacity claim %s: %w", claim.id, err)
		}
	}
	return nil
}

// ReportActivity sets the work-owner-reported activity state on every claim of
// the lease. Each report advances the claim generation, so the lease adopts the
// returned one; heartbeats under the previous generation would be refused.
func (l *lease) ReportActivity(ctx context.Context, active bool) error {
	if l == nil || l.broker == nil {
		return fmt.Errorf("capacity lease is unavailable")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return fmt.Errorf("capacity lease has been released")
	}
	state := internalcapacity.ActivityIdle
	if active {
		state = internalcapacity.ActivityActive
	}
	for i, claim := range l.claims {
		updated, err := l.broker.store.ReportActivity(ctx, claim.id, claim.generation, state)
		if err != nil {
			return fmt.Errorf("report %s on capacity claim %s: %w", state, claim.id, err)
		}
		l.claims[i].generation = updated.Generation
	}
	return nil
}

func (l *lease) Release(ctx context.Context) error {
	if l == nil || l.broker == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return nil
	}
	l.broker.mu.Lock()
	defer l.broker.mu.Unlock()
	var first error
	for _, claim := range l.claims {
		if _, err := l.broker.store.ReleaseClaim(ctx, claim.id); err != nil && first == nil {
			first = err
		}
	}
	if first == nil {
		l.claims = nil
		l.released = true
	}
	return first
}
