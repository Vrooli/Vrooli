// Package channels names the communications channels Vrooli Mail owns. Email
// (Gmail) is channel #1 and phone/messages is channel #2. This is an
// incremental (strangler) seam: the existing email path is described here, not
// re-implemented, so every email behavior and test is preserved while a second
// channel attaches beside it.
package channels

import (
	"context"
	"sort"
)

// Kind identifies a communications channel.
type Kind string

const (
	KindEmail Kind = "email"
	KindPhone Kind = "phone"
)

// Valid reports whether the kind is one this capability knows.
func (k Kind) Valid() bool { return k == KindEmail || k == KindPhone }

// Capability is one thing a channel can do. It mirrors the operations persona
// addresses over its adapter seam (check/retrieve/send) plus inbound ingest.
type Capability string

const (
	CapRead   Capability = "read"
	CapCode   Capability = "code"
	CapSend   Capability = "send"
	CapIngest Capability = "ingest"
)

// Platform names a phone platform the channel can receive from.
const (
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
)

// Descriptor describes one channel kind: what it is, which provider backs it,
// what it can do, and (for phone) which platforms feed it.
type Descriptor struct {
	Kind         Kind
	Label        string
	Provider     string
	Capabilities []Capability
	Platforms    []string
}

// Registry is the set of channels the capability offers.
type Registry struct {
	descriptors map[Kind]Descriptor
	order       []Kind
}

// NewRegistry builds a registry from descriptors, preserving order.
func NewRegistry(descriptors ...Descriptor) *Registry {
	r := &Registry{descriptors: make(map[Kind]Descriptor, len(descriptors))}
	for _, d := range descriptors {
		if _, ok := r.descriptors[d.Kind]; !ok {
			r.order = append(r.order, d.Kind)
		}
		r.descriptors[d.Kind] = d
	}
	return r
}

// Default is the registry for the shipped channels: email first, phone second.
func Default() *Registry {
	return NewRegistry(
		Descriptor{
			Kind:         KindEmail,
			Label:        "Email",
			Provider:     "gmail",
			Capabilities: []Capability{CapRead, CapCode, CapSend},
		},
		Descriptor{
			Kind:         KindPhone,
			Label:        "Phone messages",
			Provider:     "phone",
			Capabilities: []Capability{CapRead, CapCode, CapIngest},
			Platforms:    []string{PlatformIOS, PlatformAndroid},
		},
	)
}

// Get returns the descriptor for a kind.
func (r *Registry) Get(kind Kind) (Descriptor, bool) {
	d, ok := r.descriptors[kind]
	return d, ok
}

// All returns every descriptor in registration order.
func (r *Registry) All() []Descriptor {
	out := make([]Descriptor, 0, len(r.order))
	for _, kind := range r.order {
		out = append(out, r.descriptors[kind])
	}
	return out
}

// Kinds returns every registered kind in registration order.
func (r *Registry) Kinds() []Kind { return append([]Kind(nil), r.order...) }

// Supports reports whether a channel advertises a capability.
func (r *Registry) Supports(kind Kind, capability Capability) bool {
	d, ok := r.descriptors[kind]
	if !ok {
		return false
	}
	for _, c := range d.Capabilities {
		if c == capability {
			return true
		}
	}
	return false
}

// SetupStatus is the per-channel guided-setup contract. It mirrors the JSON
// the /api/v1/channels/setup/status endpoint publishes so callers can share
// one type.
type SetupStatus struct {
	Platform          string      `json:"platform"`
	Steps             []SetupStep `json:"steps"`
	MessagesSignedIn  bool        `json:"messages_signed_in"`
	ForwardingEnabled bool        `json:"forwarding_enabled"`
	FDAGranted        bool        `json:"fda_granted"`
	LastMessageAt     int64       `json:"last_message_at"`
	Ready             bool        `json:"ready"`
}

// SetupStep is one guided-setup step. Status is one of done|todo|blocked.
type SetupStep struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// SetupStatusSource answers the guided-setup status for one channel kind.
// Email has no guided setup today, so it is not implemented by every channel.
type SetupStatusSource interface {
	SetupStatus(ctx context.Context, kind Kind, platform string) (SetupStatus, error)
}

// SortedKinds returns the registered kinds in a stable order.
func (r *Registry) SortedKinds() []Kind {
	out := r.Kinds()
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
