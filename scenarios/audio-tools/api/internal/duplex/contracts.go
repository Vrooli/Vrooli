// Package duplex owns full-duplex conversation sessions: the local
// capture-to-speech chain, the hosted realtime adapter, and admission through
// the shared consent, capacity and wallet contracts.
//
// The package is engine-agnostic. It normalizes every route to one Provider
// seam so the coordinator, session bus, barge-in handling and turn metrics are
// identical for local and hosted conversations. No provider choice falls back
// silently; hosted routes are explicit ceiling selections and are always
// reserved and authorized before any provider socket is opened.
package duplex

import (
	"context"
	"errors"
	"fmt"
	hostedadmission "github.com/vrooli/api-core/hostedadmission"
	"strings"
	"time"

	"audio-tools/internal/session"
)

var (
	ErrUnknownRoute          = errors.New("audio-tools/duplex: unknown conversation route")
	ErrRouteUnavailable      = errors.New("audio-tools/duplex: conversation route is unavailable")
	ErrProviderMismatch      = errors.New("audio-tools/duplex: provider or model does not match the selected route")
	ErrNilProvider           = errors.New("audio-tools/duplex: provider is nil")
	ErrNilContext            = errors.New("audio-tools/duplex: context is nil")
	ErrNilAdmission          = errors.New("audio-tools/duplex: hosted route requires admission")
	ErrReservationRequired   = errors.New("audio-tools/duplex: admission must return a spend reservation")
	ErrConsentRevalidatorReq = errors.New("audio-tools/duplex: provider requires active consent revalidation")
	ErrSessionClosed         = errors.New("audio-tools/duplex: session is closed")
	ErrTransportRange        = errors.New("audio-tools/duplex: local transport is outside the session ledger range")
)

// RouteKind separates the free local chain from explicit hosted ceilings.
type RouteKind string

const (
	RouteLocal  RouteKind = "local"
	RouteHosted RouteKind = "hosted"
)

// Route is one selectable conversation route. Default is true only for the
// local chain; hosted routes are ceilings selected explicitly.
type Route struct {
	ID               string    `json:"id"`
	ProviderID       string    `json:"provider_id"`
	ModelID          string    `json:"model_id"`
	Kind             RouteKind `json:"kind"`
	Label            string    `json:"label"`
	Default          bool      `json:"default"`
	Ceiling          bool      `json:"ceiling"`
	Configured       bool      `json:"configured"`
	RequiresConsent  bool      `json:"requires_consent"`
	RequiresWallet   bool      `json:"requires_wallet"`
	RequiresCapacity bool      `json:"requires_capacity"`
	MinBudgetMicros  uint64    `json:"min_budget_micros,omitempty"`
	MaxBudgetMicros  uint64    `json:"max_budget_micros,omitempty"`
}

// Registration binds a route's exact identity to its adapter. Production and
// qualification use the same route declarations and differ only in delivery.
func (r Route) Registration(provider Provider) ProviderRegistration {
	return ProviderRegistration{ProviderID: r.ProviderID, ModelID: r.ModelID, Provider: provider}
}

func (c *LocalChain) Route() Route {
	return Route{ID: "local", ProviderID: c.ProviderID(), ModelID: c.ModelID(), Kind: RouteLocal, Label: "Local chain", Default: true}
}

func (a *RealtimeAdapter) Route(label string, maxBudgetMicros uint64) Route {
	return Route{ID: a.ProviderID, ProviderID: a.ProviderID, ModelID: a.Model, Kind: RouteHosted,
		Label: label, Ceiling: true, MinBudgetMicros: 1000, MaxBudgetMicros: maxBudgetMicros}
}

// Request describes one conversation request after route selection. The
// local route ignores RemoteAllowed and BudgetMicros; hosted routes fail
// closed unless every admission field is present.
type Request struct {
	RouteID        string
	ProviderID     string
	Model          string
	Voice          string
	Language       string
	Instructions   string
	RemoteAllowed  bool
	Consent        bool
	ConsentReceipt string
	BudgetMicros   uint64

	// ResumeSessionID asks a mounted transport to reattach an existing
	// conversation instead of starting a new provider session.
	ResumeSessionID string
}

