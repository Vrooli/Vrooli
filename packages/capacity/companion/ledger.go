package companion

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
)

// Ledger is the host capacity ledger as a resident resource sees it: the
// claims it owns, and the five things it does to them. Each call is the same
// operation `vrooli capacity list|claim|heartbeat|release|activity` runs, made
// in this process, so keeping a claim alive costs no subprocess.
//
// Every method returns an error rather than guessing, and every caller treats
// one as "could not tell": a ledger outage must never stop the resource.
type Ledger interface {
	// ActiveClaims lists the live claims of one owner.
	ActiveClaims(ctx context.Context, owner string) ([]LedgerClaim, error)
	// Claim records what the resource holds, taking only capacity that is
	// already free. It is an observation, not a request, so it never displaces
	// another owner and the claim is recorded even when the host is full.
	Claim(ctx context.Context, request ClaimRequest) (LedgerClaim, error)
	// Heartbeat renews a claim at its current generation. A generation another
	// writer has since moved on fails with ErrStaleGeneration.
	Heartbeat(ctx context.Context, claimID string, generation int64) (LedgerClaim, error)
	// Release ends a claim.
	Release(ctx context.Context, claimID string) (LedgerClaim, error)
	// Activity sets the work-owner's activity state. Generation zero means the
	// current one: the work-owner is the truth source for its own activity, so
	// last writer wins.
	Activity(ctx context.Context, claimID string, generation int64, state string) (LedgerClaim, error)
}

// ErrStaleGeneration is a generation-guarded call that lost a race to another
// writer. It is a lost race, not a changed claim: read the claim again.
var ErrStaleGeneration = engine.ErrStaleGeneration

// ClaimRequest is one resident claim to record.
type ClaimRequest struct {
	Owner         string
	ResourceKind  string
	GPUIndex      int
	Preferred     int64
	Floor         int64
	Priority      string
	Protected     bool
	YieldWhenIdle bool
	IdleGrace     time.Duration
	IdleUnloadTTL time.Duration
	// Profile is the declared degrade ladder, as JSON.
	Profile string
}

// HostLedger is the shared ledger connection of a long-running resource
// process. It opens on first use, so a resource that starts while the ledger is
// unavailable reports nothing until it is, and stays open so every call shares
// one connection. The zero value is the host ledger. Close it at shutdown:
// a closed ledger stays closed, so a late report from a goroutine that outlived
// its owner fails instead of reopening the database.
type HostLedger struct {
	// DBPath selects the ledger. Empty is the shared host ledger.
	DBPath string
	// Source, Attributor and Clock replace the host's sensing, GPU-process
	// attribution and clock. Nil is production; tests inject fixtures.
	Source     engine.CapacitySource
	Attributor engine.Attributor
	Clock      func() time.Time

	// mu serializes every ledger call of the process: heartbeats and activity
	// reports arrive from different goroutines and share one connection.
	mu     sync.Mutex
	store  *engine.SQLiteStore
	closed bool
}

var _ Ledger = (*HostLedger)(nil)

// sharedStore lends the one open connection to a service call that closes what
// it opens.
type sharedStore struct{ *engine.SQLiteStore }

func (sharedStore) Close() error { return nil }

type clockFunc func() time.Time

func (c clockFunc) Now() time.Time { return c() }

// do runs one ledger call against the shared connection, opening it first.
func (h *HostLedger) do(ctx context.Context, call func(capacityapp.Service) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return ErrLedgerClosed
	}
	if h.store == nil {
		config := engine.Config{DBPath: h.DBPath}
		if h.Clock != nil {
			config.Clock = clockFunc(h.Clock)
		}
		opened, err := engine.NewSQLiteStore(ctx, config)
		if err != nil {
			return fmt.Errorf("open capacity ledger: %w", err)
		}
		h.store = opened
	}
	store := h.store
	return call(capacityapp.Service{
		OpenStore: func(context.Context) (capacityapp.Store, error) { return sharedStore{store}, nil },
		Source:    h.Source, Attributor: h.Attributor, Clock: h.Clock,
	})
}

// ErrNoLedger is an observation made with no ledger configured. It is a wiring
// error, reported rather than read as "holds nothing".
var ErrNoLedger = errors.New("capacity companion: no ledger is configured")

// ErrLedgerClosed is any call made on a HostLedger after Close.
var ErrLedgerClosed = errors.New("capacity ledger is closed")

// Close releases the ledger connection for good.
func (h *HostLedger) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.store == nil {
		return nil
	}
	err := h.store.Close()
	h.store = nil
	return err
}

// ActiveClaims implements Ledger.
func (h *HostLedger) ActiveClaims(ctx context.Context, owner string) ([]LedgerClaim, error) {
	var claims []LedgerClaim
	err := h.do(ctx, func(service capacityapp.Service) error {
		listed, err := service.List(ctx, capacityapp.ListRequest{OwnerID: owner, ActiveOnly: true})
		for _, view := range listed.Claims {
			claims = append(claims, claimOf(view))
		}
		return err
	})
	return claims, err
}

