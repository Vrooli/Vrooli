package control

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/platform-go/substrate"
)

// FleetHostRecord is one linked computer as Bridge publishes it. It carries
// only source facts; screen readiness is observed separately.
type FleetHostRecord struct {
	ID              string
	Name            string
	OS              string
	Kind            string
	Online          bool
	Fresh           bool
	Revoked         bool
	NeedsUpdate     bool
	LookOnly        bool
	LooksLikeNodeID string
	LastSeenAt      *time.Time
}

// CompanionObservation is Bridge's desktop-companion lifecycle observation for
// one node. Known is false when no observation could be obtained; that is
// unknown, never "absent".
type CompanionObservation struct {
	Known    bool
	Ready    bool
	State    string
	Reason   string
	Recovery string
}

// FleetHostSource reads linked computers and their desktop companion state from
// Bridge. The production reader implements it beside NodeRegistryService.
type FleetHostSource interface {
	Hosts(context.Context) ([]FleetHostRecord, error)
	Companion(context.Context, string) (CompanionObservation, error)
}

// FleetHost is one linked computer presented truthfully to the operator. A
// linked host is always visible while it is active, even when its screen needs
// setup. Screen, view and control are facts derived from readiness; discovery
// never creates a session or lease.
type FleetHost struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	OS         string          `json:"os"`
	Kind       string          `json:"kind,omitempty"`
	Reachable  bool            `json:"reachable"`
	State      string          `json:"state"`
	Screen     FleetHostScreen `json:"screen"`
	CanView    bool            `json:"can_view"`
	CanControl bool            `json:"can_control"`
	Reason     string          `json:"reason,omitempty"`
	Recovery   string          `json:"recovery,omitempty"`
	LastSeenAt *time.Time      `json:"last_seen_at,omitempty"`
}

// FleetHostScreen is the screen half of a linked host. Available is true only
// when the companion reported READY for a reachable, fresh host.
type FleetHostScreen struct {
	Available bool   `json:"available"`
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
	Recovery  string `json:"recovery,omitempty"`
}

// FleetHostsReport is the linked-host catalog read from Bridge. Unavailable is
// true when the roster could not be read; hosts is then empty, never stale.
type FleetHostsReport struct {
	Hosts       []FleetHost `json:"hosts"`
	Unavailable bool        `json:"unavailable"`
	Reason      string      `json:"reason,omitempty"`
}

const companionStateUnavailable = "companion_state_unavailable"

// FleetHosts projects every legitimate active linked host for the operator.
// It reads Bridge on every call so a late enrollment appears on the next
// refresh; it does not probe offline/stale/revoked nodes or acquire a session.
func (s *Service) FleetHosts(ctx context.Context) FleetHostsReport {
	if s == nil || s.fleet == nil {
		return FleetHostsReport{Hosts: []FleetHost{}}
	}
	source, ok := s.fleet.(FleetHostSource)
	if !ok {
		return FleetHostsReport{Hosts: []FleetHost{}, Unavailable: true, Reason: "bridge_hosts_unavailable"}
	}
	records, err := source.Hosts(ctx)
	if err != nil {
		return FleetHostsReport{Hosts: []FleetHost{}, Unavailable: true, Reason: "bridge_unavailable"}
	}
	selected := selectFleetHosts(records, strings.TrimSpace(s.hostNodeID))
	observations := make([]CompanionObservation, len(selected))
	probed := make([]bool, len(selected))
	var wait sync.WaitGroup
	limit := make(chan struct{}, 4)
	for index, record := range selected {
		if !fleetHostProbeable(record) {
			continue
		}
		probed[index] = true
		wait.Add(1)
		go func(index int, nodeID string) {
			defer wait.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				observations[index] = CompanionObservation{State: "unknown", Reason: companionStateUnavailable}
				return
			}
			probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			observation, probeErr := source.Companion(probeCtx, nodeID)
			if probeErr != nil {
				observations[index] = CompanionObservation{State: "unknown", Reason: companionStateUnavailable}
				return
			}
			observations[index] = observation
		}(index, record.ID)
	}
	wait.Wait()
	hosts := make([]FleetHost, 0, len(selected))
	for index, record := range selected {
		hosts = append(hosts, projectFleetHost(record, observations[index], probed[index]))
	}
	return FleetHostsReport{Hosts: hosts}
}

