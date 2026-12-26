package routing

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

// CapacityVerdict is the stable, provider-neutral result of consulting the
// platform capacity broker about a local route candidate. It is recorded on
// route candidates and route evidence and surfaced to operators.
type CapacityVerdict string

const (
	// CapacityNotEvaluated means capacity was not consulted (no adapter, remote
	// candidate, or no declared footprint requirement).
	CapacityNotEvaluated CapacityVerdict = ""
	CapacityFit          CapacityVerdict = "fit"
	CapacityInsufficient CapacityVerdict = "insufficient_capacity"
	// CapacityUnknown means the broker could not be consulted (unavailable/errored)
	// or no footprint was declared. It remains advisory for requests without an
	// explicit footprint; a declared footprint requires verified admission.
	CapacityUnknown CapacityVerdict = "unknown_capacity"
	// CapacityReclaimRequired means the broker would admit the route but only by
	// reclaiming capacity from other holders, and enforcement is on.
	CapacityReclaimRequired CapacityVerdict = "reclaim_required"
	// CapacityAdvisoryReclaimUnavailable means admission needs reclaim but
	// enforcement is advisory, so the reclaim will not actually happen — the local
	// route is treated as unavailable rather than risking an OOM.
	CapacityAdvisoryReclaimUnavailable CapacityVerdict = "advisory_reclaim_unavailable"
)

// CapacityRequest is the footprint a local route wants, asked about without
// reserving it.
type CapacityRequest struct {
	// OwnerID names the gateway request in the broker's answers.
	OwnerID string
	// Resident is the ledger name of the resource that serves the route's
	// model, the owner of its resident claim. Empty when the provider has no
	// local resident to look for.
	Resident      string
	RequiredBytes int64
	AllowReclaim  bool
}

// CapacityEvaluation is the broker's verdict on a footprint. ClaimID is the
// resident claim that already covers it, and is empty when the model is not
// loaded: the gateway holds no claim of its own.
type CapacityEvaluation struct {
	Verdict         CapacityVerdict
	RequiredBytes   int64
	GrantedBytes    int64
	ReclaimRequired bool
	ClaimID         string
	Warnings        []string
}

// CapacityAdapter consults the platform capacity broker for local-route
// eligibility. It is a seam: production wires BrokerCapacityAdapter (in-process
// reads of the shared capacity ledger), tests wire a fake. A nil adapter
// disables capacity gating entirely - local routes proceed exactly as before.
type CapacityAdapter interface {
	// Plan reports whether a local route of req.RequiredBytes fits, holding
	// nothing. The resource that serves the model takes its own claim when it
	// loads the model, so a plan that fits is not a reservation. An operational
	// error (broker unavailable) is returned so the caller can degrade to
	// unknown.
	Plan(ctx context.Context, req CapacityRequest) (CapacityEvaluation, error)
}

// CapacityBroker is the part of the shared host capacity broker the gateway
// reads. Production passes a capacity.HostBroker; tests inject a fake.
type CapacityBroker interface {
	Probe(context.Context, sharedcapacity.Work) (sharedcapacity.Verdict, error)
	ActiveClaims(ctx context.Context, ownerID string) ([]sharedcapacity.ClaimInfo, error)
}

const (
	// capacityTierReclaim and capacityTierNoReclaim are the tiers the request's
	// reclaim permission selects: a request that allows reclaim asks as a
	// service and may step idle lower-tier claims down; every other request asks
	// as batch and takes only capacity that is already free.
	capacityTierReclaim   = "service"
	capacityTierNoReclaim = "batch"
	// residentOwnerKind and residentResourceKind pick a resident's claim out of
	// the ledger: held by a resource, in GPU memory.
	residentOwnerKind    = "resource"
	residentResourceKind = "vram"
)

// BrokerCapacityAdapter plans local-route footprints in-process against the
// shared capacity ledger. It never probes GPU or RAM directly and never holds
// a claim: the gateway does not load models, so it has nothing to reserve. A
// resource that serves the model holds the claim for what is loaded, and a
// footprint that model already holds is covered by it; any other footprint is
// asked of the broker as a dry run.
type BrokerCapacityAdapter struct {
	Broker CapacityBroker
	// GPUUUID names the device the footprint is asked of. Empty selects the
	// only GPU; a host with several must name one.
	GPUUUID string
}

