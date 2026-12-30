package companion

import (
	"strings"

	"github.com/vrooli/api-core/nodereach/jobcase"

	"vrooli-bridge/internal/presence"
)

// Capability is the authenticated agent's current advertised support for
// Bridge companion commands. It is a capability of the agent, not the
// installed program: Available still needs an inspection to discover whether
// the desktop companion is absent, degraded, or ready.
type Capability uint8

const (
	// CapabilityUnknown means there is no current authenticated profile
	// (offline, stale heartbeat, or before the first heartbeat). It is not a
	// denial, so callers keep the ordinary availability and inspection path.
	CapabilityUnknown Capability = iota
	// CapabilityAvailable means the current agent may receive companion
	// commands. An absent managed profile, or a future/unknown managed profile,
	// stays compatible with normal inspection.
	CapabilityAvailable
	// CapabilityManagedInventoryOnly means the current authenticated heartbeat
	// explicitly reports the managed inventory profile, which declines every
	// companion command on the node channel.
	CapabilityManagedInventoryOnly
)

// CapabilityReader returns the current capability for one node. It must read
// the authenticated current heartbeat rather than cache a prior profile across
// reconnects or heartbeats.
type CapabilityReader func(nodeID string) Capability

// HealthSource is the existing presence hub seam: the control plane's single
// source of the authenticated node channel and its latest current heartbeat.
type HealthSource interface {
	CurrentHealth(nodeID string) (presence.HealthSnapshot, bool)
}

// CapabilityReaderFromHub reads capability from the existing presence hub
// without copying profile state. A stale heartbeat is not current; reconnect
// drops the old health before the new connection can report a fresh profile.
func CapabilityReaderFromHub(hub HealthSource) CapabilityReader {
	return func(nodeID string) Capability {
		if hub == nil {
			return CapabilityUnknown
		}
		snapshot, current := hub.CurrentHealth(nodeID)
		return CapabilityFromHealthSnapshot(snapshot, current)
	}
}

// CapabilityFromHealthSnapshot maps an authenticated heartbeat snapshot to the
// typed companion capability. Only the explicit managed inventory profile
// denies companion commands. Look-only or readings-only alone is preserved:
// such an agent can still be opted in to viewing and accept inspection.
func CapabilityFromHealthSnapshot(snapshot presence.HealthSnapshot, current bool) Capability {
	if !current {
		return CapabilityUnknown
	}
	if strings.TrimSpace(snapshot.Details[jobcase.ManagedProfile]) == jobcase.InventoryProfile {
		return CapabilityManagedInventoryOnly
	}
	return CapabilityAvailable
}

const (
	// ReasonManagedInventoryOnly is the stable operator-facing reason for a
	// desktop setup that needs a desktop-capable agent instead of the managed
	// inventory connection.
	ReasonManagedInventoryOnly = "managed_inventory_only"
	// RecoveryEnableDesktopCompanion tells the owner how to make desktop setup
	// possible on that computer.
	RecoveryEnableDesktopCompanion = "enable_desktop_companion_on_the_approved_agent"
)
