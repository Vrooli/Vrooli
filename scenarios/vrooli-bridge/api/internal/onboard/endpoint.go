package onboard

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"vrooli-bridge/internal/onboard/ssh"
)

// ReachabilityMode describes how a node is expected to reach the control
// plane.  It is intentionally kept separate from transport: a tunnel or a
// managed-DNS endpoint is still proved from the candidate host before use.
type ReachabilityMode string

const (
	ReachabilityLAN    ReachabilityMode = "lan"
	ReachabilityTunnel ReachabilityMode = "tunnel"
	ReachabilityManual ReachabilityMode = "manual"
	// ReachabilitySSH is for a server that cannot reach Bridge at any address,
	// such as a rented one: Bridge's own SSH connection to it carries the way
	// back, and the server dials its own loopback.
	ReachabilitySSH ReachabilityMode = "ssh"
)

// SSHReturnURL is the address a server uses in ssh mode.
var SSHReturnURL = "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(ssh.ReturnPort))

// ValidateControlPlaneURL accepts only an absolute HTTP(S) Bridge base URL.
// LAN/tunnel admission must never accidentally hand a node a loopback URL;
// loopback remains useful only for the explicitly manual same-host case.
func ValidateControlPlaneURL(raw string, mode ReachabilityMode) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("control-plane endpoint must be an absolute http(s) URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("control-plane endpoint scheme must be http or https")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("control-plane endpoint must be a Bridge base URL without credentials, path, query, or fragment")
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("control-plane endpoint has no host")
	}
	if mode == ReachabilitySSH {
		if strings.TrimRight(u.String(), "/") != SSHReturnURL {
			return "", fmt.Errorf("in ssh mode Bridge sets the address itself (%s)", SSHReturnURL)
		}
	} else if mode != ReachabilityManual && isLoopbackHost(host) {
		return "", fmt.Errorf("control-plane endpoint %q is loopback and cannot admit a remote %s node", host, mode)
	}
	u.Path = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func normalizeReachabilityMode(raw string) (ReachabilityMode, error) {
	switch ReachabilityMode(strings.ToLower(strings.TrimSpace(raw))) {
	case "", ReachabilityLAN:
		return ReachabilityLAN, nil
	case ReachabilityTunnel:
		return ReachabilityTunnel, nil
	case ReachabilityManual:
		return ReachabilityManual, nil
	case ReachabilitySSH:
		return ReachabilitySSH, nil
	default:
		return "", fmt.Errorf("reachability mode must be lan, tunnel, manual, or ssh")
	}
}

// NormalizeReachabilityMode is the public boundary for endpoint configuration
// surfaces. Keeping it beside URL validation prevents a saved configuration
// from accepting a mode that StartOnboarding would later reject.
func NormalizeReachabilityMode(raw string) (ReachabilityMode, error) {
	return normalizeReachabilityMode(raw)
}