// Claim implements Ledger.
func (h *HostLedger) Claim(ctx context.Context, request ClaimRequest) (LedgerClaim, error) {
	claim := capacityapp.ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: request.Owner, ResourceKind: request.ResourceKind,
		PreferredBytes: request.Preferred, FloorBytes: request.Floor, PriorityTier: request.Priority,
		NoReclaim: true, Protected: request.Protected, YieldWhenIdle: request.YieldWhenIdle,
		IdleGrace: request.IdleGrace, IdleUnloadTTL: request.IdleUnloadTTL, ProfileJSON: request.Profile,
	}
	if request.ResourceKind == engine.ResourceKindVRAM {
		claim.GPUIndex = &request.GPUIndex
	}
	var recorded LedgerClaim
	err := h.do(ctx, func(service capacityapp.Service) error {
		out, err := service.Claim(ctx, claim)
		recorded = claimOf(out.Claim)
		return err
	})
	return recorded, err
}

// Heartbeat implements Ledger.
func (h *HostLedger) Heartbeat(ctx context.Context, claimID string, generation int64) (LedgerClaim, error) {
	return h.mutate(ctx, func(service capacityapp.Service) (capacityapp.ClaimView, error) {
		return service.Heartbeat(ctx, capacityapp.Ref{ClaimID: claimID, Generation: generation})
	})
}

// SetResidentDemand is the synchronous admission boundary used only by private
// single-model activity edges. It shares the reporter's ledger connection, but
// an error on the active path prevents forwarding the request.
func (h *HostLedger) SetResidentDemand(ctx context.Context, resource string, active bool) (engine.ResidentDemandResult, error) {
	var result engine.ResidentDemandResult
	err := h.do(ctx, func(capacityapp.Service) error {
		var err error
		result, err = engine.SetResidentDemand(ctx, h.store, resource, active, engine.AdmitOptions{
			Source: h.Source, Attributor: h.Attributor, Clock: h.Clock,
		})
		return err
	})
	return result, err
}

// Release implements Ledger.
func (h *HostLedger) Release(ctx context.Context, claimID string) (LedgerClaim, error) {
	return h.mutate(ctx, func(service capacityapp.Service) (capacityapp.ClaimView, error) {
		return service.Release(ctx, capacityapp.Ref{ClaimID: claimID})
	})
}

// Activity implements Ledger.
func (h *HostLedger) Activity(ctx context.Context, claimID string, generation int64, state string) (LedgerClaim, error) {
	return h.mutate(ctx, func(service capacityapp.Service) (capacityapp.ClaimView, error) {
		return service.Activity(ctx, capacityapp.Ref{ClaimID: claimID, Generation: generation, State: state})
	})
}

func (h *HostLedger) mutate(ctx context.Context, call func(capacityapp.Service) (capacityapp.ClaimView, error)) (LedgerClaim, error) {
	var claim LedgerClaim
	err := h.do(ctx, func(service capacityapp.Service) error {
		view, err := call(service)
		claim = claimOf(view)
		return err
	})
	return claim, err
}

func claimOf(view capacityapp.ClaimView) LedgerClaim {
	return LedgerClaim{
		ClaimID: view.ClaimID, OwnerID: view.OwnerID, OwnerKind: view.OwnerKind, ResourceKind: view.ResourceKind,
		GPUIndex: view.GPUIndex, AmountBytes: view.AmountBytes, ObservedBytes: view.ObservedBytes,
		Generation: view.Generation, Status: view.Status, ActivityState: view.ActivityState,
		YieldWhenIdle: view.YieldWhenIdle, IdleGrace: view.IdleGrace, IdleUnloadTTL: view.IdleUnloadTTL,
	}
}

func isStaleGeneration(err error) bool { return errors.Is(err, ErrStaleGeneration) }

// ResidentFootprint is the observation of a resource whose process is admitted
// elsewhere and holds what it loaded at start: the footprint its own active
// claim says it holds. The host's measurement wins when it has produced one; a
// claim the host has not measured yet keeps its own amount, so the reservation
// stays alive without a measurement being invented. held says whether a claim
// exists at all: no claim is a zero footprint, and an unreadable ledger is an
// error, never a zero, or the shared loop would release a live reservation.
func ResidentFootprint(ctx context.Context, ledger Ledger, resource, kind string, gpu int) (footprint Footprint, held bool, err error) {
	if ledger == nil {
		return Footprint{}, false, ErrNoLedger
	}
	claims, err := ledger.ActiveClaims(ctx, resource)
	if err != nil {
		return Footprint{}, false, err
	}
	claim, err := selectActiveClaim(claims, resource, resourceKind(kind), gpu)
	if err != nil || claim == nil {
		return Footprint{}, false, err
	}
	if claim.ObservedBytes > 0 {
		return Footprint{Bytes: claim.ObservedBytes}, true, nil
	}
	return Footprint{Bytes: claim.AmountBytes}, true, nil
}
