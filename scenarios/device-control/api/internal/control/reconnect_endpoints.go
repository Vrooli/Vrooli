package control

import (
	"context"
	"net"
	"strings"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
)

// legacyADBPort is Android's classic ADB-over-TCP port. A Google TV or TV box
// running network debugging listens here but does not advertise over mDNS, so a
// changed DHCP address cannot be re-discovered the way an Android Wireless
// Debugging endpoint can. The rest of the fleet only needs to know the port.
const legacyADBPort = "5555"

// alternateADBEndpoints derives candidate classic-TCP ADB endpoints from a
// device's other transport addresses (for example a Cast receiver's current
// IP). It lets a changed DHCP address be re-found and verified against the
// enrolled serial instead of requiring a manual re-onboard. A candidate that
// equals a known endpoint, a non-host:port endpoint, or a duplicate is skipped.
func alternateADBEndpoints(record devicedomain.Record) []string {
	known := map[string]bool{}
	addKnown := func(endpoint string) {
		if endpoint = strings.TrimSpace(endpoint); endpoint != "" {
			known[endpoint] = true
		}
	}
	addKnown(record.Endpoint)
	for _, profile := range record.Transports {
		addKnown(profile.Endpoint)
	}
	var out []string
	seen := map[string]bool{}
	for _, profile := range record.Transports {
		host, _, err := net.SplitHostPort(strings.TrimSpace(profile.Endpoint))
		if err != nil || host == "" {
			continue
		}
		candidate := net.JoinHostPort(host, legacyADBPort)
		if known[candidate] || seen[candidate] {
			continue
		}
		seen[candidate] = true
		out = append(out, candidate)
	}
	return out
}

// reconnectAlternateEndpoint re-onboards the same physical device at a candidate
// legacy-TCP endpoint derived from its other transports. OnboardNetworkADB
// verifies the enrolled serial and coalesces the ADB route into the canonical
// identity, so a changed address heals without a manual reconnect. The original
// reconnect failure is returned unchanged when no candidate recovers the device.
func (s *Service) reconnectAlternateEndpoint(ctx context.Context, record devicedomain.Record, cause error) (Device, error) {
	for _, endpoint := range alternateADBEndpoints(record) {
		if ctx.Err() != nil {
			break
		}
		device, err := s.OnboardNetworkADB(ctx, endpoint)
		if err == nil && device.ID == record.ID {
			return device, nil
		}
	}
	return Device{}, cause
}
