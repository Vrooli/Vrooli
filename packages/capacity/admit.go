package capacity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// Demand is what one unit of work needs from the host. A zero field is a pool
// the work does not touch. Memory is in bytes and CPU in millicores.
type Demand struct {
	RAMBytes  int64
	CPUMilli  int64
	VRAMBytes int64
	// GPUUUID names the device VRAMBytes is asked of. It may be empty on a
	// host with exactly one GPU.
	GPUUUID string
}

// Work is one unit of work to admit: who is asking, how urgent it is, and what
// it needs. Every pool is granted or none is.
type Work struct {
	// OwnerID identifies the work in the ledger, for example
	// "image-tools:<job>" or OwnerIDFor(scenario, run, phase).
	OwnerID string
	// Tier is "interactive", "service" or "batch". Empty is "batch".
	Tier   string
	Demand Demand
	// NoReclaim takes only capacity that is already free. Without it, work may
	// reclaim idle claims that give way to its tier.
	NoReclaim bool
}

// WithReclaimProgress calls notify when admission enters the phase that
// asks idle owners for capacity. Report progress only. Calling the same
// broker from notify would wait on the admission that is reporting it.
func WithReclaimProgress(ctx context.Context, notify func()) context.Context {
	return internalcapacity.WithReclaimProgress(ctx, notify)
}

