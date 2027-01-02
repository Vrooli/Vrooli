package verification

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"
)

const (
	connectTimeout = 4 * time.Second
	requestTimeout = 8 * time.Second
	MaxHeaderBytes = 32 << 10
	maxConnections = 6
)

func RefuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// PublicHTTPS resolves the same closed destination policy for a website and
// the read-only remote service. No proxy, local network or redirect authority.
func PublicHTTPS(ctx context.Context, host string) (*http.Client, error) {
	pin, err := ResolveHTTPSPin(ctx, host)
	if err != nil {
		return nil, err
	}
	return pin.Client(), nil
}

// ResolveHTTPSPin is also used by the dedicated worker's host broker.
// The worker itself has no resolver or external network.
func ResolveHTTPSPin(ctx context.Context, host string) (HTTPSPin, error) {
	if !dnsName.MatchString(host) || (Input{URL: "https://" + host, Profile: "quick"}).Validate() != nil {
		return HTTPSPin{}, ErrPrivate
	}
	dns, stop := context.WithTimeout(ctx, connectTimeout)
	defer stop()
	ips, err := net.DefaultResolver.LookupNetIP(dns, "ip", host+".")
	if err != nil {
		return HTTPSPin{}, err
	}
	return PinHTTPS(host, ips)
}

// HTTPSPin retains the exact approved authority and one public destination.
// Its zero value refuses every connection. Neither DNS nor proxy settings
// are consulted again on the grant, document or asset paths.
type HTTPSPin struct{ authority, destination string }

func PinHTTPS(host string, ips []netip.Addr) (HTTPSPin, error) {
	if !dnsName.MatchString(host) || (Input{URL: "https://" + host, Profile: "quick"}).Validate() != nil {
		return HTTPSPin{}, ErrPrivate
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return HTTPSPin{}, err
	}
	var interfaces []netip.Prefix
	for _, iface := range local {
		if block, err := netip.ParsePrefix(iface.String()); err == nil {
			interfaces = append(interfaces, block)
		}
	}
	ip, err := approvedAddress(ips, interfaces)
	if err != nil {
		return HTTPSPin{}, err
	}
	return HTTPSPin{host + ":443", net.JoinHostPort(ip.String(), "443")}, nil
}

var ErrPrivate = errors.New("non-public network destination")

// Only accept global unicast addresses. Also exclude special-use blocks that
// Go's IsGlobalUnicast includes, transition mechanisms and directly attached
// subnets. Reject mixed DNS answers before opening a socket.
var specialUse = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func approvedAddress(ips []netip.Addr, interfaces []netip.Prefix) (netip.Addr, error) {
	var chosen netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" ||
			(ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip)) {
			return netip.Addr{}, ErrPrivate
		}
		for _, subnets := range [][]netip.Prefix{specialUse, interfaces} {
			for _, subnet := range subnets {
				if subnet.Contains(ip) {
					return netip.Addr{}, ErrPrivate
				}
			}
		}
		if !chosen.IsValid() || (chosen.Is6() && ip.Is4()) {
			chosen = ip
		}
	}
	if !chosen.IsValid() {
		return netip.Addr{}, ErrPrivate
	}
	return chosen, nil
}

func (p HTTPSPin) Destination(authority string) (string, error) {
	if p.destination == "" || authority != p.authority {
		return "", ErrPrivate
	}
	return p.destination, nil
}

func (p HTTPSPin) Client() *http.Client {
	dialer := &net.Dialer{Timeout: connectTimeout}
	return BrokerClient(func(ctx context.Context, _, address string) (net.Conn, error) {
		destination, err := p.Destination(address)
		if err != nil {
			return nil, ErrPrivate
		}
		return dialer.DialContext(ctx, "tcp", destination)
	})
}

// BrokerClient applies the anonymous transport limits to a dialer that
// enforces HTTPSPin either in this process or via an isolated host relay.
func BrokerClient(dial func(context.Context, string, string) (net.Conn, error)) *http.Client {
	return &http.Client{
		Timeout:       requestTimeout,
		CheckRedirect: RefuseRedirect,
		Transport: &http.Transport{
			// Preserve URL host for certificate verification. The one validated IP
			// is pinned across the entire run, including every asset request.
			DialContext:         dial,
			TLSHandshakeTimeout: connectTimeout, MaxResponseHeaderBytes: MaxHeaderBytes, MaxConnsPerHost: maxConnections,
		},
	}
}
