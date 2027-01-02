package mdns

import "errors"

// Diagnostic is an actionable classification of a multicast discovery failure.
// It is intentionally separate from the low-level socket error so CLI, API and
// UI callers can give a platform-specific recovery step without parsing prose.
type Diagnostic struct {
	Code       string `json:"code"`
	Reason     string `json:"reason"`
	NextAction string `json:"next_action"`
}

// Diagnose classifies a browse or listen error. A nil error yields the zero
// Diagnostic. Permission and port-sharing errors are platform-specific; the
// generic fallback tells the operator to check same-LAN reachability and
// multicast/firewall policy.
func Diagnose(err error) Diagnostic {
	if err == nil {
		return Diagnostic{}
	}
	if errors.Is(err, errPermissionSentinel) || isPermissionError(err) {
		return permissionDiagnostic()
	}
	if isAddressInUseError(err) {
		return Diagnostic{
			Code:       "multicast_port_in_use",
			Reason:     "UDP port 5353 could not be shared with another mDNS listener",
			NextAction: portInUseAction(),
		}
	}
	if errors.Is(err, errNoUsableInterfaceSentinel) {
		return Diagnostic{
			Code:       "no_multicast_interface",
			Reason:     "no running interface offers multicast",
			NextAction: "Connect this host to the same Wi-Fi/LAN as the device, or enter the device endpoint manually.",
		}
	}
	return Diagnostic{
		Code:       "multicast_unavailable",
		Reason:     "mDNS multicast discovery could not open or query the local network",
		NextAction: "Confirm this host and the device are on the same subnet; allow multicast/UDP 5353 on the host firewall, or enter the device endpoint manually.",
	}
}

var (
	errPermissionSentinel        = errors.New("permission denied")
	errNoUsableInterfaceSentinel = errors.New("mDNS browse has no usable multicast interface")
)
