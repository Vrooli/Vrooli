package substrate

import (
	"context"
	"sort"
)

// GuestRequest asks a provider to boot a disposable guest on the substrate it
// realizes. Options are provider-defined key/value hints; a provider ignores an
// unknown option rather than failing, so a caller may pass a superset.
type GuestRequest struct {
	Kind    SubstrateKind     `json:"kind"`
	Profile string            `json:"profile,omitempty"`
	Options map[string]string `json:"options,omitempty"`
	Machine Machine           `json:"-"`
	Plan    LaunchPlan        `json:"-"`
}

// Guest is a running guest owned by its caller. Close releases every resource
// the launch created and must be safe to call more than once. Metadata carries
// provider-safe coordinates (never secrets) needed to address the guest, for
// example a private ADB server port.
type Guest struct {
	Kind     SubstrateKind     `json:"kind"`
	Profile  string            `json:"profile,omitempty"`
	Serial   string            `json:"serial,omitempty"`
	Endpoint string            `json:"endpoint,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	// Plan is the machine-derived launch decision the provider used, so a
	// caller can record why these flags were chosen rather than guess. It is nil
	// for a guest whose provider does not publish a plan.
	Plan *LaunchPlan `json:"plan,omitempty"`
	// Done is closed when the guest stops on its own (crash, timeout, external
	// shutdown). It is nil for a guest whose only termination is Close, so a
	// caller that needs to react to an unexpected end watches it without
	// polling and a simple provider leaves it unset.
	Done <-chan struct{} `json:"-"`
	// Close releases every resource the launch created and is safe to call more
	// than once.
	Close func(context.Context) error `json:"-"`
}

// ProviderDeclaration describes a provider's reach before any launch. Installed
// is a presence fact, not a capability claim.
type ProviderDeclaration struct {
	Kind      SubstrateKind `json:"kind"`
	Provider  string        `json:"provider"`
	Installed bool          `json:"installed"`
	Reason    string        `json:"reason,omitempty"`
}

// Provider realizes one execution substrate on this machine. It is the typed
// boundary that replaces a hard-coded process invocation, so a second backend
// for the same substrate (a container runtime, a cloud farm) can be added
// without touching the control plane that consumes it.
type Provider interface {
	// Kind is the execution substrate this provider realizes.
	Kind() SubstrateKind
	// Describe reports presence without launching anything.
	Describe(context.Context) ProviderDeclaration
	// Launch boots one guest. The caller owns Close.
	Launch(context.Context, GuestRequest) (Guest, error)
}

var registeredProviders = map[SubstrateKind][]Provider{}

// RegisterProvider adds p for its declared kind. It is intended for an
// implementing package's init function. A repeated registration of the same
// provider value is ignored so re-initialisation in tests stays deterministic.
func RegisterProvider(p Provider) {
	if p == nil {
		return
	}
	kind := p.Kind()
	if kind == "" {
		return
	}
	for _, existing := range registeredProviders[kind] {
		if existing == p {
			return
		}
	}
	registeredProviders[kind] = append(registeredProviders[kind], p)
}

// ProvidersFor returns the providers that realize the given substrate kind.
func ProvidersFor(kind SubstrateKind) []Provider {
	return append([]Provider(nil), registeredProviders[kind]...)
}

// ProviderCheck is the conformance verdict for one provider: the same
// fail-closed discipline the strategy contract applies to a declaration, here
// applied to the thing that realizes a substrate.
type ProviderCheck struct {
	Provider string        `json:"provider"`
	Kind     SubstrateKind `json:"kind"`
	OK       bool          `json:"ok"`
	Problems []string      `json:"problems,omitempty"`
}

// VerifyProvider checks a provider against the catalogue: it must realize a
// known substrate kind and describe itself consistently. A provider that names
// an unknown kind could never be matched by the resolver, so it fails closed
// here rather than resolving to a silent gap at placement time.
func VerifyProvider(ctx context.Context, p Provider) ProviderCheck {
	check := ProviderCheck{Kind: p.Kind(), OK: true}
	declaration := p.Describe(ctx)
	check.Provider = declaration.Provider
	if p.Kind() == "" {
		check.fail("provider declares no substrate kind")
	} else if _, known := Lookup(p.Kind()); !known {
		check.fail("provider declares unknown substrate kind " + string(p.Kind()))
	}
	if declaration.Kind != p.Kind() {
		check.fail("describe kind " + string(declaration.Kind) + " does not match Kind() " + string(p.Kind()))
	}
	if declaration.Provider == "" {
		check.fail("provider has no name")
	}
	return check
}

func (c *ProviderCheck) fail(problem string) {
	c.OK = false
	c.Problems = append(c.Problems, problem)
}

// Providers returns every registered provider in stable catalogue order, so a
// probe or a report is deterministic.
func Providers() []Provider {
	kinds := make([]SubstrateKind, 0, len(registeredProviders))
	for kind := range registeredProviders {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool {
		if Preference(kinds[i]) != Preference(kinds[j]) {
			return Preference(kinds[i]) < Preference(kinds[j])
		}
		return kinds[i] < kinds[j]
	})
	out := make([]Provider, 0)
	for _, kind := range kinds {
		out = append(out, registeredProviders[kind]...)
	}
	return out
}