// NewBrokerCapacityAdapter wraps a broker for route planning.
func NewBrokerCapacityAdapter(broker CapacityBroker) *BrokerCapacityAdapter {
	return &BrokerCapacityAdapter{Broker: broker}
}

func (a *BrokerCapacityAdapter) Plan(ctx context.Context, req CapacityRequest) (CapacityEvaluation, error) {
	unknown := CapacityEvaluation{Verdict: CapacityUnknown, RequiredBytes: req.RequiredBytes}
	if a == nil || a.Broker == nil {
		return unknown, errors.New("capacity plan: no broker")
	}
	if claim, err := a.resident(ctx, req); err != nil {
		return unknown, err
	} else if claim != nil {
		return CapacityEvaluation{Verdict: CapacityFit, RequiredBytes: req.RequiredBytes, GrantedBytes: claim.AmountBytes, ClaimID: claim.ClaimID}, nil
	}
	tier := capacityTierNoReclaim
	if req.AllowReclaim {
		tier = capacityTierReclaim
	}
	verdict, err := a.Broker.Probe(ctx, sharedcapacity.Work{
		OwnerID: req.OwnerID, Tier: tier, NoReclaim: !req.AllowReclaim,
		Demand: sharedcapacity.Demand{VRAMBytes: req.RequiredBytes, GPUUUID: a.GPUUUID},
	})
	if err != nil {
		return unknown, fmt.Errorf("capacity plan: %w", err)
	}
	return evaluationOf(verdict, req), nil
}

// resident returns the live VRAM claim of the resource that serves the model
// when it already holds the footprint, or nil. A model that is loaded is
// counted in the host's observed VRAM, so asking the broker for it again
// would count it twice.
func (a *BrokerCapacityAdapter) resident(ctx context.Context, req CapacityRequest) (*sharedcapacity.ClaimInfo, error) {
	if strings.TrimSpace(req.Resident) == "" {
		return nil, nil
	}
	claims, err := a.Broker.ActiveClaims(ctx, req.Resident)
	if err != nil {
		return nil, fmt.Errorf("capacity plan: read %s claims: %w", req.Resident, err)
	}
	for _, claim := range claims {
		if claim.OwnerKind == residentOwnerKind && claim.ResourceKind == residentResourceKind && claim.AmountBytes >= req.RequiredBytes {
			return &claim, nil
		}
	}
	return nil, nil
}

// evaluationOf names the broker's dry-run answer in the route vocabulary. A
// grant that needs idle claims stepped down is reclaim_required when the host
// enforces reclaim and advisory_reclaim_unavailable when it only reports it;
// every other refusal is insufficient capacity.
func evaluationOf(verdict sharedcapacity.Verdict, req CapacityRequest) CapacityEvaluation {
	eval := CapacityEvaluation{Verdict: CapacityInsufficient, RequiredBytes: req.RequiredBytes}
	if verdict.Kind != "grant" && verdict.Kind != "degrade" {
		return eval
	}
	eval.GrantedBytes = req.RequiredBytes
	switch {
	case verdict.ReclaimBytes <= 0:
		eval.Verdict = CapacityFit
	case verdict.Reclaims():
		eval.Verdict, eval.ReclaimRequired = CapacityReclaimRequired, true
	default:
		eval.Verdict = CapacityAdvisoryReclaimUnavailable
	}
	return eval
}

// capacityRequirementBytes resolves the local footprint a request declares.
// Source of truth is explicit request metadata (a caller-declared constraint) —
// never inferred from model names. Accepted keys, first match wins. A zero
// result means "no declared footprint" → capacity is reported as unknown, not
// enforced.
func capacityRequirementBytes(metadata map[string]string) int64 {
	for _, key := range []string{"required_vram_bytes", "local_vram_bytes", "required_bytes"} {
		if raw, ok := metadata[key]; ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

// requestCapacityRequirementBytes prefers the typed caller constraint. The
// metadata fallback preserves compatibility with clients predating the typed
// field; model identity is never used to guess a footprint.
func requestCapacityRequirementBytes(req *sharedv1.GatewayRequest) int64 {
	if req == nil {
		return 0
	}
	if req.GetRequiredVramBytes() > 0 {
		return req.GetRequiredVramBytes()
	}
	return capacityRequirementBytes(req.GetMetadata())
}
