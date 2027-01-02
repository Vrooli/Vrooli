package strategy

import "context"

// DiscoveredTarget is the transport-neutral result of one LAN service
// discovery. Adapters fill the fields their protocol exposes; control projects
// this value into its inventory/discovery response instead of importing a
// concrete adapter device snapshot.
type DiscoveredTarget struct {
	ID               string
	Serial           string
	Name             string
	Model            string
	Endpoint         string
	Address          string
	Service          string
	Port             int
	TXT              map[string]string
	IdentityKey      string
	IdentityKind     string
	PeerSHA256       string
	Transport        string
	Paired           bool
	PairingAvailable bool
}

// InventoryID is the stable discovery id of the target; an adapter supplies it
// at discovery time (for example android-tv:<identity> or google-cast:<id>).
func (t DiscoveredTarget) InventoryID() string { return t.ID }

// ServiceDiscoverer is implemented by transports that advertise DNS-SD
// services and can return discovered targets. DiscoveredServiceTypes returns
// the declared mDNS service names this adapter answers.
type ServiceDiscoverer interface {
	DiscoveredServiceTypes() []string
	DiscoverTargets(context.Context) ([]DiscoveredTarget, error)
}

// PairingTargetScoper selects the exact discovered television for an
// owner-present pairing exchange. It is intentionally separate from Pairer so
// an adapter can be the pairing authority without exporting its concrete type.
type PairingTargetScoper interface {
	ScopePairingTarget(DiscoveredTarget) (Pairer, bool)
}

// PairingAvailability reports whether an adapter has a certificate store ready
// for pairing.
type PairingAvailability interface {
	PairingAvailable() bool
}

// ReceiverTargetScoper selects one discovered Cast receiver by identity and
// endpoint without exposing the concrete adapter's device struct.
type ReceiverTargetScoper interface {
	ScopeReceiverTarget(DiscoveredTarget) Strategy
}

// PairingCertificateStore is the credential-owner contract used by a
// connection-backed pairing transport. The control plane injects its auth
// store without importing a protocol-specific adapter package.
type PairingCertificateStore interface {
	LoadPairingCertificate(context.Context, string) ([]byte, error)
	HasPairingCertificate(context.Context, string) bool
	SavePairingCertificate(context.Context, string, []byte) error
}
