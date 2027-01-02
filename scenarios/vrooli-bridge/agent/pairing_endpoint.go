package main

import (
	"net"
	"net/url"
	"strings"
	"time"
)

const pairingEndpointDialTimeout = 2 * time.Second

// pairingEndpoint returns the address hint reported in pairing requests. An
// explicit operator value wins; otherwise the local source address selected by
// a route lookup toward the control plane is used. It deliberately sends no
// packets: a connected UDP socket only asks the OS to select the route/address.
func pairingEndpoint(controlPlaneURL, override string) string {
	if endpoint := strings.TrimSpace(override); endpoint != "" {
		return endpoint
	}
	return inferredLocalEndpoint(controlPlaneURL)
}

func inferredLocalEndpoint(controlPlaneURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(controlPlaneURL))
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return ""
	}
	port := parsed.Port()
	if port == "" {
		port = "80"
		if strings.EqualFold(parsed.Scheme, "https") {
			port = "443"
		}
	}
	conn, err := net.DialTimeout("udp", net.JoinHostPort(parsed.Hostname(), port), pairingEndpointDialTimeout)
	if err != nil {
		return ""
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil {
		return ""
	}
	ip := local.IP
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
		return ""
	}
	return ip.String()
}
