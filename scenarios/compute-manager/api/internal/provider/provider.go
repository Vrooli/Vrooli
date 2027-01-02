// Package provider owns the provider-neutral capacity boundary. Provider
// adapters expose only operations that survive cloud billing: create, describe,
// list and destroy. In particular, there is deliberately no stop or pause
// operation.
package provider

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

var (
	ErrCreateResponseLost  = errors.New("provider create response lost")
	ErrProviderUnavailable = errors.New("provider unavailable")
	// ErrOnboardingKey means the provider account would not take the SSH key
	// that lets Bridge reach a rented server. Nothing can join that server, so
	// nothing is rented.
	ErrOnboardingKey = errors.New("provider account refused the onboarding key")
)

type BillingFacts struct {
	RoundingUnit        time.Duration
	MinimumBillable     time.Duration
	StoppedStillBills   bool
	InboundCountsToward bool
}

// PriceFact is the catalogue-owned price observation consumed by spend
// admission. Monetary values are integer minor currency units per month
// (for example USD cents); server and IPv4 costs remain separate for audit.
type PriceFact struct {
	Provider      string    `json:"provider"`
	OfferID       string    `json:"offer_id"`
	Region        string    `json:"region"`
	Size          string    `json:"size"`
	Currency      string    `json:"currency"`
	ServerMinor   int64     `json:"server_minor_per_month"`
	IPv4Minor     int64     `json:"ipv4_minor_per_month"`
	TaxBasis      string    `json:"tax_basis"`
	SourceURL     string    `json:"source_url"`
	SourceVersion string    `json:"source_version"`
	ObservedAt    time.Time `json:"observed_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	// ProvenanceJSON is an optional, versioned source/conversion audit payload.
	// It is empty for catalogues whose monthly price is directly published.
	ProvenanceJSON        string `json:"price_provenance_json,omitempty"`
	ProvenanceFingerprint string `json:"price_provenance_fingerprint,omitempty"`
}

// PriceCatalogue is implemented by the provider catalogue owner. includeIPv4
// selects the catalogue's standalone IPv4 price component when applicable.
type PriceCatalogue interface {
	LookupPrice(context.Context, string, string, string, bool) (PriceFact, error)
}

type Spec struct {
	Region           string
	Size             string
	IPv4             bool
	Image            string
	UserData         string
	Memory           string
	CPUs             int
	SSHUser          string
	SSHPort          int
	Profile          string
	SSHAuthorizedKey string
	// AdoptedTarget is present only for the operator-owned adopted-vps source.
	// It contains non-secret target metadata. First-touch credentials never
	// enter this type or any provider-neutral persisted spec.
	AdoptedTarget *AdoptedTarget
	Tags          map[string]string
	// EndAt and SpendAtMost reach a provider that ends rentals by itself, in
	// the create call, so even a rental whose reply was lost still ends.
	EndAt       time.Time
	SpendAtMost *sharedv1.Money
}

type AdoptedTarget struct {
	Host        string
	User        string
	DisplayName string
}

type Instance struct {
	ID string
	// Name is what it is called at the provider.
	Name string
	// Hourly and Monthly are this server's own price when the provider states
	// it with the server, so a size no longer sold still has one. A separately
	// charged address is not in it.
	Hourly, Monthly *sharedv1.Money

	Region    string
	Size      string
	Image     string
	Address   string
	SSHUser   string
	SSHPort   int
	CreatedAt time.Time
	Tags      map[string]string

	// Made is what the create answer names besides the server: the one moment
	// nobody can have changed any of it. Only Create fills it in.
	Made []Resource
}

// IntentRecoveryRequest carries only facts already persisted with a manager
// intent. A provider may use these facts for exact, read-only reconciliation
// when its remote inventory cannot carry the manager's intent tag.
type IntentRecoveryRequest struct {
	IntentID       string
	IdempotencyKey string
	Provider       string
	Facts          map[string]string
}

// IntentRecoveryProvider reconciles one persisted intent by its exact target
// coordinates. It must not broaden to owner-wide inventory or create a target.
type IntentRecoveryProvider interface {
	RecoverIntent(context.Context, IntentRecoveryRequest) (Instance, bool, error)
}

type Provider interface {
	Name() string
	Facts() BillingFacts
	Create(context.Context, Spec) (Instance, error)
	Describe(context.Context, string) (Instance, error)
	List(context.Context) ([]Instance, error)
	Destroy(context.Context, string) error
}

// SnapshotResetProvider is an optional test-provider capability. Production
// cloud providers are not required to implement it; the shared lifecycle stays
// create/describe/list/destroy so snapshots cannot accidentally become an
// unpriced cloud operation.
type SnapshotResetProvider interface {
	Snapshot(context.Context, string, string) error
	Reset(context.Context, string, string) error
}

// Registry is the provider selection boundary. Consumers select by the
// stable adapter name and never depend on a concrete implementation.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
	primary   Provider
}

func NewRegistry(providers ...Provider) *Registry {
	r := &Registry{providers: make(map[string]Provider, len(providers))}
	for _, p := range providers {
		if p != nil {
			r.providers[p.Name()] = p
			if r.primary == nil {
				r.primary = p
			}
		}
	}
	return r
}

func (r *Registry) Register(p Provider) error {
	if r == nil || p == nil || p.Name() == "" {
		return fmt.Errorf("provider and provider name are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.providers == nil {
		r.providers = make(map[string]Provider)
	}
	if _, exists := r.providers[p.Name()]; exists {
		return fmt.Errorf("provider %q is already registered", p.Name())
	}
	r.providers[p.Name()] = p
	if r.primary == nil {
		r.primary = p
	}
	return nil
}

func (r *Registry) Primary() (Provider, error) {
	if r == nil {
		return nil, fmt.Errorf("provider registry is unavailable")
	}
	r.mu.RLock()
	p := r.primary
	r.mu.RUnlock()
	if p == nil {
		return nil, fmt.Errorf("provider registry has no primary")
	}
	return p, nil
}

// Names lists the registered providers in a stable order.
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.providers))
}

func (r *Registry) Get(name string) (Provider, error) {
	if r == nil {
		return nil, fmt.Errorf("provider registry is unavailable")
	}
	r.mu.RLock()
	p, ok := r.providers[name]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("provider %q is not registered", name)
	}
	return p, nil
}

// ErrInstanceNotFound is authoritative absence on an exact Describe only.
var ErrInstanceNotFound = errors.New("provider instance not found")

// DestroyAndVerify issues one deletion. An acknowledgement alone cannot
// close usage. A lost response can still be resolved by an exact read.
func DestroyAndVerify(ctx context.Context, p AbsenceVerifier, id string) error {
	if id == "" {
		return errors.New("missing provider instance ID")
	}
	destroyErr := p.Destroy(ctx, id)
	_, readErr := p.Describe(ctx, id)
	if errors.Is(readErr, ErrInstanceNotFound) {
		return nil
	}
	return errors.Join(errors.New("provider absence unconfirmed"), destroyErr, readErr)
}

// ContainerHost identifies a provider that rents containers, not whole
// computers. It says what is sold, not whether a rental can be reached: a
// container a workload can expose a port from and run a service in is joinable.
type ContainerHost interface {
	Provider
	RentsContainers()
}

// Unjoinable identifies a provider whose rentals Bridge cannot reach. Nothing
// in one runs a service, so a rental there would only cost money, and the
// engine refuses it before the press. Renting containers does not by itself
// mean a rental is unjoinable; a provider that lets a workload expose a port
// and run a service, as a decentralized lease does, is joinable.
type Unjoinable interface {
	Provider
	CannotJoin()
}

// LeaseHost identifies a provider whose rental is a lease on a workload the
// adapter provisions and sends, not a machine the provider images from a
// system. It is reached at an address and port like any other rental, but it
// owns no disk or address of its own to attach or leave behind, a closed lease
// leaves nothing behind, and its remote inventory carries no mark of ours, so a
// rental is attributed by persisted coordinates and never by a listing.
type LeaseHost interface {
	Provider
	RentsLeases()
}

// AbsenceVerifier identifies adapters whose exact Describe can distinguish
// resource absence from permission, routing and availability errors.
type AbsenceVerifier interface {
	Provider
	SupportsExactAbsence()
}