// Admit asks the host for everything a unit of work needs. On a grant the
// returned lease holds the claims until Release; the caller renews it while
// the work runs (Maintain does that). A non-grant verdict with a nil error is
// an evaluated refusal that a scheduler may retry later.
//
// The claims record this process as their holder: they are released if it
// dies, and GPU use by its child processes is attributed to them.
func (b *Broker) Admit(ctx context.Context, work Work) (RenewableLease, Verdict, error) {
	if b == nil || b.store == nil {
		return nil, Verdict{Kind: internalcapacity.VerdictDeny, Reason: "capacity broker is unavailable"}, errors.New("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	request, device, refusal, err := b.plan(ctx, work)
	if err != nil || refusal != "" {
		return nil, Verdict{Kind: internalcapacity.VerdictDeny, Reason: refusal}, err
	}
	admission, err := internalcapacity.AdmitWork(ctx, b.store, request, b.admissionOptions())
	verdict := verdictOf(admission.Verdict)
	if err != nil || !admission.Verdict.Granted() {
		return nil, verdict, err
	}
	return b.leaseFor(admission.Claims, work.Demand, device), verdict, nil
}

// Probe answers whether Admit would grant the work now, and records nothing:
// no claim is created, no admission is counted in the usage record, and no
// idle claim is asked to step down. It plans, sizes and decides the work with
// the same code as Admit, so for the same work on the same host the two give
// the same answer, except that Probe cannot know what another admission takes
// between the two calls.
//
// A grant whose ReclaimBytes is positive would fit only once idle claims step
// down; Enforce says whether Admit would do that. A probe holds no capacity,
// so use it to plan around work that is not yours to start, and Admit to start
// work of your own.
func (b *Broker) Probe(ctx context.Context, work Work) (Verdict, error) {
	if b == nil || b.store == nil {
		return Verdict{Kind: internalcapacity.VerdictDeny, Reason: "capacity broker is unavailable"}, errors.New("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	request, _, refusal, err := b.plan(ctx, work)
	if err != nil || refusal != "" {
		return Verdict{Kind: internalcapacity.VerdictDeny, Reason: refusal}, err
	}
	probe, err := internalcapacity.ProbeWork(ctx, b.store, request, b.admissionOptions())
	verdict := verdictOf(probe.Verdict)
	verdict.Enforce = probe.Enforce
	return verdict, err
}

func verdictOf(v internalcapacity.Verdict) Verdict {
	return Verdict{Kind: v.Kind, Budgets: v.Budgets, Reason: v.Reason, Refusal: v.Refusal, ReclaimBytes: v.ReclaimBytes}
}

// plan reads a unit of work as the ledger's request: its tier, its parts and
// the device its GPU memory is asked of. refusal is non-empty when the host
// cannot serve the demand at all. The caller holds b.mu.
func (b *Broker) plan(ctx context.Context, work Work) (request internalcapacity.Work, device GPUIdentity, refusal string, err error) {
	tier := strings.TrimSpace(work.Tier)
	if tier == "" {
		tier = "batch"
	}
	switch tier {
	case "interactive", "service", "batch":
	default:
		return request, device, "", fmt.Errorf("capacity: unknown tier %q", work.Tier)
	}
	demand := work.Demand
	if demand.RAMBytes < 0 || demand.CPUMilli < 0 || demand.VRAMBytes < 0 {
		return request, device, "", errors.New("capacity: a demand cannot be negative")
	}
	request = internalcapacity.Work{
		OwnerID:   strings.TrimSpace(work.OwnerID),
		Priority:  internalcapacity.ParsePriorityTier(tier),
		NoReclaim: work.NoReclaim,
		Holder:    internalcapacity.CurrentHolder(),
		Deferred:  internalcapacity.DeferredFromEnv(),
	}
	if demand.VRAMBytes > 0 {
		snapshot, err := b.snapshot(ctx)
		if err != nil {
			return request, device, "GPU sensing unavailable: " + err.Error(), err
		}
		identity, problem := selectDevice(snapshot.GPUs, strings.TrimSpace(demand.GPUUUID))
		if problem != "" {
			return request, device, problem, nil
		}
		device = identity
		request.Parts = append(request.Parts, internalcapacity.Part{ResourceKind: internalcapacity.ResourceKindVRAM, GPUIndex: &device.Index, Amount: demand.VRAMBytes})
	}
	if demand.RAMBytes > 0 {
		request.Parts = append(request.Parts, internalcapacity.Part{ResourceKind: internalcapacity.ResourceKindRAM, Amount: demand.RAMBytes})
	}
	if demand.CPUMilli > 0 {
		request.Parts = append(request.Parts, internalcapacity.Part{ResourceKind: internalcapacity.ResourceKindCPU, Amount: demand.CPUMilli})
	}
	return request, device, "", nil
}

func (b *Broker) admissionOptions() internalcapacity.AdmissionOptions {
	opts := internalcapacity.AdmissionOptions{Source: brokerSource{b}, MemoryPressure: b.memoryPressure}
	if b.now != nil {
		opts.Clock = b.now
	}
	return opts
}

func (b *Broker) leaseFor(recorded []internalcapacity.CapacityClaim, demand Demand, device GPUIdentity) RenewableLease {
	claims := make([]leaseClaim, 0, len(recorded))
	for _, claim := range recorded {
		claims = append(claims, leaseClaim{id: claim.ClaimID, generation: claim.Generation, kind: claim.ResourceKind, amount: claim.AmountBytes})
		if b.afterClaimCreated != nil {
			b.afterClaimCreated(claim)
		}
	}
	held := &lease{broker: b, claims: claims}
	if demand.VRAMBytes > 0 {
		return &gpuLease{lease: held, identity: device}
	}
	return held
}

// selectDevice finds the GPU a demand names. An empty UUID selects the only
// GPU; with several, the work must say which.
func selectDevice(gpus []hostinventory.GPU, uuid string) (GPUIdentity, string) {
	if uuid == "" {
		switch len(gpus) {
		case 0:
			return GPUIdentity{}, "this host has no GPU"
		case 1:
			return GPUIdentity{Index: gpus[0].Index, UUID: gpus[0].UUID, Name: gpus[0].Name}, ""
		default:
			return GPUIdentity{}, "this host has several GPUs; the demand must name one by UUID"
		}
	}
	var found []GPUIdentity
	for _, gpu := range gpus {
		if gpu.UUID == uuid {
			found = append(found, GPUIdentity{Index: gpu.Index, UUID: gpu.UUID, Name: gpu.Name})
		}
	}
	switch len(found) {
	case 0:
		return GPUIdentity{}, "requested GPU UUID is absent from host inventory"
	case 1:
		return found[0], ""
	default:
		return GPUIdentity{}, "host inventory contains duplicate GPU UUID"
	}
}

// brokerSource reads the host through the broker's short snapshot cache, so a
// burst of admissions shares one sensing pass. The caller holds b.mu.
type brokerSource struct{ broker *Broker }

func (s brokerSource) Snapshot(ctx context.Context) (hostinventory.Snapshot, error) {
	return s.broker.snapshot(ctx)
}

// Run admits a unit of work, runs fn while holding and renewing its lease, and
// releases it afterwards. fn's context is cancelled if the lease is lost. A
// refusal returns *UnavailableError without running fn.
func Run(ctx context.Context, work Work, fn func(context.Context) error) error {
	scope, err := AcquireScoped(ctx, work)
	if err != nil {
		return err
	}
	runErr := fn(scope.Context())
	return errors.Join(runErr, scope.Lost(), scope.Release(ctx))
}

// gpuLease is a lease whose demand included GPU memory, with the device it was
// admitted on.
type gpuLease struct {
	*lease
	identity GPUIdentity
}

// Identity returns the admitted device. Bind worker processes to its UUID.
func (l *gpuLease) Identity() GPUIdentity {
	if l == nil {
		return GPUIdentity{}
	}
	return l.identity
}

// ClaimRef names one ledger claim a lease holds, for receipts that must say
// exactly what was granted.
type ClaimRef struct {
	ID           string
	Generation   int64
	ResourceKind string
	AmountBytes  int64
}

// ClaimedLease is implemented by the leases Admit returns. Assert it to read
// the claims a grant holds; the generation is the current one.
type ClaimedLease interface {
	Claims() []ClaimRef
}

// Claims returns the claims the lease holds, as of now.
func (l *lease) Claims() []ClaimRef {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	refs := make([]ClaimRef, 0, len(l.claims))
	for _, claim := range l.claims {
		refs = append(refs, ClaimRef{ID: claim.id, Generation: claim.generation, ResourceKind: claim.kind, AmountBytes: claim.amount})
	}
	return refs
}
