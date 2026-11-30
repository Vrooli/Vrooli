package httpc

import (
	"context"
	"fmt"
	"net"
)

var sharedAddressSpace = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// PrivateAddress reports addresses that cannot be used as public destinations.
func PrivateAddress(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || sharedAddressSpace.Contains(ip)
}

// DialValidated resolves, validates, and dials the same addresses.
func DialValidated(ctx context.Context, network, address string, allowPrivate bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("split fetch destination: %w", err)
	}
	ips := []net.IP{net.ParseIP(host)}
	if ips[0] == nil {
		ips, err = net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("resolve fetch destination at dial: %w", err)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("fetch destination resolved to no IP addresses")
	}
	if !allowPrivate {
		for _, ip := range ips {
			if PrivateAddress(ip) {
				return nil, fmt.Errorf("fetch destination resolves to a private address")
			}
		}
	}
	dialer := &net.Dialer{}
	var lastErr error
	for _, ip := range ips {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}