// Event is emitted by a provider as conversation progresses. Err terminates
// the provider stream; otherwise Value carries one typed session event.
type Event struct {
	Value session.SessionEvent
	Err   error
}

// Sink receives provider events. Implementations must be safe for concurrent
// calls and must not retain mutable event buffers after Emit returns.
type Sink interface {
	Emit(Event)
}

// Provider opens one full-duplex conversation on its route.
type Provider interface {
	Open(ctx context.Context, request Request, sink Sink) (Connection, error)
}

// Connection is the bidirectional live channel for one provider session.
type Connection interface {
	SendAudio(ctx context.Context, frame session.AudioFrame) error
	SendText(ctx context.Context, text string) error
	Cancel(ctx context.Context, reason session.BargeInReason, eventID string) error
	Close() error
}

// UsageReporter is implemented by providers that can report terminal usage.
type UsageReporter interface {
	Usage() ProviderUsage
}

// ProviderUsage is the provider's measured terminal usage for spend settlement.
type ProviderUsage = hostedadmission.ProviderUsage

// ProviderRegistration binds a route to its runtime adapter.
type ProviderRegistration struct {
	ProviderID string
	Provider   Provider
	ModelID    string
}

// ProviderRegistry resolves exact provider IDs without fallback.
type ProviderRegistry struct {
	providers map[string]ProviderRegistration
}

func NewProviderRegistry(registrations ...ProviderRegistration) (*ProviderRegistry, error) {
	providers := make(map[string]ProviderRegistration, len(registrations))
	for _, reg := range registrations {
		reg.ProviderID = strings.TrimSpace(reg.ProviderID)
		if reg.ProviderID == "" || reg.Provider == nil {
			return nil, errors.New("audio-tools/duplex: provider registration requires a provider id and adapter")
		}
		if _, exists := providers[reg.ProviderID]; exists {
			return nil, fmt.Errorf("audio-tools/duplex: duplicate provider id %q", reg.ProviderID)
		}
		providers[reg.ProviderID] = reg
	}
	return &ProviderRegistry{providers: providers}, nil
}

func (r *ProviderRegistry) Resolve(providerID string) (ProviderRegistration, bool) {
	if r == nil {
		return ProviderRegistration{}, false
	}
	registration, ok := r.providers[strings.TrimSpace(providerID)]
	return registration, ok
}

// Admission is the shared consent, capacity and wallet boundary in front of
// hosted routes. Implementations must resolve the exact provider/model pair,
// verify the source-bound consent receipt, admit capacity, and reserve spend
// before any provider connection is opened.
type Admission interface {
	Authorize(ctx context.Context, request Request) error
}

// ReservingAdmission atomically authorizes and reserves spend.
type ReservingAdmission interface {
	Admission
	Reserve(ctx context.Context, request Request) (Reservation, error)
}

// Reservation is a bounded hold against the shared wallet. Dispatch must be
// authorized before provider contact; settling records measured usage;
// retaining uncertain preserves a hold when provider usage cannot be proven.
type Reservation interface {
	OperationID() string
	Dispatch(ctx context.Context) error
	Settle(ctx context.Context, usage ProviderUsage) error
	RetainUncertain(ctx context.Context) error
	Release(ctx context.Context) error
}

// ActiveConsentRequirement reports whether a route's provider declares active
// session revalidation.
type ActiveConsentRequirement interface {
	RequiresActiveConsentRevalidation(Request) bool
}

// ActiveConsentAdmission rechecks revocable consent during a live session.
type ActiveConsentAdmission interface {
	RevalidateConsent(ctx context.Context, request Request) error
}

// CapabilityIdentity reports the process-wide identity used by requests.
type CapabilityIdentity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

const (
	localSampleRate = 16000
	localFrameMs    = 20
	localFrameBytes = localSampleRate / 1000 * localFrameMs * 2
)

func waitMillis(ctx context.Context, ms int) error {
	if ms <= 0 {
		return nil
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