// selectFleetHosts keeps one record per legitimate linked host. Control-plane
// and attached-device nodes are separate catalogs; revoked nodes are not
// legitimate; the local computer and anything looking like it are excluded so
// the operator never sees the same machine twice.
func selectFleetHosts(records []FleetHostRecord, localHostID string) []FleetHostRecord {
	local := map[string]bool{}
	localHostID = strings.TrimSpace(localHostID)
	if localHostID != "" {
		local[localHostID] = true
	}
	for _, record := range records {
		if normalizeBridgeNodeKind(record.Kind) == "control_plane" {
			if id := strings.TrimSpace(record.ID); id != "" {
				local[id] = true
			}
		}
	}
	selected := make([]FleetHostRecord, 0, len(records))
	seen := make(map[string]bool, len(records))
	duplicates := make(map[string]bool)
	for _, record := range records {
		id := strings.TrimSpace(record.ID)
		kind := normalizeBridgeNodeKind(record.Kind)
		if id == "" || record.Revoked || kind == "control_plane" || kind == "attached" {
			continue
		}
		if local[id] || duplicates[id] || seen[id] {
			continue
		}
		if looksLike := strings.TrimSpace(record.LooksLikeNodeID); looksLike != "" && (local[looksLike] || seen[looksLike] || duplicates[looksLike]) {
			continue
		}
		record.ID, record.Kind = id, kind
		selected = append(selected, record)
		seen[id] = true
		if looksLike := strings.TrimSpace(record.LooksLikeNodeID); looksLike != "" && looksLike != id {
			duplicates[looksLike] = true
		}
	}
	return selected
}

func fleetHostProbeable(record FleetHostRecord) bool {
	if record.NeedsUpdate || !record.Online || !record.Fresh {
		return false
	}
	if record.Kind != "agent" && record.Kind != "ssh" {
		return false
	}
	_, known := hostOS(record.OS)
	return known
}

func projectFleetHost(record FleetHostRecord, companion CompanionObservation, probed bool) FleetHost {
	osName, knownOS := hostOS(record.OS)
	host := FleetHost{
		ID: record.ID, Name: strings.TrimSpace(record.Name), OS: osName, Kind: record.Kind,
		LastSeenAt: record.LastSeenAt,
	}
	if record.Name == "" {
		host.Name = record.ID
	}
	if record.NeedsUpdate {
		return withHostState(host, "setup_needed", "node_needs_update", "update_the_node_agent")
	}
	if !record.Online {
		// A newly paired computer has no last-seen time until its first heartbeat.
		if !record.Fresh && record.LastSeenAt != nil && !record.LastSeenAt.IsZero() {
			return withHostState(host, "stale", "heartbeat_stale", "")
		}
		return withHostState(host, "offline", "node_offline", "")
	}
	if !record.Fresh {
		return withHostState(host, "stale", "heartbeat_stale", "")
	}
	host.Reachable = true
	if record.Kind != "agent" && record.Kind != "ssh" {
		return withHostState(host, "unknown", "unknown_node_kind", "")
	}
	if !knownOS {
		return withHostState(host, "unknown", "unknown_platform", "")
	}
	if !probed {
		return withHostState(host, "unknown", companionStateUnavailable, "")
	}
	switch {
	case !companion.Known || companion.State == "unknown" || companion.State == "":
		reason := strings.TrimSpace(companion.Reason)
		if reason == "" {
			reason = companionStateUnavailable
		}
		return withHostState(host, "unknown", reason, strings.TrimSpace(companion.Recovery))
	case companion.Ready:
		host.State, host.Screen = "ready", FleetHostScreen{Available: true, State: "ready"}
		host.CanView = true
		host.CanControl = !record.LookOnly
		if record.LookOnly {
			host.Reason = "look_only"
		}
		return host
	default:
		reason := strings.TrimSpace(companion.Reason)
		if reason == "" {
			reason = "companion_" + companion.State
		}
		recovery := strings.TrimSpace(companion.Recovery)
		return withHostState(host, "setup_needed", reason, recovery)
	}
}

func withHostState(host FleetHost, state, reason, recovery string) FleetHost {
	host.State = state
	host.Screen = FleetHostScreen{Available: false, State: state, Reason: reason, Recovery: recovery}
	host.CanView, host.CanControl = false, false
	host.Reason, host.Recovery = reason, recovery
	return host
}

func hostOS(raw string) (string, bool) {
	normalized := substrate.HostOSFromGOOS(raw)
	if normalized != "" {
		return string(normalized), true
	}
	return strings.ToLower(strings.TrimSpace(raw)), false
}

func normalizeBridgeNodeKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "agent":
		return "agent"
	case "ssh":
		return "ssh"
	case "attached":
		return "attached"
	case "control_plane", "control-plane", "controlplane":
		return "control_plane"
	default:
		return ""
	}
}
