package benchmarks

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/packages/capacity"
)

// LocalVLMReservationRequest describes the resource footprint one managed
// local VLM server asks the host capacity broker to reserve.
type LocalVLMReservationRequest struct {
	Port       int
	MinFreeMiB int
	ModelBlob  string
}

// LocalVLMReservation is the renewable VRAM claim held while the managed
// llama-server runs. Release must be idempotent so stop/shutdown retries are
// safe.
type LocalVLMReservation interface {
	ClaimID() string
	AmountBytes() int64
	GPU() string
	Release(ctx context.Context) error
}

// LocalVLMReservationContext exposes the lease context when the reservation
// is backed by a renewing capacity scope. The context is cancelled if lease
// renewal is lost, so a supervisor can stop its worker before it runs
// unaccounted. Reservations without renewal may omit it.
type LocalVLMReservationContext interface {
	Context() context.Context
}

// LocalVLMArbiter admits and owns one local VLM reservation through the shared
// host capacity ledger. A refusal must leave no server process running.
type LocalVLMArbiter interface {
	AdmitLocalVLM(ctx context.Context, request LocalVLMReservationRequest) (LocalVLMReservation, error)
}

// CapacityLocalVLMArbiter integrates the managed local VLM server with the
// shared host capacity broker. It requests a service-tier, no-reclaim VRAM
// claim sized to the declared minimum free GPU requirement and keeps the
// renewable scope alive for the lifetime of the server process.
type CapacityLocalVLMArbiter struct {
	OwnerID string
}

func (a *CapacityLocalVLMArbiter) AdmitLocalVLM(ctx context.Context, request LocalVLMReservationRequest) (LocalVLMReservation, error) {
	mib := request.MinFreeMiB
	if mib <= 0 {
		mib = defaultLocalVLMMinFreeMiB
	}
	bytes := int64(mib) * 1024 * 1024
	owner := ""
	if a != nil {
		owner = strings.TrimSpace(a.OwnerID)
	}
	if owner == "" {
		owner = fmt.Sprintf("device-control:local-vlm:%d", request.Port)
	}
	work := capacity.Work{
		OwnerID: owner, Tier: "service", NoReclaim: true,
		Demand: capacity.Demand{VRAMBytes: bytes},
	}
	scope, err := capacity.AcquireScoped(context.Background(), work)
	if err != nil {
		var unavailable *capacity.UnavailableError
		if errors.As(err, &unavailable) {
			return nil, fmt.Errorf("shared capacity refused local vlm VRAM reservation: %s: %s", unavailable.Verdict.Kind, unavailable.Verdict.Reason)
		}
		return nil, fmt.Errorf("admit local vlm VRAM reservation: %w", err)
	}
	reservation := &capacityLocalVLMReservation{scope: scope, amountBytes: bytes}
	if lease := scope.Lease(); lease != nil {
		if claimed, ok := lease.(capacity.ClaimedLease); ok {
			for _, claim := range claimed.Claims() {
				if claim.ResourceKind == "vram" {
					reservation.claimID = claim.ID
					reservation.amountBytes = claim.AmountBytes
				}
			}
		}
		if gpuLease, ok := lease.(capacity.GPULease); ok {
			identity := gpuLease.Identity()
			reservation.gpu = strings.TrimSpace(identity.UUID)
			if reservation.gpu == "" {
				reservation.gpu = fmt.Sprintf("gpu-%d", identity.Index)
			}
		}
		if reporter, ok := lease.(capacity.ActivityReporter); ok {
			_ = reporter.ReportActivity(context.Background(), true)
		}
	}
	if reservation.claimID == "" {
		_ = scope.Release(context.Background())
		return nil, fmt.Errorf("shared capacity admitted local vlm without a VRAM claim id")
	}
	return reservation, nil
}

type capacityLocalVLMReservation struct {
	scope       *capacity.Scope
	claimID     string
	amountBytes int64
	gpu         string
}

func (r *capacityLocalVLMReservation) ClaimID() string    { return r.claimID }
func (r *capacityLocalVLMReservation) AmountBytes() int64 { return r.amountBytes }
func (r *capacityLocalVLMReservation) GPU() string        { return r.gpu }

func (r *capacityLocalVLMReservation) Context() context.Context {
	if r == nil || r.scope == nil {
		return context.Background()
	}
	return r.scope.Context()
}

func (r *capacityLocalVLMReservation) Release(ctx context.Context) error {
	if r == nil || r.scope == nil {
		return nil
	}
	if err := r.scope.Release(ctx); err != nil {
		return err
	}
	r.scope = nil
	return nil
}
