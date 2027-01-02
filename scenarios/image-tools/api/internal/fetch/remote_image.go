package fetch

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const MaxRemoteImageBytes int64 = 64 << 20

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
}

var (
	ErrUnsafeRemoteURL     = errors.New("fetch: unsafe remote image URL")
	ErrRemoteImageTooLarge = errors.New("fetch: remote image exceeds byte limit")
)

// RemoteImage is an untrusted URL fetcher with an explicit public-network
// boundary. It deliberately does not follow redirects: callers must submit the
// final public image URL so redirects cannot escape the validated destination.
type RemoteImage struct {
	Resolver *net.Resolver
	MaxBytes int64
	Timeout  time.Duration
	lookupIP func(context.Context, string) ([]netip.Addr, error)
	dial     func(context.Context, string, string) (net.Conn, error)
}

func (f RemoteImage) Fetch(ctx context.Context, raw string) ([]byte, string, error) {
	timeout := f.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, port, err := imageRequest(ctx, raw)
	if err != nil {
		return nil, "", err
	}
	host := strings.TrimSuffix(strings.ToLower(req.URL.Hostname()), ".")
	ips, err := f.publicIPs(ctx, host)
	if err != nil {
		return nil, "", fmt.Errorf("fetch: resolve remote image host: %w", err)
	}

	// A single round trip to the vetted IPs keeps redirects and ambient
	// proxies out of the image fetch. The hostname stays intact for TLS.
	transport := http.Transport{
		DialContext:           f.pinnedDial(ips, port),
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		DisableKeepAlives:     true,
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch: download remote image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("fetch: remote image returned HTTP %d", resp.StatusCode)
	}
	maxBytes := f.MaxBytes
	if maxBytes <= 0 || maxBytes > MaxRemoteImageBytes {
		maxBytes = MaxRemoteImageBytes
	}
	body, err := readBounded(resp, maxBytes, fmt.Errorf("%w: max %d bytes", ErrRemoteImageTooLarge, maxBytes))
	if err != nil {
		return nil, "", fmt.Errorf("fetch: read remote image: %w", err)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

func imageRequest(ctx context.Context, raw string) (*http.Request, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(raw), nil)
	if err != nil {
		return nil, "", ErrUnsafeRemoteURL
	}
	u := req.URL
	if u.User != nil || u.Opaque != "" {
		return nil, "", ErrUnsafeRemoteURL
	}
	port := "443"
	switch u.Scheme {
	case "http":
		port = "80"
	case "https":
	default:
		return nil, "", ErrUnsafeRemoteURL
	}
	if u.Port() != "" && u.Port() != port {
		return nil, "", ErrUnsafeRemoteURL
	}
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,image/gif,image/tiff,image/bmp,*/*;q=0.1")
	return req, port, nil
}

func (f RemoteImage) pinnedDial(ips []netip.Addr, port string) func(context.Context, string, string) (net.Conn, error) {
	dial := f.dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		_, requestedPort, err := net.SplitHostPort(address)
		if err != nil || requestedPort != port {
			return nil, ErrUnsafeRemoteURL
		}
		for _, ip := range ips {
			var conn net.Conn
			conn, err = dial(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, err
	}
}

func (f RemoteImage) publicIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return nil, ErrUnsafeRemoteURL
	}
	ips, err := f.addresses(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New("no addresses")
	}
	for _, ip := range ips {
		if !isPublicIP(ip) {
			return nil, ErrUnsafeRemoteURL
		}
	}
	return ips, nil
}

func (f RemoteImage) addresses(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	if f.lookupIP != nil {
		return f.lookupIP(ctx, host)
	}
	if f.Resolver == nil {
		f.Resolver = net.DefaultResolver
	}
	return f.Resolver.LookupNetIP(ctx, "ip", host)
}

func isPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	// Global unicast excludes unspecified, loopback, multicast and link-local
	// addresses. Private and reserved unicast ranges need separate checks.
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
